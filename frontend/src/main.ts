import { addBasemap, jumpToWorldStart } from './basemap';
import maplibregl, { type GeoJSONSource, type MapMouseEvent } from 'maplibre-gl';
import 'maplibre-gl/dist/maplibre-gl.css';
import './style.css';

import * as api from './api';
import type { LedgerEntry, Me, Quote, RunStatus, SavedRoute, StationInfo, UnitType, Vehicle, WaitingAt } from './api';
import { ServerEvents } from './events';
import { Graph, type LngLat, type Step } from './graph';
import { LiveTrains, placeUnits } from './live';
import { TrainOverlay } from './overlay';
import { Planner, type HaltChoice, type LineChoice, type View } from './planner';
import { satLevel, statsDialogHTML, statsPanelHTML as statsPanel } from './stats';
import { rankingHTML } from './ranking';
import { flowHTML, setFlowHours, setFlowRedraw, setFlowTarget } from './passenger-flow';
import { openTimetable, refreshTimetable, setPlannerHooks } from './timetable';
import { infraHTML, newsHTML } from './infra';
import { clockAt, dialogHead, duration, esc, eur, gameClockAt, setGameAnchor, hoursMinutes, km, num, pct as fmtPct, WEEKDAYS } from './format';
import { LANGS, lang, locale, hasKey, offeredLangs, pageURL, rememberLang, t, type Key, type Lang } from './i18n';
import { OWN } from './colors';
import { delegate, on, onEvent, stopAt } from './actions';
import { app } from './app';
import { cachedRunLoad, fillRunLoad, openPopup, stationPopupHTML } from './popups';
import { opHaltCoord, type RouteEdit, routeEditHTML, toggleOpHaltAt } from './route-edit';
import { addLayers, setPowerFilter } from './map-layers';
import { highlightTarget, tutorialHTML, tutorialStep } from './tutorial';
import { currentHint, hintHTML } from './hints';
import { JOIN_MIN, MAX_PARTS, SPLIT_MIN, coupling, normalizeRows, partLetter, partName, removePart, togglePart } from './fluegel';
import { articulated, type Family, partsFee, partsRebuild, withVehicle } from './parts';
import { freightPopupHTML, FreightFilterControl, setFreightList } from './freight-ui';
import {
  applyCatalogFilter, baseModeLabel, catalog, MODE_LABEL, catalogHTML, catFilter, fitReason, goods, powerInfo, presetFits, presetPrice,
  presets, presetUnlocked, setCatalog, setPriceFactor, specHTML, stripHTML, systemLabel, trainDir, units, unitURL,
} from './catalog-ui';

// Farben der Planer-Optionen: rot, blau, grün, orange, violett, türkis, rosa, senf, braun, hellgrün.
// Ab der 11. Option wiederholen sie sich gestrichelt (siehe optionStyle).
const OPTION_COLORS = ['#e11d48', '#2563eb', '#16a34a', '#ea580c', '#7c3aed', '#0891b2', '#f472b6', '#ca8a04', '#92400e', '#84cc16'];

type Tab = 'fleet' | 'bases' | 'routes' | 'takt' | 'stats' | 'account';

const content = document.getElementById('content')!;

/** Feste Texte der Spielseite (index.html) in der Spielersprache; Links auf die Seiten der Sprache. */
function localizeStatic() {
  document.querySelectorAll<HTMLElement>('[data-i18n]').forEach((el) => (el.textContent = t(el.dataset.i18n as Key)));
  document.querySelectorAll<HTMLAnchorElement>('a[data-page]').forEach((a) => (a.href = pageURL(a.dataset.page as 'help' | 'news' | 'privacy')));
  const ai = document.querySelector<HTMLElement>('[data-ai-notice]');
  if (ai && LANGS[lang()].ai) {
    ai.append(t('lang.aiNotice'));
    ai.hidden = false;
  }
}
localizeStatic();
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
let routeEdit: RouteEdit | null = null;
// Zug im Umbau (vehicleId) bzw. neuer Zug im Editor an einer Basis (baseId, vehicleId = 0)
let editing: { vehicleId: number; units: string[]; baseId?: number } | null = null;
let myPresets: api.PlayerPreset[] | null = null; // eigene Schnellauswahl (null = neu laden)
const trainChecks = new Map<string, string | null | 'loading'>(); // Prüfergebnis je Zusammenstellung (und Basis)
const baseFits = new Map<number, api.BaseFit | 'loading'>(); // was an einer Basis nicht losfahren kann

/** Was an der Basis nicht fahren kann (lädt beim ersten Mal nach und zeichnet dann neu). */
function baseFit(baseId: number | undefined): api.BaseFit | undefined {
  if (!baseId) return undefined;
  const f = baseFits.get(baseId);
  if (f === 'loading') return undefined;
  if (f) return f;
  baseFits.set(baseId, 'loading');
  void api
    .loadBaseFit(baseId)
    .then((r) => baseFits.set(baseId, r))
    .catch(() => baseFits.delete(baseId)) // im Zweifel entscheidet der Server beim Kauf
    .then(() => renderSoon());
  return undefined;
}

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
// Zuglauf ohne Fahrweg, dessen Starthalt es nicht mehr gibt: Der nächste Klick auf einen Halt startet ihn neu.
let pendingRelay: { id: number; name: string; locked: boolean; oldHalts: string[] } | null = null;
let resaleShare = 0.6;
let families = new Map<string, Family>(); // Gelenkfahrzeug-Familien (Umbau mit Teilen)
let partsFeeShare = 0.05;
const quotes = new Map<number, Quote[] | 'loading' | { error: string }>(); // Kostenvoranschläge je Fahrzeug
const coupled = new Map<number, number[]>(); // Flügelzug: angekuppelte Züge je führendem Fahrzeug
/** Fahrt, auf der ein Zug gerade unterwegs ist – auch angekuppelt in einem Flügelzug. */
const runOf = (vehicleId: number) => live.runs.find((r) => r.vehicle_id === vehicleId || !!r.attached?.includes(vehicleId));
let ledger: LedgerEntry[] | null = null;
let unlocks: { passengers: number; unlocks: api.UnlockInfo[] } | null = null;
let schedules: api.Schedule[] | null = null;
const ALL_DAYS = 0x7f; // Wochentage als Bitmaske, Bit 0 = Montag
let draftRoutes: number[] = []; // Umlauf in Arbeit
let schedView: number | 'new' | null = null; // Umlauf im Seitenfenster (oder Neuanlage)
let renderPending = false; // Neuzeichnen aufgeschoben, weil ein Eingabefeld den Fokus hat (renderSoon)
let routeNameTyped: string | null = null; // selbst eingetippter Name eines neuen Zuglaufs (null: Vorschlag)
/** Fehler beim Speichern des Zuglaufs – steht über dem Speichern-Knopf (oben im Panel war er oft
 *  weggescrollt), solange der Plan unverändert ist. */
let saveError: { text: string; plan: string } | null = null;
const planKey = () => `${planner.startNode}|${planner.steps.length}|${[...planner.halts].join(',')}`;
let schedEditing = false; // Seitenfenster zeigt das Formular statt der Details
// übrige Eingaben des Umlauf-Formulars (bleiben beim Neuzeichnen erhalten); id = bearbeiteter Umlauf
let draft = {
  id: null as number | null,
  name: '',
  nameAuto: true, // Name folgt dem Vorschlag (Start – Endhalte), bis jemand selbst einen eintippt
  interval: 60,
  offset: 0,
  vehicles: [] as number[],
  hourFrom: 0,
  hourTo: 24,
  days: ALL_DAYS,
  // Flügelzug: Zahl der Zugteile (1 = gewöhnlicher Umlauf), Teile je Zeile, Teil je Zug
  parts: 1,
  rowParts: [] as number[][],
  vehicleParts: {} as Record<number, number>,
};
const fluegel = () => draft.parts > 1;

/** Alphabetisch nach Name (in der Spielersprache, Zahlen natürlich: „Linie 2“ vor „Linie 10“). */
const byName = (a: { name: string }, b: { name: string }) =>
  a.name.localeCompare(b.name, locale(), { numeric: true, sensitivity: 'base' });

/** Namen aus Halten: „A - B - C“ ohne direkte Wiederholungen. */
const joinStops = (names: (string | undefined)[]) =>
  names.filter((n, i, all): n is string => !!n && n !== all[i - 1]).join(' - ');

/** Namensvorschlag für einen Umlauf: Start, dann der Endhalt jedes Zuglaufs; kehrt der letzte zum
 *  Start zurück, entfällt er („Basis - Endhalt“ statt „Basis - Endhalt - Basis“). */
function scheduleNameSuggestion(): string {
  const routes = draftRoutes.map((id) => saved.find((r) => r.id === id)).filter((r) => !!r);
  if (!routes.length) return '';
  const start = routes[0].halts[0]?.name;
  const ends = routes.map((r) => r.halts.at(-1)?.name);
  if (ends.length > 1 && ends.at(-1) === start) ends.pop();
  return joinStops([start, ...ends]);
}
const draftVehicleParts = () => draft.vehicles.map((id) => Math.min(draft.vehicleParts[id] ?? 0, draft.parts - 1));

/** Eingaben des Umlauf-Formulars in den Entwurf übernehmen (vor dem Neuzeichnen). */
function readDraftForm() {
  const form = qa<HTMLFormElement>('#schedule')[0];
  if (!form) return;
  const f = new FormData(form);
  draft.name = String(f.get('name') ?? '');
  // Takt und Versatz in Stunden + Minuten (gespeichert in Minuten)
  const hm = (name: string) => Number(f.get(`${name}_h`) || 0) * 60 + Number(f.get(`${name}_m`) || 0);
  draft.interval = hm('interval') || draft.interval;
  draft.offset = hm('offset');
  draft.vehicles = f.getAll('vehicle').map(Number);
  for (const id of draft.vehicles) {
    const part = f.get(`vpart_${id}`);
    if (part !== null) draft.vehicleParts[id] = Number(part);
  }
  if (f.has('hour_from')) {
    draft.hourFrom = Number(f.get('hour_from'));
    draft.hourTo = Number(f.get('hour_to'));
  }
  if (f.has('days_set')) draft.days = f.getAll('day').reduce((m, d) => m | (1 << Number(d)), 0);
}

// Umlaufzeit je Auswahl (Zugläufe + Züge) – nur neu abfragen, wenn sich die Auswahl ändert
let cycleCache: { key: string; cycle?: number; parts?: number[]; error?: string } | null = null;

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
  const vparts = draftVehicleParts();
  const key = `${draftRoutes.join(',')}|${vehicles.join(',')}|${fluegel() ? JSON.stringify([draft.rowParts, vparts, draft.interval]) : ''}`;
  if (cycleCache?.key !== key) {
    try {
      const res = fluegel()
        ? await api.checkSchedule(draftRoutes, vehicles, draft.id ?? undefined, draft.rowParts, vparts, draft.interval)
        : await api.checkSchedule(draftRoutes, vehicles, draft.id ?? undefined);
      cycleCache = { key, cycle: res.cycle_min, parts: res.parts_cycle_min, error: res.error };
    } catch {
      return;
    }
  }
  if (cycleCache.error) {
    el.innerHTML = `<p class="warn">${esc(cycleCache.error)}</p>`;
    return;
  }
  if (cycleCache.parts) {
    // Flügelzug: je Zugteil eigener Pool
    const lines = cycleCache.parts.map((cyc, j) => {
      const need = Math.max(1, Math.ceil(cyc / Math.max(1, draft.interval)));
      const have = vparts.filter((p) => p === j).length;
      return { ok: have >= need, text: t('sched.cycleParts', { part: partName(j), time: hoursMinutes(cyc), trains: t('common.trains', { n: need }), have }) };
    });
    const ok = lines.every((l) => l.ok);
    el.innerHTML = `<p class="${ok ? 'ok' : 'warn'}">${lines.map((l) => l.text).join('<br>')}${ok ? '' : `<br>${t('sched.cannotSave')}`}</p>`;
    return;
  }
  if (cycleCache.cycle === undefined) {
    el.innerHTML = '';
    return;
  }
  const need = Math.max(1, Math.ceil(cycleCache.cycle / Math.max(1, draft.interval)));
  const enough = vehicles.length >= need;
  el.innerHTML = `<p class="${enough ? 'ok' : 'warn'}">${t('sched.cycle', { time: hoursMinutes(cycleCache.cycle), interval: hoursMinutes(draft.interval), trains: t('common.trains', { n: need }), have: vehicles.length })}${enough ? '' : ` ${t('sched.cannotSave')}`}</p>`;
}

function resetDraft() {
  qa('#schedule')[0]?.remove(); // altes Formular nicht beim nächsten Zeichnen wieder einlesen
  draft = {
    id: null, name: '', nameAuto: true, interval: 60, offset: 0, vehicles: [], hourFrom: 0, hourTo: 24, days: ALL_DAYS,
    parts: 1, rowParts: [], vehicleParts: {},
  };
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
// Beim Besuch einmal: Neuigkeiten seit dem letzten Besuch und ruhende Umläufe
let welcomeOpen = false;
let welcomeShown = false;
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
  if (welcomeOpen && me) {
    dialog.hidden = false;
    dialog.innerHTML = welcomeHTML(me);
    return;
  }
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
    dialog.innerHTML = routeEditHTML(routeEdit, saved.find((s) => s.id === routeEdit!.id));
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

const SUSPEND_REASON: Record<string, string> = {
  inactive: t('welcome.inactive'),
  network: t('welcome.network'),
  conflict: t('welcome.conflict'),
};

/** Echte Restzeit grob: „5 h“, „40 min“. */
const realLeft = (s: number) => (s >= 3600 ? `${Math.ceil(s / 3600)} h` : `${Math.max(1, Math.ceil(s / 60))} min`);

/** Trassenkonflikte des Spielers je Umlauf. */
const conflictsOf = (id: number) => (me?.conflicts ?? []).filter((c) => c.schedule_id === id);

/** Vorschlag für die Startminute je Umlauf (undefined = noch nicht gefragt, 'loading' = wird gerechnet). */
const shiftSuggestion = new Map<number, number | null | 'loading'>();

/** Ein Trassenkonflikt in Worten: wer wartet, wie lange, wer Vorrang hat, was droht. */
function conflictText(c: api.ScheduleConflict): string {
  const other = c.own ? t('conflict.ownOther', { name: esc(c.other_name) }) : t('conflict.other', { name: esc(c.other_name), player: esc(c.other_player) });
  const p = { route: esc(c.route), time: clockAt(c.game_time), n: Math.round(c.wait_s / 60), other };
  let text = c.waiting ? t('conflict.youWait', p) : t('conflict.theyWait', p);
  if (c.own) text += ` ${t('conflict.own')}`;
  else if (c.checking) text += ` ${t('conflict.checking')}`;
  else if (c.exempt) text += ` ${t('conflict.exempt')}`;
  else if (c.stage === 'surcharge') text += ` ${t('conflict.surcharge', { left: realLeft(c.next_in ?? 0) })}`;
  else text += ` ${t('conflict.deadline', { left: realLeft(c.next_in ?? 0) })}`;
  return text;
}

/** Vorschlag für die Startminute holen; der Server sucht im Hintergrund – so lange alle 3 s nachfragen
 * (höchstens 2 Minuten). */
async function askShift(id: number, tries = 0) {
  try {
    const r = await api.conflictShift(id);
    if (!r.ready && tries < 40) {
      setTimeout(() => void askShift(id, tries + 1), 3000);
      return;
    }
    shiftSuggestion.set(id, r.ready ? (r.minutes ?? null) : null);
  } catch {
    shiftSuggestion.set(id, null);
  }
  renderSoon();
}

/** Konflikte im Umlauf: Erklärung, Bildfahrplan oder Vorschlag für die Startminute. */
function conflictBoxHTML(s: api.Schedule, m: Me): string {
  const list = conflictsOf(s.id);
  if (!list.length) return '';
  const checking = list.every((c) => c.checking);
  let sug = shiftSuggestion.get(s.id);
  if (sug === undefined && !checking) {
    shiftSuggestion.set(s.id, 'loading');
    sug = 'loading';
    void askShift(s.id);
  }
  const timetable = m.progress.unlocked.includes('timetable');
  const fix = checking
    ? ''
    : sug === 'loading'
      ? `<p class="muted">${t('conflict.searching')}</p>`
      : typeof sug === 'number'
        ? `<div class="row"><button data-conflict-shift="${s.id}:${sug}">${t('conflict.shift', { n: sug > 0 ? `+${sug}` : String(sug) })}</button></div>`
        : `<p class="muted">${timetable ? t('conflict.noShift') : t('conflict.noShiftNoGraph')}</p>`;
  return `<div class="conflict-box"><h2>⚠ ${t('conflict.title')}</h2>
    ${list.map((c) => `<p>${conflictText(c)}</p>`).join('')}
    <p class="muted">${t('conflict.why')}</p>${fix}</div>`;
}

/** Beim Besuch: ruhende Umläufe (mit „alle aktivieren“) und Neuigkeiten seit dem letzten Besuch. */
function welcomeHTML(m: api.Me): string {
  const sus = m.suspended ?? [];
  const notes = m.release?.unseen ?? [];
  const title = sus.some((x) => x.reason === 'inactive') ? t('welcome.back') : t('welcome.newSince');
  let html = dialogHead(title, undefined, 'data-welcome-close');
  if (sus.length) {
    html += `<h2>${t('welcome.suspended')}</h2>
      <p class="muted">${t('welcome.suspendedNote')}</p>
      <ul>${sus.map((x) => `<li><b>${esc(x.name)}</b><br><span class="muted">${esc(x.note || SUSPEND_REASON[x.reason] || '')}</span></li>`).join('')}</ul>
      <div class="row"><button data-resume-all>${t('welcome.resumeAll')}</button></div>`;
  }
  const fresh = (m.conflicts ?? []).filter((c) => c.new);
  if (fresh.length) {
    html += `<h2>⚠ ${t('welcome.conflicts')}</h2>
      <p class="muted">${t('conflict.why')}</p>
      <ul>${fresh.map((c) => `<li><b>${esc(c.name)}</b><br><span class="muted">${conflictText(c)}</span></li>`).join('')}</ul>
      <p class="muted">${t('welcome.conflictsHow')}</p>`;
  }
  if (notes.length) {
    if (sus.length || fresh.length) html += `<h2>${t('welcome.news')}</h2>`;
    html += notes.map(releaseNoteHTML).join('');
  }
  return `${html}<div class="row"><button data-welcome-close>${t('common.ok')}</button>
    <a href="${pageURL('news')}" target="_blank" rel="noopener">${t('welcome.allNews')}</a></div>`;
}

function releaseNoteHTML(n: api.ReleaseNote): string {
  const date = new Date(n.date).toLocaleDateString(locale(), { day: 'numeric', month: 'long', year: 'numeric' });
  const badge: Record<string, string> = { neu: 'badge', 'geändert': 'badge warn', behoben: 'badge' };
  const en = lang() === 'en'; // Release-Notes gibt es auf Deutsch und Englisch (internal/release)
  const title = en && n.title_en ? n.title_en : n.title;
  return `<div class="release-note"><b>${esc(title)}</b> <span class="muted">${date} · ${esc(n.version)}</span>
    <ul>${n.items.map((it) => `<li><span class="${badge[it.kind] ?? 'badge'}">${esc(t(`rel.${it.kind}`))}</span> ${esc(en && it.text_en ? it.text_en : it.text)}</li>`).join('')}</ul></div>`;
}

function closeWelcome() {
  welcomeOpen = false;
  if (me?.release?.unseen.length) {
    me.release.unseen = [];
    void api.markReleaseSeen().catch(() => {}); // im Zweifel erscheinen sie beim nächsten Besuch noch einmal
  }
  render();
}

/** Ruhende Umläufe wieder aktivieren; was noch nicht fahrbar ist, bleibt mit Begründung stehen. */
async function resumeAll() {
  const failed: string[] = [];
  for (const x of me?.suspended ?? []) {
    try {
      await api.setScheduleActive(x.id, true);
    } catch (e) {
      failed.push(`${x.name}: ${e instanceof Error ? e.message : e}`);
    }
  }
  schedules = null;
  await refreshMe();
  if (failed.length) message = { text: t('welcome.notResumed', { list: failed.join(' · ') }), error: true };
  else message = { text: t('welcome.resumed') };
  if (!me?.release?.unseen.length) welcomeOpen = false;
  render();
}

// ── Sprache (i18n, docs/spielkonzept.md 11f) ────────────────────────────────

/** Auswahl der Sprache; bei KI-Übersetzung mit Hinweis in der Sprache selbst. */
function langPickerHTML(): string {
  const langs = offeredLangs(import.meta.env.DEV || !!me?.dev_mode);
  if (langs.length < 2) return '';
  const opts = langs
    .map((l) => `<option value="${l}"${l === lang() ? ' selected' : ''}>${esc(LANGS[l].label)}${LANGS[l].ready ? '' : ` ${esc(t('lang.unfinished'))}`}</option>`)
    .join('');
  return `<label class="check">${esc(t('lang.choose'))}: <select data-lang>${opts}</select></label>
    ${LANGS[lang()].ai ? `<p class="muted">${esc(t('lang.aiNotice'))}</p>` : ''}`;
}

/** Sprache wechseln: im Browser und (angemeldet) am Konto merken, dann neu laden. */
async function changeLang(l: Lang) {
  if (me) await api.setLang(l).catch((e) => console.warn(e));
  if (rememberLang(l)) location.reload();
}

/** Nach /api/me: Die am Konto gespeicherte Sprache gilt auf allen Geräten; ohne gespeicherte die aktuelle merken. */
function syncLang() {
  const saved = me?.player.lang;
  if (!saved) {
    void api.setLang(lang()).catch((e) => console.warn(e));
    if (me) me.player.lang = lang();
  } else if (saved in LANGS && rememberLang(saved as Lang)) location.reload();
}

function accountPageHTML(): string {
  const head = dialogHead(t('acct.heading'));
  if (!account) {
    void api.loadAccount().then((a) => {
      account = a;
      if (accountOpen) renderSoon();
    });
    return `${head}<p class="muted">${t('common.loading')}</p>`;
  }
  const p = account.player;
  const s = account.stats;
  const since = new Date(p.created_at).toLocaleDateString(locale(), { day: '2-digit', month: 'long', year: 'numeric' });
  return `${head}
    <p><b>${esc(p.name)}</b><br><span class="muted">${t('acct.since', { date: since })}</span>${
       me?.world ? `<br><span class="muted">${t('acct.world', { name: esc(lang() === 'en' && me.world.name_en ? me.world.name_en : me.world.name) })}</span>` : ''
     }</p>
    <table class="stats">
      <tr><td>${t('acct.balance')}</td><td>${eur(p.money)}</td></tr>
      <tr><td>${t('acct.runs')}</td><td>${num(s.runs)}</td></tr>
      <tr><td>${t('acct.passengers')}</td><td>${num(s.passengers)}</td></tr>
      <tr><td>${t('acct.revenue')}</td><td>${eur(s.revenue)}</td></tr>
      <tr><td>${t('acct.trainsBases')}</td><td>${s.vehicles} · ${s.bases}</td></tr>
      <tr><td>${t('acct.routesScheds')}</td><td>${s.routes} · ${s.schedules}</td></tr>
    </table>
    <h2>${t('acct.login')}</h2>
    <p class="muted">${t('acct.loginNote')}</p>
    <table class="stats">${account.providers
      .map((pr) =>
        account!.linked.includes(pr.key)
          ? `<tr><td>${providerLogo(pr.key)}${esc(pr.label)}</td><td>${t('acct.linked')}${
              account!.linked.length > 1 ? ` · <button class="link" data-unlink="${esc(pr.key)}">${t('acct.unlink')}</button>` : ''
            }</td></tr>`
          : `<tr><td>${providerLogo(pr.key)}${esc(pr.label)}</td><td><a href="${api.loginURL(pr.key, true)}">${t('acct.link')}</a></td></tr>`,
      )
      .join('')}</table>
    ${langPickerHTML() ? `<h2>${esc(t('lang.heading'))}</h2>${langPickerHTML()}` : ''}
    <h2>Tutorial</h2>
    <p class="muted">${me?.tutorial?.state === 'done' ? t('acct.tutDone') : me?.tutorial?.state ? t('acct.tutHidden') : t('acct.tutRunning')}
      ${me?.tutorial?.rewarded ? '' : t('acct.tutBonus')}</p>
    <div class="row">${me?.tutorial?.state ? `<button data-tut-restart>${t('acct.tutRestart')}</button>` : ''}
      ${me?.tutorial?.hints?.length ? `<button data-hints-reset title="${t('acct.hintsResetTip')}">${t('acct.hintsReset')}</button>` : ''}</div>
    <h2>${t('acct.delete')}</h2>
    <p class="muted">${t('acct.deleteNote')}${me?.world ? ` ${t('acct.deleteWorld')}` : ''}</p>
    <label class="check">${t('acct.deleteConfirm')}
      <input data-delete-confirm autocomplete="off" placeholder="${esc(p.name)}"></label>
    <div class="row"><button class="danger" data-account-delete disabled>${t('acct.deleteFinal')}</button></div>`;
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
  center: [11.03, 50.98], // bis /api/world/start antwortet (Welten außerhalb Deutschlands: WORLD_START)
  zoom: 10,
  hash: true,
  // Hintergrundkarte kommt nach dem Laden dazu (basemap.ts), darüber die Spielebenen
  style: { version: 8, sources: {}, layers: [] },
});
Object.assign(app, { map, goods, setData, fitTo, render, unlocked: (id?: string) => unlocked(id) });
map.addControl(new maplibregl.NavigationControl(), 'top-right');
map.addControl(new maplibregl.ScaleControl(), 'bottom-right');
jumpToWorldStart(map);

