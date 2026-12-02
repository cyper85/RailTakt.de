import { describe, expect, it } from 'vitest';
import { testGraph } from './testnet';

const g = testGraph();
const zoneB = () => g.zoneOf(3)!;

describe('Graph', () => {
  it('kennt Ein- und Ausfahrt eines Schritts in beiden Richtungen', () => {
    expect(g.entry({ path: 2, dir: 1 })).toBe(2);
    expect(g.exit({ path: 2, dir: 1 })).toBe(3);
    expect(g.entry({ path: 2, dir: -1 })).toBe(3);
    expect(g.exit({ path: 2, dir: -1 })).toBe(2);
  });

  it('fährt nur über erlaubte Übergänge weiter', () => {
    expect(g.continuations({ path: 1, dir: 1 })).toEqual([
      { path: 2, dir: 1 },
      { path: 8, dir: 1 },
    ]);
    // Gegenrichtung: von Gleis 2 zurück nur auf Gleis 1 (nicht aufs Abstellgleis – kein Übergang 2↔8)
    expect(g.continuations({ path: 2, dir: -1 })).toEqual([{ path: 1, dir: -1 }]);
    expect(g.continuations({ path: 7, dir: 1 })).toEqual([]); // Gleisende
  });

  it('wendet nur, wo es erlaubt ist', () => {
    expect(g.departuresAfterHalt({ path: 7, dir: 1 })).toEqual([{ path: 7, dir: -1 }]);
    expect(g.departuresAfterHalt({ path: 3, dir: 1 })).toEqual([{ path: 4, dir: 1 }]);
  });

  it('macht Nebengleise beim Suchen teurer', () => {
    expect(g.pathCost([{ path: 1, dir: 1 }])).toBe(1000);
    expect(g.pathCost([{ path: 8, dir: 1 }])).toBe(600);
  });

  it('erkennt Einfahrt und Ausfahrt eines Bahnhofsbereichs', () => {
    expect(g.entersZone({ path: 2, dir: 1 })?.name).toBe('B');
    expect(g.entersZone({ path: 3, dir: 1 })).toBeUndefined(); // schon drin
    expect(g.isExit(zoneB(), { path: 7, dir: 1 })).toBe(true);
    expect(g.isExit(zoneB(), { path: 2, dir: 1 })).toBe(false);
  });

  it('findet den kürzesten Weg zur Ausfahrt', () => {
    const exits = g.zoneExits(zoneB(), g.continuations({ path: 2, dir: 1 }));
    expect(exits).toHaveLength(1);
    expect(exits[0].path.map((s) => s.path)).toEqual([3, 4, 7]); // Gleis 1 ist kürzer
  });

  it('bietet beide Bahnsteiggleise als Weg zur Ausfahrt an, kürzester zuerst', () => {
    const starts = g.continuations({ path: 2, dir: 1 });
    const routes = g.zoneRoutesTo(zoneB(), starts, { path: 7, dir: 1 }, 5000);
    expect(routes.map((r) => r.map((s) => s.path))).toEqual([
      [3, 4, 7],
      [5, 6, 7],
    ]);
    // zu knappes Kostenlimit: nur der kürzere Weg
    expect(g.zoneRoutesTo(zoneB(), starts, { path: 7, dir: 1 }, 1610)).toHaveLength(1);
  });

  it('findet jede Halteposition im Bereich', () => {
    const halts = g.zoneHalts(zoneB(), g.continuations({ path: 2, dir: 1 }));
    expect([...halts.keys()].sort()).toEqual([4, 5]);
    expect(halts.get(5)!.map((s) => s.path)).toEqual([5]);
  });

  it('nimmt ohne Geometrie die Gerade zwischen den Knoten', () => {
    expect(g.coords({ path: 1, dir: -1 })).toEqual([
      [11.01, 50],
      [11.0, 50],
    ]);
    expect(g.line([{ path: 1, dir: 1 }, { path: 2, dir: 1 }])).toHaveLength(3);
  });
});

describe('Rangierwende', () => {
  it('wendet am Abstellgleis auch außerhalb des Bahnhofsbereichs', () => {
    const g = testGraph();
    expect(g.canReverse(8)).toBe(false); // im Testnetz ohne Wendeerlaubnis …
    expect(g.canShunt(8)).toBe(true); // … aber nur am Abstellgleis gelegen: Rangierwende erlaubt
    expect(g.canShunt(2)).toBe(false); // Abzweig von der Strecke
  });
});
