// Client-seitiges Abbild des befahrbaren Netzes. Die Logik entspricht
// internal/network im Go-Backend; der Server prüft beim Speichern noch einmal.

export type Dir = 1 | -1;

/** Ein Pfad, in einer Richtung befahren: +1 = from → to, -1 = to → from. */
export interface Step {
  path: number;
  dir: Dir;
}

export type LngLat = [number, number];

export interface PathInfo {
  id: number;
  from: number;
  to: number;
  length: number;
  railway: string;
  service: string | null;
  name: string | null;
  coords: LngLat[];
}

export interface StopInfo {
  id: number;
  node: number;
  station: string;
  trackRef: string | null;
  source: string;
  coord: LngLat;
}

interface End {
  path: number;
  end: 0 | 1;
}

interface NodeInfo {
  kind: string;
  canReverse: boolean;
}

/** Antwort von /api/graph */
export interface GraphJSON {
  version: string;
  nodes: [number, string, boolean][];
  transitions: [number, number, 0 | 1, number, 0 | 1][];
  zones: [number, string, number[], number[]][] | null;
}

/** Bahnhofsbereich: darin wählt der Spieler nur Halt und Ausfahrt. */
export interface Zone {
  id: number;
  name: string;
  nodes: Set<number>;
  paths: Set<number>;
}

export const stepKey = (s: Step) => `${s.path}:${s.dir}`;

const key = (path: number, end: number) => `${path}:${end}`;

/** Wer an einem Pfad-Ende einfährt, fährt zum anderen Ende. */
const stepFromEnd = (e: End): Step => ({ path: e.path, dir: e.end === 0 ? 1 : -1 });

export class Graph {
  readonly version: string;
  readonly paths = new Map<number, PathInfo>();
  readonly stops: StopInfo[];
  private readonly nodes = new Map<number, NodeInfo>();
  private readonly trans = new Map<string, End[]>();
  private readonly nodeEnds = new Map<number, End[]>();
  private readonly stopsByNode = new Map<number, StopInfo>();
  private readonly zoneOfNode = new Map<number, Zone>();

  constructor(paths: PathInfo[], stops: StopInfo[], graph: GraphJSON) {
    for (const [id, name, nodes, zonePaths] of graph.zones ?? []) {
      const z: Zone = { id, name, nodes: new Set(nodes), paths: new Set(zonePaths) };
      for (const n of nodes) this.zoneOfNode.set(n, z);
    }
    this.version = graph.version;
    this.stops = stops;
    for (const p of paths) {
      this.paths.set(p.id, p);
      this.addEnd(p.from, { path: p.id, end: 0 });
      this.addEnd(p.to, { path: p.id, end: 1 });
    }
    for (const [id, kind, canReverse] of graph.nodes) {
      this.nodes.set(id, { kind, canReverse });
    }
    for (const [, pa, ea, pb, eb] of graph.transitions) {
      this.addTransition({ path: pa, end: ea }, { path: pb, end: eb });
      this.addTransition({ path: pb, end: eb }, { path: pa, end: ea });
    }
    for (const s of stops) this.stopsByNode.set(s.node, s);
  }

  private addEnd(node: number, e: End) {
    const list = this.nodeEnds.get(node) ?? [];
    list.push(e);
    this.nodeEnds.set(node, list);
  }

  private addTransition(from: End, to: End) {
    const k = key(from.path, from.end);
    const list = this.trans.get(k) ?? [];
    list.push(to);
    this.trans.set(k, list);
  }

  path(id: number): PathInfo {
    const p = this.paths.get(id);
    if (!p) throw new Error(`Pfad ${id} unbekannt`);
    return p;
  }

  entry(s: Step): number {
    const p = this.path(s.path);
    return s.dir > 0 ? p.from : p.to;
  }

  exit(s: Step): number {
    const p = this.path(s.path);
    return s.dir > 0 ? p.to : p.from;
  }

  /** Pfade, in die man am Ende von s ohne Richtungswechsel weiterfahren darf. */
  continuations(s: Step): Step[] {
    const exitEnd = s.dir > 0 ? 1 : 0;
    return (this.trans.get(key(s.path, exitEnd)) ?? []).map(stepFromEnd);
  }

  /** Alle Pfade, über die man einen Knoten verlassen kann. */
  departures(node: number): Step[] {
    return (this.nodeEnds.get(node) ?? []).map(stepFromEnd);
  }

  canReverse(node: number): boolean {
    return this.nodes.get(node)?.canReverse ?? false;
  }

  stopAt(node: number): StopInfo | undefined {
    return this.stopsByNode.get(node);
  }

  /** Koordinaten eines Schritts in Fahrtrichtung. */
  coords(s: Step): LngLat[] {
    const c = this.path(s.path).coords;
    return s.dir > 0 ? c : [...c].reverse();
  }

  /** Linienzug über mehrere Schritte (doppelte Knotenpunkte entfernt). */
  line(steps: Step[]): LngLat[] {
    const out: LngLat[] = [];
    for (const s of steps) {
      const c = this.coords(s);
      out.push(...(out.length ? c.slice(1) : c));
    }
    return out;
  }

