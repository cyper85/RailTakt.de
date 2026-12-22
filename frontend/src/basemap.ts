// Hintergrundkarte: Vektorkacheln (OpenMapTiles-Schema) vom eigenen TileServer GL.
// Der Stil „OSM Bright“ wird beim Laden gedämpft: Farben grau und aufgehellt, damit das Spielnetz
// vorne steht (wie früher die entsättigte Rasterkarte mit 45 % Deckkraft). Bahnlinien und
// Bahnhofssymbole der Grundkarte entfallen – die zeichnet das Spiel selbst.
// Zugriff nur für freigegebene Seiten (Referer-Prüfung im nginx vor dem Kachelserver).
// Auch der Netz-Inspektor (inspector.ts) nutzt diese Grundkarte.
import maplibregl from 'maplibre-gl';
import { mapStart } from './api';
import { t } from './i18n';

const STYLE_URL = 'https://vtile.stadtplan-ilmenau.de/styles/osm-bright/style.json';
const RASTER_TILES = ['a', 'b', 'c'].map((s) => `https://${s}.tile.stadtplan-ilmenau.de/tile/{z}/{x}/{y}.png`);
const ATTRIBUTION = t('map.attribution');

const FADE = 0.55; // Anteil Weiß in Flächen und Linien
const TEXT_FADE = 0.25; // Beschriftungen bleiben lesbarer

/** Grundkartenebenen, die das Spiel selbst zeichnet oder die nur ablenken (Läden, Einbahnpfeile). */
function dropLayer(id: string): boolean {
  if (id === 'landuse-railway') return false;
  return /railway|transit|cablecar|^poi-|^road_oneway/.test(id);
}

/** Farbe → Grauwert, mit Weiß gemischt. Unbekannte Formate bleiben unverändert. */
export function muteColor(c: string, fade: number): string {
  const rgba = parseColor(c);
  if (!rgba) return c;
  const [r, g, b, a] = rgba;
  const grey = 0.299 * r + 0.587 * g + 0.114 * b;
  const v = Math.round(grey + (255 - grey) * fade);
  return a >= 1 ? `rgb(${v},${v},${v})` : `rgba(${v},${v},${v},${a})`;
}

