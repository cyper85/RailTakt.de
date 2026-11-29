import type { Profile, Run, RunStatus, UnitType } from './api';
import type { Graph, LngLat, Step } from './graph';

// Live-Positionen fahrender Züge. Der Server liefert je Fahrt den Fahrtverlauf
// (Stützpunkte: nach d Metern bei t Spielsekunden); der Browser rechnet daraus
// die aktuelle Position und bewegt den Punkt auf der Strecke.
//
// Der Fahrtverlauf beschreibt die ZUGMITTE. Eisenbahnen halten mittig über der Halteposition
// (meist Bahnsteigmitte), Straßenbahnen mit dem ersten Fahrzeug über ihr (Haltestellenschild) –
// dann steht die Mitte profile.offset Meter dahinter, beim Start auch hinter dem ersten Gleis.

interface Prepared {
  run: Run;
  line: LngLat[];
  cum: number[]; // Entfernung bis zum i-ten Punkt der Linie
  departed: number; // ms (Serverzeit)
  legs: Leg[];
}

/** Abschnitt zwischen zwei Richtungswechseln, für die Darstellung an beiden Enden um das
 *  tatsächliche Gleis verlängert (dort stehen Zugspitze bzw. -ende, wenn die Mitte am Halt ist). */
interface Leg {
  from: number; // Fahrtverlauf-Entfernung (Zugmitte) am Abschnittsbeginn
  to: number;
  back: number; // Länge der Verlängerung vor dem Abschnitt
  line: LngLat[];
  cum: number[];
}

