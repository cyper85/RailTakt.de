import maplibregl, { type GeoJSONSource, type MapMouseEvent } from 'maplibre-gl';
import 'maplibre-gl/dist/maplibre-gl.css';
import './style.css';

import { deleteRoute, listRoutes, loadNetwork, saveRoute, type SavedRoute } from './api';
import { Graph, type LngLat } from './graph';
import { Planner, type HaltChoice, type LineChoice, type View } from './planner';

const OPTION_COLORS = ['#e11d48', '#2563eb', '#16a34a', '#d97706', '#7c3aed', '#0891b2'];
const RAILWAY_COLORS: Record<string, string> = {
  rail: '#4b5563',
  light_rail: '#7c3aed',
  tram: '#f87171',
  narrow_gauge: '#b45309',
};

const content = document.getElementById('content')!;
let graph: Graph;
let planner: Planner;
let view: View | null = null; // aktuelle Entscheidung an der Spitze (bei jedem render neu berechnet)
let saved: SavedRoute[] = [];
let shownRoute: number | null = null;
let message: { text: string; error?: boolean } | null = null;

const map = new maplibregl.Map({
  container: 'map',
  center: [11.03, 50.98],
  zoom: 10,
  hash: true,
  style: {
    version: 8,
    sources: {
      osm: {
        type: 'raster',
        tiles: ['https://tile.openstreetmap.org/{z}/{x}/{y}.png'],
        tileSize: 256,
        maxzoom: 19,
        attribution: '© <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a>-Mitwirkende (ODbL)',
      },
    },
    layers: [{ id: 'osm', type: 'raster', source: 'osm', paint: { 'raster-saturation': -1, 'raster-opacity': 0.45 } }],
  },
});
map.addControl(new maplibregl.NavigationControl(), 'top-right');
map.addControl(new maplibregl.ScaleControl(), 'bottom-right');

// ── Start ────────────────────────────────────────────────────────────────────

Promise.all([loadNetwork(), new Promise((resolve) => map.on('load', resolve))])
  .then(async ([net]) => {
    graph = new Graph(net.paths, net.stops, net.graph);
    planner = new Planner(graph);
    addLayers();
    saved = await listRoutes();
    render();
    // Nur im Entwicklungsmodus: Zugriff für Browser-Konsole und automatische Tests.
    if (import.meta.env.DEV) Object.assign(window, { __dev: { map, graph, planner } });
  })
  .catch((err) => {
    console.error(err);
    content.innerHTML = `<p class="error">Netz konnte nicht geladen werden: ${esc(String(err))}</p>`;
  });

