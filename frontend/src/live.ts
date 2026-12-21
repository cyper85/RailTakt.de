import type { Profile, Run, RunStatus, UnitType } from './api';
import type { Graph, LngLat, Step } from './graph';
import { cumulative, pointAt } from './geo';
import { ServerClock } from './clock';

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


export class LiveTrains {
  private prepared = new Map<number, Prepared>();
  // Fahrten, die der Server nicht liefert (älterer Netzstand) oder die sich nicht zeichnen lassen – sonst
  // fragte jede Statusmeldung sie erneut an.
  private skipped = new Set<number>();
  private clock = new ServerClock(); // Abstand zur Serveruhr (clock.ts)
  // Zeitpunkt des aktuellen Bildes: Kamera und Zeichnen rechnen mit derselben Zeit, sonst
  // stünde der Zug je nach Reihenfolge ein Bild vor oder hinter der Kamera.
  private frameTime: number | null = null;
  private frameOffset = 0;
  gameSpeed = 4;

  constructor(private readonly graph: Graph) {}

  /** sent/received: Browserzeit beim Senden der Anfrage und beim Empfang der Antwort (für die Uhr). */
  update(runs: Run[], serverTime: string, gameSpeed: number, sent: number, received: number) {
    this.clock.add(Date.parse(serverTime), sent, received);
    this.gameSpeed = gameSpeed;
    const next = new Map<number, Prepared>();
    for (const run of runs) this.prepare(run, next);
    this.prepared = next;
  }

  /** Einzeln nachgeladene Fahrten (ids: angefragt) übernehmen; was nicht kam, gilt als nicht darstellbar. */
  merge(runs: Run[], ids: number[], serverTime: string, gameSpeed: number, sent: number, received: number) {
    this.clock.add(Date.parse(serverTime), sent, received);
    this.gameSpeed = gameSpeed;
    for (const run of runs) this.prepare(run, this.prepared);
    for (const id of ids) if (!this.prepared.has(id)) this.skipped.add(id);
  }

  private prepare(run: Run, into: Map<number, Prepared>) {
    const old = this.prepared.get(run.id);
    if (old) {
      // Geometrie behalten (hängt nur am Zuglauf), aber neue Daten übernehmen: Besetzung,
      // Störung und – nach einer Neuplanung – der Fahrtverlauf.
      old.run = run;
      old.departed = Date.parse(run.departed_at);
      into.set(run.id, old);
      return;
    }
    try {
      const line = this.graph.line(run.route.steps);
      const cum = cumulative(line);
      into.set(run.id, { run, line, cum, departed: Date.parse(run.departed_at), legs: this.buildLegs(run.route.steps) });
    } catch {
      this.skipped.add(run.id); // Pfade aus einem anderen Import – nicht darstellbar
    }
  }

  /**
   * Schnelle Statusmeldung übernehmen (Besetzung, Einnahmen, Störung). Beendete Fahrten fallen weg.
   * fetch: nachzuladende Fahrten – neue und neu geplante (andere Ankunft); nur sie, nicht alle (alle
   * Fahrten samt Fahrkurve sind mehrere MB). ended: Es ist eine Fahrt weggefallen.
   */
  patch(status: RunStatus[]): { fetch: number[]; ended: boolean } {
    const fetch: number[] = [];
    const current = new Set<number>();
    for (const s of status) {
      current.add(s.id);
      const p = this.prepared.get(s.id);
      if (!p) {
        if (!this.skipped.has(s.id)) fetch.push(s.id);
        continue;
      }
      p.run.on_board = s.on_board;
      p.run.wagons = s.wagons;
      if (s.revenue !== undefined) p.run.revenue = s.revenue; // nur bei eigenen Fahrten
      p.run.broken_since = s.broken_since;
      p.run.fix_price = s.fix_price;
      if (s.arrives_at !== p.run.arrives_at) fetch.push(s.id);
    }
    let ended = false;
    for (const id of [...this.prepared.keys()]) {
      if (!current.has(id)) {
        this.prepared.delete(id);
        ended = true;
      }
    }
    for (const id of [...this.skipped]) if (!current.has(id)) this.skipped.delete(id);
    return { fetch, ended };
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
      options = this.graph.continuations(s, false); // keine Kacheln für fremde Zugspitzen nachladen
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
    this.frameOffset = this.clock.offset(this.frameTime);
  }

  /** Serverzeit (ms) des aktuellen Bildes. */
  private now(): number {
    if (this.frameTime !== null) return this.frameTime + this.frameOffset;
    const t = Date.now();
    return t + this.clock.offset(t);
  }

  /** Spielsekunden seit Abfahrt. */
  gameElapsed(run: Run): number {
    const p = this.prepared.get(run.id);
    if (!p) return 0;
    return ((this.now() - p.departed) / 1000) * this.gameSpeed;
  }

  /** Verbleibende Echtzeit bis zur Ankunft (s). */
  remainingReal(run: Run): number {
    const t = Date.now();
    return Math.max(0, (Date.parse(run.arrives_at) - t - this.clock.offset(t)) / 1000);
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
  beam?: LngLat[]; // Schwebebahn: Träger über dem Fahrzeug (entlang des Gleises)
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

/** Zeigt das gerichtete Fahrzeug list[i] nach hinten (Zugende)? Steuerwagen richten sich nach ihren
 *  Nachbarn: der Führerstand zeigt weg von den eigenen Wagen – an einem Zugende nach außen, in einer
 *  Doppeltraktion (Lok + Wagen + Steuerwagen + Lok + …) zur Lok des anderen Zugteils. Sonst
 *  (Dampflok mit Tender, unklare Nachbarn) zählt die Zughälfte. */
export function facesRear(list: (UnitType | undefined)[], i: number): boolean {
  const u = list[i];
  if (!u || !directional(u)) return false;
  if (u.kind === 'control' && list.length > 1) {
    if (i === 0) return false;
    if (i === list.length - 1) return true;
    const prevCar = list[i - 1]?.kind === 'car';
    const nextCar = list[i + 1]?.kind === 'car';
    if (prevCar !== nextCar) return prevCar;
  }
  return i > 0 && i >= list.length / 2;
}

/** Punkte des Schwebebahn-Trägers über einem Fahrzeug: entlang des Gleises, so lang wie das Fahrzeug –
 *  davor und dahinter ist das Netzgleis selbst zu sehen (übereinander gezeichnet sähe es dunkler aus). */
function beamAt(line: LngLat[], cum: number[], center: number, length: number): LngLat[] {
  const half = length / 2;
  const n = Math.max(2, Math.ceil((2 * half) / 3));
  return Array.from({ length: n + 1 }, (_, i) => pointAt(line, cum, center - half + (2 * half * i) / n));
}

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
      // gerichtete Fahrzeuge (Steuerwagen, Tender), die nach hinten zeigen.
      const flip = u.part ? turned : facesRear(order, i);
      out.push({
        runId: p.run.id,
        own: p.run.player_id === ownPlayer,
        image: u.image,
        coord: pointAt(leg.line, leg.cum, center),
        front: flip ? a : b,
        rear: flip ? b : a,
        widthM: u.width_m,
        lengthM: u.length_m,
        beam: u.railways.includes('monorail') ? beamAt(leg.line, leg.cum, center, u.length_m) : undefined,
      });
      offset += u.length_m + gaps[i];
    });
  }
  return out;
}
