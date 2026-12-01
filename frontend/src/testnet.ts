// Kleines Testnetz für Graph und Planer (nur in Tests verwendet).
//
//   A(1) ──1── 2 ──2── 3 ┬─3── 4 (B Gl. 1) ──4─┬ 6 ──7── C(7)
//                        └─5── 5 (B Gl. 2) ──6─┘
//
// Bahnhofsbereich B: Knoten 3–6, Gleise 3–6. A und C sind Gleisenden, an denen der Zug wenden darf.
// Gleis 8 ist ein Abstellgleis an Knoten 2 (Nebengleis, kostet beim Suchen das Dreifache).
import { Graph, type GraphJSON, type StopInfo } from './graph';

const node = (id: number, kind: string, canReverse: boolean, lon: number, lat = 50): [number, string, boolean, number, number] => [
  id, kind, canReverse, lon, lat,
];
const path = (id: number, from: number, to: number, length: number, service = ''): GraphJSON['paths'][number] => [
  id, from, to, length, 'rail', service, '', 'n',
];

export const NET: GraphJSON = {
  version: 'test',
  nodes: [
    node(1, 'end', true, 11.0),
    node(2, 'switch', false, 11.01),
    node(3, 'switch', false, 11.02),
    node(4, 'joint', false, 11.025, 50.0002),
    node(5, 'joint', false, 11.025, 49.9998),
    node(6, 'switch', false, 11.03),
    node(7, 'end', true, 11.04),
    node(8, 'end', false, 11.01, 50.001),
  ],
  paths: [
    path(1, 1, 2, 1000),
    path(2, 2, 3, 1000),
    path(3, 3, 4, 300),
    path(4, 4, 6, 300),
    path(5, 3, 5, 320),
    path(6, 5, 6, 320),
    path(7, 6, 7, 1000),
    path(8, 2, 8, 200, 'siding'),
  ],
  // [id, Gleis a, Ende a, Gleis b, Ende b] (Ende 0 = Anfang, 1 = Ende des Gleises)
  transitions: [
    [1, 1, 1, 2, 0],
    [2, 1, 1, 8, 0],
    [3, 2, 1, 3, 0],
    [4, 2, 1, 5, 0],
    [5, 3, 1, 4, 0],
    [6, 5, 1, 6, 0],
    [7, 4, 1, 7, 0],
    [8, 6, 1, 7, 0],
  ],
  zones: [[100, 'B', [3, 4, 5, 6], [3, 4, 5, 6]]],
};

const stop = (id: number, n: number, station: string, trackRef: string | null = null): StopInfo => ({
  id, node: n, station, trackRef, source: 'osm', coord: [0, 0],
});

export const STOPS: StopInfo[] = [stop(1, 1, 'A'), stop(2, 4, 'B', '1'), stop(3, 5, 'B', '2'), stop(4, 7, 'C')];

export const testGraph = () => new Graph(STOPS, NET);