// ── Start ────────────────────────────────────────────────────────────────────

// Alles, was nicht vom Netz abhängt, parallel zum (mit ganz Deutschland großen) Netz laden:
// Hintergrundkarte, Fahrzeugkatalog samt Bildern, Spielerdaten.
const basemapReady = new Promise((resolve) => map.on('load', resolve)).then(() => addBasemap(map));
const catalogReady = api.loadUnits().then(async (cat) => {
  setCatalog(cat);
  resaleShare = cat.resale_share ?? resaleShare;
  families = new Map((cat.families ?? []).map((f) => [f.id, f]));
  partsFeeShare = cat.parts_fee_share ?? partsFeeShare;
  await loadUnitImages();
  retryUnitImages();
});
const meRequest = api.loadMe();
meRequest.catch(() => {}); // ohne Sitzung: erst unten behandelt

Promise.all([loadNetworkData(), basemapReady, catalogReady])
  .then(async () => {
    setupMap();
    registerActions();
    delegate(content);
    delegate(dialog);
    await refreshMe(meRequest).catch(() => {}); // ohne gültige Sitzung: Anmeldeseite
    if (!me) await loadAuthState();
    cleanAuthParams();
    await refreshRuns();
    if (me) await loadSaved();
    render();
    setInterval(() => {
      updateCountdowns();
      flushPendingRender();
    }, 1000);
    // Alle 10 s Güterkunden und – ohne Push-Kanal, sonst alle 60 s zur Sicherheit – der Kontostand;
    // alle 5 min alle Fahrten zum Abgleich. Neue und neu geplante Fahrten kommen einzeln (onRunStatus).
    serverEvents.start();
    let slowRound = 0;
    setInterval(() => {
      if (++slowRound % 30 === 0) void poll();
      else {
        if (!serverEvents.connected || slowRound % 6 === 0) void refreshMe().catch(() => {});
        void refreshFreight();
      }
    }, 10000);
    setInterval(() => void pollStatus(), 2000);
    // Nur im Entwicklungsmodus: Zugriff für Browser-Konsole und automatische Tests.
    if (import.meta.env.DEV) Object.assign(window, { __dev: { map, graph, planner, live, placeUnits, catalog, overlay } });
  })
  .catch((err) => {
    console.error(err);
    content.innerHTML = `<p class="error">${t('app.netFailed', { err: esc(String(err)) })}</p>`;
  });

async function loadNetworkData() {
  // Netz in Kacheln (cmd/server/nettiles.go): beim Start nur der Netzstand, alles Weitere bei Bedarf
  graph = app.graph = await Graph.open();
  graph.onVersionChange = () => location.reload(); // neuer Import: Kacheln passen nicht mehr zusammen
  planner = new Planner(graph);
  live = new LiveTrains(graph);
}

/** Eigene Zugläufe laden – samt Netz-Kacheln entlang ihrer Fahrwege (Halte, Bereiche). */
async function loadSaved() {
  const list = await api.listRoutes();
  await graph.ensureSteps(list.flatMap((r) => r.route.steps)).catch((e) => console.warn(e));
  saved = [...list].sort(byName);
}

/** Beim Zeichnen bemerkte, noch fehlende Netz-Kacheln laden und dann neu zeichnen. */
function loadMissingTiles() {
  const keys = graph.takeMissing();
  if (keys.length) void graph.ensureTiles(keys).then((fresh) => fresh && renderSoon());
}

/** Eine Draufsicht (SVG) laden und mit PPM Pixeln je Meter rastern; false, wenn das Laden scheitert. */
function loadUnitImage(u: UnitType): Promise<boolean> {
  return new Promise((resolve) => {
    const img = new Image();
    img.onload = () => {
      const w = Math.round(u.length_m * PPM);
      const h = Math.round(u.width_m * PPM);
      const canvas = document.createElement('canvas');
      canvas.width = w;
      canvas.height = h;
      canvas.getContext('2d')!.drawImage(img, 0, 0, w, h);
      unitImages.set(u.image, canvas);
      resolve(true);
    };
    img.onerror = () => resolve(false);
    img.src = unitURL(u.image);
  });
}

const IMAGE_PARALLEL = 6; // gleichzeitige Bildanfragen – der Server begrenzt Verbindungen je Adresse
const IMAGE_RETRY_MS = 20000; // fehlgeschlagene Bilder so oft erneut versuchen (sonst graue Kästen)
let imagesLoading = false;

/** Alle noch fehlenden Draufsichten laden, höchstens IMAGE_PARALLEL zugleich. Scheitert eins (Server
 *  kurz überlastet, Verbindungslimit, Neustart), bleibt es fehlend und kommt beim nächsten Versuch
 *  wieder dran – vorher blieb der Typ bis zum Neuladen der Seite ein grauer Kasten. */
async function loadUnitImages() {
  if (imagesLoading) return;
  imagesLoading = true;
  try {
    const seen = new Set<string>();
    const todo = units.filter((u) => !unitImages.has(u.image) && !seen.has(u.image) && seen.add(u.image));
    let next = 0;
    const worker = async () => {
      while (next < todo.length) await loadUnitImage(todo[next++]);
    };
    await Promise.all(Array.from({ length: Math.min(IMAGE_PARALLEL, todo.length) }, worker));
  } finally {
    imagesLoading = false;
  }
}

/** Fehlende Draufsichten regelmäßig nachladen (nur wenn welche fehlen). */
function retryUnitImages() {
  setInterval(() => {
    if (units.some((u) => !unitImages.has(u.image))) void loadUnitImages().then(() => map.triggerRepaint());
  }, IMAGE_RETRY_MS);
}

/** Logo eines Anmelde-Anbieters (lokal ausgeliefert, offizielle Datei, unverändert). */
const providerLogo = (key: string, cls = 'provider-logo') =>
  `<img${cls ? ` class="${cls}"` : ''} src="${import.meta.env.BASE_URL}auth/${encodeURIComponent(key)}.svg" alt="">`;

// Anmeldung: angebotene Anbieter und angefangene Erstanmeldung (nach der Rückkehr vom Anbieter).
let authList: api.AuthProvider[] | null = null;
let signupPending: api.AuthProvider | null = null;

/** Fehler der Anmeldung: Der Server schickt einen Code (auth.*) und den Namen des Anbieters. */
function authErrorText(q: URLSearchParams): string {
  const code = q.get('auth_error') ?? '';
  return code && hasKey(code) ? t(code, { provider: q.get('provider') ?? '' }) : code;
}

/** Rückkehr vom Anbieter auswerten (?signup=1, ?auth_error=…, ?linked=…) und die Adresse aufräumen. */
async function loadAuthState() {
  const q = new URLSearchParams(location.search);
  const err = authErrorText(q);
  if (err) message = { text: err, error: true };
  authList = await api.authProviders().catch(() => []);
  signupPending = q.has('signup') ? await api.authPending().catch((e: Error) => {
    message = { text: e.message, error: true };
    return null;
  }) : null;
}

function cleanAuthParams() {
  const q = new URLSearchParams(location.search);
  if (!['signup', 'auth_error', 'linked'].some((k) => q.has(k))) return;
  const linked = q.get('linked');
  if (linked && me) {
    message = { text: t('auth.linked') };
    accountOpen = true;
  } else if (q.get('auth_error') && me) message = { text: authErrorText(q), error: true };
  history.replaceState(null, '', location.pathname + location.hash);
}

let meAsked = 0; // laufende Nummer der /api/me-Anfragen
let meShown = 0; // Nummer der Antwort, die gerade in me steht

async function refreshMe(pending?: ReturnType<typeof api.loadMe>) {
  const n = ++meAsked;
  const fresh = await (pending ?? api.loadMe());
  // Eine Antwort, die vor einer neueren angefragt wurde, kommt manchmal später an (Abfrage im
  // Hintergrund während eines Kaufs) – sie würde den frischen Stand überschreiben, etwa einen eben
  // duplizierten Zug wieder verschwinden lassen.
  if (n < meShown) return;
  meShown = n;
  me = fresh;
  syncLang();
  setPriceFactor(me.price_factor);
  clock = { game: me.game_time, real: Date.now(), speed: me.game_speed };
  setGameAnchor(clock.game, clock.real, clock.speed);
  if (!welcomeShown && (me.release?.unseen.length || me.suspended?.length || me.conflicts?.some((c) => c.new))) {
    welcomeShown = true; // einmal je Besuch – geschlossen bleibt geschlossen
    welcomeOpen = true;
  }
  // Netz um die eigenen Basen (Halteposition, Bereich)
  await graph.ensureNodes(me.bases.flatMap((b) => (b.stop_node ? [b.stop_node] : []))).catch((e) => console.warn(e));
  updateTutorial();
  updateHint();
}

/** Hinweise beim ersten Mal: schon gezeigte (Server + in dieser Sitzung bestätigte). */
const seenHints = new Set<string>();
let shownHint = '';

function hintNow() {
  if (!me) return undefined;
  for (const k of me.tutorial?.hints ?? []) seenHints.add(k);
  const own = live.runs.filter((r) => r.player_id === me!.player.id);
  return currentHint(
    {
      tab: accountOpen ? 'account' : tab,
      planning: planner.started,
      inZone: !!view && 'zone' in view,
      editing: !!editing,
      broken: ownBroken().length,
      waiting: own.some((r) => (r.profile.waits ?? []).some((w) => w.by !== undefined)),
      unlocked: me.progress.unlocked,
      money: me.player.money,
      hasBases: me.bases.length > 0,
      tutorial: tutStep() >= 0,
    },
    seenHints,
  );
}

/** Nur die Hinweis-Karte austauschen, wenn ein anderer Hinweis passt (Störungen kommen ohne render). */
function updateHint() {
  const h = hintNow();
  if ((h?.key ?? '') === shownHint) return;
  shownHint = h?.key ?? '';
  const el = document.getElementById('hint');
  if (el) el.outerHTML = hintHTML(h);
  else if (h) (document.getElementById('tutorial') ?? content.querySelector('nav.tabs'))?.insertAdjacentHTML('afterend', hintHTML(h));
}

function dismissHint(key: string) {
  seenHints.add(key);
  void api.tutorialAction('hint', key).catch(() => {}); // im Zweifel erscheint er später noch einmal
  updateHint();
}

/** Tutorial „Erste Schritte“: aktueller Schritt (-1 = aus). */
const tutStep = () => (me ? tutorialStep(me, saved) : -1);
let shownTutStep = -1;

/** Nur die Tutorial-Karte neu zeichnen, wenn sich der Schritt geändert hat – ohne das ganze Panel
 *  (z. B. beim Planen im Reiter Zugläufe). */
function updateTutorial() {
  const step = tutStep();
  if (step === shownTutStep) return;
  shownTutStep = step;
  const el = document.getElementById('tutorial');
  if (el) el.outerHTML = tutorialHTML(step, !me?.tutorial?.rewarded);
  else if (step >= 0) content.querySelector('nav.tabs')?.insertAdjacentHTML('afterend', tutorialHTML(step, !me?.tutorial?.rewarded));
  highlightTarget(document, step);
}

async function onTutorial(action: 'done' | 'skip' | 'restart' | 'hints_reset') {
  try {
    const res = await api.tutorialAction(action);
    if (action === 'done')
      message = { text: res.rewarded ? t('tut.doneReward', { amount: eur(res.amount) }) : t('tut.doneNoReward') };
    if (action === 'restart') {
      accountOpen = false;
      tab = 'fleet';
    }
    await refreshMe();
    ledger = null;
  } catch (err) {
    message = { text: (err as Error).message, error: true };
  }
  render();
}

/** Fahrten laden – alle (ids leer) oder nur die genannten (neu gestartete, neu geplante). Alle Fahrten samt
 *  Fahrkurve sind mehrere MB: Sie bei jeder Änderung irgendwo im Netz neu einzulesen, ließ die Animation
 *  ruckeln. Daher vollständig nur beim Start, nach eigenen Aktionen und selten zum Abgleich. */
async function refreshRuns(ids?: number[]) {
  if (ids && !ids.length) return;
  const [res, waiting] = await Promise.all([api.loadRuns(ids), ids ? null : api.loadWaiting().catch(() => null)]);
  // Gleisstücke und Geometrie der fahrenden Züge vorher laden (der Zug fährt die echte Linie, nicht die Gerade)
  await graph.ensurePaths(res.runs.flatMap((r) => r.route.steps.map((s) => s.path)));
  await graph.ensureGeometry(res.runs.flatMap((r) => r.route.steps));
  // Die Uhr misst mit den Zeiten der Anfrage selbst – das Nachladen der Geometrie oben zählt nicht mit.
  if (ids) live.merge(res.runs, ids, res.server_time, res.game_speed, res.sent, res.received);
  else live.update(res.runs, res.server_time, res.game_speed, res.sent, res.received);
  if (!ids) void refreshFreight();
  if (waiting && overlay) {
    overlay.waiting = waiting.map((w) => ({ coord: [w.lon, w.lat] as LngLat, n: w.n }));
    map.triggerRepaint();
  }
}

/** Güterkunden (Karte und Warenfilter) – eigener, langsamer Takt (refreshSlow). */
async function refreshFreight() {
  const freight = await api.loadFreightCustomers().catch(() => null);
  if (freight && overlay) {
    setFreightList(freight);
    setData(
      'freight-nodes',
      !unlocked('freight')
        ? []
        : freight
            .filter((c) => c.kind)
            .map((c) => ({ type: 'Feature', geometry: { type: 'Point', coordinates: [c.lon, c.lat] }, properties: { kind: c.kind } })),
    );
  }
}

let statusRound = 0;
let statusBusy = false;
let nextStatus: RunStatus[] | null = null;

/** Push-Kanal (events.ts): Stand der Fahrten, Wartende, Kontostand und Nachrichten kommen vom Server.
 *  Ohne Verbindung fragt pollStatus selbst ab. */
const serverEvents = new ServerEvents({
  runs: (status) => onRunStatus(status),
  waiting: (list) => showWaiting(list),
  revenue: (byRun) => {
    for (const r of live.runs) if (byRun[r.id] !== undefined) r.revenue = byRun[r.id];
    updateCountdowns();
  },
  me: () => void refreshMeSoon(),
  news: () => void pollNews(),
});

function showWaiting(list: WaitingAt[]) {
  if (!overlay) return;
  overlay.waiting = list.map((w) => ({ coord: [w.lon, w.lat] as LngLat, n: w.n }));
  map.triggerRepaint();
}

