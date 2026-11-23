import type { GraphJSON, LngLat, PathInfo, Step, StopInfo } from './graph';

// ── Anmeldung ────────────────────────────────────────────────────────────────
// Vorerst nur mit Namen; die Spieler-ID merkt sich der Browser und schickt sie mit.

const PLAYER_KEY = 'trainsim.player';

export function storedPlayerId(): number | null {
  try {
    const v = localStorage.getItem(PLAYER_KEY);
    return v ? Number(v) : null;
  } catch {
    return null;
  }
}

export function storePlayerId(id: number | null) {
  try {
    if (id === null) localStorage.removeItem(PLAYER_KEY);
    else localStorage.setItem(PLAYER_KEY, String(id));
  } catch {
    /* privater Modus o. Ä. – dann eben nur für diese Sitzung */
  }
}

let playerId: number | null = storedPlayerId();
export const setPlayer = (id: number | null) => {
  playerId = id;
  storePlayerId(id);
};

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  if (playerId !== null) headers.set('X-Player', String(playerId));
  if (init.body) headers.set('Content-Type', 'application/json');
  const res = await fetch(path, { ...init, headers });
  if (!res.ok) {
    let msg = `${res.status} ${res.statusText}`;
    try {
      msg = (await res.json()).error ?? msg;
    } catch {
      /* Antwort war kein JSON */
    }
    throw new Error(msg);
  }
  return (res.status === 204 ? undefined : res.json()) as Promise<T>;
}

const post = <T>(path: string, body: unknown) => request<T>(path, { method: 'POST', body: JSON.stringify(body) });

// ── Netz ─────────────────────────────────────────────────────────────────────

interface Feature<G, P> {
  geometry: G;
  properties: P;
}
interface FC<G, P> {
  features: Feature<G, P>[];
}

export async function loadNetwork(): Promise<{ paths: PathInfo[]; stops: StopInfo[]; graph: GraphJSON }> {
  const [pathsFC, stopsFC, graph] = await Promise.all([
    request<FC<{ coordinates: LngLat[] }, Record<string, any>>>('/api/layer/paths'),
    request<FC<{ coordinates: LngLat }, Record<string, any>>>('/api/layer/stops'),
    request<GraphJSON>('/api/graph'),
  ]);
  const paths = pathsFC.features.map(({ geometry, properties: p }) => ({
    id: p.id,
    from: p.from_node,
    to: p.to_node,
    length: Number(p.length_m),
    railway: p.railway,
    service: p.service,
    name: p.name,
    coords: geometry.coordinates,
  }));
  const stops = stopsFC.features.map(({ geometry, properties: p }) => ({
    id: p.id,
    node: p.node_id,
    station: p.station ?? '(ohne Namen)',
    trackRef: p.track_ref,
    source: p.source,
    coord: geometry.coordinates,
  }));
  return { paths, stops, graph };
}

// ── Zugläufe ─────────────────────────────────────────────────────────────────

export interface HaltRef {
  name?: string;
  track_ref?: string;
}

export interface RouteData {
  steps: Step[];
  halts: number[];
  any_track?: number[];
}

export interface SavedRoute {
  id: number;
  player_id?: number;
  name: string;
  route: RouteData;
  halts: HaltRef[];
  start_place?: string;
  length_m: number;
  status: 'ok' | 'review';
  problem?: string;
  created_at: string;
}

export const listRoutes = () => request<SavedRoute[]>('/api/routes');
export const saveRoute = (name: string, route: RouteData) => post<SavedRoute>('/api/routes', { name, route });
export const deleteRoute = (id: number) => request<void>(`/api/routes/${id}`, { method: 'DELETE' });

// ── Spieler, Basen, Fahrzeuge, Fahrten ───────────────────────────────────────

export interface Player {
  id: number;
  name: string;
  vehicle_tokens: number;
  base_tokens: number;
}

export interface VehicleType {
  id: string;
  name: string;
  mode: string;
  railways: string[];
  vmax_kmh: number;
}

export interface Base {
  id: number;
  mode: string;
  station_name: string;
  place?: string;
  stop_node?: number;
}

export interface Vehicle {
  id: number;
  type: string;
  name: string;
  gauge: string;
  location_name?: string;
  place?: string; // fehlt = unterwegs
  at_base: boolean;
}

export interface Me {
  player: Player;
  bases: Base[];
  vehicles: Vehicle[];
  game_speed: number;
  dev_mode: boolean;
}

export interface Profile {
  points: { d: number; t: number }[];
  halts: { pos: number; d: number; arr: number; dep: number }[];
  length: number;
  duration: number;
}

export interface Run {
  id: number;
  vehicle_id: number;
  player_id: number;
  player_name: string;
  vehicle_name: string;
  vehicle_type: string;
  route_name: string;
  route: RouteData;
  halt_names: string[];
  profile: Profile;
  departed_at: string;
  arrives_at: string;
  end_name: string;
}

export const login = (name: string) => post<Player>('/api/login', { name });
export const loadMe = () => request<Me>('/api/me');
export const loadVehicleTypes = () => request<{ types: VehicleType[]; game_speed: number }>('/api/vehicle-types');
export const createBase = (stopNode: number) => post<Base>('/api/bases', { stop_node: stopNode });
export const buyVehicle = (baseId: number, type: string) => post<Vehicle>(`/api/bases/${baseId}/vehicles`, { type });
export const rebuildVehicle = (id: number, type: string) =>
  request<void>(`/api/vehicles/${id}`, { method: 'PATCH', body: JSON.stringify({ type }) });
export const sellVehicle = (id: number) => request<void>(`/api/vehicles/${id}`, { method: 'DELETE' });
export const dispatch = (vehicleId: number, routeId: number) => post<Run>('/api/runs', { vehicle_id: vehicleId, route_id: routeId });
export const loadRuns = () => request<{ runs: Run[]; server_time: string; game_speed: number }>('/api/runs');
export const devGrant = (vehicles: number, bases: number) => post<void>('/api/dev/grant', { vehicles, bases });
