import { describe, expect, it } from 'vitest';
import type { UnitType } from './api';
import { facesRear } from './live';

const u = (kind: UnitType['kind']) => ({ kind }) as UnitType;
const lok = u('loco');
const mw = u('car');
const sw = u('control');

describe('facesRear', () => {
  it('Wendezug: Steuerwagen am Ende zeigt nach hinten, am Anfang nach vorn', () => {
    expect(facesRear([lok, mw, mw, sw], 3)).toBe(true);
    expect(facesRear([sw, mw, mw, lok], 0)).toBe(false);
  });

  it('Doppeltraktion: mittlerer Steuerwagen zeigt zur Lok des anderen Zugteils', () => {
    const train = [lok, mw, mw, mw, sw, lok, mw, mw, mw, sw];
    expect(facesRear(train, 4)).toBe(true); // Lok dahinter
    expect(facesRear(train, 9)).toBe(true);
    const turned = [...train].reverse(); // sw, mw×3, lok, sw, mw×3, lok
    expect(facesRear(turned, 0)).toBe(false);
    expect(facesRear(turned, 5)).toBe(false); // Lok davor
  });

  it('ungerichtete Fahrzeuge zeigen nie nach hinten', () => {
    expect(facesRear([lok, mw, lok], 2)).toBe(false);
  });
});