let meTimer: number | undefined;
/** Kontostand nachladen, gebündelt: Bei vielen Halten kurz nacheinander nur einmal. */
function refreshMeSoon() {
  if (!me || meTimer) return;
  meTimer = window.setTimeout(() => {
    meTimer = undefined;
    void refreshMe().catch(() => {});
  }, 500);
}

/** Alle 2 s, wenn der Push-Kanal nicht steht: Besetzung und Störungen; alle 4 s die Wartenden,
 *  alle 30 s die Nachrichten. */
let guestRound = 0;
async function pollStatus() {
  if (serverEvents.connected || statusBusy) return;
  // Zuschauer ohne Push-Kanal (Server voll, cmd/server/events.go eventMaxGuests): nur alle 20 s
  if (!me && guestRound++ % 10 !== 0) return;
  try {
    const status = await api.loadRunStatus();
    if (statusRound % 15 === 0) void pollNews();
    if (statusRound++ % 2 === 0) showWaiting(await api.loadWaiting());
    onRunStatus(status);
  } catch {
    /* Server kurz nicht erreichbar */
  }
}

/** Neuer Stand aller Fahrten (Push oder Abfrage). Während einer noch läuft, gilt danach nur der neueste. */
function onRunStatus(status: RunStatus[]) {
  nextStatus = status;
  if (statusBusy) return;
  statusBusy = true;
  void (async () => {
    try {
      while (nextStatus) {
        const s = nextStatus;
        nextStatus = null;
        await applyStatus(s);
      }
    } finally {
      statusBusy = false;
    }
  })();
}

/** Besetzung und Störungen übernehmen; neue und neu geplante Fahrten einzeln nachladen. */
async function applyStatus(status: RunStatus[]) {
  try {
    const brokenBefore = ownBroken().length;
    const ownBefore = ownRunIds(); // vor patch: beendete eigene Fahrten fallen dort schon weg
    const change = live.patch(status);
    if (change.fetch.length || change.ended) await poll(change.fetch, ownBefore);
    checkNewBreakdowns();
    renderStatus();
    updateHint();
    map.triggerRepaint();
    if (ownBroken().length !== brokenBefore && tab === 'fleet' && !editing) renderSoon();
    else {
      updateCountdowns();
      fillLoadDetails();
    }
  } catch {
    /* Server kurz nicht erreichbar */
  }
}

/** Fahrgastlisten im Zugdetail füllen – neu geladen wird nur, wenn sich die Besetzung geändert hat,
 *  also an einem Halt. */
function fillLoadDetails() {
  qa('[data-load-detail]').forEach((el) => {
    const id = Number((el as HTMLElement).dataset.loadDetail);
    const run = live.runs.find((r) => r.id === id);
    void fillRunLoad(el, id, run ? `${run.on_board}|${run.wagons}` : undefined);
  });
}

/** Eigene laufende Fahrten. Nur sie zählen beim Neuaufbau: Panel und Detailfenster zeigen keine fremden,
 *  und deren Starts und Ankünfte (ständig, irgendwo im Netz) sollen das offene Fenster nicht neu aufbauen. */
const ownRunIds = () => new Set(live.runs.filter((r) => r.player_id === me?.player.id).map((r) => r.id));

/** Fahrten aller Spieler und eigener Stand (Ankünfte). ids: nur diese Fahrten nachladen (pollStatus);
 *  ohne: alle (Abgleich). */
async function poll(ids?: number[], ownBefore?: Set<number>) {
  try {
    const before = ownBefore ?? ownRunIds();
    await refreshRuns(ids);
    const after = ownRunIds();
    const changed = before.size !== after.size || [...before].some((id) => !after.has(id));
    if (me) {
      // Einnahmen kommen Halt für Halt – Kontostand daher immer auffrischen.
      await refreshMe();
      if (changed && tab !== 'routes' && !editing) {
        quotes.clear();
        renderSoon();
      } else {
        updateCountdowns();
        fillLoadDetails();
      }
    }
  } catch {
    /* Server kurz nicht erreichbar – beim nächsten Mal wieder */
  }
}

