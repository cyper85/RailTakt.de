import { describe, expect, it } from 'vitest';
import { sections } from './timetable';

const km = (d: number, major = false) => ({ d: d * 1000, major });

describe('Abschnitte des Bildfahrplans', () => {
  it('kurze Zugläufe bleiben ein Abschnitt', () => {
    expect(sections([km(0), km(80), km(150)])).toEqual([{ i0: 0, i1: 2 }]);
  });
  it('lange Zugläufe werden an großen Bahnhöfen geteilt', () => {
    // 600 km: drei Abschnitte, Schnitte bei den großen Bahnhöfen um 200 und 400 km
    const st = [km(0, true), km(150), km(180, true), km(210), km(300), km(390), km(430, true), km(520), km(600, true)];
    expect(sections(st)).toEqual([
      { i0: 0, i1: 2 },
      { i0: 2, i1: 6 },
      { i0: 6, i1: 8 },
    ]);
  });
  it('ohne großen Bahnhof in der Nähe: nächste Station', () => {
    const st = [km(0), km(100), km(190), km(260), km(330), km(400)];
    expect(sections(st).map((s) => s.i1)).toEqual([2, 5]);
  });
});
