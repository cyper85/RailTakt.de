// Netz-Inspektor: Viewer für das importierte Gleisnetz (Pfade, Knoten, Stationen, Haltepositionen,
// Signale, Vorfeld-Zonen, Auffälligkeiten). Eigene Seite im Vite-Build (/play/inspector/), nutzt die
// Grundkarte und Helfer des Spiels. Die Farben sind bewusst kräftiger als im Spiel (Diagnosewerkzeug).
import maplibregl, { type ExpressionSpecification, type MapGeoJSONFeature } from 'maplibre-gl';
import 'maplibre-gl/dist/maplibre-gl.css';
import './inspector.css';
import { addBasemap, jumpToWorldStart } from './basemap';
import { esc } from './format';

const COLORS = {
  railway: { rail: '#1f2937', light_rail: '#7c3aed', tram: '#dc2626', narrow_gauge: '#b45309', subway: '#0369a1', monorail: '#0f5132', funicular: '#0f766e' },
  node: { switch: '#2563eb', crossing: '#0891b2', slip: '#9333ea', end: '#111827', border: '#9ca3af', joint: '#a3a3a3' },
  stop: { osm: '#16a34a', platform: '#f59e0b', generated: '#ef4444' },
  signal: { osmBlock: '#111827', virtual: '#a855f7', osmOther: '#9ca3af' },
  highlight: '#06b6d4',
};

// Farben der Größenklassen 1 (sehr groß) … 7 (sehr klein)
const SIZE_COLORS = ['#7f1d1d', '#b91c1c', '#ea580c', '#f59e0b', '#84cc16', '#22c55e', '#94a3b8'];
const SIZE_RADIUS: ExpressionSpecification = ['match', ['coalesce', ['get', 'size_class'], 0], 1, 16, 2, 13, 3, 10, 4, 8, 5, 6, 6, 4.5, 7, 3.5, 4];

const LABELS: Record<'railway' | 'node' | 'stop' | 'signal', Record<string, string>> = {
  railway: { rail: 'Eisenbahn', light_rail: 'Stadtbahn', tram: 'Straßenbahn', narrow_gauge: 'Schmalspur', subway: 'U-Bahn', monorail: 'Schwebebahn', funicular: 'Standseilbahn (nicht befahrbar)' },
  node: { switch: 'Weiche', crossing: 'Kreuzung', slip: 'Kreuzungsweiche', end: 'Gleisende/Prellbock', border: 'Gebietsrand', joint: 'Attributwechsel' },
  stop: { osm: 'Halteposition aus OSM', platform: 'aus Bahnsteig erzeugt', generated: 'aus Bahnhofspunkt erzeugt' },
  signal: { osmBlock: 'Hauptsignal (OSM)', virtual: 'virtuelles Signal', osmOther: 'sonstiges Signal (OSM)' },
};

const map = new maplibregl.Map({
  container: 'map',
  center: [11.03, 50.98], // Erfurt
  zoom: 9,
  hash: true, // Kartenausschnitt in der URL merken
  // Hintergrundkarte kommt beim Laden dazu (basemap.ts), darüber die Netzebenen
  style: { version: 8, sources: {}, layers: [] },
});
map.addControl(new maplibregl.NavigationControl(), 'top-right');
map.addControl(new maplibregl.ScaleControl(), 'bottom-right');
jumpToWorldStart(map);

const match = (prop: string, table: Record<string, string>, fallback: string) =>
  ['match', ['get', prop], ...Object.entries(table).flat(), fallback] as unknown as ExpressionSpecification;
// Achtung: ['has', 'service'] wäre auch bei service = null wahr – daher to-boolean.
const isService: ExpressionSpecification = ['to-boolean', ['get', 'service']];

// Ebenen, die sich im Panel ein-/ausschalten lassen: Name → MapLibre-Layer-IDs
const TOGGLES = [
  { label: 'Streckengleise', layers: ['paths-main'], on: true },
  { label: 'Neben-/Abstellgleise', layers: ['paths-service'], on: true },
  { label: 'Baustellengleise (gestrichelt)', layers: ['paths-construction'], on: true },
  { label: 'Knoten (Weichen …)', layers: ['nodes'], on: true },
  { label: 'Stationen', layers: ['stations'], on: true },
  { label: 'Haltepositionen', layers: ['stops'], on: true },
  { label: 'Signale', layers: ['signals'], on: true },
  { label: 'Auffälligkeiten', layers: ['issues'], on: false },
  { label: 'Vorfeld-Zonen', layers: ['zones-fill', 'zones-line'], on: true },
];

