// Client-seitiges Abbild des befahrbaren Netzes. Die Logik entspricht
// internal/network im Go-Backend; der Server prüft beim Speichern noch einmal.
//
// Netz-Kacheln (cmd/server/nettiles.go): Das Frontend lädt nur, was es braucht – rund um einen
// angeklickten Halt, entlang eines Zuglaufs, die Kacheln eines Bahnhofsbereichs. Stößt eine Abfrage
// (Fortsetzungen, Abfahrten, Bereich) auf einen Knoten einer noch nicht geladenen Kachel, merkt sich der
// Graph die Kachel (takeMissing); das Hauptfenster lädt sie nach dem Zeichnen und zeichnet neu.
// Gleisstücke fahrender Züge und gespeicherter Zugläufe kommen einzeln (ensurePaths), ohne ganze Kacheln.
//
// Speicher: Das Netz kommt als Binärblock (cmd/server/graphbin.go) und liegt in flachen typisierten
// Arrays – mit ganz Deutschland sind das 250.000 Gleisstücke, 200.000 Knoten und 280.000 Übergänge,
// als Einzelobjekte brauchte allein der Aufbau auf schwachen Rechnern über 10 Sekunden. Mehrere Blöcke
// (Netz-Kacheln) lassen sich zusammenführen; ein Knoten ist „vollständig“, wenn seine Anschlüsse und
// Übergänge geladen sind.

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
  power: string; // Fahrdraht: '' unbekannt, 'n' keiner, sonst Stromsysteme 'dc', 'ac', 'rail' (Stromschiene; mehrere mit ;); '?' = Netzstand ohne Angabe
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

/** Netz als JSON (Tests, /api/graph.json zur Fehlersuche) */
export interface GraphJSON {
  version: string;
  nodes: [number, string, boolean, number, number][]; // id, Art, Wenden erlaubt, Länge, Breite
  // id, von, nach, Länge, Art, Nebengleis, Name, Fahrdraht, Baustelle, km/h in Pfadrichtung, km/h dagegen
  paths: [number, number, number, number, string, string, string, string, boolean?, number?, number?][];
  transitions: [number, 0 | 1, number, 0 | 1, number?][]; // Pfad a, Ende a, Pfad b, Ende b, abzweigend (Bits wie Chunk.transDiv)
  zones: [number, string, number[], number[]][] | null;
}

/** Ein Datenblock des Netzes: das ganze Netz oder eine Kachel (Aufbau: cmd/server/graphbin.go). */
export interface Chunk {
  version: string;
  maxPath: number;
  strings: string[];
  zones: [number, string, number[], number[], number[]?][]; // id, Name, Knoten, Gleisstücke, Kacheln
  stops: StopInfo[];
  nodeId: Float64Array;
  nodeLon: Float64Array;
  nodeLat: Float64Array;
  nodeTile: Int32Array;
  nodeKind: Uint16Array;
  nodeRev: Uint8Array;
  nodeFull: Uint8Array; // 1: Anschlüsse und Übergänge des Knotens stehen in diesem Block
  pathId: Int32Array;
  pathFrom: Int32Array; // Index in die Knoten dieses Blocks
  pathTo: Int32Array;
  pathLen: Float64Array;
  pathName: Uint32Array;
  pathRail: Uint16Array;
  pathService: Uint16Array;
  pathPower: Uint16Array;
  pathConstr: Uint8Array;
  pathVf: Uint16Array; // mittlere Höchstgeschwindigkeit in Pfadrichtung (km/h, 0 = unbekannt)
  pathVb: Uint16Array; // … gegen die Pfadrichtung
  transA: Int32Array; // Gleisende id·2 + Ende
  transB: Int32Array;
  transDiv: Uint8Array; // abzweigend: Bit 1 nach dem Winkel (Fahrzeitrechnung bremst), Bit 2 nach der Gleisart
}

