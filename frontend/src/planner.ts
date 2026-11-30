import { stepKey, type Graph, type LngLat, type Step, type StopInfo, type Zone } from './graph';

/** Zustand eines Zuglaufs in Planung. Positionen wie im Backend:
 *  0 = Startknoten, i = Knoten am Ende von steps[i-1]. */
interface Snapshot {
  steps: Step[];
  halts: number[];
  anyTrack: number[];
  anyPass: number[];
}

export interface StopAlong {
  pos: number;
  stop: StopInfo;
  inZone: boolean;
}

/** Eine farbige Option auf der Karte: Schritte, die angehängt werden, und eine Vorschau. */
export interface LineChoice {
  append: Step[];
  preview: Step[];
  side?: string; // führen mehrere Gleise in dieselbe Richtung: welches (in Fahrtrichtung), z. B. „rechtes Gleis“
  track?: string; // Durchfahrt durch einen Bahnhofsbereich: über welches Gleis, z. B. „über Gleis 2“
  anyPass?: boolean; // Durchfahrt mit beliebigem Gleis: der Betrieb nimmt das freie
}

/** Bis zu so vielen Wegen je Ausfahrt bietet der Planer die Gleiswahl beim Durchfahren direkt an;
 *  bei mehr (große Bahnhöfe) gibt es „Weg selbst wählen“ (Weiche für Weiche). */
export const MAX_TRACK_CHOICES = 4;

/** Halt in einem Bahnhofsbereich. */
export interface HaltChoice {
  stop: StopInfo;
  path: Step[];
  anyTrack: boolean;
}

/** Was an der Spitze des Zuglaufs gerade zu entscheiden ist. */
export type View =
  | { mode: 'open'; lines: LineChoice[]; canReverse: boolean }
  | { mode: 'zoneEntry'; zone: Zone; lines: LineChoice[]; halts: HaltChoice[]; many: boolean }
  | { mode: 'zoneHalt'; zone: Zone; lines: LineChoice[]; stop: StopInfo; many: boolean }
  | { mode: 'zoneStart'; zone: Zone; lines: LineChoice[]; many: boolean }
  // Weg im Bahnhofsbereich selbst wählen: Weiche für Weiche wie auf freier Strecke
  | { mode: 'manual'; zone: Zone; lines: LineChoice[]; canReverse: boolean; stop?: StopInfo };

const MAX_AUTO_STEPS = 5000;
const PREVIEW_LENGTH = 30000;

export class Planner {
  steps: Step[] = [];
  halts = new Set<number>();
  anyTrack = new Set<number>();
  /** Einfahrtspositionen von Durchfahrten mit beliebigem Gleis (siehe network.Route.AnyPass). */
  anyPass = new Set<number>();
  startNode: number | null = null;
  /** Bahnhofsbereich, in dem der Spieler den Weg gerade selbst wählt (Weiche für Weiche). */
  manualZone: number | null = null;
  /** Bereiche, durch die der Weg selbst gewählt wurde (dort zeigt die Liste alle Halte zum Ankreuzen). */
  manualZones = new Set<number>();
  /** Gespeicherter Zuglauf, der gerade nachbearbeitet wird (null = Neuplanung). */
  editing: { id: number; name: string; locked: boolean } | null = null; // locked: steckt im Umlauf, nur als Variante speicherbar
  private history: Snapshot[] = [];

  constructor(private readonly graph: Graph) {}

  get started(): boolean {
    return this.startNode !== null;
  }

  /** Knoten an der Spitze des Zuglaufs (dort wird als Nächstes entschieden). */
  get tipNode(): number | null {
    const tip = this.steps.at(-1);
    return tip ? this.graph.exit(tip) : this.startNode;
  }

  nodeAt(pos: number): number {
    if (this.steps.length === 0) return this.startNode!;
    return pos === 0 ? this.graph.entry(this.steps[0]) : this.graph.exit(this.steps[pos - 1]);
  }

