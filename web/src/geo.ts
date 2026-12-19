export interface LatLon {
  lat: number;
  lon: number;
}

const EARTH_RADIUS_M = 6371008.8;
export const METERS_TO_YARDS = 1.0936132983377078;
export const YARDS_TO_METERS = 1 / METERS_TO_YARDS;
const DEG_TO_RAD = Math.PI / 180;
const RAD_TO_DEG = 180 / Math.PI;

export function distanceMeters(a: LatLon, b: LatLon): number {
  const dLat = (b.lat - a.lat) * DEG_TO_RAD;
  const dLon = (b.lon - a.lon) * DEG_TO_RAD;
  const lat1 = a.lat * DEG_TO_RAD;
  const lat2 = b.lat * DEG_TO_RAD;
  const sinDLat = Math.sin(dLat / 2);
  const sinDLon = Math.sin(dLon / 2);
  const h = Math.min(
    1,
    sinDLat * sinDLat + Math.cos(lat1) * Math.cos(lat2) * sinDLon * sinDLon
  );
  return 2 * EARTH_RADIUS_M * Math.asin(Math.sqrt(h));
}

export function distanceYards(a: LatLon, b: LatLon): number {
  return distanceMeters(a, b) * METERS_TO_YARDS;
}

export function bearingDeg(a: LatLon, b: LatLon): number {
  const p1 = a.lat * DEG_TO_RAD;
  const p2 = b.lat * DEG_TO_RAD;
  const dLon = (b.lon - a.lon) * DEG_TO_RAD;
  const y = Math.sin(dLon) * Math.cos(p2);
  const x =
    Math.cos(p1) * Math.sin(p2) -
    Math.sin(p1) * Math.cos(p2) * Math.cos(dLon);
  return ((Math.atan2(y, x) * RAD_TO_DEG) % 360 + 360) % 360;
}

export function destinationPoint(
  origin: LatLon,
  bearingDegrees: number,
  distMeters: number
): LatLon {
  const brng = bearingDegrees * DEG_TO_RAD;
  const angDist = distMeters / EARTH_RADIUS_M;
  const lat1 = origin.lat * DEG_TO_RAD;
  const lon1 = origin.lon * DEG_TO_RAD;

  const lat2 = Math.asin(
    Math.sin(lat1) * Math.cos(angDist) +
      Math.cos(lat1) * Math.sin(angDist) * Math.cos(brng)
  );
  const lon2 =
    lon1 +
    Math.atan2(
      Math.sin(brng) * Math.sin(angDist) * Math.cos(lat1),
      Math.cos(angDist) - Math.sin(lat1) * Math.sin(lat2)
    );

  return {
    lat: lat2 * RAD_TO_DEG,
    lon: lon2 * RAD_TO_DEG,
  };
}

/**
 * Generates a geodesic ring [lon, lat][] around center at radiusYards.
 */
export function circleRing(
  center: LatLon,
  radiusYards: number,
  steps = 64
): [number, number][] {
  const distM = radiusYards * YARDS_TO_METERS;
  const coords: [number, number][] = [];
  for (let i = 0; i <= steps; i++) {
    const pt = destinationPoint(center, (i / steps) * 360, distM);
    coords.push([pt.lon, pt.lat]);
  }
  return coords;
}

export interface ComputedGreenYardage {
  frontYards?: number;
  centerYards: number;
  backYards?: number;
  hasFrontBack: boolean;
  frontPoint?: LatLon;
  centerPoint: LatLon;
  backPoint?: LatLon;
}

interface Vec2 {
  x: number;
  y: number;
}

function toLocalMeters(origin: LatLon, p: LatLon): Vec2 {
  const metersPerDegLat = EARTH_RADIUS_M * DEG_TO_RAD;
  const metersPerDegLon = metersPerDegLat * Math.cos(origin.lat * DEG_TO_RAD);
  return {
    x: (p.lon - origin.lon) * metersPerDegLon,
    y: (p.lat - origin.lat) * metersPerDegLat,
  };
}