/** Binärblock lesen – die Arrays zeigen direkt in den Puffer (nichts wird kopiert). */
export function decodeChunk(buf: ArrayBuffer): Chunk {
  const head = new Uint8Array(buf, 0, 4);
  if (String.fromCharCode(head[0], head[1], head[2], head[3]) !== 'RTG2') throw new Error('Unbekanntes Netzformat');
  const metaLen = new DataView(buf).getUint32(4, true);
  const meta = JSON.parse(new TextDecoder().decode(new Uint8Array(buf, 8, metaLen)));
  let off = 8 + metaLen;
  const align = () => {
    off = Math.ceil(off / 8) * 8;
  };
  align();
  const [nn, np, nt] = meta.n as number[];
  const take = <T>(make: (o: number, n: number) => T, n: number, size: number): T => {
    const a = make(off, n);
    off += n * size;
    align();
    return a;
  };
  const f64 = (n: number) => take((o, k) => new Float64Array(buf, o, k), n, 8);
  const i32 = (n: number) => take((o, k) => new Int32Array(buf, o, k), n, 4);
  const u32 = (n: number) => take((o, k) => new Uint32Array(buf, o, k), n, 4);
  const u16 = (n: number) => take((o, k) => new Uint16Array(buf, o, k), n, 2);
  const u8 = (n: number) => take((o, k) => new Uint8Array(buf, o, k), n, 1);
  return {
    version: meta.v,
    maxPath: meta.maxPath,
    strings: meta.strings,
    zones: meta.zones ?? [],
    stops: ((meta.stops ?? []) as [number, number, string, string | null, string, number, number][]).map(
      ([id, node, station, trackRef, source, lon, lat]) => ({ id, node, station, trackRef, source, coord: [lon, lat] }),
    ),
    nodeId: f64(nn),
    nodeLon: f64(nn),
    nodeLat: f64(nn),
    nodeTile: i32(nn),
    nodeKind: u16(nn),
    nodeRev: u8(nn),
    nodeFull: u8(nn),
    pathId: i32(np),
    pathFrom: i32(np),
    pathTo: i32(np),
    pathLen: f64(np),
    pathName: u32(np),
    pathRail: u16(np),
    pathService: u16(np),
    pathPower: u16(np),
    pathConstr: u8(np),
    pathVf: u16(np),
    pathVb: u16(np),
    transA: i32(nt),
    transB: i32(nt),
    transDiv: u8(nt),
  };
}

/** Netz aus JSON als Block (Tests). */
export function chunkFromJSON(g: GraphJSON): Chunk {
  const strings: string[] = [''];
  const idx = new Map<string, number>([['', 0]]);
  const str = (s: string | null | undefined) => {
    const v = s ?? '';
    let i = idx.get(v);
    if (i === undefined) {
      i = strings.length;
      strings.push(v);
      idx.set(v, i);
    }
    return i;
  };
  const nn = g.nodes.length;
  const nodeIdx = new Map(g.nodes.map(([id], i) => [id, i]));
  const c: Chunk = {
    version: g.version,
    maxPath: g.paths.reduce((m, p) => Math.max(m, p[0]), 0),
    strings,
    zones: g.zones ?? [],
    stops: [],
    nodeId: Float64Array.from(g.nodes, (n) => n[0]),
    nodeLon: Float64Array.from(g.nodes, (n) => n[3]),
    nodeLat: Float64Array.from(g.nodes, (n) => n[4]),
    nodeTile: new Int32Array(nn).fill(-1),
    nodeKind: Uint16Array.from(g.nodes, (n) => str(n[1])),
    nodeRev: Uint8Array.from(g.nodes, (n) => (n[2] ? 1 : 0)),
    nodeFull: new Uint8Array(nn).fill(1),
    pathId: Int32Array.from(g.paths, (p) => p[0]),
    pathFrom: Int32Array.from(g.paths, (p) => nodeIdx.get(p[1]) ?? -1),
    pathTo: Int32Array.from(g.paths, (p) => nodeIdx.get(p[2]) ?? -1),
    pathLen: Float64Array.from(g.paths, (p) => p[3]),
    pathName: Uint32Array.from(g.paths, (p) => str(p[6])),
    pathRail: Uint16Array.from(g.paths, (p) => str(p[4])),
    pathService: Uint16Array.from(g.paths, (p) => str(p[5])),
    pathPower: Uint16Array.from(g.paths, (p) => str(p[7] ?? '?')),
    pathConstr: Uint8Array.from(g.paths, (p) => (p[8] ? 1 : 0)),
    pathVf: Uint16Array.from(g.paths, (p) => p[9] ?? 0),
    pathVb: Uint16Array.from(g.paths, (p) => p[10] ?? p[9] ?? 0),
    transA: Int32Array.from(g.transitions, (t) => t[0] * 2 + t[1]),
    transB: Int32Array.from(g.transitions, (t) => t[2] * 2 + t[3]),
    transDiv: Uint8Array.from(g.transitions, (t) => t[4] ?? 0),
  };
  return c;
}

/** Bahnhofsbereich: darin wählt der Spieler nur Halt und Ausfahrt. */
export interface Zone {
  id: number;
  name: string;
  nodes: Set<number>;
  paths: Set<number>;
  tiles: number[]; // Netz-Kacheln, über die sich der Bereich erstreckt (leer: ganzes Netz geladen)
}

