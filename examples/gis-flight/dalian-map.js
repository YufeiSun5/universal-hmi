/* Local Web Mercator tiles. The station overlay uses the same projection and camera. */
window.loadDalianBasemap = async function (requestRender) {
  const base = 'dalian-basemap/';
  const overview = new Image();
  overview.src = base + 'overview.webp';
  const readManifest = async () => {
    const response = await fetch(base + 'manifest.json');
    if (!response.ok) throw new Error('离线影像目录读取失败');
    return response.json();
  };
  const [manifest] = await Promise.all([readManifest(), overview.decode()]);
  const [west, top, east, bottom] = manifest.bounds;
  const limits = Object.keys(manifest.levels).map(Number);
  const minimumLevel = Math.min(...limits), maximumLevel = Math.max(...limits);
  const radians = Math.PI / 180;
  const mapScale = document.getElementById('map-scale');
  const cache = new Map();
  let width = 1, height = 1, scale = 1, initialScale = 1, minScale = 1;
  let centerX, centerY;

  function project(lon, lat) {
    const latitude = Math.max(-85, Math.min(85, lat));
    return [(lon + 180) / 360, .5 - Math.asinh(Math.tan(latitude * radians)) / (2 * Math.PI)];
  }

  function coordinates(x, y) {
    const u = centerX + (x - width / 2) / scale;
    const v = centerY + (y - height / 2) / scale;
    return [u * 360 - 180, Math.atan(Math.sinh((.5 - v) * 2 * Math.PI)) / radians];
  }

  const [focusWest, focusSouth, focusEast, focusNorth] = manifest.focus;
  const [fx0, fy0] = project(focusWest, focusNorth);
  const [fx1, fy1] = project(focusEast, focusSouth);
  const clamp = (value, low, high) => Math.max(low, Math.min(high, value));
  function contain() {
    const halfWidth = width / (2 * scale), halfHeight = height / (2 * scale);
    centerX = clamp(centerX, west + halfWidth, east - halfWidth);
    centerY = clamp(centerY, top + halfHeight, bottom - halfHeight);
  }

  function reset() {
    scale = Math.max(minScale, initialScale);
    centerX = (fx0 + fx1) / 2;
    centerY = (fy0 + fy1) / 2;
    contain();
  }

  function measure(w, h, configZoom) {
    const lastInitial = initialScale;
    width = w;
    height = h;
    minScale = Math.max(width / (east - west), height / (bottom - top));
    initialScale = Math.min(width * .90 / (fx1 - fx0), height * .87 / (fy1 - fy0)) * configZoom;
    if (centerX == null) reset();
    else {
      scale = Math.max(minScale, scale * initialScale / lastInitial);
      contain();
    }
  }

  function screen(lon, lat) {
    const [u, v] = project(lon, lat);
    return {x: (u - centerX) * scale + width / 2, y: (v - centerY) * scale + height / 2};
  }

  function pan(x, y) {
    centerX -= x / scale;
    centerY -= y / scale;
    contain();
  }

  function zoom(multiplier, x, y) {
    const previous = scale;
    const maximum = Math.max(minScale, 256 * 2**maximumLevel * 2);
    scale = clamp(scale * multiplier, minScale, maximum);
    centerX += (x - width / 2) * (1 / previous - 1 / scale);
    centerY += (y - height / 2) * (1 / previous - 1 / scale);
    contain();
  }

  function tile(level, x, y) {
    const key = level + '/' + x + '/' + y;
    let item = cache.get(key);
    if (item) cache.delete(key);
    else {
      const image = new Image();
      item = {image, loaded: false};
      image.onload = () => {
        item.loaded = true;
        requestRender();
      };
      image.src = base + key + '.webp';
    }
    cache.set(key, item);
    if (cache.size > 192) cache.delete(cache.keys().next().value);
    return item.loaded ? item.image : null;
  }

  let level, visibleTiles = 0, loadedTiles = 0;
  function draw(ctx, ratio) {
    const left = centerX - width / (2 * scale), upper = centerY - height / (2 * scale);
    ctx.drawImage(overview, (west - left) * scale, (top - upper) * scale,
      (east - west) * scale, (bottom - top) * scale);
    const budget = Math.floor(Math.log2(scale * Math.sqrt(125 / (width * height))));
    level = clamp(Math.min(Math.round(Math.log2(scale * ratio / 256)), budget),
      minimumLevel, maximumLevel);
    const count = 2**level, px = scale / count;
    const [firstX, firstY, lastX, lastY] = manifest.levels[level];
    const fromX = Math.max(firstX, Math.floor(left * count));
    const toX = Math.min(lastX, Math.ceil((left + width / scale) * count) - 1);
    const fromY = Math.max(firstY, Math.floor(upper * count));
    const toY = Math.min(lastY, Math.ceil((upper + height / scale) * count) - 1);
    loadedTiles = 0;
    visibleTiles = (toX - fromX + 1) * (toY - fromY + 1);
    for (let x = fromX; x <= toX; x++) {
      for (let y = fromY; y <= toY; y++) {
        const image = tile(level, x, y);
        if (!image) continue;
        const x0 = Math.round((x - left * count) * px * ratio);
        const y0 = Math.round((y - upper * count) * px * ratio);
        const x1 = Math.round((x + 1 - left * count) * px * ratio);
        const y1 = Math.round((y + 1 - upper * count) * px * ratio);
        ctx.drawImage(image, x0 / ratio, y0 / ratio, (x1 - x0) / ratio, (y1 - y0) / ratio);
        loadedTiles++;
      }
    }
    const latitude = coordinates(width / 2, height / 2)[1];
    const metersPerPixel = 40075016.686 * Math.cos(latitude * radians) / scale;
    const target = 95 * metersPerPixel, factor = 10**Math.floor(Math.log10(target));
    const distance = (target >= factor * 5 ? 5 : target >= factor * 2 ? 2 : 1) * factor;
    mapScale.style.width = (distance / metersPerPixel) + 'px';
    mapScale.textContent = distance >= 1000 ? (distance / 1000) + ' km' : distance + ' m';
  }

  return {measure, screen, coordinates, pan, zoom, reset, draw,
    get state() { return {level, visibleTiles, loadedTiles}; }};
};

window.addEventListener('DOMContentLoaded', () => {
  window.startDalianFlatMap().catch(error => {
    document.getElementById('loading').hidden = true;
    const notice = document.getElementById('error');
    notice.textContent = '地图加载失败：' + error.message;
    notice.hidden = false;
  });
}, {once: true});
