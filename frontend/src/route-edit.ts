// Zuglauf bearbeiten (Seitenfenster): Name, Halte und Betriebshalte auf einem gespeicherten Fahrweg.
// Der Zustand (RouteEdit) liegt in main.ts; hier stehen Darstellung und Treffertest auf der Karte.
import type { SavedRoute } from './api';
import { app } from './app';
import { dialogHead, esc } from './format';
import { pointAlong } from './geo';
import type { LngLat, Step, StopInfo } from './graph';

/** Zuglauf in Bearbeitung: Name, Fahrgasthalte und Betriebshalte (Positionen im Fahrweg). */
export interface RouteEdit {
  id: number;
  name: string;
  halts: Set<number>;
  ops: Set<number>;
}

/** Position im gespeicherten Fahrweg → Knoten (0 = Start). */
export function routeNode(steps: Step[], pos: number): number {
  return pos === 0 ? app.graph.entry(steps[0]) : app.graph.exit(steps[pos - 1]);
}

/** Abstand eines Bildschirmpunkts zu einer Linie (Pixel). */
function pxToLine(pt: { x: number; y: number }, line: LngLat[]): number {
  let best = Infinity;
  const ps = line.map((c) => app.map.project(c as [number, number]));
  for (let i = 1; i < ps.length; i++) {
    const a = ps[i - 1];
    const b = ps[i];
    const dx = b.x - a.x;
    const dy = b.y - a.y;
    const len2 = dx * dx + dy * dy;
    const t = len2 ? Math.max(0, Math.min(1, ((pt.x - a.x) * dx + (pt.y - a.y) * dy) / len2)) : 0;
    best = Math.min(best, Math.hypot(pt.x - (a.x + t * dx), pt.y - (a.y + t * dy)));
  }
  return best;
}

/** Wo das Achteck eines Betriebshalts an Position pos steht: Mitte des Gleisstücks davor (der Zug hält
 *  dort vor dem Knoten, meist der Ausfahrweiche des Überholgleises). */
export function opHaltCoord(steps: Step[], pos: number): LngLat {
  const line = app.graph.line([steps[pos - 1]]);
  return pointAlong(line, 0.5);
}


/**
 * Bearbeiten eines Zuglaufs: Klick auf den Fahrweg in einem Bahnhofsbereich setzt dort einen
 * Betriebshalt (bzw. entfernt ihn). Getroffen wird das Gleisstück des Fahrwegs (z. B. das Überholgleis);
 * der Halt liegt an seinem Ende – der Zug hält davor, die Weiche bleibt frei. Nicht am Start oder Ziel.
 * true = Klick verarbeitet.
 */
export function toggleOpHaltAt(ed: RouteEdit, r: SavedRoute | undefined, point: { x: number; y: number }): boolean {
  if (!r || r.status !== 'ok' || !r.route.steps.length) return false;
  const steps = r.route.steps;
  let best = -1;
  let bestPx = 14;
  for (let pos = 1; pos < steps.length; pos++) {
    const node = routeNode(steps, pos);
    const zone = app.graph.zoneOf(node);
    // Gleisstück im Bereich (oder in den Bereich hinein), an dessen Ende der Halt läge
    if (!zone || !(zone.paths.has(steps[pos - 1].path) || zone.nodes.has(app.graph.entry(steps[pos - 1])))) continue;
    const px = pxToLine(point, app.graph.line([steps[pos - 1]]));
    if (px < bestPx) {
      best = pos;
      bestPx = px;
    }
  }
  if (best < 0) return false;
  if (ed.ops.has(best)) ed.ops.delete(best);
  else {
    // je Durchfahrt eines Bereichs nur ein Halt: andere Betriebshalte im selben Bereich ersetzen
    const zone = app.graph.zoneOf(routeNode(steps, best))!;
    for (const o of [...ed.ops]) if (app.graph.zoneOf(routeNode(steps, o))?.id === zone.id) ed.ops.delete(o);
    ed.ops.add(best);
    ed.halts.delete(best);
  }
  return true;
}

export function stopsOnRoute(steps: Step[]): { pos: number; stop: StopInfo; km: number; zone?: string }[] {
  const out: { pos: number; stop: StopInfo; km: number; zone?: string }[] = [];
  let dist = 0;
  for (let pos = 0; pos <= steps.length; pos++) {
    const node = pos === 0 ? app.graph.entry(steps[0]) : app.graph.exit(steps[pos - 1]);
    if (pos > 0) dist += app.graph.path(steps[pos - 1].path).length;
    const stop = app.graph.stopAt(node);
    if (stop) out.push({ pos, stop, km: dist / 1000, zone: app.graph.zoneOf(node)?.name });
  }
  return out;
}

