import { describe, expect, it } from 'vitest';
import { Graph, type GraphJSON } from './graph';
import { Planner } from './planner';

/**
 * Zweigleisige Strecke X–Y nach Osten durch einen langen Bahnhofsbereich Z:
 *
 *   Nordgleis  9 ───────────── 5 ──6── p7 ─────────── 10 ┐
 *                             /                          ├ Bereich Y
 *   Südgleis   1 ── p1 ── 2 ─ 3 ─── 4 ── p4 ─────────── 8 ┘
 *
 * Der Zug kommt auf dem Südgleis (in Fahrtrichtung rechts); Z: Knoten 2–6. Ins Nordgleis geht es nur über
 * den Gleiswechsel p5 (zwei abzweigende Weichenfahrten, 40 km/h); beide Ausfahrten liegen versetzt.
 */
function doubleTrack(): Graph {
  const S = 50.0;
  const N = 50.00004; // gut 4 m nördlich
  const net: GraphJSON = {
    version: 't',
    nodes: [
      [1, 'stop', true, 10.0, S],
      [2, 'switch', false, 10.01, S],
      [3, 'switch', false, 10.012, S],
      [4, 'switch', false, 10.02, S],
      [5, 'switch', false, 10.0135, N],
      [6, 'switch', false, 10.022, N],
      [8, 'switch', false, 10.04, S],
      [9, 'stop', true, 10.0, N],
      [10, 'switch', false, 10.04, N],
    ],
    paths: [
      [1, 1, 2, 715, 'rail', '', 'X–Y', 'ac', false, 160, 160],
      [2, 2, 3, 143, 'rail', '', 'X–Y', 'ac', false, 100, 100],
      [3, 3, 4, 572, 'rail', '', 'X–Y', 'ac', false, 100, 100],
      [4, 4, 8, 1430, 'rail', '', 'X–Y', 'ac', false, 160, 160],
      [5, 3, 5, 107, 'rail', 'crossover', '', 'ac', false, 40, 40],
      [6, 5, 6, 608, 'rail', '', 'X–Y', 'ac', false, 100, 100],
      [7, 6, 10, 1287, 'rail', '', 'X–Y', 'ac', false, 160, 160],
      [9, 9, 5, 965, 'rail', '', 'X–Y', 'ac', false, 160, 160],
    ],
    transitions: [
      [1, 1, 2, 0],
      [2, 1, 3, 0],
      [2, 1, 5, 0, true],
      [5, 1, 6, 0, true],
      [9, 1, 6, 0],
      [3, 1, 4, 0],
      [6, 1, 7, 0],
    ],
    zones: [
      [1, 'Z', [2, 3, 4, 5, 6], [2, 3, 5, 6]],
      [2, 'Y', [8, 10], []],
    ],
  };
  return new Graph([{ id: 1, node: 1, station: 'A', trackRef: null, source: '', coord: [10, S] }], net);
}

describe('Ausfahrten nach Weichenfahrten', () => {
  it('bietet das eigene Gleis zuerst an, mit rechts/links, Regel-/Gegengleis und Geschwindigkeit', () => {
    const p = new Planner(doubleTrack());
    p.start(1);
    p.chooseLine(p.view()!.lines[0]); // einzige Abfahrt in A
    const v = p.view()!;
    expect(v.mode).toBe('zoneEntry');
    const [first, second] = v.lines;
    expect(v.lines).toHaveLength(2);
    expect(first.append.map((s) => s.path)).toEqual([2, 3, 4]);
    expect(first.switches).toBe(0);
    expect(first.recommended).toBe(true);
    expect(first.side).toBe('rechtes Gleis (Regelgleis)');
    expect(second.switches).toBe(2);
    expect(second.recommended).toBeUndefined();
    expect(second.side).toBe('linkes Gleis (Gegengleis)');
    // 2145 m: 715 m mit 100, 1430 m mit 160 → ≈ 133 km/h; über den Gleiswechsel langsamer
    expect(first.kmh!).toBeCloseTo(2145 / (715 / 100 + 1430 / 160), 5);
    expect(second.kmh!).toBeLessThan(first.kmh! - 10);
  });

  it('zählt abzweigende Weichenfahrten in beide Richtungen', () => {
    const g = doubleTrack();
    expect(g.diverging({ path: 2, dir: 1 }, { path: 5, dir: 1 })).toBe(true);
    expect(g.diverging({ path: 5, dir: -1 }, { path: 2, dir: -1 })).toBe(true);
    expect(g.diverging({ path: 2, dir: 1 }, { path: 3, dir: 1 })).toBe(false);
    expect(g.switchCount([2, 5, 6, 7].map((path) => ({ path, dir: 1 as const })))).toBe(2);
  });
});
