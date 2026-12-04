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
  power: string; // Fahrdraht: '' unbekannt, 'n' keiner, sonst Stromsysteme 'dc', 'ac' (mehrere mit ;); '?' = Netzstand ohne Angabe
  construction?: boolean; // Baustellengleis: befahrbar mit Langsamfahrstelle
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
  coord: LngLat;
}

/** Antwort von /api/graph */
export interface GraphJSON {
  version: string;
  nodes: [number, string, boolean, number, number][]; // id, Art, Wenden erlaubt, Länge, Breite
  paths: [number, number, number, number, string, string, string, string, boolean?][]; // id, von, nach, Länge, Art, Nebengleis, Name, Fahrdraht, Baustelle
  transitions: [number, 0 | 1, number, 0 | 1][]; // Pfad a, Ende a, Pfad b, Ende b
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

/** Pfad-Ende als Zahl (Schlüssel der Übergänge; Zahlen statt Zeichenketten sparen beim Start mit
 *  ganz Deutschland Zeit und Speicher). */
const key = (path: number, end: number) => path * 2 + end;

/** Wer an einem Pfad-Ende einfährt, fährt zum anderen Ende. */
const stepFromEnd = (e: End): Step => ({ path: e.path, dir: e.end === 0 ? 1 : -1 });

export class Graph {
  readonly version: string;
  readonly paths = new Map<number, PathInfo>();
  readonly stops: StopInfo[];
  private readonly nodes = new Map<number, NodeInfo>();
  private readonly trans = new Map<number, End[]>();
  private readonly nodeEnds = new Map<number, End[]>();
  private readonly stopsByNode = new Map<number, StopInfo>();
  private readonly zoneOfNode = new Map<number, Zone>();

  // Geometrie bei Bedarf (POST /api/paths/geom), kompakt [lon, lat, lon, lat, …] und begrenzt –
  // beim Start lädt das Frontend nur die Topologie (Speicher, siehe Abschnitt 11a der Doku).
  private readonly geom = new Map<number, Float64Array>();
  private readonly loading = new Map<number, Promise<void>>();
  static readonly geomMax = 40000;

  constructor(stops: StopInfo[], graph: GraphJSON) {
    for (const [id, name, nodes, zonePaths] of graph.zones ?? []) {
      const z: Zone = { id, name, nodes: new Set(nodes), paths: new Set(zonePaths) };
      for (const n of nodes) this.zoneOfNode.set(n, z);
    }
    this.version = graph.version;
    this.stops = stops;
    for (const [id, from, to, length, railway, service, name, power, construction] of graph.paths) {
      const p: PathInfo = { id, from, to, length, railway, service: service || null, name: name || null, power: power ?? '?' };
      if (construction) p.construction = true;
      this.paths.set(id, p);
      this.addEnd(p.from, { path: p.id, end: 0 });
      this.addEnd(p.to, { path: p.id, end: 1 });
    }
    for (const [id, kind, canReverse, lon, lat] of graph.nodes) {
      this.nodes.set(id, { kind, canReverse, coord: [lon, lat] });
    }
    for (const [pa, ea, pb, eb] of graph.transitions) {
      this.addTransition({ path: pa, end: ea }, { path: pb, end: eb });
      this.addTransition({ path: pb, end: eb }, { path: pa, end: ea });
    }
    for (const s of stops) this.stopsByNode.set(s.node, s);
  }

  private addEnd(node: number, e: End) {
    const list = this.nodeEnds.get(node);
    if (list) list.push(e);
    else this.nodeEnds.set(node, [e]);
  }