/** Seitenfenster „Zuglauf bearbeiten“: Name und Halte auf dem bestehenden Fahrweg. */
export function routeEditHTML(e: RouteEdit, r: SavedRoute | undefined): string {
  const head = dialogHead('Zuglauf bearbeiten');
  if (!r) return `${head}<p class="muted">Nicht gefunden.</p>`;
  const ok = r.status === 'ok' && r.route.steps.length > 0;
  const stops = ok ? stopsOnRoute(r.route.steps) : [];
  const last = r.route.steps.length;
  const rows = stops
    .map(({ pos, stop, km: d, zone }) => {
      const fixed = pos === 0 || pos === last;
      const track = stop.trackRef ? ` <span class="muted">Gl. ${esc(stop.trackRef)}</span>` : '';
      const where = zone && zone !== stop.station ? ` <span class="muted">· ${esc(zone)}</span>` : '';
      return `<label class="check inline-row ${fixed ? 'muted' : ''}">
          <input type="checkbox" data-redit-halt="${pos}" ${e.halts.has(pos) ? 'checked' : ''} ${fixed ? 'disabled' : ''}>
          <span class="redit-km">${d.toFixed(1).replace('.', ',')}</span> ${esc(stop.station)}${track}${where}${fixed ? ' <span class="muted">(Start/Ziel)</span>' : ''}
        </label>`;
    })
    .join('');
  return `${head}
    <label class="check">Name <input data-redit-name value="${esc(e.name)}"></label>
    <h2>Halte</h2>
    ${
      ok
        ? `<p class="muted">Alle Haltestellen auf dem Fahrweg (km ab Start). Der Weg bleibt gleich; in Bahnhofsbereichen ist je Durchfahrt
            ein Halt möglich. Änderungen gelten ab der nächsten Abfahrt.</p>
           <p class="muted"><span data-redit-count>${e.halts.size}</span> von ${stops.length} Haltestellen gewählt.</p>
           <div class="redit-stops">${rows}</div>
           <h2>Betriebshalte</h2>
           <p class="muted">Klicke auf der Karte auf den Fahrweg in einem Bahnhofsbereich – auch auf ein Überholgleis ohne Bahnsteig –,
             um dort einen Betriebshalt (rotes Achteck) zu setzen; noch ein Klick entfernt ihn. Der Zug hält dort ohne
             Fahrgastwechsel, ohne Stationsentgelt und ohne Haltezeit – zum Warten auf einen Gegenzug. Die Wartezeit
             ziehst du im Bildfahrplan. Der Fahrweg ändert sich nicht – das geht auch bei Zugläufen in einem Umlauf.</p>
           ${opHaltsListHTML(r.route.steps, e.ops)}`
        : '<p class="warn">Der Zuglauf passt nicht mehr zum Gleisnetz – Halte lassen sich erst nach einer Neuplanung ändern.</p>'
    }
    <div class="row">
      <button data-redit-save>Speichern</button>
      <button data-dialog-close>Abbrechen</button>
    </div>`;
}

/** Liste der gesetzten Betriebshalte (Bereich und km ab Start) mit „entfernen“. */
function opHaltsListHTML(steps: Step[], ops: Set<number>): string {
  if (!ops.size) return '<p class="muted">Noch keine Betriebshalte.</p>';
  let dist = 0;
  const kmAt = new Map<number, number>();
  for (let pos = 1; pos <= steps.length; pos++) {
    dist += app.graph.path(steps[pos - 1].path).length;
    kmAt.set(pos, dist / 1000);
  }
  return `<div class="redit-stops">${[...ops]
    .sort((a, b) => a - b)
    .map((pos) => {
      const zone = app.graph.zoneOf(routeNode(steps, pos));
      const stop = app.graph.stopAt(routeNode(steps, pos));
      const where = stop ? `${esc(stop.station)}${stop.trackRef ? ` Gl. ${esc(stop.trackRef)}` : ''}` : 'Gleis ohne Bahnsteig';
      return `<div class="inline-row"><span class="redit-km">${(kmAt.get(pos) ?? 0).toFixed(1).replace('.', ',')}</span>
        🛑 Betriebshalt ${esc(zone?.name ?? '')} <span class="muted">· ${where}</span>
        <button class="link" data-redit-op-del="${pos}">entfernen</button></div>`;
    })
    .join('')}</div>`;
}