function addLayers() {
  const fc = (features: GeoJSON.Feature[]): GeoJSON.FeatureCollection => ({ type: 'FeatureCollection', features });

  map.addSource('network', {
    type: 'geojson',
    data: fc(
      [...graph.paths.values()].map((p) => ({
        type: 'Feature',
        geometry: { type: 'LineString', coordinates: p.coords },
        properties: { railway: p.railway, service: p.service ?? '' },
      })),
    ),
  });
  map.addSource('stops', {
    type: 'geojson',
    data: fc(
      graph.stops.map((s) => ({
        type: 'Feature',
        geometry: { type: 'Point', coordinates: s.coord },
        properties: { node: s.node, station: s.station, track: s.trackRef ?? '' },
      })),
    ),
  });
  for (const id of ['saved', 'route', 'candidates', 'zone-halts', 'halts', 'tip']) {
    map.addSource(id, { type: 'geojson', data: fc([]) });
  }

  const railColor = ['match', ['get', 'railway'], ...Object.entries(RAILWAY_COLORS).flat(), '#000'] as any;
  map.addLayer({
    id: 'net-service', type: 'line', source: 'network', filter: ['!=', ['get', 'service'], ''],
    paint: { 'line-color': railColor, 'line-opacity': 0.35, 'line-width': ['interpolate', ['linear'], ['zoom'], 10, 0.5, 16, 2] },
  });
  map.addLayer({
    id: 'net-main', type: 'line', source: 'network', filter: ['==', ['get', 'service'], ''],
    paint: { 'line-color': railColor, 'line-opacity': 0.8, 'line-width': ['interpolate', ['linear'], ['zoom'], 8, 1, 16, 3] },
  });
  map.addLayer({
    id: 'saved', type: 'line', source: 'saved', layout: { 'line-cap': 'round', 'line-join': 'round' },
    paint: { 'line-color': '#9333ea', 'line-width': ['interpolate', ['linear'], ['zoom'], 8, 3, 16, 8], 'line-opacity': 0.75 },
  });
  map.addLayer({
    id: 'candidates', type: 'line', source: 'candidates', layout: { 'line-cap': 'round', 'line-join': 'round' },
    paint: {
      'line-color': ['get', 'color'],
      'line-width': ['case', ['boolean', ['feature-state', 'hover'], false], 10, 6],
      'line-opacity': 0.85,
    },
  });
  map.addLayer({
    id: 'route', type: 'line', source: 'route', layout: { 'line-cap': 'round', 'line-join': 'round' },
    paint: { 'line-color': '#1d4ed8', 'line-width': ['interpolate', ['linear'], ['zoom'], 8, 3, 16, 7] },
  });
  map.addLayer({
    id: 'stops', type: 'circle', source: 'stops', minzoom: 10,
    paint: {
      'circle-color': '#fff', 'circle-stroke-color': '#111827', 'circle-stroke-width': 1.5,
      'circle-radius': ['interpolate', ['linear'], ['zoom'], 10, 2.5, 16, 6],
    },
  });
  map.addLayer({
    id: 'zone-halts', type: 'circle', source: 'zone-halts',
    paint: {
      'circle-color': '#fff', 'circle-stroke-color': '#16a34a', 'circle-stroke-width': 3,
      'circle-radius': ['case', ['boolean', ['feature-state', 'hover'], false], 10, 7],
    },
  });
  map.addLayer({
    id: 'halts', type: 'circle', source: 'halts',
    paint: { 'circle-color': '#1d4ed8', 'circle-stroke-color': '#fff', 'circle-stroke-width': 2, 'circle-radius': 7 },
  });
  map.addLayer({
    id: 'tip', type: 'circle', source: 'tip',
    paint: { 'circle-color': '#fbbf24', 'circle-stroke-color': '#111827', 'circle-stroke-width': 2, 'circle-radius': 8 },
  });

  map.on('click', onMapClick);
  for (const id of ['stops', 'candidates', 'zone-halts']) {
    map.on('mouseenter', id, () => (map.getCanvas().style.cursor = 'pointer'));
    map.on('mouseleave', id, () => (map.getCanvas().style.cursor = ''));
  }
}

// ── Interaktion ──────────────────────────────────────────────────────────────

function onMapClick(e: MapMouseEvent) {
  const pad = 6;
  const box: [maplibregl.PointLike, maplibregl.PointLike] = [
    [e.point.x - pad, e.point.y - pad],
    [e.point.x + pad, e.point.y + pad],
  ];
  if (!planner.started) {
    const stop = map.queryRenderedFeatures(box, { layers: ['stops'] })[0];
    if (stop) {
      planner.start(stop.properties.node);
      message = null;
      render();
    }
    return;
  }
  const halt = map.queryRenderedFeatures(box, { layers: ['zone-halts'] })[0];
  if (halt) return chooseHalt(halt.properties.choice);
  const cand = map.queryRenderedFeatures(box, { layers: ['candidates'] })[0];
  if (cand) chooseLine(cand.properties.option);
}

function chooseLine(index: number) {
  const choice = view?.lines[index];
  if (!choice) return;
  planner.chooseLine(choice);
  render();
  followTip();
}

function chooseHalt(index: number) {
  const choice = view?.mode === 'zoneEntry' ? view.halts[index] : undefined;
  if (!choice) return;
  planner.chooseHalt(choice);
  render();
}

/** Karte zur Spitze schwenken, wenn diese außerhalb des sichtbaren Bereichs liegt. */
function followTip() {
  if (!planner.started) return;
  const tip = nodeCoord(planner.steps.length);
  if (!map.getBounds().contains(tip)) {
    map.easeTo({ center: tip, padding: { left: 340, top: 0, right: 0, bottom: 0 } });
  }
}

async function onSave(name: string) {
  const result = planner.result();
  if (!result) return;
  try {
    const rec = await saveRoute(name, result);
    saved = await listRoutes();
    planner.reset();
    shownRoute = rec.id;
    message = { text: `„${rec.name}“ gespeichert.` };
  } catch (err) {
    message = { text: `Speichern fehlgeschlagen: ${(err as Error).message}`, error: true };
  }
  render();
}

