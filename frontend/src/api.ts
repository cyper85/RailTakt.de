import type { GraphJSON, LngLat, PathInfo, Step, StopInfo } from './graph';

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
  name: string;
  route: RouteData;
  halts: HaltRef[];
  length_m: number;
  status: 'ok' | 'review';
  problem?: string;
  created_at: string;
}

async function json<T>(res: Response): Promise<T> {
  if (!res.ok) {
    let msg = `${res.status} ${res.statusText}`;
    try {
      msg = (await res.json()).error ?? msg;
    } catch {
      /* Antwort war kein JSON */
    }
    throw new Error(msg);
  }
  return res.json() as Promise<T>;
}

interface Feature<G, P> {
  geometry: G;
  properties: P;
}
interface FC<G, P> {
  features: Feature<G, P>[];
}

export async function loadNetwork(): Promise<{ paths: PathInfo[]; stops: StopInfo[]; graph: GraphJSON }> {
  const [pathsFC, stopsFC, graph] = await Promise.all([
    fetch('/api/layer/paths').then((r) => json<FC<{ coordinates: LngLat[] }, Record<string, any>>>(r)),
    fetch('/api/layer/stops').then((r) => json<FC<{ coordinates: LngLat }, Record<string, any>>>(r)),
    fetch('/api/graph').then((r) => json<GraphJSON>(r)),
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

export const listRoutes = () => fetch('/api/routes').then((r) => json<SavedRoute[]>(r));

export const saveRoute = (name: string, route: RouteData) =>
  fetch('/api/routes', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ name, route }),
  }).then((r) => json<SavedRoute>(r));

export const deleteRoute = async (id: number) => {
  const res = await fetch(`/api/routes/${id}`, { method: 'DELETE' });
  if (!res.ok) throw new Error(`Löschen fehlgeschlagen (${res.status})`);
};