  /** Was ist an der Spitze zu entscheiden? (Bei Zonen inklusive Wegsuche.) */
  view(): View | null {
    if (this.startNode === null) return null;
    const g = this.graph;
    const tip = this.steps.at(-1);

    // Weg im Bahnhofsbereich selbst wählen: solange die Spitze im Bereich steht
    const tipNode = tip ? g.exit(tip) : this.startNode;
    const here = g.zoneOf(tipNode);
    if (this.manualZone !== null && here?.id === this.manualZone) {
      const lines = (tip ? g.continuations(tip) : g.departures(this.startNode)).map((s) => this.stepChoice(s));
      return { mode: 'manual', zone: here, lines, canReverse: !!tip && g.canReverse(tipNode), stop: g.stopAt(tipNode) };
    }
    if (this.manualZone !== null) this.manualZone = null; // Bereich verlassen

    if (!tip) {
      const zone = g.zoneOf(this.startNode);
      if (zone) {
        const ex = this.exitChoices(zone, g.departures(this.startNode));
        return { mode: 'zoneStart', zone, lines: ex.lines, many: ex.many };
      }
      return { mode: 'open', lines: g.departures(this.startNode).map((s) => this.stepChoice(s)), canReverse: false };
    }

    const node = g.exit(tip);
    const zone = g.zoneOf(node);
    if (zone && zone.paths.has(tip.path)) {
      // Innerhalb einer Zone steht die Spitze nur nach "Halt wählen" – also am Halt.
      const ex = this.exitChoices(zone, g.departuresAfterHalt(tip));
      return { mode: 'zoneHalt', zone, stop: g.stopAt(node)!, lines: ex.lines, many: ex.many };
    }
    if (zone) {
      const starts = g.continuations(tip);
      const ex = this.exitChoices(zone, starts, true);
      return { mode: 'zoneEntry', zone, lines: ex.lines, halts: this.haltChoices(zone, starts), many: ex.many };
    }
    return {
      mode: 'open',
      lines: g.continuations(tip).map((s) => this.stepChoice(s)),
      canReverse: g.canReverse(node),
    };
  }

  private stepChoice(s: Step): LineChoice {
    return { append: [s], preview: [s, ...this.follow(s, PREVIEW_LENGTH)] };
  }

  /** Ausfahrten aus einer Zone: je Ausfahrtsgleis eine Option (der Weg durch die Weichen bis
   *  dorthin ist der kürzeste). Führen mehrere Ausfahrtsgleise zum selben Ziel – etwa die beiden
   *  Gleise einer zweigleisigen Strecke –, wird angegeben, welches rechts bzw. links liegt; das
   *  rechte steht vorn. Früher wurden sie zusammengefasst, dann landete man aber u. U. auf dem
   *  Gegengleis (die Trassenbuchung unterscheidet die Richtung). */
  /** pass: Durchfahrt ohne Halt (dann gibt es auch „Gleis egal“). */
  private exitChoices(zone: Zone, starts: Step[], pass = false): { lines: LineChoice[]; many: boolean } {
    const g = this.graph;
    let many = false;
    type Opt = { choice: LineChoice; cost: number; deadEnd: boolean; dest: string; rank?: number };
    const best = new Map<string, Opt>();
    for (const { path } of g.zoneExits(zone, starts)) {
      const preview = [...path, ...this.follow(path[path.length - 1], PREVIEW_LENGTH)];
      const end = preview[preview.length - 1];
      // Auch Ausfahrten, die gleich wieder in denselben Bereich führen (der Bereich umschließt ein
      // Gleisstück, z. B. am Paradiesbahnhof), sind echte Wege – nicht verwerfen.
      const next = g.entersZone(end);
      const dest = next ? `zone:${next.id}` : `node:${g.exit(end)}`;
      const exit = path[path.length - 1];
      const key = `${dest}|${exit.path}:${exit.dir}`;
      const cost = g.pathCost(path);
      const deadEnd = !next && g.continuations(end).length === 0;
      const old = best.get(key);
      if (!old || cost < old.cost) best.set(key, { choice: { append: path, preview }, cost, deadEnd, dest });
    }
    const opts = [...best.values()];
    // Gleise mit demselben Ziel: rechts/links in Fahrtrichtung bestimmen
    const byDest = new Map<string, Opt[]>();
    for (const o of opts) byDest.set(o.dest, [...(byDest.get(o.dest) ?? []), o]);
    const groupCost = new Map<string, number>();
    for (const [dest, group] of byDest) {
      groupCost.set(dest, Math.min(...group.map((o) => o.cost)));
      // Schleifen zurück in denselben Bereich: „rechts/links“ wäre irreführend
      if (group.length < 2 || dest === `zone:${zone.id}`) continue;
      const from = g.coords(group[0].choice.append[0])[0]; // Einfahrt in den Bereich
      // 150 m hinter der Ausfahrt aus dem Bereich
      const ahead = group.map((o) => pointAfter(g.line(o.choice.preview), g.length(o.choice.append) + 150));
      const mid: LngLat = [ahead.reduce((s, p) => s + p[0], 0) / ahead.length, ahead.reduce((s, p) => s + p[1], 0) / ahead.length];
      const k = Math.cos((from[1] * Math.PI) / 180);
      const dx = (mid[0] - from[0]) * k;
      const dy = mid[1] - from[1];
      // nach Lage quer zur Fahrtrichtung ordnen: negativ = rechts
      const lateral = group.map((o, i) => ({ o, x: dx * (ahead[i][1] - mid[1]) - dy * (ahead[i][0] - mid[0]) * k }));
      lateral.sort((a, b) => a.x - b.x);
      lateral.forEach(({ o }, i) => {
        o.rank = i;
        o.choice.side =
          lateral.length === 2
            ? i === 0 ? 'rechtes Gleis' : 'linkes Gleis'
            : i === 0 ? 'ganz rechts' : i === lateral.length - 1 ? 'ganz links' : `${i + 1}. Gleis von rechts`;
      });
    }
    const sideRank = (o: Opt) => o.rank ?? 0;
    const sorted = opts
      .sort(
        (a, b) =>
          Number(a.deadEnd) - Number(b.deadEnd) ||
          groupCost.get(a.dest)! - groupCost.get(b.dest)! ||
          a.dest.localeCompare(b.dest) ||
          sideRank(a) - sideRank(b),
      )
      .map((x) => x.choice);
    // Gleiswahl beim Durchfahren: führen mehrere Gleise des Bereichs zur selben Ausfahrt (Überholgleis,
    // Bahnsteiggleise), je Gleis eine Option – bei zu vielen nur der kürzeste Weg (dann „Weg selbst wählen“).
    const out: LineChoice[] = [];
    for (const c of sorted) {
      const exit = c.append[c.append.length - 1];
      const maxCost = g.pathCost(c.append) * 1.6 + 400;
      const routes = g.zoneRoutesTo(zone, starts, exit, maxCost, MAX_TRACK_CHOICES);
      if (routes.length < 2) {
        out.push(c);
        continue;
      }
      if (routes.length > MAX_TRACK_CHOICES) {
        many = true;
        out.push(c);
        continue;
      }
      const tail = c.preview.slice(c.append.length);
      if (pass) {
        // Gleis egal: geplant ist der kürzeste Weg, der Betrieb nimmt das freie Gleis
        out.push({ append: routes[0], preview: [...routes[0], ...tail], side: c.side, track: 'Gleis egal – der Betrieb nimmt das freie', anyPass: true });
      }
      const labels = routes.map((r) => this.trackLabel(zone, r));
      routes.forEach((r, i) => {
        const dup = labels.filter((l) => l === labels[i]).length > 1;
        out.push({ append: r, preview: [...r, ...tail], side: c.side, track: dup ? `${labels[i]} (${i + 1})` : labels[i] });
      });
    }
    return { lines: out, many };
  }