async function onDelete(id: number) {
  const r = saved.find((s) => s.id === id);
  if (!r || !confirm(`Zuglauf „${r.name}“ löschen?`)) return;
  await deleteRoute(id);
  saved = await listRoutes();
  if (shownRoute === id) shownRoute = null;
  render();
}

// ── Darstellung ──────────────────────────────────────────────────────────────

function render() {
  view = planner.view();
  renderMap();
  content.innerHTML = planner.started ? planningHTML() : idleHTML();
  bindPanel();
}

function setData(source: string, features: GeoJSON.Feature[]) {
  (map.getSource(source) as GeoJSONSource).setData({ type: 'FeatureCollection', features });
}

const lineFeature = (coords: LngLat[], props: Record<string, unknown> = {}): GeoJSON.Feature => ({
  type: 'Feature',
  geometry: { type: 'LineString', coordinates: coords },
  properties: props,
});

const pointFeature = (coord: LngLat, props: Record<string, unknown> = {}): GeoJSON.Feature => ({
  type: 'Feature',
  geometry: { type: 'Point', coordinates: coord },
  properties: props,
});

function nodeCoord(pos: number): LngLat {
  if (planner.steps.length === 0) {
    return graph.stopAt(planner.startNode!)!.coord;
  }
  const s = pos === 0 ? planner.steps[0] : planner.steps[pos - 1];
  const c = graph.coords(s);
  return pos === 0 ? c[0] : c[c.length - 1];
}

function renderMap() {
  const shown = saved.find((r) => r.id === shownRoute);
  setData('saved', shown && shown.route.steps.length ? [lineFeature(graph.line(shown.route.steps))] : []);

  if (!planner.started || !view) {
    for (const id of ['route', 'candidates', 'zone-halts', 'halts', 'tip']) setData(id, []);
    return;
  }
  setData('route', planner.steps.length ? [lineFeature(graph.line(planner.steps))] : []);
  // id = Index der Option, damit sie sich per Feature-State hervorheben lässt.
  setData(
    'candidates',
    view.lines.map((c, i) => ({
      ...lineFeature(graph.line(c.preview), { option: i, color: OPTION_COLORS[i % OPTION_COLORS.length] }),
      id: i,
    })),
  );
  setData(
    'zone-halts',
    view.mode === 'zoneEntry'
      ? view.halts.flatMap((h, i) => (h.anyTrack ? [] : [{ ...pointFeature(h.stop.coord, { choice: i }), id: i }]))
      : [],
  );
  setData('halts', [...planner.halts].filter((p) => p <= planner.steps.length).map((p) => pointFeature(nodeCoord(p))));
  setData('tip', [pointFeature(nodeCoord(planner.steps.length))]);
}

function idleHTML(): string {
  const list = saved.length
    ? saved
        .map((r) => {
          const halts = r.halts ?? [];
          const first = halts[0]?.name ?? '?';
          const last = halts.at(-1)?.name ?? '?';
          const review = r.status === 'review' ? `<div class="warn">Prüfen: ${esc(r.problem ?? '')}</div>` : '';
          return `<li class="${r.id === shownRoute ? 'active' : ''}" data-show="${r.id}">
              <div><b>${esc(r.name)}</b><br>
              <span class="muted">${esc(first)} → ${esc(last)} · ${halts.length} Halte · ${km(r.length_m)}</span>${review}</div>
              <button class="icon" data-delete="${r.id}" title="Löschen">✕</button>
            </li>`;
        })
        .join('')
    : '<li class="muted">Noch keine Zugläufe.</li>';
  return `
    ${messageHTML()}
    <p><b>Neuer Zuglauf:</b> Klicke auf der Karte auf eine Halteposition (weißer Punkt, ab Zoomstufe 10 sichtbar).</p>
    <p class="muted">In Bahnhofsbereichen wählst du nur Gleis und Ausfahrt – den Weg durch die Weichen bestimmt später der Betrieb.</p>
    <h2>Gespeicherte Zugläufe</h2>
    <ul class="routes">${list}</ul>`;
}

