// Viewer für das importierte Gleisnetz. Bewusst ohne Build-Schritt (reines JS);
// sobald das Spiel-Frontend entsteht, stellen wir auf TypeScript um.

const COLORS = {
  railway: { rail: '#1f2937', light_rail: '#7c3aed', tram: '#dc2626', narrow_gauge: '#b45309' },
  node: { switch: '#2563eb', crossing: '#0891b2', slip: '#9333ea', end: '#111827', border: '#9ca3af', joint: '#a3a3a3' },
  stop: { osm: '#16a34a', platform: '#f59e0b', generated: '#ef4444' },
  signal: { osmBlock: '#111827', virtual: '#a855f7', osmOther: '#9ca3af' },
  highlight: '#06b6d4',
};

// Farben der Größenklassen 1 (sehr groß) … 7 (sehr klein)
const SIZE_COLORS = ['#7f1d1d', '#b91c1c', '#ea580c', '#f59e0b', '#84cc16', '#22c55e', '#94a3b8'];
const SIZE_RADIUS = ['match', ['coalesce', ['get', 'size_class'], 0], 1, 16, 2, 13, 3, 10, 4, 8, 5, 6, 6, 4.5, 7, 3.5, 4];

const LABELS = {
  railway: { rail: 'Eisenbahn', light_rail: 'Stadtbahn', tram: 'Straßenbahn', narrow_gauge: 'Schmalspur' },
  node: { switch: 'Weiche', crossing: 'Kreuzung', slip: 'Kreuzungsweiche', end: 'Gleisende/Prellbock', border: 'Gebietsrand', joint: 'Attributwechsel' },
  stop: { osm: 'Halteposition aus OSM', platform: 'aus Bahnsteig erzeugt', generated: 'aus Bahnhofspunkt erzeugt' },
  signal: { osmBlock: 'Hauptsignal (OSM)', virtual: 'virtuelles Signal', osmOther: 'sonstiges Signal (OSM)' },
};

const map = new maplibregl.Map({
  container: 'map',
  center: [11.03, 50.98], // Erfurt
  zoom: 9,
  hash: true, // Kartenausschnitt in der URL merken
  style: {
    version: 8,
    sources: {
      osm: {
        type: 'raster',
        // eigener Kachelserver (Zugriff nur für freigegebene Seiten: Referer + CORS in dessen nginx)
        tiles: ['a', 'b', 'c'].map((s) => `https://${s}.tile.stadtplan-ilmenau.de/tile/{z}/{x}/{y}.png`),
        tileSize: 256,
        maxzoom: 19,
        attribution: '© <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a>-Mitwirkende (ODbL)',
      },
    },
    layers: [{ id: 'osm', type: 'raster', source: 'osm', paint: { 'raster-saturation': -0.9, 'raster-opacity': 0.55 } }],
  },
});
map.addControl(new maplibregl.NavigationControl(), 'top-right');
map.addControl(new maplibregl.ScaleControl(), 'bottom-right');

const match = (prop, table, fallback) => ['match', ['get', prop], ...Object.entries(table).flat(), fallback];
// Achtung: ['has', 'service'] wäre auch bei service = null wahr – daher to-boolean.
const isService = ['to-boolean', ['get', 'service']];

// Ebenen, die sich im Panel ein-/ausschalten lassen: Name → MapLibre-Layer-IDs
const TOGGLES = [
  { label: 'Streckengleise', layers: ['paths-main'], on: true },
  { label: 'Neben-/Abstellgleise', layers: ['paths-service'], on: true },
  { label: 'Knoten (Weichen …)', layers: ['nodes'], on: true },
  { label: 'Stationen', layers: ['stations'], on: true },
  { label: 'Haltepositionen', layers: ['stops'], on: true },
  { label: 'Signale', layers: ['signals'], on: true },
  { label: 'Auffälligkeiten', layers: ['issues'], on: false },
  { label: 'Vorfeld-Zonen', layers: ['zones-fill', 'zones-line'], on: true },
];