const CLICKABLE = ['issues', 'stops', 'signals', 'nodes', 'stations', 'paths-main', 'paths-service', 'paths-construction', 'zones-fill'];

map.on('load', async () => {
  await addBasemap(map);
  map.addImage('arrow', arrowImage(), { sdf: true });

  // Alle Ebenen als Vektorkacheln vom Server (eine Kachel, eine Ebene je Elementart): Der Browser lädt
  // nur, was sichtbar ist – das ganze Netz als GeoJSON wären bei Deutschland rund 390 MB. Jede Ebene
  // kommt erst ab der Zoomstufe, ab der sie hier gezeigt wird (cmd/server/inspector.go).
  let version = '';
  try {
    version = ((await (await fetch('/api/net')).json()) as { v: string }).v;
  } catch {
    /* ohne Netzstand: Kacheln nur nicht dauerhaft zwischenspeichern */
  }
  map.addSource('net', {
    type: 'vector',
    tiles: [`${location.origin}/api/inspector/tiles/${encodeURIComponent(version || '-')}/{z}/{x}/{y}`],
    maxzoom: 14,
  });
  const src = (name: string) => ({ source: 'net', 'source-layer': name });

  // Vorfeld-Zonen unter den Gleisen
  map.addLayer({
    id: 'zones-fill', type: 'fill', ...src('zones'), minzoom: 10,
    paint: { 'fill-color': '#f59e0b', 'fill-opacity': 0.15 },
  });
  map.addLayer({
    id: 'zones-line', type: 'line', ...src('zones'), minzoom: 10,
    paint: { 'line-color': '#d97706', 'line-width': 1.5, 'line-dasharray': [2, 1] },
  });
  map.addLayer({
    id: 'paths-service', type: 'line', ...src('paths'), filter: ['all', isService, ['!', ['to-boolean', ['get', 'construction']]]],
    paint: {
      'line-color': match('railway', COLORS.railway, '#000'),
      'line-opacity': 0.45,
      'line-width': ['interpolate', ['linear'], ['zoom'], 10, 0.5, 16, 2],
    },
  });
  map.addLayer({
    id: 'paths-main', type: 'line', ...src('paths'), filter: ['all', ['!', isService], ['!', ['to-boolean', ['get', 'construction']]]],
    paint: {
      'line-color': match('railway', COLORS.railway, '#000'),
      'line-width': ['interpolate', ['linear'], ['zoom'], 8, 1, 16, 4],
    },
  });
  // Baustellengleis (befahrbar, Langsamfahrstelle): gestrichelt
  map.addLayer({
    id: 'paths-construction', type: 'line', ...src('paths'), filter: ['to-boolean', ['get', 'construction']],
    paint: {
      'line-color': match('railway', COLORS.railway, '#000'), 'line-dasharray': [1.5, 1.5],
      'line-width': ['interpolate', ['linear'], ['zoom'], 8, 1, 16, 4],
    },
  });
  map.addLayer({
    id: 'paths-highlight', type: 'line', ...src('paths'), filter: ['in', ['get', 'id'], ['literal', []]],
    paint: { 'line-color': COLORS.highlight, 'line-width': ['interpolate', ['linear'], ['zoom'], 10, 3, 16, 8], 'line-opacity': 0.8 },
  });
  map.addLayer({
    id: 'nodes', type: 'circle', ...src('nodes'), minzoom: 12,
    paint: {
      'circle-color': match('kind', COLORS.node, '#000'),
      'circle-radius': ['interpolate', ['linear'], ['zoom'], 12, 2, 17, 5],
      'circle-stroke-color': '#fff', 'circle-stroke-width': 1,
    },
  });
  map.addLayer({
    id: 'signals', type: 'symbol', ...src('signals'), minzoom: 13,
    layout: {
      'icon-image': 'arrow', 'icon-size': ['interpolate', ['linear'], ['zoom'], 13, 0.35, 18, 0.8],
      'icon-rotate': ['coalesce', ['get', 'bearing'], 0], 'icon-rotation-alignment': 'map', 'icon-allow-overlap': true,
    },
    paint: {
      'icon-color': ['case',
        ['==', ['get', 'source'], 'virtual'], COLORS.signal.virtual,
        ['to-boolean', ['get', 'block']], COLORS.signal.osmBlock,
        COLORS.signal.osmOther],
    },
  });
  map.addLayer({
    id: 'stations', type: 'circle', ...src('stations'), minzoom: 8,
    paint: {
      // Größenklasse: 1 = sehr groß (großer, dunkler Kreis) … 7 = sehr klein
      'circle-color': ['match', ['coalesce', ['get', 'size_class'], 0], ...SIZE_COLORS.flatMap((c, i) => [i + 1, c]), 'rgba(0,0,0,0)'] as unknown as ExpressionSpecification,
      'circle-opacity': 0.55,
      // Zoom-Ausdrücke müssen in MapLibre ganz außen stehen – die Klasse kommt in die Stützstellen.
      'circle-radius': ['interpolate', ['linear'], ['zoom'], 8, ['*', 0.6, SIZE_RADIUS], 16, ['*', 1.6, SIZE_RADIUS]],
      'circle-stroke-color': ['case', ['==', ['get', 'stops'], 0], '#ef4444', '#374151'], 'circle-stroke-width': 1,
    },
  });
  map.addLayer({
    id: 'stops', type: 'circle', ...src('stops'), minzoom: 10,
    paint: {
      'circle-color': match('source', COLORS.stop, '#000'),
      'circle-radius': ['interpolate', ['linear'], ['zoom'], 10, 2.5, 17, 7],
      'circle-stroke-color': '#fff', 'circle-stroke-width': 1,
    },
  });
  map.addLayer({
    id: 'issues', type: 'circle', ...src('issues'), layout: { visibility: 'none' },
    paint: { 'circle-color': 'rgba(0,0,0,0)', 'circle-radius': 9, 'circle-stroke-color': '#dc2626', 'circle-stroke-width': 2.5 },
  });

  for (const id of CLICKABLE) {
    map.on('mouseenter', id, () => (map.getCanvas().style.cursor = 'pointer'));
    map.on('mouseleave', id, () => (map.getCanvas().style.cursor = ''));
  }

  buildPanel();
  void loadStats();
});

