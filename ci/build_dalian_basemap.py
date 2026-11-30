"""Build the offline Dalian Web Mercator map from the existing Sentinel scene cache."""
import argparse
from concurrent.futures import ThreadPoolExecutor
from contextlib import ExitStack
import hashlib
import json
import math
from pathlib import Path
import sys

import numpy as np
from PIL import Image, ImageFilter
import rasterio
from rasterio.enums import Resampling
from rasterio.merge import merge
from rasterio.vrt import WarpedVRT
from rasterio.warp import transform_bounds

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "examples/gis-flight"))
from prepare import HALF_WORLD, IDS, scene

BOUNDS = (121.12, 38.62, 122.16, 39.27)
FOCUS = (121.43, 38.78, 121.86, 39.02)
MIN_ZOOM, MAX_ZOOM = 10, 14
TILE_SIZE = 256
SCENE_IDS = [*IDS, "S2B_51SUC_20250929_0_L2A", "S2B_51SVC_20250929_0_L2A"]


def feathered_merge(destination, source, destination_mask, source_mask, **_):
    existing = ~destination_mask[0]
    incoming = ~source_mask[0]
    shared = existing & incoming
    if shared.any():
        height, width = shared.shape
        small = (max(1, math.ceil(width / 8)), max(1, math.ceil(height / 8)))

        def weight(valid):
            mask = Image.fromarray(valid).convert("L").resize(small, Image.Resampling.BOX)
            mask = mask.filter(ImageFilter.GaussianBlur(12)).resize((width, height),
                                                                    Image.Resampling.BILINEAR)
            return np.maximum(np.asarray(mask)[shared].astype(np.int16) - 127, 1).astype(np.uint16)

        new_weight = weight(incoming)
        blend = (new_weight * 256) // (new_weight + weight(existing))
        for target_band, source_band in zip(destination, source):
            target_band[shared] = (target_band[shared] * (256 - blend) + source_band[shared] * blend) // 256
    added = incoming & ~existing
    destination[:, added] = source[:, added]


def build(folder, cache):
    folder.mkdir(parents=True, exist_ok=True)
    with ThreadPoolExecutor(max_workers=4) as pool:
        scenes = list(pool.map(lambda item: scene(item, cache), SCENE_IDS))
    span = 2 * HALF_WORLD / 2**MAX_ZOOM
    west, south, east, north = transform_bounds("EPSG:4326", "EPSG:3857", *BOUNDS)
    x0 = math.floor((west + HALF_WORLD) / span)
    x1 = math.floor((east + HALF_WORLD) / span)
    y0 = math.floor((HALF_WORLD - north) / span)
    y1 = math.floor((HALF_WORLD - south) / span)
    snapped = (x0 * span - HALF_WORLD, HALF_WORLD - (y1 + 1) * span,
               (x1 + 1) * span - HALF_WORLD, HALF_WORLD - y0 * span)
    print("Mosaicking source imagery", flush=True)
    with ExitStack() as stack:
        rasters = [stack.enter_context(rasterio.open(path)) for _, path in scenes]
        views = [
            stack.enter_context(WarpedVRT(ds, crs="EPSG:3857", resampling=Resampling.bilinear))
            for ds in rasters
        ]
        data, _ = merge(views, bounds=snapped, res=span / TILE_SIZE, nodata=0,
                        indexes=[1, 2, 3], method=feathered_merge)
    gaps = ~data.any(axis=0)
    missing_share = float(gaps.mean())
    print(f"Source coverage: {1 - missing_share:.3%}", flush=True)
    if missing_share > 0.001:
        raise ValueError("Sentinel mosaic is missing coverage; check the source scenes")
    data[:, gaps] = np.array([[38], [65], [80]], dtype=np.uint8)
    image = Image.fromarray(np.moveaxis(data, 0, -1))
    del data, gaps

    def tile(job):
        level, x, y, step, file = job
        box = ((x * step - x0) * TILE_SIZE, (y * step - y0) * TILE_SIZE,
               ((x + 1) * step - x0) * TILE_SIZE, ((y + 1) * step - y0) * TILE_SIZE)
        crop = image.transform((TILE_SIZE, TILE_SIZE), Image.Transform.EXTENT, box,
                               Image.Resampling.BICUBIC, fillcolor=(38, 65, 80))
        crop.save(file, quality=90 if level == MAX_ZOOM else 86, method=3)

    levels = {}
    with ThreadPoolExecutor(max_workers=6) as pool:
        for level in range(MIN_ZOOM, MAX_ZOOM + 1):
            step = 2**(MAX_ZOOM - level)
            left, top, right, bottom = x0 // step, y0 // step, x1 // step, y1 // step
            levels[level] = [left, top, right, bottom]
            jobs = []
            for x in range(left, right + 1):
                target = folder / str(level) / str(x)
                target.mkdir(parents=True, exist_ok=True)
                jobs.extend((level, x, y, step, target / f"{y}.webp") for y in range(top, bottom + 1))
            for _ in pool.map(tile, jobs):
                pass
            print(f"Dalian XYZ {level}: {len(jobs)} tiles", flush=True)
    preview = image.copy()
    preview.thumbnail((1600, 1600), Image.Resampling.LANCZOS)
    preview.save(folder / "overview.webp", quality=86, method=6)
    world = 2**MAX_ZOOM
    manifest = {
        "focus": FOCUS,
        "bounds": [x0 / world, y0 / world, (x1 + 1) / world, (y1 + 1) / world],
        "levels": levels,
        "acquired": "2025-09-29",
        "nativeResolutionMeters": 10,
        "credit": "Contains modified Copernicus Sentinel data (2025).",
        "license": "https://ewds.climate.copernicus.eu/licences/ec-sentinel",
        "sourceCoverage": round(1 - missing_share, 6),
        "processing": "True-color EPSG:3857 mosaic with blended scene edges and WebP XYZ tiles.",
        "scenes": [],
    }
    for metadata, path in scenes:
        with path.open("rb") as source:
            checksum = hashlib.file_digest(source, "sha256").hexdigest()
        manifest["scenes"].append({
            "id": metadata["id"], "url": metadata["assets"]["visual"]["href"], "sha256": checksum,
        })
    (folder / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n", encoding="utf-8")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--cache", type=Path, default=ROOT / ".local/gis-flight-demo/cache")
    args = parser.parse_args()
    build(args.output, args.cache)