function parseColor(c: string): [number, number, number, number] | null {
  let m = c.match(/^#([0-9a-f]{3,8})$/i);
  if (m) {
    let h = m[1];
    if (h.length === 3 || h.length === 4) h = [...h].map((x) => x + x).join('');
    if (h.length !== 6 && h.length !== 8) return null;
    const n = (i: number) => parseInt(h.slice(i, i + 2), 16);
    return [n(0), n(2), n(4), h.length === 8 ? n(6) / 255 : 1];
  }
  m = c.match(/^rgba?\(\s*([\d.]+)\s*,\s*([\d.]+)\s*,\s*([\d.]+)\s*(?:,\s*([\d.]+)\s*)?\)$/i);
  if (m) return [+m[1], +m[2], +m[3], m[4] === undefined ? 1 : +m[4]];
  m = c.match(/^hsla?\(\s*([\d.]+)\s*,\s*([\d.]+)%\s*,\s*([\d.]+)%\s*(?:,\s*([\d.]+)\s*)?\)$/i);
  if (m) {
    const h = +m[1] / 360, s = +m[2] / 100, l = +m[3] / 100;
    const q = l < 0.5 ? l * (1 + s) : l + s - l * s, p = 2 * l - q;
    const ch = (t: number) => {
      t = (t + 1) % 1;
      const v = t < 1 / 6 ? p + (q - p) * 6 * t : t < 1 / 2 ? q : t < 2 / 3 ? p + (q - p) * (2 / 3 - t) * 6 : p;
      return Math.round(v * 255);
    };
    return [ch(h + 1 / 3), ch(h), ch(h - 1 / 3), m[4] === undefined ? 1 : +m[4]];
  }
  return null;
}

/** Alle Farbangaben in einem Wert (auch in Ausdrücken und Zoomstufen) dämpfen. */
function muteValue(v: unknown, fade: number): unknown {
  if (typeof v === 'string') return muteColor(v, fade);
  if (Array.isArray(v)) return v.map((x) => muteValue(x, fade));
  if (v && typeof v === 'object') return Object.fromEntries(Object.entries(v).map(([k, x]) => [k, muteValue(x, fade)]));
  return v;
}

function mutePaint(paint: Record<string, unknown> | undefined): Record<string, unknown> | undefined {
  if (!paint) return paint;
  const out: Record<string, unknown> = {};
  for (const [k, v] of Object.entries(paint)) {
    if (!k.endsWith('-color')) out[k] = v;
    else out[k] = muteValue(v, k.startsWith('text-') ? TEXT_FADE : FADE);
  }
  return out;
}

/** Hintergrundkarte in die (noch leere) Karte legen. Fällt bei einem Fehler auf die Rasterkarte zurück. */
export async function addBasemap(map: maplibregl.Map): Promise<void> {
  try {
    const res = await fetch(STYLE_URL);
    if (!res.ok) throw new Error(`Stil: HTTP ${res.status}`);
    const style = (await res.json()) as maplibregl.StyleSpecification;
    if (style.glyphs) map.setGlyphs(style.glyphs);
    if (typeof style.sprite === 'string') map.setSprite(style.sprite);
    // Manche Symbole fehlen im Sprite des Servers: leer lassen statt Warnungen
    map.on('styleimagemissing', (e) => {
      if (!map.hasImage(e.id)) map.addImage(e.id, { width: 1, height: 1, data: new Uint8Array(4) });
    });
    for (const [id, src] of Object.entries(style.sources)) {
      map.addSource(id, { ...src, attribution: ATTRIBUTION } as maplibregl.SourceSpecification);
    }
    for (const layer of style.layers) {
      if (dropLayer(layer.id)) continue;
      const l = { ...layer } as maplibregl.LayerSpecification & { paint?: Record<string, unknown> };
      l.paint = mutePaint(l.paint);
      if (l.type === 'symbol') {
        // Symbole der Grundkarte (Schilder) blass, damit Spielsymbole auffallen
        l.paint = { ...l.paint, 'icon-opacity': 0.5 };
      }
      map.addLayer(l as maplibregl.LayerSpecification);
    }
  } catch (err) {
    console.warn('Vektorkarte nicht verfügbar, nehme Rasterkarte:', err);
    map.addSource('osm', { type: 'raster', tiles: RASTER_TILES, tileSize: 256, maxzoom: 19, attribution: ATTRIBUTION });
    map.addLayer({ id: 'osm', type: 'raster', source: 'osm', paint: { 'raster-saturation': -1, 'raster-opacity': 0.45 } });
  }
}

/** Adresse beim Laden der Seite – vor dem Anlegen der Karte gelesen: Mit `hash: true` schreibt MapLibre
 *  schon im Konstruktor den Start-Ausschnitt (Erfurt) in die Adresse. */
const initialHash = location.hash;

/** Beim ersten Aufruf (ohne Ausschnitt in der Adresse) zum Kartenstart der Welt springen. */
export function jumpToWorldStart(map: maplibregl.Map) {
  if (initialHash) return; // Ausschnitt aus der Adresse (Lesezeichen, Neuladen) hat Vorrang
  let moved = false; // hat der Spieler die Karte inzwischen selbst bewegt?
  map.once('movestart', (e) => {
    if ((e as { originalEvent?: Event }).originalEvent) moved = true;
  });
  mapStart()
    .then((s) => {
      if (!moved) map.jumpTo({ center: [s.lon, s.lat], zoom: s.zoom });
    })
    .catch(() => {}); // ohne Antwort bleibt die Karte, wo sie ist
}
