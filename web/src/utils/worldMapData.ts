// Pre-baked Natural Earth 110m 180x90 pixel world landmask (~2KB raw) + ISO country coordinates.
// Zero runtime map dependencies, 100% offline, ultra-low CPU & memory footprint.

export const WORLD_MASK_WIDTH = 180;
export const WORLD_MASK_HEIGHT = 90;

const WORLD_MASK_B64 =
  'AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAPh/wP8HAAAAAAAAAAAAAAAAAAAAAAD8/////w8AMAAOAAAHAAAAAAAAAABA/v/9//8fAPgCAAAA8AcAAAAAAAAA4Aj9h////wEABgAAHADwAwAAAAAAAAD42T8A//8PAAAAADwA/n8A/AAAAAAA+L//D8D//wAAAABwcPz//wcHABDAAwD/1/4P/P8HAAA8AIP//////z8Awf///3+/+4H/PwAA/B+Q///////////5/////79/+D8AAPD/9///////////zv//////+Yc/wAeA3////////////w/5/////xk88AMAAP7/////////////gP////8HeAAeAADw5////////////QHgBf///4B/AAAAGH/8/////////+8AADyA//8/+AcAAIDB8/////////8ADwA4APD//9//AwAAPNz/////////B3AAAACA/v///T8AAOD3//////////8DAwAAAMD/////AwAA+P//////////PxAAAAAA/P////cAAID///////////8CAAAAAAD///+/DAAA8P//////////LwAAAAAA8P///w8AAAD+/v3//////38CAAAAAAD///8HAAAA/t8P/P//////cwAAAAAA8P//fwAAAOBH/////////wcBAAAAAAD///8BAAAAPkT7//////87EAAAAAAA4P//DwAAAOD/s///////f8YBAAAAAAD+//8AAAAA/A8A//////9jDwAAAAAAgP//BwAAAOD/Mfj/////fxgAAAAAAAD4/z8AAAAA/n////////+HAAAAAAAAAP83AwAAAPD////7////fwAAAAAAAACwP3AAAACA//9/f/////8HAAAAAAAAAPwDAgAAAPz////v////fwAAAAAAAAAAH3AAAADA/////g////8FAAAAAAAAAOBjHAAAAP7/////4D//AgAAAAAAAQAA/gcOAADA/////Qf84TcAAAAAAAAAAIA/AAAAAPz//78/wA/+QAAAAAAAAAAAgB8AAADg/////wA4gB8EAAAAAAAAAADgAAAAAP7///8DgAP4wQEAAAAAAAAAAAjfAADA/////wAwgB4aAAAAAAAAAAAA/w8AAPj///8PAAdIoAEAAAAAAAAAAKD/AQCA////fwBAgAEZAAAAAAAAAAAA+P8AAODz//8HAAA2OAAAAAAAAAAAAID/HwAAAPj/PwAAwOMBAAAAAAAAAAAA/P8BAADA//8BAAA43wQAAAAAAAAAAOD//wAAAPz/BwAAAPOHAQAAAAAAAAAA/v9/AACA/z8AAABwbvoDAAAAAAAAAOD//x8AAPD/AwAAAAYIfAIAAAAAAAAA/P//AQAA/z8AAACAB4CPAgAAAAAAAMD//x8AAPD/AwAAAIA/sEEAAAAAAAAA+P//AAAA/j8AAAAAABAiAAAAAAAAAID//wcAAPD/RwAAAACAJwAAAAAAAAAA8P9/AAAA/38GAAAAAD8GAAAAAAAAAAD+/wcAAPD/cwAAAAD4fwCAAAAAAAAAgP8/AAAA/w8HAAAAwP8PAAAAAAAAAAD4/wMAAPD/OAAAAAD//wEBAAAAAAAAgP8fAAAA/o8DAAAA+P8/AAAAAAAAAAD8fwAAAOD/MAAAAID//wcAAAAAAAAAwP8DAAAA/gcAAAAA+P9/AAAAAAAAAAD8PwAAAMA/AAAAAID//wcAAAAAAAAAwP8BAAAA+AEAAAAA+P9/AAAAAAAAAAD8DwAAAIAPAAAAAAAf/gMAAAAAAAAAwH8AAAAACAAAAAAAMOA/AAEAAAAAAAD+AwAAAAAAAAAAAAAA8AEgAAAAAAAA4B8AAAAAAAAAAAAAAAAOAAYAAAAAAAB+AAAAAAAAAAAAAAAAwAAwAAAAAAAA4AMAAAAAAAAAAAAAAAAMgAEAAAAAAAA/AAAAAAAAAAAAAAAAAAAOAAAAAAAA8AEAAAAAAAAAAAAAAAAAQAAAAAAAAAAfAAAAAAAAAAABAAAAAAAAAAAAAAAA8BAAAAAAAAAAAAAAAAAAAAAAAAAAAAAOAAAAAAAAAAAAAAAAAAAAAAAAAAAAwAEAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAADAAAAAAAAAAAAAAAAAAAAAAAAAAAADAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAMAAAAAAAD8APj///8HAAAAAAAAAAB0AAAAAADA/f/h/////x8AAAAAAAAA4AcAAPD/////z////////wAAAEAA3C/+AADA//////////////8HAAD+/////wcAAP//////////////HwCA//////8HAMD///////////////8AAP//////DwAf////////////////PwAA////////eP7//////////////38AAOD/////////////////////////f/D/9///////////////////////////////////////////////////////////////////////////////////////';

