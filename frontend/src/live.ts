import type { Run } from './api';
import type { Graph, LngLat } from './graph';

// Live-Positionen fahrender Züge. Der Server liefert je Fahrt den Fahrtverlauf
// (Stützpunkte: nach d Metern bei t Spielsekunden); der Browser rechnet daraus
// die aktuelle Position und bewegt den Punkt auf der Strecke.

interface Prepared {
  run: Run;
  line: LngLat[];
  cum: number[]; // Entfernung bis zum i-ten Punkt der Linie
  departed: number; // ms (Serverzeit)
}

export interface TrainPosition {
  run: Run;
  coord: LngLat;
  /** Nächster Halt (Index in run.halt_names) und Ankunft in Spielsekunden ab Abfahrt. */
  nextHalt: number;
  gameElapsed: number;
}

const R = 6371008.8;
const rad = (d: number) => (d * Math.PI) / 180;
function distance(a: LngLat, b: LngLat): number {
  const dLat = rad(b[1] - a[1]);
  const dLon = rad(b[0] - a[0]);
  const h = Math.sin(dLat / 2) ** 2 + Math.cos(rad(a[1])) * Math.cos(rad(b[1])) * Math.sin(dLon / 2) ** 2;
  return 2 * R * Math.asin(Math.sqrt(h));
}

export class LiveTrains {
  private prepared = new Map<number, Prepared>();
  private clockOffset = 0; // Serverzeit − Browserzeit (ms)
  gameSpeed = 4;

  constructor(private readonly graph: Graph) {}

  update(runs: Run[], serverTime: string, gameSpeed: number) {
    this.clockOffset = Date.parse(serverTime) - Date.now();
    this.gameSpeed = gameSpeed;
    const next = new Map<number, Prepared>();
    for (const run of runs) {
      const old = this.prepared.get(run.id);
      if (old) {
        next.set(run.id, old);
        continue;
      }
      try {
        const line = this.graph.line(run.route.steps);
        const cum = [0];
        for (let i = 1; i < line.length; i++) cum.push(cum[i - 1] + distance(line[i - 1], line[i]));
        next.set(run.id, { run, line, cum, departed: Date.parse(run.departed_at) });
      } catch {
        /* Pfade aus einem anderen Import – nicht darstellbar */
      }
    }
    this.prepared = next;
  }

  get runs(): Run[] {
    return [...this.prepared.values()].map((p) => p.run);
  }

  /** Spielsekunden seit Abfahrt. */
  gameElapsed(run: Run): number {
    const p = this.prepared.get(run.id);
    if (!p) return 0;
    return ((Date.now() + this.clockOffset - p.departed) / 1000) * this.gameSpeed;
  }

  /** Verbleibende Echtzeit bis zur Ankunft (s). */
  remainingReal(run: Run): number {
    return Math.max(0, (Date.parse(run.arrives_at) - Date.now() - this.clockOffset) / 1000);
  }

  /** Aktuelle Position eines einzelnen Zuges (für die Verfolgen-Kamera, jedes Bild). */
  positionOf(runId: number): LngLat | null {
    const p = this.prepared.get(runId);
    if (!p) return null;
    const t = this.gameElapsed(p.run);
    if (t >= p.run.profile.duration) return null;
    return pointAt(p.line, p.cum, distanceAt(p.run.profile.points, t));
  }

  positions(): TrainPosition[] {
    const out: TrainPosition[] = [];
    for (const p of this.prepared.values()) {
      const t = this.gameElapsed(p.run);
      const prof = p.run.profile;
      if (t >= prof.duration) continue; // angekommen – verschwindet ins Inventar
      const d = distanceAt(prof.points, t);
      const nextHalt = prof.halts.findIndex((h) => h.d > d + 1 || h.dep > t);
      out.push({ run: p.run, coord: pointAt(p.line, p.cum, d), nextHalt: Math.max(nextHalt, 0), gameElapsed: t });
    }
    return out;
  }
}

/** Zurückgelegte Strecke zur Spielzeit t (lineare Interpolation zwischen Stützpunkten). */
function distanceAt(points: { d: number; t: number }[], t: number): number {
  let lo = 0;
  let hi = points.length - 1;
  if (t <= points[0].t) return points[0].d;
  if (t >= points[hi].t) return points[hi].d;
  while (hi - lo > 1) {
    const mid = (lo + hi) >> 1;
    if (points[mid].t <= t) lo = mid;
    else hi = mid;
  }
  const a = points[lo];
  const b = points[hi];
  return b.t === a.t ? a.d : a.d + ((b.d - a.d) * (t - a.t)) / (b.t - a.t);
}

function pointAt(line: LngLat[], cum: number[], d: number): LngLat {
  let lo = 0;
  let hi = cum.length - 1;
  if (d >= cum[hi]) return line[hi];
  while (hi - lo > 1) {
    const mid = (lo + hi) >> 1;
    if (cum[mid] <= d) lo = mid;
    else hi = mid;
  }
  const f = cum[hi] === cum[lo] ? 0 : (d - cum[lo]) / (cum[hi] - cum[lo]);
  return [line[lo][0] + f * (line[hi][0] - line[lo][0]), line[lo][1] + f * (line[hi][1] - line[lo][1])];
}