/** Kartenebenen anlegen, Zug-Overlay und Warenfilter dazu, Ereignisse binden. */
function setupMap() {
  addLayers(map, graph.version);
  // Fahrende Züge: eigene Zeichenfläche über der Karte (siehe overlay.ts)
  overlay = app.overlay = new TrainOverlay(map, live, catalog, unitImages, () => me?.player.id, followStep);

  map.addControl(new FreightFilterControl(), 'top-right');
  map.on('mousemove', 'candidates', (e) => highlightOption(e.features?.[0]?.properties?.option ?? null));
  map.on('mouseleave', 'candidates', () => highlightOption(null));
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

// ── Interaktion auf der Karte ────────────────────────────────────────────────

function onMapClick(e: MapMouseEvent) {
  const pad = 6;
  const box: [maplibregl.PointLike, maplibregl.PointLike] = [
    [e.point.x - pad, e.point.y - pad],
    [e.point.x + pad, e.point.y + pad],
  ];
  const train = overlay.hitTest(e.point.x, e.point.y);
  if (train !== null) return showTrainPopup(train, e.lngLat);
  if (tab === 'routes' && routeEdit && !planner.started) {
    const ed = routeEdit;
    if (toggleOpHaltAt(ed, saved.find((s) => s.id === ed.id), e.point)) return render();
  }

  if (pickingBase || tab !== 'routes' || !me) {
    // Außerhalb der Planung: Bahnhofsinfo (Größe, Wartende, Preis einer Basis) bzw. Güterkunde
    const stop = map.queryRenderedFeatures(box, { layers: ['stops', 'freight-stops'] })[0];
    if (stop) void showStationPopup(stop.properties.node, e.lngLat);
    return;
  }

  if (!planner.started) {
    const stop = map.queryRenderedFeatures(box, { layers: ['stops', 'freight-stops'] })[0];
    if (stop) {
      const node = stop.properties.node as number;
      // Netz rund um den Halt laden, bevor geplant wird
      void graph
        .ensureNodes([node])
        .then(() => graph.ensureAround(e.lngLat.lng, e.lngLat.lat))
        .then(() => {
          if (planner.started || !graph.stopAt(node)) return;
          planner.start(node);
          if (pendingRelay) planner.editing = { ...pendingRelay };
          pendingRelay = null;
          message = null;
          render();
        });
    }
    return;
  }
  const halt = map.queryRenderedFeatures(box, { layers: ['zone-halts'] })[0];
  if (halt) return chooseHalt(halt.properties.choice, true);
  const cand = map.queryRenderedFeatures(box, { layers: ['candidates'] })[0];
  if (cand) chooseLine(cand.properties.option);
}

function showTrainPopup(runId: number, at: maplibregl.LngLat) {
  const pos = live.positions().find((p) => p.run.id === runId);
  if (!pos) return;
  const run = pos.run;
  const next = run.halt_names[pos.nextHalt] ?? run.end_name;
  const popup = openPopup(
    at,
    '300px',
    `<div class="popup"><b>${esc(run.vehicle_name)}</b><br>
       <span class="muted">${esc(run.player_name)} · ${esc(run.route_name)}</span><br>
       ${run.charter ? `<div class="excursion">${t('train.charter', { name: esc(run.charter) })}</div>` : ''}
       <span data-motion-run="${run.id}">${motionText(run) || t('train.nextStop', { name: esc(next) })}</span><br>${t('train.destEta', { name: esc(run.end_name), eta: `<span data-eta-run="${run.id}">${duration(live.remainingReal(run))}</span>` })}<br>
       ${waitingState(run) ? `<div class="warn">${esc(waitingState(run))}</div>` : ''}
       ${run.broken_since ? `<div class="error">${run.player_id === me?.player.id ? t('train.brokenOwn') : t('train.broken')}</div>` : ''}
       <div data-popup-load>${t('pop.seatsTaken', { n: num(Math.round(run.on_board)), cap: num(run.capacity) })}</div>
       <button class="link" data-popup-follow>${CAMERA} ${t('train.follow')}</button>
       ${run.player_id === me?.player.id ? `<button class="link" data-popup-detail>${t('train.details')}</button>` : ''}</div>`,
    { follow: () => startFollow(run.id), detail: () => openDetail(run.vehicle_id) },
  );
  void fillRunLoad(popup.getElement().querySelector('[data-popup-load]'), run.id);
}

/** Reiter Takt mit dem Fenster eines Umlaufs öffnen. */
function gotoSchedule(id: number) {
  tab = 'takt';
  detailVehicle = null; // Zugdetail schließen – das Fenster zeigt jetzt den Umlauf
  routeEdit = null;
  shownRoute = null;
  schedules = null;
  schedView = id;
  schedEditing = false;
  message = null;
  render();
}

/** Bahnhofsinfo bzw. Güterkunde an einem Knoten zeigen. */
async function showStationPopup(node: number, at: maplibregl.LngLat) {
  let info: StationInfo;
  try {
    info = await api.loadStation(node);
  } catch {
    return;
  }
  if (info.freight && !info.mode) {
    openPopup(at, '360px', freightPopupHTML(info.freight));
    return;
  }
  const html = stationPopupHTML(info, {
    money: me ? me.player.money : null,
    offerBase: !!me && (pickingBase || !me.bases.length),
    gameNow: clock.game + ((Date.now() - clock.real) / 1000) * clock.speed,
    night: isNight() ? NIGHT_HINT : null,
  });
  const popup = openPopup(at, '320px', html, { base: () => void onCreateBase(node, info.name) });
  popup.getElement().querySelectorAll<HTMLElement>('[data-goto-sched]').forEach((el) =>
    el.addEventListener('click', () => {
      popup.remove();
      gotoSchedule(Number(el.dataset.gotoSched));
    }),
  );
}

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
    followBadge.innerHTML = `${CAMERA} ${t('follow.badge', { name: esc(run.vehicle_name) })} <span class="muted">(${esc(run.player_name)})</span>
      <button class="icon" data-stop-follow title="${t('follow.stop')}">✕</button>`;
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

/** fromMap: Klick auf einen Halt in der Karte – dann „Gleis egal“ (Standard); in der Liste gilt die Wahl. */
function chooseHalt(index: number, fromMap = false) {
  const choice = view?.mode === 'zoneEntry' ? view.halts[index] : undefined;
  if (!choice) return;
  planner.chooseHalt(choice, fromMap);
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

async function onSignup(name: string) {
  try {
    await api.signup(name);
    signupPending = null;
    await refreshMe();
    serverEvents.restart(); // Kontostand und Nachrichten jetzt für das neue Konto
    await loadSaved();
    message = null;
    tab = me!.bases.length ? 'fleet' : 'bases';
  } catch (err) {
    message = { text: (err as Error).message, error: true };
  }
  render();
}

function onLogout(server = true) {
  if (server) void api.logout().catch(() => {});
  serverEvents.restart();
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
  await act(() => api.createBase(node), t('act.baseFounded', { station }));
}

async function onDispatch(vehicleId: number, routeId: number) {
  dispatchFor = null;
  const attach = coupled.get(vehicleId) ?? [];
  coupled.delete(vehicleId);
  quotes.delete(vehicleId);
  await act(async () => {
    const run = await api.dispatch(vehicleId, routeId, attach);
    await refreshRuns();
    return run;
  }, t('act.departed'));
}

async function onSave(name: string, asVariant = false) {
  const result = planner.result();
  if (!result) return;
  const edit = planner.editing;
  if (edit && asVariant && name.trim() === edit.name) name = t('act.variant', { name: name.trim() });
  try {
    const rec = edit && !asVariant ? await api.replaceRoute(edit.id, name, result) : await api.saveRoute(name, result);
    await loadSaved();
    planner.reset();
    routeNameTyped = null;
    shownRoute = rec.id;
    message = { text: t('act.saved', { name: rec.name }) };
    saveError = null;
  } catch (err) {
    saveError = { text: t('act.saveFailed', { err: (err as Error).message }), plan: planKey() };
    message = { text: saveError.text, error: true };
  }
  render();
}

async function onDeleteRoute(id: number) {
  const r = saved.find((s) => s.id === id);
  if (!r || !confirm(t('act.deleteRoute', { name: r.name }))) return;
  await act(() => api.deleteRoute(id));
  await loadSaved();
  if (shownRoute === id) shownRoute = null;
  render();
}

// ── Darstellung: Karte ───────────────────────────────────────────────────────

/** Hat ein Eingabefeld (Text, Auswahl) im Panel oder Fenster den Fokus? Dann würde Neuzeichnen es
 *  ersetzen – Fokus, Cursor und eine offene Auswahlliste gingen verloren. */
function editingField(): boolean {
  const el = document.activeElement;
  const field =
    el instanceof HTMLSelectElement ||
    el instanceof HTMLTextAreaElement ||
    (el instanceof HTMLInputElement && !['button', 'submit', 'checkbox', 'radio', 'range'].includes(el.type));
  return field && (content.contains(el) || dialog.contains(el));
}

/** Neu zeichnen aus dem Hintergrund (Abfragen, nachgeladene Daten): nicht, während jemand tippt oder
 *  auswählt – dann holt es der Sekundentakt nach, sobald das Feld den Fokus verloren hat. Klicks und
 *  Eingaben zeichnen weiter sofort (render). */
function renderSoon() {
  if (editingField()) renderPending = true;
  else render();
}

function flushPendingRender() {
  if (renderPending && !editingField()) render();
}

function render() {
  renderPending = false;
  readDraftForm(); // Eingaben im Umlauf-Formular nicht verlieren, wenn neu gezeichnet wird
  view = planner.started ? planner.view() : null;
  if (!planner.started) routeNameTyped = null; // nächster neuer Zuglauf beginnt wieder mit dem Vorschlag
  renderMap();
  syncFreightVisibility();
  shownTutStep = tutStep();
  const hint = hintNow();
  shownHint = hint?.key ?? '';
  content.innerHTML = me
    ? `${headerHTML()}${tutorialHTML(shownTutStep, !me.tutorial?.rewarded)}${hintHTML(hint)}${tabHTML()}`
    : loginHTML();
  if (!me) newsBox.hidden = true;
  renderDialog();
  renderStatus();
  renderToast();
  bindPanel();
  highlightTarget(document, shownTutStep);
  loadMissingTiles();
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

// ── Filter Stromversorgung beim Planen (Fahrdraht, Stromschiene) ─────────────
const powerFilter = (() => {
  try {
    const v = JSON.parse(localStorage.getItem('trainsim.powerFilter') ?? '{}');
    return { wire: v.wire === true, rail: v.rail === true };
  } catch {
    return { wire: false, rail: false };
  }
})();
let powerFilterShown = '';

/** Passt die Stromversorgung eines Gleises zum Filter? Unbekannt zählt als passend. */
function powerFits(power: string): boolean {
  if (!powerFilter.wire && !powerFilter.rail) return true;
  if (power === '' || power === '?') return true;
  const sys = power.split(';');
  return (powerFilter.wire && sys.some((s) => s === 'ac' || s.startsWith('dc'))) || (powerFilter.rail && sys.includes('rail'));
}

/** Führt eine Ausfahrt bis zur nächsten Entscheidung nur über passende Gleise? */
function lineFits(c: LineChoice): boolean {
  return c.preview.every((s) => !graph.hasPath(s.path) || powerFits(graph.path(s.path).power));
}

/** Karte: beim Planen Gleise ohne die gewählte Versorgung abblenden, sonst normal. */
function applyPowerFilter() {
  const on = planner.started;
  const key = on ? `${powerFilter.wire}/${powerFilter.rail}` : '';
  if (key === powerFilterShown || !map.getLayer('net-main')) return; // Karte noch ohne Netzebenen: später
  powerFilterShown = key;
  setPowerFilter(map, on && powerFilter.wire, on && powerFilter.rail);
}

function powerFilterHTML(): string {
  const box = (k: 'wire' | 'rail', label: string, title: string) =>
    `<label title="${title}"><input type="checkbox" data-power-filter="${k}" ${powerFilter[k] ? 'checked' : ''}> ${label}</label>`;
  return `<p class="muted power-filter">${t('power.only', { wire: box('wire', t('power.wire'), t('power.wireTip')), rail: box('rail', t('power.rail'), t('power.railTip')) })}
    <span title="${t('power.info')}">ⓘ</span></p>`;
}

function renderMap() {
  requestGeometry();
  renderBases();
  applyPowerFilter();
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
    view.lines.flatMap((c, i) =>
      lineFits(c) ? [{ ...lineFeature(graph.line(c.preview), { option: i, ...optionStyle(i) }), id: i }] : [],
    ),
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

/** Verkehrsart an einem Knoten (wie game.ModeOfRailway(network.RailwayAt) im Server); null, solange
 *  die Gleise dort nicht geladen sind. */
function modeAt(node: number): string | null {
  let railway = '';
  for (const st of graph.departures(node)) {
    if (!graph.hasPath(st.path)) continue;
    const r = graph.path(st.path).railway;
    if (!railway || r === 'tram' || r === 'narrow_gauge') railway = r;
  }
  if (!railway) return null;
  return railway === 'tram' || railway === 'narrow_gauge' || railway === 'subway' || railway === 'monorail' ? railway : 'rail';
}

/** Haltepositionen der eigenen Basen markieren (bei Bahnhofsbereichen alle Gleise derselben
 *  Verkehrsart – ein U-Bahnhof färbt nicht den Bahnhof daneben mit ein). */
function renderBases() {
  const features: GeoJSON.Feature[] = [];
  for (const b of me?.bases ?? []) {
    const stop = b.stop_node ? graph.stopAt(b.stop_node) : undefined;
    if (!stop) continue;
    const zone = graph.zoneOf(stop.node);
    const stops = zone
      ? graph.stops.filter((s) => zone.nodes.has(s.node))
      : graph.stops.filter((s) => s.station === stop.station && Math.abs(s.coord[0] - stop.coord[0]) + Math.abs(s.coord[1] - stop.coord[1]) < 0.01);
    for (const s of stops) {
      const m = modeAt(s.node);
      if (s.node === stop.node || m === null || m === b.mode) features.push(pointFeature(s.coord, { base: b.id }));
    }
  }
  setData('base-stops', features);
}

/** Restzeiten im Panel jede Sekunde aktualisieren, ohne alles neu zu zeichnen. */
function updateCountdowns() {
  qa('[data-eta-run]').forEach((el) => {
    const run = live.runs.find((r) => r.id === Number(el.dataset.etaRun));
    el.textContent = run ? duration(live.remainingReal(run)) : t('clock.soon');
  });
  qa('[data-motion-run]').forEach((el) => {
    const run = live.runs.find((r) => r.id === Number(el.dataset.motionRun));
    const html = run ? motionText(run) : '';
    if (run && el.innerHTML !== html) el.innerHTML = html;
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
    el.textContent = left === null ? t('clock.soon') : duration(left);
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


/** Aktuelle Spielstunde (0–23). */
function gameHour(): number {
  const t = clock.game + ((Date.now() - clock.real) / 1000) * clock.speed;
  return Math.floor((t - Math.floor(t / 86400) * 86400) / 3600);
}

/** Nachts (0–5 Uhr) gibt es nur Grundverkehr. */
const isNight = () => gameHour() < 5;
const NIGHT_HINT = t('clock.night');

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
  return t('load.wagonsShort', { n: run.wagons, total: cargoTotal(run) });
}

function loadText(run: api.Run): string {
  const parts: string[] = [];
  if (run.capacity > 0) parts.push(t('load.pax', { n: Math.round(run.on_board), cap: run.capacity }));
  if (cargoTotal(run)) parts.push(t('load.wagons', { n: run.wagons, total: cargoTotal(run) }));
  if (run.player_id === me?.player.id) parts.push(t('load.revenue', { revenue: eur(run.revenue), fee: eur(run.fee) }));
  return parts.join(' · ');
}

// ── Darstellung: Panel ───────────────────────────────────────────────────────

function loginHTML(): string {
  if (signupPending)
    return `
    <p>${t('login.signupIntro', { provider: esc(signupPending.label) })}</p>
    <form id="signup" class="row">
      <input name="name" placeholder="${t('login.playerName')}" required maxlength="40" autofocus>
      <button type="submit">${t('login.createAccount')}</button>
    </form>`;
  const list = authList ?? [];
  ensureRanking();
  return `
    <h2>${t('watch.heading')}</h2>
    <p>${t('watch.intro', { camera: CAMERA })}</p>
    ${rankingHTML(ranking)}
    <h2>${t('watch.join')}</h2>
    <p>${t('login.intro')}</p>
    <div class="login-providers">${
      list.length
        ? list
            .map(
              (p) =>
                `<a class="login-btn" href="${api.loginURL(p.key)}">${providerLogo(p.key, '')}<span>${t('login.with', { provider: esc(p.label) })}</span></a>`,
            )
            .join('')
        : `<p class="muted">${t('login.none')}</p>`
    }</div>
    <p class="muted">${t('login.privacy')}</p>
    ${langPickerHTML()}`;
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
      return t('status.brokenTip', { train: r.vehicle_name, near, route: r.route_name }) + (left !== null ? t('status.towIn', { time: duration(left) }) : '');
    })
    .join('\n');
  statusBar.hidden = false;
  statusBar.innerHTML = `${broken.length ? `<button class="alert" data-status-alert title="${esc(tip)}\n${t('status.alertTip')}">⚠ ${broken.length}</button>` : ''}
    ${satChipHTML()}
    <span class="muted" title="${t('status.clockTip', { speed: clock.speed, night: NIGHT_HINT })}">🕐 <span data-clock>${gameClock()}</span></span>
    <button class="link" data-status-money title="${t('status.finances')}"><b data-money class="${p.money < 0 ? 'neg' : ''}">${eur(p.money)}</b></button>
    <button class="link account-link" data-status-account title="${t('status.account')}"><b>${esc(p.name)}</b></button>
    <button class="link muted" data-status-logout>${t('status.logout')}</button>`;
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
          (k) =>
            `<button data-tab="${k}" class="${tab === k ? 'active' : ''}">${t(`tab.${k}`)}${k === 'takt' && me?.conflicts?.length ? ` <span class="warn" title="${t('conflict.title')}">⚠</span>` : ''}</button>`,
        )
        .join('')}
    </nav>`;
}

const LEDGER_KIND: Record<string, string> = Object.fromEntries(
  (['base', 'slot', 'vehicle', 'rebuild', 'sale', 'fee', 'reservation', 'fares', 'freight', 'dev', 'start', 'repair', 'unlock', 'event', 'charter', 'historic', 'tutorial'] as const)
    .map((k) => [k, t(`ledger.${k}`)]),
);

function accountHTML(): string {
  if (!ledger) {
    void api.loadLedger().then((l) => {
      ledger = l;
      if (tab === 'account') renderSoon();
    });
    return `<p class="muted">${t('ledger.loading')}</p>`;
  }
  const rows = ledger
    .map(
      (e) => `<tr><td class="muted" title="${esc(new Date(e.at).toLocaleString(locale(), { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' }))}">${gameClockAt(e.at)}</td>
        <td>${esc(e.msg ?? e.text ?? "")}<br><span class="muted">${esc(LEDGER_KIND[e.kind] ?? e.kind)}</span></td>
        <td class="amount ${e.amount < 0 ? 'neg' : 'pos'}">${eur(e.amount)}</td></tr>`,
    )
    .join('');
  return `
    <p>${t('ledger.balance', { n: eur(me!.player.money) })}</p>
    <p class="muted">${t('ledger.note')}</p>
    ${infraSectionHTML()}
    <h2>${t('ledger.heading')}</h2>
    ${ledger.length ? `<table class="ledger">${rows}</table>` : `<p class="muted">${t('ledger.none')}</p>`}
    <button data-ledger-reload>${t('ledger.reload')}</button>
    ${unlocksHTML()}`;
}

/** Ist die Freischaltung vorhanden? (leer = braucht keine) */
const unlocked = (id?: string) => !id || !!me?.progress.unlocked.includes(id);

function unlocksHTML(): string {
  if (!unlocks) {
    void api.loadUnlocks().then((u) => {
      unlocks = u;
      if (tab === 'account') renderSoon();
    });
    return '';
  }
  const rows = unlocks.unlocks
    .map((u) => {
      let action: string;
      if (u.has) action = `<span class="ok">${t('unlock.has')}</span>`;
      else if (u.passengers)
        action = `<span class="muted">${t('unlock.fromPax', { n: num(u.passengers), left: num(Math.max(0, u.passengers - unlocks!.passengers)) })}</span>`;
      else if (u.can_buy)
        action = `<button data-unlock="${u.id}" ${(u.price ?? 0) > me!.player.money ? 'disabled' : ''}>${t('unlock.buy', { price: eur(u.price ?? 0) })}</button>`;
      else action = `<span class="muted">${esc(u.reason ?? '')} (${eur(u.price ?? 0)})</span>`;
      return `<li class="vehicle"><b>${esc(u.name)}</b><br><span class="muted">${esc(u.description)}</span><div>${action}</div></li>`;
    })
    .join('');
  return `<h2>${t('unlock.heading')}</h2>
    <p>${t('unlock.carried', { n: num(unlocks.passengers) })}</p>
    <ul class="vehicles">${rows}</ul>`;
}

function taktHTML(): string {
  const m = me!;
  if (!unlocked('schedule')) {
    const need = 1000;
    return `<p>${t('takt.lockedIntro')}</p>
      <p>${t('takt.lockedNeed', { n: num(need), have: num(m.progress.passengers) })}</p>
      <p class="muted">${t('takt.lockedManual')}</p>`;
  }
  if (!schedules) {
    void api.loadSchedules().then((s) => {
      schedules = s;
      if (tab === 'takt') renderSoon();
    });
    return `<p class="muted">${t('takt.loading')}</p>`;
  }
  // Weitere Umläufe: der erste ab 1.000 Fahrgästen, jeder weitere 10.000 mehr
  const limit = scheduleLimit(m.progress.passengers);
  const atLimit = schedules.length >= limit;
  const rows = [...schedules]
    .sort(byName)
    .map((s) => {
      const last = s.log[0];
      const conflicts = conflictsOf(s.id);
      const badge = s.suspended
        ? `<span class="badge warn" title="${esc(s.suspended_note || SUSPEND_REASON[s.suspended])}">${t('takt.dormant')}</span>`
        : conflicts.length
        ? `<span class="badge warn" title="${esc(conflicts.map(conflictText).join(' ').replace(/<[^>]*>/g, ''))}">${t('conflict.badge')}</span>`
        : !s.active
        ? `<span class="badge">${t('takt.paused')}</span>`
        : last && !last.ok
          ? `<span class="badge warn" title="${t('takt.lastLogTip')}">⚠</span>`
          : '';
      const status = s.active
        ? `${t('takt.every', { interval: hoursMinutes(s.interval_min) })}${operatingText(s.hour_from, s.hour_to, s.days)} · ${t('takt.next', { time: s.next >= 0 ? clockAt(s.next) : '–' })}`
        : t('takt.every', { interval: hoursMinutes(s.interval_min) });
      return `<li class="vehicle-row ${schedView === s.id ? 'active' : ''}" data-sched-open="${s.id}">
          <div class="vr-main"><b>${esc(s.name)}</b><span class="vr-status muted">${status}</span></div>
          <div class="vr-badges"><span class="badge">${t('common.trains', { n: s.vehicles.length })}</span>${badge}</div>
        </li>`;
    })
    .join('');
  return `
    <p class="muted">${t('takt.explain')}</p>
    ${schedules.length ? `<ul class="vehicle-list">${rows}</ul>` : `<p class="muted">${t('takt.none')}</p>`}
    <div class="row"><button data-sched-new ${atLimit ? 'disabled' : ''}>${t('takt.new')}</button></div>
    <p class="${atLimit ? 'warn' : 'muted'}">${t('takt.count', { n: schedules.length, limit })}
      ${atLimit ? t('takt.nextLimit', { nth: schedules.length + 1, need: num(scheduleThreshold(schedules.length + 1)), have: num(m.progress.passengers) }) : ''}</p>`;
}

/** Seitenfenster im Reiter Takt: Details eines Umlaufs oder das Formular (neu bzw. bearbeiten). */
/** Finanzen eines Umlaufs: Einnahmen und Ausgaben der letzten 24 Spielstunden, zusammengefasst. */
function scheduleFinanceHTML(s: api.Schedule): string {
  const f = s.finance;
  if (!f) return '';
  if (!f.runs && !f.reservation) return `<h2>${t('fin.heading')}</h2><p class="muted">${t('fin.noRuns')}</p>`;
  const costs = f.fees + f.reservation + f.surcharge + f.repairs;
  const saldo = f.revenue - costs;
  const row = (label: string, cents: number, cls = '') => (cents ? `<tr class="${cls}"><td>${label}</td><td>${eur(cents)}</td></tr>` : '');
  return `<h2>${t('fin.heading')}</h2>
    <p class="muted">${t('fin.summary', { runs: num(f.runs), pax: num(Math.round(f.passengers)) })}</p>
    <table class="sched-finance">
      ${row(t('fin.revenue'), f.revenue)}
      ${row(t('fin.fees'), -f.fees)}
      ${row(t('fin.reservation'), -f.reservation)}
      ${row(t('fin.surcharge'), -f.surcharge)}
      ${row(t('fin.repairs'), -f.repairs)}
      <tr class="sum ${saldo < 0 ? 'neg' : ''}"><td>${t('fin.result')}</td><td>${eur(saldo)}</td></tr>
    </table>`;
}

function scheduleDialogHTML(): string {
  const m = me!;
  const s = typeof schedView === 'number' ? schedules?.find((x) => x.id === schedView) : undefined;
  if (schedView === 'new' || (s && schedEditing)) {
    return `${dialogHead(s ? t('sched.editTitle', { name: esc(s.name) }) : t('sched.newTitle'))}
      ${scheduleFormHTML(s)}`;
  }
  if (!s) return `${dialogHead(t('sched.title'))}<p class="muted">${t('common.notFound')}</p>`;
  const routeName = (id: number) => saved.find((r) => r.id === id)?.name ?? t('sched.routeN', { id });
  const trains = s.vehicles
    .map((sv) => {
      const v = m.vehicles.find((x) => x.id === sv.vehicle_id);
      if (!v) return `<li>${t('sched.trainN', { id: sv.vehicle_id })}</li>`;
      const run = runOf(v.id);
      const where = run ? t('sched.onWayTo', { name: esc(run.end_name) }) : t('sched.standingAt', { name: esc(v.location_name ?? '?') });
      const next = routeName(s.routes[sv.next_index] ?? s.routes[0]);
      const part = s.parts ? `<span class="badge">${partName(sv.part)}</span> ` : '';
      return `<li>${part}<b>${esc(v.name)}</b><br><span class="muted">${where} · ${t('sched.nextRoute', { name: esc(next) })}</span></li>`;
    })
    .join('');
  return `${dialogHead(esc(s.name), `${t('takt.every', { interval: hoursMinutes(s.interval_min) })}${s.offset_min ? t('sched.offset', { n: hoursMinutes(s.offset_min) }) : ''}${operatingText(s.hour_from, s.hour_to, s.days)}`)}
    <div>${s.active ? t('sched.nextDep', { time: s.next >= 0 ? clockAt(s.next) : '–' }) : s.suspended ? `<span class="warn">${t('takt.dormant')}</span>` : `<span class="warn">${t('takt.paused')}</span>`}</div>
    ${s.suspended ? `<p class="muted">${t('sched.dormantWhy', { reason: esc(SUSPEND_REASON[s.suspended]), note: s.suspended_note ? ` (${esc(s.suspended_note)})` : '' })}
      ${t('sched.dormantFree')}${s.suspended === 'network' ? t('sched.dormantFix') : ''}</p>` : ''}
    ${conflictBoxHTML(s, m)}
    <div class="row">
      ${unlocked('timetable') ? `<button data-sched-graph="${s.id}" title="${t('sched.graphTip')}">${t('sched.graph')}</button>` : ''}
      <button data-sched-edit="${s.id}">${t('sched.edit')}</button>
      <button data-sched-toggle="${s.id}:${s.active ? 0 : 1}">${s.active ? t('sched.pause') : s.suspended ? t('sched.reactivate') : t('sched.resume')}</button>
      <button class="danger" data-sched-delete="${s.id}">${t('sched.delete')}</button>
    </div>
    ${scheduleFinanceHTML(s)}
    <h2>${t('sched.routes')}</h2>
    <ol class="draft">${s.routes
      .map((id, i) => {
        const ps = s.parts?.[i];
        return `<li>${esc(routeName(id))}${ps ? ` <span class="muted">${ps.map(partLetter).join(' + ')}${couplingBadge(s.parts!, i)}</span>` : ''}</li>`;
      })
      .join('')}</ol>
    <p class="muted">${t('sched.again')}</p>
    <h2>${t('sched.trains')}</h2>
    <ul class="sched-trains">${trains}</ul>
    <h2>${t('sched.flow')}</h2>
    ${flowHTML('sched', `s:${s.id}`)}
    <h2>${t('sched.log')}</h2>
    ${s.log.length ? `<div class="schedule-log">${s.log.map((l) => `<div class="${l.ok ? '' : 'warn'}">${esc(l.msg ?? l.text ?? "")}</div>`).join('')}</div>` : `<p class="muted">${t('sched.noDeps')}</p>`}`;
}

/** Formular für einen neuen bzw. zu ändernden Umlauf (Entwurf in draft/draftRoutes). */
function scheduleFormHTML(s?: api.Schedule): string {
  const m = me!;
  const routeName = (id: number) => saved.find((r) => r.id === id)?.name ?? t('sched.routeN', { id });
  const usable = saved.filter((r) => r.status === 'ok');
  // Ab dem zweiten Zuglauf nur die, die dort beginnen, wo der vorige endet. Wer zum Start des
  // Umlaufs zurückführt, steht vorn und ist markiert.
  const first = saved.find((r) => r.id === draftRoutes[0]);
  const prev = saved.find((r) => r.id === draftRoutes[draftRoutes.length - 1]);
  // Orte, an denen der nächste Zuglauf beginnen kann: Ziel selbst und was mit kurzer Verbindungsfahrt
  // erreichbar ist (z. B. Wendeschleife zum anderen Bahnsteig) – wie die Prüfung im Server
  const reach = (r?: api.SavedRoute) => (r ? (r.end_places?.length ? r.end_places : [r.end_place]) : []);
  const closes = (r: api.SavedRoute) => !!first && reach(r).includes(first.start_place);
  // Flügelzug: Ein Teil kann an jedem Ort weiterfahren, an dem eine der Zeilen endet
  const ends = new Set(draftRoutes.flatMap((id) => reach(saved.find((r) => r.id === id))));
  const choices = prev
    ? usable
        .filter((r) => (fluegel() ? ends.has(r.start_place) : reach(prev).includes(r.start_place)))
        .sort((a, b) => Number(closes(b)) - Number(closes(a)))
    : usable;
  const routeSelect = choices.length
    ? `<select data-draft-route>${choices.map((r) => `<option value="${r.id}">${closes(r) ? '↩ ' : ''}${esc(r.name)}</option>`).join('')}</select>
        <button type="button" data-draft-add>${t('sched.addRoute')}</button>`
    : `<span class="muted">${t('sched.noRouteFrom', { name: esc(prev?.halts.at(-1)?.name ?? '?') })}</span>`;
  // wählbar: freie Züge und – beim Bearbeiten – die des Umlaufs selbst
  const own = new Set(s?.vehicles.map((v) => v.vehicle_id) ?? []);
  const unfit = scheduleFitFor(draftRoutes);
  const usableTrain = (v: Vehicle) => !unfit || !unfit[v.id] || draft.vehicles.includes(v.id); // angehakte bleiben sichtbar
  const free = m.vehicles.filter((v) => (!v.schedule || own.has(v.id)) && usableTrain(v));
  const hidden = unfit ? m.vehicles.filter((v) => (!v.schedule || own.has(v.id)) && !usableTrain(v)).length : 0;
  const isEdit = !!s;
  const atLimit = (schedules?.length ?? 0) >= scheduleLimit(m.progress.passengers);
  const draftList = !draftRoutes.length
    ? `<p class="muted">${t('sched.noRouteYet')}</p>`
    : fluegel()
      ? fluegelMatrixHTML(routeName)
      : `<ol class="draft">${draftRoutes.map((id, i) => `<li>${esc(routeName(id))} <button class="icon" data-draft-remove="${i}" title="${t('common.remove')}">✕</button></li>`).join('')}</ol>`;
  const partsControl = !unlocked('fluegel')
    ? ''
    : fluegel()
      ? `<div class="row">${draft.parts < MAX_PARTS ? `<button type="button" data-draft-parts="${draft.parts + 1}">${t('sched.addPart')}</button>` : ''}
          <button type="button" data-draft-parts="1">${t('sched.noFluegel')}</button></div>`
      : `<div class="row"><button type="button" data-draft-parts="2" title="${t('sched.fluegelTip')}">${t('sched.asFluegel')}</button></div>`;
  const dup = (v: Vehicle) => {
    const q = unlocked('planner_plus') ? duplicateQuote(v) : null;
    return q
      ? ` <button type="button" class="link" data-dup="${v.id}" ${q.price > m.player.money ? 'disabled' : ''} title="${q.full ? t('sched.dupTipFull') : t('sched.dupTip')}">${q.full ? t('sched.dupFull') : t('sched.dup')} (${eur(q.price)})</button>`
      : '';
  };
  const partSelect = (v: Vehicle) =>
    fluegel()
      ? ` <select name="vpart_${v.id}" title="${t('sched.partTip')}">${Array.from({ length: draft.parts }, (_, j) => `<option value="${j}" ${(draft.vehicleParts[v.id] ?? 0) === j ? 'selected' : ''}>${partName(j)}</option>`).join('')}</select>`
      : '';
  return `
    <p class="muted">${isEdit ? t('sched.editNote') : t('sched.newNote')}</p>
    <form id="schedule">
      <input name="name" placeholder="${t('sched.namePh')}" required value="${esc(draft.nameAuto ? scheduleNameSuggestion() : draft.name)}">
      <div class="row">
        ${routeSelect}
      </div>
      ${draftList}
      ${partsControl}
      ${prev && !fluegel() ? `<p class="muted">${t('sched.chainNote')}</p>` : ''}
      ${fluegel() ? `<p class="muted">${t('sched.fluegelNote', { split: SPLIT_MIN, join: JOIN_MIN })}</p>` : ''}
      <div class="row">
        <label>${t('sched.every')} <input name="interval_h" type="number" min="0" max="24" value="${Math.floor(draft.interval / 60)}" style="width:3.5em"> h
          <input name="interval_m" type="number" min="0" max="59" value="${draft.interval % 60}" style="width:3.5em"> min</label>
        <label title="${t('sched.offsetTip')}">${t('sched.offsetLabel')}
          <input name="offset_h" type="number" min="0" max="23" value="${Math.floor(draft.offset / 60)}" style="width:3.5em"> h
          <input name="offset_m" type="number" min="0" max="59" value="${draft.offset % 60}" style="width:3.5em"> min</label>
      </div>
      <p class="muted">${t('sched.intervalNote')}</p>
      ${operatingFormHTML()}
      <div data-cycle-hint></div>
      <div class="sched-vehicles">${free.length ? free.map((v) => `<label class="check inline-row"><input type="checkbox" name="vehicle" value="${v.id}" ${draft.vehicles.includes(v.id) ? 'checked' : ''}> ${esc(v.name)} <span class="muted">${esc(v.location_name ?? t('sched.onTheMove'))}</span>${unfit?.[v.id] ? ` <span class="warn" title="${esc(unfit[v.id])}">${t('sched.unfit')}</span>` : ''}${partSelect(v)}${dup(v)}</label>`).join('') : `<span class="muted">${t('sched.noFree')}</span>`}</div>
      ${hidden ? `<p class="muted">${t('sched.hidden', { n: hidden })}</p>` : ''}
      <div class="row">
        <button type="submit" ${draftRoutes.length && (isEdit || !atLimit) ? '' : 'disabled'}>${isEdit ? t('sched.saveChanges') : t('sched.create')}</button>
        ${unlocked('planner_plus') && unlocked('timetable') ? `<button type="submit" data-then-graph ${draftRoutes.length && (isEdit || !atLimit) ? '' : 'disabled'} title="${t('sched.saveGraphTip')}">${esc(t('sched.saveGraph'))}</button>` : ''}
        <button type="button" data-sched-cancel>${t('common.cancel')}</button>
      </div>
    </form>`;
}

// Welche Züge die Zugläufe des Entwurfs nicht fahren können (vom Server; null = noch nicht bekannt)
let fitKey = '';
let fitUnfit: Record<string, string> | null = null;

function scheduleFitFor(routes: number[]): Record<string, string> | null {
  if (!routes.length) return null;
  const key = [...new Set(routes)].sort((a, b) => a - b).join(',');
  if (key !== fitKey) {
    fitKey = key;
    fitUnfit = null;
    void api
      .scheduleFit(routes)
      .then((r) => {
        if (fitKey === key) {
          fitUnfit = r.unfit;
          renderSoon();
        }
      })
      .catch(() => undefined); // dann eben alle Züge zur Auswahl
  }
  return fitUnfit;
}

/** Taktplaner Plus: Preis eines gleichen Zuges an seiner Heimatbasis (bei voller Basis samt Stellplatz). */
function duplicateQuote(v: Vehicle): { price: number; full: boolean } | null {
  const b = me?.bases.find((x) => x.id === v.home_base);
  if (!b) return null;
  const train = Math.round(
    v.composition.reduce((s, id) => s + (catalog.get(id)?.price ?? 0), 0) * 100 * (me?.price_factor ?? 1), // Ereignis: Rabatt/Aufschlag
  );
  const full = b.used >= b.slots;
  return { price: train + (full ? b.slot_price : 0), full };
}

/** Umlauf ins Formular laden. */
function editSchedule(s: api.Schedule): void {
  draft = {
    id: s.id,
    name: s.name,
    nameAuto: false,
    interval: s.interval_min,
    offset: s.offset_min,
    vehicles: s.vehicles.map((v) => v.vehicle_id),
    hourFrom: s.hour_from,
    hourTo: s.hour_to,
    days: s.days,
    parts: s.parts ? Math.max(2, ...s.parts.flat().map((j) => j + 1)) : 1,
    rowParts: s.parts ? s.parts.map((row) => [...row]) : [],
    vehicleParts: Object.fromEntries(s.vehicles.map((v) => [v.vehicle_id, v.part ?? 0])),
  };
  draftRoutes = [...s.routes];
  schedView = s.id;
  schedEditing = true;
  cycleCache = null;
}

// Taktplaner Plus im Bildfahrplan: Züge je Zugteil, weiteren kaufen und zuordnen, zurück ins Formular
setPlannerHooks({
  trains(sid) {
    if (!me || !unlocked('planner_plus')) return null;
    if (!schedules) {
      void api.loadSchedules().then((s) => {
        schedules = s;
        refreshTimetable();
      });
      return null;
    }
    const s = schedules.find((x) => x.id === sid);
    if (!s) return null;
    const n = s.parts ? Math.max(2, ...s.parts.flat().map((j) => j + 1)) : 1;
    return Array.from({ length: n }, (_, part) => {
      const own = s.vehicles.filter((sv) => !s.parts || (sv.part ?? 0) === part);
      const src = own.map((sv) => me!.vehicles.find((v) => v.id === sv.vehicle_id)).find((v) => v && duplicateQuote(v));
      const q = src ? duplicateQuote(src) : null;
      return {
        label: s.parts ? partName(part) : '',
        count: own.length,
        src: src?.id,
        name: src?.name,
        price: q?.price,
        full: q?.full,
        affordable: !!q && q.price <= me!.player.money,
      };
    });
  },
  async add(sid, src) {
    const s = schedules?.find((x) => x.id === sid);
    if (!s) throw new Error(t('sched.notFound'));
    const v = await api.duplicateVehicle(src, true);
    const part = s.vehicles.find((sv) => sv.vehicle_id === src)?.part ?? 0;
    try {
      await api.updateSchedule(sid, {
        name: s.name,
        routes: s.routes,
        interval_min: s.interval_min,
        offset_min: s.offset_min,
        vehicles: [...s.vehicles.map((sv) => sv.vehicle_id), v.id],
        hour_from: s.hour_from,
        hour_to: s.hour_to,
        days: s.days,
        ...(s.parts ? { parts: s.parts, vehicle_parts: [...s.vehicles.map((sv) => sv.part ?? 0), part] } : {}),
      });
    } finally {
      schedules = await api.loadSchedules();
      await refreshMe().catch(() => {});
      render();
    }
  },
  edit(sid) {
    const s = schedules?.find((x) => x.id === sid);
    if (!s) return;
    tab = 'takt';
    detailVehicle = null;
    routeEdit = null;
    shownRoute = null;
    editSchedule(s);
    render();
  },
});

/** Hinweis „flügeln“ bzw. „vereinigen“ vor Zeile i. */
function couplingBadge(rows: number[][], i: number): string {
  const c = coupling(rows, i);
  return c === 'split' ? ` · ${t('sched.split', { min: SPLIT_MIN })}` : c === 'join' ? ` · ${t('sched.join', { min: JOIN_MIN })}` : '';
}

/** Flügelzug im Formular: Zeilen = Zugläufe, Spalten = Zugteile. */
function fluegelMatrixHTML(routeName: (id: number) => string): string {
  const n = draft.parts;
  const head = Array.from(
    { length: n },
    (_, j) => `<th>${partLetter(j)}${n > 2 ? ` <button type="button" class="icon" data-draft-part-remove="${j}" title="${t('sched.removePart', { part: partName(j) })}">✕</button>` : ''}</th>`,
  ).join('');
  const rows = draftRoutes
    .map((id, i) => {
      const cells = Array.from(
        { length: n },
        (_, j) => `<td><input type="checkbox" data-draft-toggle="${i}:${j}" ${draft.rowParts[i]?.includes(j) ? 'checked' : ''} ${i === 0 ? `disabled title="${t('sched.firstRowTip')}"` : ''}></td>`,
      ).join('');
      const note = couplingBadge(draft.rowParts, i);
      return `<tr><td>${i + 1}. ${esc(routeName(id))}${note ? `<br><span class="muted">${note.replace(/^ · /, '')}</span>` : ''}</td>${cells}
        <td><button type="button" class="icon" data-draft-remove="${i}" title="${t('common.remove')}">✕</button></td></tr>`;
    })
    .join('');
  return `<table class="fl-matrix"><tr><th>${t('sched.route')}</th>${head}<th></th></tr>${rows}</table>`;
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
  return r.route.steps.every((s) => !graph.hasPath(s.path) || kinds.every((u) => u?.railways.includes(graph.path(s.path).railway)));
}

/** Zugliste: eine kompakte Zeile je Zug (feste Höhe, Werte ändern sich nur im Text).
 *  Ein Klick öffnet die Detailansicht im eigenen Fenster. */
function fleetHTML(): string {
  const m = me!;
  if (!m.vehicles.length) {
    return `<p>${t('fleet.none')}</p>
      <p class="muted">${m.bases.length ? t('fleet.buyHint') : t('fleet.baseHint')}</p>`;
  }
  const row = (v: Vehicle) => {
      const run = runOf(v.id);
      const inRepair = !!v.repair_until && Date.parse(v.repair_until) > Date.now();
      let status: string;
      let badge = '';
      if (run) {
        status = `→ ${esc(run.end_name)} · <span data-eta-run="${run.id}">${duration(live.remainingReal(run))}</span>`;
        badge = run.broken_since
          ? `<span class="badge bad">${t('fleet.fault')}</span>`
          : `<span class="badge" data-load-short="${run.id}">${shortLoad(run)}</span>`;
      } else if (!v.place) {
        status = t('sched.onTheMove');
      } else {
        status = `${esc(v.location_name ?? '?')} · ${conditionHTML(v.condition)}`;
        if (v.broken) badge = `<span class="badge bad">${t('fleet.broken')}</span>`;
        else if (inRepair) badge = `<span class="badge warn">${t('fleet.workshop')}</span>`;
      }
      return `<li class="vehicle-row ${detailVehicle === v.id ? 'active' : ''}" data-open="${v.id}">
          <div class="vr-main"><b>${esc(v.name)}</b><span class="vr-status muted">${status}</span></div>
          <div class="vr-badges">${badge}</div>
        </li>`;
  };
  const groups = fleetGroups(m);
  const html = groups
    .map((g) => {
      const open = fleetGroupOpen.get(g.key) ?? (!g.schedule || g.vehicles.some((v) => v.id === detailVehicle));
      const alerts = g.vehicles.filter((v) => v.broken || !!runOf(v.id)?.broken_since).length;
      const title = g.schedule ? `⟳ ${esc(g.label)}` : esc(g.label);
      return `<details class="fleet-group" data-fleet-group="${esc(g.key)}" ${open ? 'open' : ''}>
          <summary><span class="fg-name" title="${esc(g.label)}">${title}</span>
            <span class="fg-count muted">${t('common.trains', { n: g.vehicles.length })}</span>${alerts ? `<span class="badge bad">⚠ ${alerts}</span>` : ''}</summary>
          <ul class="vehicle-list">${g.vehicles.map(row).join('')}</ul>
        </details>`;
    })
    .join('');
  return `${chartersHTML()}<p class="muted">${t('fleet.clickHint')}</p>${html}`;
}

/** Aufgeklappte Gruppen der Zugliste (Schlüssel aus fleetGroups); fehlt = Grundzustand. */
const fleetGroupOpen = new Map<string, boolean>();

interface FleetGroup {
  key: string;
  label: string;
  schedule: boolean;
  vehicles: Vehicle[];
}

/** Zugliste in Gruppen: zuerst Züge ohne Umlauf je Verkehrsart (der Heimatbasis), dann je Umlauf
 *  alphabetisch. Innerhalb einer Gruppe bleibt die Reihenfolge des Servers. */
function fleetGroups(m: api.Me): FleetGroup[] {
  const modeOrder = Object.keys(MODE_LABEL);
  const free = new Map<string, FleetGroup & { order: number }>();
  const scheds = new Map<string, FleetGroup>();
  for (const v of m.vehicles) {
    if (v.schedule_id || v.schedule) {
      const key = `sched:${v.schedule_id ?? v.schedule}`;
      let g = scheds.get(key);
      if (!g) scheds.set(key, (g = { key, label: v.schedule ?? t('fleet.diagram'), schedule: true, vehicles: [] }));
      g.vehicles.push(v);
      continue;
    }
    const base = m.bases.find((b) => b.id === v.home_base);
    const mode = base ? baseModeLabel(base) : t('fleet.other');
    const key = `mode:${mode}`;
    let g = free.get(key);
    if (!g) {
      const i = base ? modeOrder.indexOf(base.mode) : -1;
      free.set(key, (g = { key, label: t('fleet.noDiagram', { mode }), schedule: false, vehicles: [], order: i < 0 ? modeOrder.length : i }));
    }
    g.vehicles.push(v);
  }
  return [
    ...[...free.values()].sort((a, b) => a.order - b.order || a.label.localeCompare(b.label, locale())),
    ...[...scheds.values()].sort((a, b) => a.label.localeCompare(b.label, locale())),
  ];
}

// ── Sonderzug-Aufträge (historische Züge, Stufe D) ───────────────────────────
let charters: api.CharterList | null = null;
let chartersAt = 0;

function ensureCharters() {
  if (charters && Date.now() - chartersAt < 30000) return;
  chartersAt = Date.now();
  void api
    .loadCharters()
    .then((c) => {
      const changed = JSON.stringify(c.charters) !== JSON.stringify(charters?.charters);
      charters = c;
      if (changed && tab === 'fleet') renderSoon();
    })
    .catch(() => {});
}

const charterStatus = (s: api.Charter['status']) => t(`charter.${s}`);

/** Aufträge im Reiter Züge: Anfragen zum Annehmen, angenommene mit Zeitfenster, Ergebnisse des letzten Spieltags. */
function chartersHTML(): string {
  ensureCharters();
  const list = charters?.charters ?? [];
  if (!list.length) return '';
  const w = charters!.window;
  const rows = list
    .map((c) => {
      const route = `${esc(c.from_name)} → ${esc(c.to_name)}`;
      let detail = '';
      let actions = '';
      if (c.status === 'offered') {
        detail = t('charter.offerDetail', { time: clockAt(c.depart_at), fee: eur(c.fee), by: clockAt(c.accept_by) });
        actions = `<button data-charter="${c.id}" data-charter-accept="1">${t('charter.accept')}</button>
          <button class="link" data-charter="${c.id}" data-charter-accept="0">${t('charter.decline')}</button>`;
      } else if (c.status === 'accepted') {
        detail = t('charter.acceptedDetail', {
          from: esc(c.from_name), to: esc(c.to_name), time: clockAt(c.depart_at),
          early: Math.round(w.early / 60), late: Math.round(w.late / 60), fee: eur(c.fee), penalty: eur(c.penalty),
        });
      } else if (c.status === 'running') {
        detail = t('charter.runningDetail', { fee: eur(c.fee) });
      } else {
        detail = c.paid > 0 ? t('charter.paid', { amount: eur(c.paid) }) : c.paid < 0 ? t('charter.penalty', { amount: eur(-c.paid) }) : '';
      }
      const cls = c.status === 'failed' ? 'bad' : c.status === 'offered' || c.status === 'accepted' ? 'warn' : '';
      return `<li class="charter"><div><b>🚂 ${esc(hasKey(c.title) ? t(c.title) : c.title)}</b> <span class="muted">${route}</span>
          <span class="badge ${cls}">${charterStatus(c.status)}</span></div>
          <div class="muted">${detail}</div>${actions ? `<div class="row">${actions}</div>` : ''}</li>`;
    })
    .join('');
  return `<h2>${t('charter.heading')}</h2><ul class="charter-list">${rows}</ul>`;
}

/** Fahrender Zug: aktuelle Geschwindigkeit und nächster Halt (mit Ankunft bzw. Abfahrt). */
function motionText(run: api.Run): string {
  const m = live.motion(run.id);
  if (!m) return '';
  const speed = `<b>${Math.round(m.kmh)} km/h</b>`;
  const name = m.halt >= 0 ? run.halt_names[m.halt] : undefined;
  if (!name) return speed;
  const changed = trackChange(run.halt_tracks?.[m.halt]);
  const track = changed ? ` <span class="warn" title="${t('motion.trackTip')}">(${esc(changed)})</span>` : '';
  if (m.stopped) return `${speed} · ${t('motion.stopped', { name: esc(name), track, time: duration(m.inReal) })}`;
  return `${speed} · ${t('motion.next', { name: esc(name), track, time: duration(m.inReal) })}`;
}

/** Gleiswechsel an einem Halt: „3|2“ = Gleis 3 statt 2, „|“ = anderes Gleis (alte Fahrten: fertiger Text). */
function trackChange(s: string | undefined): string {
  if (!s) return '';
  const i = s.indexOf('|');
  if (i < 0) return s;
  const got = s.slice(0, i), want = s.slice(i + 1);
  return got && want ? t('motion.trackInstead', { got, want }) : t('motion.otherTrack');
}

/** Detailansicht eines Zuges (im eigenen Fenster). */
/** Umlauf eines Zuges als Link in den Reiter Takt (Fenster mit den Details des Umlaufs). */
const schedLink = (v: Vehicle) =>
  v.schedule_id
    ? `<button class="link" data-goto-sched="${v.schedule_id}">${t('veh.openSched', { name: esc(v.schedule ?? '') })}</button>`
    : t('veh.schedTab', { name: esc(v.schedule ?? '') });

function vehicleDetailHTML(v: Vehicle): string {
  const run = runOf(v.id);
  const head = dialogHead(esc(v.name), esc(v.spec?.summary ?? ''));
  if (!v.place) {
    return `${head}${stripHTML(v.composition)}
      <div>${run ? `${t('veh.toward', { name: esc(run.end_name), time: `<span data-eta-run="${run.id}">${duration(live.remainingReal(run))}</span>` })}
        ${run.attached?.length ? `<br><span class="muted">${t('veh.coupled', { name: esc(run.vehicle_name) })}</span>` : ''}
        <br><span data-motion-run="${run.id}">${motionText(run)}</span>
        ${breakdownHTML(run)}
        <br><span class="warn" data-wait-run="${run.id}">${esc(waitingState(run))}</span>
        <br><span class="muted" data-load-run="${run.id}">${loadText(run)}</span><br>
        <button class="link" data-follow="${run.id}">${followRun === run.id ? t('veh.stopFollow') : t('veh.follow', { camera: CAMERA })}</button>
        <div data-load-detail="${run.id}" class="muted">${cachedRunLoad(run.id) ?? t('veh.loadingPax')}</div>` : `<span class="muted">${t('sched.onTheMove')}</span>`}</div>
      ${v.schedule ? `<p class="muted">${t('veh.inSched', { link: schedLink(v) })}</p>` : ''}`;
  }
  if (editing?.vehicleId === v.id) return `${head}${editorHTML(v)}`;
  const inRepair = !!v.repair_until && Date.parse(v.repair_until) > Date.now();
  const repairBtn =
    v.at_base && !inRepair && (v.broken || v.condition < 0.995)
      ? `<button data-repair="${v.id}" ${v.repair_price > me!.player.money ? 'disabled' : ''}>${v.broken ? t('veh.repair') : t('veh.service')} (${eur(v.repair_price)}, ${Math.round(v.repair_minutes)} min)</button>`
      : '';
  const baseTools = v.at_base
    ? `<button data-edit="${v.id}">${t('veh.rebuild')}</button><button data-sell="${v.id}">${t('veh.sell')}</button>${repairBtn}`
    : '';
  const state = v.broken
    ? `<div class="error">${v.at_base ? t('veh.brokenHere') : t('veh.brokenAway')}</div>`
    : inRepair
      ? `<div class="warn">${t('veh.inWorkshop', { time: gameClockAt(v.repair_until!) })}</div>`
      : '';
  const canGo = !v.broken && !inRepair && !v.schedule;
  return `${head}${stripHTML(v.composition)}${specHTML(v.composition)}
      <div>${t('veh.standsAt', { name: esc(v.location_name ?? '?') })}${v.at_base ? ` <span class="muted">${t('veh.base')}</span>` : ''}
        · ${conditionHTML(v.condition)}</div>
      ${state}
      ${v.schedule ? `<div class="muted">${t('veh.inSched', { link: schedLink(v) })}</div>` : ''}
      ${v.cargo?.length ? `<div>${t('veh.cargo')}<div class="dest-list">${v.cargo.map((c) => `<div><span>${esc(c.good_name)} → ${esc(c.to_name)}${c.via_name ? ` <span class="muted">${t('veh.via', { name: esc(c.via_name) })}</span>` : ''}</span><b>${t('veh.wagons', { n: c.n })}</b></div>`).join('')}</div></div>` : ''}
      <div class="row">
        ${canGo ? `<button data-dispatch="${v.id}">${dispatchFor === v.id ? t('common.cancel') : t('veh.dispatch')}</button>` : ''}
        ${baseTools}
      </div>
      ${dispatchFor === v.id && canGo ? dispatchHTML(v) : ''}`;
}


/** Zugbildung an der Basis: Fahrzeuge an-/abhängen und umsortieren. Vorne = links. */
function editorHTML(v: Vehicle): string {
  const ids = editing!.units;
  const mode = v.spec?.mode ?? catalog.get(ids[0])?.mode;
  const check = trainCheck(ids, v.home_base);
  return `
    <p class="muted">${t('edit.intro')}</p>
    ${stripHTML(ids, true)}
    ${specHTML(ids)}
    ${check === 'loading' ? '' : check ? `<p class="error">${esc(check)}</p>` : ''}
    ${partsEditHTML(v, ids)}
    ${rebuildCostHTML(v, ids)}
    <div class="row">
      <button data-edit-save="${v.id}">${t('common.save')}</button>
      <button data-edit-cancel>${t('common.cancel')}</button>
    </div>
    <h2>${t('edit.attach')}</h2>
    ${catalogHTML(mode, v.gauge, baseFit(v.home_base))}
    <h2>${t('edit.presets')}</h2>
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
      .then(() => renderSoon());
  }
  return myPresets ?? [];
}

/** Prüft eine Zusammenstellung beim Server (Kupplung, Länge, Antrieb). null = in Ordnung. */
function trainCheck(ids: string[], baseId?: number): string | null | 'loading' {
  if (!ids.length) return t('edit.noVehicle');
  const key = `${baseId ?? 0}:${ids.join(',')}`;
  const cached = trainChecks.get(key);
  if (cached !== undefined) return cached;
  trainChecks.set(key, 'loading');
  void api
    .checkTrain(ids, baseId)
    .then((r) => trainChecks.set(key, r.error ?? null))
    .catch(() => trainChecks.set(key, null)) // im Zweifel entscheidet der Server beim Kauf
    .then(() => renderSoon());
  return 'loading';
}

// ── Fahrzeugkatalog im Editor: filterbare Liste statt Dropdown ─────────────────
// Filter bleiben beim Neuzeichnen erhalten (und gelten für Umbau und Kauf gleichermaßen).
function savePresetHTML(ok: boolean): string {
  return `<div class="row">
      <input data-preset-name placeholder="${t('edit.presetName')}" maxlength="60">
      <button data-preset-save ${ok ? '' : 'disabled'}>${t('edit.presetSave')}</button>
    </div>
    <p class="muted">${t('edit.presetNote')}</p>`;
}

/** Zug-Editor an einer Basis: neuen Zug zusammenstellen, kaufen oder als Schnellauswahl speichern. */
function composeHTML(): string {
  const e = editing!;
  const b = me!.bases.find((x) => x.id === e.baseId);
  const head = dialogHead(t('compose.title'), b && t('compose.sub', { name: esc(b.station_name), mode: esc(baseModeLabel(b)) }));
  if (!b) return `${head}<p class="muted">${t('compose.noBase')}</p>`;
  const ids = e.units;
  const check = trainCheck(ids, b.id);
  const ok = check === null;
  const price = Math.round(ids.reduce((s, id) => s + (catalog.get(id)?.price ?? 0), 0) * 100 * (me?.price_factor ?? 1)); // Ereignis: Rabatt/Aufschlag
  const locked = ids.some((id) => !unlocked(catalog.get(id)?.unlock));
  const full = b.used >= b.slots;
  const reason = full
    ? t('compose.full')
    : locked
      ? t('compose.locked')
      : price > me!.player.money
        ? t('compose.noMoney')
        : '';
  const mine = ensureMyPresets().filter((p) => presetFits(p, b.mode, b.gauge));
  const mineList = mine.length
    ? `<ul class="preset-list">${mine
        .map(
          (p) => `<li><span><b>${esc(p.name)}</b><br><span class="muted">${t('compose.vehicles', { n: p.units.length })} · ${eur(presetPrice(p))}</span></span>
            <span class="route-actions"><button class="link" data-preset-load="${p.id}">${t('compose.load')}</button>
            <button class="icon" data-preset-delete="${p.id}" title="${t('compose.delete')}">✕</button></span></li>`,
        )
        .join('')}</ul>`
    : `<p class="muted">${t('compose.noPresets')}</p>`;
  return `${head}
    <p class="muted">${t('compose.intro')}</p>
    ${ids.length ? stripHTML(ids, true) : ''}
    ${specHTML(ids)}
    ${check === 'loading' ? `<p class="muted">${t('compose.checking')}</p>` : check ? `<p class="${ids.length ? 'error' : 'muted'}">${esc(check)}</p>` : ''}
    <div class="row">
      <button data-compose-buy ${ok && !reason ? '' : 'disabled'}>${ids.length ? t('compose.buyFor', { price: eur(price) }) : t('compose.buy')}</button>
      ${reason && ids.length ? `<span class="warn">${reason}</span>` : ''}
    </div>
    <h2>${t('compose.pick')}</h2>
    ${catalogHTML(b.mode, b.gauge, baseFit(b.id))}
    <h2>${t('edit.presets')}</h2>
    ${savePresetHTML(ok)}
    ${mineList}`;
}

/** Hinweis, wenn die Trasse belegt ist (Zeiten in Echtzeit). */
function waitText(q: Quote): string {
  const parts = [];
  if (q.delay > 1) parts.push(t('wait.delay', { time: duration(q.delay / clock.speed) }));
  if (q.wait > 1) parts.push(t('wait.onRoute', { time: duration(q.wait / clock.speed) }));
  return parts.length ? `<br><span class="warn">${t('wait.busy', { list: parts.join(', ') })}</span>` : '';
}

/** Steht der Zug gerade vor einem belegten Abschnitt oder wartet er auf die Abfahrt? */
/** Zustand eines Zuges in Prozent, farbig. */
function conditionHTML(c: number): string {
  // Schwellen wie die automatische Wartung (game.MaintDueAt / MaintUrgentAt)
  const cls = c > 0.8 ? 'ok' : c > 0.6 ? 'warn' : 'error';
  const due = c > 0.8 ? '' : c > 0.6 ? t('cond.due') : t('cond.urgent');
  return `${t('cond.label')} <span class="${cls}">${fmtPct(c)}${due}</span>`;
}

/** Liegengeblieben? Restzeit bis zum Abschleppen (echte Sekunden) oder null. */
function towIn(run: api.Run): number | null {
  if (!run.broken_since) return null;
  return Math.max(0, (Date.parse(run.broken_since) + api.BREAKDOWN_MINUTES * 60000 - Date.now()) / 1000);
}

/** Fahrten, deren Entstören gerade läuft – der Knopf bleibt dann auch nach dem Neuzeichnen gesperrt. */
const fixing = new Set<number>();

function breakdownHTML(run: api.Run): string {
  const left = towIn(run);
  if (left === null) return '';
  const button = fixing.has(run.id)
    ? `<button disabled>${t('fault.fixing')}</button>`
    : `<button data-fix="${run.id}" ${(run.fix_price ?? 0) > (me?.player.money ?? 0) ? 'disabled' : ''}>${t('fault.fix', { price: eur(run.fix_price ?? 0) })}</button>`;
  return `<div class="error">${t('fault.text', { time: `<span data-tow-run="${run.id}">${duration(left)}</span>` })}</div>
    ${button}`;
}

/** Worauf wartet ein Zug gerade? Fahrt-ID der blockierenden Fahrt oder 0. */
function currentBlocker(run: api.Run): number {
  if (run.broken_since) return 0;
  const el = live.gameElapsed(run);
  if (el < 0) return run.profile.delay_by ?? 0;
  return run.profile.waits?.find((x) => el >= x.arr && el < x.arr + x.dur)?.by ?? 0;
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
      return t(r === first ? 'wait.behindBroken' : 'wait.jamBroken', { name: r.vehicle_name });
    }
    id = currentBlocker(r);
  }
  return t('wait.for', { name: first.vehicle_name });
}