export const stepKey = (s: Step) => `${s.path}:${s.dir}`;

/** Gleisende als Zahl: id·2 + Ende (0 = Anfang, 1 = Ende). Wer an einem Ende einfährt, fährt zum anderen. */
const stepFromKey = (k: number): Step => ({ path: k >> 1, dir: (k & 1) === 0 ? 1 : -1 });

type Typed = Float64Array | Float32Array | Int32Array | Uint32Array | Uint16Array | Uint8Array;

/** Typisiertes Array vergrößern (Inhalt bleibt). */
function grow<T extends Typed>(a: T, need: number, fill?: number): T {
  if (a.length >= need) return a;
  const b = new (a.constructor as new (n: number) => T)(Math.max(need, Math.ceil(a.length * 1.5), 16));
  if (fill !== undefined) b.fill(fill);
  b.set(a as never);
  return b;
}

const PRESENT = 1;
const CONSTRUCTION = 2;

/** Im abzweigenden Strang einer Weiche (wie internal/game/timing.go: switchKmh, switchZone). */
export const SWITCH_KMH = 40;
const SWITCH_ZONE = 25; // m vor bzw. hinter dem Weichenknoten
/** Wegsuche im Bahnhofsbereich: eine abzweigende Weichenfahrt wiegt schwerer als jeder Umweg (strikt). */
const SWITCH_PENALTY = 1e6;

export class Graph {
  version = '';
  readonly stops: StopInfo[];
  private readonly stopsByNode = new Map<number, StopInfo>();
  private readonly zoneOfNode = new Map<number, Zone>();
  private readonly zoneIds = new Set<number>();
  private readonly stopIds = new Set<number>();

  // Zeichenketten (Art, Nebengleis, Name, Fahrdraht, Knotenart)
  private readonly strings: string[] = [];
  private readonly stringIdx = new Map<string, number>();

  // Gleisstücke, Index = id
  private pFlags = new Uint8Array(0);
  private pFrom = new Float64Array(0);
  private pTo = new Float64Array(0);
  private pLen = new Float64Array(0);
  private pName = new Uint32Array(0);
  private pRail = new Uint16Array(0);
  private pService = new Uint16Array(0);
  private pPower = new Uint16Array(0);
  private pVf = new Uint16Array(0);
  private pVb = new Uint16Array(0);

  // Knoten: id → Platz
  private readonly nodeSlot = new Map<number, number>();
  private nCount = 0;
  private nLon = new Float64Array(0);
  private nLat = new Float64Array(0);
  private nKind = new Uint16Array(0);
  private nRev = new Uint8Array(0);
  private nTile = new Int32Array(0);
  private nFull = new Uint8Array(0);
  private nEndStart = new Int32Array(0); // Anschlüsse: Bereich in endPool (Gleisenden)
  private nEndLen = new Uint16Array(0);
  private endPool = new Int32Array(0);
  private endUsed = 0;

  // Übergänge: Gleisende → Bereich in transPool (erreichbare Gleisenden)
  private tStart = new Int32Array(0);
  private tLen = new Uint16Array(0);
  private transPool = new Int32Array(0);
  private transDiv = new Uint8Array(0); // parallel zu transPool: abzweigend (Bits wie Chunk.transDiv)
  private transUsed = 0;

  // Geometrie bei Bedarf (POST /api/paths/geom), kompakt [lon, lat, lon, lat, …] und begrenzt –
  // beim Start lädt das Frontend nur die Topologie (Speicher, siehe Abschnitt 11a der Doku).
  private readonly geom = new Map<number, Float64Array>();
  private readonly loading = new Map<number, Promise<void>>();
  static readonly geomMax = 40000;

  constructor(stops: StopInfo[], net?: GraphJSON | Chunk) {
    this.stops = stops;
    for (const s of stops) this.stopsByNode.set(s.node, s);
    if (net) this.addChunk('nodeId' in net ? net : chunkFromJSON(net));
  }

  private str(s: string): number {
    let i = this.stringIdx.get(s);
    if (i === undefined) {
      i = this.strings.length;
      this.strings.push(s);
      this.stringIdx.set(s, i);
    }
    return i;
  }

