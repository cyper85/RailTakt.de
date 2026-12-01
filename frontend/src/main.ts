import { addBasemap } from './basemap';
import maplibregl, { type GeoJSONSource, type MapMouseEvent } from 'maplibre-gl';
import 'maplibre-gl/dist/maplibre-gl.css';
import './style.css';

import * as api from './api';
import type { LedgerEntry, Me, Preset, Quote, SavedRoute, StationInfo, UnitType, Vehicle } from './api';
import { Graph, type LngLat, type Step, type StopInfo } from './graph';
import { directional, LiveTrains, placeUnits } from './live';
import { TrainOverlay } from './overlay';
import { Planner, type HaltChoice, type LineChoice, type View } from './planner';
import { satLevel, statsDialogHTML, statsPanelHTML as statsPanel } from './stats';
import { openTimetable } from './timetable';
import { infraHTML, newsHTML } from './infra';

// Farben der Planer-Optionen: rot, blau, grün, orange, violett, türkis, rosa, senf, braun, hellgrün.
// Ab der 11. Option wiederholen sie sich gestrichelt (siehe optionStyle).
const OPTION_COLORS = ['#e11d48', '#2563eb', '#16a34a', '#ea580c', '#7c3aed', '#0891b2', '#f472b6', '#ca8a04', '#92400e', '#84cc16'];
const RAILWAY_COLORS: Record<string, string> = {
  rail: '#4b5563',
  light_rail: '#7c3aed',
  tram: '#f87171',
  narrow_gauge: '#b45309',
  funicular: '#0f766e', // Standseilbahn (gestrichelt, nicht befahrbar)
};
const MODE_LABEL: Record<string, string> = { rail: 'Eisenbahn', tram: 'Straßenbahn', narrow_gauge: 'Schmalspur' };

type Tab = 'fleet' | 'bases' | 'routes' | 'takt' | 'stats' | 'account';

const content = document.getElementById('content')!;
let graph: Graph;
let planner: Planner;
let live: LiveTrains;
let view: View | null = null; // Entscheidung an der Spitze des Zuglaufs in Planung
let me: Me | null = null;
/** Basen-Reiter: zuletzt gewählter Zugtyp je Basis (bleibt nach dem Kauf stehen) und auf-/zugeklappte Basen. */
const buyChoice = new Map<number, string>();
const baseOpen = new Map<number, boolean>();
/** Zuglauf im Bearbeitenfenster: Name und Halt-Positionen (Entwurf bis zum Speichern). */
// ops: Betriebshalte (Positionen) – auf der Karte am Fahrweg gesetzt (Achteck)
let routeEdit: { id: number; name: string; halts: Set<number>; ops: Set<number> } | null = null;
let units: UnitType[] = [];
let presets: Preset[] = [];
const catalog = new Map<string, UnitType>();
const goods = new Map<string, api.Good>();
// Warenfilter der Karte: Versender (grün) und Empfänger (pink – blau sind die eigenen Züge) hervorheben
let freightList: api.FreightCustomer[] = [];
let freightGood: string | null = (() => {
  try {
    return localStorage.getItem('trainsim.freightGood');
  } catch {
    return null;
  }
})();
// Zug im Umbau (vehicleId) bzw. neuer Zug im Editor an einer Basis (baseId, vehicleId = 0)
let editing: { vehicleId: number; units: string[]; baseId?: number } | null = null;
let myPresets: api.PlayerPreset[] | null = null; // eigene Schnellauswahl (null = neu laden)
const trainChecks = new Map<string, string | null | 'loading'>(); // Prüfergebnis je Zusammenstellung

// Draufsichten: SVGs werden einmal mit PPM Pixeln je Meter gerastert und dann von der
// Zeichenfläche (overlay.ts) maßstäblich auf die Karte gezeichnet.
const PPM = 16;
const unitImages = new Map<string, CanvasImageSource>();
let overlay: TrainOverlay;
let saved: SavedRoute[] = [];
let tab: Tab = 'fleet';
let shownRoute: number | null = null;
let dispatchFor: number | null = null; // Fahrzeug, für das gerade ein Zuglauf gewählt wird
let pickingBase = false;
let message: { text: string; error?: boolean } | null = null;
let resaleShare = 0.6;
const quotes = new Map<number, Quote[] | 'loading'>(); // Kostenvoranschläge je Fahrzeug
let ledger: LedgerEntry[] | null = null;
let unlocks: { passengers: number; unlocks: api.UnlockInfo[] } | null = null;
let schedules: api.Schedule[] | null = null;
const ALL_DAYS = 0x7f; // Wochentage als Bitmaske, Bit 0 = Montag
let draftRoutes: number[] = []; // Umlauf in Arbeit
let schedView: number | 'new' | null = null; // Umlauf im Seitenfenster (oder Neuanlage)
let schedEditing = false; // Seitenfenster zeigt das Formular statt der Details
// übrige Eingaben des Umlauf-Formulars (bleiben beim Neuzeichnen erhalten); id = bearbeiteter Umlauf
let draft = {
  id: null as number | null,
  name: '',
  interval: 60,
  offset: 0,
  vehicles: [] as number[],
  hourFrom: 0,
  hourTo: 24,
  days: ALL_DAYS,
};

/** Eingaben des Umlauf-Formulars in den Entwurf übernehmen (vor dem Neuzeichnen). */
function readDraftForm() {
  const form = qa<HTMLFormElement>('#schedule')[0];
  if (!form) return;
  const f = new FormData(form);
  draft.name = String(f.get('name') ?? '');
  draft.interval = Number(f.get('interval')) || draft.interval;
  draft.offset = Number(f.get('offset')) || 0;
  draft.vehicles = f.getAll('vehicle').map(Number);
  if (f.has('hour_from')) {
    draft.hourFrom = Number(f.get('hour_from'));
    draft.hourTo = Number(f.get('hour_to'));
  }
  if (f.has('days_set')) draft.days = f.getAll('day').reduce((m, d) => m | (1 << Number(d)), 0);
}

// Umlaufzeit je Auswahl (Zugläufe + Züge) – nur neu abfragen, wenn sich die Auswahl ändert
let cycleCache: { key: string; cycle?: number; error?: string } | null = null;

/** Hinweis im Umlauf-Formular: Umlaufzeit und wie viele Züge der Takt braucht. */
async function updateCycleHint() {
  const el = qa('[data-cycle-hint]')[0];
  if (!el) return;
  readDraftForm();
  const vehicles = draft.vehicles;
  if (!draftRoutes.length || !vehicles.length) {
    el.innerHTML = '';
    return;
  }
  const key = `${draftRoutes.join(',')}|${vehicles.join(',')}`;
  if (cycleCache?.key !== key) {
    try {
      const res = await api.checkSchedule(draftRoutes, vehicles, draft.id ?? undefined);
      cycleCache = { key, cycle: res.cycle_min, error: res.error };
    } catch {
      return;
    }
  }
  if (cycleCache.error) {
    el.innerHTML = `<p class="warn">${esc(cycleCache.error)}</p>`;
    return;
  }
  if (cycleCache.cycle === undefined) {
    el.innerHTML = '';
    return;
  }
  const need = Math.max(1, Math.ceil(cycleCache.cycle / Math.max(1, draft.interval)));
  const enough = vehicles.length >= need;
  el.innerHTML = `<p class="${enough ? 'ok' : 'warn'}">Ein Umlauf dauert etwa ${cycleCache.cycle} min – für den
    ${draft.interval}-min-Takt braucht es mindestens <b>${need} ${need === 1 ? 'Zug' : 'Züge'}</b>
    (ausgewählt: ${vehicles.length}).${enough ? '' : ' So lässt sich der Umlauf nicht speichern.'}</p>`;
}

function resetDraft() {
  qa('#schedule')[0]?.remove(); // altes Formular nicht beim nächsten Zeichnen wieder einlesen
  draft = { id: null, name: '', interval: 60, offset: 0, vehicles: [], hourFrom: 0, hourTo: 24, days: ALL_DAYS };
  draftRoutes = [];
}
// Spielzeit: Stand vom Server plus seither vergangene Zeit × Spielgeschwindigkeit
let clock = { game: 0, real: 0, speed: 4 };
let loadShown: number | null = null; // Fahrt, deren Fahrgäste nach Ziel aufgeklappt sind
let detailVehicle: number | null = null; // Zug, dessen Detailansicht offen ist
const dialog = document.getElementById('dialog')!;
const statusBar = document.getElementById('status')!; // Statusleiste oben rechts (renderStatus)

/** Elemente in Panel und Detailfenster finden (Aktionen und Live-Werte stehen in beiden). */
function qa<T extends Element = HTMLElement>(sel: string): T[] {
  return [...content.querySelectorAll<T>(sel), ...dialog.querySelectorAll<T>(sel)];
}

let accountOpen = false; // Seite „Nutzerkonto“ im Seitenfenster
let account: api.AccountInfo | null = null;

/** Seitenfenster zeichnen: Nutzerkonto oder Detailansicht eines Zuges (oder schließen). */
function renderDialog() {
  // Scrollstand (Fenster, Katalogliste) und Fokus im Suchfeld über das Neuzeichnen retten
  const scrolls = new Map<string, number>([['', dialog.scrollTop]]);
  dialog.querySelectorAll<HTMLElement>('[data-keep-scroll]').forEach((el) => scrolls.set(el.dataset.keepScroll!, el.scrollTop));
  const focused = document.activeElement instanceof HTMLInputElement && dialog.contains(document.activeElement)
    ? { sel: document.activeElement.matches('[data-cat-q]') ? '[data-cat-q]' : '', pos: document.activeElement.selectionStart }
    : null;
  renderDialogContent();
  dialog.scrollTop = scrolls.get('') ?? 0;
  dialog.querySelectorAll<HTMLElement>('[data-keep-scroll]').forEach((el) => (el.scrollTop = scrolls.get(el.dataset.keepScroll!) ?? 0));
  if (focused?.sel) {
    const el = dialog.querySelector<HTMLInputElement>(focused.sel);
    el?.focus();
    if (el && focused.pos !== null) el.setSelectionRange(focused.pos, focused.pos);
  }
}

function renderDialogContent() {
  if (accountOpen && me) {
    dialog.hidden = false;
    dialog.innerHTML = accountPageHTML();
    return;
  }
  if (tab === 'stats' && me && stats && stats.range === statsRange && statsDialogOpen && !accountOpen) {
    dialog.hidden = false;
    dialog.innerHTML = statsDialogHTML(stats);
    return;
  }
  if (tab === 'takt' && me && schedView !== null && schedules) {
    dialog.hidden = false;
    dialog.innerHTML = scheduleDialogHTML();
    return;
  }
  if (tab === 'bases' && me && editing?.baseId) {
    dialog.hidden = false;
    dialog.innerHTML = composeHTML();
    return;
  }
  if (tab === 'routes' && me && routeEdit) {
    dialog.hidden = false;
    dialog.innerHTML = routeEditHTML();
    return;
  }
  const v = tab === 'fleet' && me ? me.vehicles.find((x) => x.id === detailVehicle) : undefined;
  if (!v) {
    detailVehicle = null;
    dialog.hidden = true;
    dialog.innerHTML = '';
    return;
  }
  dialog.hidden = false;
  dialog.innerHTML = vehicleDetailHTML(v);
}

function openAccount(open: boolean) {
  accountOpen = open;
  account = null; // frisch laden
  if (open) detailVehicle = null;
  render();
}

function accountPageHTML(): string {
  const head = `<div class="dialog-head"><div><b>Nutzerkonto</b></div>
      <button class="icon" data-dialog-close title="Schließen">✕</button></div>`;
  if (!account) {
    void api.loadAccount().then((a) => {
      account = a;
      if (accountOpen) render();
    });
    return `${head}<p class="muted">Lade …</p>`;
  }
  const p = account.player;
  const s = account.stats;
  const since = new Date(p.created_at).toLocaleDateString('de-DE', { day: '2-digit', month: 'long', year: 'numeric' });
  return `${head}
    <p><b>${esc(p.name)}</b><br><span class="muted">Spieler seit ${since}</span></p>
    <table class="stats">
      <tr><td>Kontostand</td><td>${eur(p.money)}</td></tr>
      <tr><td>Fahrten</td><td>${num(s.runs)}</td></tr>
      <tr><td>Beförderte Fahrgäste</td><td>${num(s.passengers)}</td></tr>
      <tr><td>Fahrgeld insgesamt</td><td>${eur(s.revenue)}</td></tr>
      <tr><td>Züge · Basen</td><td>${s.vehicles} · ${s.bases}</td></tr>
      <tr><td>Zugläufe · Umläufe</td><td>${s.routes} · ${s.schedules}</td></tr>
    </table>
    <h2>Anmeldung</h2>
    <p class="muted">Bisher nur mit Namen, ohne Passwort. Später meldest du dich über ein bestehendes Konto
      (OpenStreetMap, GitHub oder Google) an.</p>
    <h2>Konto löschen</h2>
    <p class="muted">Löscht dein Konto mit allem, was dazugehört: Basen, Züge, auch fahrende, Zugläufe, Umläufe,
      Freischaltungen und Buchungen. Das lässt sich nicht rückgängig machen.</p>
    <label class="check">Zur Bestätigung deinen Spielernamen eingeben:
      <input data-delete-confirm autocomplete="off" placeholder="${esc(p.name)}"></label>
    <div class="row"><button class="danger" data-account-delete disabled>Konto endgültig löschen</button></div>`;
}

function openDetail(vehicleId: number | null) {
  if (vehicleId !== null) accountOpen = false;
  detailVehicle = vehicleId;
  dispatchFor = null;
  editing = null;
  if (vehicleId !== null) tab = 'fleet';
  render();
}

const map = new maplibregl.Map({
  container: 'map',
  center: [11.03, 50.98],
  zoom: 10,
  hash: true,
  // Hintergrundkarte kommt nach dem Laden dazu (basemap.ts), darüber die Spielebenen
  style: { version: 8, sources: {}, layers: [] },
});
map.addControl(new maplibregl.NavigationControl(), 'top-right');
map.addControl(new maplibregl.ScaleControl(), 'bottom-right');

// ── Start ────────────────────────────────────────────────────────────────────

Promise.all([loadNetworkData(), new Promise((resolve) => map.on('load', resolve))])
  .then(async () => {
    await addBasemap(map);
    addLayers();
    const cat = await api.loadUnits();
    units = cat.units;
    presets = cat.presets;
    resaleShare = cat.resale_share ?? resaleShare;
    for (const u of units) catalog.set(u.id, u);
    for (const g of cat.goods ?? []) goods.set(g.id, g);
    await loadUnitImages();
    if (api.storedPlayerId() !== null) await refreshMe().catch(() => api.setPlayer(null));
    await refreshRuns();
    if (me) saved = await api.listRoutes();
    render();
    setInterval(updateCountdowns, 1000);
    setInterval(() => void poll(), 10000);
    setInterval(() => void pollStatus(), 2000);
    // Nur im Entwicklungsmodus: Zugriff für Browser-Konsole und automatische Tests.
    if (import.meta.env.DEV) Object.assign(window, { __dev: { map, graph, planner, live, placeUnits, catalog, overlay } });
  })
  .catch((err) => {
    console.error(err);
    content.innerHTML = `<p class="error">Netz konnte nicht geladen werden: ${esc(String(err))}</p>`;
  });

async function loadNetworkData() {
  const net = await api.loadNetwork();
  graph = new Graph(net.stops, net.graph);
  planner = new Planner(graph);
  live = new LiveTrains(graph);
}

/** Draufsichten (SVG) laden und mit PPM Pixeln je Meter rastern. */
async function loadUnitImages() {
  await Promise.all(
    units.map(
      (u) =>
        new Promise<void>((resolve) => {
          const img = new Image();
          img.onload = () => {
            const w = Math.round(u.length_m * PPM);
            const h = Math.round(u.width_m * PPM);
            const canvas = document.createElement('canvas');
            canvas.width = w;
            canvas.height = h;
            canvas.getContext('2d')!.drawImage(img, 0, 0, w, h);
            unitImages.set(u.image, canvas);
            resolve();
          };
          img.onerror = () => resolve(); // fehlende Grafik: dann eben kein Bild für diesen Typ
          img.src = unitURL(u.image);
        }),
    ),
  );
}

async function refreshMe() {
  me = await api.loadMe();
  clock = { game: me.game_time, real: Date.now(), speed: me.game_speed };
}

async function refreshRuns() {
  const [res, waiting, freight] = await Promise.all([
    api.loadRuns(),
    api.loadWaiting().catch(() => null),
    api.loadFreightCustomers().catch(() => null),
  ]);
  // Geometrie der fahrenden Züge vorher laden (der Zug fährt die echte Linie, nicht die Gerade)
  await graph.ensureGeometry(res.runs.flatMap((r) => r.route.steps));
  live.update(res.runs, res.server_time, res.game_speed);
  if (freight) freightList = freight;
  if (freight && overlay) {
    renderFreightFilter();
    setData(
      'freight-nodes',
      !unlocked('freight')
        ? []
        : freight
            .filter((c) => c.kind)
            .map((c) => ({ type: 'Feature', geometry: { type: 'Point', coordinates: [c.lon, c.lat] }, properties: { kind: c.kind } })),
    );
  }
  if (waiting && overlay) {
    overlay.waiting = waiting.map((w) => ({ coord: [w.lon, w.lat] as LngLat, n: w.n }));
    map.triggerRepaint();
  }
}

let statusRound = 0;
let statusBusy = false;

/** Alle 2 s: Besetzung und Störungen; alle 4 s die Wartenden. Bei neuen/beendeten oder neu geplanten
 *  Fahrten wird alles vollständig neu geladen. */
async function pollStatus() {
  if (statusBusy) return;
  statusBusy = true;
  try {
    const brokenBefore = live.runs.filter((r) => r.broken_since).length;
    const status = await api.loadRunStatus();
    if (live.patch(status)) await poll();
    checkNewBreakdowns();
    renderStatus();
    if (statusRound % 15 === 0) void pollNews(); // Nachrichten etwa alle 30 s
    if (statusRound++ % 2 === 0) {
      const waiting = await api.loadWaiting();
      overlay.waiting = waiting.map((w) => ({ coord: [w.lon, w.lat] as LngLat, n: w.n }));
    }
    map.triggerRepaint();
    const brokenAfter = live.runs.filter((r) => r.broken_since).length;
    if (brokenAfter !== brokenBefore && tab === 'fleet' && !editing) render();
    else {
      updateCountdowns();
      qa('[data-load-detail]').forEach((el) => void fillRunLoad(el, Number((el as HTMLElement).dataset.loadDetail)));
    }
  } catch {
    /* Server kurz nicht erreichbar */
  } finally {
    statusBusy = false;
  }
}

/** Liste „Ziel: Anzahl“ – für Wartende an Stationen und Fahrgäste im Zug. */
function destListHTML(list: api.DestCount[], total: number, what: string): string {
  // Angezeigt werden nur ganze Fahrgäste (das Modell rechnet mit Bruchteilen).
  const shown = roundToTotal(list, total);
  if (!shown.length) {
    return `<div class="muted">${what === 'warten' ? 'Gerade wartet niemand.' : 'Der Zug ist leer.'}</div>`;
  }
  const other = shown.length === 1 ? 'verschiedene Ziele' : 'weitere Ziele';
  return `<div class="waiting"><b>${num(Math.round(total))} ${what}</b>
    <div class="dest-list">${shown.map((d) => `<div><span>${d.name === null ? `<span class="muted">${other}</span>` : `→ ${esc(d.name)}`}</span><b>${d.n}</b></div>`).join('')}</div></div>`;
}

/**
 * Fahrgäste sind im Modell Bruchteile (2,6 + 1,4 + …). Einzeln gerundet passt die Summe der Ziele
 * nicht zur gerundeten Gesamtzahl – deshalb nach größten Resten verteilen. Was der Server als sehr
 * kleine Gruppen nicht einzeln liefert, ist ein eigener Posten „weitere Ziele“ (name = null).
 */
function roundToTotal(list: api.DestCount[], total: number): { name: string | null; n: number }[] {
  const rest = Math.max(0, total - list.reduce((s, d) => s + d.n, 0));
  const items = [...list.map((d) => ({ name: d.name as string | null, v: d.n })), { name: null, v: rest }];
  const out = items.map((x) => ({ name: x.name, n: Math.floor(x.v), frac: x.v - Math.floor(x.v) }));
  let left = Math.round(total) - out.reduce((s, x) => s + x.n, 0);
  for (const x of [...out].sort((a, b) => b.frac - a.frac)) {
    if (left <= 0) break;
    x.n++;
    left--;
  }
  return out.filter((x) => x.n > 0).map(({ name, n }) => ({ name, n }));
}

