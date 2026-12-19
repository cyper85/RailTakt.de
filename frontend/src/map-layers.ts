// Kartenebenen: Gleisnetz (Vektorkacheln vom Server), Planungs- und Zuglauf-Ebenen, Güterkunden,
// Warenfilter und Güterströme. Nur Quellen und Darstellung – die Ereignisse bindet main.ts.
import type maplibregl from 'maplibre-gl';
import { FREIGHT, INK, MAIN_TRACK_OPACITY, MAIN_TRACK_WIDTH, OWN, RAILWAY_COLORS, STOP_RED } from './colors';

/** Deckkraft der Netzebenen ohne Filter (setPowerFilter blendet davon ab). */
const NET_OPACITY: Record<string, number> = { 'net-service': 0.35, 'net-main': MAIN_TRACK_OPACITY, 'net-construction': MAIN_TRACK_OPACITY };

/**
 * Filter „Stromversorgung“ beim Planen: Gleise ohne die gewählte Versorgung (Fahrdraht, Stromschiene)
 * werden stark abgeblendet. Unbekannte Versorgung zählt als passend (wie bei der Prüfung im Server).
 * Beides aus: normale Darstellung.
 */
export function setPowerFilter(map: maplibregl.Map, wire: boolean, rail: boolean) {
  const power = ['get', 'power'];
  const fits = ['any', ['==', power, ''],
    ...(wire ? [['in', 'ac', power], ['in', 'dc', power]] : []),
    ...(rail ? [['in', 'rail', power]] : [])];
  for (const [id, base] of Object.entries(NET_OPACITY)) {
    if (!map.getLayer(id)) continue;
    map.setPaintProperty(id, 'line-opacity', wire || rail ? (['case', fits, base, 0.08] as any) : base);
  }
}

