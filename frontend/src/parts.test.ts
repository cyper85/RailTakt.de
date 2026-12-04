import { describe, expect, it } from 'vitest';
import type { UnitType } from './api';
import { articulated, type Family, partsFee, partsRebuild, withVehicle } from './parts';

const vario: Family = { id: 'variobahn', name: 'Variobahn', sections: [5, 7], head: 'k', mid: 'm', tail: 'e', tail_cab: 'efs' };
const units: Record<string, Partial<UnitType>> = {
  k: { part: 'kopf', coupling: 'variobahn', price: 10000 },
  m: { part: 'mitte', coupling: 'variobahn', price: 5000 },
  e: { part: 'ende', coupling: 'variobahn', price: 10000 },
  efs: { part: 'ende', coupling: 'variobahn', price: 12000 },
  bw: { price: 3000 },
};
const get = (id: string) => units[id] as UnitType | undefined;
const fams = new Map([[vario.id, vario]]);
const five = ['k', 'm', 'm', 'm', 'efs'];

describe('Umbau mit Teilen', () => {
  it('erkennt Gelenkfahrzeuge mit Länge und Endteil', () => {
    const [a] = articulated([...five, 'bw'], get, fams);
    expect(a).toMatchObject({ start: 0, end: 5, sections: 5, cab: true });
  });
  it('verlängert und tauscht das Endteil an Ort und Stelle', () => {
    const [a] = articulated(['bw', ...five], get, fams);
    expect(withVehicle(['bw', ...five], a, 7, false)).toEqual(['bw', 'k', 'm', 'm', 'm', 'm', 'm', 'e']);
  });
  it('Gebühr nur für umgebaute Fahrzeuge', () => {
    expect(partsRebuild(five, five, get, fams)).toEqual([]);
    const seven = ['k', 'm', 'm', 'm', 'm', 'm', 'efs'];
    const r = partsRebuild(five, seven, get, fams);
    expect(r).toEqual([seven]);
    expect(partsFee(r, get, 0.05)).toBe(Math.floor((10000 + 5 * 5000 + 12000) * 100 * 0.05));
  });
});