  /** Einen Datenblock übernehmen; schon Bekanntes bleibt, wie es ist. */
  addChunk(c: Chunk): void {
    if (!this.version) this.version = c.version;
    const sidx = c.strings.map((s) => this.str(s));
    // Gleisstücke: Platz bis maxPath
    const np1 = c.maxPath + 1;
    if (this.pFlags.length < np1) {
      this.pFlags = grow(this.pFlags, np1);
      this.pFrom = grow(this.pFrom, np1);
      this.pTo = grow(this.pTo, np1);
      this.pLen = grow(this.pLen, np1);
      this.pName = grow(this.pName, np1);
      this.pRail = grow(this.pRail, np1);
      this.pService = grow(this.pService, np1);
      this.pPower = grow(this.pPower, np1);
      this.pVf = grow(this.pVf, np1);
      this.pVb = grow(this.pVb, np1);
      this.tStart = grow(this.tStart, np1 * 2, -1);
      this.tLen = grow(this.tLen, np1 * 2);
    }
    // Knoten
    const nn = c.nodeId.length;
    const slotOf = new Int32Array(nn);
    const fresh = new Uint8Array(nn); // in diesem Block erstmals vollständig
    this.reserveNodes(this.nCount + nn);
    for (let i = 0; i < nn; i++) {
      const id = c.nodeId[i];
      let s = this.nodeSlot.get(id);
      if (s === undefined) {
        s = this.nCount++;
        this.nodeSlot.set(id, s);
        this.nLon[s] = c.nodeLon[i];
        this.nLat[s] = c.nodeLat[i];
        this.nKind[s] = sidx[c.nodeKind[i]];
        this.nRev[s] = c.nodeRev[i];
        this.nTile[s] = c.nodeTile[i];
        this.nEndStart[s] = -1;
      }
      slotOf[i] = s;
      if (c.nodeFull[i] && !this.nFull[s]) fresh[i] = 1;
    }
    // Gleisstücke
    const np = c.pathId.length;
    for (let j = 0; j < np; j++) {
      const id = c.pathId[j];
      if (this.pFlags[id] & PRESENT) continue;
      this.pFlags[id] = PRESENT | (c.pathConstr[j] ? CONSTRUCTION : 0);
      this.pFrom[id] = c.nodeId[c.pathFrom[j]];
      this.pTo[id] = c.nodeId[c.pathTo[j]];
      this.pLen[id] = c.pathLen[j];
      this.pName[id] = sidx[c.pathName[j]];
      this.pRail[id] = sidx[c.pathRail[j]];
      this.pService[id] = sidx[c.pathService[j]];
      this.pPower[id] = sidx[c.pathPower[j]];
      this.pVf[id] = c.pathVf[j];
      this.pVb[id] = c.pathVb[j];
    }
    // Anschlüsse der neu vollständigen Knoten (zählen, Bereiche vergeben, füllen)
    const cnt = new Uint16Array(nn);
    for (let j = 0; j < np; j++) {
      if (fresh[c.pathFrom[j]]) cnt[c.pathFrom[j]]++;
      if (fresh[c.pathTo[j]]) cnt[c.pathTo[j]]++;
    }
    let total = 0;
    for (let i = 0; i < nn; i++) total += cnt[i];
    this.endPool = grow(this.endPool, this.endUsed + total);
    for (let i = 0; i < nn; i++) {
      if (!fresh[i]) continue;
      const s = slotOf[i];
      this.nEndStart[s] = this.endUsed;
      this.nEndLen[s] = 0;
      this.endUsed += cnt[i];
      this.nFull[s] = 1;
    }
    for (let j = 0; j < np; j++) {
      const id = c.pathId[j];
      const a = c.pathFrom[j];
      const b = c.pathTo[j];
      if (fresh[a]) this.endPool[this.nEndStart[slotOf[a]] + this.nEndLen[slotOf[a]]++] = id * 2;
      if (fresh[b]) this.endPool[this.nEndStart[slotOf[b]] + this.nEndLen[slotOf[b]]++] = id * 2 + 1;
    }
    // Übergänge (beide Richtungen); ein Gleisende gehört zu genau einem Knoten, also einem Block
    const nt = c.transA.length;
    const base = this.transUsed;
    for (let k = 0; k < nt; k++) {
      const a = c.transA[k];
      const b = c.transB[k];
      if (this.tStart[a] < 0) this.tLen[a]++;
      if (this.tStart[b] < 0) this.tLen[b]++;
    }
    const claim = (e: number) => {
      if (this.tStart[e] >= 0) return;
      this.tStart[e] = this.transUsed;
      this.transUsed += this.tLen[e];
      this.tLen[e] = 0;
    };
    for (let k = 0; k < nt; k++) {
      claim(c.transA[k]);
      claim(c.transB[k]);
    }
    this.transPool = grow(this.transPool, this.transUsed);
    this.transDiv = grow(this.transDiv, this.transUsed);
    for (let k = 0; k < nt; k++) {
      const a = c.transA[k];
      const b = c.transB[k];
      const div = c.transDiv[k];
      if (this.tStart[a] >= base) {
        this.transDiv[this.tStart[a] + this.tLen[a]] = div;
        this.transPool[this.tStart[a] + this.tLen[a]++] = b;
      }
      if (this.tStart[b] >= base) {
        this.transDiv[this.tStart[b] + this.tLen[b]] = div;
        this.transPool[this.tStart[b] + this.tLen[b]++] = a;
      }
    }
    // Bahnhofsbereiche
    for (const [id, name, nodes, zonePaths, tiles] of c.zones) {
      if (this.zoneIds.has(id)) continue;
      this.zoneIds.add(id);
      const z: Zone = { id, name, nodes: new Set(nodes), paths: new Set(zonePaths), tiles: tiles ?? [] };
      for (const n of nodes) this.zoneOfNode.set(n, z);
    }
    // Haltepositionen
    for (const s of c.stops) {
      if (this.stopIds.has(s.id)) continue;
      this.stopIds.add(s.id);
      this.stops.push(s);
      this.stopsByNode.set(s.node, s);
    }
  }

