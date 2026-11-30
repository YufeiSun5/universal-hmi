"""Stage the Dalian offline map at the existing GIS URL without globe assets."""
import argparse
import hashlib
import json
from pathlib import Path
import shutil

from stage_gis import SOURCE

FILES = (
    "flight.css", "stations.css", "dalian-map.css", "stations.js", "flat-map.js",
    "dalian-map.js", "dalian-districts.geojson", "stations.json", "station-pin.png",
    "dalian-map-notices.txt",
)


def stage(tiles, web):
    if not (web / "flutter_bootstrap.js").is_file():
        raise ValueError("Build Flutter Web first")
    target = web / "gis"
    if target.exists():
        raise ValueError(f"Stage into a fresh Web output without an existing {target.name} directory")
    manifest = json.loads((tiles / "manifest.json").read_text("utf-8"))
    for z, (left, top, right, bottom) in manifest["levels"].items():
        for x in range(left, right + 1):
            for y in range(top, bottom + 1):
                if not (tiles / z / str(x) / f"{y}.webp").is_file():
                    raise ValueError(f"Missing offline tile: {z}/{x}/{y}")
    if not (tiles / "overview.webp").is_file():
        raise ValueError("Missing Dalian map overview")
    target.mkdir()
    entry = (SOURCE / "dalian-map.html").read_text("utf-8")
    for name in FILES:
        src = SOURCE / name
        shutil.copy2(src, target / name)
        if name.endswith((".css", ".js")):
            version = hashlib.sha256(src.read_bytes()).hexdigest()[:16]
            entry = entry.replace(f'"{name}"', f'"{name}?v={version}"')
    for name in ("index.html", "map.html"):
        (target / name).write_text(entry, encoding="utf-8", newline="")
    shutil.copytree(tiles, target / "dalian-basemap")
    print(f"Staged the Dalian offline map at {target}")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--tiles", required=True, type=Path)
    parser.add_argument("--web", required=True, type=Path)
    args = parser.parse_args()
    stage(args.tiles, args.web)
