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

export function midpoint(a: LatLon, b: LatLon): [number, number] {
  return [(a.lon + b.lon) / 2, (a.lat + b.lat) / 2];
}
