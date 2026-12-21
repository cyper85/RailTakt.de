import { describe, expect, it } from 'vitest';
import { Planner } from './planner';
import { testGraph } from './testnet';

/** Planer bis zur Einfahrt in Bahnhof B: Start in A, auf freier Strecke Gleis 2 statt Abstellgleis. */
function toZoneB() {
  const p = new Planner(testGraph());
  p.start(1);
  const v = p.view()!;
  expect(v.mode).toBe('open');
  p.chooseLine(v.lines[0]); // einzige Abfahrt in A
  const w = p.view()!;
  expect(w.mode).toBe('open');
  p.chooseLine(w.lines.find((l) => l.append[0].path === 2)!);
  return p;
}

describe('Planer', () => {
  it('bietet an der Weiche auf freier Strecke beide Wege an', () => {
    const p = new Planner(testGraph());
    p.start(1);
    p.chooseLine(p.view()!.lines[0]);
    const v = p.view()!;
    expect(v.lines.map((l) => l.append[0].path).sort()).toEqual([2, 8]);
    expect(v.mode === 'open' && v.canReverse).toBe(false);
  });

  it('zeigt an der Einfahrt Halte und Gleiswahl für die Durchfahrt', () => {
    const v = toZoneB().view()!;
    expect(v.mode).toBe('zoneEntry');
    if (v.mode !== 'zoneEntry') return;
    // „beliebiges Gleis“ für B, dann die beiden Gleise einzeln
    expect(v.halts.map((h) => [h.stop.trackRef, h.anyTrack])).toEqual([
      ['1', true],
      ['1', false],
      ['2', false],
    ]);
    expect(v.lines.map((l) => l.track)).toEqual(['Gleis egal – der Betrieb nimmt das freie', 'über Gleis 1', 'über Gleis 2']);
    expect(v.lines[0].anyPass).toBe(true);
  });

  it('Klick in die Karte: Halt mit „Gleis egal“, in der Liste gilt das gewählte Gleis', () => {
    const p = toZoneB();
    const v = p.view()!;
    if (v.mode !== 'zoneEntry') throw new Error(v.mode);
    p.chooseHalt(v.halts.find((h) => h.stop.trackRef === '2' && !h.anyTrack)!, true);
    expect(p.anyTrack.has(3)).toBe(true);
    p.undo();
    p.chooseHalt(v.halts.find((h) => h.stop.trackRef === '2' && !h.anyTrack)!);
    expect(p.anyTrack.has(3)).toBe(false);
  });

  it('hält an Gleis 2, fährt bis C durch und speichert bis zum letzten Halt', () => {
    const p = toZoneB();
    const v = p.view()!;
    if (v.mode !== 'zoneEntry') throw new Error(v.mode);
    p.chooseHalt(v.halts.find((h) => h.stop.trackRef === '2' && !h.anyTrack)!);
    expect(p.halts.has(3)).toBe(true);

    const h = p.view()!;
    expect(h.mode).toBe('zoneHalt');
    expect(h.lines).toHaveLength(1);
    p.chooseLine(h.lines[0]);
    expect(p.steps.map((s) => s.path)).toEqual([1, 2, 5, 6, 7]);
    expect(p.tipNode).toBe(7);

    expect(p.result()!.steps).toHaveLength(3); // endet am Halt in B
    p.toggleHalt(5);
    expect(p.result()).toEqual({ steps: p.steps, halts: [0, 3, 5], any_track: [], any_pass: [] });
    expect(p.stopsAlong().map((s) => `${s.stop.station}${s.stop.trackRef ?? ''}`)).toEqual(['A', 'B2', 'C']);
  });

  it('listet Stationen im Bahnhofsbereich auch ohne Halt – und behält sie nach dem Abwählen', () => {
    const p = toZoneB();
    const v = p.view()!;
    p.chooseLine(v.lines.find((l) => l.track === 'über Gleis 2')!);
    const names = () => p.stopsAlong().map((s) => `${s.stop.station}${s.stop.trackRef ?? ''}`);
    expect(names()).toEqual(['A', 'B2', 'C']);
    const b = p.stopsAlong().find((s) => s.stop.station === 'B')!;
    p.toggleHalt(b.pos);
    expect(p.halts.has(b.pos)).toBe(true);
    p.toggleHalt(b.pos);
    expect(names()).toEqual(['A', 'B2', 'C']);
  });

  it('merkt sich „Gleis egal“ bei der Durchfahrt', () => {
    const p = toZoneB();
    const v = p.view()!;
    p.chooseLine(v.lines.find((l) => l.anyPass)!);
    p.toggleHalt(p.steps.length);
    expect(p.result()!.any_pass).toEqual([2]); // Einfahrtsposition in B
  });

  it('wendet am Gleisende und steht wieder vor Bahnhof B', () => {
    const p = toZoneB();
    p.chooseLine(p.view()!.lines.find((l) => l.track === 'über Gleis 1')!);
    expect(p.tipNode).toBe(7);
    p.reverse();
    expect(p.steps.at(-1)).toEqual({ path: 7, dir: -1 });
    const v = p.view()!;
    expect(v.mode).toBe('zoneEntry');
    if (v.mode === 'zoneEntry') expect(v.halts.length).toBe(3);
  });

  it('macht Schritte rückgängig und plant ab einer Position neu', () => {
    const p = toZoneB();
    const before = p.steps.length;
    p.chooseLine(p.view()!.lines[1]);
    expect(p.steps.length).toBeGreaterThan(before);
    p.undo();
    expect(p.steps).toHaveLength(before);

    p.truncateAt(1);
    expect(p.steps.map((s) => s.path)).toEqual([1]);
    expect([...p.halts]).toEqual([0, 1]);
    expect(p.view()!.lines.map((l) => l.append[0].path).sort()).toEqual([2, 8]);
  });

  it('lädt einen gespeicherten Zuglauf zum Nachbearbeiten', () => {
    const p = new Planner(testGraph());
    p.load(5, 'A–C', true, {
      steps: [1, 2, 3, 4, 7].map((path) => ({ path, dir: 1 as const })),
      halts: [3, 5],
      any_track: [3],
    });
    expect(p.startNode).toBe(1);
    expect(p.editing).toEqual({ id: 5, name: 'A–C', locked: true });
    expect([...p.halts].sort()).toEqual([0, 3, 5]);
    expect(p.canAnyTrack(3)).toBe(true); // B hat zwei Gleise
    expect(p.canAnyTrack(5)).toBe(false); // C nur eins
  });
});

describe('Rangierwende', () => {
  it('erlaubt beim selbst gewählten Weg das Wenden an einer Weiche im Bahnhofsbereich', () => {
    const p = toZoneB();
    p.setManual(true);
    let v = p.view()!;
    expect(v.mode).toBe('manual');
    p.chooseLine(v.lines.find((l) => l.append[0].path === 3)!); // auf Gleis 1 bis zur Halteposition
    v = p.view()!;
    p.chooseLine(v.lines[0]); // weiter bis zur Ausfahrweiche 6 (keine Halteposition)
    expect(p.tipNode).toBe(6);
    v = p.view()!;
    expect(v.mode).toBe('manual');
    expect(v.mode === 'manual' && v.canReverse).toBe(true);
    p.reverse();
    expect(p.steps.at(-1)).toEqual({ path: 4, dir: -1 }); // zurück auf Gleis 1
  });

  it('wendet auf der freien Strecke weiterhin nur an Haltepositionen und Gleisenden', () => {
    const g = testGraph();
    expect(g.canShunt(2)).toBe(false); // Weiche auf der Strecke
    expect(g.canShunt(6)).toBe(true); // Weiche im Bahnhofsbereich B
    expect(g.canShunt(1)).toBe(true); // Gleisende A
  });
});