/** Fahrgäste im Zug nach Ziel in ein Element laden. */
async function fillRunLoad(el: Element | null, runId: number) {
  if (!el) return;
  try {
    const l = await api.loadRunLoad(runId);
    const cap = Object.entries(l.cargo_capacity ?? {});
    let html = l.capacity > 0 || !cap.length
      ? `${num(l.on_board)} von ${l.capacity} Plätzen besetzt${destListHTML(l.by_destination, l.on_board, 'an Bord')}`
      : '';
    if (cap.length) {
      const total = cap.reduce((s, [, n]) => s + n, 0);
      const loaded = l.cargo.reduce((s, c) => s + c.n, 0);
      const wagons = cap.map(([c, n]) => `${n}× ${api.CARGO_LABEL[c] ?? c}`).join(', ');
      html += `<div>${loaded} von ${total} Güterwagen beladen <span class="muted">(${esc(wagons)})</span></div>
        ${l.cargo.length
          ? `<div class="dest-list">${l.cargo.map((c) => `<div><span>${esc(c.good_name)} → ${esc(c.to_name)}${c.via_name ? ` <span class="muted">über ${esc(c.via_name)}</span>` : ''}</span><b>${c.n} Wg</b></div>`).join('')}</div>`
          : '<div class="muted">Keine Ladung.</div>'}`;
    }
    el.innerHTML = html;
  } catch {
    el.textContent = '';
  }
}

/** Regelmäßig: Fahrten aller Spieler und eigener Stand (Ankünfte). */
async function poll() {
  try {
    const before = new Set(live.runs.map((r) => r.id));
    await refreshRuns();
    const after = new Set(live.runs.map((r) => r.id));
    const changed = before.size !== after.size || [...before].some((id) => !after.has(id));
    if (me) {
      // Einnahmen kommen Halt für Halt – Kontostand daher immer auffrischen.
      await refreshMe();
      if (changed && tab !== 'routes' && !editing) {
        quotes.clear();
        render();
      } else {
        updateCountdowns();
        qa('[data-load-detail]').forEach((el) => void fillRunLoad(el, Number((el as HTMLElement).dataset.loadDetail)));
      }
    }
  } catch {
    /* Server kurz nicht erreichbar – beim nächsten Mal wieder */
  }
}

function addLayers() {
  const fc = (features: GeoJSON.Feature[]): GeoJSON.FeatureCollection => ({ type: 'FeatureCollection', features });

  // Kartennetz als Vektorkacheln vom Server (Ebenen „paths“ und „stops“): Die Karte lädt nur, was
  // sichtbar ist (vorher das ganze Netz als GeoJSON – MapLibre hielt dafür viel Speicher).
  map.addSource('network', {
    type: 'vector',
    tiles: [`${location.origin}/api/tiles/${encodeURIComponent(graph.version)}/{z}/{x}/{y}`],
    maxzoom: 14,
  });
  for (const id of ['saved', 'route', 'candidates', 'zone-halts', 'halts', 'tip', 'base-stops', 'freight-nodes', 'op-halts', 'freight-filter', 'freight-flows', 'freight-flow-pts']) {
    map.addSource(id, { type: 'geojson', data: fc([]) });
  }

  const railColor = ['match', ['get', 'railway'], ...Object.entries(RAILWAY_COLORS).flat(), '#000'] as any;
  map.addLayer({
    id: 'net-service', type: 'line', source: 'network', 'source-layer': 'paths',
    filter: ['all', ['!=', ['get', 'service'], ''], ['!=', ['get', 'railway'], 'funicular']],
    paint: { 'line-color': railColor, 'line-opacity': 0.35, 'line-width': ['interpolate', ['linear'], ['zoom'], 10, 0.5, 16, 2] },
  });
  map.addLayer({
    id: 'net-main', type: 'line', source: 'network', 'source-layer': 'paths',
    filter: ['all', ['==', ['get', 'service'], ''], ['!=', ['get', 'railway'], 'funicular']],
    paint: { 'line-color': railColor, 'line-opacity': 0.8, 'line-width': ['interpolate', ['linear'], ['zoom'], 8, 1, 16, 3] },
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
  map.on('mousemove', 'candidates', (e) => highlightOption(e.features?.[0]?.properties?.option ?? null));
  map.on('mouseleave', 'candidates', () => highlightOption(null));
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
      'circle-color': '#fde68a', 'circle-stroke-color': '#92400e', 'circle-stroke-width': 2,
      'circle-radius': ['interpolate', ['linear'], ['zoom'], 11, 3, 16, 7],
    },
  });
  // Übergabepunkte (violett), Umschlagplätze (türkis) und Umladestellen zwischen Spurweiten (braun) – schon von weitem sichtbar
  map.addLayer({
    id: 'freight-nodes', type: 'circle', source: 'freight-nodes', minzoom: 6,
    paint: {
      'circle-color': ['match', ['get', 'kind'], 'gateway', '#7c3aed', 'transfer', '#b45309', '#0d9488'],
      'circle-stroke-color': '#fff', 'circle-stroke-width': 2,
      'circle-radius': ['interpolate', ['linear'], ['zoom'], 6, 4, 14, 10],
    },
  });
  map.addLayer({
    id: 'stops', type: 'circle', source: 'network', 'source-layer': 'stops', minzoom: 10, filter: ['!=', ['get', 'freight'], true],
    paint: {
      'circle-color': '#fff', 'circle-stroke-color': '#111827', 'circle-stroke-width': 1.5,
      'circle-radius': ['interpolate', ['linear'], ['zoom'], 10, 2.5, 16, 6],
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
    paint: { 'circle-color': '#1d4ed8', 'circle-stroke-color': '#fff', 'circle-stroke-width': 2, 'circle-radius': 7 },
  });
  map.addLayer({
    id: 'tip', type: 'circle', source: 'tip',
    paint: { 'circle-color': '#fbbf24', 'circle-stroke-color': '#111827', 'circle-stroke-width': 2, 'circle-radius': 8 },
  });
  // Fahrende Züge: eigene Zeichenfläche über der Karte (siehe overlay.ts)
  overlay = new TrainOverlay(map, live, catalog, unitImages, () => me?.player.id, followStep);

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
      'circle-color': ['match', ['get', 'role'], 'recv', '#db2777', '#16a34a'],
      'circle-stroke-color': ['match', ['get', 'role'], 'both', '#db2777', '#111827'],
      'circle-stroke-width': ['match', ['get', 'role'], 'both', 3, 1.5],
      'circle-radius': ['interpolate', ['linear'], ['zoom'], 6, 5, 11, 7, 16, 10],
    },
  });
  map.addControl(new FreightFilterControl(), 'top-right');
  // Güterströme eines Kunden: Luftlinien zu Abnehmern (grün) und von Lieferanten (pink), über Umlade- und
  // Umschlagstellen; bediente Relationen durchgezogen, unbediente gestrichelt; Breite nach Angebot.
  const flowColor = ['match', ['get', 'dir'], 'in', '#db2777', '#16a34a'] as any;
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
      'circle-color': ['match', ['get', 'kind'], 'self', '#111827', 'transfer', '#b45309', 'hub', '#0d9488', 'gateway', '#7c3aed', 'out', '#16a34a', 'in', '#db2777', '#6b7280'],
      'circle-radius': ['match', ['get', 'kind'], 'self', 8, 'transfer', 6, 'hub', 6, 5],
      'circle-stroke-color': '#ffffff', 'circle-stroke-width': 2,
    },
  });
  map.on('click', onMapClick);
  for (const id of ['stops', 'freight-stops', 'candidates', 'zone-halts']) {
    map.on('mouseenter', id, () => (map.getCanvas().style.cursor = 'pointer'));
    map.on('mouseleave', id, () => (map.getCanvas().style.cursor = ''));
  }
  // Zeiger über Zügen (die liegen nicht in einer Kartenebene, daher eigener Treffertest)
  let overTrain = false;
  map.on('mousemove', (e) => {
    const hit = overlay.hitTest(e.point.x, e.point.y) !== null;
    if (hit !== overTrain) map.getCanvas().style.cursor = hit ? 'pointer' : '';
    overTrain = hit;
  });
}

/**
 * Warenfilter: Ist eine Ware gewählt, werden ihre Versender grün, Empfänger pink (beides: grün mit pinkem
 * Rand) markiert, die übrigen Güterkunden blass; die Etiketten zeigen die wartenden Wagen dieser Ware.
 */
function renderFreightFilter() {
  const on = unlocked('freight');
  const good = on ? freightGood : null;
  const roleOf = (c: api.FreightCustomer) => {
    const send = c.produces.includes(good!);
    const recv = c.consumes.includes(good!);
    return send && recv ? 'both' : send ? 'send' : recv ? 'recv' : null;
  };
  setData(
    'freight-filter',
    good
      ? freightList.flatMap((c) => {
          const role = roleOf(c);
          return role ? [{ type: 'Feature', geometry: { type: 'Point', coordinates: [c.lon, c.lat] }, properties: { role } }] : [];
        })
      : [],
  );
  if (map.getLayer('freight-stops')) {
    map.setPaintProperty('freight-stops', 'circle-opacity', good ? 0.25 : 1);
    map.setPaintProperty('freight-stops', 'circle-stroke-opacity', good ? 0.25 : 1);
  }
  if (overlay) {
    overlay.freight = !on
      ? []
      : good
        ? freightList.filter((c) => (c.waiting_goods?.[good] ?? 0) >= 1).map((c) => ({ coord: [c.lon, c.lat] as LngLat, n: c.waiting_goods![good] }))
        : freightList.filter((c) => c.waiting >= 1).map((c) => ({ coord: [c.lon, c.lat] as LngLat, n: c.waiting }));
    map.triggerRepaint();
  }
  freightControl?.update();
}

let freightControl: FreightFilterControl | null = null;

/** Auswahl „Ware“ oben rechts auf der Karte (nur mit freigeschaltetem Güterverkehr). */
class FreightFilterControl implements maplibregl.IControl {
  private el = document.createElement('div');
  onAdd(): HTMLElement {
    this.el.className = 'maplibregl-ctrl maplibregl-ctrl-group freight-filter';
    freightControl = this;
    this.update();
    return this.el;
  }
  onRemove() {
    this.el.remove();
    freightControl = null;
  }
  update() {
    const show = unlocked('freight') && goods.size > 0;
    this.el.hidden = !show;
    if (!show) return;
    const list = [...goods.values()].sort((a, b) => a.name.localeCompare(b.name, 'de'));
    this.el.innerHTML = `<label title="Versender (grün) und Empfänger (pink) einer Ware auf der Karte zeigen">Ware
      <select data-freight-good><option value="">– alle Güterkunden –</option>${list
        .map((g) => `<option value="${esc(g.id)}" ${g.id === freightGood ? 'selected' : ''}>${esc(g.name)}</option>`)
        .join('')}</select></label>
      ${freightGood ? '<div class="legend"><span class="dot send"></span>versendet <span class="dot recv"></span>empfängt <span class="dot both"></span>beides</div>' : ''}`;
    this.el.querySelector<HTMLSelectElement>('[data-freight-good]')!.addEventListener('change', (ev) => {
      freightGood = (ev.target as HTMLSelectElement).value || null;
      try {
        if (freightGood) localStorage.setItem('trainsim.freightGood', freightGood);
        else localStorage.removeItem('trainsim.freightGood');
      } catch {
        /* ohne Speicher: nur für diese Sitzung */
      }
      renderFreightFilter();
    });
  }
}

/** Achteck in Rot mit weißem Rand (angelehnt an das Stoppschild) als Kartensymbol. */
function octagonImage(): ImageData {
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
  ctx.fillStyle = '#dc2626';
  ctx.fill();
  ctx.lineWidth = 3;
  ctx.strokeStyle = '#ffffff';
  ctx.stroke();
  ctx.fillStyle = '#ffffff';
  ctx.fillRect(size / 2 - 8, size / 2 - 2.5, 16, 5); // Balken: „Halt“
  return ctx.getImageData(0, 0, size, size);
}

/** Position im gespeicherten Fahrweg → Knoten (0 = Start). */
function routeNode(steps: Step[], pos: number): number {
  return pos === 0 ? graph.entry(steps[0]) : graph.exit(steps[pos - 1]);
}