  /** „über Gleis 2“ bzw. „über Gleis ohne Bahnsteig“: Halteposition(en), die der Weg im Bereich passiert. */
  private trackLabel(zone: Zone, route: Step[]): string {
    const tracks: string[] = [];
    for (const s of route) {
      const node = this.graph.exit(s);
      const stop = zone.nodes.has(node) ? this.graph.stopAt(node) : undefined;
      if (stop) tracks.push(stop.trackRef ? `Gleis ${stop.trackRef}` : stop.station);
    }
    return tracks.length ? `über ${[...new Set(tracks)].join(', ')}` : 'über Gleis ohne Bahnsteig (Überholgleis)';
  }

  /** Weg im Bahnhofsbereich selbst wählen (an jeder Weiche) – bzw. zurück zur Auswahl. */
  setManual(on: boolean) {
    const v = this.view();
    if (!v || !('zone' in v)) return;
    this.manualZone = on ? v.zone.id : null;
    if (on) this.manualZones.add(v.zone.id);
  }

  private haltChoices(zone: Zone, starts: Step[]): HaltChoice[] {
    const out: HaltChoice[] = [];
    const bestPerStation = new Map<string, HaltChoice>();
    for (const [node, path] of this.graph.zoneHalts(zone, starts)) {
      const stop = this.graph.stopAt(node)!;
      out.push({ stop, path, anyTrack: false });
      const best = bestPerStation.get(stop.station);
      if (!best || this.graph.pathCost(path) < this.graph.pathCost(best.path)) {
        bestPerStation.set(stop.station, { stop, path, anyTrack: true });
      }
    }
    out.sort(
      (a, b) =>
        a.stop.station.localeCompare(b.stop.station, 'de') ||
        (a.stop.trackRef ?? '').localeCompare(b.stop.trackRef ?? '', 'de', { numeric: true }),
    );
    // "Beliebiges Gleis" nur anbieten, wenn eine Station mehrere Gleise hat.
    const counts = new Map<string, number>();
    for (const h of out) counts.set(h.stop.station, (counts.get(h.stop.station) ?? 0) + 1);
    const any = [...bestPerStation.values()].filter((h) => counts.get(h.stop.station)! > 1);
    return [...any, ...out];
  }