map.on('load', async () => {
  map.addImage('arrow', arrowImage(), { sdf: true });

  for (const name of ['zones', 'paths', 'nodes', 'stations', 'stops', 'signals', 'issues']) {
    map.addSource(name, { type: 'geojson', data: `/api/layer/${name}` });
  }

  // Vorfeld-Zonen unter den Gleisen
  map.addLayer({
    id: 'zones-fill', type: 'fill', source: 'zones',
    paint: { 'fill-color': '#f59e0b', 'fill-opacity': 0.15 },
  });
  map.addLayer({
    id: 'zones-line', type: 'line', source: 'zones',
    paint: { 'line-color': '#d97706', 'line-width': 1.5, 'line-dasharray': [2, 1] },
  });
  map.addLayer({
    id: 'paths-service', type: 'line', source: 'paths', filter: isService,
    paint: {
      'line-color': match('railway', COLORS.railway, '#000'),
      'line-opacity': 0.45,
      'line-width': ['interpolate', ['linear'], ['zoom'], 10, 0.5, 16, 2],
    },
  });
  map.addLayer({
    id: 'paths-main', type: 'line', source: 'paths', filter: ['!', isService],
    paint: {
      'line-color': match('railway', COLORS.railway, '#000'),
      'line-width': ['interpolate', ['linear'], ['zoom'], 8, 1, 16, 4],
    },
  });
  map.addLayer({
    id: 'paths-highlight', type: 'line', source: 'paths', filter: ['in', ['get', 'id'], ['literal', []]],
    paint: { 'line-color': COLORS.highlight, 'line-width': ['interpolate', ['linear'], ['zoom'], 10, 3, 16, 8], 'line-opacity': 0.8 },
  });
  map.addLayer({
    id: 'nodes', type: 'circle', source: 'nodes', minzoom: 12,
    paint: {
      'circle-color': match('kind', COLORS.node, '#000'),
      'circle-radius': ['interpolate', ['linear'], ['zoom'], 12, 2, 17, 5],
      'circle-stroke-color': '#fff', 'circle-stroke-width': 1,
    },
  });
  map.addLayer({
    id: 'signals', type: 'symbol', source: 'signals', minzoom: 13,
    layout: {
      'icon-image': 'arrow', 'icon-size': ['interpolate', ['linear'], ['zoom'], 13, 0.35, 18, 0.8],
      'icon-rotate': ['coalesce', ['get', 'bearing'], 0], 'icon-rotation-alignment': 'map', 'icon-allow-overlap': true,
    },
    paint: {
      'icon-color': ['case',
        ['==', ['get', 'source'], 'virtual'], COLORS.signal.virtual,
        ['get', 'block'], COLORS.signal.osmBlock,
        COLORS.signal.osmOther],
    },
  });
  map.addLayer({
    id: 'stations', type: 'circle', source: 'stations', minzoom: 8,
    paint: {
      // Größenklasse: 1 = sehr groß (großer, dunkler Kreis) … 7 = sehr klein
      'circle-color': ['match', ['coalesce', ['get', 'size_class'], 0], ...SIZE_COLORS.flatMap((c, i) => [i + 1, c]), 'rgba(0,0,0,0)'],
      'circle-opacity': 0.55,
      // Zoom-Ausdrücke müssen in MapLibre ganz außen stehen – die Klasse kommt in die Stützstellen.
      'circle-radius': ['interpolate', ['linear'], ['zoom'], 8, ['*', 0.6, SIZE_RADIUS], 16, ['*', 1.6, SIZE_RADIUS]],
      'circle-stroke-color': ['case', ['==', ['get', 'stops'], 0], '#ef4444', '#374151'], 'circle-stroke-width': 1,
    },
  });
  map.addLayer({
    id: 'stops', type: 'circle', source: 'stops', minzoom: 10,
    paint: {
      'circle-color': match('source', COLORS.stop, '#000'),
      'circle-radius': ['interpolate', ['linear'], ['zoom'], 10, 2.5, 17, 7],
      'circle-stroke-color': '#fff', 'circle-stroke-width': 1,
    },
  });
  map.addLayer({
    id: 'issues', type: 'circle', source: 'issues', layout: { visibility: 'none' },
    paint: { 'circle-color': 'rgba(0,0,0,0)', 'circle-radius': 9, 'circle-stroke-color': '#dc2626', 'circle-stroke-width': 2.5 },
  });

  for (const id of CLICKABLE) {
    map.on('mouseenter', id, () => (map.getCanvas().style.cursor = 'pointer'));
    map.on('mouseleave', id, () => (map.getCanvas().style.cursor = ''));
  }

  buildPanel();
  loadStats();
});

// ── Klick-Details ───────────────────────────────────────────────────────────

const CLICKABLE = ['issues', 'stops', 'signals', 'nodes', 'stations', 'paths-main', 'paths-service', 'zones-fill'];
let popup;