  private addTransition(from: End, to: End) {
    const k = key(from.path, from.end);
    const list = this.trans.get(k);
    if (list) list.push(to);
    else this.trans.set(k, [to]);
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

  /** Rangierwende (wie network.CanShunt): selbst geplant auch an jedem Knoten eines Bahnhofsbereichs und dort,
   *  wo nur Nebengleise zusammenkommen – Rangier-, Abstell- und Anschlussgleise (nie an einem Streckengleis). */
  canShunt(node: number): boolean {
    if (this.canReverse(node) || this.zoneOfNode.has(node)) return true;
    const ends = this.nodeEnds.get(node) ?? [];
    return ends.length > 0 && ends.every((e) => ['yard', 'siding', 'spur'].includes(this.path(e.path).service ?? ''));
  }

  stopAt(node: number): StopInfo | undefined {
    return this.stopsByNode.get(node);
  }

  /** Lage eines Knotens. */
  nodeCoord(node: number): LngLat {
    return this.nodes.get(node)?.coord ?? [0, 0];
  }

  /** Koordinaten eines Schritts in Fahrtrichtung – ohne geladene Geometrie die Gerade zwischen den Knoten. */
  coords(s: Step): LngLat[] {
    const p = this.path(s.path);
    const g = this.geom.get(s.path);
    let c: LngLat[];
    if (g) {
      c = [];
      for (let i = 0; i + 1 < g.length; i += 2) c.push([g[i], g[i + 1]]);
    } else {
      c = [this.nodeCoord(p.from), this.nodeCoord(p.to)];
    }
    return s.dir > 0 ? c : c.reverse();
  }

  /** Ist die Geometrie dieser Schritte schon geladen? */
  hasGeometry(steps: Step[]): boolean {
    return steps.every((s) => this.geom.has(s.path));
  }

  /**
   * Lädt die Geometrie der Schritte nach (gebündelt, Doppelte nur einmal). Liefert true, wenn etwas
   * Neues da ist – dann neu zeichnen.
   */
  async ensureGeometry(steps: Step[]): Promise<boolean> {
    const missing = [...new Set(steps.map((s) => s.path))].filter((id) => !this.geom.has(id) && this.paths.has(id));
    if (!missing.length) return false;
    const todo = missing.filter((id) => !this.loading.has(id));
    for (let i = 0; i < todo.length; i += 5000) {
      const ids = todo.slice(i, i + 5000);
      const req = fetch('/api/paths/geom', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ ids }),
      })
        .then((r) => (r.ok ? r.json() : {}))
        .then((data: Record<string, number[]>) => {
          for (const [id, flat] of Object.entries(data)) this.remember(Number(id), Float64Array.from(flat));
        })
        .catch(() => undefined)
        .finally(() => ids.forEach((id) => this.loading.delete(id)));
      ids.forEach((id) => this.loading.set(id, req));
    }
    await Promise.all(missing.map((id) => this.loading.get(id)));
    return missing.some((id) => this.geom.has(id)); // nur bei Erfolg neu zeichnen (sonst Endlosschleife bei Fehlern)
  }

  private remember(id: number, g: Float64Array) {
    this.geom.delete(id);
    this.geom.set(id, g);
    if (this.geom.size > Graph.geomMax) {
      // die am längsten nicht geladenen zuerst verwerfen (Map hält die Einfügereihenfolge)
      for (const old of this.geom.keys()) {
        this.geom.delete(old);
        if (this.geom.size <= Graph.geomMax * 0.9) break;
      }
    }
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
    const res = this.zoneSearch(starts, (s) => (this.isExit(z, s) ? [true, false] : [false, z.paths.has(s.path)]));
    return [...res.values()].map((path) => ({ exit: path[path.length - 1], path }));
  }

  /**
   * Alle sinnvollen Wege durch den Bereich zur Ausfahrt exit (inklusive Ausfahrtsschritt): jeder Weg
   * höchstens maxCost lang, jedes Gleis höchstens einmal, und kein Weg, der nur ein Umweg über
   * dieselben Gleise eines anderen ist. Höchstens limit+1 Wege (mehr braucht der Aufrufer nicht zu
   * wissen). Für die Wahl „über welches Gleis“ beim Durchfahren.
   */
  zoneRoutesTo(z: Zone, starts: Step[], exit: Step, maxCost: number, limit = 4): Step[][] {
    const found: Step[][] = [];
    const exitKey = stepKey(exit);
    const path: Step[] = [];
    const seen = new Set<string>();
    let budget = 20000; // Schutz vor großen Bereichen
    const dfs = (s: Step, cost: number) => {
      if (found.length > limit * 3 || --budget < 0 || cost > maxCost) return;
      const k = stepKey(s);
      if (seen.has(k)) return;
      path.push(s);
      seen.add(k);
      if (k === exitKey) found.push([...path]);
      else if (z.paths.has(s.path)) for (const n of this.continuations(s)) dfs(n, cost + this.cost(n));
      path.pop();
      seen.delete(k);
    };
    for (const s of starts) dfs(s, this.cost(s));
    // Umwege aussortieren: Wege, deren Gleise alle schon in einem kürzeren Weg vorkommen, und doppelte
    const sig = (p: Step[]) => new Set(p.map((s) => s.path));
    found.sort((a, b) => this.pathCost(a) - this.pathCost(b));
    const out: Step[][] = [];
    for (const p of found) {
      const ps = sig(p);
      if (out.some((q) => [...sig(q)].every((id) => ps.has(id)))) continue;
      out.push(p);
      if (out.length > limit) break;
    }
    return out;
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
    for (let i = a.length - 1; i > 0;) {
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
      for (let i = 0; ;) {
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