// ── Klick-Details ───────────────────────────────────────────────────────────

let popup: maplibregl.Popup | undefined;

map.on('click', async (e) => {
  const pad = 5;
  const box: [maplibregl.PointLike, maplibregl.PointLike] = [
    [e.point.x - pad, e.point.y - pad],
    [e.point.x + pad, e.point.y + pad],
  ];
  const visible = CLICKABLE.filter((id) => map.getLayer(id) && map.getLayoutProperty(id, 'visibility') !== 'none');
  const features = map.queryRenderedFeatures(box, { layers: visible });
  setHighlight([]);
  popup?.remove();
  if (!features.length) return;

  // Pro Ebene das erste Element, in der Reihenfolge von CLICKABLE.
  features.sort((a, b) => CLICKABLE.indexOf(a.layer.id) - CLICKABLE.indexOf(b.layer.id));
  const f = features[0];
  let html = describe(f);

  if (f.layer.id === 'nodes') {
    const transitions: { path_a: number; path_b: number; angle: number }[] = await (await fetch(`/api/node/${f.properties.id}/transitions`)).json();
    setHighlight([...new Set(transitions.flatMap((t) => [t.path_a, t.path_b]))]);
    html +=
      '<div class="more"><b>Erlaubte Übergänge</b><br>' +
      (transitions.length ? transitions.map((t) => `Pfad ${t.path_a} ↔ Pfad ${t.path_b} (${t.angle}°)`).join('<br>') : 'keine') +
      '</div>';
  }
  if (f.layer.id.startsWith('paths')) setHighlight([f.properties.id]);

  const others = features.length - 1;
  if (others > 0) html += `<div class="more">+ ${others} weitere Elemente an dieser Stelle</div>`;
  popup = new maplibregl.Popup({ maxWidth: '380px' }).setLngLat(e.lngLat).setHTML(html).addTo(map);
});

function setHighlight(pathIds: number[]) {
  map.setFilter('paths-highlight', ['in', ['get', 'id'], ['literal', pathIds]]);
}

const TITLES: Record<string, string> = {
  'paths-main': 'Pfad', 'paths-service': 'Pfad (Nebengleis)', 'paths-construction': 'Pfad (Baustelle)', nodes: 'Knoten', stations: 'Station',
  stops: 'Halteposition', signals: 'Signal', issues: 'Auffälligkeit', 'zones-fill': 'Vorfeld-Zone',
};

function describe(f: MapGeoJSONFeature): string {
  const p = f.properties;
  const rows = Object.entries(p)
    .filter(([, v]) => v !== null && v !== undefined && v !== '')
    .map(([k, v]) => `<tr><td>${esc(k)}</td><td>${formatValue(f.layer.id, k, v, p)}</td></tr>`)
    .join('');
  return `<div class="popup"><h3>${TITLES[f.layer.id] ?? f.layer.id}</h3><table>${rows}</table></div>`;
}