  start(stopNode: number) {
    this.reset();
    this.startNode = stopNode;
    this.halts.add(0);
    this.autoAdvance();
  }

  reset() {
    this.steps = [];
    this.halts = new Set();
    this.anyTrack = new Set();
    this.anyPass = new Set();
    this.startNode = null;
    this.editing = null;
    this.history = [];
    this.manualZone = null;
    this.manualZones = new Set();
  }

  /** Gespeicherten Zuglauf zum Nachbearbeiten laden. */
  load(id: number, name: string, locked: boolean, route: { steps: Step[]; halts: number[]; any_track?: number[]; any_pass?: number[] }) {
    if (!route.steps.length) return;
    this.reset();
    this.startNode = this.graph.entry(route.steps[0]);
    this.steps = [...route.steps];
    this.halts = new Set([0, ...route.halts]);
    this.anyTrack = new Set(route.any_track ?? []);
    this.anyPass = new Set(route.any_pass ?? []);
    this.editing = { id, name, locked };
  }

  /** Ab einer Position neu planen: alles danach verwerfen (rückgängig machbar). */
  truncateAt(pos: number) {
    if (pos < 0 || pos >= this.steps.length) return;
    this.snapshot();
    this.steps = this.steps.slice(0, pos);
    this.halts = new Set([...this.halts].filter((h) => h <= pos));
    this.anyTrack = new Set([...this.anyTrack].filter((h) => h <= pos));
    this.anyPass = new Set([...this.anyPass].filter((h) => h < pos));
    if (pos > 0) this.halts.add(pos);
    this.autoAdvance();
  }

  /** Farbige Option wählen (Weiche auf freier Strecke oder Ausfahrt aus einer Zone). */
  chooseLine(choice: LineChoice) {
    this.snapshot();
    if (choice.anyPass) this.anyPass.add(this.steps.length);
    this.steps.push(...choice.append);
    this.autoAdvance();
  }

  /** In einer Zone an einem Gleis halten. */
  chooseHalt(choice: HaltChoice) {
    this.snapshot();
    this.steps.push(...choice.path);
    this.halts.add(this.steps.length);
    if (choice.anyTrack) this.anyTrack.add(this.steps.length);
  }

  /** Richtung an der Spitze wechseln (freie Strecke). */
  reverse() {
    const tip = this.steps.at(-1);
    if (!tip || !this.graph.canReverse(this.graph.exit(tip))) return;
    this.snapshot();
    this.steps.push({ path: tip.path, dir: tip.dir === 1 ? -1 : 1 });
    this.autoAdvance();
  }

  /** An einer bereits passierten Halteposition (freie Strecke) wenden: alles danach verwerfen. */
  reverseAt(pos: number) {
    if (pos < 1 || pos > this.steps.length || !this.graph.canReverse(this.nodeAt(pos))) return;
    this.snapshot();
    const back = this.steps[pos - 1];
    this.steps = this.steps.slice(0, pos);
    this.halts = new Set([...this.halts].filter((h) => h <= pos));
    this.anyTrack = new Set([...this.anyTrack].filter((h) => h <= pos));
    this.anyPass = new Set([...this.anyPass].filter((h) => h < pos));
    this.halts.add(pos); // zum Wenden muss der Zug ohnehin halten
    this.steps.push({ path: back.path, dir: back.dir === 1 ? -1 : 1 });
    this.autoAdvance();
  }

  toggleHalt(pos: number) {
    if (pos === 0) return; // Start ist immer ein Halt
    this.snapshot();
    if (this.halts.has(pos)) {
      this.halts.delete(pos);
      this.anyTrack.delete(pos);
    } else {
      this.halts.add(pos);
    }
  }

  /** „Gleis egal“ möglich? Halt (oder Start) in einem Bahnhofsbereich, dessen Station dort
   *  mehrere Gleise hat. Unterwegs nur, wenn das Gleis per Halt gewählt wurde (Start/Ziel immer). */
  canAnyTrack(pos: number): boolean {
    if (!this.halts.has(pos) || this.startNode === null) return false;
    const node = this.nodeAt(pos);
    const zone = this.graph.zoneOf(node);
    const stop = this.graph.stopAt(node);
    if (!zone || !stop) return false;
    return this.graph.stops.filter((s) => s.station === stop.station && zone.nodes.has(s.node)).length > 1;
  }