/** Abstand eines Bildschirmpunkts zu einer Linie (Pixel). */
function pxToLine(pt: { x: number; y: number }, line: LngLat[]): number {
  let best = Infinity;
  const ps = line.map((c) => map.project(c as [number, number]));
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
function opHaltCoord(steps: Step[], pos: number): LngLat {
  const line = graph.line([steps[pos - 1]]);
  return pointAlong(line, 0.5);
}

/** Punkt bei Anteil f der Länge einer Linie. */
function pointAlong(line: LngLat[], f: number): LngLat {
  const seg: number[] = [];
  let total = 0;
  for (let i = 1; i < line.length; i++) {
    const k = Math.cos((line[i][1] * Math.PI) / 180);
    const d = Math.hypot((line[i][0] - line[i - 1][0]) * k, line[i][1] - line[i - 1][1]);
    seg.push(d);
    total += d;
  }
  let rest = total * f;
  for (let i = 1; i < line.length; i++) {
    if (seg[i - 1] >= rest && seg[i - 1] > 0) {
      const t = rest / seg[i - 1];
      return [line[i - 1][0] + (line[i][0] - line[i - 1][0]) * t, line[i - 1][1] + (line[i][1] - line[i - 1][1]) * t];
    }
    rest -= seg[i - 1];
  }
  return line[line.length - 1];
}

/**
 * Bearbeiten eines Zuglaufs: Klick auf den Fahrweg in einem Bahnhofsbereich setzt dort einen
 * Betriebshalt (bzw. entfernt ihn). Getroffen wird das Gleisstück des Fahrwegs (z. B. das Überholgleis);
 * der Halt liegt an seinem Ende – der Zug hält davor, die Weiche bleibt frei. Nicht am Start oder Ziel.
 * true = Klick verarbeitet.
 */
function toggleOpHaltAt(e: MapMouseEvent): boolean {
  const ed = routeEdit;
  const r = ed ? saved.find((s) => s.id === ed.id) : undefined;
  if (!ed || !r || r.status !== 'ok' || !r.route.steps.length) return false;
  const steps = r.route.steps;
  let best = -1;
  let bestPx = 14;
  for (let pos = 1; pos < steps.length; pos++) {
    const node = routeNode(steps, pos);
    const zone = graph.zoneOf(node);
    // Gleisstück im Bereich (oder in den Bereich hinein), an dessen Ende der Halt läge
    if (!zone || !(zone.paths.has(steps[pos - 1].path) || zone.nodes.has(graph.entry(steps[pos - 1])))) continue;
    const px = pxToLine(e.point, graph.line([steps[pos - 1]]));
    if (px < bestPx) {
      best = pos;
      bestPx = px;
    }
  }
  if (best < 0) return false;
  if (ed.ops.has(best)) ed.ops.delete(best);
  else {
    // je Durchfahrt eines Bereichs nur ein Halt: andere Betriebshalte im selben Bereich ersetzen
    const zone = graph.zoneOf(routeNode(steps, best))!;
    for (const o of [...ed.ops]) if (graph.zoneOf(routeNode(steps, o))?.id === zone.id) ed.ops.delete(o);
    ed.ops.add(best);
    ed.halts.delete(best);
  }
  render();
  return true;
}

// ── Interaktion auf der Karte ────────────────────────────────────────────────

function onMapClick(e: MapMouseEvent) {
  const pad = 6;
  const box: [maplibregl.PointLike, maplibregl.PointLike] = [
    [e.point.x - pad, e.point.y - pad],
    [e.point.x + pad, e.point.y + pad],
  ];
  const train = overlay.hitTest(e.point.x, e.point.y);
  if (train !== null) return showTrainPopup(train, e.lngLat);
  if (tab === 'routes' && routeEdit && !planner.started && toggleOpHaltAt(e)) return;

  if (pickingBase || tab !== 'routes' || !me) {
    // Außerhalb der Planung: Bahnhofsinfo (Größe, Wartende, Preis einer Basis) bzw. Güterkunde
    const stop = map.queryRenderedFeatures(box, { layers: ['stops', 'freight-stops'] })[0];
    if (stop) void showStationPopup(stop.properties.node, e.lngLat);
    return;
  }

  if (!planner.started) {
    const stop = map.queryRenderedFeatures(box, { layers: ['stops', 'freight-stops'] })[0];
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

function showTrainPopup(runId: number, at: maplibregl.LngLat) {
  const pos = live.positions().find((p) => p.run.id === runId);
  if (!pos) return;
  const run = pos.run;
  const next = run.halt_names[pos.nextHalt] ?? run.end_name;
  const popup = new maplibregl.Popup({ maxWidth: '300px' })
    .setLngLat(at)
    .setHTML(
      `<div class="popup"><b>${esc(run.vehicle_name)}</b><br>
       <span class="muted">${esc(run.player_name)} · ${esc(run.route_name)}</span><br>
       <span data-motion-run="${run.id}">${motionText(run) || `Nächster Halt: ${esc(next)}`}</span><br>Ziel: ${esc(run.end_name)}, Ankunft in <span data-eta-run="${run.id}">${duration(live.remainingReal(run))}</span><br>
       ${waitingState(run) ? `<div class="warn">${esc(waitingState(run))}</div>` : ''}
       ${run.broken_since ? `<div class="error">⚠ Störung – der Zug steht${run.player_id === me?.player.id ? ' (entstören im Reiter Züge)' : ''}</div>` : ''}
       <div data-popup-load>${Math.round(run.on_board)} von ${run.capacity} Plätzen besetzt</div>
       <button class="link" data-popup-follow>${CAMERA} verfolgen</button>
       ${run.player_id === me?.player.id ? '<button class="link" data-popup-detail>Details</button>' : ''}</div>`,
    )
    .addTo(map);
  void fillRunLoad(popup.getElement().querySelector('[data-popup-load]'), run.id);
  popup.getElement().querySelector('[data-popup-follow]')?.addEventListener('click', () => {
    popup.remove();
    startFollow(run.id);
  });
  popup.getElement().querySelector('[data-popup-detail]')?.addEventListener('click', () => {
    popup.remove();
    openDetail(run.vehicle_id);
  });
}

const SIZE_LABEL = ['', 'sehr groß', 'groß', 'größer', 'mittel', 'kleiner', 'klein', 'sehr klein'];

/** Güterkunde: was er versendet (Chargen je Ziel) und was er empfängt. */
function freightPopupHTML(f: api.FreightInfo): string {
  const names = (ids: string[]) => ids.map((id) => esc(goods.get(id)?.name ?? id)).join(', ');
  const offers = f.offers.length
    ? `<table class="offers"><tr><th>Ware → Ziel</th><th title="wartende Wagenladungen">wartet</th><th title="Angebot je Spieltag (Obergrenze)">je Tag</th><th title="Fracht je Wagen">€/Wg</th></tr>
        ${f.offers
          .map(
            (o) => `<tr><td>${esc(o.good_name)} → ${esc(o.to_name)} <span class="muted">${o.km} km, ${esc(api.CARGO_LABEL[o.cargo] ?? o.cargo)}</span></td>
              <td><b>${Math.floor(o.wagons)}</b></td><td>${o.transfer ? '<span class="muted" title="umgeschlagen – wartet hier auf die Weiterfahrt">↻</span>' : `${o.per_day.toFixed(1)} <span class="muted">(${o.max.toFixed(1)})</span>`}</td><td>${num(o.pay)}</td></tr>`,
          )
          .join('')}</table>
       <div class="muted">Wagenladungen verfallen nach etwa einem Spieltag. Wer eine Relation regelmäßig bedient,
         bekommt mehr angeboten – bis zur Obergrenze in Klammern.</div>`
    : f.produces.length
      ? '<div class="muted">Kein Empfänger für diese Ware in Reichweite.</div>'
      : '';
  const flows = f.produces.length || f.consumes.length
    ? `<div class="row"><button class="link" data-flows="${esc(f.key)}">${flowKey === f.key ? 'Güterströme ausblenden' : '⇄ Güterströme zeigen'}</button></div>`
    : '';
  return `<div class="popup"><b>${esc(f.name)}</b> <span class="muted">${esc(f.label)}${f.category === 'uebergabe' || f.category === 'umschlag' ? '' : ' · Ladestelle'}</span><br>
    ${f.produces.length ? `versendet: <b>${names(f.produces)}</b><br>` : ''}
    ${f.consumes.length ? `empfängt: <b>${names(f.consumes)}</b><br>` : ''}
    ${offers}${flows}</div>`;
}

/** Nachfragefaktoren einer Station: Takt-Versorgung, Anbindung und Bus-Zubringer (Bonus), Kapazität (Abzug). */
/** Takt-Stufen je Verkehrsart (wie taktCurve im Server). */
const TAKT_HINT: Record<string, string> = {
  rail: '100 % ab 2-h-Takt, 130 % im Stundentakt, 150 % ab 30-min-Takt',
  tram: '100 % ab 60-min-Takt, 130 % im 20-min-Takt, 150 % ab 10-min-Takt',
};

function demandHTML(w: StationInfo['waiting'], bus: StationInfo['bus'], mode: string): string {
  const c = w.connect;
  const pct = (x: number) => `${Math.round(x * 100)} %`;
  const hubs = (c.hubs ?? [])
    .map((h) => {
      const ok = h.have >= h.count;
      const what = `${h.count}× Klasse ${h.max_class}${h.max_class > 1 ? ' oder größer' : ''}`;
      const names = h.names?.length ? ` (${h.names.map(esc).join(', ')}${h.have > h.names.length ? ' …' : ''})` : '';
      return `<span class="${ok ? '' : 'warn'}">${ok ? '✓' : '✗'} Anschluss ${what}: ${h.have}${names}</span>`;
    })
    .join('<br>');
  const cap =
    c.capacity < 0.995
      ? `<br><span class="warn">Kapazität −${pct(1 - c.capacity)}: ${pct(c.left_pct)} der Fahrgäste wurden zuletzt zurückgelassen (Zug voll)</span>`
      : '';
  const busLine = bus.lines
    ? `🚌 Bus-Zubringer ${bus.bonus > 0 ? `+${pct(bus.bonus)}` : '–'}: ${bus.lines} Buslinie${bus.lines === 1 ? '' : 'n'} in der Nähe, etwa ${num(bus.feeders)} Zubringer-Busse am Tag${bus.source === 'osm' ? ' (geschätzt aus OpenStreetMap)' : ''}`
    : '🚌 kein Bus in der Nähe';
  // Takt je Ziel: die nachfragestärksten Verbindungen, schwach bediente markiert
  const rels = (w.relations ?? []).slice(0, 8);
  const full = (lvl: number) => (lvl >= 0.995 ? '' : 'warn');
  const relRows = rels
    .map((r) => `<span class="${full(r.level)}">${esc(r.name)}: ${r.per_day < 0.5 ? 'kaum bedient' : `${num(r.per_day)} Abfahrten/Tag`} · ${pct(r.level)}</span>`)
    .join('<br>');
  const more = (w.relations?.length ?? 0) > rels.length ? `<br>… und ${(w.relations?.length ?? 0) - rels.length} weitere Ziele` : '';
  const takt = TAKT_HINT[mode] ?? TAKT_HINT.rail;
  return `<details class="demand"><summary class="muted">Nachfrage ×${(w.factor * (1 + bus.bonus)).toFixed(2)} · Takt ${pct(w.service)} · Anbindung ${pct(c.value)}${bus.bonus >= 0.005 ? ` · Bus +${pct(bus.bonus)}` : ''}${c.capacity < 0.995 ? ` · Kapazität −${pct(1 - c.capacity)}` : ''}</summary>
    <div class="muted">Takt je Ziel (direkte Abfahrten im letzten Spieltag; ${takt}):<br>${relRows || 'noch keine Verbindung'}${more}<br>
      Anbindung (bis +50 %): direkt erreichte Ziele ${c.dests} von ${c.need}<br>${hubs}${cap}<br>
      ${busLine}</div></details>`;
}

/** Veranstaltungen der nächsten Tage (Messe, Konzert, Spiel): Tag, Uhrzeit, Bahnbesucher. */
function eventsHTML(events: api.EventInfo[]): string {
  if (!events.length) return '';
  const t = clock.game + ((Date.now() - clock.real) / 1000) * clock.speed;
  const today = Math.floor(t / 86400);
  const dayName = (d: number) => (d === today ? 'heute' : d === today + 1 ? 'morgen' : WEEKDAYS[((d % 7) + 7) % 7]);
  const icon: Record<string, string> = { messe: '🏛', halle: '🎤', stadion: '⚽' };
  const rows = events
    .slice(0, 6)
    .map(
      (e) =>
        `<div class="${e.day === today ? '' : 'muted'}">${icon[e.kind] ?? '★'} <b>${dayName(e.day)}</b> ${e.from}–${e.to} Uhr: ${esc(e.label)} ${esc(e.name)}
          <span class="muted">· bis ${num(e.visitors)} Fahrgäste</span></div>`,
    )
    .join('');
  return `<div class="events">${rows}<div class="muted">Anreise vorher, Abreise danach – planbar im Takt (Betriebszeiten/-tage).</div></div>`;
}

/** Bahnhofsinfo: Größe, Wartende nach Ziel, Versorgung – und beim Gründen der Preis. */
async function showStationPopup(node: number, at: maplibregl.LngLat) {
  let info: StationInfo;
  try {
    info = await api.loadStation(node);
  } catch {
    return;
  }
  if (info.freight && !info.mode) {
    const p = new maplibregl.Popup({ maxWidth: '360px' }).setLngLat(at).setHTML(freightPopupHTML(info.freight)).addTo(map);
    bindFlowButton(p);
    return;
  }
  const w = info.waiting;
  const dests = w.by_destination ?? [];
  let base = '';
  if (me) {
    if (info.has_base) base = `<p class="muted">Hier hast du schon eine ${esc(MODE_LABEL[info.mode] ?? '')}-Basis.</p>`;
    else if (info.first_base && !info.free_start)
      base = `<p class="warn">Die erste Basis muss an einem kleinen Bahnhof liegen (Klasse 6–7).</p>`;
    else {
      const price = info.free_start ? 0 : info.base_price;
      const afford = price <= me.player.money;
      base = `<button data-popup-base ${afford ? '' : 'disabled'}>${MODE_LABEL[info.mode] ?? ''}-Basis gründen – ${price ? eur(price) : 'kostenlos'}${info.first_base ? ', mit Einsteigerzug' : ''}</button>
        ${afford ? '' : '<div class="muted">Nicht genug Geld</div>'}`;
    }
  }
  const popup = new maplibregl.Popup({ maxWidth: '320px' })
    .setLngLat(at)
    .setHTML(
      `<div class="popup"><b>${esc(info.name)}</b> <span class="muted">${esc(MODE_LABEL[info.mode] ?? info.mode)}</span><br>
       Klasse ${info.size_class} (${SIZE_LABEL[info.size_class] ?? ''}) ·
       ${num(info.residents)} Einwohner · ${num(info.jobs)} Arbeitsplätze${info.leisure ? ` · Freizeit ${num(info.leisure)}` : ''}<br>
       <span class="muted">etwa ${num(w.per_day)} Fahrgäste am Tag</span>
       ${demandHTML(w, info.bus, info.mode)}
       ${eventsHTML(w.events ?? [])}
       ${isNight() ? `<div class="muted">🌙 ${NIGHT_HINT}</div>` : ''}
       ${dests.length
         ? destListHTML(dests, w.total, 'warten')
         : w.per_day > 0
           ? '<div class="muted">Gerade wartet kaum jemand.</div>'
           : '<div class="muted">Keine Fahrgäste – kein Zuglauf verbindet diese Station mit einem Ziel.</div>'}
       ${info.freight && unlocked('freight') ? `<hr>${freightPopupHTML(info.freight)}` : ''}
       ${pickingBase || !me?.bases.length ? base : ''}</div>`,
    )
    .addTo(map);
  popup.getElement().querySelector('[data-popup-base]')?.addEventListener('click', () => {
    popup.remove();
    void onCreateBase(node, info.name);
  });
  bindFlowButton(popup);
}

// ── Güterströme eines Kunden ─────────────────────────────────────────────────

let flowKey: string | null = null; // Kunde, dessen Güterströme gerade gezeigt werden

function bindFlowButton(popup: maplibregl.Popup) {
  const btn = popup.getElement().querySelector<HTMLElement>('[data-flows]');
  btn?.addEventListener('click', () => {
    const key = btn.dataset.flows!;
    popup.remove();
    void showFlows(flowKey === key ? null : key);
  });
}

/** Güterströme zeigen (key) bzw. ausblenden (null): Linien vom Versender über Umlade- und Umschlagstellen
 *  zum Empfänger, die beteiligten Punkte, und eine Übersicht im Kartenrand. */
async function showFlows(key: string | null) {
  flowKey = key;
  if (!key) {
    setData('freight-flows', []);
    setData('freight-flow-pts', []);
    flowPanel.hidden = true;
    return;
  }
  let res: { out: api.Flow[]; in: api.Flow[] };
  try {
    res = await api.loadFlows(key);
  } catch {
    flowKey = null;
    return;
  }
  const lines: GeoJSON.Feature[] = [];
  const pts = new Map<string, GeoJSON.Feature>();
  const point = (p: api.FlowPoint, kind: string) => {
    if (!pts.has(p.key) || kind === 'self')
      pts.set(p.key, { type: 'Feature', geometry: { type: 'Point', coordinates: [p.lon, p.lat] }, properties: { kind, name: p.name } });
  };
  for (const [dir, list] of [['out', res.out], ['in', res.in]] as const) {
    for (const f of list) {
      const path = [f.from, ...(f.via ?? []), f.to];
      lines.push({
        type: 'Feature',
        geometry: { type: 'LineString', coordinates: path.map((p) => [p.lon, p.lat]) },
        properties: { dir, served: f.served, per_day: f.per_day },
      });
      const other = dir === 'out' ? f.to : f.from;
      point(other, other.kind ?? dir);
      for (const v of f.via ?? []) point(v, v.kind ?? 'hub');
    }
  }
  const self = res.out[0]?.from ?? res.in[0]?.to;
  if (self) point(self, 'self');
  setData('freight-flows', lines);
  setData('freight-flow-pts', [...pts.values()]);
  const row = (f: api.Flow, dir: 'out' | 'in') => {
    const other = dir === 'out' ? f.to : f.from;
    const via = f.via?.length ? ` <span class="muted">über ${f.via.map((v) => esc(v.name)).join(', ')}</span>` : '';
    return `<li class="${dir}"><span class="flow-mark ${f.served ? 'served' : ''}"></span>${esc(f.good_name)} ${dir === 'out' ? '→' : '←'} ${esc(other.name)}${via}
      <span class="muted">· ${f.per_day.toFixed(1)}/Tag${f.waiting ? ` · ${f.waiting} wartet` : ''}${f.served ? ' · bedient' : ''}</span></li>`;
  };
  flowPanel.innerHTML = `<div class="dialog-head"><b>Güterströme ${esc(self?.name ?? '')}</b>
      <button class="icon" data-flows-close title="Ausblenden">✕</button></div>
    <p class="muted">Grün: versendet · Pink: empfängt · durchgezogen = bedient, gestrichelt = noch nicht · Breite = Angebot je Tag.
      Braun = Umladestelle (Spurwechsel), türkis = Umschlagplatz mit wartender Ladung.</p>
    <ul class="flow-list">${res.out.map((f) => row(f, 'out')).join('')}${res.in.map((f) => row(f, 'in')).join('')}</ul>`;
  flowPanel.hidden = false;
  flowPanel.querySelector('[data-flows-close]')?.addEventListener('click', () => void showFlows(null));
  const all = [...pts.values()].map((p) => (p.geometry as GeoJSON.Point).coordinates as LngLat);
  if (all.length > 1) fitTo(all);
}

const flowPanel = (() => {
  const el = document.createElement('aside');
  el.id = 'flows';
  el.hidden = true;
  document.body.appendChild(el);
  return el;
})();

// ── Verfolgen-Kamera ─────────────────────────────────────────────────────────
// Der verfolgte Zug bleibt in der Mitte des sichtbaren Bereichs (neben dem Panel),
// die Karte gleitet mit. Verschiebt man die Karte selbst, endet die Verfolgung.

const CAMERA = '<span aria-hidden="true">🎥</span>';
let followRun: number | null = null;
let followSince = 0; // Zeitpunkt des Starts – solange die erste Kamerafahrt läuft, nicht nachführen
const followBadge = document.getElementById('follow-badge')!;

function panelPadding() {
  const panel = document.getElementById('panel')!;
  const wide = window.innerWidth > 640;
  const extra = !dialog.hidden && wide ? dialog.offsetWidth + 10 : 0; // Detailfenster neben dem Panel
  return { left: wide ? panel.offsetWidth + 20 + extra : 0, top: 0, right: 0, bottom: wide ? 0 : panel.offsetHeight };
}

function startFollow(runId: number) {
  const pos = live.positions().find((p) => p.run.id === runId);
  if (!pos) return;
  followRun = runId;
  followSince = Date.now();
  map.easeTo({ center: pos.coord, zoom: Math.max(map.getZoom(), 14), padding: panelPadding(), duration: 600 });
  updateFollowBadge();
  render();
}

function stopFollow() {
  if (followRun === null) return;
  followRun = null;
  updateFollowBadge();
  render();
}

function updateFollowBadge() {
  const run = live.runs.find((r) => r.id === followRun);
  followBadge.hidden = !run;
  if (run) {
    followBadge.innerHTML = `${CAMERA} Verfolge <b>${esc(run.vehicle_name)}</b> <span class="muted">(${esc(run.player_name)})</span>
      <button class="icon" data-stop-follow title="Verfolgung beenden">✕</button>`;
    followBadge.querySelector('[data-stop-follow]')!.addEventListener('click', stopFollow);
  }
}

/** Kamera nachführen – wird in jedem Bild vor dem Zeichnen der Züge aufgerufen. */
function followStep() {
  if (followRun === null || Date.now() - followSince < 650) return;
  const coord = live.positionOf(followRun);
  if (!coord) return stopFollow(); // angekommen
  map.jumpTo({ center: coord });
}

// Eigenes Verschieben der Karte (Maus oder Finger) beendet die Verfolgung, Zoomen nicht.
let pointerDown: { x: number; y: number } | null = null;
map.on('mousedown', (e) => (pointerDown = e.point));
map.on('mouseup', () => (pointerDown = null));
map.on('mousemove', (e) => {
  if (pointerDown && Math.abs(e.point.x - pointerDown.x) + Math.abs(e.point.y - pointerDown.y) > 5) stopFollow();
});
map.on('touchmove', (e) => {
  if (e.points.length === 1) stopFollow();
});

/** Option auf der Karte über alle anderen legen (null = keine). */
function highlightOption(option: number | null) {
  map.setFilter('candidates-top', ['==', ['get', 'option'], option ?? -1]);
  map.setFilter('candidates-top-dash', ['all', ['==', ['get', 'option'], option ?? -1], ['==', ['get', 'dashed'], true]]);
}

/** Farbe und Strichelung der i-ten Option: 10 Farben, ab der 11. dieselben gestrichelt. */
function optionStyle(i: number): { color: string; dashed: boolean } {
  return { color: OPTION_COLORS[i % OPTION_COLORS.length], dashed: Math.floor(i / OPTION_COLORS.length) % 2 === 1 };
}

/** Farbfeld einer Option in der Liste – gestrichelte Optionen gestreift wie auf der Karte. */
function swatchStyle(i: number): string {
  const { color, dashed } = optionStyle(i);
  return dashed ? `background:repeating-linear-gradient(90deg, ${color} 0 4px, #fff 4px 7px)` : `background:${color}`;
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

// ── Aktionen ─────────────────────────────────────────────────────────────────

/** Führt eine Server-Aktion aus, zeigt Erfolg/Fehler an und lädt den Stand neu. */
async function act(fn: () => Promise<unknown>, success?: string) {
  try {
    await fn();
    message = success ? { text: success } : null;
    // Umbau, Werkstatt, neuer Zuglauf … ändern, was ein Zug fahren darf und was es kostet:
    // zwischengespeicherte Kostenvoranschläge verwerfen (sonst sieht ein umgebauter Zug noch die
    // Antworten für seine alte Zusammenstellung).
    quotes.clear();
  } catch (err) {
    message = { text: (err as Error).message, error: true };
  }
  if (me) await refreshMe().catch(() => {});
  render();
}

async function onLogin(name: string) {
  try {
    const p = await api.login(name);
    api.setPlayer(p.id);
    await refreshMe();
    saved = await api.listRoutes();
    message = null;
    tab = me!.bases.length ? 'fleet' : 'bases';
  } catch (err) {
    message = { text: (err as Error).message, error: true };
  }
  render();
}

function onLogout() {
  api.setPlayer(null);
  me = null;
  saved = [];
  myPresets = null;
  editing = null;
  planner.reset();
  pickingBase = false;
  dispatchFor = null;
  accountOpen = false;
  detailVehicle = null;
  render();
}

async function onCreateBase(node: number, station: string) {
  pickingBase = false;
  await act(() => api.createBase(node), `Basis in ${station} gegründet.`);
}

async function onDispatch(vehicleId: number, routeId: number) {
  dispatchFor = null;
  await act(async () => {
    const run = await api.dispatch(vehicleId, routeId);
    await refreshRuns();
    return run;
  }, 'Zug ist abgefahren.');
}

async function onSave(name: string, asVariant = false) {
  const result = planner.result();
  if (!result) return;
  const edit = planner.editing;
  if (edit && asVariant && name.trim() === edit.name) name = `${name.trim()} (Variante)`;
  try {
    const rec = edit && !asVariant ? await api.replaceRoute(edit.id, name, result) : await api.saveRoute(name, result);
    saved = await api.listRoutes();
    planner.reset();
    shownRoute = rec.id;
    message = { text: `„${rec.name}“ gespeichert.` };
  } catch (err) {
    message = { text: `Speichern fehlgeschlagen: ${(err as Error).message}`, error: true };
  }
  render();
}

async function onDeleteRoute(id: number) {
  const r = saved.find((s) => s.id === id);
  if (!r || !confirm(`Zuglauf „${r.name}“ löschen?`)) return;
  await act(() => api.deleteRoute(id));
  saved = await api.listRoutes();
  if (shownRoute === id) shownRoute = null;
  render();
}

// ── Darstellung: Karte ───────────────────────────────────────────────────────

function render() {
  readDraftForm(); // Eingaben im Umlauf-Formular nicht verlieren, wenn neu gezeichnet wird
  view = planner.started ? planner.view() : null;
  renderMap();
  syncFreightVisibility();
  content.innerHTML = me ? `${headerHTML()}${messageHTML()}${tabHTML()}` : loginHTML();
  if (!me) newsBox.hidden = true;
  renderDialog();
  renderStatus();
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
  if (planner.steps.length === 0) return graph.stopAt(planner.startNode!)!.coord;
  const s = pos === 0 ? planner.steps[0] : planner.steps[pos - 1];
  const c = graph.coords(s);
  return pos === 0 ? c[0] : c[c.length - 1];
}

function renderMap() {
  requestGeometry();
  renderBases();
  highlightOption(null); // Optionen werden neu aufgebaut
  // Gewählter Zuglauf (lila) nur im Reiter Zugläufe und nicht beim Planen eines neuen
  const shown = tab === 'routes' && !planner.started ? saved.find((r) => r.id === shownRoute) : undefined;
  setData('saved', shown && shown.route.steps.length ? [lineFeature(graph.line(shown.route.steps))] : []);
  // Betriebshalte des gezeigten Zuglaufs (beim Bearbeiten die gerade gewählten)
  const ops = shown ? (routeEdit?.id === shown.id ? [...routeEdit.ops] : (shown.route.op_halts ?? [])) : [];
  setData('op-halts', shown && shown.route.steps.length ? ops.map((p) => pointFeature(opHaltCoord(shown.route.steps, p))) : []);

  if (!planner.started || !view) {
    for (const id of ['route', 'candidates', 'zone-halts', 'halts', 'tip']) setData(id, []);
    return;
  }
  setData('route', planner.steps.length ? [lineFeature(graph.line(planner.steps))] : []);
  // id = Index der Option, damit sie sich per Feature-State hervorheben lässt.
  setData(
    'candidates',
    view.lines.map((c, i) => ({
      ...lineFeature(graph.line(c.preview), { option: i, ...optionStyle(i) }),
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

/** Haltepositionen der eigenen Basen markieren (bei Bahnhofsbereichen alle Gleise). */
function renderBases() {
  const features: GeoJSON.Feature[] = [];
  for (const b of me?.bases ?? []) {
    const stop = b.stop_node ? graph.stopAt(b.stop_node) : undefined;
    if (!stop) continue;
    const zone = graph.zoneOf(stop.node);
    const stops = zone
      ? graph.stops.filter((s) => zone.nodes.has(s.node))
      : graph.stops.filter((s) => s.station === stop.station && Math.abs(s.coord[0] - stop.coord[0]) + Math.abs(s.coord[1] - stop.coord[1]) < 0.01);
    for (const s of stops) features.push(pointFeature(s.coord, { base: b.id }));
  }
  setData('base-stops', features);
}

/** Restzeiten im Panel jede Sekunde aktualisieren, ohne alles neu zu zeichnen. */
function updateCountdowns() {
  qa('[data-eta-run]').forEach((el) => {
    const run = live.runs.find((r) => r.id === Number(el.dataset.etaRun));
    el.textContent = run ? duration(live.remainingReal(run)) : 'gleich';
  });
  qa('[data-motion-run]').forEach((el) => {
    const run = live.runs.find((r) => r.id === Number(el.dataset.motionRun));
    if (run) el.innerHTML = motionText(run);
  });
  qa('[data-load-run]').forEach((el) => {
    const run = live.runs.find((r) => r.id === Number(el.dataset.loadRun));
    if (run) el.textContent = loadText(run);
  });
  qa('[data-load-short]').forEach((el) => {
    const run = live.runs.find((r) => r.id === Number(el.dataset.loadShort));
    if (run) el.textContent = shortLoad(run);
  });
  qa('[data-tow-run]').forEach((el) => {
    const run = live.runs.find((r) => r.id === Number(el.dataset.towRun));
    const left = run ? towIn(run) : null;
    el.textContent = left === null ? 'gleich' : duration(left);
  });
  qa('[data-wait-run]').forEach((el) => {
    const run = live.runs.find((r) => r.id === Number(el.dataset.waitRun));
    el.textContent = run ? waitingState(run) : '';
  });
  const moneyEl = statusBar.querySelector<HTMLElement>('[data-money]');
  if (moneyEl && me) moneyEl.textContent = eur(me.player.money);
  const clockEl = statusBar.querySelector<HTMLElement>('[data-clock]');
  if (clockEl) clockEl.textContent = gameClock();
}

const WEEKDAYS = ['Mo', 'Di', 'Mi', 'Do', 'Fr', 'Sa', 'So'];

/** Aktuelle Spielstunde (0–23). */
function gameHour(): number {
  const t = clock.game + ((Date.now() - clock.real) / 1000) * clock.speed;
  return Math.floor((t - Math.floor(t / 86400) * 86400) / 3600);
}

/** Nachts (0–5 Uhr) gibt es nur Grundverkehr. */
const isNight = () => gameHour() < 5;
const NIGHT_HINT = 'Nacht – kaum Fahrgäste (bis etwa 5 Uhr nur Grundverkehr)';

/** Spieluhr: Tag 0 ist ein Montag. */
function gameClock(): string {
  const t = clock.game + ((Date.now() - clock.real) / 1000) * clock.speed;
  const day = Math.floor(t / 86400);
  const sec = t - day * 86400;
  const hh = String(Math.floor(sec / 3600)).padStart(2, '0');
  const mm = String(Math.floor((sec % 3600) / 60)).padStart(2, '0');
  return `${WEEKDAYS[((day % 7) + 7) % 7]} ${hh}:${mm}${isNight() ? ' 🌙' : ''}`;
}

/** Güterwagen eines Zuges insgesamt. */
const cargoTotal = (run: api.Run) => Object.values(run.cargo_capacity ?? {}).reduce((s, n) => s + n, 0);

/** Kurz: „12/96“ Fahrgäste bzw. „7/10 Wg“ beladene Güterwagen. */
function shortLoad(run: api.Run): string {
  if (run.capacity > 0 || !cargoTotal(run)) return `${Math.round(run.on_board)}/${run.capacity}`;
  return `${run.wagons}/${cargoTotal(run)} Wg`;
}

function loadText(run: api.Run): string {
  const parts: string[] = [];
  if (run.capacity > 0) parts.push(`${Math.round(run.on_board)}/${run.capacity} Fahrgäste an Bord`);
  if (cargoTotal(run)) parts.push(`${run.wagons}/${cargoTotal(run)} Güterwagen beladen`);
  parts.push(`bisher ${eur(run.revenue)} eingenommen (Gebühr ${eur(run.fee)})`);
  return parts.join(' · ');
}

// ── Darstellung: Panel ───────────────────────────────────────────────────────

function loginHTML(): string {
  return `
    ${messageHTML()}
    <p>Willkommen! Wähle einen Spielernamen. (Vorerst ohne Passwort.)</p>
    <form id="login" class="row">
      <input name="name" placeholder="Spielername" required maxlength="40">
      <button type="submit">Los</button>
    </form>`;
}

// ── Statusleiste oben rechts: Konto, Kontostand, Spielzeit, Störungen ─────────
// Eigenes Fenster neben den Zoom-Knöpfen, damit es bei langen Listen im Panel nicht wegscrollt.
let knownBroken: Set<number> | null = null; // eigene Fahrten mit Störung (für den Warnton)

/** Eigene liegengebliebene Fahrten. */
function ownBroken(): api.Run[] {
  return me ? live.runs.filter((r) => r.broken_since && r.player_id === me!.player.id) : [];
}

function renderStatus() {
  if (!me) {
    statusBar.hidden = true;
    statusBar.innerHTML = '';
    return;
  }
  const p = me.player;
  const broken = ownBroken();
  const tip = broken
    .map((r) => {
      const pos = live.positions().find((x) => x.run.id === r.id);
      const near = pos ? (r.halt_names[pos.nextHalt] ?? r.end_name) : r.end_name;
      const left = towIn(r);
      return `${r.vehicle_name}: Störung vor ${near} (${r.route_name})${left !== null ? ` – abgeschleppt in ${duration(left)}` : ''}`;
    })
    .join('\n');
  statusBar.hidden = false;
  statusBar.innerHTML = `${broken.length ? `<button class="alert" data-status-alert title="${esc(tip)}\nKlicken: hinfahren und entstören">⚠ ${broken.length}</button>` : ''}
    ${satChipHTML()}
    <span class="muted" title="Spielzeit (läuft ${clock.speed}× so schnell). 🌙 = ${NIGHT_HINT}">🕐 <span data-clock>${gameClock()}</span></span>
    <button class="link" data-status-money title="Finanzen"><b data-money class="${p.money < 0 ? 'neg' : ''}">${eur(p.money)}</b></button>
    <button class="link account-link" data-status-account title="Nutzerkonto"><b>${esc(p.name)}</b></button>
    <button class="link muted" data-status-logout>abmelden</button>`;
  statusBar.querySelector('[data-status-money]')?.addEventListener('click', () => {
    accountOpen = false;
    tab = 'account';
    render();
  });
  statusBar.querySelector('[data-status-account]')?.addEventListener('click', () => openAccount(!accountOpen));
  statusBar.querySelector('[data-status-sat]')?.addEventListener('click', () => {
    accountOpen = false;
    detailVehicle = null;
    tab = 'stats';
    statsDialogOpen = true;
    render();
  });
  statusBar.querySelector('[data-status-logout]')?.addEventListener('click', () => onLogout());
  statusBar.querySelector('[data-status-alert]')?.addEventListener('click', () => goToBreakdown());
}

/** Zur (ersten) Störung: Karte hin, Zugfenster mit „Entstören“ öffnen. */
function goToBreakdown() {
  const r = ownBroken()[0];
  if (!r) return;
  const pos = live.positions().find((x) => x.run.id === r.id);
  if (pos) map.flyTo({ center: pos.coord, zoom: Math.max(map.getZoom(), 15) });
  openDetail(r.vehicle_id);
}

/** Neue Störung bei den eigenen Zügen? Dann Warnton (nicht beim ersten Laden). */
function checkNewBreakdowns() {
  const now = new Set(ownBroken().map((r) => r.id));
  if (knownBroken && [...now].some((id) => !knownBroken!.has(id))) beep();
  knownBroken = now;
}

let audio: AudioContext | null = null;
/** Kurzer Zweiklang als Warnton (Browser spielen Ton erst nach einer Nutzeraktion ab). */
function beep() {
  try {
    audio ??= new AudioContext();
    const t0 = audio.currentTime;
    for (const [i, f] of [880, 660].entries()) {
      const osc = audio.createOscillator();
      const gain = audio.createGain();
      osc.frequency.value = f;
      osc.type = 'sine';
      gain.gain.setValueAtTime(0.0001, t0 + i * 0.18);
      gain.gain.exponentialRampToValueAtTime(0.25, t0 + i * 0.18 + 0.02);
      gain.gain.exponentialRampToValueAtTime(0.0001, t0 + i * 0.18 + 0.16);
      osc.connect(gain).connect(audio.destination);
      osc.start(t0 + i * 0.18);
      osc.stop(t0 + i * 0.18 + 0.17);
    }
  } catch {
    /* kein Ton möglich */
  }
}

function headerHTML(): string {
  return `<nav class="tabs">
      ${(['fleet', 'bases', 'routes', 'takt', 'stats', 'account'] as Tab[])
        .map(
          (t) =>
            `<button data-tab="${t}" class="${tab === t ? 'active' : ''}">${{ fleet: 'Züge', bases: 'Basen', routes: 'Zugläufe', takt: 'Takt', stats: 'Statistik', account: 'Finanzen' }[t]}</button>`,
        )
        .join('')}
    </nav>`;
}

const LEDGER_KIND: Record<string, string> = {
  base: 'Basis', slot: 'Stellplatz', vehicle: 'Kauf', rebuild: 'Umbau', sale: 'Verkauf', fee: 'Trassengebühr', reservation: 'Takttrasse',
  fares: 'Fahrgeld', freight: 'Fracht', dev: 'Entwicklung', start: 'Start', repair: 'Werkstatt', unlock: 'Freischaltung', event: 'Ereignis',
};

function accountHTML(): string {
  if (!ledger) {
    void api.loadLedger().then((l) => {
      ledger = l;
      if (tab === 'account') render();
    });
    return '<p class="muted">Lade Kontoauszug …</p>';
  }
  const rows = ledger
    .map(
      (e) => `<tr><td class="muted">${new Date(e.at).toLocaleString('de-DE', { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' })}</td>
        <td>${esc(e.text)}<br><span class="muted">${esc(LEDGER_KIND[e.kind] ?? e.kind)}</span></td>
        <td class="amount ${e.amount < 0 ? 'neg' : 'pos'}">${eur(e.amount)}</td></tr>`,
    )
    .join('');
  return `
    <p>Kontostand: <b>${eur(me!.player.money)}</b></p>
    <p class="muted">Einnahmen kommen Halt für Halt: Wer aussteigt, zahlt – je Fahrgast ein Grundpreis plus Kilometer Luftlinie.
      Vor jeder Fahrt wird die Trassengebühr fällig.</p>
    ${infraSectionHTML()}
    <h2>Kontoauszug</h2>
    ${ledger.length ? `<table class="ledger">${rows}</table>` : '<p class="muted">Noch keine Buchungen.</p>'}
    <button data-ledger-reload>Aktualisieren</button>
    ${unlocksHTML()}`;
}

/** Ist die Freischaltung vorhanden? (leer = braucht keine) */
const unlocked = (id?: string) => !id || !!me?.progress.unlocked.includes(id);
const presetUnlocked = (p: { units: string[] }) => p.units.every((id) => unlocked(catalog.get(id)?.unlock));

function unlocksHTML(): string {
  if (!unlocks) {
    void api.loadUnlocks().then((u) => {
      unlocks = u;
      if (tab === 'account') render();
    });
    return '';
  }
  const rows = unlocks.unlocks
    .map((u) => {
      let action: string;
      if (u.has) action = '<span class="ok">✓ freigeschaltet</span>';
      else if (u.passengers)
        action = `<span class="muted">ab ${num(u.passengers)} Fahrgästen – noch ${num(Math.max(0, u.passengers - unlocks!.passengers))}</span>`;
      else if (u.can_buy)
        action = `<button data-unlock="${u.id}" ${(u.price ?? 0) > me!.player.money ? 'disabled' : ''}>Freischalten für ${eur(u.price ?? 0)}</button>`;
      else action = `<span class="muted">${esc(u.reason ?? '')} (${eur(u.price ?? 0)})</span>`;
      return `<li class="vehicle"><b>${esc(u.name)}</b><br><span class="muted">${esc(u.description)}</span><div>${action}</div></li>`;
    })
    .join('');
  return `<h2>Freischaltungen</h2>
    <p>Bisher beförderte Fahrgäste: <b>${num(unlocks.passengers)}</b></p>
    <ul class="vehicles">${rows}</ul>`;
}

/** Spieluhrzeit „Mo 07:30“ aus Spielsekunden. */
function clockAt(t: number): string {
  const day = Math.floor(t / 86400);
  const sec = t - day * 86400;
  return `${WEEKDAYS[((day % 7) + 7) % 7]} ${String(Math.floor(sec / 3600)).padStart(2, '0')}:${String(Math.floor((sec % 3600) / 60)).padStart(2, '0')}`;
}

function taktHTML(): string {
  const m = me!;
  if (!unlocked('schedule')) {
    const need = 1000;
    return `<p><b>Takt</b> – Umläufe mit festen Abfahrten, die der Betrieb selbst losschickt.</p>
      <p>Freigespielt ab <b>${num(need)} beförderten Fahrgästen</b>. Bisher: ${num(m.progress.passengers)}.</p>
      <p class="muted">Bis dahin schickst du deine Züge von Hand los.</p>`;
  }
  if (!schedules) {
    void api.loadSchedules().then((s) => {
      schedules = s;
      if (tab === 'takt') render();
    });
    return '<p class="muted">Lade Umläufe …</p>';
  }
  // Weitere Umläufe: der erste ab 1.000 Fahrgästen, jeder weitere 10.000 mehr
  const limit = scheduleLimit(m.progress.passengers);
  const atLimit = schedules.length >= limit;
  const rows = schedules
    .map((s) => {
      const last = s.log[0];
      const badge = !s.active
        ? '<span class="badge">angehalten</span>'
        : last && !last.ok
          ? '<span class="badge warn" title="letzte Meldung im Protokoll">⚠</span>'
          : '';
      const status = s.active
        ? `alle ${s.interval_min} min${operatingText(s.hour_from, s.hour_to, s.days)} · nächste ${s.next >= 0 ? clockAt(s.next) : '–'}`
        : `alle ${s.interval_min} min`;
      return `<li class="vehicle-row ${schedView === s.id ? 'active' : ''}" data-sched-open="${s.id}">
          <div class="vr-main"><b>${esc(s.name)}</b><span class="vr-status muted">${status}</span></div>
          <div class="vr-badges"><span class="badge">${s.vehicles.length} ${s.vehicles.length === 1 ? 'Zug' : 'Züge'}</span>${badge}</div>
        </li>`;
    })
    .join('');
  return `
    <p class="muted">Ein <b>Umlauf</b> ist eine Folge von Zugläufen, die zum Start zurückführt. Der erste Zuglauf fährt im
      festen Takt (Spielzeit), danach fährt der Zug die übrigen gleich weiter. Umlauf anklicken für Details.</p>
    ${schedules.length ? `<ul class="vehicle-list">${rows}</ul>` : '<p class="muted">Noch kein Umlauf.</p>'}
    <div class="row"><button data-sched-new ${atLimit ? 'disabled' : ''}>+ Neuer Umlauf</button></div>
    <p class="${atLimit ? 'warn' : 'muted'}">Umläufe: ${schedules.length} von ${limit}.
      ${atLimit ? `Ein ${schedules.length + 1}. Umlauf ab ${num(scheduleThreshold(schedules.length + 1))} beförderten Fahrgästen (bisher ${num(m.progress.passengers)}).` : ''}</p>`;
}

/** Seitenfenster im Reiter Takt: Details eines Umlaufs oder das Formular (neu bzw. bearbeiten). */
function scheduleDialogHTML(): string {
  const m = me!;
  const s = typeof schedView === 'number' ? schedules?.find((x) => x.id === schedView) : undefined;
  const close = '<button class="icon" data-dialog-close title="Schließen">✕</button>';
  if (schedView === 'new' || (s && schedEditing)) {
    return `<div class="dialog-head"><div><b>${s ? `„${esc(s.name)}“ bearbeiten` : 'Neuer Umlauf'}</b></div>${close}</div>
      ${scheduleFormHTML(s)}`;
  }
  if (!s) return `<div class="dialog-head"><div><b>Umlauf</b></div>${close}</div><p class="muted">Nicht gefunden.</p>`;
  const routeName = (id: number) => saved.find((r) => r.id === id)?.name ?? `Zuglauf ${id}`;
  const trains = s.vehicles
    .map((sv) => {
      const v = m.vehicles.find((x) => x.id === sv.vehicle_id);
      if (!v) return `<li>Zug ${sv.vehicle_id}</li>`;
      const run = live.runs.find((r) => r.vehicle_id === v.id);
      const where = run ? `unterwegs nach ${esc(run.end_name)}` : `steht in ${esc(v.location_name ?? '?')}`;
      const next = routeName(s.routes[sv.next_index] ?? s.routes[0]);
      return `<li><b>${esc(v.name)}</b><br><span class="muted">${where} · als Nächstes „${esc(next)}“</span></li>`;
    })
    .join('');
  return `<div class="dialog-head"><div><b>${esc(s.name)}</b><br>
      <span class="muted">alle ${s.interval_min} min ab Minute ${s.offset_min}${operatingText(s.hour_from, s.hour_to, s.days)}</span></div>${close}</div>
    <div>${s.active ? `nächste Abfahrt <b>${s.next >= 0 ? clockAt(s.next) : '–'}</b>` : '<span class="warn">angehalten</span>'}</div>
    <div class="row">
      ${unlocked('timetable') ? `<button data-sched-graph="${s.id}" title="Zeit-Weg-Diagramm: alle Züge auf der Strecke, planmäßige Wartezeiten">Bildfahrplan</button>` : ''}
      <button data-sched-edit="${s.id}">Bearbeiten</button>
      <button data-sched-toggle="${s.id}:${s.active ? 0 : 1}">${s.active ? 'Anhalten' : 'Fortsetzen'}</button>
      <button class="danger" data-sched-delete="${s.id}">Löschen</button>
    </div>
    <h2>Zugläufe</h2>
    <ol class="draft">${s.routes.map((id) => `<li>${esc(routeName(id))}</li>`).join('')}</ol>
    <p class="muted">… und dann wieder von vorn.</p>
    <h2>Züge</h2>
    <ul class="sched-trains">${trains}</ul>
    <h2>Protokoll</h2>
    ${s.log.length ? `<div class="schedule-log">${s.log.map((l) => `<div class="${l.ok ? '' : 'warn'}">${esc(l.text)}</div>`).join('')}</div>` : '<p class="muted">Noch keine Abfahrten.</p>'}`;
}

/** Formular für einen neuen bzw. zu ändernden Umlauf (Entwurf in draft/draftRoutes). */
function scheduleFormHTML(s?: api.Schedule): string {
  const m = me!;
  const routeName = (id: number) => saved.find((r) => r.id === id)?.name ?? `Zuglauf ${id}`;
  const usable = saved.filter((r) => r.status === 'ok');
  // Ab dem zweiten Zuglauf nur die, die dort beginnen, wo der vorige endet. Wer zum Start des
  // Umlaufs zurückführt, steht vorn und ist markiert.
  const first = saved.find((r) => r.id === draftRoutes[0]);
  const prev = saved.find((r) => r.id === draftRoutes[draftRoutes.length - 1]);
  const closes = (r: api.SavedRoute) => !!first && r.end_place === first.start_place;
  const choices = prev
    ? usable.filter((r) => r.start_place === prev.end_place).sort((a, b) => Number(closes(b)) - Number(closes(a)))
    : usable;
  const routeSelect = choices.length
    ? `<select data-draft-route>${choices.map((r) => `<option value="${r.id}">${closes(r) ? '↩ ' : ''}${esc(r.name)}</option>`).join('')}</select>
        <button type="button" data-draft-add>Zuglauf anhängen</button>`
    : `<span class="muted">Kein gespeicherter Zuglauf beginnt in ${esc(prev?.halts.at(-1)?.name ?? '?')} – plane im Reiter Zugläufe einen von dort.</span>`;
  // wählbar: freie Züge und – beim Bearbeiten – die des Umlaufs selbst
  const own = new Set(s?.vehicles.map((v) => v.vehicle_id) ?? []);
  const free = m.vehicles.filter((v) => !v.schedule || own.has(v.id));
  const isEdit = !!s;
  const atLimit = (schedules?.length ?? 0) >= scheduleLimit(m.progress.passengers);
  const draftList = draftRoutes.length
    ? `<ol class="draft">${draftRoutes.map((id, i) => `<li>${esc(routeName(id))} <button class="icon" data-draft-remove="${i}" title="entfernen">✕</button></li>`).join('')}</ol>`
    : '<p class="muted">Noch kein Zuglauf gewählt.</p>';
  return `
    <p class="muted">${isEdit ? 'Änderungen gelten ab der nächsten Taktabfahrt. Züge mitten im Umlauf fahren mit dem Zuglauf weiter, der an ihrem Standort beginnt.' : 'Zugläufe in Fahrtreihenfolge anhängen, bis der Umlauf wieder am Start ankommt (z. B. Hin- und Rückfahrt). Mehrere Züge fahren reihum; Gebühren werden bei jeder Abfahrt bezahlt.'}</p>
    <form id="schedule">
      <input name="name" placeholder="Name, z. B. Linie 1" required value="${esc(draft.name)}">
      <div class="row">
        ${routeSelect}
      </div>
      ${draftList}
      ${prev ? '<p class="muted">Zur Auswahl stehen nur Zugläufe, die dort beginnen, wo der letzte endet; ↩ führt zurück zum Start des Umlaufs.</p>' : ''}
      <div class="row">
        <label>Takt <input name="interval" type="number" min="10" max="1440" value="${draft.interval}" style="width:5em"> min</label>
        <label>erste Abfahrt Minute <input name="offset" type="number" min="0" value="${draft.offset}" style="width:4em"></label>
      </div>
      <p class="muted">Eisenbahn 60–1440 min, Straßenbahn 10–480 min (Spielzeit).</p>
      ${operatingFormHTML()}
      <div data-cycle-hint></div>
      <div class="sched-vehicles">${free.length ? free.map((v) => `<label class="check inline-row"><input type="checkbox" name="vehicle" value="${v.id}" ${draft.vehicles.includes(v.id) ? 'checked' : ''}> ${esc(v.name)} <span class="muted">${esc(v.location_name ?? 'unterwegs')}</span></label>`).join('') : '<span class="muted">Kein freier Zug.</span>'}</div>
      <div class="row">
        <button type="submit" ${draftRoutes.length && (isEdit || !atLimit) ? '' : 'disabled'}>${isEdit ? 'Änderungen speichern' : 'Umlauf anlegen'}</button>
        <button type="button" data-sched-cancel>Abbrechen</button>
      </div>
    </form>`;
}

function tabHTML(): string {
  switch (tab) {
    case 'fleet':
      return fleetHTML();
    case 'bases':
      return basesHTML();
    case 'routes':
      return planner.started ? planningHTML() : routesHTML();
    case 'takt':
      return taktHTML();
    case 'stats':
      return statsPanelHTML();
    case 'account':
      return accountHTML();
  }
}

/** Kann dieser Zug den Zuglauf fahren? (Gleisart; Spurweite, Fahrdraht und Wenden prüft der Server.) */
function compatible(v: Vehicle, r: SavedRoute): boolean {
  const kinds = v.composition.map((id) => catalog.get(id));
  return r.route.steps.every((s) => kinds.every((u) => u?.railways.includes(graph.path(s.path).railway)));
}

const unitURL = (image: string) => `${import.meta.env.BASE_URL}units/${image}.svg`;

/**
 * Zug als Bildleiste (Draufsichten, maßstäblich) – wie auf der Karte: Die Spitze (erstes Fahrzeug) ist
 * rechts, jedes Bild zeigt mit seiner rechten Seite in Fahrtrichtung. Steuerwagen und Tender in der
 * hinteren Zughälfte sind gespiegelt (Führerstand außen). Vorher lag die Spitze links, und bei
 * Triebzügen zeigten die Führerstände nach innen.
 */
function stripHTML(ids: string[], editable = false, scale = 3): string {
  const units = ids.map((id) => catalog.get(id));
  const parts: string[] = [];
  for (let i = units.length - 1; i >= 0; i--) {
    const u = units[i];
    if (!u) continue;
    // Teile eines Gelenkwagens ohne Abstand: Links steht jetzt das nachfolgende Teil
    const next = units[i + 1];
    const joined = next && (next.part === 'mitte' || next.part === 'ende') ? 'margin-right:-2px;' : '';
    const flip = !u.part && directional(u) && i > 0 && i >= units.length / 2 ? 'transform:scaleX(-1);' : '';
    const img = `<img src="${unitURL(u.image)}" alt="" title="${esc(u.name)}" style="${editable ? '' : joined}${flip}width:${(u.length_m * scale).toFixed(0)}px">`;
    if (!editable) {
      parts.push(img);
      continue;
    }
    parts.push(`<span class="unit" style="${joined}">${img}<span class="unit-tools">
          <button class="icon" data-unit-move="${i}:1" title="nach hinten">◀</button>
          <button class="icon" data-unit-move="${i}:-1" title="nach vorne">▶</button>
          <button class="icon" data-unit-remove="${i}" title="abhängen">✕</button></span></span>`);
  }
  return `<div class="strip" title="Fahrtrichtung →">${parts.join('')}</div>`;
}

/** Kennzahlen eines Zuges – im Editor aus dem Katalog gerechnet, sonst vom Server. */
function specHTML(ids: string[]): string {
  const us = ids.map((id) => catalog.get(id)).filter((u): u is UnitType => !!u);
  if (!us.length) return '';
  const length = us.reduce((s, u) => s + u.length_m, 0);
  const vmax = Math.min(...us.map((u) => u.vmax_kmh));
  const seats = us.reduce((s, u) => s + (u.seats ?? 0), 0);
  const standing = us.reduce((s, u) => s + (u.standing ?? 0), 0);
  const price = us.reduce((s, u) => s + u.price, 0);
  const power = us.reduce((s, u) => s + (u.power_kw ?? 0), 0);
  const mass = us.reduce((s, u) => s + u.mass_t, 0);
  const powered = us.filter((u) => u.kind === 'loco' || u.kind === 'mu');
  const electric = powered.length > 0 && powered.every((u) => u.traction === 'electric');
  const battery = powered.length > 0 && powered.every((u) => u.traction === 'electric' || u.traction === 'battery') && !electric;
  const range = Math.min(...powered.filter((u) => u.traction === 'battery').map((u) => u.battery_km ?? 0));
  const d = trainDir(us);
  const facts = [
    `${length.toFixed(0)} m`,
    `${vmax} km/h`,
    `${(power / mass).toFixed(1)} kW/t`,
    seats ? `${seats} Sitz-${standing ? ` + ${standing} Steh` : ''}plätze` : '',
    cargoFacts(us),
    `Neupreis ${eur(price * 100)}`,
    electric ? 'braucht Fahrdraht' : '',
    battery ? `Akku: höchstens ${range} km am Stück ohne Fahrdraht` : '',
    powered.some((u) => u.traction === 'dual') ? 'Zweikraft: fährt auch ohne Fahrdraht' : '',
    powered.length && powered.every((u) => u.systems?.includes(';')) ? 'Zweisystem: Straßenbahn- und Bahnstrom' : '',
    powered.length ? '' : '⚠ ohne Antrieb',
  ].filter(Boolean);
  const hint =
    d.key === 'both'
      ? 'Führerstand an beiden Zugenden – wendet überall, wo das Gleis es erlaubt'
      : us[0].mode === 'tram'
        ? 'Kein Führerstand am Zugende – wendet nur in Wendeschleifen (oder hinten einen Zweirichtungswagen anhängen)'
        : 'Ohne Führerstand am Zugende: wenden durch Umsetzen der Lok (nur im Bahnhofsbereich) oder geschoben als Rangierfahrt – höchstens 25 km/h und 3 km, nur auf Nebengleisen und in Bahnhöfen (z. B. in ein Anschlussgleis)';
  return `<div class="spec">${dirBadge(d.key, d.label, hint)} ${powerBadge(us)} <span class="muted">${facts.join(' · ')}</span></div>`;
}

/** Zugliste: eine kompakte Zeile je Zug (feste Höhe, Werte ändern sich nur im Text).
 *  Ein Klick öffnet die Detailansicht im eigenen Fenster. */
function fleetHTML(): string {
  const m = me!;
  if (!m.vehicles.length) {
    return `<p>Du hast noch keine Züge.</p>
      <p class="muted">${m.bases.length ? 'Kaufe im Reiter <b>Basen</b> einen Zug.' : 'Gründe im Reiter <b>Basen</b> deine erste Basis.'}</p>`;
  }
  const rows = m.vehicles
    .map((v) => {
      const run = live.runs.find((r) => r.vehicle_id === v.id);
      const inRepair = !!v.repair_until && Date.parse(v.repair_until) > Date.now();
      let status: string;
      let badge = '';
      if (run) {
        status = `→ ${esc(run.end_name)} · <span data-eta-run="${run.id}">${duration(live.remainingReal(run))}</span>`;
        badge = run.broken_since
          ? '<span class="badge bad">⚠ Störung</span>'
          : `<span class="badge" data-load-short="${run.id}">${shortLoad(run)}</span>`;
      } else if (!v.place) {
        status = 'unterwegs';
      } else {
        status = `${esc(v.location_name ?? '?')} · ${conditionHTML(v.condition)}`;
        if (v.broken) badge = '<span class="badge bad">defekt</span>';
        else if (inRepair) badge = '<span class="badge warn">Werkstatt</span>';
      }
      const sched = v.schedule ? `<span class="badge">⟳ ${esc(v.schedule)}</span>` : '';
      return `<li class="vehicle-row ${detailVehicle === v.id ? 'active' : ''}" data-open="${v.id}">
          <div class="vr-main"><b>${esc(v.name)}</b><span class="vr-status muted">${status}</span></div>
          <div class="vr-badges">${sched}${badge}</div>
        </li>`;
    })
    .join('');
  return `<p class="muted">Zug anklicken für Details und Aktionen.</p><ul class="vehicle-list">${rows}</ul>`;
}

/** Fahrender Zug: aktuelle Geschwindigkeit und nächster Halt (mit Ankunft bzw. Abfahrt). */
function motionText(run: api.Run): string {
  const m = live.motion(run.id);
  if (!m) return '';
  const speed = `<b>${Math.round(m.kmh)} km/h</b>`;
  const name = m.halt >= 0 ? run.halt_names[m.halt] : undefined;
  if (!name) return speed;
  if (m.stopped) return `${speed} · hält in <b>${esc(name)}</b>, Abfahrt in ${duration(m.inReal)}`;
  return `${speed} · nächster Halt <b>${esc(name)}</b> in ${duration(m.inReal)}`;
}

/** Detailansicht eines Zuges (im eigenen Fenster). */
function vehicleDetailHTML(v: Vehicle): string {
  const run = live.runs.find((r) => r.vehicle_id === v.id);
  const head = `<div class="dialog-head"><div><b>${esc(v.name)}</b><br><span class="muted">${esc(v.spec?.summary ?? '')}</span></div>
      <button class="icon" data-dialog-close title="Schließen">✕</button></div>`;
  if (!v.place) {
    return `${head}${stripHTML(v.composition)}
      <div>${run ? `unterwegs nach <b>${esc(run.end_name)}</b>, Ankunft in <span data-eta-run="${run.id}">${duration(live.remainingReal(run))}</span>
        <br><span data-motion-run="${run.id}">${motionText(run)}</span>
        ${breakdownHTML(run)}
        <br><span class="warn" data-wait-run="${run.id}">${esc(waitingState(run))}</span>
        <br><span class="muted" data-load-run="${run.id}">${loadText(run)}</span><br>
        <button class="link" data-follow="${run.id}">${followRun === run.id ? 'Verfolgung beenden' : `${CAMERA} verfolgen`}</button>
        <div data-load-detail="${run.id}" class="muted">Lade Fahrgäste …</div>` : '<span class="muted">unterwegs</span>'}</div>
      ${v.schedule ? `<p class="muted">fährt im Umlauf <b>${esc(v.schedule)}</b> (Reiter Takt)</p>` : ''}`;
  }
  if (editing?.vehicleId === v.id) return `${head}${editorHTML(v)}`;
  const inRepair = !!v.repair_until && Date.parse(v.repair_until) > Date.now();
  const repairBtn =
    v.at_base && !inRepair && (v.broken || v.condition < 0.995)
      ? `<button data-repair="${v.id}" ${v.repair_price > me!.player.money ? 'disabled' : ''}>${v.broken ? 'Reparieren' : 'Warten'} (${eur(v.repair_price)}, ${Math.round(v.repair_minutes)} min)</button>`
      : '';
  const baseTools = v.at_base
    ? `<button data-edit="${v.id}">Umbauen</button><button data-sell="${v.id}">Verkaufen</button>${repairBtn}`
    : '';
  const state = v.broken
    ? `<div class="error">⚠ defekt – ${v.at_base ? 'hier reparieren lassen' : 'muss an seiner Basis repariert werden'}</div>`
    : inRepair
      ? `<div class="warn">in der Werkstatt bis ${new Date(v.repair_until!).toLocaleTimeString('de-DE', { hour: '2-digit', minute: '2-digit' })}</div>`
      : '';
  const canGo = !v.broken && !inRepair && !v.schedule;
  return `${head}${stripHTML(v.composition)}${specHTML(v.composition)}
      <div>steht in <b>${esc(v.location_name ?? '?')}</b>${v.at_base ? ' <span class="muted">(Basis)</span>' : ''}
        · ${conditionHTML(v.condition)}</div>
      ${state}
      ${v.schedule ? `<div class="muted">fährt im Umlauf <b>${esc(v.schedule)}</b> (Reiter Takt)</div>` : ''}
      <div class="row">
        ${canGo ? `<button data-dispatch="${v.id}">${dispatchFor === v.id ? 'Abbrechen' : 'Losschicken'}</button>` : ''}
        ${baseTools}
      </div>
      ${dispatchFor === v.id && canGo ? dispatchHTML(v) : ''}`;
}


/** Zugbildung an der Basis: Fahrzeuge an-/abhängen und umsortieren. Vorne = links. */
function editorHTML(v: Vehicle): string {
  const ids = editing!.units;
  const mode = v.spec?.mode ?? catalog.get(ids[0])?.mode;
  const check = trainCheck(ids);
  return `
    <p class="muted">Zug umbauen – vorne ist links. Fahrzeuge mit ◀ ▶ verschieben, mit ✕ abhängen.</p>
    ${stripHTML(ids, true)}
    ${specHTML(ids)}
    ${check === 'loading' ? '' : check ? `<p class="error">${esc(check)}</p>` : ''}
    ${rebuildCostHTML(v.composition, ids)}
    <div class="row">
      <button data-edit-save="${v.id}">Speichern</button>
      <button data-edit-cancel>Abbrechen</button>
    </div>
    <h2>Fahrzeuge anhängen</h2>
    ${catalogHTML(mode, v.gauge)}
    <h2>Schnellauswahl</h2>
    ${savePresetHTML(check === null)}`;
}

/** Eigene Schnellauswahl laden (einmal, danach aus dem Zwischenspeicher). */
function ensureMyPresets(): api.PlayerPreset[] {
  if (myPresets === null && me) {
    myPresets = [];
    void api
      .loadMyPresets()
      .then((list) => (myPresets = list))
      .catch(() => (myPresets = []))
      .then(() => render());
  }
  return myPresets ?? [];
}

/** Prüft eine Zusammenstellung beim Server (Kupplung, Länge, Antrieb). null = in Ordnung. */
function trainCheck(ids: string[]): string | null | 'loading' {
  if (!ids.length) return 'Noch kein Fahrzeug gewählt.';
  const key = ids.join(',');
  const cached = trainChecks.get(key);
  if (cached !== undefined) return cached;
  trainChecks.set(key, 'loading');
  void api
    .checkTrain(ids)
    .then((r) => trainChecks.set(key, r.error ?? null))
    .catch(() => trainChecks.set(key, null)) // im Zweifel entscheidet der Server beim Kauf
    .then(() => render());
  return 'loading';
}

// ── Fahrzeugkatalog im Editor: filterbare Liste statt Dropdown ─────────────────
// Filter bleiben beim Neuzeichnen erhalten (und gelten für Umbau und Kauf gleichermaßen).
const catFilter = { q: '', dir: '', maker: '', onlyOpen: false };
const MAKERS = ['Gotha', 'Tatra', 'Stadler', 'Alstom', 'Bombardier', 'Siemens', 'Hitachi', 'Talgo', 'ÖBB'];
const makerOf = (name: string) => MAKERS.find((m) => name.startsWith(m)) ?? MAKERS.find((m) => name.includes(m)) ?? 'Sonstige';

/** Fahrtrichtung einer Einheit: both = Zweirichtung, one = Einrichtung, part = ohne Führerstand. */
function unitDir(u: UnitType): { key: 'both' | 'one' | 'part'; label: string; title: string } {
  if (u.kind === 'car') {
    return { key: 'part', label: u.mode === 'tram' ? 'Beiwagen' : 'Wagen', title: 'ohne Führerstand und Antrieb' };
  }
  if (u.part === 'kopf') return { key: 'part', label: 'Kopfteil', title: 'vorderes Teil eines Gelenkfahrzeugs, mit Führerstand – dahinter Mittelteile und ein Endteil' };
  if (u.part === 'mitte') return { key: 'part', label: 'Mittelteil', title: 'zwischen Kopf- und Endteil' };
  if (u.part === 'ende') {
    return u.cab_ends
      ? { key: 'one', label: 'Endteil → Einrichtung', title: 'ohne Führerstand: mehr Sitzplätze, günstiger – das Fahrzeug wendet nur in Wendeschleifen' }
      : { key: 'both', label: 'Endteil ↔ Zweirichtung', title: 'mit Führerstand: wendet überall, kostet aber Sitzplätze und mehr Geld' };
  }
  if (u.kind === 'control') return { key: 'both', label: 'Steuerwagen', title: 'Führerstand für den Wendezug' };
  if (u.kind === 'loco') return { key: 'both', label: 'Lok', title: 'Führerstände an beiden Enden' };
  if (u.cab_ends === 'none') return { key: 'part', label: 'Teil ohne Führerstand', title: 'z. B. hintere Hälfte eines Gelenkwagens' };
  if (u.cab_ends === 'front') return { key: 'one', label: '→ Einrichtung', title: 'nur vorn ein Führerstand – wendet allein nur in Wendeschleifen' };
  return { key: 'both', label: '↔ Zweirichtung', title: 'Führerstände an beiden Enden – wendet überall, wo das Gleis es erlaubt' };
}

/** Fahrtrichtung eines ganzen Zuges. */
function trainDir(us: UnitType[]): { key: 'both' | 'one'; label: string } {
  const cab = us.length > 0 && us[0].kind !== 'car' && us[0].cab_ends !== 'none' && us[us.length - 1].kind !== 'car' && !us[us.length - 1].cab_ends;
  if (us[0]?.mode === 'tram') return cab ? { key: 'both', label: '↔ wendefähig' } : { key: 'one', label: '→ nur Wendeschleifen' };
  return cab ? { key: 'both', label: '↔ Wendezug' } : { key: 'one', label: '→ Lok setzt um oder schiebt' };
}

const dirBadge = (key: string, label: string, title = '') =>
  `<span class="badge dir-${key}" ${title ? `title="${esc(title)}"` : ''}>${esc(label)}</span>`;

/**
 * Kleines Symbol: braucht der Zug (bzw. das Fahrzeug) Fahrdraht? ⚡ = nur unter Fahrdraht, 🔋 = Akku
 * (begrenzt ohne Fahrdraht), ⚡⛽ = Zweikraft, ⛽ = Diesel, ♨ = Dampf. Wagen ohne Antrieb: nichts.
 * Regel wie game.Train.OffWireKm: ein Diesel-/Dampf-/Zweikraftantrieb genügt für Strecken ohne Fahrdraht.
 */
function powerBadge(us: UnitType[]): string {
  const p = powerInfo(us);
  return p ? `<span class="badge power" title="${esc(p.title)}">${p.icon}</span>` : '';
}

function powerInfo(us: UnitType[]): { icon: string; title: string } | null {
  const powered = us.filter((u) => u.kind === 'loco' || u.kind === 'mu');
  if (!powered.length) return null;
  const tr = new Set(powered.map((u) => u.traction ?? ''));
  const two = powered.every((u) => u.systems?.includes(';')) ? ' (Zweisystem: Straßenbahn- und Bahnstrom)' : '';
  let icon: string, title: string;
  if (tr.has('dual')) [icon, title] = ['⚡⛽', 'Zweikraft: unter Fahrdraht elektrisch, sonst Diesel – fährt überall'];
  else if (tr.has('diesel') && tr.size === 1) [icon, title] = ['⛽', 'Diesel – braucht keinen Fahrdraht'];
  else if (tr.has('steam') && tr.size === 1) [icon, title] = ['♨', 'Dampf – braucht keinen Fahrdraht'];
  else if (tr.has('diesel') || tr.has('steam')) [icon, title] = ['⛽', 'mit Diesel- bzw. Dampfantrieb – braucht keinen Fahrdraht'];
  else if (tr.has('battery')) {
    const km = Math.min(...powered.filter((u) => u.traction === 'battery').map((u) => u.battery_km ?? 0));
    [icon, title] = ['🔋', `Akku – höchstens ${km} km am Stück ohne Fahrdraht${two}`];
  } else [icon, title] = ['⚡', `braucht Fahrdraht${two}`];
  return { icon, title };
}

/** Antrieb in Worten (nur, wo er für die Strecke zählt: Zweikraft, Akku, Zweisystem, Stadtbahn). */
function tractionFact(u: UnitType): string {
  const parts: string[] = [];
  if (u.traction === 'dual') parts.push('Zweikraft (Fahrdraht + Diesel)');
  if (u.traction === 'battery') parts.push(`Akku${u.battery_km ? ` bis ${u.battery_km} km ohne Fahrdraht` : ''}`);
  if (u.systems?.includes(';')) parts.push('Zweisystem (Straßenbahn- und Bahnstrom)');
  if (u.mode === 'tram' && u.railways.includes('rail')) parts.push('auch auf Eisenbahngleisen');
  return parts.join(', ');
}

function unitFacts(u: UnitType): string {
  return [
    `${u.length_m} m`,
    `${u.vmax_kmh} km/h`,
    tractionFact(u),
    u.seats || u.standing ? `${u.seats ?? 0} + ${u.standing ?? 0} Plätze` : '',
    u.cargo ? cargoFacts([u]) : '',
    eur(u.price * 100),
  ]
    .filter(Boolean)
    .join(' · ');
}

/** Verkehrsart einer Basis, bei Schmalspur mit Spurklasse (Meterspur / 750 mm). */
function baseModeLabel(b: api.Base): string {
  const m = MODE_LABEL[b.mode] ?? b.mode;
  if (b.mode !== 'narrow_gauge') return m;
  const c = gaugeClass(b.gauge);
  return c === 'meter' ? `${m} (Meterspur)` : c === 'schmal' ? `${m} (750 mm)` : m;
}

/** Spurklasse wie network.GaugeClass im Server: Regelspur (auch Breitspur), Meterspur, Schmalspur (750 mm), Feldbahn. */
function gaugeClass(gauge: string | undefined): string {
  const mm = parseInt((gauge ?? '').split(';')[0], 10);
  if (!(mm > 0)) return '';
  return mm >= 1350 ? 'regel' : mm >= 900 ? 'meter' : mm >= 700 ? 'schmal' : 'feld';
}

/** Passt ein Fahrzeug zur Spurweite (Basis bzw. Zug)? Ohne feste Spurweite passt es immer. */
function fitsGauge(u: UnitType, gauge: string | undefined): boolean {
  const a = gaugeClass(u.gauge), b = gaugeClass(gauge);
  return !a || !b || a === b;
}

/** Passt eine Vorlage zu Verkehrsart und Spurweite? */
function presetFits(p: { mode: string; units: string[] }, mode: string | undefined, gauge: string | undefined): boolean {
  return p.mode === mode && p.units.every((id) => { const u = catalog.get(id); return !u || fitsGauge(u, gauge); });
}

/** Katalog: Vorlagen (fertige Züge) und einzelne Fahrzeuge, filterbar – gemeinsam für Umbau und Kauf. */
function catalogHTML(mode: string | undefined, gauge?: string): string {
  const list = units.filter((u) => u.mode === mode && fitsGauge(u, gauge));
  const tpl = presets.filter((p) => presetFits(p, mode, gauge));
  const makers = [...new Set([...list.map((u) => makerOf(u.name))])];
  const unitRows = list
    .map((u) => {
      const d = unitDir(u);
      const open = unlocked(u.unlock);
      const w = Math.min(110, u.length_m * 3);
      return `<li class="cat-row ${open ? '' : 'locked'}" data-cat data-search="${esc(u.name.toLowerCase())}" data-dir="${d.key}"
          data-maker="${makerOf(u.name)}" data-avail="${open ? 1 : 0}">
        <span class="cat-img"><img src="${unitURL(u.image)}" alt="" style="width:${w.toFixed(0)}px"></span>
        <span class="cat-main"><b>${open ? '' : '🔒 '}${esc(u.name)}</b> ${dirBadge(d.key, d.label, d.title)} ${powerBadge([u])}
          <br><span class="muted">${unitFacts(u)}</span></span>
        <span class="cat-add">${open
          ? `<button class="icon" data-add="front" data-add-id="${u.id}" title="vorne anhängen">◀ +</button>
             <button class="icon" data-add="back" data-add-id="${u.id}" title="hinten anhängen">+ ▶</button>`
          : '<span class="muted">gesperrt</span>'}</span>
      </li>`;
    })
    .join('');
  const tplRows = tpl
    .map((p) => {
      const us = p.units.map((id) => catalog.get(id)).filter((u): u is UnitType => !!u);
      if (!us.length) return '';
      const d = trainDir(us);
      const open = presetUnlocked(p);
      const seats = us.reduce((s, u) => s + (u.seats ?? 0), 0);
      const standing = us.reduce((s, u) => s + (u.standing ?? 0), 0);
      const length = us.reduce((s, u) => s + u.length_m, 0);
      return `<li class="cat-row ${open ? '' : 'locked'}" data-cat data-search="${esc(p.name.toLowerCase())}" data-dir="${d.key}"
          data-maker="${makerOf(us[0].name)}" data-avail="${open ? 1 : 0}">
        <span class="cat-img">${stripHTML(p.units, false, Math.min(3, 108 / length))}</span>
        <span class="cat-main"><b>${open ? '' : '🔒 '}${esc(p.name)}</b> ${dirBadge(d.key, d.label)} ${powerBadge(us)}
          <br><span class="muted">${length.toFixed(0)} m · ${seats ? `${seats} + ${standing} Plätze · ` : ''}${eur(presetPrice(p))}</span></span>
        <span class="cat-add">${open ? `<button data-preset-use="${p.id}">übernehmen</button>` : '<span class="muted">gesperrt</span>'}</span>
      </li>`;
    })
    .join('');
  const opt = (v: string, label: string, cur: string) => `<option value="${v}" ${v === cur ? 'selected' : ''}>${label}</option>`;
  return `<div class="catalog">
      <div class="cat-filter">
        <input type="search" data-cat-q placeholder="Suchen …" value="${esc(catFilter.q)}">
        <select data-cat-dir>${opt('', 'alle Richtungen', catFilter.dir)}${opt('both', '↔ Zweirichtung', catFilter.dir)}${opt('one', '→ Einrichtung', catFilter.dir)}${opt('part', 'Wagen & Teile', catFilter.dir)}</select>
        ${makers.length > 1 ? `<select data-cat-maker>${opt('', 'alle Hersteller', catFilter.maker)}${makers.map((m) => opt(m, m, catFilter.maker)).join('')}</select>` : ''}
        <label class="muted"><input type="checkbox" data-cat-open ${catFilter.onlyOpen ? 'checked' : ''}> nur verfügbare</label>
      </div>
      <div class="cat-scroll" data-keep-scroll="catalog">
        ${tplRows ? `<div class="cat-head">Vorlagen – ganzer Zug</div><ul class="cat-list">${tplRows}</ul>` : ''}
        <div class="cat-head">Einzelne Fahrzeuge</div><ul class="cat-list">${unitRows}</ul>
        <p class="muted cat-empty" hidden>Nichts gefunden – Filter anpassen.</p>
      </div>
    </div>`;
}

/** Filter auf die Katalogzeilen anwenden (ohne neu zu zeichnen – das Suchfeld behält den Fokus). */
function applyCatalogFilter() {
  const rows = dialog.querySelectorAll<HTMLElement>('[data-cat]');
  const q = catFilter.q.trim().toLowerCase();
  let shown = 0;
  rows.forEach((el) => {
    const ok =
      (!q || el.dataset.search!.includes(q)) &&
      (!catFilter.dir || el.dataset.dir === catFilter.dir) &&
      (!catFilter.maker || el.dataset.maker === catFilter.maker) &&
      (!catFilter.onlyOpen || el.dataset.avail === '1');
    el.hidden = !ok;
    if (ok) shown++;
  });
  dialog.querySelectorAll<HTMLElement>('.cat-list').forEach((ul) => {
    const head = ul.previousElementSibling as HTMLElement | null;
    const any = [...ul.children].some((li) => !(li as HTMLElement).hidden);
    ul.hidden = !any;
    if (head?.classList.contains('cat-head')) head.hidden = !any;
  });
  const empty = dialog.querySelector<HTMLElement>('.cat-empty');
  if (empty) empty.hidden = shown > 0 || rows.length === 0;
}

/** „Als Schnellauswahl speichern“ für die Zusammenstellung im Editor. */
function savePresetHTML(ok: boolean): string {
  return `<div class="row">
      <input data-preset-name placeholder="Name für die Schnellauswahl" maxlength="60">
      <button data-preset-save ${ok ? '' : 'disabled'}>Als Schnellauswahl speichern</button>
    </div>
    <p class="muted">Die Schnellauswahl siehst nur du; du kaufst daraus direkt in der Basen-Übersicht.</p>`;
}

/** Zug-Editor an einer Basis: neuen Zug zusammenstellen, kaufen oder als Schnellauswahl speichern. */
function composeHTML(): string {
  const e = editing!;
  const b = me!.bases.find((x) => x.id === e.baseId);
  const head = `<div class="dialog-head"><div><b>Zug zusammenstellen</b>${b ? `<br><span class="muted">Basis ${esc(b.station_name)} · ${esc(baseModeLabel(b))}</span>` : ''}</div>
      <button class="icon" data-dialog-close title="Schließen">✕</button></div>`;
  if (!b) return `${head}<p class="muted">Basis nicht gefunden.</p>`;
  const ids = e.units;
  const check = trainCheck(ids);
  const ok = check === null;
  const price = Math.round(ids.reduce((s, id) => s + (catalog.get(id)?.price ?? 0), 0) * 100 * (me?.price_factor ?? 1)); // Ereignis: Rabatt/Aufschlag
  const locked = ids.some((id) => !unlocked(catalog.get(id)?.unlock));
  const full = b.used >= b.slots;
  const reason = full
    ? 'Alle Stellplätze belegt'
    : locked
      ? 'Enthält noch nicht freigeschaltete Fahrzeuge'
      : price > me!.player.money
        ? 'Nicht genug Geld'
        : '';
  const mine = ensureMyPresets().filter((p) => presetFits(p, b.mode, b.gauge));
  const mineList = mine.length
    ? `<ul class="preset-list">${mine
        .map(
          (p) => `<li><span><b>${esc(p.name)}</b><br><span class="muted">${p.units.length} Fahrzeuge · ${eur(presetPrice(p))}</span></span>
            <span class="route-actions"><button class="link" data-preset-load="${p.id}">in den Editor</button>
            <button class="icon" data-preset-delete="${p.id}" title="Löschen">✕</button></span></li>`,
        )
        .join('')}</ul>`
    : '<p class="muted">Noch keine eigenen Züge gespeichert.</p>';
  return `${head}
    <p class="muted">Vorne ist links. Fahrzeuge mit ◀ ▶ verschieben, mit ✕ abhängen.</p>
    ${ids.length ? stripHTML(ids, true) : ''}
    ${specHTML(ids)}
    ${check === 'loading' ? '<p class="muted">Prüfe …</p>' : check ? `<p class="${ids.length ? 'error' : 'muted'}">${esc(check)}</p>` : ''}
    <div class="row">
      <button data-compose-buy ${ok && !reason ? '' : 'disabled'}>Kaufen${ids.length ? ` für ${eur(price)}` : ''}</button>
      ${reason && ids.length ? `<span class="warn">${reason}</span>` : ''}
    </div>
    <h2>Vorlage wählen oder Fahrzeuge anhängen</h2>
    ${catalogHTML(b.mode, b.gauge)}
    <h2>Schnellauswahl</h2>
    ${savePresetHTML(ok)}
    ${mineList}`;
}

/** Hinweis, wenn die Trasse belegt ist (Zeiten in Echtzeit). */
function waitText(q: Quote): string {
  const parts = [];
  if (q.delay > 1) parts.push(`fährt erst in ${duration(q.delay / clock.speed)} ab`);
  if (q.wait > 1) parts.push(`wartet unterwegs ${duration(q.wait / clock.speed)} auf freie Strecke`);
  return parts.length ? `<br><span class="warn">Strecke belegt: ${parts.join(', ')}</span>` : '';
}

/** Steht der Zug gerade vor einem belegten Abschnitt oder wartet er auf die Abfahrt? */
/** Zustand eines Zuges in Prozent, farbig. */
function conditionHTML(c: number): string {
  const pct = Math.round(c * 100);
  const cls = pct >= 70 ? 'ok' : pct >= 40 ? 'warn' : 'error';
  return `Zustand <span class="${cls}">${pct} %</span>`;
}

/** Liegengeblieben? Restzeit bis zum Abschleppen (echte Sekunden) oder null. */
function towIn(run: api.Run): number | null {
  if (!run.broken_since) return null;
  return Math.max(0, (Date.parse(run.broken_since) + api.BREAKDOWN_MINUTES * 60000 - Date.now()) / 1000);
}

function breakdownHTML(run: api.Run): string {
  const left = towIn(run);
  if (left === null) return '';
  return `<div class="error">⚠ Störung – der Zug steht. Ohne Entstören wird er in <span data-tow-run="${run.id}">${duration(left)}</span> abgeschleppt (zurück zur Basis, defekt).</div>
    <button data-fix="${run.id}" ${(run.fix_price ?? 0) > (me?.player.money ?? 0) ? 'disabled' : ''}>Entstören (${eur(run.fix_price ?? 0)})</button>`;
}

/** Worauf wartet ein Zug gerade? Fahrt-ID der blockierenden Fahrt oder 0. */
function currentBlocker(run: api.Run): number {
  if (run.broken_since) return 0;
  const t = live.gameElapsed(run);
  if (t < 0) return run.profile.delay_by ?? 0;
  return run.profile.waits?.find((x) => t >= x.arr && t < x.arr + x.dur)?.by ?? 0;
}

/** Grund des Wartens: der blockierende Zug – liegt am Ende einer Wartekette ein Zug mit
 *  Störung, wird der genannt (Stau). Klartext (für textContent; im HTML mit esc einsetzen). */
function blockerText(run: api.Run): string {
  let id = currentBlocker(run);
  const first = live.runs.find((r) => r.id === id);
  if (!first) return '';
  for (let hops = 0; id && hops < 6; hops++) {
    const r = live.runs.find((x) => x.id === id);
    if (!r) break;
    if (r.broken_since) {
      return r === first ? `hinter liegengebliebenem Zug „${r.vehicle_name}“` : `Stau hinter liegengebliebenem Zug „${r.vehicle_name}“`;
    }
    id = currentBlocker(r);
  }
  return `wartet auf „${first.vehicle_name}“`;
}

function waitingState(run: api.Run): string {
  if (run.broken_since) return '';
  const t = live.gameElapsed(run);
  const why = blockerText(run);
  const reason = why ? ` – ${why}` : '';
  if (t < 0) return `wartet auf freie Strecke${reason} – Abfahrt in ${duration(-t / clock.speed)}`;
  const w = run.profile.waits?.find((x) => t >= x.arr && t < x.arr + x.dur);
  return w ? `wartet auf freie Strecke${reason} (noch ${duration((w.arr + w.dur - t) / clock.speed)})` : '';
}

/** Umbaukosten wie auf dem Server: neue Fahrzeuge zum Neupreis, abgehängte bringen den Verkaufserlös. */
function rebuildCostHTML(old: string[], next: string[]): string {
  const count = new Map<string, number>();
  for (const id of old) count.set(id, (count.get(id) ?? 0) + 1);
  let cost = 0;
  for (const id of next) {
    const n = count.get(id) ?? 0;
    if (n > 0) count.set(id, n - 1);
    else cost += (catalog.get(id)?.price ?? 0) * 100;
  }
  for (const [id, n] of count) cost -= Math.round((catalog.get(id)?.price ?? 0) * 100 * resaleShare) * n;
  if (cost > 0) cost = Math.round(cost * (me?.price_factor ?? 1)); // Ereignis: Rabatt/Aufschlag auf Neufahrzeuge
  if (cost === 0) return '';
  return cost > 0
    ? `<p>Umbau kostet <b>${eur(cost)}</b>${cost > me!.player.money ? ' <span class="error">– nicht genug Geld</span>' : ''}</p>`
    : `<p>Umbau bringt <b>${eur(-cost)}</b> (abgehängte Fahrzeuge werden verkauft)</p>`;
}

function dispatchHTML(v: Vehicle): string {
  const routes = saved.filter((r) => r.status === 'ok' && r.start_place === v.place && compatible(v, r));
  if (!routes.length) {
    return `<p class="muted">Kein passender Zuglauf ab ${esc(v.location_name ?? '?')}. Plane einen im Reiter <b>Zugläufe</b> – er muss hier beginnen.</p>`;
  }
  const q = quotes.get(v.id);
  if (q === undefined) {
    quotes.set(v.id, 'loading');
    void api
      .loadQuotes(v.id)
      .then((list) => quotes.set(v.id, list))
      .catch(() => quotes.set(v.id, []))
      .then(() => dispatchFor === v.id && render());
  }
  const quoteOf = (id: number) => (Array.isArray(q) ? q.find((x) => x.route_id === id) : undefined);
  return `<p class="muted">Zuglauf wählen – Abfahrt sofort, die Trassengebühr wird vorher bezahlt:</p>
    ${routes
      .map((r) => {
        const quote = quoteOf(r.id);
        const cost = quote
          ? quote.error
            ? `<br><span class="error">${esc(quote.error)}</span>`
            : `<br>Gebühr <b>${eur(quote.fee.total)}</b> <span class="muted">(Strecke ${eur(quote.fee.track)}, Halte ${eur(quote.fee.stations)}) · Fahrzeit ${duration(quote.duration / clock.speed)}</span>${waitText(quote)}`
          : q === 'loading' ? '<br><span class="muted">Gebühr wird berechnet …</span>' : '';
        const blocked = !!quote?.error || (!!quote && quote.fee.total > me!.player.money);
        return `<button class="option" data-go="${v.id}:${r.id}" ${blocked ? 'disabled' : ''}>
          <span class="swatch" style="background:#1d4ed8"></span>
          <span><b>${esc(r.name)}</b><br><span class="muted">${esc(r.halts[0]?.name ?? '?')} → ${esc(r.halts.at(-1)?.name ?? '?')} · ${r.halts.length} Halte · ${km(r.length_m)}</span>${cost}</span>
        </button>`;
      })
      .join('')}`;
}

function basesHTML(): string {
  const m = me!;
  const rows = m.bases
    .map((b) => {
      const chosen = buyChoice.get(b.id);
      // fertige Züge (wenige je Verkehrsart) und die eigene Schnellauswahl
      const options = presets.filter((p) => p.shop && presetFits(p, b.mode, b.gauge));
      const mine = ensureMyPresets().filter((p) => presetFits(p, b.mode, b.gauge));
      const option = (value: string, p: { name: string; units: string[] }) => {
        const ok = presetUnlocked(p);
        const us = p.units.map((id) => catalog.get(id)).filter((u): u is UnitType => !!u);
        const dir = us.length ? `${trainDir(us).key === 'both' ? '↔' : '→'} ` : '';
        const power = powerInfo(us);
        return `<option value="${value}" ${ok ? '' : 'disabled'} ${value === chosen ? 'selected' : ''} ${power ? `title="${esc(power.title)}"` : ''}>${ok ? '' : '🔒 '}${dir}${power ? `${power.icon} ` : ''}${esc(p.name)} – ${eur(presetPrice(p))}</option>`;
      };
      const full = b.used >= b.slots;
      const open =baseOpen.get(b.id) ?? m.bases.length === 1;
      return `<li class="vehicle base-item">
          <details data-base-details="${b.id}" ${open ? 'open' : ''}>
            <summary><b>${esc(b.station_name)}</b> <span class="muted">${esc(baseModeLabel(b))} · Klasse ${b.size_class}
              · Stellplätze ${b.used}/${b.slots}</span></summary>
            <div>Stellplätze: <b>${b.used}/${b.slots}</b> belegt
              <button class="link" data-slot="${b.id}" ${b.slot_price > m.player.money ? 'disabled' : ''}>+1 Stellplatz für ${eur(b.slot_price)}</button></div>
            <div class="row">
              <select data-buy-preset="${b.id}">
                <optgroup label="Fertige Züge">${options.map((p) => option(p.id, p)).join('')}</optgroup>
                ${mine.length ? `<optgroup label="Meine Züge">${mine.map((p) => option(`mine:${p.id}`, p)).join('')}</optgroup>` : ''}
              </select>
              <button data-buy="${b.id}" ${full ? 'disabled title="Alle Stellplätze belegt"' : ''}>Zug kaufen</button>
            </div>
            <div class="row"><button data-compose="${b.id}">Zug zusammenstellen …</button></div>
            <p class="muted">Im Editor stellst du einen Zug aus einzelnen Fahrzeugen zusammen und speicherst ihn als
              <b>Meine Züge</b> für den schnellen Kauf hier.</p>
          </details>
        </li>`;
    })
    .join('');
  const pick = pickingBase
    ? `<p class="warn">Klicke auf der Karte auf eine Halteposition (weißer Punkt) – dort siehst du Größe, Preis und kannst gründen.
         Die Verkehrsart ergibt sich aus dem Gleis dort.</p>
       <button data-pick-cancel>Abbrechen</button>`
    : `<button data-pick-base>Neue Basis gründen</button>`;
  const dev = m.dev_mode
    ? `<h2>Entwicklung</h2><div class="row"><button data-grant="10000">+10.000 €</button><button data-grant="100000">+100.000 €</button></div>`
    : '';
  const start = m.bases.length
    ? ''
    : `<p><b>So geht es los:</b> Gründe deine erste Basis – kostenlos an einem kleinen Bahnhof oder einer kleinen
         Straßenbahnhaltestelle (Klasse 6–7). Dort steht gleich ein Einsteigerzug für dich bereit. Plane im Reiter <b>Zugläufe</b>
         eine kurze Linie und schicke den Zug los. Die Rückfahrt ist ein eigener Zuglauf.</p>
       <p class="muted">Fahrgäste gibt es nur zwischen Stationen, die ein Zuglauf verbindet. Anfangs kommen wenige –
         je öfter du fährst, desto mehr.</p>`;
  return `
    ${start}
    <p class="muted">An Basen kaufst, verkaufst und baust du Züge um. Jeder Zug belegt einen Stellplatz seiner Basis.
      Losfahren kann ein Zug von jedem Bahnhof, an dem er steht.</p>
    ${m.bases.length ? `<ul class="vehicles">${rows}</ul>` : ''}
    ${pick}
    ${dev}`;
}

function routesHTML(): string {
  const list = saved.length
    ? saved
        .map((r) => {
          const halts = r.halts ?? [];
          const review = r.status === 'review' ? `<div class="warn">Prüfen: ${esc(r.problem ?? '')}</div>` : '';
          const scheds = r.schedules ?? [];
          const inSched = scheds.length
            ? `<div class="route-scheds muted">im Umlauf ${scheds.map((s) => `<button class="link" data-goto-sched="${s.id}">${esc(s.name)}</button>`).join(', ')}</div>`
            : '';
          const replan = scheds.length
            ? `<button class="icon" disabled title="Fahrweg gesperrt: steckt im Umlauf ${esc(scheds.map((s) => `„${s.name}“`).join(', '))}. Als Variante bearbeiten geht trotzdem.">⤳</button>`
            : `<button class="icon" data-route-replan="${r.id}" title="Fahrweg im Planer nachbearbeiten">⤳</button>`;
          const variant = scheds.length
            ? `<button class="icon" data-route-variant="${r.id}" title="Im Planer als neue Variante bearbeiten">⧉</button>`
            : '';
          return `<li class="${r.id === shownRoute ? 'active' : ''}" data-show="${r.id}">
              <div><b>${esc(r.name)}</b><br>
              <span class="muted">${esc(halts[0]?.name ?? '?')} → ${esc(halts.at(-1)?.name ?? '?')} · ${halts.length} Halte · ${km(r.length_m)}</span>${inSched}${review}</div>
              <span class="route-actions">${replan}${variant}<button class="icon" data-route-edit="${r.id}" title="Name und Halte bearbeiten">✎</button><button class="icon" data-delete="${r.id}" title="Löschen">✕</button></span>
            </li>`;
        })
        .join('')
    : '<li class="muted">Noch keine Zugläufe.</li>';
  return `
    <p><b>Neuer Zuglauf:</b> Klicke auf der Karte auf eine Halteposition (weißer Punkt, ab Zoomstufe 10 sichtbar).</p>
    <p class="muted">In Bahnhofsbereichen wählst du nur Gleis und Ausfahrt – den Weg durch die Weichen bestimmt später der Betrieb.</p>
    <ul class="routes">${list}</ul>`;
}

/** Haltestellen auf dem Fahrweg eines Zuglaufs: Position, Haltestelle, Kilometer ab Start, Bereich. */
function stopsOnRoute(steps: Step[]): { pos: number; stop: StopInfo; km: number; zone?: string }[] {
  const out: { pos: number; stop: StopInfo; km: number; zone?: string }[] = [];
  let dist = 0;
  for (let pos = 0; pos <= steps.length; pos++) {
    const node = pos === 0 ? graph.entry(steps[0]) : graph.exit(steps[pos - 1]);
    if (pos > 0) dist += graph.path(steps[pos - 1].path).length;
    const stop = graph.stopAt(node);
    if (stop) out.push({ pos, stop, km: dist / 1000, zone: graph.zoneOf(node)?.name });
  }
  return out;
}

/** Seitenfenster „Zuglauf bearbeiten“: Name und Halte auf dem bestehenden Fahrweg. */
function routeEditHTML(): string {
  const e = routeEdit!;
  const r = saved.find((s) => s.id === e.id);
  const head = `<div class="dialog-head"><div><b>Zuglauf bearbeiten</b></div>
      <button class="icon" data-dialog-close title="Schließen">✕</button></div>`;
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
    dist += graph.path(steps[pos - 1].path).length;
    kmAt.set(pos, dist / 1000);
  }
  return `<div class="redit-stops">${[...ops]
    .sort((a, b) => a - b)
    .map((pos) => {
      const zone = graph.zoneOf(routeNode(steps, pos));
      const stop = graph.stopAt(routeNode(steps, pos));
      const where = stop ? `${esc(stop.station)}${stop.trackRef ? ` Gl. ${esc(stop.trackRef)}` : ''}` : 'Gleis ohne Bahnsteig';
      return `<div class="inline-row"><span class="redit-km">${(kmAt.get(pos) ?? 0).toFixed(1).replace('.', ',')}</span>
        🛑 Betriebshalt ${esc(zone?.name ?? '')} <span class="muted">· ${where}</span>
        <button class="link" data-redit-op-del="${pos}">entfernen</button></div>`;
    })
    .join('')}</div>`;
}

function openRouteEdit(id: number | null) {
  const r = id === null ? undefined : saved.find((s) => s.id === id);
  const ops = new Set(r?.route.op_halts ?? []);
  routeEdit = r ? { id: r.id, name: r.name, halts: new Set(r.route.halts.filter((h) => !ops.has(h))), ops } : null;
  if (r) {
    shownRoute = r.id;
    if (r.route.steps.length) fitTo(graph.line(r.route.steps));
  }
  render();
}

async function onSaveRouteEdit() {
  const e = routeEdit;
  if (!e) return;
  const r = saved.find((s) => s.id === e.id);
  const name = dialog.querySelector<HTMLInputElement>('[data-redit-name]')?.value.trim() ?? e.name;
  const change: { name?: string; halts?: number[]; op_halts?: number[] } = {};
  if (r && name !== r.name) change.name = name;
  const oldOps = r?.route.op_halts ?? [];
  const halts = [...e.halts].sort((a, b) => a - b);
  if (r && r.status === 'ok' && halts.join() !== r.route.halts.filter((h) => !oldOps.includes(h)).join()) change.halts = halts;
  const ops = [...e.ops].sort((a, b) => a - b);
  if (r && r.status === 'ok' && ops.join() !== [...oldOps].sort((a, b) => a - b).join()) change.op_halts = ops;
  if (!change.name && !change.halts && !change.op_halts) {
    openRouteEdit(null);
    return;
  }
  let failed = false;
  await act(
    () => api.updateRoute(e.id, change).catch((err) => ((failed = true), Promise.reject(err))),
    `Zuglauf „${name}“ gespeichert.`,
  );
  if (failed) return; // Fenster offen lassen, Meldung steht im Panel
  saved = await api.listRoutes();
  openRouteEdit(null);
}

/** Beschreibung einer farbigen Option: Name, Halte unterwegs, wohin sie führt. */
function lineButton(c: LineChoice, i: number): string {
  const stopsOnWay = unique(
    c.preview
      .map((s) => graph.stopAt(graph.exit(s)))
      .filter((s) => s !== undefined && !graph.zoneOf(s.node))
      // mit Gleis, damit man z. B. in einer Wendeschleife sieht, welcher Bahnsteig zuerst kommt
      .map((s) => (s!.trackRef ? `${s!.station} Gl. ${s!.trackRef}` : s!.station)),
  );
  const end = c.preview[c.preview.length - 1];
  const zone = graph.entersZone(end);
  const onward = graph.continuations(end).length;
  const here = view && 'zone' in view ? view.zone : undefined;
  const until =
    zone && zone.id === here?.id
      ? 'durch die Schleife zurück in diesen Bereich'
      : zone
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
      <span class="swatch" style="${swatchStyle(i)}"></span>
      <span>${name ? `<b>${esc(name)}</b><br>` : ''}${c.side ? `<b>${esc(c.side)}</b><br>` : ''}${c.track ? `${esc(c.track)}<br>` : ''}<span class="muted">${via}${until}, ${km(graph.length(c.preview))}</span></span>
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
  // Weg im Bahnhofsbereich selbst wählen (Weiche für Weiche) – in großen Bahnhöfen der Weg zu einem
  // bestimmten Gleis beim Durchfahren
  const manual = (many: boolean) =>
    `<p class="muted">${many ? 'Mehrere Gleise führen zur Ausfahrt – angeboten ist der kürzeste Weg. ' : ''}<button class="link" data-manual="1"
      title="Im Bahnhofsbereich an jeder Weiche selbst entscheiden (wie auf freier Strecke)">Weg selbst wählen</button></p>`;
  switch (v.mode) {
    case 'manual':
      return `
        <p>Weg durch <b>${esc(v.zone.name)}</b> selbst wählen – an jeder Weiche${v.stop ? `; hier: ${esc(v.stop.station)}${v.stop.trackRef ? `, Gleis ${esc(v.stop.trackRef)}` : ''}` : ''}</p>
        ${v.stop && !planner.halts.has(planner.steps.length) && planner.steps.length > 0 ? '<button class="option" data-halt-here><span class="swatch rev">■</span><span>Hier halten</span></button>' : ''}
        ${v.lines.length ? `<p class="muted">Fortsetzung wählen – hier oder auf der Karte:</p>${lines}` : '<p class="muted">Gleisende erreicht.</p>'}
        ${v.canReverse ? '<button class="option" data-reverse><span class="swatch rev">⟲</span><span>Hier wenden</span></button>' : ''}
        <p class="muted"><button class="link" data-manual="0">zurück zur Auswahl von Halt und Ausfahrt</button></p>`;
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
        ${v.lines.length ? `<p class="muted">Oder ohne Halt durchfahren – Ausfahrt:</p>${lines}` : ''}
        ${manual(v.many)}`;
    case 'zoneHalt':
      return `
        <p>Halt in <b>${esc(v.stop.station)}</b>${v.stop.trackRef ? `, Gleis ${esc(v.stop.trackRef)}` : ''}${planner.anyTrack.has(planner.steps.length) ? ' <span class="muted">(beliebiges Gleis)</span>' : ''}</p>
        ${v.lines.length ? `<p class="muted">Ausfahrt wählen – oder speichern, um hier zu enden:</p>${lines}` : '<p class="muted">Keine Ausfahrt erreichbar – speichern, um hier zu enden.</p>'}
        ${manual(v.many)}`;
    case 'zoneStart':
      if (!v.lines.length) return deadEnd;
      return `<p class="muted">Ausfahrt aus <b>${esc(v.zone.name)}</b> wählen:</p>${lines}${manual(v.many)}`;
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
          <span class="stop-actions">${
            planner.canAnyTrack(pos)
              ? `<button class="link" data-any-track="${pos}" title="${planner.anyTrack.has(pos) ? 'Zurück auf das geplante Gleis' : 'Der Betrieb nimmt das freieste Gleis der Station – am Start das, auf dem der Zug steht'}">${planner.anyTrack.has(pos) ? 'festes Gleis' : 'Gleis egal'}</button>`
              : ''
          }${canTurn ? `<button class="link" data-turn="${pos}">hier wenden</button>` : ''}
          ${pos < planner.steps.length && (pos === 0 || planner.halts.has(pos)) ? `<button class="link" data-truncate="${pos}" title="Ab hier neu planen: alles danach verwerfen">✂</button>` : ''}</span>
        </li>`;
    })
    .join('');

  const result = planner.result();
  const edit = planner.editing;
  const saveForm = edit
    ? `<form id="save" class="edit">
      <input name="name" placeholder="Name des Zuglaufs" required value="${esc(edit.name)}">
      ${edit.locked ? '' : `<button type="submit" value="replace" ${result ? '' : 'disabled'} title="„${esc(edit.name)}“ überschreiben – Statistik und Takt bleiben">Speichern</button>`}
      <button type="submit" value="variant" ${result ? '' : 'disabled'} title="Als zusätzlichen Zuglauf speichern, das Original bleibt">Als neue Variante speichern</button>
    </form>
    ${edit.locked ? '<p class="muted">Der Zuglauf fährt in einem Umlauf – sein Fahrweg bleibt unverändert, du kannst nur eine Variante anlegen.</p>' : ''}`
    : `<form id="save">
      <input name="name" placeholder="Name des Zuglaufs" required>
      <button type="submit" ${result ? '' : 'disabled'}>Speichern</button>
    </form>`;
  return `
    <h2>${edit ? `Zuglauf „${esc(edit.name)}“ bearbeiten` : 'Zuglauf planen'}</h2>
    <p>Start: <b>${esc(graph.stopAt(planner.startNode!)?.station ?? '?')}</b></p>
    ${view ? decisionHTML(view) : ''}
    <h2>Halte und Haltepositionen unterwegs</h2>
    <p class="muted">Haken = Zug hält. Der Zuglauf endet am letzten Halt. ✂ = ab hier neu planen.</p>
    <ul class="stops">${stops}</ul>
    <p>Länge bis zum letzten Halt: <b>${km(result ? graph.length(result.steps) : 0)}</b></p>
    ${result ? powerHTML(result.steps) : ''}
    ${saveForm}
    <div class="row">
      <button data-undo ${planner.canUndo() ? '' : 'disabled'}>Rückgängig</button>
      <button data-cancel>Abbrechen</button>
    </div>`;
}

/**
 * Fahrdraht entlang eines Fahrwegs: Warnung, wenn Abschnitte ohne Fahrdraht oder mit einem anderen
 * Stromsystem nur mit bestimmten Fahrzeugen befahrbar sind (Regeln wie game.Train.Check im Server).
 */
function powerHTML(steps: { path: number }[]): string {
  const ps = steps.map((s) => graph.paths.get(s.path)).filter((p): p is NonNullable<typeof p> => !!p);
  if (!ps.length || ps.some((p) => p.power === '?')) return ''; // Netz ohne Fahrdraht-Angaben geladen
  const tram = ps[0].railway === 'tram';
  const own = tram || ps[0].railway === 'narrow_gauge' ? 'dc' : 'ac'; // übliches Stromsystem der Verkehrsart
  let none = 0, other = 0, ok = 0, unknown = 0, run = 0, longest = 0;
  for (const p of ps) {
    const fits = p.power === '' || p.power.split(';').includes(own); // unbekannt zählt (wie im Server) als passend
    if (p.power === 'n') none += p.length;
    else if (!fits) other += p.length;
    else if (p.power === '') unknown += p.length;
    else ok += p.length;
    run = fits ? 0 : run + p.length;
    longest = Math.max(longest, run);
  }
  if (!none && !other) {
    if (!ok) return '';
    return unknown
      ? `<p class="muted">⚡ ${km(ok)} unter Fahrdraht, ${km(unknown)} ohne Angabe</p>`
      : '<p class="muted">⚡ durchgehend unter Fahrdraht</p>';
  }
  if (!ok && !other) {
    return tram
      ? `<p class="warn">⚡ ohne Fahrdraht – nur Zweikraft- oder Akku-Straßenbahnen (Akku bis ${km(longest)} am Stück nötig)</p>`
      : '<p class="muted">⚡ Strecke ohne Fahrdraht – Diesel-, Dampf-, Zweikraft- oder Akkufahrzeuge</p>';
  }
  const parts: string[] = [];
  if (none) parts.push(`${km(none)} ohne Fahrdraht`);
  if (other) parts.push(`${km(other)} mit ${own === 'dc' ? 'Bahnstrom (Wechselstrom)' : 'Gleichstrom der Straßen-/Stadtbahn'}`);
  const who = other && !none
    ? tram ? 'nur Zweisystem-, Zweikraft- oder Akkufahrzeuge' : 'nur Zweisystem-, Diesel-, Zweikraft- oder Akkufahrzeuge'
    : tram ? 'nur Zweikraft- oder Akku-Straßenbahnen' : 'reine Elektrofahrzeuge fahren hier nicht – Diesel, Zweikraft oder Akku';
  return `<p class="warn">⚡ ${parts.join(', ')}: ${who} (längstes Stück ${km(longest)})</p>`;
}

function bindPanel() {
  const on = (sel: string, fn: (el: HTMLElement) => void) =>
    qa(sel).forEach((el) => el.addEventListener('click', () => fn(el)));
  const afterChange = () => {
    render();
    followTip();
  };
  const selected = (attr: string, id: string) =>
    content.querySelector<HTMLSelectElement>(`[${attr}="${id}"]`)?.value ?? '';

  content.querySelector<HTMLFormElement>('#login')?.addEventListener('submit', (e) => {
    e.preventDefault();
    void onLogin(String(new FormData(e.target as HTMLFormElement).get('name') ?? '').trim());
  });
  on('[data-logout]', onLogout);
  on('[data-open]', (el) => {
    const id = Number(el.dataset.open);
    openDetail(detailVehicle === id ? null : id);
  });
  // Nutzerkonto
  on('[data-account]', () => openAccount(!accountOpen));
  on('[data-infra-range]', (el) => {
    infraRange = el.dataset.infraRange === 'days' ? 'days' : 'hours';
    ensureInfra(true);
    render();
  });
  on('[data-stats-open]', () => {
    statsDialogOpen = true;
    render();
  });
  on('[data-stats-range]', (el) => {
    statsRange = el.dataset.statsRange === 'days' ? 'days' : 'hours';
    ensureStats(true);
    render();
  });
  qa<HTMLInputElement>('[data-delete-confirm]').forEach((input) =>
    input.addEventListener('input', () => {
      const btn = dialog.querySelector<HTMLButtonElement>('[data-account-delete]');
      if (btn) btn.disabled = input.value.trim() !== me?.player.name;
    }),
  );
  on('[data-account-delete]', async () => {
    const name = dialog.querySelector<HTMLInputElement>('[data-delete-confirm]')?.value.trim() ?? '';
    if (!me || name !== me.player.name || !confirm('Konto wirklich endgültig löschen?')) return;
    try {
      await api.deleteAccount(name);
    } catch (err) {
      message = { text: (err as Error).message, error: true };
      render();
      return;
    }
    accountOpen = false;
    onLogout();
    message = { text: `Das Konto „${name}“ wurde gelöscht.` };
    await refreshRuns().catch(() => {});
    render();
  });
  on('[data-dialog-close]', () => {
    accountOpen = false;
    statsDialogOpen = false;
    routeEdit = null;
    closeSchedule();
    openDetail(null);
  });
  on('[data-tab]', (el) => {
    tab = el.dataset.tab as Tab;
    if (tab === 'stats') statsDialogOpen = true;
    if (tab !== 'routes') {
      routeEdit = null;
      shownRoute = null; // lila Markierung gehört zum Reiter Zugläufe
    }
    editing = null; // Umbau bzw. Zug-Editor gehört zum verlassenen Reiter
    if (tab !== 'fleet') detailVehicle = null;
    if (tab === 'account') {
      ledger = null; // frisch laden
      unlocks = null;
    }
    if (tab === 'takt') schedules = null;
    message = null;
    pickingBase = false;
    render();
  });

  // Fahrzeuge
  on('[data-dispatch]', (el) => {
    const id = Number(el.dataset.dispatch);
    dispatchFor = dispatchFor === id ? null : id;
    render();
  });
  on('[data-go]', (el) => {
    const [v, r] = el.dataset.go!.split(':').map(Number);
    void onDispatch(v, r);
  });
  on('[data-show-load]', (el) => {
    const id = Number(el.dataset.showLoad);
    loadShown = loadShown === id ? null : id;
    render();
  });
  qa('[data-load-detail]').forEach((el) => void fillRunLoad(el, Number((el as HTMLElement).dataset.loadDetail)));
  on('[data-follow]', (el) => {
    const id = Number(el.dataset.follow);
    if (followRun === id) stopFollow();
    else startFollow(id);
  });
  // Zugbildung (Umbauen an der Basis)
  on('[data-edit]', (el) => {
    const v = me?.vehicles.find((x) => x.id === Number(el.dataset.edit));
    if (v) editing = { vehicleId: v.id, units: [...v.composition] };
    dispatchFor = null;
    render();
  });
  on('[data-unit-move]', (el) => {
    const [i, delta] = el.dataset.unitMove!.split(':').map(Number);
    const list = editing!.units;
    const j = i + delta;
    if (j >= 0 && j < list.length) [list[i], list[j]] = [list[j], list[i]];
    render();
  });
  on('[data-unit-remove]', (el) => {
    editing!.units.splice(Number(el.dataset.unitRemove), 1);
    render();
  });
  on('[data-add]', (el) => {
    const id = el.dataset.addId;
    if (!id || !editing) return;
    if (el.dataset.add === 'front') editing.units.unshift(id);
    else editing.units.push(id);
    render();
  });
  on('[data-preset-use]', (el) => {
    const p = presets.find((x) => x.id === el.dataset.presetUse);
    if (p && editing) editing.units = [...p.units];
    render();
  });
  // Katalogfilter: nur ein- und ausblenden, nicht neu zeichnen
  const catInput = dialog.querySelector<HTMLInputElement>('[data-cat-q]');
  catInput?.addEventListener('input', () => {
    catFilter.q = catInput.value;
    applyCatalogFilter();
  });
  dialog.querySelector<HTMLSelectElement>('[data-cat-dir]')?.addEventListener('change', (e) => {
    catFilter.dir = (e.target as HTMLSelectElement).value;
    applyCatalogFilter();
  });
  dialog.querySelector<HTMLSelectElement>('[data-cat-maker]')?.addEventListener('change', (e) => {
    catFilter.maker = (e.target as HTMLSelectElement).value;
    applyCatalogFilter();
  });
  dialog.querySelector<HTMLInputElement>('[data-cat-open]')?.addEventListener('change', (e) => {
    catFilter.onlyOpen = (e.target as HTMLInputElement).checked;
    applyCatalogFilter();
  });
  applyCatalogFilter();
  on('[data-edit-save]', (el) => {
    const units = editing!.units;
    editing = null;
    void act(() => api.rebuildTrain(Number(el.dataset.editSave), units), 'Zug umgebaut.');
  });
  on('[data-edit-cancel]', () => {
    editing = null;
    render();
  });
  on('[data-sell]', (el) => {
    const v = me?.vehicles.find((x) => x.id === Number(el.dataset.sell));
    if (v && confirm(`${v.name} für ${eur(v.value)} verkaufen?`)) void act(() => api.sellVehicle(v.id), `${v.name} verkauft.`);
  });
  // Freischaltungen und Takt
  on('[data-unlock]', (el) => {
    const u = unlocks?.unlocks.find((x) => x.id === el.dataset.unlock);
    if (!u || !confirm(`„${u.name}“ für ${eur(u.price ?? 0)} freischalten?`)) return;
    void act(async () => {
      await api.buyUnlock(u.id);
      unlocks = null;
    }, `${u.name} freigeschaltet.`);
  });
  on('[data-draft-add]', () => {
    readDraftForm();
    const id = Number(qa<HTMLSelectElement>('[data-draft-route]')[0]?.value);
    if (id) draftRoutes.push(id);
    render();
  });
  on('[data-draft-remove]', (el) => {
    readDraftForm();
    draftRoutes.splice(Number(el.dataset.draftRemove), 1);
    render();
  });
  on('[data-sched-edit]', (el) => {
    const s = schedules?.find((x) => x.id === Number(el.dataset.schedEdit));
    if (!s) return;
    draft = {
      id: s.id,
      name: s.name,
      interval: s.interval_min,
      offset: s.offset_min,
      vehicles: s.vehicles.map((v) => v.vehicle_id),
      hourFrom: s.hour_from,
      hourTo: s.hour_to,
      days: s.days,
    };
    draftRoutes = [...s.routes];
    schedView = s.id;
    schedEditing = true;
    cycleCache = null;
    render();
  });
  on('[data-sched-graph]', (el) => openTimetable(Number(el.dataset.schedGraph)));
  on('[data-sched-cancel]', () => {
    resetDraft();
    if (schedView === 'new') schedView = null;
    schedEditing = false;
    render();
  });
  on('[data-sched-open]', (el) => {
    const id = Number(el.dataset.schedOpen);
    if (schedView === id && !schedEditing) {
      closeSchedule(); // zweiter Klick schließt
    } else {
      resetDraft();
      schedView = id;
      schedEditing = false;
    }
    render();
  });
  on('[data-sched-new]', () => {
    resetDraft();
    detailVehicle = null;
    accountOpen = false;
    schedView = 'new';
    schedEditing = false;
    render();
  });
  on('[data-sched-toggle]', (el) => {
    const [id, active] = el.dataset.schedToggle!.split(':').map(Number);
    void act(async () => {
      await api.setScheduleActive(id, active === 1);
      schedules = null;
    });
  });
  on('[data-sched-delete]', (el) => {
    const s = schedules?.find((x) => x.id === Number(el.dataset.schedDelete));
    if (!s || !confirm(`Umlauf „${s.name}“ löschen? Die Züge bleiben, wo sie sind.`)) return;
    void act(async () => {
      await api.deleteSchedule(s.id);
      resetDraft();
      closeSchedule();
      schedules = null;
    }, 'Umlauf gelöscht.');
  });
  // Hinweis zur Zahl der Züge aktuell halten
  const schedForm = qa<HTMLFormElement>('#schedule')[0];
  if (schedForm) {
    schedForm.addEventListener('input', () => void updateCycleHint());
    void updateCycleHint();
  }
  schedForm?.addEventListener('submit', (e) => {
    e.preventDefault();
    readDraftForm();
    const req = {
      name: draft.name.trim(),
      routes: [...draftRoutes],
      interval_min: draft.interval,
      offset_min: draft.offset,
      vehicles: [...draft.vehicles],
      hour_from: draft.hourFrom,
      hour_to: draft.hourTo,
      days: draft.days,
    };
    const id = draft.id;
    void act(
      async () => {
        const saved = id === null ? await api.createSchedule(req) : await api.updateSchedule(id, req);
        resetDraft();
        schedView = saved.id; // danach die Details des Umlaufs zeigen
        schedEditing = false;
        schedules = null;
      },
      id === null
        ? `Umlauf „${req.name}“ angelegt – die erste Abfahrt kommt mit dem nächsten Takt.`
        : `Umlauf „${req.name}“ geändert – gilt ab der nächsten Taktabfahrt.`,
    );
  });
  on('[data-fix]', (el) => {
    void act(async () => {
      await api.fixRun(Number(el.dataset.fix));
      await refreshRuns();
    }, 'Entstört – der Zug fährt weiter.');
  });
  on('[data-repair]', (el) => {
    const v = me?.vehicles.find((x) => x.id === Number(el.dataset.repair));
    if (v && confirm(`${v.name} für ${eur(v.repair_price)} in die Werkstatt geben (${Math.round(v.repair_minutes)} min)?`))
      void act(() => api.repairVehicle(v.id), `${v.name} ist in der Werkstatt.`);
  });
  on('[data-slot]', (el) => {
    const b = me?.bases.find((x) => x.id === Number(el.dataset.slot));
    if (b && confirm(`Basis ${b.station_name} um einen Stellplatz für ${eur(b.slot_price)} vergrößern?`))
      void act(() => api.addSlot(b.id), 'Basis vergrößert.');
  });
  on('[data-ledger-reload]', () => {
    ledger = null;
    render();
  });

  // Basen
  qa<HTMLSelectElement>('[data-buy-preset]').forEach((el) =>
    el.addEventListener('change', () => buyChoice.set(Number(el.dataset.buyPreset), el.value)),
  );
  qa<HTMLDetailsElement>('[data-base-details]').forEach((el) =>
    el.addEventListener('toggle', () => baseOpen.set(Number(el.dataset.baseDetails), el.open)),
  );
  on('[data-buy]', (el) => {
    const id = el.dataset.buy!;
    const value = selected('data-buy-preset', id);
    buyChoice.set(Number(id), value);
    const mine = value.startsWith('mine:') ? myPresets?.find((p) => `mine:${p.id}` === value) : undefined;
    const what = mine ? { units: mine.units } : { preset: value };
    void act(() => api.buyTrain(Number(id), what), 'Neuer Zug steht bereit.');
  });
  // Zug-Editor an der Basis und Schnellauswahl
  on('[data-compose]', (el) => {
    editing = { vehicleId: 0, units: [], baseId: Number(el.dataset.compose) };
    detailVehicle = null;
    render();
  });
  on('[data-compose-buy]', () => {
    const e = editing;
    if (!e?.baseId) return;
    void act(() => api.buyTrain(e.baseId!, { units: [...e.units] }), 'Neuer Zug steht bereit.'); // Editor bleibt offen
  });
  on('[data-preset-save]', () => {
    const e = editing;
    if (!e) return;
    const input = dialog.querySelector<HTMLInputElement>('[data-preset-name]');
    const name = input?.value.trim() || prompt('Name für die Schnellauswahl:')?.trim();
    if (!name) return;
    const ids = [...e.units];
    void act(async () => {
      await api.saveMyPreset(name, ids);
      myPresets = null; // neu laden
    }, `„${name}“ steht jetzt unter „Meine Züge“ in der Basen-Übersicht.`);
  });
  on('[data-preset-load]', (el) => {
    const p = myPresets?.find((x) => x.id === Number(el.dataset.presetLoad));
    if (p && editing) editing.units = [...p.units];
    render();
  });
  on('[data-preset-delete]', (el) => {
    const p = myPresets?.find((x) => x.id === Number(el.dataset.presetDelete));
    if (!p || !confirm(`„${p.name}“ aus der Schnellauswahl löschen?`)) return;
    void act(async () => {
      await api.deleteMyPreset(p.id);
      myPresets = null;
    });
  });
  on('[data-pick-base]', () => {
    pickingBase = true;
    render();
  });
  on('[data-pick-cancel]', () => {
    pickingBase = false;
    render();
  });
  on('[data-grant]', (el) => void act(() => api.devGrant(Number(el.dataset.grant))));

  // Zugläufe
  on('[data-option]', (el) => chooseLine(Number(el.dataset.option)));
  on('[data-halt-choice]', (el) => chooseHalt(Number(el.dataset.haltChoice)));
  on('[data-reverse]', () => {
    planner.reverse();
    afterChange();
  });
  on('[data-manual]', (el) => {
    planner.setManual(el.dataset.manual === '1');
    afterChange();
  });
  on('[data-halt-here]', () => {
    planner.toggleHalt(planner.steps.length);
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
    const id = Number(el.dataset.show);
    shownRoute = shownRoute === id ? null : id; // nochmal anklicken: ausblenden
    const r = saved.find((s) => s.id === shownRoute);
    if (r?.route.steps.length) fitTo(graph.line(r.route.steps));
    render();
  });
  on('[data-delete]', (el) => void onDeleteRoute(Number(el.dataset.delete)));
  on('[data-route-edit]', (el) => openRouteEdit(Number(el.dataset.routeEdit)));
  dialog.querySelectorAll<HTMLElement>('[data-redit-op-del]').forEach((el) =>
    el.addEventListener('click', () => {
      routeEdit?.ops.delete(Number(el.dataset.reditOpDel));
      render();
    }),
  );
  const replan = (id: number, locked: boolean) => {
    const r = saved.find((s) => s.id === id);
    if (!r?.route.steps.length) return;
    routeEdit = null;
    shownRoute = null;
    planner.load(r.id, r.name, locked, r.route);
    message = null;
    fitTo(graph.line(r.route.steps));
    render();
  };
  on('[data-route-replan]', (el) => replan(Number(el.dataset.routeReplan), false));
  on('[data-route-variant]', (el) => replan(Number(el.dataset.routeVariant), true));
  on('[data-any-track]', (el) => {
    planner.toggleAnyTrack(Number(el.dataset.anyTrack));
    render();
  });
  on('[data-truncate]', (el) => {
    planner.truncateAt(Number(el.dataset.truncate));
    afterChange();
  });
  on('[data-goto-sched]', (el) => {
    tab = 'takt';
    routeEdit = null;
    shownRoute = null;
    schedules = null;
    schedView = Number(el.dataset.gotoSched);
    schedEditing = false;
    message = null;
    render();
  });
  on('[data-redit-save]', () => void onSaveRouteEdit());
  qa<HTMLInputElement>('[data-redit-halt]').forEach((el) =>
    el.addEventListener('change', () => {
      if (!routeEdit) return;
      const pos = Number(el.dataset.reditHalt);
      if (el.checked) routeEdit.halts.add(pos);
      else routeEdit.halts.delete(pos);
      const n = dialog.querySelector('[data-redit-count]');
      if (n) n.textContent = String(routeEdit.halts.size);
    }),
  );
  qa<HTMLInputElement>('[data-redit-name]').forEach((el) =>
    el.addEventListener('input', () => {
      if (routeEdit) routeEdit.name = el.value;
    }),
  );
  content.querySelectorAll<HTMLInputElement>('[data-halt]').forEach((el) =>
    el.addEventListener('change', () => {
      planner.toggleHalt(Number(el.dataset.halt));
      render();
    }),
  );
  // Klick auf "Löschen" soll nicht zusätzlich die Anzeige umschalten.
  content.querySelectorAll('[data-delete], [data-route-edit], [data-route-replan], [data-route-variant], [data-goto-sched]').forEach((el) => el.addEventListener('click', (e) => e.stopPropagation()));

  // Option in der Liste auf der Karte hervorheben, solange die Maus darüber ist.
  const hover = (sel: string, source: string, attr: string) =>
    content.querySelectorAll<HTMLElement>(sel).forEach((el) => {
      const id = Number(el.dataset[attr]);
      el.addEventListener('mouseenter', () => {
        map.setFeatureState({ source, id }, { hover: true });
        if (source === 'candidates') highlightOption(id);
      });
      el.addEventListener('mouseleave', () => {
        map.setFeatureState({ source, id }, { hover: false });
        if (source === 'candidates') highlightOption(null);
      });
    });
  hover('[data-option]', 'candidates', 'option');
  hover('[data-halt-choice]', 'zone-halts', 'haltChoice');

  content.querySelector<HTMLFormElement>('#save')?.addEventListener('submit', (e) => {
    e.preventDefault();
    const name = new FormData(e.target as HTMLFormElement).get('name');
    const by = (e as SubmitEvent).submitter as HTMLButtonElement | null;
    void onSave(String(name ?? ''), by?.value === 'variant');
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
const duration = (s: number) => (s < 60 ? `${Math.ceil(s)} s` : `${Math.floor(s / 60)} min ${String(Math.floor(s % 60)).padStart(2, '0')} s`);
const unique = <T,>(a: T[]) => [...new Set(a)];
const eur = (cents: number) => (cents / 100).toLocaleString('de-DE', { style: 'currency', currency: 'EUR' });
const num = (n: number) => Math.round(n).toLocaleString('de-DE');
const presetPrice = (p: { units: string[] }) => p.units.reduce((s, id) => s + (catalog.get(id)?.price ?? 0), 0) * 100;
const esc = (s: string) =>
  s.replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c]!);


// Esc schließt das Detailfenster
document.addEventListener('keydown', (e) => {
  if (document.getElementById('timetable')?.hidden === false) return; // schließt erst der Bildfahrplan
  if (e.key !== 'Escape' || (detailVehicle === null && !accountOpen && schedView === null && !routeEdit)) return;
  accountOpen = false;
  routeEdit = null;
  closeSchedule();
  openDetail(null);
});

/** Güterwagen einer Zusammenstellung, z. B. „6× Silowagen, 4× Rungenwagen“. */
function cargoFacts(us: UnitType[]): string {
  const by = new Map<string, number>();
  for (const u of us) if (u.cargo) by.set(u.cargo, (by.get(u.cargo) ?? 0) + 1);
  if (!by.size) return '';
  const what = [...by].map(([c, n]) => {
    const loads = [...goods.values()].filter((g) => g.cargo === c).map((g) => g.name);
    return `${n}× ${api.CARGO_LABEL[c] ?? c}${loads.length ? ` (${loads.join(', ')})` : ''}`;
  });
  return `Güterwagen: ${what.join(', ')}`;
}

/** Güterkunden erst zeigen, wenn der Güterverkehr freigeschaltet ist. */
function syncFreightVisibility() {
  const show = unlocked('freight');
  if (map.getLayer('freight-stops')) map.setLayoutProperty('freight-stops', 'visibility', show ? 'visible' : 'none');
  if (map.getLayer('freight-nodes')) map.setLayoutProperty('freight-nodes', 'visibility', show ? 'visible' : 'none');
  if (!show && overlay) overlay.freight = [];
}

/** Wie viele Umläufe sind erlaubt? Der erste ab 1.000 Fahrgästen, jeder weitere 10.000 mehr. */
const scheduleLimit = (p: number) => (p < 1000 ? 0 : 1 + Math.floor(p / 10000));
const scheduleThreshold = (n: number) => (n <= 1 ? 1000 : (n - 1) * 10000);

/** Kurzbeschreibung der Betriebszeit, z. B. „ · 22–5 Uhr · Fr, Sa“ (leer = immer). */
function operatingText(from: number, to: number, days: number): string {
  const parts: string[] = [];
  if (!(from === 0 && to === 24) && from !== to) parts.push(`${from}–${to} Uhr`);
  if (days !== ALL_DAYS) {
    if (days === 0x1f) parts.push('Mo–Fr');
    else if (days === 0x60) parts.push('Sa, So');
    else parts.push(WEEKDAYS.filter((_, i) => days & (1 << i)).join(', '));
  }
  return parts.length ? ` · ${parts.join(' · ')}` : '';
}

/** Formularteil Betriebszeit und Wochentage – je nach Freischaltung bedienbar. */
function operatingFormHTML(): string {
  const hours = unlocked('schedule_hours');
  const days = unlocked('schedule_days');
  const opt = (sel: number, max: number, min = 0) =>
    Array.from({ length: max - min + 1 }, (_, i) => i + min)
      .map((h) => `<option value="${h}" ${h === sel ? 'selected' : ''}>${h} Uhr</option>`)
      .join('');
  const hoursHTML = hours
    ? `<label>Betrieb von <select name="hour_from">${opt(draft.hourFrom, 23)}</select></label>
       <label>bis <select name="hour_to">${opt(draft.hourTo, 24, 1)}</select></label>`
    : '<span class="muted">🔒 Betriebszeiten (Freischaltung im Reiter Finanzen)</span>';
  const daysHTML = days
    ? `<input type="hidden" name="days_set" value="1">${WEEKDAYS.map(
        (d, i) => `<label class="check inline"><input type="checkbox" name="day" value="${i}" ${draft.days & (1 << i) ? 'checked' : ''}> ${d}</label>`,
      ).join('')}`
    : '<span class="muted">🔒 Betriebstage (Freischaltung im Reiter Finanzen)</span>';
  return `<div class="row">${hoursHTML}</div>
    ${hours ? '<p class="muted">Bis-Zeit kleiner als Von-Zeit = über Mitternacht (Nachtlinie, z. B. 22–5 Uhr; zählt zum Tag des Beginns). Gleiche Zeiten = ganztags.</p>' : ''}
    <div class="row">${daysHTML}</div>`;
}

/** Seitenfenster des Takt-Reiters schließen (Entwurf verwerfen). */
function closeSchedule() {
  if (schedView === null) return;
  schedView = null;
  schedEditing = false;
  resetDraft();
}

// ── Statistik (Reiter „Statistik“, Fenster mit Verlauf und Tabellen) ─────────
let stats: api.Statistics | null = null;
let statsRange: 'hours' | 'days' = 'hours';
let statsLoadedAt = 0;
let statsLoading = false;
let statsDialogOpen = true; // Fenster mit Verlauf und Tabellen (schließbar, öffnet beim Reiterwechsel wieder)

/** Statistik laden (einmal je Minute bzw. beim Umschalten) und neu zeichnen. */
function ensureStats(force = false) {
  if (statsLoading || (!force && stats && Date.now() - statsLoadedAt < 60000)) return;
  statsLoading = true;
  void api
    .loadStatistics(statsRange)
    .then((s) => {
      stats = s;
      statsLoadedAt = Date.now();
    })
    .catch(() => undefined)
    .finally(() => {
      statsLoading = false;
      if (tab === 'stats') render();
    });
}

function statsPanelHTML(): string {
  ensureStats();
  const panel = statsPanel(stats?.range === statsRange ? stats : null, statsRange);
  return statsDialogOpen ? panel : panel + '<button data-stats-open>Verlauf und Tabellen öffnen</button>';
}

/** Kundenzufriedenheit in der Statusleiste (Klick: Statistik). */
function satChipHTML(): string {
  const s = me?.satisfaction;
  if (!s) return '';
  const lvl = satLevel(s.score);
  const factor = s.factor.toLocaleString('de-DE', { minimumFractionDigits: 2, maximumFractionDigits: 2 });
  const tip = s.no_data
    ? 'Kundenzufriedenheit: noch keine Fahrten (neutral)'
    : `Kundenzufriedenheit ${Math.round(s.score)} (${lvl.label}) – Nachfrage ×${factor}. Klicken: Statistik`;
  return `<button class="sat-chip ${lvl.cls}" data-status-sat title="${esc(tip)}">☺ ${Math.round(s.score)}</button>`;
}

// ── Infrastrukturkasse (Reiter Finanzen) ─────────────────────────────────────
let infra: api.InfraInfo | null = null;
let infraRange: 'hours' | 'days' = 'hours';
let infraLoadedAt = 0;
let infraLoading = false;

function ensureInfra(force = false) {
  if (infraLoading || (!force && infra && Date.now() - infraLoadedAt < 60000)) return;
  infraLoading = true;
  void api
    .loadInfra(infraRange)
    .then((i) => {
      infra = i;
      infraLoadedAt = Date.now();
    })
    .catch(() => undefined)
    .finally(() => {
      infraLoading = false;
      if (tab === 'account') render();
    });
}

function infraSectionHTML(): string {
  ensureInfra();
  return infraHTML(infra && infra.bucket === (infraRange === 'days' ? 24 : 1) ? infra : null, infraRange);
}

// ── Nachrichtenfenster (unten rechts, einklappbar) ───────────────────────────
const newsBox = document.getElementById('news')!;
let newsList: api.News[] = [];
const storedNum = (key: string, fallback: number) => {
  try {
    const v = localStorage.getItem(key);
    return v === null ? fallback : Number(v);
  } catch {
    return fallback;
  }
};
const storeNum = (key: string, v: number) => {
  try {
    localStorage.setItem(key, String(v));
  } catch {
    /* ohne Speicher geht es auch */
  }
};
let newsOpen = storedNum('trainsim.news.open', 1) === 1;
let newsSeen = storedNum('trainsim.news.seen', 0);

function renderNews() {
  if (!me) {
    newsBox.hidden = true;
    return;
  }
  newsBox.hidden = false;
  newsBox.classList.toggle('open', newsOpen);
  newsBox.innerHTML = newsHTML(newsList, newsOpen, newsSeen);
  newsBox.querySelector('[data-news-toggle]')?.addEventListener('click', () => {
    newsOpen = !newsOpen;
    storeNum('trainsim.news.open', newsOpen ? 1 : 0);
    if (!newsOpen) markNewsSeen();
    renderNews();
  });
  newsBox.querySelectorAll<HTMLElement>('[data-news-go]').forEach((el) =>
    el.addEventListener('click', () => {
      const [lon, lat] = el.dataset.newsGo!.split(',').map(Number);
      map.flyTo({ center: [lon, lat], zoom: Math.max(map.getZoom(), 14) });
    }),
  );
}

/** Beim Einklappen gelten alle Meldungen als gelesen. */
function markNewsSeen() {
  const top = newsList[0]?.id ?? 0;
  if (top > newsSeen) {
    newsSeen = top;
    storeNum('trainsim.news.seen', top);
  }
}

async function pollNews() {
  if (!me) return;
  try {
    const list = await api.loadNews();
    const fresh = list[0]?.id ?? 0;
    const known = newsList[0]?.id ?? 0;
    newsList = list;
    if (fresh !== known || newsBox.hidden) renderNews();
  } catch {
    /* später wieder */
  }
}

/**
 * Geometrie für alles, was die Planungskarte gerade zeigt, nachladen und danach neu zeichnen. Bis dahin
 * stehen dort Geraden zwischen den Knoten (Graph.coords).
 */
function requestGeometry() {
  const steps: Step[] = [...planner.steps];
  const shown = saved.find((r) => r.id === shownRoute);
  if (shown) steps.push(...shown.route.steps);
  for (const c of view?.lines ?? []) steps.push(...c.preview);
  if (steps.length && !graph.hasGeometry(steps)) {
    void graph.ensureGeometry(steps).then((loaded) => loaded && renderMap());
  }
}