/** Wert einer Eigenschaft; OSM-IDs als Link. Unsere eigenen IDs (Auffälligkeit, Pfad, Station …) werden
 *  nicht verlinkt – nur bei Knoten ist `id` die OSM-Node-ID (erzeugte Knoten sind negativ). */
function formatValue(layer: string, key: string, value: unknown, props: Record<string, unknown>): string {
  const osm = (type: unknown, id: unknown) =>
    `<a href="https://www.openstreetmap.org/${type}/${id}" target="_blank" rel="noopener">${type}/${id}</a>`;
  if (key === 'osm_ways') {
    const ids: number[] = typeof value === 'string' ? JSON.parse(value) : (value as number[]);
    return ids.map((id) => osm('way', id)).join(', ');
  }
  if (key === 'osm_id' && props.osm_type) return osm(props.osm_type, value);
  if (key === 'osm_id') return osm('node', value);
  const osmNode = (key === 'id' && layer === 'nodes') || key === 'node_id' || key === 'from_node' || key === 'to_node';
  if (osmNode && Number(value) > 0) return osm('node', value);
  return esc(String(value));
}

// ── Panel ───────────────────────────────────────────────────────────────────

function buildPanel() {
  const toggles = document.getElementById('toggles')!;
  for (const t of TOGGLES) {
    const label = document.createElement('label');
    const box = document.createElement('input');
    box.type = 'checkbox';
    box.checked = t.on;
    box.addEventListener('change', () => {
      for (const id of t.layers) map.setLayoutProperty(id, 'visibility', box.checked ? 'visible' : 'none');
    });
    for (const id of t.layers) map.setLayoutProperty(id, 'visibility', t.on ? 'visible' : 'none');
    label.append(box, ' ', t.label);
    toggles.append(label);
  }

  const row = (color: string, text: string, cls = '') =>
    `<div class="legend-row"><span class="swatch ${cls}" style="background:${color}"></span>${text}</div>`;
  let html = '';
  for (const [k, c] of Object.entries(COLORS.railway)) html += row(c, LABELS.railway[k], 'line');
  for (const [k, c] of Object.entries(COLORS.node)) html += row(c, LABELS.node[k]);
  for (const [k, c] of Object.entries(COLORS.stop)) html += row(c, LABELS.stop[k]);
  for (const [k, c] of Object.entries(COLORS.signal)) html += row(c, LABELS.signal[k] + ' ▲');
  html += row('transparent; border:1.5px solid #ef4444', 'Station ohne Halteposition');
  SIZE_COLORS.forEach((c, i) => {
    html += row(c, `Größenklasse ${i + 1}${i === 0 ? ' (sehr groß)' : i === 6 ? ' (sehr klein)' : ''}`);
  });
  html += row('rgba(245,158,11,.3); border:1.5px dashed #d97706; border-radius:3px', 'Vorfeld-Zone');
  document.getElementById('legend')!.innerHTML = html;
}

async function loadStats() {
  const table = document.getElementById('stats')!;
  try {
    const meta: { stats?: Record<string, number>; imported_at?: string } = await (await fetch('/api/stats')).json();
    const stats = meta.stats ?? {};
    const rows = Object.keys(stats)
      .sort()
      .map((k) => `<tr><td>${esc(k)}</td><td>${stats[k]}</td></tr>`);
    table.innerHTML = `<tr><td>Import</td><td>${esc(String(meta.imported_at ?? '').slice(0, 16))}</td></tr>` + rows.join('');
  } catch {
    table.innerHTML = '<tr><td>keine Daten – Import gelaufen?</td></tr>';
  }
}

// Pfeil-Symbol für Signale (zeigt in Fahrtrichtung, für die das Signal gilt).
function arrowImage(): ImageData {
  const size = 32;
  const canvas = document.createElement('canvas');
  canvas.width = canvas.height = size;
  const ctx = canvas.getContext('2d')!;
  ctx.fillStyle = '#000';
  ctx.beginPath();
  ctx.moveTo(size / 2, 2);
  ctx.lineTo(size - 6, size - 4);
  ctx.lineTo(size / 2, size - 10);
  ctx.lineTo(6, size - 4);
  ctx.closePath();
  ctx.fill();
  return ctx.getImageData(0, 0, size, size);
}