export interface LandPixel {
  col: number;
  row: number;
  lon: number;
  lat: number;
  // Precomputed unit sphere coordinates (+Y North, +Z lon=0, +X lon=+90)
  x: number;
  y: number;
  z: number;
}

const DEG2RAD = Math.PI / 180;

let cachedPixels: LandPixel[] | null = null;

export function getWorldLandPixels(): LandPixel[] {
  if (cachedPixels) return cachedPixels;
  const bin = atob(WORLD_MASK_B64);
  const bytes = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) {
    bytes[i] = bin.charCodeAt(i);
  }
  const pixels: LandPixel[] = [];
  for (let row = 0; row < WORLD_MASK_HEIGHT; row++) {
    const lat = 90 - (row + 0.5) * (180 / WORLD_MASK_HEIGHT);
    const phi = lat * DEG2RAD;
    const cosPhi = Math.cos(phi);
    const sinPhi = Math.sin(phi);
    for (let col = 0; col < WORLD_MASK_WIDTH; col++) {
      const bitIdx = row * WORLD_MASK_WIDTH + col;
      if ((bytes[bitIdx >> 3] & (1 << (bitIdx & 7))) !== 0) {
        const lon = -180 + (col + 0.5) * (360 / WORLD_MASK_WIDTH);
        const lam = lon * DEG2RAD;
        pixels.push({
          col,
          row,
          lon,
          lat,
          x: cosPhi * Math.sin(lam),
          y: sinPhi,
          z: cosPhi * Math.cos(lam),
        });
      }
    }
  }
  cachedPixels = pixels;
  return pixels;
}

export function lonLatToUnitVec(lon: number, lat: number): [number, number, number] {
  const phi = lat * DEG2RAD;
  const lam = lon * DEG2RAD;
  const cosPhi = Math.cos(phi);
  return [cosPhi * Math.sin(lam), Math.sin(phi), cosPhi * Math.cos(lam)];
}

