// Geometrie auf WGS84-Koordinaten [lon, lat] (wie internal/geo im Server).
import type { LngLat } from './graph';

const R = 6371008.8; // mittlerer Erdradius in Metern
const rad = (d: number) => (d * Math.PI) / 180;

/** Entfernung zweier Punkte in Metern (Haversine). */
export function distance(a: LngLat, b: LngLat): number {
  const dLat = rad(b[1] - a[1]);
  const dLon = rad(b[0] - a[0]);
  const h = Math.sin(dLat / 2) ** 2 + Math.cos(rad(a[1])) * Math.cos(rad(b[1])) * Math.sin(dLon / 2) ** 2;
  return 2 * R * Math.asin(Math.sqrt(h));
}

/** Entfernung ab Linienanfang bis zu jedem Punkt der Linie (m). */
export function cumulative(line: LngLat[]): number[] {
  const cum = [0];
  for (let i = 1; i < line.length; i++) cum.push(cum[i - 1] + distance(line[i - 1], line[i]));
  return cum;
}

/** Punkt nach d Metern entlang der Linie (cum aus cumulative; davor der Anfang, dahinter das Ende). */
export function pointAt(line: LngLat[], cum: number[], d: number): LngLat {
  let lo = 0;
  let hi = cum.length - 1;
  if (d >= cum[hi]) return line[hi];
  if (d <= 0) return line[0];
  while (hi - lo > 1) {
    const mid = (lo + hi) >> 1;
    if (cum[mid] <= d) lo = mid;
    else hi = mid;
  }
  const f = cum[hi] === cum[lo] ? 0 : (d - cum[lo]) / (cum[hi] - cum[lo]);
  return [line[lo][0] + f * (line[hi][0] - line[lo][0]), line[lo][1] + f * (line[hi][1] - line[lo][1])];
}

/** Punkt nach d Metern entlang der Linie (ohne vorberechnete Abstände). */
export const pointAfter = (line: LngLat[], d: number): LngLat => pointAt(line, cumulative(line), d);

/** Punkt bei Anteil f (0…1) der Linienlänge. */
export function pointAlong(line: LngLat[], f: number): LngLat {
  const cum = cumulative(line);
  return pointAt(line, cum, cum[cum.length - 1] * f);
}

/** Nächstgelegener Punkt der Linie zu p (örtlich eben gerechnet); undefined, wenn weiter als maxDist Meter. */
export function nearestOnLine(line: LngLat[], p: LngLat, maxDist = 100): LngLat | undefined {
  const k = Math.cos(rad(p[1]));
  let best: LngLat | undefined;
  let bestD = Infinity;
  for (let i = 0; i + 1 < line.length; i++) {
    const [ax, ay] = [(line[i][0] - p[0]) * k, line[i][1] - p[1]];
    const [bx, by] = [(line[i + 1][0] - p[0]) * k, line[i + 1][1] - p[1]];
    const [dx, dy] = [bx - ax, by - ay];
    const l2 = dx * dx + dy * dy;
    const t = l2 ? Math.max(0, Math.min(1, -(ax * dx + ay * dy) / l2)) : 0;
    const [x, y] = [ax + t * dx, ay + t * dy];
    const d = x * x + y * y;
    if (d < bestD) {
      bestD = d;
      best = [p[0] + x / k, p[1] + y];
    }
  }
  if (line.length === 1) best = line[0];
  return best && distance(best, p) <= maxDist ? best : undefined;
}
