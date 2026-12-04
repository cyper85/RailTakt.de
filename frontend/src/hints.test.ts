import { describe, expect, it } from 'vitest';
import { currentHint, type HintContext } from './hints';

const base: HintContext = {
  tab: 'fleet', planning: false, inZone: false, editing: false, broken: 0, waiting: false,
  unlocked: [], money: 2_000_000, hasBases: true, tutorial: false,
};

describe('currentHint', () => {
  it('zeigt nichts ohne Anlass', () => {
    expect(currentHint(base, new Set())).toBeUndefined();
  });
  it('Dringendes geht vor', () => {
    expect(currentHint({ ...base, planning: true, broken: 1 }, new Set())?.key).toBe('breakdown');
  });
  it('gezeigte Hinweise kommen nicht wieder', () => {
    expect(currentHint({ ...base, tab: 'stats' }, new Set(['stats']))).toBeUndefined();
  });
  it('„*“ schaltet alle ab', () => {
    expect(currentHint({ ...base, broken: 2 }, new Set(['*']))).toBeUndefined();
  });
  it('während des Tutorials nur, was es nicht schon erklärt', () => {
    expect(currentHint({ ...base, planning: true, tutorial: true }, new Set())).toBeUndefined();
    expect(currentHint({ ...base, planning: true, inZone: true, tutorial: true }, new Set())?.key).toBe('zone');
  });
  it('Takt: erst freigeschaltet-Meldung, im Reiter die Erklärung', () => {
    expect(currentHint({ ...base, unlocked: ['schedule'] }, new Set())?.key).toBe('takt_unlocked');
    expect(currentHint({ ...base, unlocked: ['schedule'], tab: 'takt' }, new Set())?.key).toBe('takt');
  });
});