function waitingState(run: api.Run): string {
  if (run.broken_since) return '';
  const el = live.gameElapsed(run);
  const why = blockerText(run);
  const reason = why ? ` – ${why}` : '';
  if (el < 0) return t('wait.depart', { reason, time: duration(-el / clock.speed) });
  const w = run.profile.waits?.find((x) => el >= x.arr && el < x.arr + x.dur);
  return w ? t('wait.left', { reason, time: duration((w.arr + w.dur - el) / clock.speed) }) : '';
}

/** Umbaukosten wie auf dem Server: neue Fahrzeuge zum Neupreis, abgehängte bringen den Verkaufserlös. */
/** Umbau mit Teilen: je Gelenkfahrzeug Länge (reale Teilzahlen) und Endteil wählen. */
function partsEditHTML(v: Vehicle, ids: string[]): string {
  const rows = articulated(ids, (id) => catalog.get(id), families)
    .map((a, i) => {
      const f = a.family;
      const lens = f.sections.length > 1
        ? `<label>${t('parts.length')} <select data-parts-len="${i}">${f.sections
            .map((n) => `<option value="${n}" ${n === a.sections ? 'selected' : ''}>${t('parts.sections', { n })}</option>`)
            .join('')}</select></label>`
        : '';
      const tails = f.tail && f.tail_cab
        ? `<label>${t('parts.tail')} <select data-parts-cab="${i}">
            <option value="0" ${a.cab ? '' : 'selected'}>${t('parts.noCab')}</option>
            <option value="1" ${a.cab ? 'selected' : ''}>${t('parts.cab')}</option></select></label>`
        : '';
      return lens || tails ? `<div class="parts-row"><b>${esc(f.name)}</b>${lens}${tails}</div>` : '';
    })
    .join('');
  if (!rows) return '';
  const sched = v.schedule ? `<p class="warn">${t('parts.inSched', { name: esc(v.schedule) })}</p>` : '';
  return `<h2>${t('parts.heading')}</h2>${rows}${sched}`;
}

