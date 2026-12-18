// Umbau mit Teilen: Gelenkfahrzeuge im Editor verlängern, kürzen und das Endteil tauschen.
// Spiegelt game.PartsRebuild / game.PartsFee im Server (Gebühr 5 % des umgebauten Fahrzeugs).
import type { UnitType } from './api';

export interface Family {
  id: string;
  name: string;
  name_en?: string;
  sections: number[];
  head: string;
  mid?: string;
  tail?: string; // ohne Führerstand
  tail_cab?: string; // mit Führerstand
}

/** Ein Gelenkfahrzeug im Zug: [start, end) in der Teileliste. */
export interface ArtVehicle {
  family: Family;
  start: number;
  end: number;
  sections: number;
  cab: boolean;
}

type Lookup = (id: string) => UnitType | undefined;

/** Fahrzeuge eines Zuges: Ein Gelenkfahrzeug beginnt mit dem Kopfteil, Mittel- und Endteile gehören dazu. */
function spans(ids: string[], get: Lookup): [number, number][] {
  const out: [number, number][] = [];
  ids.forEach((id, i) => {
    const p = get(id)?.part;
    if (i > 0 && (p === 'mitte' || p === 'ende')) out[out.length - 1][1] = i + 1;
    else out.push([i, i + 1]);
  });
  return out;
}

export function articulated(ids: string[], get: Lookup, families: Map<string, Family>): ArtVehicle[] {
  const out: ArtVehicle[] = [];
  for (const [start, end] of spans(ids, get)) {
    const head = get(ids[start]);
    const family = head?.part === 'kopf' && head.coupling ? families.get(head.coupling) : undefined;
    if (!family) continue;
    out.push({ family, start, end, sections: end - start, cab: !!family.tail_cab && ids[end - 1] === family.tail_cab });
  }
  return out;
}

/** Teile eines Fahrzeugs der Familie mit n Teilen. */
export function composition(f: Family, n: number, cab: boolean): string[] {
  const tail = (cab ? f.tail_cab : f.tail) ?? f.tail_cab ?? f.tail!;
  return [f.head, ...Array<string>(Math.max(0, n - 2)).fill(f.mid ?? ''), tail];
}

/** Zug mit einem geänderten Gelenkfahrzeug. */
export function withVehicle(ids: string[], v: ArtVehicle, n: number, cab: boolean): string[] {
  return [...ids.slice(0, v.start), ...composition(v.family, n, cab), ...ids.slice(v.end)];
}

/** Umgebaute Gelenkfahrzeuge (neue Zusammenstellung): gleiche gelten als unverändert, übrige je
 *  Familie paarweise – wie game.PartsRebuild. */
export function partsRebuild(old: string[], next: string[], get: Lookup, families: Map<string, Family>): string[][] {
  const byFam = (ids: string[]) => {
    const m = new Map<string, string[][]>();
    for (const v of articulated(ids, get, families)) m.set(v.family.id, [...(m.get(v.family.id) ?? []), ids.slice(v.start, v.end)]);
    return m;
  };
  const o = byFam(old);
  const out: string[][] = [];
  for (const [fam, nv] of byFam(next)) {
    const ov = [...(o.get(fam) ?? [])];
    const rest: string[][] = [];
    for (const v of nv) {
      const i = ov.findIndex((x) => x.join() === v.join());
      if (i >= 0) ov.splice(i, 1);
      else rest.push(v);
    }
    out.push(...rest.slice(0, Math.min(rest.length, ov.length)));
  }
  return out;
}

/** Werkstattgebühr in Cent (Anteil am Neupreis je umgebautem Fahrzeug). */
export function partsFee(rebuilt: string[][], get: Lookup, share: number): number {
  return rebuilt.reduce((s, v) => s + Math.floor(v.reduce((p, id) => p + (get(id)?.price ?? 0) * 100, 0) * share), 0);
}