  // ── Netz-Kacheln ───────────────────────────────────────────────────────────

  private net: { v: string; cell: number } | null = null;
  private readonly tileState = new Map<number, Promise<void> | true>();
  private readonly missing = new Set<number>();
  /** Aufgerufen, wenn der Server einen neuen Netzstand hat (Import) – dann muss die Seite neu laden. */
  onVersionChange: (() => void) | null = null;

  /** Netz in Kacheln öffnen: nur den Netzstand holen, Kacheln kommen bei Bedarf. */
  static async open(): Promise<Graph> {
    const r = await fetch('/api/net');
    if (!r.ok) throw new Error(`Netz: HTTP ${r.status}`);
    const net = (await r.json()) as { v: string; cell: number };
    const g = new Graph([]);
    g.net = { v: net.v, cell: net.cell };
    g.version = net.v;
    return g;
  }

  /** Kachel eines Punkts (wie tileKey im Server). */
  tileAt(lon: number, lat: number): number {
    const cell = this.net?.cell ?? 0.5;
    return Math.floor((lat + 90) / cell) * Math.round(360 / cell) + Math.floor((lon + 180) / cell);
  }

  /** Kacheln laden (schon geladene nicht noch einmal). true: Neues ist dazugekommen. */
  async ensureTiles(keys: Iterable<number>): Promise<boolean> {
    const net = this.net;
    if (!net) return false;
    const wait: Promise<void>[] = [];
    let fresh = false;
    for (const k of new Set(keys)) {
      const state = this.tileState.get(k);
      if (state === true) continue;
      if (state) {
        wait.push(state);
        continue;
      }
      fresh = true;
      const p = fetch(`/api/net/${encodeURIComponent(net.v)}/${k}?f=3`) // f: Stand des Blockinhalts (RTG2, abzweigend nach Gleisart) – alte Kacheln im Browser-Cache nicht nehmen
        .then(async (r) => {
          if (r.status === 404) {
            this.onVersionChange?.();
            throw new Error('neuer Netzstand');
          }
          if (!r.ok) throw new Error(`Netz-Kachel ${k}: HTTP ${r.status}`);
          this.addChunk(decodeChunk(await r.arrayBuffer()));
        })
        .catch((e) => console.warn(e)) // nicht endlos neu versuchen
        .finally(() => this.tileState.set(k, true));
      this.tileState.set(k, p);
      wait.push(p);
    }
    await Promise.all(wait);
    return fresh;
  }

  /** Kacheln um einen Punkt (ring 1: 3 × 3). */
  ensureAround(lon: number, lat: number, ring = 1): Promise<boolean> {
    const cell = this.net?.cell ?? 0.5;
    const keys: number[] = [];
    for (let dy = -ring; dy <= ring; dy++)
      for (let dx = -ring; dx <= ring; dx++) keys.push(this.tileAt(lon + dx * cell, lat + dy * cell));
    return this.ensureTiles(keys);
  }