function rebuildCostHTML(v: Vehicle, next: string[]): string {
  const old = v.composition;
  const rebuilt = partsRebuild(old, next, (id) => catalog.get(id), families);
  const fee = partsFee(rebuilt, (id) => catalog.get(id), partsFeeShare);
  const workshop = rebuilt.length
    ? `<p class="muted">${t('rebuild.workshop', { fee: eur(fee), share: fmtPct(partsFeeShare) })}</p>`
    : '';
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
  const total = cost + fee;
  if (total === 0) return workshop;
  return (total > 0
    ? `<p>${t('rebuild.costs', { amount: eur(total) })}${total > me!.player.money ? ` <span class="error">${t('rebuild.noMoney')}</span>` : ''}</p>`
    : `<p>${t('rebuild.earns', { amount: eur(-total) })}</p>`) + workshop;
}

/** Züge, die sich an v ankuppeln lassen (Flügelzug): eigene, am selben Ort bereit, gleiche
 *  Verkehrsart und Spurweite, nicht im Umlauf. Ob die Kupplung passt, prüft der Server. */
function couplingCandidates(v: Vehicle): Vehicle[] {
  const mode = (x: Vehicle) => catalog.get(x.composition[0] ?? '')?.mode;
  return me!.vehicles.filter(
    (x) =>
      x.id !== v.id && x.place === v.place && !x.broken && !x.schedule && x.gauge === v.gauge && mode(x) === mode(v) &&
      !(x.repair_until && Date.parse(x.repair_until) > Date.now()),
  );
}

function couplingHTML(v: Vehicle, candidates: Vehicle[]): string {
  if (!candidates.length) return '';
  const chosen = coupled.get(v.id) ?? [];
  return `<details class="coupling" ${chosen.length ? 'open' : ''}>
      <summary>${t('couple.summary')}${chosen.length ? ` <b>(${chosen.length})</b>` : ''}</summary>
      <p class="muted">${t('couple.note')}</p>
      ${candidates
        .map(
          (x) => `<label class="couple-row"><input type="checkbox" data-couple="${v.id}:${x.id}" ${chosen.includes(x.id) ? 'checked' : ''}>
            <b>${esc(x.name)}</b> <span class="muted">${esc(x.spec?.summary ?? '')}</span></label>`,
        )
        .join('')}
    </details>`;
}

function dispatchHTML(v: Vehicle): string {
  const candidates = couplingCandidates(v);
  const chosen = (coupled.get(v.id) ?? []).filter((id) => candidates.some((x) => x.id === id));
  const parts = [v, ...chosen.map((id) => candidates.find((x) => x.id === id)!)];
  const routes = saved.filter((r) => r.status === 'ok' && r.start_place === v.place && parts.every((x) => compatible(x, r)));
  if (!routes.length) {
    return `${couplingHTML(v, candidates)}<p class="muted">${t('disp.noRoute', { name: esc(v.location_name ?? '?') })}</p>`;
  }
  const q = quotes.get(v.id);
  if (q === undefined) {
    quotes.set(v.id, 'loading');
    void api
      .loadQuotes(v.id, chosen)
      .then((list) => quotes.set(v.id, list))
      .catch((err: Error) => quotes.set(v.id, chosen.length ? { error: err.message } : []))
      .then(() => dispatchFor === v.id && renderSoon());
  }
  if (q && !Array.isArray(q) && q !== 'loading') {
    return `${couplingHTML(v, candidates)}<p class="error">${esc(q.error)}</p>`;
  }
  const quoteOf = (id: number) => (Array.isArray(q) ? q.find((x) => x.route_id === id) : undefined);
  return `${couplingHTML(v, candidates)}<p class="muted">${t('disp.pick')}</p>
    ${routes
      .map((r) => {
        const quote = quoteOf(r.id);
        const cost = quote
          ? quote.error
            ? `<br><span class="error">${esc(quote.error)}</span>`
            : `<br>${t('disp.fee', { total: eur(quote.fee.total) })} <span class="muted">${t('disp.feeParts', { track: eur(quote.fee.track), stations: eur(quote.fee.stations), time: duration(quote.duration / clock.speed) })}</span>${waitText(quote)}`
          : q === 'loading' ? `<br><span class="muted">${t('disp.feeLoading')}</span>` : '';
        const blocked = !!quote?.error || (!!quote && quote.fee.total > me!.player.money);
        return `<button class="option" data-go="${v.id}:${r.id}" ${blocked ? 'disabled' : ''}>
          <span class="swatch" style="background:${OWN}"></span>
          <span><b>${esc(r.name)}</b><br><span class="muted">${esc(r.halts[0]?.name ?? '?')} → ${esc(r.halts.at(-1)?.name ?? '?')} · ${t('disp.halts', { n: r.halts.length })} · ${km(r.length_m)}</span>${cost}</span>
        </button>`;
      })
      .join('')}`;
}

function basesHTML(): string {
  const m = me!;
  // alphabetisch nach Station, damit man sie in langen Listen findet
  const rows = [...m.bases]
    .sort((a, b) => a.station_name.localeCompare(b.station_name, locale()))
    .map((b) => {
      const chosen = buyChoice.get(b.id);
      // fertige Züge (wenige je Verkehrsart) und die eigene Schnellauswahl
      const options = presets.filter((p) => p.shop && presetFits(p, b.mode, b.gauge));
      const mine = ensureMyPresets().filter((p) => presetFits(p, b.mode, b.gauge));
      const fit = baseFit(b.id);
      const option = (value: string, p: { id?: string | number; name: string; units: string[] }) => {
        // eigene Züge (Zahl-IDs) nach ihren Fahrzeugen, Vorlagen nach der Prüfung des Servers
        const unfit = fitReason(fit, typeof p.id === 'string' ? { id: p.id, units: p.units } : { units: p.units });
        const ok = presetUnlocked(p) && !unfit;
        const us = p.units.map((id) => catalog.get(id)).filter((u): u is UnitType => !!u);
        const dir = us.length ? `${trainDir(us).key === 'both' ? '↔' : '→'} ` : '';
        const power = powerInfo(us);
        const title = unfit ? t('base.unfit', { reason: unfit }) : power?.title ?? '';
        const mark = unfit ? '⛔ ' : presetUnlocked(p) ? '' : '🔒 ';
        return `<option value="${value}" ${ok ? '' : 'disabled'} ${value === chosen ? 'selected' : ''} ${title ? `title="${esc(title)}"` : ''}>${mark}${dir}${power ? `${power.icon} ` : ''}${esc(p.name)} – ${eur(presetPrice(p))}</option>`;
      };
      const full = b.used >= b.slots;
      const open =baseOpen.get(b.id) ?? m.bases.length === 1;
      return `<li class="vehicle base-item">
          <details data-base-details="${b.id}" ${open ? 'open' : ''}>
            <summary><b>${esc(b.station_name)}</b> <span class="muted">${t('base.summary', { mode: esc(baseModeLabel(b)), cls: b.size_class, used: b.used, slots: b.slots })}</span></summary>
            <div>${t('base.slots', { used: b.used, slots: b.slots })}
              <button class="link" data-slot="${b.id}" ${b.slot_price > m.player.money ? 'disabled' : ''}>${t('base.addSlot', { price: eur(b.slot_price) })}</button></div>
            <div class="row">
              <select data-buy-preset="${b.id}">
                <optgroup label="${t('base.ready')}">${options.map((p) => option(p.id, p)).join('')}</optgroup>
                ${mine.length ? `<optgroup label="${t('base.mine')}">${mine.map((p) => option(`mine:${p.id}`, p)).join('')}</optgroup>` : ''}
              </select>
              <button data-buy="${b.id}" ${full ? `disabled title="${t('compose.full')}"` : ''}>${t('base.buy')}</button>
            </div>
            <div class="row"><button data-compose="${b.id}">${t('base.compose')}</button></div>
            <p class="muted">${t('base.composeNote')}</p>
          </details>
        </li>`;
    })
    .join('');
  const pick = pickingBase
    ? `<p class="warn">${t('base.pick')}</p>
       <button data-pick-cancel>${t('common.cancel')}</button>`
    : `<button data-pick-base>${t('base.new')}</button>`;
  const dev = m.dev_mode
    ? `<h2>${t('base.dev')}</h2><div class="row"><button data-grant="10000">+${eur(10000)}</button><button data-grant="100000">+${eur(100000)}</button></div>`
    : '';
  const start = m.bases.length || tutStep() >= 0 // bei laufendem Tutorial erklärt das die Karte oben
    ? ''
    : `<p>${t('base.start')}</p>
       <p class="muted">${t('base.startNote')}</p>`;
  return `
    ${start}
    <p class="muted">${t('base.intro')}</p>
    ${m.bases.length ? `<ul class="vehicles">${rows}</ul>` : ''}
    ${pick}
    ${dev}`;
}

function routesHTML(): string {
  const list = saved.length
    ? saved
        .map((r) => {
          const halts = r.halts ?? [];
          // Nach einem Neuimport automatisch neu verlegt: übernehmen oder im Planer korrigieren (auch im Umlauf).
          const fixable = r.status === 'review' && r.route.steps.length > 0;
          // Kein Nachbau gefunden: im Planer neu anlegen – ab dem Starthalt oder, wenn es ihn nicht mehr
          // gibt, ab einem auf der Karte gewählten (auch im Umlauf, gleich viele Halte).
          const relay = r.status === 'review' && !r.route.steps.length;
          const accept = fixable
            ? ` <button class="link" data-route-accept="${r.id}" title="${t('routes.acceptTip')}">${t('routes.accept')}</button>`
            : '';
          const review =
            r.status === 'review'
              ? `<div class="warn">${t('routes.check', { problem: esc(r.problem ?? '') })}${accept}${r.route.steps.length ? '' : t('routes.relay')}</div>`
              : '';
          const notes = (r.notes ?? []).map((n) => `<div class="route-note muted">ⓘ ${esc(n)}</div>`).join('');
          const scheds = r.schedules ?? [];
          const inSched = scheds.length
            ? `<div class="route-scheds muted">${t('routes.inSched', { list: scheds.map((s) => `<button class="link" data-goto-sched="${s.id}">${esc(s.name)}</button>`).join(', ') })}</div>`
            : '';
          const replan = relay
            ? `<button class="icon" data-route-replan="${r.id}" title="${scheds.length ? t('routes.relayTipSched') : t('routes.relayTip')}">⤳</button>`
            : fixable
            ? `<button class="icon" data-route-replan="${r.id}" title="${scheds.length ? t('routes.replanTipSched') : t('routes.replanTip')}">⤳</button>`
            : scheds.length
            ? `<button class="icon" disabled title="${esc(t('routes.lockedTip', { list: scheds.map((s) => t('fmt.quoted', { name: s.name })).join(', ') }))}">⤳</button>`
            : `<button class="icon" data-route-replan="${r.id}" title="${t('routes.editTip')}">⤳</button>`;
          const variant = scheds.length && (r.route.steps.length || relay)
            ? `<button class="icon" data-route-variant="${r.id}" title="${t('routes.variantTip')}">⧉</button>`
            : '';
          return `<li class="${r.id === shownRoute ? 'active' : ''}" data-show="${r.id}">
              <div><b>${esc(r.name)}</b><br>
              <span class="muted">${esc(halts[0]?.name ?? '?')} → ${esc(halts.at(-1)?.name ?? '?')} · ${t('disp.halts', { n: halts.length })} · ${km(r.length_m)}</span>${inSched}${notes}${review}</div>
              <span class="route-actions">${replan}${variant}<button class="icon" data-route-edit="${r.id}" title="${t('routes.renameTip')}">✎</button><button class="icon" data-delete="${r.id}" title="${t('compose.delete')}">✕</button></span>
            </li>`;
        })
        .join('')
    : `<li class="muted">${t('routes.none')}</li>`;
  return `
    <p>${t('routes.newHint')}</p>
    <p class="muted">${t('routes.zoneHint')}</p>
    <ul class="routes">${list}</ul>`;
}