const LEG_EXTENSION = 400; // m – mehr als die halbe Länge des längsten Zuges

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
  // Zeitpunkt des aktuellen Bildes: Kamera und Zeichnen rechnen mit derselben Zeit, sonst
  // stünde der Zug je nach Reihenfolge ein Bild vor oder hinter der Kamera.
  private frameTime: number | null = null;
  gameSpeed = 4;

  constructor(private readonly graph: Graph) {}

  update(runs: Run[], serverTime: string, gameSpeed: number) {
    this.clockOffset = Date.parse(serverTime) - Date.now();
    this.gameSpeed = gameSpeed;
    const next = new Map<number, Prepared>();
    for (const run of runs) {
      const old = this.prepared.get(run.id);
      if (old) {
        // Geometrie behalten (hängt nur am Zuglauf), aber neue Daten übernehmen: Besetzung,
        // Störung und – nach einer Neuplanung – der Fahrtverlauf.
        old.run = run;
        old.departed = Date.parse(run.departed_at);
        next.set(run.id, old);
        continue;
      }
      try {
        const line = this.graph.line(run.route.steps);
        const cum = cumulative(line);
        next.set(run.id, { run, line, cum, departed: Date.parse(run.departed_at), legs: this.buildLegs(run.route.steps) });
      } catch {
        /* Pfade aus einem anderen Import – nicht darstellbar */
      }
    }
    this.prepared = next;
  }

  /**
   * Schnelle Statusmeldung übernehmen (Besetzung, Einnahmen, Störung). Liefert true, wenn ein
   * voller Abruf nötig ist: neue oder beendete Fahrt, oder ein neu geplanter Fahrtverlauf.
   */
  patch(status: RunStatus[]): boolean {
    let reload = status.length !== this.prepared.size;
    for (const s of status) {
      const p = this.prepared.get(s.id);
      if (!p) {
        reload = true;
        continue;
      }
      p.run.on_board = s.on_board;
      p.run.wagons = s.wagons;
      p.run.revenue = s.revenue;
      p.run.broken_since = s.broken_since;
      p.run.fix_price = s.fix_price;
      if (s.arrives_at !== p.run.arrives_at) reload = true;
    }
    return reload;
  }

  /** Zerlegt den Zuglauf an Richtungswechseln und verlängert jeden Abschnitt um das Gleis davor und dahinter. */
  private buildLegs(steps: Step[]): Leg[] {
    const g = this.graph;
    const legs: Leg[] = [];
    let start = 0;
    let from = 0;
    for (let i = 1; i <= steps.length; i++) {
      const reversal = i < steps.length && steps[i].path === steps[i - 1].path && steps[i].dir === -steps[i - 1].dir;
      if (i < steps.length && !reversal) continue;
      const legSteps = steps.slice(start, i);
      const first = legSteps[0];
      const last = legSteps[legSteps.length - 1];
      const behind = this.follow(g.continuations({ path: first.path, dir: first.dir === 1 ? -1 : 1 }));
      const ahead = this.follow(g.continuations(last));
      const backLine = behind.length ? g.line(behind).reverse() : [];
      const mainLine = g.line(legSteps);
      const aheadLine = ahead.length ? g.line(ahead) : [];
      const line = [...backLine.slice(0, -1), ...mainLine, ...aheadLine.slice(1)];
      const cum = cumulative(line);
      const length = g.length(legSteps);
      legs.push({ from, to: from + length, back: backLine.length ? cumulative(backLine).at(-1)! : 0, line, cum });
      from += length;
      start = i;
    }
    return legs;
  }

  /** Folgt dem Gleis ab den gegebenen Fortsetzungen, bis LEG_EXTENSION erreicht ist. */
  private follow(options: Step[]): Step[] {
    const out: Step[] = [];
    const seen = new Set<string>();
    let length = 0;
    while (options.length && length < LEG_EXTENSION) {
      const s = options[0];
      const key = `${s.path}:${s.dir}`;
      if (seen.has(key)) break;
      seen.add(key);
      out.push(s);
      length += this.graph.path(s.path).length;
      options = this.graph.continuations(s);
    }
    return out;
  }

  preparedRuns(): Prepared[] {
    return [...this.prepared.values()];
  }

  get runs(): Run[] {
    return [...this.prepared.values()].map((p) => p.run);
  }

  /** Zeit für das aktuelle Bild festhalten (einmal je Bild aufrufen). */
  beginFrame() {
    this.frameTime = Date.now();
  }

  private now(): number {
    return this.frameTime ?? Date.now();
  }

  /** Spielsekunden seit Abfahrt. */
  gameElapsed(run: Run): number {
    const p = this.prepared.get(run.id);
    if (!p) return 0;
    return ((this.now() + this.clockOffset - p.departed) / 1000) * this.gameSpeed;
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
    if (t < 0 || t >= p.run.profile.duration) return null;
    return pointAt(p.line, p.cum, distanceAt(p.run.profile.points, t));
  }

  /**
   * Fahrtzustand jetzt: Geschwindigkeit (km/h, Spielwelt) und nächster Halt mit Ankunft bzw. –
   * wenn der Zug gerade dort hält – Abfahrt in Echtzeit-Sekunden. null = nicht (mehr) unterwegs.
   */
  motion(runId: number): TrainMotion | null {
    const p = this.prepared.get(runId);
    if (!p) return null;
    const prof = p.run.profile;
    const t = this.gameElapsed(p.run);
    if (t >= prof.duration) return null;
    const d = distanceAt(prof.points, Math.max(0, t));
    const kmh = t < 0 || p.run.broken_since ? 0 : speedAt(prof.points, t) * 3.6;
    const i = prof.halts.findIndex((h) => h.d > d + 1 || h.dep > t);
    if (i < 0) return { kmh, halt: -1, stopped: false, inReal: 0 };
    const h = prof.halts[i];
    const stopped = t >= h.arr && t < h.dep && i < prof.halts.length - 1;
    const inReal = Math.max(0, ((stopped ? h.dep : h.arr) - t) / this.gameSpeed);
    return { kmh, halt: i, stopped, inReal };
  }

  positions(): TrainPosition[] {
    const out: TrainPosition[] = [];
    for (const p of this.prepared.values()) {
      const t = this.gameElapsed(p.run);
      const prof = p.run.profile;
      if (t >= prof.duration) continue; // angekommen – verschwindet ins Inventar
      if (t < 0) continue; // wartet noch auf die Abfahrt (Trasse belegt)
      const d = distanceAt(prof.points, t);
      const nextHalt = prof.halts.findIndex((h) => h.d > d + 1 || h.dep > t);
      out.push({ run: p.run, coord: pointAt(p.line, p.cum, d), nextHalt: Math.max(nextHalt, 0), gameElapsed: t });
    }
    return out;
  }
}

