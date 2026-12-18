// Flügelzug im Umlauf-Editor: Zeilen (Zugläufe) × Spalten (Zugteile). rows[i] = Zugteile, die Zeile i
// fahren. Alle Teile fahren die erste Zeile (Taktabfahrt). Die Regeln prüft der Server
// (cmd/server/fluegel.go); hier nur der Entwurf und die Anzeige.

import { t } from './i18n';

export const MAX_PARTS = 4;
export const SPLIT_MIN = 3;
export const JOIN_MIN = 7;

export const partLetter = (j: number) => String.fromCharCode(65 + j);
export const partName = (j: number) => t('fluegel.part', { letter: partLetter(j) });

const all = (n: number) => Array.from({ length: n }, (_, j) => j);

/** Zeilen passend zu count Zuglaufen und n Teilen: fehlende Zeilen fahren alle Teile, die erste immer. */
export function normalizeRows(rows: number[][], count: number, n: number): number[][] {
  const out: number[][] = [];
  for (let i = 0; i < count; i++) {
    const row = i === 0 ? all(n) : (rows[i] ?? all(n)).filter((j) => j < n);
    out.push([...new Set(row)].sort((a, b) => a - b));
  }
  return out;
}

/** Häkchen umschalten (die erste Zeile bleibt bei allen Teilen). */
export function togglePart(rows: number[][], i: number, j: number): number[][] {
  if (i === 0) return rows;
  return rows.map((row, k) =>
    k !== i ? row : row.includes(j) ? row.filter((x) => x !== j) : [...row, j].sort((a, b) => a - b),
  );
}

/** Teil j entfernen – die Teile dahinter rücken auf. */
export function removePart(rows: number[][], j: number): number[][] {
  return rows.map((row) => row.filter((x) => x !== j).map((x) => (x > j ? x - 1 : x)));
}

/** Zeilen, die Teil j fährt. */
export function partRows(rows: number[][], j: number): number[] {
  return rows.flatMap((row, i) => (row.includes(j) ? [i] : []));
}

function prevRow(rows: number[][], j: number, i: number): number {
  const r = partRows(rows, j);
  const k = r.indexOf(i);
  return k < 0 ? -1 : r[(k - 1 + r.length) % r.length];
}

/** Was vor Zeile i geschieht: Flügeln (Teile trennen sich), Vereinigen (Teile aus verschiedenen
 *  Zeilen kuppeln) oder nichts. */
export function coupling(rows: number[][], i: number): 'split' | 'join' | '' {
  if (i === 0 || !rows[i]?.length) return '';
  const preds = [...new Set(rows[i].map((j) => prevRow(rows, j, i)).filter((p) => p >= 0))];
  if (preds.length > 1) return 'join';
  if (preds.length === 1 && rows[preds[0]].length !== rows[i].length) return 'split';
  return '';
}