/** Haltestellen auf dem Fahrweg eines Zuglaufs: Position, Haltestelle, Kilometer ab Start, Bereich. */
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

/** Nach einem Neuimport automatisch neu verlegten Fahrweg übernehmen. */
async function onAcceptRoute(id: number) {
  const r = saved.find((s) => s.id === id);
  if (!r) return;
  await act(() => api.updateRoute(id, { accept: true }), t('routes.accepted', { name: r.name }));
  await loadSaved();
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
    t('routes.saved', { name }),
  );
  if (failed) return; // Fenster offen lassen, Meldung steht im Panel
  await loadSaved();
  openRouteEdit(null);
}

/** Beschreibung einer farbigen Option: Name, Halte unterwegs, wohin sie führt. */
function lineButton(c: LineChoice, i: number): string {
  const stopsOnWay = unique(
    c.preview
      .map((s) => graph.stopAt(graph.exit(s)))
      .filter((s) => s !== undefined && !graph.zoneOf(s.node))
      // mit Gleis, damit man z. B. in einer Wendeschleife sieht, welcher Bahnsteig zuerst kommt
      .map((s) => (s!.trackRef ? `${s!.station} ${t('common.track', { ref: s!.trackRef })}` : s!.station)),
  );
  const end = c.preview[c.preview.length - 1];
  const zone = graph.entersZone(end);
  const onward = graph.continuations(end).length;
  const here = view && 'zone' in view ? view.zone : undefined;
  const until =
    zone && zone.id === here?.id
      ? t('line.loop')
      : zone
        ? t('line.until', { name: esc(zone.name) })
        : onward === 0
          ? t('line.untilEnd')
          : t('line.untilSwitch');
  const via = stopsOnWay.length ? `${t('line.via', { list: esc(stopsOnWay.slice(0, 3).join(', ')) + (stopsOnWay.length > 3 ? ' …' : '') })} · ` : '';
  // Name der Strecke hinter der Ausfahrt bzw. Weiche: ab dem letzten angehängten Schritt
  // (Ausfahrtsgleis) das erste Gleis mit Namen.
  const name = c.preview
    .slice(c.append.length - 1)
    .map((s) => graph.path(s.path).name)
    .find((n) => n);
  // Baustelle auf dem Weg: befahrbar, aber Langsamfahrstelle
  const site = c.preview.some((s) => graph.path(s.path).construction)
    ? `<span class="warn" title="${t('line.siteTip')}">${t('line.site')}</span><br>`
    : '';
  // Durchschnittsgeschwindigkeit zuerst (Hauptgleis gegen langsames Nebengleis), dann die Weichenfahrten
  const speed =
    c.kmh !== undefined
      ? `<span title="${t('line.speedTip', { until: until.replace(/<[^>]*>/g, '') })}">Ø ${Math.round(c.kmh)} km/h</span> · `
      : '';
  const switches =
    c.switches === 0
      ? t('line.noDiverge')
      : `<span class="warn" title="${t('line.divergeTip')}">${t('line.diverge', { n: c.switches })}</span>`;
  const rec = c.recommended
    ? ` <span class="badge" title="${t('line.recTip')}">${t('line.rec')}</span>`
    : '';
  return `<button class="option" data-option="${i}">
      <span class="swatch" style="${swatchStyle(i)}"></span>
      <span>${site}${name ? `<b>${esc(name)}</b>${rec}<br>` : rec ? `${rec.trim()}<br>` : ''}${c.side ? `<b>${esc(c.side)}</b><br>` : ''}${c.track ? `${esc(c.track)}<br>` : ''}<span class="muted">${speed}${switches}</span><br><span class="muted">${via}${until}, ${km(graph.length(c.preview))}</span></span>
    </button>`;
}

function haltButton(h: HaltChoice, i: number): string {
  const label = h.anyTrack
    ? t('halt.any', { name: esc(h.stop.station) })
    : `${esc(h.stop.station)}${h.stop.trackRef ? t('halt.track', { ref: esc(h.stop.trackRef) }) : ''}`;
  return `<button class="option" data-halt-choice="${i}">
      <span class="swatch halt"></span><span>${label}</span>
    </button>`;
}

function decisionHTML(v: View): string {
  // Filter Stromversorgung: unpassende Ausfahrten ausblenden (Index bleibt der in v.lines)
  const hidden = v.lines.filter((c) => !lineFits(c)).length;
  const lines =
    v.lines.map((c, i) => (lineFits(c) ? lineButton(c, i) : '')).join('') +
    (hidden
      ? `<p class="muted">${t('dec.hidden', { n: hidden })}</p>`
      : '');
  const deadEnd = `<p class="warn">${t('dec.deadEnd')}</p>`;
  // Weg im Bahnhofsbereich selbst wählen (Weiche für Weiche) – in großen Bahnhöfen der Weg zu einem
  // bestimmten Gleis beim Durchfahren
  const manual = (many: boolean) =>
    `<p class="muted">${many ? t('dec.many') : ''}<button class="link" data-manual="1"
      title="${t('dec.manualTip')}">${t('dec.manual')}</button></p>`;
  const reverseBtn = `<button class="option" data-reverse><span class="swatch rev">⟲</span><span>${t('dec.reverse')}</span></button>`;
  switch (v.mode) {
    case 'manual':
      return `
        <p>${t('dec.manualHead', { zone: esc(v.zone.name) })}${v.stop ? t('dec.here', { name: esc(v.stop.station) + (v.stop.trackRef ? t('halt.track', { ref: esc(v.stop.trackRef) }) : '') }) : ''}</p>
        ${v.stop && !planner.halts.has(planner.steps.length) && planner.steps.length > 0 ? `<button class="option" data-halt-here><span class="swatch rev">■</span><span>${t('dec.haltHere')}</span></button>` : ''}
        ${v.lines.length ? `<p class="muted">${t('dec.pickHere')}</p>${lines}` : `<p class="muted">${t('dec.trackEnd')}</p>`}
        ${v.canReverse ? reverseBtn : ''}
        <p class="muted"><button class="link" data-manual="0">${t('dec.backToHalt')}</button></p>`;
    case 'open':
      if (!v.lines.length && !v.canReverse) return deadEnd;
      return `
        ${v.lines.length ? `<p class="muted">${t('dec.pickOpen')}</p>${lines}` : `<p class="muted">${t('dec.trackEnd')}</p>`}
        ${v.canReverse ? reverseBtn : ''}`;
    case 'zoneEntry':
      if (!v.lines.length && !v.halts.length) return deadEnd;
      return `
        <p>${t('dec.zoneEntry', { zone: esc(v.zone.name) })}</p>
        ${v.halts.length ? `<p class="muted">${t('dec.haltAt')}</p>${v.halts.map(haltButton).join('')}` : ''}
        ${v.lines.length ? `<p class="muted">${t('dec.through')}</p>${lines}` : ''}
        ${manual(v.many)}`;
    case 'zoneHalt':
      return `
        <p>${t('dec.haltIn', { name: esc(v.stop.station) })}${v.stop.trackRef ? t('halt.track', { ref: esc(v.stop.trackRef) }) : ''}${planner.anyTrack.has(planner.steps.length) ? ` <span class="muted">${t('dec.anyTrack')}</span>` : ''}</p>
        ${v.lines.length ? `<p class="muted">${t('dec.exitOrSave')}</p>${lines}` : `<p class="muted">${t('dec.noExit')}</p>`}
        ${manual(v.many)}`;
    case 'zoneStart':
      if (!v.lines.length) return deadEnd;
      return `<p class="muted">${t('dec.exitFrom', { zone: esc(v.zone.name) })}</p>${lines}${manual(v.many)}`;
  }
}

/** Namensvorschlag für einen neuen Zuglauf: „Starthalt - Endhalt“. */
function routeNameSuggestion(): string {
  const along = planner.stopsAlong();
  const halts = along.filter(({ pos }) => pos === 0 || pos === planner.steps.length || planner.halts.has(pos));
  return joinStops([halts[0]?.stop.station, halts.at(-1)?.stop.station]);
}

function planningHTML(): string {
  const stops = planner
    .stopsAlong()
    .map(({ pos, stop, inZone }) => {
      const isTip = pos === planner.steps.length && pos > 0;
      const canTurn = !inZone && pos > 0 && pos < planner.steps.length && graph.canReverse(planner.nodeAt(pos));
      const any = planner.anyTrack.has(pos) ? ` <span class="muted">${t('plan.anyPlatform')}</span>` : '';
      const track = stop.trackRef && !planner.anyTrack.has(pos) ? ` <span class="muted">${t('common.track', { ref: esc(stop.trackRef) })}</span>` : '';
      return `<li>
          <label><input type="checkbox" data-halt="${pos}" ${planner.halts.has(pos) ? 'checked' : ''} ${pos === 0 ? 'disabled' : ''}>
          ${esc(stop.station)}${track}${any}${isTip ? ` <span class="muted">${t('plan.tip')}</span>` : ''}</label>
          <span class="stop-actions">${
            planner.canAnyTrack(pos)
              ? `<button class="link" data-any-track="${pos}" title="${planner.anyTrack.has(pos) ? t('plan.fixedTip') : t('plan.anyTip')}">${planner.anyTrack.has(pos) ? t('plan.fixed') : t('plan.any')}</button>`
              : ''
          }${canTurn ? `<button class="link" data-turn="${pos}">${t('plan.turn')}</button>` : ''}
          ${pos < planner.steps.length && (pos === 0 || planner.halts.has(pos)) ? `<button class="link" data-truncate="${pos}" title="${t('plan.truncateTip')}">✂</button>` : ''}</span>
        </li>`;
    })
    .join('');

  const result = planner.result();
  const edit = planner.editing;
  const saveForm = edit
    ? `<form id="save" class="edit">
      <input name="name" placeholder="${t('plan.namePh')}" required value="${esc(edit.name)}">
      ${edit.locked ? '' : `<button type="submit" value="replace" ${result ? '' : 'disabled'} title="${t('plan.replaceTip', { name: esc(edit.name) })}">${t('common.save')}</button>`}
      <button type="submit" value="variant" ${result ? '' : 'disabled'} title="${t('plan.variantTip')}">${t('plan.saveVariant')}</button>
    </form>
    ${edit.locked ? `<p class="muted">${t('plan.locked')}</p>` : ''}
    ${edit.oldHalts?.length ? `<p class="muted">${t('plan.oldHalts', { n: edit.oldHalts.length, list: edit.oldHalts.map(esc).join(' – ') })}</p>` : ''}`
    : `<form id="save">
      <input name="name" placeholder="${t('plan.namePh')}" required value="${esc(routeNameTyped ?? routeNameSuggestion())}" data-route-name>
      <button type="submit" ${result ? '' : 'disabled'}>${t('common.save')}</button>
    </form>`;
  const saveErr = saveError && saveError.plan === planKey() ? `<p class="error">${esc(saveError.text)}</p>` : '';
  return `
    <h2>${edit ? t('plan.editHead', { name: esc(edit.name) }) : t('plan.newHead')}</h2>
    <p>${t('plan.start', { name: esc(graph.stopAt(planner.startNode!)?.station ?? '?') })}</p>
    ${powerFilterHTML()}
    ${view ? decisionHTML(view) : ''}
    <h2>${t('plan.stopsHead')}</h2>
    <p class="muted">${t('plan.stopsNote')}</p>
    <ul class="stops">${stops}</ul>
    <p>${t('plan.length', { km: km(result ? graph.length(result.steps) : 0) })}</p>
    ${result ? powerHTML(result.steps) : ''}
    ${saveErr}
    ${saveForm}
    <div class="row">
      <button data-undo ${planner.canUndo() ? '' : 'disabled'}>${t('plan.undo')}</button>
      <button data-cancel>${t('common.cancel')}</button>
    </div>`;
}

/**
 * Fahrdraht entlang eines Fahrwegs: Warnung, wenn Abschnitte ohne Fahrdraht oder mit einem anderen
 * Stromsystem nur mit bestimmten Fahrzeugen befahrbar sind (Regeln wie game.Train.Check im Server).
 */
function powerHTML(steps: { path: number }[]): string {
  const ps = steps.filter((s) => graph.hasPath(s.path)).map((s) => graph.path(s.path));
  if (!ps.length || ps.some((p) => p.power === '?')) return ''; // Netz ohne Fahrdraht-Angaben geladen
  if (ps.every((p) => p.railway === 'monorail')) return ''; // Schwebebahn: Strom gehört zum System
  const tram = ps[0].railway === 'tram';
  // übliches Stromsystem der Verkehrsart; Stromschiene (U-Bahn, S-Bahn Berlin/Hamburg), wenn der Weg auf einer beginnt
  const railFirst = ps.find((p) => p.power !== '' && p.power !== 'n')?.power.split(';').includes('rail');
  const own = ps[0].railway === 'subway' || railFirst ? 'rail' : tram || ps[0].railway === 'narrow_gauge' ? 'dc' : 'ac';
  let none = 0, other = 0, ok = 0, unknown = 0, run = 0, longest = 0;
  const others = new Set<string>(); // andere Stromsysteme unterwegs
  for (const p of ps) {
    const fits = p.power === '' || p.power.split(';').includes(own); // unbekannt zählt (wie im Server) als passend
    if (p.power === 'n') none += p.length;
    else if (!fits) {
      other += p.length;
      for (const s of p.power.split(';')) others.add(s);
    }
    else if (p.power === '') unknown += p.length;
    else ok += p.length;
    run = fits ? 0 : run + p.length;
    longest = Math.max(longest, run);
  }
  if (!none && !other) {
    if (!ok) return '';
    return unknown
      ? `<p class="muted">${t('pw.partly', { ok: km(ok), unknown: km(unknown) })}</p>`
      : `<p class="muted">${t('pw.full')}</p>`;
  }
  if (!ok && !other) {
    return tram
      ? `<p class="warn">${t('pw.tramNone', { km: km(longest) })}</p>`
      : `<p class="muted">${t('pw.railNone')}</p>`;
  }
  const parts: string[] = [];
  if (none) parts.push(t('pw.none', { km: km(none) }));
  if (other) {
    const names = [...others].filter((s) => s !== 'rail').map((s) => (s === 'ac' ? t('pw.ac') : s === 'dc' ? t('pw.dc') : systemLabel(s)));
    parts.push(t('pw.with', { km: km(other), what: own === 'rail' || !names.length ? t('pw.otherSystem') : names.join(t('pw.or')) }));
  }
  const who = other && !none
    ? tram ? t('pw.tramMulti') : t('pw.railMulti')
    : tram ? t('pw.tramOnly') : t('pw.railOnly');
  return `<p class="warn">${t('pw.summary', { parts: parts.join(', '), who, km: km(longest) })}</p>`;
}