function fromLocalMeters(origin: LatLon, v: Vec2): LatLon {
  const metersPerDegLat = EARTH_RADIUS_M * DEG_TO_RAD;
  const metersPerDegLon = metersPerDegLat * Math.cos(origin.lat * DEG_TO_RAD);
  return {
    lat: origin.lat + v.y / metersPerDegLat,
    lon: origin.lon + v.x / metersPerDegLon,
  };
}

/**
 * Computes dynamic Front / Center / Back yardages and edge points along the
 * line of approach from pos through greenCenter (mirrors internal/golf/yardage.go).
 */
export function computeGreenYardage(
  pos: LatLon,
  greenCenter: LatLon,
  polygon?: LatLon[]
): ComputedGreenYardage {
  const centerM = distanceMeters(pos, greenCenter);
  const res: ComputedGreenYardage = {
    centerYards: Math.round(centerM * METERS_TO_YARDS),
    centerPoint: greenCenter,
    hasFrontBack: false,
  };

  if (!polygon || polygon.length < 3) {
    return res;
  }

  const pLocal = toLocalMeters(greenCenter, pos);
  const dist = Math.hypot(pLocal.x, pLocal.y);
  if (dist < 0.5) {
    let maxR = 0;
    for (const pt of polygon) {
      const v = toLocalMeters(greenCenter, pt);
      maxR = Math.max(maxR, Math.hypot(v.x, v.y));
    }
    return {
      frontYards: 0,
      centerYards: 0,
      backYards: Math.round(maxR * METERS_TO_YARDS),
      hasFrontBack: true,
      frontPoint: greenCenter,
      centerPoint: greenCenter,
    };
  }

  const u: Vec2 = { x: -pLocal.x / dist, y: -pLocal.y / dist };
  const cross = (a: Vec2, b: Vec2) => a.x * b.y - a.y * b.x;
  const dot = (a: Vec2, b: Vec2) => a.x * b.x + a.y * b.y;

  let minT = Infinity;
  let maxT = -Infinity;
  let hits = 0;

  for (let i = 0; i < polygon.length; i++) {
    const a = toLocalMeters(greenCenter, polygon[i]);
    const b = toLocalMeters(greenCenter, polygon[(i + 1) % polygon.length]);
    if (a.x === b.x && a.y === b.y) continue;
    const v: Vec2 = { x: b.x - a.x, y: b.y - a.y };
    const denom = cross(u, v);
    if (Math.abs(denom) < 1e-9) continue;
    const w: Vec2 = { x: a.x - pLocal.x, y: a.y - pLocal.y };
    const t = cross(w, v) / denom;
    const s = cross(w, u) / denom;
    if (s >= -1e-6 && s <= 1 + 1e-6) {
      if (t < minT) minT = t;
      if (t > maxT) maxT = t;
      hits++;
    }
  }

  if (hits < 2 || maxT - minT < 1.0) {
    minT = Infinity;
    maxT = -Infinity;
    for (const pt of polygon) {
      const v = toLocalMeters(greenCenter, pt);
      const proj = dot({ x: v.x - pLocal.x, y: v.y - pLocal.y }, u);
      if (proj < minT) minT = proj;
      if (proj > maxT) maxT = proj;
    }
  }

  if (!Number.isFinite(minT) || !Number.isFinite(maxT)) {
    return res;
  }

  const frontT = Math.max(0, minT);
  const backT = Math.max(frontT, maxT);

  return {
    frontYards: Math.round(frontT * METERS_TO_YARDS),
    centerYards: res.centerYards,
    backYards: Math.round(backT * METERS_TO_YARDS),
    hasFrontBack: true,
    frontPoint: fromLocalMeters(greenCenter, {
      x: pLocal.x + frontT * u.x,
      y: pLocal.y + frontT * u.y,
    }),
    centerPoint: greenCenter,
    backPoint: fromLocalMeters(greenCenter, {
      x: pLocal.x + backT * u.x,
      y: pLocal.y + backT * u.y,
    }),
  };
}