/** Beschreibung einer farbigen Option: Name, Halte unterwegs, wohin sie führt. */
function lineButton(c: LineChoice, i: number): string {
  const stopsOnWay = unique(
    c.preview
      .map((s) => graph.stopAt(graph.exit(s)))
      .filter((s) => s !== undefined && !graph.zoneOf(s.node))
      .map((s) => s!.station),
  );
  const end = c.preview[c.preview.length - 1];
  const zone = graph.entersZone(end);
  const onward = graph.continuations(end).length;
  const until = zone
    ? `bis ${esc(zone.name)}`
    : onward === 0
      ? 'bis Gleisende'
      : 'bis zur nächsten Weiche';
  const via = stopsOnWay.length ? `über ${esc(stopsOnWay.slice(0, 3).join(', '))}${stopsOnWay.length > 3 ? ' …' : ''} · ` : '';
  // Name der Strecke hinter der Ausfahrt bzw. Weiche: ab dem letzten angehängten Schritt
  // (Ausfahrtsgleis) das erste Gleis mit Namen.
  const name = c.preview
    .slice(c.append.length - 1)
    .map((s) => graph.path(s.path).name)
    .find((n) => n);
  return `<button class="option" data-option="${i}">
      <span class="swatch" style="background:${OPTION_COLORS[i % OPTION_COLORS.length]}"></span>
      <span>${name ? `<b>${esc(name)}</b><br>` : ''}<span class="muted">${via}${until}, ${km(graph.length(c.preview))}</span></span>
    </button>`;
}

function haltButton(h: HaltChoice, i: number): string {
  const label = h.anyTrack
    ? `<b>${esc(h.stop.station)}</b>, beliebiges Gleis`
    : `${esc(h.stop.station)}${h.stop.trackRef ? `, Gleis ${esc(h.stop.trackRef)}` : ''}`;
  return `<button class="option" data-halt-choice="${i}">
      <span class="swatch halt"></span><span>${label}</span>
    </button>`;
}

function decisionHTML(v: View): string {
  const lines = v.lines.map(lineButton).join('');
  const deadEnd = '<p class="warn">Hier geht es nicht weiter. Mache den letzten Schritt rückgängig.</p>';
  switch (v.mode) {
    case 'open':
      if (!v.lines.length && !v.canReverse) return deadEnd;
      return `
        ${v.lines.length ? `<p class="muted">Wähle die Fortsetzung – hier oder auf der Karte:</p>${lines}` : '<p class="muted">Gleisende erreicht.</p>'}
        ${v.canReverse ? '<button class="option" data-reverse><span class="swatch rev">⟲</span><span>Hier wenden</span></button>' : ''}`;
    case 'zoneEntry':
      if (!v.lines.length && !v.halts.length) return deadEnd;
      return `
        <p>Einfahrt in den Bahnhofsbereich <b>${esc(v.zone.name)}</b></p>
        ${v.halts.length ? `<p class="muted">Halten an (oder grünen Punkt auf der Karte anklicken):</p>${v.halts.map(haltButton).join('')}` : ''}
        ${v.lines.length ? `<p class="muted">Oder ohne Halt durchfahren – Ausfahrt:</p>${lines}` : ''}`;
    case 'zoneHalt':
      return `
        <p>Halt in <b>${esc(v.stop.station)}</b>${v.stop.trackRef ? `, Gleis ${esc(v.stop.trackRef)}` : ''}${planner.anyTrack.has(planner.steps.length) ? ' <span class="muted">(beliebiges Gleis)</span>' : ''}</p>
        ${v.lines.length ? `<p class="muted">Ausfahrt wählen – oder speichern, um hier zu enden:</p>${lines}` : '<p class="muted">Keine Ausfahrt erreichbar – speichern, um hier zu enden.</p>'}`;
    case 'zoneStart':
      if (!v.lines.length) return deadEnd;
      return `<p class="muted">Ausfahrt aus <b>${esc(v.zone.name)}</b> wählen:</p>${lines}`;
  }
}