export interface TrainMotion {
  kmh: number;
  halt: number; // Index in run.halt_names, -1 = keiner mehr
  stopped: boolean; // hält gerade an diesem Halt
  inReal: number; // Echtzeit-Sekunden bis zur Ankunft dort (bzw. bis zur Abfahrt, wenn stopped)
}

/** Geschwindigkeit (m/s) zur Spielzeit t: Steigung zwischen den umgebenden Stützpunkten. */
function speedAt(points: { d: number; t: number }[], t: number): number {
  let lo = 0;
  let hi = points.length - 1;
  if (hi < 1 || t <= points[0].t || t >= points[hi].t) return 0;
  while (hi - lo > 1) {
    const mid = (lo + hi) >> 1;
    if (points[mid].t <= t) lo = mid;
    else hi = mid;
  }
  const a = points[lo];
  const b = points[hi];
  return b.t > a.t ? Math.max(0, (b.d - a.d) / (b.t - a.t)) : 0;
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

function cumulative(line: LngLat[]): number[] {
  const cum = [0];
  for (let i = 1; i < line.length; i++) cum.push(cum[i - 1] + distance(line[i - 1], line[i]));
  return cum;
}

function pointAt(line: LngLat[], cum: number[], d: number): LngLat {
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

// ── Draufsicht: einzelne Fahrzeuge entlang des Gleises ───────────────────────

export interface UnitPlacement {
  runId: number;
  own: boolean;
  image: string;
  coord: LngLat; // Mitte des Fahrzeugs
  front: LngLat; // Ende, zu dem die Grafik zeigt (rechte Seite der SVG)
  rear: LngLat;
  widthM: number;
  lengthM: number;
}

const COUPLING_GAP = 0.6; // m zwischen zwei Fahrzeugen (Teile eines Gelenkwagens: kein Abstand)

/** Gehört das Teil zum Fahrzeug davor (Mittel- oder Endteil eines Gelenkwagens)? */
const joinsPrevious = (u: UnitType) => u.part === 'mitte' || u.part === 'ende';

/** Reihenfolge der Fahrzeuge an der Stelle d (k Richtungswechsel schon gefahren).
 *  Mit Führerstand an beiden Enden dreht sich der Zug einfach um. Sonst (Lok + Wagen) entweder
 *  Umsetzen (die Lok fährt ans andere Ende, profile.arounds) oder Schieben (Lok bleibt hinten –
 *  Rangierfahrt ins Anschlussgleis, siehe game/push.go); ältere Profile ohne „arounds“: jede Wende
 *  ist ein Umsetzen. gaps[i]: Abstand hinter order[i]; turned: Zug läuft rückwärts (Gelenkteile drehen). */
function orderAt(units: UnitType[], prof: Profile, k: number, d: number): { order: UnitType[]; gaps: number[]; turned: boolean } {
  const first = units[0];
  const last = units[units.length - 1];
  const cabBothEnds = first.kind !== 'car' && first.cab_ends !== 'none' && last.kind !== 'car' && !last.cab_ends;
  // Reihenfolge als Indizes in units – so bleiben Gelenke erkennbar, egal wie herum
  let order = units.map((_, i) => i);
  let turned = false;
  const reverse = () => {
    order = [...order].reverse();
    turned = !turned;
  };
  const runAround = () => {
    const locos = order.filter((i) => units[i].kind === 'loco');
    order = [...locos, ...order.filter((i) => units[i].kind !== 'loco')];
  };
  if (cabBothEnds) {
    // Wendezug bzw. Triebzug: umgedreht, wenn er so ankam bzw. am Start gewendet hat (Steuerwagen vorn)
    if (!!prof.flip_start !== (k % 2 === 1)) reverse();
  } else {
    const legacy = !('arounds' in prof);
    if (prof.push_start) reverse(); // Lok hinten
    const events: { at: number; kind: 0 | 1 }[] = (prof.reversals ?? []).slice(0, k).map((at) => ({ at, kind: 0 }));
    for (const at of legacy ? events.map((e) => e.at) : (prof.arounds ?? []).filter((a) => a <= d)) events.push({ at, kind: 1 });
    events.sort((a, b) => a.at - b.at || a.kind - b.kind); // an derselben Stelle erst wenden, dann umsetzen
    for (const e of events) {
      if (e.kind === 0) reverse();
      else runAround();
    }
    turned = false; // Lok und Wagen haben keine Fahrtrichtung in der Grafik
  }
  const list = order.map((i) => units[i]);
  // Kein Abstand zwischen zwei Teilen desselben Gelenkwagens (Nachbarn in units, das hintere hängt am vorderen)
  const gaps = order.map((i, n) => {
    const j = order[n + 1];
    if (j === undefined) return 0;
    return Math.abs(i - j) === 1 && joinsPrevious(units[Math.max(i, j)]) ? 0 : COUPLING_GAP;
  });
  return { order: list, gaps, turned };
}

/** Fahrzeuge, deren Grafik eine Richtung hat (Führerstand nur vorne, Tender hinten). */
export const directional = (u: UnitType) => u.kind === 'control' || u.traction === 'steam';

export function placeUnits(live: LiveTrains, catalog: Map<string, UnitType>, ownPlayer: number | undefined): UnitPlacement[] {
  const out: UnitPlacement[] = [];
  for (const p of live.preparedRuns()) {
    const units = p.run.composition.map((id) => catalog.get(id)).filter((u): u is UnitType => !!u);
    if (!units.length) continue;
    const t = live.gameElapsed(p.run);
    if (t >= p.run.profile.duration) continue;
    const d = distanceAt(p.run.profile.points, t); // Position der Zugmitte
    // Abschnitt (zwischen Richtungswechseln), in dem die Zugmitte gerade ist. Am Wendepunkt
    // selbst gehört sie noch zum alten Abschnitt, bis sie ihn wieder verlässt.
    let k = p.legs.findIndex((leg) => d < leg.to - 0.01);
    if (k < 0) k = p.legs.length - 1;
    const leg = p.legs[k];
    const { order, gaps, turned } = orderAt(units, p.run.profile, k, d);
    // Spitze eine halbe Zuglänge vor der Mitte – auf der verlängerten Abschnittslinie gemessen. Wie
    // beim Server ohne Kupplungsabstände (die hängen hinten an), sonst stünde das erste Fahrzeug
    // einer Straßenbahn nicht genau über der Halteposition.
    const bodyLength = order.reduce((s, u) => s + u.length_m, 0);
    const head = d - leg.from + leg.back + bodyLength / 2;
    let offset = 0;
    order.forEach((u, i) => {
      const center = head - offset - u.length_m / 2;
      const a = pointAt(leg.line, leg.cum, center - u.length_m / 2);
      const b = pointAt(leg.line, leg.cum, center + u.length_m / 2);
      // Gelenkteile drehen mit dem Zug (Kopf- und Endteile haben eine Richtung); sonst nur
      // gerichtete Fahrzeuge in der hinteren Zughälfte (Steuerwagen, Tender).
      const flip = u.part ? turned : directional(u) && i > 0 && i >= order.length / 2;
      out.push({
        runId: p.run.id,
        own: p.run.player_id === ownPlayer,
        image: u.image,
        coord: pointAt(leg.line, leg.cum, center),
        front: flip ? a : b,
        rear: flip ? b : a,
        widthM: u.width_m,
        lengthM: u.length_m,
      });
      offset += u.length_m + gaps[i];
    });
  }
  return out;
}
