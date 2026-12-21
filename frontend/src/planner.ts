import { stepKey, type Graph, type Step, type StopInfo, type Zone } from './graph';
import { cumulative, nearestOnLine, pointAt } from './geo';
import { locale, t } from './i18n';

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
  kmh?: number; // Durchschnittsgeschwindigkeit der Vorschau bei ausgefahrener Höchstgeschwindigkeit (Graph.meanSpeed)
  switches: number; // abzweigende Weichenfahrten in der Vorschau
  recommended?: boolean; // wenigste Weichenfahrten, dann kürzester Weg (steht vorn)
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
  // locked: steckt im Umlauf, nur als Variante speicherbar; oldHalts: Halte des Originals, wenn der
  // Fahrweg neu angelegt wird (nach einem Neuimport ohne Nachbau)
  editing: { id: number; name: string; locked: boolean; oldHalts?: string[] } | null = null;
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
      const lines = this.stepChoices(tip ? g.continuations(tip) : g.departures(this.startNode), tip);
      // Weg selbst wählen: wenden an jedem Knoten des Bereichs (Rangierwende, z. B. Sägefahrt ins Ladegleis)
      return { mode: 'manual', zone: here, lines, canReverse: !!tip && g.canShunt(tipNode), stop: g.stopAt(tipNode) };
    }
    if (this.manualZone !== null) this.manualZone = null; // Bereich verlassen

    if (!tip) {
      const zone = g.zoneOf(this.startNode);
      if (zone) {
        const ex = this.exitChoices(zone, g.departures(this.startNode));
        return { mode: 'zoneStart', zone, lines: ex.lines, many: ex.many };
      }
      return { mode: 'open', lines: this.stepChoices(g.departures(this.startNode)), canReverse: false };
    }

    const node = g.exit(tip);
    const zone = g.zoneOf(node);
    if (zone && zone.paths.has(tip.path)) {
      // Innerhalb einer Zone steht die Spitze nur nach "Halt wählen" – also am Halt.
      const ex = this.exitChoices(zone, g.departuresAfterHalt(tip), false, tip);
      return { mode: 'zoneHalt', zone, stop: g.stopAt(node)!, lines: ex.lines, many: ex.many };
    }
    if (zone) {
      const starts = g.continuations(tip);
      const ex = this.exitChoices(zone, starts, true, tip);
      return { mode: 'zoneEntry', zone, lines: ex.lines, halts: this.haltChoices(zone, starts, tip), many: ex.many };
    }
    return {
      mode: 'open',
      lines: this.stepChoices(g.continuations(tip), tip),
      canReverse: g.canShunt(node), // Halteposition, Gleisende oder Rangier-/Abstellgleis
    };
  }

  /** Fortsetzungen an einer Weiche: geradeaus (keine abzweigende Weichenfahrt) zuerst. */
  private stepChoices(steps: Step[], from?: Step): LineChoice[] {
    return steps
      .map((s) => this.choice([s], [s, ...this.follow(s, PREVIEW_LENGTH)], from))
      .map((c, i) => ({ c, i }))
      .sort((a, b) => a.c.switches - b.c.switches || a.i - b.i)
      .map(({ c }) => c);
  }

  /** Option mit Durchschnittsgeschwindigkeit und Weichenfahrten der Vorschau (from: Schritt davor). */
  private choice(append: Step[], preview: Step[], from?: Step, extra: Partial<LineChoice> = {}): LineChoice {
    return {
      append,
      preview,
      kmh: this.graph.meanSpeed(preview, from),
      switches: this.graph.switchCount(preview, from),
      ...extra,
    };
  }

  /** Ausfahrten aus einer Zone: je Ausfahrtsgleis eine Option (der Weg durch die Weichen bis dorthin hat die
   *  wenigsten abzweigenden Weichenfahrten, dann ist er der kürzeste). Sortiert strikt: Sackgassen hinten,
   *  dann wenigste Weichenfahrten, dann kürzester Weg durch den Bereich; die erste ist „empfohlen“.
   *  Führen mehrere Ausfahrtsgleise zum selben Ziel – etwa die beiden Gleise einer zweigleisigen Strecke –,
   *  wird angegeben, welches rechts bzw. links liegt (die Trassenbuchung unterscheidet die Richtung).
   *  pass: Durchfahrt ohne Halt (dann gibt es auch „Gleis egal“); from: Schritt, mit dem der Zug kommt. */
  private exitChoices(zone: Zone, starts: Step[], pass = false, from?: Step): { lines: LineChoice[]; many: boolean } {
    const g = this.graph;
    let many = false;
    type Opt = { choice: LineChoice; cost: number; deadEnd: boolean; dest: string; rank?: number };
    const best = new Map<string, Opt>();
    for (const { path } of g.zoneExits(zone, starts, from)) {
      const preview = [...path, ...this.follow(path[path.length - 1], PREVIEW_LENGTH)];
      const end = preview[preview.length - 1];
      // Auch Ausfahrten, die gleich wieder in denselben Bereich führen (der Bereich umschließt ein
      // Gleisstück, z. B. am Paradiesbahnhof), sind echte Wege – nicht verwerfen.
      const next = g.entersZone(end);
      const dest = next ? `zone:${next.id}` : `node:${g.exit(end)}`;
      const exit = path[path.length - 1];
      const key = `${dest}|${exit.path}:${exit.dir}`;
      const cost = g.routeCost(path, from);
      const deadEnd = !next && g.continuations(end).length === 0;
      const old = best.get(key);
      if (!old || cost < old.cost) best.set(key, { choice: this.choice(path, preview, from), cost, deadEnd, dest });
    }
    const opts = [...best.values()];
    // Gleise mit demselben Ziel: rechts/links in Fahrtrichtung bestimmen
    const byDest = new Map<string, Opt[]>();
    for (const o of opts) byDest.set(o.dest, [...(byDest.get(o.dest) ?? []), o]);
    for (const [dest, group] of byDest) {
      // Schleifen zurück in denselben Bereich: „rechts/links“ wäre irreführend
      if (group.length < 2 || dest === `zone:${zone.id}`) continue;
      this.sides(group);
    }
    const sorted = opts
      .sort(
        (a, b) =>
          Number(a.deadEnd) - Number(b.deadEnd) ||
          a.choice.switches - b.choice.switches ||
          a.cost - b.cost ||
          a.dest.localeCompare(b.dest) ||
          (a.rank ?? 0) - (b.rank ?? 0),
      )
      .map((x) => ({ c: x.choice, deadEnd: x.deadEnd }));
    // Gleiswahl beim Durchfahren: führen mehrere Gleise des Bereichs zur selben Ausfahrt (Überholgleis,
    // Bahnsteiggleise), je Gleis eine Option – bei zu vielen nur der beste Weg (dann „Weg selbst wählen“).
    const out: LineChoice[] = [];
    for (const { c } of sorted) {
      const exit = c.append[c.append.length - 1];
      const maxCost = g.pathCost(c.append) * 1.6 + 400;
      const routes = g.zoneRoutesTo(zone, starts, exit, maxCost, MAX_TRACK_CHOICES, from);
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
      const side = { side: c.side };
      if (pass) {
        // Gleis egal: geplant ist der beste Weg, der Betrieb nimmt das freie Gleis
        out.push(this.choice(routes[0], [...routes[0], ...tail], from, { ...side, track: t('plan.anyTrack'), anyPass: true }));
      }
      const labels = routes.map((r) => this.trackLabel(zone, r));
      routes.forEach((r, i) => {
        const dup = labels.filter((l) => l === labels[i]).length > 1;
        out.push(this.choice(r, [...r, ...tail], from, { ...side, track: dup ? `${labels[i]} (${i + 1})` : labels[i] }));
      });
    }
    // empfohlen: die erste, wenn es eine Wahl gibt und sie nicht in eine Sackgasse führt
    if (out.length > 1 && !sorted[0]?.deadEnd) out[0].recommended = true;
    return { lines: out, many };
  }

  /**
   * Rechts/links in Fahrtrichtung für Ausfahrtsgleise zum selben Ziel. Gemessen wird nur örtlich: 150 m
   * hinter der Ausfahrt, die am weitesten hinten liegt, auf deren Gleis (Richtung dort) und dem
   * nächstgelegenen Punkt jedes anderen Gleises. (Früher über die Gerade von der Einfahrt in den Bereich –
   * in langen Bereichen und Kurven kippte das Vorzeichen, weil die Messpunkte versetzt hintereinander lagen.)
   * Zwei Gleise derselben Strecke: das rechte ist das Regelgleis, das linke das Gegengleis.
   */
  private sides(group: { choice: LineChoice; rank?: number }[]) {
    const g = this.graph;
    const len = (o: { choice: LineChoice }) => g.length(o.choice.append);
    const ref = group.reduce((a, b) => (len(b) > len(a) ? b : a));
    const line = g.line(ref.choice.preview);
    const cum = cumulative(line);
    // Strecke laut Geometrie (kann von der Gleislänge abweichen); endet die Vorschau gleich dahinter, davor
    const total = cum[cum.length - 1];
    const exitAt = cumulative(g.line(ref.choice.append)).at(-1)!;
    const d = Math.max(20, Math.min(exitAt + 150, total - 20));
    const p = pointAt(line, cum, d);
    const a = pointAt(line, cum, d - 20);
    const b = pointAt(line, cum, d + 20);
    const k = Math.cos((p[1] * Math.PI) / 180);
    const tx = (b[0] - a[0]) * k;
    const ty = b[1] - a[1];
    if (!tx && !ty) return;
    const lateral: { o: (typeof group)[number]; x: number }[] = [];
    for (const o of group) {
      const q = o === ref ? p : nearestOnLine(g.line(o.choice.preview), p);
      if (!q) return;
      // Kreuzprodukt Fahrtrichtung × Versatz: positiv = links
      lateral.push({ o, x: tx * (q[1] - p[1]) - ty * (q[0] - p[0]) * k });
    }
    lateral.sort((u, v) => u.x - v.x);
    // Regelgleis/Gegengleis: zwei Streckengleise (keine Nebengleise) mit demselben Streckennamen
    const exitPath = (o: { choice: LineChoice }) => g.path(o.choice.append[o.choice.append.length - 1].path);
    const names = group.map((o) => exitPath(o));
    const sameLine = group.length === 2 && names.every((x) => !x.service && x.name && x.name === names[0].name);
    lateral.forEach(({ o }, i) => {
      o.rank = i;
      o.choice.side =
        lateral.length === 2
          ? i === 0
            ? sameLine ? t('plan.rightTrackNormal') : t('plan.rightTrack')
            : sameLine ? t('plan.leftTrackWrong') : t('plan.leftTrack')
          : i === 0 ? t('plan.farRight') : i === lateral.length - 1 ? t('plan.farLeft') : t('plan.nthFromRight', { n: i + 1 });
    });
  }

  /** „über Gleis 2“ bzw. „über Gleis ohne Bahnsteig“: Halteposition(en), die der Weg im Bereich passiert. */
  private trackLabel(zone: Zone, route: Step[]): string {
    const tracks: string[] = [];
    for (const s of route) {
      const node = this.graph.exit(s);
      const stop = zone.nodes.has(node) ? this.graph.stopAt(node) : undefined;
      if (stop) tracks.push(stop.trackRef ? t('plan.platform', { ref: stop.trackRef }) : stop.station);
    }
    return tracks.length ? t('plan.via', { list: [...new Set(tracks)].join(', ') }) : t('plan.viaNoPlatform');
  }

  /** Weg im Bahnhofsbereich selbst wählen (an jeder Weiche) – bzw. zurück zur Auswahl. */
  setManual(on: boolean) {
    const v = this.view();
    if (!v || !('zone' in v)) return;
    this.manualZone = on ? v.zone.id : null;
    if (on) this.manualZones.add(v.zone.id);
  }

  private haltChoices(zone: Zone, starts: Step[], from?: Step): HaltChoice[] {
    const out: HaltChoice[] = [];
    const bestPerStation = new Map<string, HaltChoice>();
    for (const [node, path] of this.graph.zoneHalts(zone, starts, from)) {
      const stop = this.graph.stopAt(node)!;
      out.push({ stop, path, anyTrack: false });
      const best = bestPerStation.get(stop.station);
      if (!best || this.graph.routeCost(path, from) < this.graph.routeCost(best.path, from)) {
        bestPerStation.set(stop.station, { stop, path, anyTrack: true });
      }
    }
    out.sort(
      (a, b) =>
        a.stop.station.localeCompare(b.stop.station, locale()) ||
        (a.stop.trackRef ?? '').localeCompare(b.stop.trackRef ?? '', locale(), { numeric: true }),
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
    if (this.canAnyTrack(0)) this.anyTrack.add(0); // Standard: „Gleis egal“ – er fährt, wo er steht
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

  /** Gespeicherten Zuglauf ohne Fahrweg ab seinem Starthalt neu anlegen (Speichern ersetzt ihn). */
  relay(id: number, name: string, locked: boolean, startNode: number, oldHalts: string[]) {
    this.start(startNode);
    this.editing = { id, name, locked, oldHalts };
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

  /** In einer Zone an einem Gleis halten. anyByDefault: „Gleis egal“, wo die Station mehrere Gleise hat
   *  (Standard beim Klick in die Karte); sonst gilt die Wahl (bestimmtes Gleis bzw. beliebiges Gleis). */
  chooseHalt(choice: HaltChoice, anyByDefault = false) {
    this.snapshot();
    this.steps.push(...choice.path);
    this.halts.add(this.steps.length);
    if (choice.anyTrack || (anyByDefault && this.canAnyTrack(this.steps.length))) this.anyTrack.add(this.steps.length);
  }

  /** Richtung an der Spitze wechseln (freie Strecke). */
  reverse() {
    const tip = this.steps.at(-1);
    if (!tip || !this.graph.canShunt(this.graph.exit(tip))) return;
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
      if (tip) this.steps.push(...this.follow(tip, Infinity, new Set(this.steps.map(stepKey)), true));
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

  /** shunt: beim Weiterfahren (nicht für die Vorschau) im eigenen Weichenmodus an jedem Knoten des Bereichs
   *  anhalten – jeder ist ein möglicher Wendepunkt (Rangierwende). */
  private follow(from: Step, maxLength: number, seen = new Set([stepKey(from)]), shunt = false): Step[] {
    const out: Step[] = [];
    let cur = from;
    let length = 0;
    for (let i = 0; i < MAX_AUTO_STEPS && length < maxLength; i++) {
      // im Bahnhofsbereich entscheidet der Spieler – im eigenen Weichenmodus an jeder Weiche und an
      // jeder Halteposition (dort kann er halten)
      const zone = this.graph.entersZone(cur) ?? this.graph.zoneOf(this.graph.exit(cur));
      if (zone && zone.id !== this.manualZone) break;
      if (zone && this.graph.stopAt(this.graph.exit(cur))) break;
      if (shunt && zone && zone.id === this.manualZone) break;
      const opts = this.graph.continuations(cur);
      if (opts.length !== 1 || seen.has(stepKey(opts[0]))) break;
      cur = opts[0];
      seen.add(stepKey(cur));
      out.push(cur);
      length += this.graph.path(cur.path).length;
    }
    return out;
  }

  /** Haltepositionen entlang des Zuglaufs – auch in Bahnhofsbereichen ohne Halt, wie beim Bearbeiten
   *  (route-edit.ts stopsOnRoute), damit man dort einen Halt setzen kann. Liegen in einem Bereich mehrere
   *  Haltepositionen derselben Station hintereinander (mehrere am selben Gleis), steht sie nur einmal da:
   *  mit dem gewählten Halt, sonst die erste. */
  stopsAlong(): StopAlong[] {
    if (this.startNode === null) return [];
    const out: StopAlong[] = [];
    const keep = (pos: number) => pos === 0 || pos === this.steps.length || this.halts.has(pos);
    for (let pos = 0; pos <= this.steps.length; pos++) {
      const node = this.nodeAt(pos);
      const stop = this.graph.stopAt(node);
      if (!stop) continue;
      const zone = this.graph.zoneOf(node);
      const item = { pos, stop, inZone: zone !== undefined };
      const prev = out.at(-1);
      if (zone && prev?.inZone && prev.stop.station === stop.station && this.graph.zoneOf(this.nodeAt(prev.pos)) === zone) {
        if (!keep(pos)) continue;
        if (!keep(prev.pos)) {
          out[out.length - 1] = item;
          continue;
        }
      }
      out.push(item);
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