export function addLayers(map: maplibregl.Map, version: string) {
  const fc = (features: GeoJSON.Feature[]): GeoJSON.FeatureCollection => ({ type: 'FeatureCollection', features });

  // Kartennetz als Vektorkacheln vom Server (Ebenen „paths“ und „stops“): Die Karte lädt nur, was
  // sichtbar ist (vorher das ganze Netz als GeoJSON – MapLibre hielt dafür viel Speicher).
  map.addSource('network', {
    type: 'vector',
    // ?f: Stand des Kachelinhalts (2: mit Stromversorgung „power“) – alte Kacheln im Browser-Cache nicht nehmen
    tiles: [`${location.origin}/api/tiles/${encodeURIComponent(version)}/{z}/{x}/{y}?f=2`],
    maxzoom: 14,
  });
  for (const id of ['saved', 'route', 'candidates', 'zone-halts', 'halts', 'tip', 'base-stops', 'freight-nodes', 'op-halts', 'freight-filter', 'freight-flows', 'freight-flow-pts']) {
    map.addSource(id, { type: 'geojson', data: fc([]) });
  }

  const railColor = ['match', ['get', 'railway'], ...Object.entries(RAILWAY_COLORS).flat(), '#000'] as any;
  map.addLayer({
    id: 'net-service', type: 'line', source: 'network', 'source-layer': 'paths',
    filter: ['all', ['!=', ['get', 'service'], ''], ['!=', ['get', 'railway'], 'funicular'], ['!', ['to-boolean', ['get', 'construction']]]],
    paint: { 'line-color': railColor, 'line-opacity': 0.35, 'line-width': ['interpolate', ['linear'], ['zoom'], 10, 0.5, 16, 2] },
  });
  map.addLayer({
    id: 'net-main', type: 'line', source: 'network', 'source-layer': 'paths',
    filter: ['all', ['==', ['get', 'service'], ''], ['!=', ['get', 'railway'], 'funicular'], ['!', ['to-boolean', ['get', 'construction']]]],
    paint: { 'line-color': railColor, 'line-opacity': MAIN_TRACK_OPACITY, 'line-width': ['interpolate', ['linear'], ['zoom'], ...MAIN_TRACK_WIDTH.flat()] as any },
  });
  // Baustellengleis: befahrbar mit Langsamfahrstelle – gestrichelt (Strichmuster lässt sich in MapLibre
  // nicht je Objekt setzen, daher eine eigene Ebene).
  map.addLayer({
    id: 'net-construction', type: 'line', source: 'network', 'source-layer': 'paths',
    filter: ['to-boolean', ['get', 'construction']],
    paint: {
      'line-color': railColor, 'line-opacity': 0.8, 'line-dasharray': [1.5, 1.5],
      'line-width': ['interpolate', ['linear'], ['zoom'], 8, 1, 16, 3],
    },
  });
  // Standseilbahn (z. B. Oberweißbacher Bergbahn): gestrichelt – Züge fahren dort nicht, sie verbindet
  // aber Tal- und Bergstation für Fahrgäste und Güterwagen.
  map.addLayer({
    id: 'net-funicular', type: 'line', source: 'network', 'source-layer': 'paths', filter: ['==', ['get', 'railway'], 'funicular'],
    paint: {
      'line-color': RAILWAY_COLORS.funicular, 'line-opacity': 0.9, 'line-dasharray': [2, 1.2],
      'line-width': ['interpolate', ['linear'], ['zoom'], 8, 1.5, 16, 4],
    },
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
  // Hervorgehobene Option noch einmal obendrauf – sonst liegt sie u. U. unter anderen Optionen,
  // die dasselbe Gleis nutzen (z. B. in einer Schleife).
  map.addLayer({
    id: 'candidates-top', type: 'line', source: 'candidates', filter: ['==', ['get', 'option'], -1],
    layout: { 'line-cap': 'round', 'line-join': 'round' },
    paint: { 'line-color': ['get', 'color'], 'line-width': 10, 'line-opacity': 1 },
  });
  // Ab der 11. Option wiederholen sich die Farben – diese Optionen sind gestrichelt (weiße Lücken
  // über der Farbe). Die Strichelung lässt sich nicht je Feature steuern, deshalb eine eigene Ebene.
  const dash = { 'line-color': '#ffffff', 'line-width': 3, 'line-dasharray': [1.2, 1.2] };
  map.addLayer(
    {
      id: 'candidates-dash', type: 'line', source: 'candidates', filter: ['==', ['get', 'dashed'], true],
      layout: { 'line-cap': 'butt', 'line-join': 'round' }, paint: dash,
    },
    'candidates-top', // unter der hervorgehobenen Option
  );
  map.addLayer({
    id: 'candidates-top-dash', type: 'line', source: 'candidates', filter: ['==', ['get', 'option'], -1],
    layout: { 'line-cap': 'butt', 'line-join': 'round' }, paint: dash,
  });
  map.addLayer({
    // Bereits gewählter Weg: dunkel und schmaler als die Optionen – keine Optionsfarbe, damit man
    // bei Rundläufen (der Weg liegt neben/unter den Optionen) die Vorschläge gut erkennt.
    id: 'route', type: 'line', source: 'route', layout: { 'line-cap': 'round', 'line-join': 'round' },
    paint: { 'line-color': '#0f172a', 'line-opacity': 0.85, 'line-width': ['interpolate', ['linear'], ['zoom'], 8, 2, 16, 4] },
  }, 'candidates'); // unter den Optionen
  // Ladestellen der Güterkunden: braune Quadrate-Optik (kräftiger Rand), etwas später sichtbar
  map.addLayer({
    id: 'freight-stops', type: 'circle', source: 'network', 'source-layer': 'stops', minzoom: 11, filter: ['==', ['get', 'freight'], true],
    paint: {
      'circle-color': FREIGHT.customer, 'circle-stroke-color': FREIGHT.customerEdge, 'circle-stroke-width': 2,
      'circle-radius': ['interpolate', ['linear'], ['zoom'], 11, 3, 16, 7],
    },
  });
  // Übergabepunkte (violett), Umschlagplätze (türkis) und Umladestellen zwischen Spurweiten (braun) – schon von weitem sichtbar
  map.addLayer({
    id: 'freight-nodes', type: 'circle', source: 'freight-nodes', minzoom: 6,
    paint: {
      'circle-color': ['match', ['get', 'kind'], 'gateway', FREIGHT.gateway, 'transfer', FREIGHT.transfer, FREIGHT.hub],
      'circle-stroke-color': '#fff', 'circle-stroke-width': 2,
      'circle-radius': ['interpolate', ['linear'], ['zoom'], 6, 4, 14, 10],
    },
  });
  map.addLayer({
    id: 'stops', type: 'circle', source: 'network', 'source-layer': 'stops', minzoom: 10, filter: ['!=', ['get', 'freight'], true],
    paint: {
      // Übergabebahnhöfe (Ende des Spielgebiets): violetter, breiter Rand
      'circle-color': '#fff',
      'circle-stroke-color': ['case', ['==', ['get', 'handover'], true], '#7c3aed', '#111827'],
      'circle-stroke-width': ['case', ['==', ['get', 'handover'], true], 3, 1.5],
      'circle-radius': ['interpolate', ['linear'], ['zoom'], 10, ['case', ['==', ['get', 'handover'], true], 4, 2.5], 16, 6],
    },
  });
  // Eigene Basen: orange, größer und schon bei kleinem Maßstab sichtbar.
  map.addLayer({
    id: 'base-stops', type: 'circle', source: 'base-stops', minzoom: 7,
    paint: {
      'circle-color': '#f59e0b', 'circle-stroke-color': '#7c2d12', 'circle-stroke-width': 2,
      'circle-radius': ['interpolate', ['linear'], ['zoom'], 7, 5, 12, 6, 16, 9],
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
    paint: { 'circle-color': OWN, 'circle-stroke-color': '#fff', 'circle-stroke-width': 2, 'circle-radius': 7 },
  });
  map.addLayer({
    id: 'tip', type: 'circle', source: 'tip',
    paint: { 'circle-color': '#fbbf24', 'circle-stroke-color': '#111827', 'circle-stroke-width': 2, 'circle-radius': 8 },
  });
  // Betriebshalte: rotes Achteck wie ein Stoppschild
  map.addImage('op-halt', octagonImage(), { pixelRatio: 2 });
  map.addLayer({
    id: 'op-halts', type: 'symbol', source: 'op-halts',
    layout: { 'icon-image': 'op-halt', 'icon-allow-overlap': true, 'icon-ignore-placement': true },
  });
  // Warenfilter: Versender und Empfänger der gewählten Ware (über den übrigen Güterkunden)
  map.addLayer({
    id: 'freight-filter', type: 'circle', source: 'freight-filter', minzoom: 6,
    paint: {
      'circle-color': ['match', ['get', 'role'], 'recv', FREIGHT.recv, FREIGHT.send],
      'circle-stroke-color': ['match', ['get', 'role'], 'both', FREIGHT.recv, INK],
      'circle-stroke-width': ['match', ['get', 'role'], 'both', 3, 1.5],
      'circle-radius': ['interpolate', ['linear'], ['zoom'], 6, 5, 11, 7, 16, 10],
    },
  });
  // Güterströme eines Kunden: Luftlinien zu Abnehmern (grün) und von Lieferanten (pink), über Umlade- und
  // Umschlagstellen; bediente Relationen durchgezogen, unbediente gestrichelt; Breite nach Angebot.
  const flowColor = ['match', ['get', 'dir'], 'in', FREIGHT.recv, FREIGHT.send] as any;
  const flowWidth = ['interpolate', ['linear'], ['get', 'per_day'], 0, 1.5, 10, 3, 50, 6] as any;
  map.addLayer({
    id: 'freight-flows', type: 'line', source: 'freight-flows', filter: ['==', ['get', 'served'], true],
    layout: { 'line-cap': 'round', 'line-join': 'round' },
    paint: { 'line-color': flowColor, 'line-width': flowWidth, 'line-opacity': 0.85 },
  });
  map.addLayer({
    id: 'freight-flows-open', type: 'line', source: 'freight-flows', filter: ['==', ['get', 'served'], false],
    layout: { 'line-join': 'round' },
    paint: { 'line-color': flowColor, 'line-width': flowWidth, 'line-opacity': 0.75, 'line-dasharray': [2, 1.5] },
  });
  map.addLayer({
    id: 'freight-flow-pts', type: 'circle', source: 'freight-flow-pts',
    paint: {
      'circle-color': ['match', ['get', 'kind'], 'self', INK, 'transfer', FREIGHT.transfer, 'hub', FREIGHT.hub, 'gateway', FREIGHT.gateway,
        'out', FREIGHT.send, 'in', FREIGHT.recv, '#6b7280'],
      'circle-radius': ['match', ['get', 'kind'], 'self', 8, 'transfer', 6, 'hub', 6, 5],
      'circle-stroke-color': '#ffffff', 'circle-stroke-width': 2,
    },
  });
}

/** Achteck in Rot mit weißem Rand (angelehnt an das Stoppschild) als Kartensymbol. */
export function octagonImage(): ImageData {
  const size = 36;
  const c = document.createElement('canvas');
  c.width = c.height = size;
  const ctx = c.getContext('2d')!;
  const r = size / 2 - 2;
  ctx.beginPath();
  for (let i = 0; i < 8; i++) {
    const a = Math.PI / 8 + (i * Math.PI) / 4;
    const x = size / 2 + r * Math.cos(a);
    const y = size / 2 + r * Math.sin(a);
    if (i === 0) ctx.moveTo(x, y);
    else ctx.lineTo(x, y);
  }
  ctx.closePath();
  ctx.fillStyle = STOP_RED;
  ctx.fill();
  ctx.lineWidth = 3;
  ctx.strokeStyle = '#ffffff';
  ctx.stroke();
  ctx.fillStyle = '#ffffff';
  ctx.fillRect(size / 2 - 8, size / 2 - 2.5, 16, 5); // Balken: „Halt“
  return ctx.getImageData(0, 0, size, size);
}