  length(steps: Step[]): number {
    return steps.reduce((sum, s) => sum + this.path(s.path).length, 0);
  }

  // ── Bahnhofsbereiche (entspricht internal/network/zonesearch.go) ──────────

  zoneOf(node: number): Zone | undefined {
    return this.zoneOfNode.get(node);
  }

  /** Erreicht der Zug mit diesem Schritt die Einfahrt eines Bahnhofsbereichs? */
  entersZone(s: Step): Zone | undefined {
    const z = this.zoneOf(this.exit(s));
    return z && !z.paths.has(s.path) ? z : undefined;
  }

  isExit(z: Zone, s: Step): boolean {
    return !z.paths.has(s.path) && z.nodes.has(this.entry(s));
  }

  /** Abstell-/Rangiergleise nur nutzen, wenn es nicht anders geht. */
  private cost(s: Step): number {
    const p = this.path(s.path);
    return !p.service || p.service === 'crossover' ? p.length : p.length * 3;
  }

  pathCost(steps: Step[]): number {
    return steps.reduce((sum, s) => sum + this.cost(s), 0);
  }

  departuresAfterHalt(arrival: Step): Step[] {
    const out = this.continuations(arrival);
    if (this.canReverse(this.exit(arrival))) out.push({ path: arrival.path, dir: arrival.dir === 1 ? -1 : 1 });
    return out;
  }

  /** Kürzester Weg zu jeder erreichbaren Ausfahrt (inklusive Ausfahrtsschritt). */
  zoneExits(z: Zone, starts: Step[]): { exit: Step; path: Step[] }[] {
    const res = this.zoneSearch(starts, (s) =>
      this.isExit(z, s) ? [true, false] : [false, z.paths.has(s.path)],
    );
    return [...res.values()].map((path) => ({ exit: path[path.length - 1], path }));
  }

  /** Kürzester Weg zu jeder erreichbaren Halteposition (Schlüssel: Knoten). */
  zoneHalts(z: Zone, starts: Step[]): Map<number, Step[]> {
    const res = this.zoneSearch(starts, (s) =>
      z.paths.has(s.path) ? [this.stopAt(this.exit(s)) !== undefined, true] : [false, false],
    );
    const out = new Map<number, Step[]>();
    for (const path of res.values()) {
      const node = this.exit(path[path.length - 1]);
      const old = out.get(node);
      if (!old || this.pathCost(path) < this.pathCost(old)) out.set(node, path);
    }
    return out;
  }

  /** Dijkstra über Schritte. classify: [ist Ziel, weitersuchen]. */
  private zoneSearch(starts: Step[], classify: (s: Step) => [boolean, boolean]): Map<string, Step[]> {
    const dist = new Map<string, number>();
    const prev = new Map<string, Step>();
    const heap = new MinHeap<{ step: Step; cost: number }>((a, b) => a.cost - b.cost);
    for (const s of starts) {
      const c = this.cost(s);
      const old = dist.get(stepKey(s));
      if (old === undefined || c < old) {
        dist.set(stepKey(s), c);
        heap.push({ step: s, cost: c });
      }
    }
    const done = new Set<string>();
    const results = new Map<string, Step[]>();
    while (heap.size) {
      const { step, cost } = heap.pop()!;
      const k = stepKey(step);
      if (done.has(k)) continue;
      done.add(k);
      const [goal, expand] = classify(step);
      if (goal) {
        const path = [step];
        for (let p = prev.get(k); p; p = prev.get(stepKey(p))) path.push(p);
        results.set(k, path.reverse());
      }
      if (!expand) continue;
      for (const next of this.continuations(step)) {
        const nk = stepKey(next);
        const c = cost + this.cost(next);
        const old = dist.get(nk);
        if (old === undefined || c < old) {
          dist.set(nk, c);
          prev.set(nk, step);
          heap.push({ step: next, cost: c });
        }
      }
    }
    return results;
  }
}

/** Einfacher Binär-Heap (Prioritätswarteschlange). */
class MinHeap<T> {
  private items: T[] = [];
  constructor(private readonly cmp: (a: T, b: T) => number) {}

  get size() {
    return this.items.length;
  }

  push(x: T) {
    const a = this.items;
    a.push(x);
    for (let i = a.length - 1; i > 0; ) {
      const p = (i - 1) >> 1;
      if (this.cmp(a[i], a[p]) >= 0) break;
      [a[i], a[p]] = [a[p], a[i]];
      i = p;
    }
  }

  pop(): T | undefined {
    const a = this.items;
    const top = a[0];
    const last = a.pop();
    if (a.length && last !== undefined) {
      a[0] = last;
      for (let i = 0; ; ) {
        const l = 2 * i + 1;
        const r = l + 1;
        let m = i;
        if (l < a.length && this.cmp(a[l], a[m]) < 0) m = l;
        if (r < a.length && this.cmp(a[r], a[m]) < 0) m = r;
        if (m === i) break;
        [a[i], a[m]] = [a[m], a[i]];
        i = m;
      }
    }
    return top;
  }
}