map.on('click', async (e) => {
  const pad = 5;
  const box = [[e.point.x - pad, e.point.y - pad], [e.point.x + pad, e.point.y + pad]];
  const visible = CLICKABLE.filter((id) => map.getLayer(id) && map.getLayoutProperty(id, 'visibility') !== 'none');
  const features = map.queryRenderedFeatures(box, { layers: visible });
  setHighlight([]);
  if (popup) popup.remove();
  if (!features.length) return;

  // Pro Ebene das erste Element, in der Reihenfolge von CLICKABLE.
  features.sort((a, b) => CLICKABLE.indexOf(a.layer.id) - CLICKABLE.indexOf(b.layer.id));
  const f = features[0];
  let html = describe(f);

  if (f.layer.id === 'nodes') {
    const transitions = await (await fetch(`/api/node/${f.properties.id}/transitions`)).json();
    setHighlight([...new Set(transitions.flatMap((t) => [t.path_a, t.path_b]))]);
    html += '<div class="more"><b>Erlaubte Übergänge</b><br>' +
      (transitions.length
        ? transitions.map((t) => `Pfad ${t.path_a} ↔ Pfad ${t.path_b} (${t.angle}°)`).join('<br>')
        : 'keine') + '</div>';
  }
  if (f.layer.id.startsWith('paths')) setHighlight([f.properties.id]);

  const others = features.length - 1;
  if (others > 0) html += `<div class="more">+ ${others} weitere Elemente an dieser Stelle</div>`;
  popup = new maplibregl.Popup({ maxWidth: '380px' }).setLngLat(e.lngLat).setHTML(html).addTo(map);
});

function setHighlight(pathIds) {
  map.setFilter('paths-highlight', ['in', ['get', 'id'], ['literal', pathIds]]);
}

const TITLES = {
  'paths-main': 'Pfad', 'paths-service': 'Pfad (Nebengleis)', nodes: 'Knoten', stations: 'Station',
  stops: 'Halteposition', signals: 'Signal', issues: 'Auffälligkeit', 'zones-fill': 'Vorfeld-Zone',
};

function describe(f) {
  const p = f.properties;
  const rows = Object.entries(p)
    .filter(([, v]) => v !== null && v !== undefined && v !== '')
    .map(([k, v]) => `<tr><td>${esc(k)}</td><td>${formatValue(k, v, p)}</td></tr>`)
    .join('');
  return `<div class="popup"><h3>${TITLES[f.layer.id] ?? f.layer.id}</h3><table>${rows}</table></div>`;
}

function formatValue(key, value, props) {
  const osm = (type, id) => `<a href="https://www.openstreetmap.org/${type}/${id}" target="_blank" rel="noopener">${type}/${id}</a>`;
  if (key === 'osm_ways') {
    const ids = typeof value === 'string' ? JSON.parse(value) : value;
    return ids.map((id) => osm('way', id)).join(', ');
  }
  if (key === 'osm_id' && props.osm_type) return osm(props.osm_type, value);
  if (key === 'osm_id') return osm('node', value);
  if ((key === 'id' || key === 'node_id') && (props.kind || key === 'node_id') && value > 0) return osm('node', value);
  return esc(String(value));
}

function esc(s) {
  return s.replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }[c]));
}

// ── Panel ───────────────────────────────────────────────────────────────────

function buildPanel() {
  const toggles = document.getElementById('toggles');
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

  const legend = document.getElementById('legend');
  const row = (color, text, cls = '') =>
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
  legend.innerHTML = html;
}

async function loadStats() {
  try {
    const meta = await (await fetch('/api/stats')).json();
    const stats = meta.stats ?? {};
    const rows = Object.keys(stats).sort().map((k) => `<tr><td>${esc(k)}</td><td>${stats[k]}</td></tr>`);
    document.getElementById('stats').innerHTML =
      `<tr><td>Import</td><td>${esc(String(meta.imported_at ?? '').slice(0, 16))}</td></tr>` + rows.join('');
  } catch (err) {
    document.getElementById('stats').innerHTML = '<tr><td>keine Daten – Import gelaufen?</td></tr>';
  }
}

// Pfeil-Symbol für Signale (zeigt in Fahrtrichtung, für die das Signal gilt).
function arrowImage() {
  const size = 32;
  const canvas = document.createElement('canvas');
  canvas.width = canvas.height = size;
  const ctx = canvas.getContext('2d');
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