function planningHTML(): string {
  const stops = planner
    .stopsAlong()
    .map(({ pos, stop, inZone }) => {
      const isTip = pos === planner.steps.length && pos > 0;
      const canTurn = !inZone && pos > 0 && pos < planner.steps.length && graph.canReverse(planner.nodeAt(pos));
      const any = planner.anyTrack.has(pos) ? ' <span class="muted">beliebiges Gleis</span>' : '';
      const track = stop.trackRef && !planner.anyTrack.has(pos) ? ` <span class="muted">Gl. ${esc(stop.trackRef)}</span>` : '';
      return `<li>
          <label><input type="checkbox" data-halt="${pos}" ${planner.halts.has(pos) ? 'checked' : ''} ${pos === 0 ? 'disabled' : ''}>
          ${esc(stop.station)}${track}${any}${isTip ? ' <span class="muted">(Spitze)</span>' : ''}</label>
          ${canTurn ? `<button class="link" data-turn="${pos}">hier wenden</button>` : ''}
        </li>`;
    })
    .join('');

  const result = planner.result();
  return `
    ${messageHTML()}
    <h2>Zuglauf planen</h2>
    <p>Start: <b>${esc(graph.stopAt(planner.startNode!)?.station ?? '?')}</b></p>
    ${view ? decisionHTML(view) : ''}
    <h2>Halte und Haltepositionen unterwegs</h2>
    <p class="muted">Haken = Zug hält. Der Zuglauf endet am letzten Halt.</p>
    <ul class="stops">${stops}</ul>
    <p>Länge bis zum letzten Halt: <b>${km(result ? graph.length(result.steps) : 0)}</b></p>
    <form id="save">
      <input name="name" placeholder="Name des Zuglaufs" required>
      <button type="submit" ${result ? '' : 'disabled'}>Speichern</button>
    </form>
    <div class="row">
      <button data-undo ${planner.canUndo() ? '' : 'disabled'}>Rückgängig</button>
      <button data-cancel>Abbrechen</button>
    </div>`;
}

function bindPanel() {
  const on = (sel: string, fn: (el: HTMLElement) => void) =>
    content.querySelectorAll<HTMLElement>(sel).forEach((el) => el.addEventListener('click', () => fn(el)));
  const afterChange = () => {
    render();
    followTip();
  };

  on('[data-option]', (el) => chooseLine(Number(el.dataset.option)));
  on('[data-halt-choice]', (el) => chooseHalt(Number(el.dataset.haltChoice)));
  on('[data-reverse]', () => {
    planner.reverse();
    afterChange();
  });
  on('[data-turn]', (el) => {
    planner.reverseAt(Number(el.dataset.turn));
    afterChange();
  });
  on('[data-undo]', () => {
    planner.undo();
    afterChange();
  });
  on('[data-cancel]', () => {
    planner.reset();
    render();
  });
  on('[data-show]', (el) => {
    shownRoute = Number(el.dataset.show);
    const r = saved.find((s) => s.id === shownRoute);
    if (r?.route.steps.length) fitTo(graph.line(r.route.steps));
    render();
  });
  on('[data-delete]', (el) => void onDelete(Number(el.dataset.delete)));
  content.querySelectorAll<HTMLInputElement>('[data-halt]').forEach((el) =>
    el.addEventListener('change', () => {
      planner.toggleHalt(Number(el.dataset.halt));
      render();
    }),
  );
  // Klick auf "Löschen" soll nicht zusätzlich die Anzeige umschalten.
  content.querySelectorAll('[data-delete]').forEach((el) => el.addEventListener('click', (e) => e.stopPropagation()));

  // Option in der Liste auf der Karte hervorheben, solange die Maus darüber ist.
  const hover = (sel: string, source: string, attr: string) =>
    content.querySelectorAll<HTMLElement>(sel).forEach((el) => {
      const id = Number(el.dataset[attr]);
      el.addEventListener('mouseenter', () => map.setFeatureState({ source, id }, { hover: true }));
      el.addEventListener('mouseleave', () => map.setFeatureState({ source, id }, { hover: false }));
    });
  hover('[data-option]', 'candidates', 'option');
  hover('[data-halt-choice]', 'zone-halts', 'haltChoice');

  content.querySelector<HTMLFormElement>('#save')?.addEventListener('submit', (e) => {
    e.preventDefault();
    const name = new FormData(e.target as HTMLFormElement).get('name');
    void onSave(String(name ?? ''));
  });
}

function fitTo(coords: LngLat[]) {
  const b = new maplibregl.LngLatBounds(coords[0], coords[0]);
  for (const c of coords) b.extend(c);
  map.fitBounds(b, { padding: { top: 40, bottom: 40, left: 360, right: 40 }, maxZoom: 15 });
}

function messageHTML(): string {
  if (!message) return '';
  return `<p class="${message.error ? 'error' : 'ok'}">${esc(message.text)}</p>`;
}

const km = (m: number) => `${(m / 1000).toLocaleString('de-DE', { maximumFractionDigits: 1, minimumFractionDigits: 1 })} km`;
const unique = <T,>(a: T[]) => [...new Set(a)];
const esc = (s: string) =>
  s.replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c]!);
