import { describe, expect, it } from 'vitest';
import type { Run, RunStatus } from './api';
import { LiveTrains } from './live';
import { testGraph } from './testnet';

const run = (id: number, arrives = '2026-12-19T12:00:00Z'): Run =>
  ({
    id, vehicle_id: id, player_id: 1, player_name: 'A', vehicle_name: 'Zug', vehicle_type: 'train', composition: [],
    route_name: 'R', route: { steps: [{ path: 1, dir: 1 }, { path: 2, dir: 1 }], halts: [0, 2] }, halt_names: ['A', 'B'],
    profile: { points: [], halts: [] } as unknown as Run['profile'], departed_at: '2026-12-19T11:00:00Z', arrives_at: arrives,
    end_name: 'B', fee: 0, revenue: 0, capacity: 0, halts_done: 0, on_board: 0, passengers: 0, wagons: 0,
  }) as Run;
const status = (id: number, arrives = '2026-12-19T12:00:00Z'): RunStatus =>
  ({ id, on_board: 0, wagons: 0, revenue: 0, arrives_at: arrives }) as RunStatus;
const now = '2026-12-19T11:30:00Z';

describe('LiveTrains: Fahrten einzeln nachladen', () => {
  it('lädt nur neue und neu geplante Fahrten, beendete fallen weg', () => {
    const live = new LiveTrains(testGraph());
    live.update([run(1), run(2)], now, 4, 0, 0);
    expect(live.patch([status(1), status(2)])).toEqual({ fetch: [], ended: false });
    // neue Fahrt 3, Fahrt 2 neu geplant (andere Ankunft), Fahrt 1 beendet
    expect(live.patch([status(2, '2026-12-19T12:05:00Z'), status(3)])).toEqual({ fetch: [2, 3], ended: true });
    live.merge([run(2, '2026-12-19T12:05:00Z'), run(3)], [2, 3], now, 4, 0, 0);
    expect(live.runs.map((r) => r.id).sort()).toEqual([2, 3]);
    expect(live.patch([status(2, '2026-12-19T12:05:00Z'), status(3)])).toEqual({ fetch: [], ended: false });
  });

  it('fragt Fahrten, die der Server nicht liefert, nicht bei jeder Statusmeldung erneut an', () => {
    const live = new LiveTrains(testGraph());
    live.update([run(1)], now, 4, 0, 0);
    expect(live.patch([status(1), status(9)]).fetch).toEqual([9]);
    live.merge([], [9], now, 4, 0, 0); // älterer Netzstand: kommt nicht
    expect(live.patch([status(1), status(9)]).fetch).toEqual([]);
  });
});

describe('DiffStore: Änderungen vom Push-Kanal', () => {
  it('wendet Änderungen erst nach einem vollständigen Stand an', async () => {
    const { DiffStore } = await import('./events');
    const s = new DiffStore<RunStatus>();
    expect(s.apply({ set: [status(1)] })).toBeNull();
    expect(s.apply({ reset: true, set: [status(1), status(2)] })?.map((r) => r.id)).toEqual([1, 2]);
    const next = s.apply({ set: [status(2, '2026-12-19T12:05:00Z'), status(3)], del: [1] });
    expect(next?.map((r) => [r.id, r.arrives_at])).toEqual([
      [2, '2026-12-19T12:05:00Z'],
      [3, '2026-12-19T12:00:00Z'],
    ]);
    s.clear();
    expect(s.apply({ set: [status(4)] })).toBeNull();
  });
});
