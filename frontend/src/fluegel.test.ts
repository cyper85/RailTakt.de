import { describe, expect, it } from 'vitest';
import { coupling, normalizeRows, partName, partRows, removePart, togglePart } from './fluegel';

// RB 23/46: Erfurt–Arnstadt gemeinsam, Arnstadt–Saalfeld (A) und Arnstadt–Ilmenau (B), zurück, vereinigt nach Erfurt
const rb = [[0, 1], [0], [1], [0], [1], [0, 1]];

describe('Flügelzug im Umlauf-Editor', () => {
  it('benennt Teile', () => {
    expect(partName(0)).toBe('Teil A');
    expect(partName(2)).toBe('Teil C');
  });

  it('ergänzt Zeilen und hält die erste bei allen Teilen', () => {
    expect(normalizeRows([[0]], 3, 2)).toEqual([
      [0, 1],
      [0, 1],
      [0, 1],
    ]);
    expect(
      normalizeRows(
        [
          [0, 1, 2],
          [2, 0],
        ],
        2,
        2,
      ),
    ).toEqual([[0, 1], [0]]);
    expect(togglePart(rb, 0, 1)).toBe(rb);
    expect(togglePart(rb, 1, 1)[1]).toEqual([0, 1]);
    expect(togglePart(rb, 5, 0)[5]).toEqual([1]);
  });

  it('entfernt einen Teil', () => {
    expect(removePart([[0, 1, 2], [2], [0, 1]], 1)).toEqual([[0, 1], [1], [0]]);
  });

  it('erkennt Flügeln und Vereinigen (auch nach Dauerhalt)', () => {
    expect(partRows(rb, 1)).toEqual([0, 2, 4, 5]);
    expect(coupling(rb, 1)).toBe('split');
    expect(coupling(rb, 2)).toBe('split');
    expect(coupling(rb, 3)).toBe('');
    expect(coupling(rb, 5)).toBe('join');
    expect(coupling(rb, 0)).toBe('');
    // Teil B bleibt in Mitte stehen, während A nach Ost und zurück fährt
    const stay = [[0, 1], [0], [0], [0, 1]];
    expect(coupling(stay, 3)).toBe('join');
  });
});