/** Handler für Panel und Fenster – einmal beim Start (siehe actions.ts). */
function registerActions() {
  const afterChange = () => {
    render();
    followTip();
  };
  const selected = (attr: string, id: string) =>
    content.querySelector<HTMLSelectElement>(`[${attr}="${id}"]`)?.value ?? '';

  onEvent('submit', '#signup', (_, e) => {
    e.preventDefault();
    void onSignup(String(new FormData(e.target as HTMLFormElement).get('name') ?? '').trim());
  });
  on('[data-logout]', () => onLogout());
  on('[data-unlink]', (el) => {
    const key = el.dataset.unlink!;
    const label = account?.providers.find((p) => p.key === key)?.label ?? key;
    if (!confirm(t('acct.unlinkConfirm', { label }))) return;
    void act(async () => {
      await api.unlinkIdentity(key);
      account = null;
    }, t('acct.unlinked', { label }));
  });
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
  onEvent('change', '[data-lang]', (el) => void changeLang((el as HTMLSelectElement).value as Lang));
  onEvent('input', '[data-delete-confirm]', (el) => {
    const btn = dialog.querySelector<HTMLButtonElement>('[data-account-delete]');
    if (btn) btn.disabled = (el as HTMLInputElement).value.trim() !== me?.player.name;
  });
  on('[data-account-delete]', async () => {
    const name = dialog.querySelector<HTMLInputElement>('[data-delete-confirm]')?.value.trim() ?? '';
    if (!me || name !== me.player.name || !confirm(t('acct.deleteAsk'))) return;
    try {
      await api.deleteAccount(name);
    } catch (err) {
      message = { text: (err as Error).message, error: true };
      render();
      return;
    }
    accountOpen = false;
    onLogout(false); // Sitzung ist mit dem Konto gelöscht
    await loadAuthState();
    message = { text: t('acct.deleted', { name }) };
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
  on('[data-welcome-close]', () => closeWelcome());
  on('[data-resume-all]', () => void resumeAll());
  on('[data-tut-skip]', () => void onTutorial('skip'));
  on('[data-tut-done]', () => void onTutorial('done'));
  on('[data-tut-restart]', () => void onTutorial('restart'));
  on('[data-hint-ok]', (el) => dismissHint(el.dataset.hintOk!));
  on('[data-hint-off]', () => dismissHint('*'));
  on('[data-hints-reset]', () => {
    seenHints.clear();
    void onTutorial('hints_reset');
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
  onEvent('change', '[data-couple]', (el) => {
    const [lead, id] = el.dataset.couple!.split(':').map(Number);
    const list = (coupled.get(lead) ?? []).filter((x) => x !== id);
    if ((el as HTMLInputElement).checked) list.push(id);
    coupled.set(lead, list);
    quotes.delete(lead); // Gebühr und Fahrzeit gelten für den ganzen Zug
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
  onEvent('input', '[data-cat-q]', (el) => {
    catFilter.q = (el as HTMLInputElement).value;
    applyCatalogFilter();
  });
  // Umbau mit Teilen: Länge bzw. Endteil eines Gelenkfahrzeugs ändern
  const changePart = (el: HTMLElement, len: boolean) => {
    if (!editing) return;
    const i = Number(len ? el.dataset.partsLen : el.dataset.partsCab);
    const a = articulated(editing.units, (id) => catalog.get(id), families)[i];
    if (!a) return;
    const value = Number((el as HTMLSelectElement).value);
    editing.units = withVehicle(editing.units, a, len ? value : a.sections, len ? a.cab : value === 1);
    render();
  };
  onEvent('change', '[data-parts-len]', (el) => changePart(el, true));
  onEvent('change', '[data-parts-cab]', (el) => changePart(el, false));
  onEvent('change', '[data-cat-dir]', (el) => {
    catFilter.dir = (el as HTMLSelectElement).value;
    applyCatalogFilter();
  });
  onEvent('change', '[data-cat-maker]', (el) => {
    catFilter.maker = (el as HTMLSelectElement).value;
    applyCatalogFilter();
  });
  onEvent('change', '[data-cat-power]', (el) => {
    catFilter.power = (el as HTMLSelectElement).value;
    applyCatalogFilter();
  });
  onEvent('change', '[data-cat-freight]', (el) => {
    catFilter.freight = (el as HTMLInputElement).checked;
    applyCatalogFilter();
  });
  onEvent('change', '[data-cat-open]', (el) => {
    catFilter.onlyOpen = (el as HTMLInputElement).checked;
    applyCatalogFilter();
  });
  on('[data-edit-save]', (el) => {
    const units = editing!.units;
    editing = null;
    void act(() => api.rebuildTrain(Number(el.dataset.editSave), units), t('msg.rebuilt'));
  });
  on('[data-edit-cancel]', () => {
    editing = null;
    render();
  });
  // Sonderzug-Auftrag annehmen bzw. ablehnen
  on('[data-charter]', (el) => {
    const accept = el.dataset.charterAccept === '1';
    void act(async () => {
      await api.answerCharter(Number(el.dataset.charter), accept);
      charters = null; // neu laden
    }, accept ? t('msg.charterAccepted') : t('msg.charterDeclined'));
  });
  on('[data-sell]', (el) => {
    const v = me?.vehicles.find((x) => x.id === Number(el.dataset.sell));
    if (v && confirm(t('msg.sellAsk', { name: v.name, price: eur(v.value) }))) void act(() => api.sellVehicle(v.id), t('msg.sold', { name: v.name }));
  });
  // Freischaltungen und Takt
  on('[data-unlock]', (el) => {
    const u = unlocks?.unlocks.find((x) => x.id === el.dataset.unlock);
    if (!u || !confirm(t('msg.unlockAsk', { name: u.name, price: eur(u.price ?? 0) }))) return;
    void act(async () => {
      await api.buyUnlock(u.id);
      unlocks = null;
    }, t('msg.unlocked', { name: u.name }));
  });
  on('[data-draft-add]', () => {
    readDraftForm();
    const id = Number(qa<HTMLSelectElement>('[data-draft-route]')[0]?.value);
    if (id) draftRoutes.push(id);
    if (fluegel()) draft.rowParts = normalizeRows(draft.rowParts, draftRoutes.length, draft.parts);
    render();
  });
  on('[data-draft-remove]', (el) => {
    readDraftForm();
    const i = Number(el.dataset.draftRemove);
    draftRoutes.splice(i, 1);
    if (fluegel()) {
      draft.rowParts.splice(i, 1);
      draft.rowParts = normalizeRows(draft.rowParts, draftRoutes.length, draft.parts);
    }
    render();
  });
  on('[data-draft-parts]', (el) => {
    readDraftForm();
    draft.parts = Number(el.dataset.draftParts);
    draft.rowParts = fluegel() ? normalizeRows(draft.rowParts, draftRoutes.length, draft.parts) : [];
    render();
  });
  on('[data-draft-part-remove]', (el) => {
    readDraftForm();
    const j = Number(el.dataset.draftPartRemove);
    draft.rowParts = normalizeRows(removePart(draft.rowParts, j), draftRoutes.length, draft.parts - 1);
    for (const [id, p] of Object.entries(draft.vehicleParts)) {
      draft.vehicleParts[Number(id)] = p === j ? 0 : p > j ? p - 1 : p;
    }
    draft.parts--;
    render();
  });
  onEvent('change', '[data-draft-toggle]', (el) => {
    readDraftForm();
    const [i, j] = el.dataset.draftToggle!.split(':').map(Number);
    draft.rowParts = togglePart(draft.rowParts, i, j);
    render();
  });
  on('[data-sched-edit]', (el) => {
    const s = schedules?.find((x) => x.id === Number(el.dataset.schedEdit));
    if (!s) return;
    editSchedule(s);
    render();
  });
  on('[data-sched-graph]', (el) => openTimetable(Number(el.dataset.schedGraph)));
  on('[data-dup]', (el) => {
    const src = Number(el.dataset.dup);
    (el as HTMLButtonElement).disabled = true;
    void act(async () => {
      const v = await api.duplicateVehicle(src, true);
      // als angehakter Zug ins Formular – render() liest das Formular vor dem Neuzeichnen ein
      const part = qa<HTMLSelectElement>(`[name="vpart_${src}"]`)[0]?.value;
      qa('#schedule')[0]?.insertAdjacentHTML(
        'beforeend',
        `<input type="hidden" name="vehicle" value="${v.id}">${part !== undefined ? `<input type="hidden" name="vpart_${v.id}" value="${part}">` : ''}`,
      );
      cycleCache = null;
    }, t('msg.dupBought'));
  });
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
  on('[data-conflict-shift]', (el) => {
    const [id, minutes] = el.dataset.conflictShift!.split(':').map(Number);
    void act(async () => {
      await api.applyConflictShift(id, minutes);
      shiftSuggestion.delete(id);
      schedules = null;
    }, t('conflict.shifted', { n: minutes > 0 ? `+${minutes}` : String(minutes) }));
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
    if (!s || !confirm(t('msg.schedDeleteAsk', { name: s.name }))) return;
    void act(async () => {
      await api.deleteSchedule(s.id);
      resetDraft();
      closeSchedule();
      schedules = null;
    }, t('msg.schedDeleted'));
  });
  // Hinweis zur Zahl der Züge aktuell halten
  onEvent('input', '#schedule', () => void updateCycleHint());
  onEvent('submit', '#schedule', (_, e) => {
    e.preventDefault();
    readDraftForm();
    const graph = !!(e as SubmitEvent).submitter?.hasAttribute('data-then-graph');
    const req = {
      name: draft.name.trim(),
      routes: [...draftRoutes],
      interval_min: draft.interval,
      offset_min: draft.offset,
      vehicles: [...draft.vehicles],
      hour_from: draft.hourFrom,
      hour_to: draft.hourTo,
      days: draft.days,
      ...(fluegel() ? { parts: draft.rowParts, vehicle_parts: draftVehicleParts() } : {}),
    };
    const id = draft.id;
    // Wie act(); das Formular bleibt bei einem Fehler offen (Meldung in der Leiste).
    void (async () => {
      try {
        const saved = id === null ? await api.createSchedule(req) : await api.updateSchedule(id, req);
        resetDraft();
        schedView = saved.id; // danach die Details des Umlaufs zeigen
        schedEditing = false;
        schedules = null;
        message = {
          text: id === null
            ? t('msg.schedCreated', { name: req.name })
            : t('msg.schedChanged', { name: req.name }),
        };
        quotes.clear();
        if (graph) {
          schedules = await api.loadSchedules();
          openTimetable(saved.id);
        }
      } catch (err) {
        message = { text: (err as Error).message, error: true };
      }
      if (me) await refreshMe().catch(() => {});
      render();
    })();
  });
  on('[data-fix]', (el) => {
    // sofort sichtbar reagieren – der Server rechnet den Fahrtverlauf neu
    const id = Number(el.dataset.fix);
    if (fixing.has(id)) return;
    fixing.add(id);
    (el as HTMLButtonElement).disabled = true;
    el.textContent = t('fault.fixing');
    void act(async () => {
      try {
        await api.fixRun(id);
      } finally {
        fixing.delete(id);
      }
      await refreshRuns();
    }, t('msg.fixed'));
  });
  on('[data-repair]', (el) => {
    const v = me?.vehicles.find((x) => x.id === Number(el.dataset.repair));
    if (v && confirm(t('msg.repairAsk', { name: v.name, price: eur(v.repair_price), min: Math.round(v.repair_minutes) })))
      void act(() => api.repairVehicle(v.id), t('msg.inWorkshop', { name: v.name }));
  });
  on('[data-slot]', (el) => {
    const b = me?.bases.find((x) => x.id === Number(el.dataset.slot));
    if (b && confirm(t('msg.slotAsk', { name: b.station_name, price: eur(b.slot_price) })))
      void act(() => api.addSlot(b.id), t('msg.slotAdded'));
  });
  on('[data-ledger-reload]', () => {
    ledger = null;
    render();
  });

  // Basen
  onEvent('change', '[data-buy-preset]', (el) => buyChoice.set(Number(el.dataset.buyPreset), (el as HTMLSelectElement).value));
  on('[data-buy]', (el) => {
    const id = el.dataset.buy!;
    const value = selected('data-buy-preset', id);
    buyChoice.set(Number(id), value);
    const mine = value.startsWith('mine:') ? myPresets?.find((p) => `mine:${p.id}` === value) : undefined;
    const what = mine ? { units: mine.units } : { preset: value };
    void act(() => api.buyTrain(Number(id), what), t('msg.trainReady'));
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
    void act(() => api.buyTrain(e.baseId!, { units: [...e.units] }), t('msg.trainReady')); // Editor bleibt offen
  });
  on('[data-preset-save]', () => {
    const e = editing;
    if (!e) return;
    const input = dialog.querySelector<HTMLInputElement>('[data-preset-name]');
    const name = input?.value.trim() || prompt(t('msg.presetPrompt'))?.trim();
    if (!name) return;
    const ids = [...e.units];
    void act(async () => {
      await api.saveMyPreset(name, ids);
      myPresets = null; // neu laden
    }, t('msg.presetSaved', { name }));
  });
  on('[data-preset-load]', (el) => {
    const p = myPresets?.find((x) => x.id === Number(el.dataset.presetLoad));
    if (p && editing) editing.units = [...p.units];
    render();
  });
  on('[data-preset-delete]', (el) => {
    const p = myPresets?.find((x) => x.id === Number(el.dataset.presetDelete));
    if (!p || !confirm(t('msg.presetDeleteAsk', { name: p.name }))) return;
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
  onEvent('change', '[data-power-filter]', (el) => {
    const k = el.dataset.powerFilter as 'wire' | 'rail';
    powerFilter[k] = (el as HTMLInputElement).checked;
    try {
      localStorage.setItem('trainsim.powerFilter', JSON.stringify(powerFilter));
    } catch {
      /* ohne Speicher geht es auch */
    }
    render();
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
    pendingRelay = null;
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
  on('[data-redit-op-del]', (el) => {
    routeEdit?.ops.delete(Number(el.dataset.reditOpDel));
    render();
  });
  const replan = (id: number, locked: boolean) => {
    const r = saved.find((s) => s.id === id);
    if (!r) return;
    if (!r.route.steps.length) {
      void relayRoute(r, locked);
      return;
    }
    routeEdit = null;
    shownRoute = null;
    planner.load(r.id, r.name, locked, r.route);
    message = null;
    fitTo(graph.line(r.route.steps));
    render();
  };
  // Fahrweg fehlt: ab dem Starthalt neu anlegen, die bisherigen Halte als Vorlage. Das Netz dort ist
  // womöglich noch nicht geladen. Gibt es den Starthalt nicht mehr, wählt der Spieler ihn auf der Karte.
  const relayRoute = async (r: SavedRoute, locked: boolean) => {
    routeEdit = null;
    shownRoute = null;
    const oldHalts = (r.halts ?? []).map((h) => h.name ?? '?');
    if (r.start_node != null) {
      await graph.ensureNodes([r.start_node]);
      const stop = graph.stopAt(r.start_node);
      if (stop) {
        await graph.ensureAround(stop.coord[0], stop.coord[1]);
        pendingRelay = null;
        planner.relay(r.id, r.name, locked, stop.node, oldHalts);
        message = null;
        map.easeTo({ center: stop.coord, zoom: Math.max(map.getZoom(), 13), padding: panelPadding(), duration: 600 });
        render();
        return;
      }
    }
    planner.reset();
    pendingRelay = { id: r.id, name: r.name, locked, oldHalts };
    message = { text: t('routes.relayPick', { name: oldHalts[0] ?? '?' }) };
    const first = r.halts?.[0];
    if (first?.lon != null && first.lat != null) {
      map.easeTo({ center: [first.lon, first.lat], zoom: Math.max(map.getZoom(), 14), padding: panelPadding(), duration: 600 });
    }
    render();
  };
  on('[data-route-replan]', (el) => replan(Number(el.dataset.routeReplan), false));
  on('[data-route-variant]', (el) => replan(Number(el.dataset.routeVariant), true));
  on('[data-route-accept]', (el) => void onAcceptRoute(Number(el.dataset.routeAccept)));
  on('[data-any-track]', (el) => {
    planner.toggleAnyTrack(Number(el.dataset.anyTrack));
    render();
  });
  on('[data-truncate]', (el) => {
    planner.truncateAt(Number(el.dataset.truncate));
    afterChange();
  });
  on('[data-goto-sched]', (el) => gotoSchedule(Number(el.dataset.gotoSched)));
  // Auswahl gleich anwenden: Fokus abgeben – sonst wartet das Neuzeichnen (auch nach dem Nachladen), bis
  // das Feld den Fokus verliert (editingField), und die Auswahl scheint nichts zu bewirken.
  onEvent('change', '[data-flow-target]', (el) => {
    el.blur();
    setFlowTarget(el.dataset.flowTarget as 'stats' | 'sched', (el as HTMLSelectElement).value);
  });
  onEvent('change', '[data-flow-hours]', (el) => {
    el.blur();
    setFlowHours(el.dataset.flowHours as 'stats' | 'sched', (el as HTMLSelectElement).value);
  });
  setFlowRedraw(() => {
    if (tab === 'stats' || tab === 'takt') renderSoon();
  });
  on('[data-redit-save]', () => void onSaveRouteEdit());
  onEvent('change', '[data-redit-halt]', (el) => {
    if (!routeEdit) return;
    const pos = Number(el.dataset.reditHalt);
    if ((el as HTMLInputElement).checked) routeEdit.halts.add(pos);
    else routeEdit.halts.delete(pos);
    const n = dialog.querySelector('[data-redit-count]');
    if (n) n.textContent = String(routeEdit.halts.size);
  });
  onEvent('input', '[data-redit-name]', (el) => {
    if (routeEdit) routeEdit.name = (el as HTMLInputElement).value;
  });
  onEvent('change', '[data-halt]', (el) => {
    planner.toggleHalt(Number(el.dataset.halt));
    render();
  });
  // Klick auf "Löschen" soll nicht zusätzlich die Anzeige umschalten.
  stopAt('[data-delete], [data-route-edit], [data-route-replan], [data-route-variant], [data-route-accept], [data-goto-sched]');

  onEvent('input', '#schedule input[name="name"]', (el) => {
    draft.nameAuto = (el as HTMLInputElement).value.trim() === ''; // geleert: wieder der Vorschlag
  });
  onEvent('input', '[data-route-name]', (el) => {
    const v = (el as HTMLInputElement).value;
    routeNameTyped = v.trim() ? v : null; // geleert: wieder der Vorschlag
  });
  onEvent('submit', '#save', (_, e) => {
    e.preventDefault();
    const name = new FormData(e.target as HTMLFormElement).get('name');
    const by = (e as SubmitEvent).submitter as HTMLButtonElement | null;
    void onSave(String(name ?? ''), by?.value === 'variant');
  });
}

/** Nach dem Neuzeichnen: was nicht über die Ereignisverteilung geht (Nachladen, toggle, mouseenter). */
function bindPanel() {
  fillLoadDetails();
  applyCatalogFilter();
  if (qa('#schedule').length) void updateCycleHint();
  qa<HTMLDetailsElement>('[data-base-details]').forEach((el) =>
    el.addEventListener('toggle', () => baseOpen.set(Number(el.dataset.baseDetails), el.open)),
  );
  qa<HTMLDetailsElement>('[data-fleet-group]').forEach((el) =>
    el.addEventListener('toggle', () => fleetGroupOpen.set(el.dataset.fleetGroup!, el.open)),
  );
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
}

function fitTo(coords: LngLat[]) {
  const b = new maplibregl.LngLatBounds(coords[0], coords[0]);
  for (const c of coords) b.extend(c);
  map.fitBounds(b, { padding: { top: 40, bottom: 40, left: 360, right: 40 }, maxZoom: 15 });
}

// ── Meldungsleiste ──────────────────────────────────────────────────────────
// Ergebnis der letzten Aktion (message) – nicht im Panel, sondern in einer festen Leiste (#toast) über
// allem: Oben im Panel lag sie bei langen Listen außer Sicht, und Knöpfe in Fenstern (Entstören) oder
// am Ende langer Formulare (Umlauf speichern) zeigten scheinbar keine Wirkung. Jede Aktion meldet sich
// darum über message; Fehler bleiben, bis man sie schließt oder etwas anderes tut, Erfolge
// verschwinden nach TOAST_OK_MS.

const TOAST_OK_MS = 6000;
const toastEl = document.getElementById('toast')!;
let toastShown: { text: string; error?: boolean } | null = null;
let toastTimer = 0;

function renderToast() {
  if (message === toastShown) return; // dieselbe Meldung: nicht neu einblenden
  toastShown = message;
  clearTimeout(toastTimer);
  if (!message) {
    toastEl.hidden = true;
    toastEl.innerHTML = '';
    return;
  }
  const m = message;
  toastEl.className = m.error ? 'error' : 'ok';
  toastEl.setAttribute('role', m.error ? 'alert' : 'status');
  toastEl.innerHTML = `<span>${esc(m.text)}</span><button class="icon" data-toast-close title="${t('fmt.close')}">✕</button>`;
  toastEl.hidden = false;
  void toastEl.offsetWidth; // Einblenden auch, wenn schon eine Meldung stand (neue Meldung erkennbar)
  toastEl.classList.add('pop');
  if (!m.error) {
    toastTimer = window.setTimeout(() => {
      if (message === m) message = null;
      renderToast();
    }, TOAST_OK_MS);
  }
}

toastEl.addEventListener('click', (e) => {
  if (!(e.target as HTMLElement).closest('[data-toast-close]')) return;
  message = null;
  renderToast();
});

const unique = <T,>(a: T[]) => [...new Set(a)];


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
  if (!(from === 0 && to === 24) && from !== to) parts.push(t('fmt.hourRange', { from, to }));
  if (days !== ALL_DAYS) {
    if (days === 0x1f) parts.push(t('op.weekdays'));
    else if (days === 0x60) parts.push(t('op.weekend'));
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
      .map((h) => `<option value="${h}" ${h === sel ? 'selected' : ''}>${t('op.hour', { h })}</option>`)
      .join('');
  const hoursHTML = hours
    ? `<label>${t('op.from')} <select name="hour_from">${opt(draft.hourFrom, 23)}</select></label>
       <label>${t('op.to')} <select name="hour_to">${opt(draft.hourTo, 24, 1)}</select></label>`
    : `<span class="muted">${t('op.hoursLocked')}</span>`;
  const daysHTML = days
    ? `<input type="hidden" name="days_set" value="1">${WEEKDAYS.map(
        (d, i) => `<label class="check inline"><input type="checkbox" name="day" value="${i}" ${draft.days & (1 << i) ? 'checked' : ''}> ${d}</label>`,
      ).join('')}`
    : `<span class="muted">${t('op.daysLocked')}</span>`;
  return `<div class="row">${hoursHTML}</div>
    ${hours ? `<p class="muted">${t('op.note')}</p>` : ''}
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
      if (tab === 'stats') renderSoon();
    });
}

function statsPanelHTML(): string {
  ensureStats();
  ensureRanking();
  const panel = statsPanel(stats?.range === statsRange ? stats : null, statsRange);
  return (statsDialogOpen ? panel : panel + `<button data-stats-open>${t('stats.openDialog')}</button>`) + rankingHTML(ranking);
}

// ── Rangliste (Zuschauer-Panel und Reiter Statistik) ─────────────────────────
let ranking: api.Ranking | null = null;
let rankingAt = 0;
let rankingLoading = false;

/** Rangliste laden, höchstens einmal je Minute (der Server rechnet sie auch nur so oft neu) – auch nach
 *  einem Fehler erst wieder in einer Minute. */
function ensureRanking() {
  if (rankingLoading || Date.now() - rankingAt < 60000) return;
  rankingLoading = true;
  rankingAt = Date.now();
  void api
    .loadRanking()
    .then((r) => {
      ranking = r;
      if (!me || tab === 'stats') renderSoon();
    })
    .catch(() => undefined)
    .finally(() => (rankingLoading = false));
}
// Sichtbare Rangliste jede Minute auffrischen (Zuschauer-Panel, Reiter Statistik).
window.setInterval(() => {
  if (!me || tab === 'stats') ensureRanking();
}, 60000);

/** Kundenzufriedenheit in der Statusleiste (Klick: Statistik). */
function satChipHTML(): string {
  const s = me?.satisfaction;
  if (!s) return '';
  const lvl = satLevel(s.score);
  const factor = s.factor.toLocaleString(locale(), { minimumFractionDigits: 2, maximumFractionDigits: 2 });
  const tip = s.no_data
    ? t('sat.noData')
    : t('sat.tip', { score: Math.round(s.score), label: lvl.label, factor });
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
      if (tab === 'account') renderSoon();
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
    // Mit Optionen auch das Panel: rechts/links der Ausfahrten wird an der echten Linie bestimmt, nicht an Geraden
    void graph.ensureGeometry(steps).then((loaded) => loaded && (view?.lines.length ? renderSoon() : renderMap()));
  }
}