  toggleAnyTrack(pos: number) {
    if (!this.canAnyTrack(pos)) return;
    this.snapshot();
    if (this.anyTrack.has(pos)) this.anyTrack.delete(pos);
    else this.anyTrack.add(pos);
  }

  canUndo(): boolean {
    return this.history.length > 0;
  }

  undo() {
    const s = this.history.pop();
    if (!s) return;
    this.steps = s.steps;
    this.halts = new Set(s.halts);
    this.anyTrack = new Set(s.anyTrack);
    this.anyPass = new Set(s.anyPass);
  }

  /** Fährt weiter, solange es nur eine Möglichkeit gibt – auf freier Strecke und durch
   *  Bahnhofsbereiche, die nur eine Ausfahrt und keinen Halt bieten (eine Entscheidung mit nur
   *  einer Lösung ist keine). */
  private autoAdvance() {
    for (let guard = 0; guard < 50; guard++) {
      const tip = this.steps.at(-1);
      if (tip) this.steps.push(...this.follow(tip, Infinity, new Set(this.steps.map(stepKey))));
      const v = this.view();
      const only =
        (v?.mode === 'zoneEntry' && v.lines.length === 1 && v.halts.length === 0) ||
        (v?.mode === 'zoneStart' && v.lines.length === 1)
          ? v.lines[0]
          : null;
      if (!only) return;
      const seen = new Set(this.steps.map(stepKey));
      if (only.append.some((s) => seen.has(stepKey(s)))) return; // im Kreis
      this.steps.push(...only.append);
    }
  }

  private follow(from: Step, maxLength: number, seen = new Set([stepKey(from)])): Step[] {
    const out: Step[] = [];
    let cur = from;
    let length = 0;
    for (let i = 0; i < MAX_AUTO_STEPS && length < maxLength; i++) {
      // im Bahnhofsbereich entscheidet der Spieler – im eigenen Weichenmodus an jeder Weiche und an
      // jeder Halteposition (dort kann er halten)
      const zone = this.graph.entersZone(cur) ?? this.graph.zoneOf(this.graph.exit(cur));
      if (zone && zone.id !== this.manualZone) break;
      if (zone && this.graph.stopAt(this.graph.exit(cur))) break;
      const opts = this.graph.continuations(cur);
      if (opts.length !== 1 || seen.has(stepKey(opts[0]))) break;
      cur = opts[0];
      seen.add(stepKey(cur));
      out.push(cur);
      length += this.graph.path(cur.path).length;
    }
    return out;
  }

  /** Haltepositionen entlang des Zuglaufs. In Zonen nur die, an denen gehalten wird –
   *  wo der Zug dort langfährt, bestimmt ohnehin der Betrieb. */
  stopsAlong(): StopAlong[] {
    if (this.startNode === null) return [];
    const out: StopAlong[] = [];
    for (let pos = 0; pos <= this.steps.length; pos++) {
      const node = this.nodeAt(pos);
      const stop = this.graph.stopAt(node);
      const zone = this.graph.zoneOf(node);
      const inZone = zone !== undefined;
      if (stop && (!inZone || this.halts.has(pos) || this.manualZones.has(zone.id))) out.push({ pos, stop, inZone });
    }
    return out;
  }

  /** Zuglauf zum Speichern: endet am letzten Halt. */
  result(): { steps: Step[]; halts: number[]; any_track: number[]; any_pass: number[] } | null {
    const halts = [...this.halts].sort((a, b) => a - b);
    const last = halts.at(-1) ?? 0;
    if (last === 0) return null;
    return {
      steps: this.steps.slice(0, last),
      halts,
      any_track: [...this.anyTrack].sort((a, b) => a - b),
      any_pass: [...this.anyPass].filter((h) => h < last).sort((a, b) => a - b),
    };
  }

  private snapshot() {
    this.history.push({ steps: [...this.steps], halts: [...this.halts], anyTrack: [...this.anyTrack], anyPass: [...this.anyPass] });
  }
}

/** Punkt nach d Metern entlang einer Linie (oder ihr Ende). */
function pointAfter(line: LngLat[], d: number): LngLat {
  let rest = d;
  for (let i = 1; i < line.length; i++) {
    const [a, b] = [line[i - 1], line[i]];
    const k = Math.cos((a[1] * Math.PI) / 180);
    const len = Math.hypot((b[0] - a[0]) * k, b[1] - a[1]) * 111320;
    if (len >= rest && len > 0) {
      const f = rest / len;
      return [a[0] + (b[0] - a[0]) * f, a[1] + (b[1] - a[1]) * f];
    }
    rest -= len;
  }
  return line[line.length - 1];
}