  /** Einzelne Gleisstücke und Knoten (unvollständig) nachschlagen. */
  private async lookup(paths: number[], nodes: number[]): Promise<boolean> {
    if (!this.net || (!paths.length && !nodes.length)) return false;
    for (let i = 0; i < Math.max(paths.length, nodes.length); i += 10000) {
      const r = await fetch('/api/net/lookup', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ paths: paths.slice(i, i + 10000), nodes: nodes.slice(i, i + 10000) }),
      });
      if (!r.ok) throw new Error(`Netz: HTTP ${r.status}`);
      this.addChunk(decodeChunk(await r.arrayBuffer()));
    }
    return true;
  }

  /** Gleisstücke (samt Endknoten) laden, die noch fehlen – z. B. für fahrende Züge und Zugläufe. */
  ensurePaths(ids: Iterable<number>): Promise<boolean> {
    return this.lookup([...new Set(ids)].filter((id) => !this.hasPath(id)), []);
  }

  /** Die Kacheln dieser Knoten vollständig laden (unbekannte erst nachschlagen). */
  async ensureNodes(ids: Iterable<number>): Promise<boolean> {
    const list = [...new Set(ids)];
    const fresh = await this.lookup([], list.filter((id) => !this.nodeSlot.has(id)));
    return (await this.ensureTiles(this.tilesOf(list))) || fresh;
  }

  /** Alles entlang eines Fahrwegs vollständig laden (Halte, Bereiche, Abzweige). */
  async ensureSteps(steps: Step[]): Promise<boolean> {
    if (!this.net || !steps.length) return false;
    const fresh = await this.ensurePaths(steps.map((s) => s.path));
    const nodes = steps.filter((s) => this.hasPath(s.path)).flatMap((s) => [this.pFrom[s.path], this.pTo[s.path]]);
    return (await this.ensureTiles(this.tilesOf(nodes))) || fresh;
  }

  private tilesOf(nodes: number[]): number[] {
    const keys = new Set<number>();
    for (const n of nodes) {
      const s = this.nodeSlot.get(n);
      if (s !== undefined && !this.nFull[s] && this.nTile[s] >= 0) keys.add(this.nTile[s]);
    }
    return [...keys];
  }

  /** Knoten einer noch nicht geladenen Kachel berührt? Dann die Kachel vormerken. */
  private note(node: number) {
    if (!this.net) return;
    const s = this.nodeSlot.get(node);
    if (s !== undefined && !this.nFull[s] && this.nTile[s] >= 0 && this.tileState.get(this.nTile[s]) !== true)
      this.missing.add(this.nTile[s]);
  }

  /** Vorgemerkte, noch fehlende Kacheln (danach leer). */
  takeMissing(): number[] {
    const out = [...this.missing];
    this.missing.clear();
    return out;
  }

  private reserveNodes(n: number) {
    if (this.nLon.length >= n) return;
    this.nLon = grow(this.nLon, n);
    this.nLat = grow(this.nLat, n);
    this.nKind = grow(this.nKind, n);
    this.nRev = grow(this.nRev, n);
    this.nTile = grow(this.nTile, n);
    this.nFull = grow(this.nFull, n);
    this.nEndStart = grow(this.nEndStart, n);
    this.nEndLen = grow(this.nEndLen, n);
  }

  /** Ist das Gleisstück geladen? */
  hasPath(id: number): boolean {
    return id >= 0 && id < this.pFlags.length && (this.pFlags[id] & PRESENT) !== 0;
  }

  path(id: number): PathInfo {
    if (!this.hasPath(id)) throw new Error(`Pfad ${id} unbekannt`);
    const p: PathInfo = {
      id,
      from: this.pFrom[id],
      to: this.pTo[id],
      length: this.pLen[id],
      railway: this.strings[this.pRail[id]],
      service: this.strings[this.pService[id]] || null,
      name: this.strings[this.pName[id]] || null,
      power: this.strings[this.pPower[id]],
    };
    if (this.pFlags[id] & CONSTRUCTION) p.construction = true;
    return p;
  }

  entry(s: Step): number {
    if (!this.hasPath(s.path)) throw new Error(`Pfad ${s.path} unbekannt`);
    return s.dir > 0 ? this.pFrom[s.path] : this.pTo[s.path];
  }

  exit(s: Step): number {
    if (!this.hasPath(s.path)) throw new Error(`Pfad ${s.path} unbekannt`);
    return s.dir > 0 ? this.pTo[s.path] : this.pFrom[s.path];
  }

  /** Pfade, in die man am Ende von s ohne Richtungswechsel weiterfahren darf.
   *  note = false: fehlende Kachel nicht vormerken (z. B. Zugspitze fahrender Züge). */
  continuations(s: Step, note = true): Step[] {
    if (note && this.net && this.hasPath(s.path)) this.note(s.dir > 0 ? this.pTo[s.path] : this.pFrom[s.path]);
    const k = s.path * 2 + (s.dir > 0 ? 1 : 0);
    const start = k < this.tStart.length ? this.tStart[k] : -1;
    if (start < 0) return [];
    const out: Step[] = [];
    for (let i = start, e = start + this.tLen[k]; i < e; i++) out.push(stepFromKey(this.transPool[i]));
    return out;
  }

  private divBits(a: Step, b: Step): number {
    const k = a.path * 2 + (a.dir > 0 ? 1 : 0);
    const start = k < this.tStart.length ? this.tStart[k] : -1;
    if (start < 0) return 0;
    const entry = b.path * 2 + (b.dir > 0 ? 0 : 1);
    for (let i = start, e = start + this.tLen[k]; i < e; i++) if (this.transPool[i] === entry) return this.transDiv[i];
    return 0;
  }

  /** Führt der Übergang von a nach b durch den abzweigenden Strang einer Weiche (nach Winkel oder Gleisart)? */
  diverging(a: Step, b: Step): boolean {
    return this.divBits(a, b) !== 0;
  }

  /** Bremst die Fahrzeitrechnung dort auf SWITCH_KMH (abzweigend nach dem Winkel, network.Graph.Diverging)? */
  private slowSwitch(a: Step, b: Step): boolean {
    return (this.divBits(a, b) & 1) !== 0;
  }

  /** Abzweigende Weichenfahrten entlang der Schritte (from: Schritt davor, z. B. die Zugspitze). */
  switchCount(steps: Step[], from?: Step): number {
    let n = 0;
    let prev = from;
    for (const s of steps) {
      if (prev && this.diverging(prev, s)) n++;
      prev = s;
    }
    return n;
  }

  /** Mittlere Höchstgeschwindigkeit eines Schritts in Fahrtrichtung (km/h, 0 = unbekannt). */
  speed(s: Step): number {
    if (!this.hasPath(s.path)) return 0;
    return s.dir > 0 ? this.pVf[s.path] : this.pVb[s.path];
  }

  /**
   * Durchschnittsgeschwindigkeit (km/h) bei ausgefahrener Höchstgeschwindigkeit – Strecke durch Fahrzeit,
   * im abzweigenden Strang einer Weiche höchstens SWITCH_KMH (wie die Fahrzeitrechnung). Ohne
   * Beschleunigen, Bremsen und Zug; undefined, wenn für den Großteil keine Geschwindigkeit bekannt ist.
   */
  meanSpeed(steps: Step[], from?: Step): number | undefined {
    let len = 0;
    let hours = 0;
    let all = 0;
    const div = steps.map((s, i) => {
      const prev = i ? steps[i - 1] : from;
      return !!prev && this.slowSwitch(prev, s);
    });
    steps.forEach((s, i) => {
      const l = this.pLen[s.path];
      all += l;
      const v = this.speed(s);
      if (!v) return;
      // Weichenbereich am Anfang (Einfahrt) bzw. Ende (Ausfahrt) dieses Schritts
      const slowA = div[i] ? Math.min(SWITCH_ZONE, l) : 0;
      const slowB = i + 1 < steps.length && div[i + 1] ? Math.min(SWITCH_ZONE, l - slowA) : 0;
      const slow = Math.min(v, SWITCH_KMH);
      len += l;
      hours += (l - slowA - slowB) / v + (slowA + slowB) / slow;
    });
    if (!hours || len < all * 0.5) return undefined;
    return len / hours;
  }

  /** Alle Pfade, über die man einen Knoten verlassen kann. */
  departures(node: number): Step[] {
    this.note(node);
    const s = this.nodeSlot.get(node);
    if (s === undefined || this.nEndStart[s] < 0) return [];
    const out: Step[] = [];
    for (let i = this.nEndStart[s], e = i + this.nEndLen[s]; i < e; i++) out.push(stepFromKey(this.endPool[i]));
    return out;
  }

  canReverse(node: number): boolean {
    const s = this.nodeSlot.get(node);
    return s !== undefined && this.nRev[s] === 1;
  }

  /** Rangierwende (wie network.CanShunt): selbst geplant auch an jedem Knoten eines Bahnhofsbereichs und dort,
   *  wo nur Nebengleise zusammenkommen – Rangier-, Abstell- und Anschlussgleise (nie an einem Streckengleis). */
  canShunt(node: number): boolean {
    if (this.canReverse(node) || this.zoneOfNode.has(node)) return true;
    const ends = this.departures(node);
    return ends.length > 0 && ends.every((e) => ['yard', 'siding', 'spur'].includes(this.strings[this.pService[e.path]]));
  }

  stopAt(node: number): StopInfo | undefined {
    return this.stopsByNode.get(node);
  }

  /** Lage eines Knotens. */
  nodeCoord(node: number): LngLat {
    const s = this.nodeSlot.get(node);
    return s === undefined ? [0, 0] : [this.nLon[s], this.nLat[s]];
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
    const missing = [...new Set(steps.map((s) => s.path))].filter((id) => !this.geom.has(id) && this.hasPath(id));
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
    const z = this.zoneOfNode.get(node);
    if (z && this.net) for (const k of z.tiles) if (this.tileState.get(k) !== true) this.missing.add(k);
    return z;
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
    if (!this.hasPath(s.path)) throw new Error(`Pfad ${s.path} unbekannt`);
    const service = this.strings[this.pService[s.path]];
    const len = this.pLen[s.path];
    return !service || service === 'crossover' ? len : len * 3;
  }

  pathCost(steps: Step[]): number {
    return steps.reduce((sum, s) => sum + this.cost(s), 0);
  }

  departuresAfterHalt(arrival: Step): Step[] {
    const out = this.continuations(arrival);
    if (this.canReverse(this.exit(arrival))) out.push({ path: arrival.path, dir: arrival.dir === 1 ? -1 : 1 });
    return out;
  }

  /** Wegkosten zum Vergleichen: erst die abzweigenden Weichenfahrten, dann die Länge (from: Schritt davor). */
  routeCost(steps: Step[], from?: Step): number {
    return this.switchCount(steps, from) * SWITCH_PENALTY + this.pathCost(steps);
  }

  /** Weg mit den wenigsten abzweigenden Weichenfahrten, dann kürzester, zu jeder erreichbaren Ausfahrt
   *  (inklusive Ausfahrtsschritt). from: Schritt, mit dem der Zug in den Bereich einfährt. */
  zoneExits(z: Zone, starts: Step[], from?: Step): { exit: Step; path: Step[] }[] {
    const res = this.zoneSearch(starts, (s) => (this.isExit(z, s) ? [true, false] : [false, z.paths.has(s.path)]), from);
    return [...res.values()].map((path) => ({ exit: path[path.length - 1], path }));
  }

  /**
   * Alle sinnvollen Wege durch den Bereich zur Ausfahrt exit (inklusive Ausfahrtsschritt): jeder Weg
   * höchstens maxCost lang, jedes Gleis höchstens einmal, und kein Weg, der nur ein Umweg über
   * dieselben Gleise eines anderen ist. Höchstens limit+1 Wege (mehr braucht der Aufrufer nicht zu
   * wissen). Für die Wahl „über welches Gleis“ beim Durchfahren.
   */
  zoneRoutesTo(z: Zone, starts: Step[], exit: Step, maxCost: number, limit = 4, from?: Step): Step[][] {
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
    // Umwege aussortieren: Wege, deren Gleise alle schon in einem besseren Weg vorkommen, und doppelte
    // (besser: weniger abzweigende Weichenfahrten, dann kürzer)
    const sig = (p: Step[]) => new Set(p.map((s) => s.path));
    found.sort((a, b) => this.routeCost(a, from) - this.routeCost(b, from));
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
  zoneHalts(z: Zone, starts: Step[], from?: Step): Map<number, Step[]> {
    const res = this.zoneSearch(
      starts,
      (s) => (z.paths.has(s.path) ? [this.stopAt(this.exit(s)) !== undefined, true] : [false, false]),
      from,
    );
    const out = new Map<number, Step[]>();
    for (const path of res.values()) {
      const node = this.exit(path[path.length - 1]);
      const old = out.get(node);
      if (!old || this.routeCost(path, from) < this.routeCost(old, from)) out.set(node, path);
    }
    return out;
  }

  /** Dijkstra über Schritte (Kosten wie routeCost). classify: [ist Ziel, weitersuchen]; from: Schritt davor. */
  private zoneSearch(starts: Step[], classify: (s: Step) => [boolean, boolean], from?: Step): Map<string, Step[]> {
    const dist = new Map<string, number>();
    const prev = new Map<string, Step>();
    const heap = new MinHeap<{ step: Step; cost: number }>((a, b) => a.cost - b.cost);
    for (const s of starts) {
      const c = this.cost(s) + (from && this.diverging(from, s) ? SWITCH_PENALTY : 0);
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
        const c = cost + this.cost(next) + (this.diverging(step, next) ? SWITCH_PENALTY : 0);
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