// Country / region centroids: [longitude, latitude]
export const COUNTRY_COORDS: Record<string, [number, number]> = {
  // East & Southeast Asia
  CN: [113.5, 31.2],
  HK: [114.17, 22.32],
  TW: [121.56, 25.03],
  MO: [113.54, 22.2],
  JP: [139.69, 35.68],
  KR: [126.98, 37.57],
  KP: [125.75, 39.03],
  MN: [106.91, 47.92],
  SG: [103.82, 1.35],
  MY: [101.69, 3.14],
  TH: [100.5, 13.75],
  VN: [105.85, 21.03],
  PH: [120.98, 14.6],
  ID: [106.85, -6.21],
  KH: [104.92, 11.56],
  LA: [102.63, 17.97],
  MM: [96.15, 16.87],
  BN: [114.94, 4.9],

  // South & Central Asia
  IN: [77.21, 28.61],
  PK: [73.05, 33.69],
  BD: [90.41, 23.81],
  LK: [79.86, 6.93],
  NP: [85.32, 27.72],
  KZ: [71.43, 51.16],
  UZ: [69.24, 41.3],
  KG: [74.59, 42.87],
  AM: [44.51, 40.18],
  AZ: [49.87, 40.41],
  GE: [44.78, 41.72],

  // Oceania
  AU: [151.21, -33.87],
  NZ: [174.76, -36.85],
  FJ: [178.44, -18.14],

  // North America
  US: [-98.5, 39.5],
  CA: [-79.38, 43.65],
  MX: [-99.13, 19.43],
  PR: [-66.11, 18.47],
  CR: [-84.09, 9.93],
  PA: [-79.52, 8.98],
  DO: [-69.93, 18.49],
  JM: [-76.79, 17.97],

  // South America
  BR: [-46.63, -23.55],
  AR: [-58.38, -34.6],
  CL: [-70.65, -33.45],
  CO: [-74.07, 4.71],
  PE: [-77.04, -12.05],
  VE: [-66.9, 10.48],
  EC: [-78.47, -0.18],
  UY: [-56.16, -34.9],
  PY: [-57.58, -25.26],
  BO: [-68.15, -16.5],

  // Western & Northern Europe
  GB: [-0.13, 51.51],
  UK: [-0.13, 51.51],
  IE: [-6.26, 53.35],
  FR: [2.35, 48.86],
  DE: [8.68, 50.11],
  NL: [4.9, 52.37],
  BE: [4.35, 50.85],
  LU: [6.13, 49.61],
  CH: [8.54, 47.37],
  AT: [16.37, 48.21],
  ES: [-3.7, 40.42],
  PT: [-9.14, 38.72],
  IT: [9.19, 45.46],
  SE: [18.07, 59.33],
  NO: [10.75, 59.91],
  FI: [24.94, 60.17],
  DK: [12.57, 55.68],
  IS: [-21.94, 64.15],
  MT: [14.51, 35.9],
  CY: [33.38, 35.19],

  // Central & Eastern Europe
  PL: [21.01, 52.23],
  CZ: [14.44, 50.08],
  SK: [17.11, 48.15],
  HU: [19.04, 47.5],
  RO: [26.1, 44.43],
  BG: [23.32, 42.7],
  GR: [23.73, 37.98],
  HR: [15.98, 45.81],
  SI: [14.51, 46.06],
  RS: [20.45, 44.82],
  BA: [18.41, 43.86],
  AL: [19.82, 41.33],
  MK: [21.43, 42.0],
  ME: [19.26, 42.44],
  UA: [30.52, 50.45],
  BY: [27.57, 53.9],
  MD: [28.86, 47.01],
  LT: [25.28, 54.69],
  LV: [24.11, 56.95],
  EE: [24.75, 59.44],
  RU: [37.62, 55.76],

  // Middle East & Africa
  TR: [28.98, 41.01],
  AE: [55.27, 25.2],
  SA: [46.68, 24.71],
  QA: [51.53, 25.29],
  KW: [47.98, 29.38],
  BH: [50.59, 26.23],
  OM: [58.41, 23.59],
  IL: [34.78, 32.09],
  JO: [35.93, 31.95],
  IQ: [44.37, 33.31],
  IR: [51.39, 35.69],
  EG: [31.24, 30.04],
  MA: [-7.59, 33.57],
  TN: [10.18, 36.81],
  DZ: [3.06, 36.75],
  ZA: [28.05, -26.2],
  NG: [3.38, 6.52],
  KE: [36.82, -1.29],
  GH: [-0.19, 5.6],
  TZ: [39.27, -6.79],
  ET: [38.75, 9.03],
  MU: [57.5, -20.16],
  SC: [55.45, -4.62],
};

export function getCountryCoords(code: string): [number, number] | null {
  const c = (code || '').trim().toUpperCase();
  if (!c || c === 'OTHER' || c === 'UNKNOWN') return null;
  const norm = c === 'UK' ? 'GB' : c;
  return COUNTRY_COORDS[norm] || null;
}
