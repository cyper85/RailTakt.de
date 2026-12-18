import { addBasemap } from './basemap';
import maplibregl, { type GeoJSONSource, type MapMouseEvent } from 'maplibre-gl';
import 'maplibre-gl/dist/maplibre-gl.css';
import './style.css';

import * as api from './api';
import type { LedgerEntry, Me, Quote, SavedRoute, StationInfo, UnitType, Vehicle } from './api';
import { Graph, type LngLat, type Step } from './graph';
import { LiveTrains, placeUnits } from './live';
import { TrainOverlay } from './overlay';
import { Planner, type HaltChoice, type LineChoice, type View } from './planner';
import { satLevel, statsDialogHTML, statsPanelHTML as statsPanel } from './stats';
import { flowHTML, setFlowHours, setFlowRedraw, setFlowTarget } from './passenger-flow';
import { openTimetable, refreshTimetable, setPlannerHooks } from './timetable';
import { infraHTML, newsHTML } from './infra';
import { dialogHead, duration, esc, eur, hoursMinutes, km, num, WEEKDAYS } from './format';
import { LANGS, lang, locale, offeredLangs, rememberLang, t, type Lang } from './i18n';
import { OWN } from './colors';
import { delegate, on, onEvent, stopAt } from './actions';
import { app } from './app';
import { fillRunLoad, openPopup, stationPopupHTML } from './popups';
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
let schedFormError: string | null = null; // Fehler beim Speichern des Umlaufs – im Formular, nicht im Panel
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

/** Alphabetisch nach Name (deutsch, Zahlen natürlich: „Linie 2“ vor „Linie 10“). */
const byName = (a: { name: string }, b: { name: string }) =>
  a.name.localeCompare(b.name, 'de', { numeric: true, sensitivity: 'base' });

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
      return { ok: have >= need, text: `<b>${partName(j)}</b>: etwa ${hoursMinutes(cyc)} unterwegs – braucht mindestens <b>${need} ${need === 1 ? 'Zug' : 'Züge'}</b> (ausgewählt: ${have})` };
    });
    const ok = lines.every((l) => l.ok);
    el.innerHTML = `<p class="${ok ? 'ok' : 'warn'}">${lines.map((l) => l.text).join('<br>')}${ok ? '' : '<br>So lässt sich der Umlauf nicht speichern.'}</p>`;
    return;
  }
  if (cycleCache.cycle === undefined) {
    el.innerHTML = '';
    return;
  }
  const need = Math.max(1, Math.ceil(cycleCache.cycle / Math.max(1, draft.interval)));
  const enough = vehicles.length >= need;
  el.innerHTML = `<p class="${enough ? 'ok' : 'warn'}">Ein Umlauf dauert etwa ${hoursMinutes(cycleCache.cycle)} – für den
    Takt alle ${hoursMinutes(draft.interval)} braucht es mindestens <b>${need} ${need === 1 ? 'Zug' : 'Züge'}</b>
    (ausgewählt: ${vehicles.length}).${enough ? '' : ' So lässt sich der Umlauf nicht speichern.'}</p>`;
}

function resetDraft() {
  qa('#schedule')[0]?.remove(); // altes Formular nicht beim nächsten Zeichnen wieder einlesen
  schedFormError = null;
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
  inactive: 'du warst länger als 14 Tage nicht im Spiel',
  network: 'ein Zuglauf passt nicht mehr zum Netz',
};

/** Beim Besuch: ruhende Umläufe (mit „alle aktivieren“) und Neuigkeiten seit dem letzten Besuch. */
function welcomeHTML(m: api.Me): string {
  const sus = m.suspended ?? [];
  const notes = m.release?.unseen ?? [];
  const title = sus.some((x) => x.reason === 'inactive') ? 'Willkommen zurück' : 'Neu seit deinem letzten Besuch';
  let html = dialogHead(title, undefined, 'data-welcome-close');
  if (sus.length) {
    html += `<h2>Ruhende Umläufe</h2>
      <p class="muted">Diese Umläufe fahren gerade nicht. Ihre Takttrassen sind freigegeben, die Gebühr ist erstattet –
        gekostet hat dich das nichts. Beim Aktivieren prüft das Spiel, ob sie wieder fahrbar sind.</p>
      <ul>${sus.map((x) => `<li><b>${esc(x.name)}</b><br><span class="muted">${esc(x.note || SUSPEND_REASON[x.reason] || '')}</span></li>`).join('')}</ul>
      <div class="row"><button data-resume-all>Alle prüfen und aktivieren</button></div>`;
  }
  if (notes.length) {
    if (sus.length) html += '<h2>Neuigkeiten</h2>';
    html += notes.map(releaseNoteHTML).join('');
  }
  return `${html}<div class="row"><button data-welcome-close>Verstanden</button>
    <a href="/neuigkeiten.html" target="_blank" rel="noopener">alle Neuigkeiten</a></div>`;
}

function releaseNoteHTML(n: api.ReleaseNote): string {
  const date = new Date(n.date).toLocaleDateString(locale(), { day: 'numeric', month: 'long', year: 'numeric' });
  const badge: Record<string, string> = { neu: 'badge', 'geändert': 'badge warn', behoben: 'badge' };
  return `<div class="release-note"><b>${esc(n.title)}</b> <span class="muted">${date} · ${esc(n.version)}</span>
    <ul>${n.items.map((it) => `<li><span class="${badge[it.kind] ?? 'badge'}">${esc(it.kind)}</span> ${esc(it.text)}</li>`).join('')}</ul></div>`;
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
  if (failed.length) message = { text: `Noch nicht aktiviert – ${failed.join(' · ')}`, error: true };
  else message = { text: 'Umläufe wieder aktiviert.' };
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
  const head = dialogHead('Nutzerkonto');
  if (!account) {
    void api.loadAccount().then((a) => {
      account = a;
      if (accountOpen) renderSoon();
    });
    return `${head}<p class="muted">Lade …</p>`;
  }
  const p = account.player;
  const s = account.stats;
  const since = new Date(p.created_at).toLocaleDateString(locale(), { day: '2-digit', month: 'long', year: 'numeric' });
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
    <p class="muted">Du meldest dich über ein bestehendes Konto an. Wir erfahren davon nur eine Kennung – keinen
      Namen, keine E-Mail. Mehrere verknüpfte Konten: Anmelden geht mit jedem.</p>
    <table class="stats">${account.providers
      .map((pr) =>
        account!.linked.includes(pr.key)
          ? `<tr><td>${providerLogo(pr.key)}${esc(pr.label)}</td><td>✓ verknüpft${
              account!.linked.length > 1 ? ` · <button class="link" data-unlink="${esc(pr.key)}">lösen</button>` : ''
            }</td></tr>`
          : `<tr><td>${providerLogo(pr.key)}${esc(pr.label)}</td><td><a href="${api.loginURL(pr.key, true)}">verknüpfen</a></td></tr>`,
      )
      .join('')}</table>
    ${langPickerHTML() ? `<h2>${esc(t('lang.heading'))}</h2>${langPickerHTML()}` : ''}
    <h2>Tutorial</h2>
    <p class="muted">${me?.tutorial?.state === 'done' ? 'Die ersten Schritte hast du geschafft.' : me?.tutorial?.state ? 'Das Tutorial „Erste Schritte“ ist ausgeblendet.' : 'Das Tutorial „Erste Schritte“ läuft.'}
      ${me?.tutorial?.rewarded ? '' : 'Wer es abschließt, bekommt einmalig einen Startbonus.'}</p>
    <div class="row">${me?.tutorial?.state ? '<button data-tut-restart>Tutorial neu starten</button>' : ''}
      ${me?.tutorial?.hints?.length ? '<button data-hints-reset title="Erklärungen beim ersten Mal (Takt, Bahnhofsbereich, Störung …) wieder zeigen">Hinweise wieder zeigen</button>' : ''}</div>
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
Object.assign(app, { map, goods, setData, fitTo, render, unlocked: (id?: string) => unlocked(id) });
map.addControl(new maplibregl.NavigationControl(), 'top-right');
map.addControl(new maplibregl.ScaleControl(), 'bottom-right');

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

/** Rückkehr vom Anbieter auswerten (?signup=1, ?auth_error=…, ?linked=…) und die Adresse aufräumen. */
async function loadAuthState() {
  const q = new URLSearchParams(location.search);
  const err = q.get('auth_error');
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
    message = { text: 'Anmeldung verknüpft.' };
    accountOpen = true;
  } else if (q.get('auth_error') && me) message = { text: q.get('auth_error')!, error: true };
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
  if (!welcomeShown && (me.release?.unseen.length || me.suspended?.length)) {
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
      message = { text: res.rewarded ? `Erste Schritte geschafft – ${eur(res.amount)} gutgeschrieben. Gute Fahrt!` : 'Erste Schritte geschafft. Gute Fahrt!' };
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

async function refreshRuns() {
  const [res, waiting, freight] = await Promise.all([
    api.loadRuns(),
    api.loadWaiting().catch(() => null),
    api.loadFreightCustomers().catch(() => null),
  ]);
  // Gleisstücke und Geometrie der fahrenden Züge vorher laden (der Zug fährt die echte Linie, nicht die Gerade)
  await graph.ensurePaths(res.runs.flatMap((r) => r.route.steps.map((s) => s.path)));
  await graph.ensureGeometry(res.runs.flatMap((r) => r.route.steps));
  // Die Uhr misst mit den Zeiten der Anfrage selbst – das Nachladen der Geometrie oben zählt nicht mit.
  live.update(res.runs, res.server_time, res.game_speed, res.sent, res.received);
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
    updateHint();
    if (statusRound % 15 === 0) void pollNews(); // Nachrichten etwa alle 30 s
    if (statusRound++ % 2 === 0) {
      const waiting = await api.loadWaiting();
      overlay.waiting = waiting.map((w) => ({ coord: [w.lon, w.lat] as LngLat, n: w.n }));
    }
    map.triggerRepaint();
    const brokenAfter = live.runs.filter((r) => r.broken_since).length;
    if (brokenAfter !== brokenBefore && tab === 'fleet' && !editing) renderSoon();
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
        renderSoon();
      } else {
        updateCountdowns();
        qa('[data-load-detail]').forEach((el) => void fillRunLoad(el, Number((el as HTMLElement).dataset.loadDetail)));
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
       ${run.charter ? `<div class="excursion">🚂 Sonderzug: ${esc(run.charter)} (geschlossene Gesellschaft)</div>` : ''}
       <span data-motion-run="${run.id}">${motionText(run) || `Nächster Halt: ${esc(next)}`}</span><br>Ziel: ${esc(run.end_name)}, Ankunft in <span data-eta-run="${run.id}">${duration(live.remainingReal(run))}</span><br>
       ${waitingState(run) ? `<div class="warn">${esc(waitingState(run))}</div>` : ''}
       ${run.broken_since ? `<div class="error">⚠ Störung – der Zug steht${run.player_id === me?.player.id ? ' (entstören im Reiter Züge)' : ''}</div>` : ''}
       <div data-popup-load>${Math.round(run.on_board)} von ${run.capacity} Plätzen besetzt</div>
       <button class="link" data-popup-follow>${CAMERA} verfolgen</button>
       ${run.player_id === me?.player.id ? '<button class="link" data-popup-detail>Details</button>' : ''}</div>`,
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
    offerBase: pickingBase || !me?.bases.length,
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
  const attach = coupled.get(vehicleId) ?? [];
  coupled.delete(vehicleId);
  quotes.delete(vehicleId);
  await act(async () => {
    const run = await api.dispatch(vehicleId, routeId, attach);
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
    await loadSaved();
    planner.reset();
    routeNameTyped = null;
    shownRoute = rec.id;
    message = { text: `„${rec.name}“ gespeichert.` };
    saveError = null;
  } catch (err) {
    saveError = { text: `Speichern fehlgeschlagen: ${(err as Error).message}`, plan: planKey() };
  }
  render();
}

async function onDeleteRoute(id: number) {
  const r = saved.find((s) => s.id === id);
  if (!r || !confirm(`Zuglauf „${r.name}“ löschen?`)) return;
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
    ? `${headerHTML()}${tutorialHTML(shownTutStep, !me.tutorial?.rewarded)}${hintHTML(hint)}${messageHTML()}${tabHTML()}`
    : loginHTML();
  if (!me) newsBox.hidden = true;
  renderDialog();
  renderStatus();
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
  return `<p class="muted power-filter">Nur Gleise mit ${box('wire', 'Fahrdraht', 'Oberleitung – für Elektrolok, Elektrotriebzug, Straßenbahn')}
    ${box('rail', 'Stromschiene', 'Seitliche Stromschiene – U-Bahn, S-Bahn Berlin und Hamburg')}
    <span title="Andere Gleise sind auf der Karte abgeblendet, ihre Ausfahrten ausgeblendet. Gleise ohne Angabe zur Stromversorgung bleiben sichtbar.">ⓘ</span></p>`;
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
  return railway === 'tram' || railway === 'narrow_gauge' || railway === 'subway' ? railway : 'rail';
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
  if (signupPending)
    return `
    ${messageHTML()}
    <p>Willkommen bei RailTakt! Du hast dich über <b>${esc(signupPending.label)}</b> angemeldet.
      Wähle jetzt deinen Spielernamen – ihn sehen die anderen Spieler.</p>
    <form id="signup" class="row">
      <input name="name" placeholder="Spielername" required maxlength="40" autofocus>
      <button type="submit">Konto anlegen</button>
    </form>`;
  const list = authList ?? [];
  return `
    ${messageHTML()}
    <p>Willkommen bei RailTakt! Melde dich mit einem bestehenden Konto an – ein eigenes Passwort gibt es nicht.</p>
    <div class="login-providers">${
      list.length
        ? list
            .map(
              (p) =>
                `<a class="login-btn" href="${api.loginURL(p.key)}">${providerLogo(p.key, '')}<span>Mit ${esc(p.label)} anmelden</span></a>`,
            )
            .join('')
        : '<p class="muted">Gerade ist keine Anmeldung möglich (kein Anbieter eingerichtet).</p>'
    }</div>
    <p class="muted">Wir erfahren vom Anbieter nur eine Kennung – keinen Namen, keine E-Mail.</p>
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
  charter: 'Sonderzug', historic: 'Betriebszuschlag', tutorial: 'Tutorial',
};

function accountHTML(): string {
  if (!ledger) {
    void api.loadLedger().then((l) => {
      ledger = l;
      if (tab === 'account') renderSoon();
    });
    return '<p class="muted">Lade Kontoauszug …</p>';
  }
  const rows = ledger
    .map(
      (e) => `<tr><td class="muted">${new Date(e.at).toLocaleString(locale(), { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' })}</td>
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
      if (tab === 'takt') renderSoon();
    });
    return '<p class="muted">Lade Umläufe …</p>';
  }
  // Weitere Umläufe: der erste ab 1.000 Fahrgästen, jeder weitere 10.000 mehr
  const limit = scheduleLimit(m.progress.passengers);
  const atLimit = schedules.length >= limit;
  const rows = [...schedules]
    .sort(byName)
    .map((s) => {
      const last = s.log[0];
      const badge = s.suspended
        ? `<span class="badge warn" title="${esc(s.suspended_note || SUSPEND_REASON[s.suspended])}">ruht</span>`
        : !s.active
        ? '<span class="badge">angehalten</span>'
        : last && !last.ok
          ? '<span class="badge warn" title="letzte Meldung im Protokoll">⚠</span>'
          : '';
      const status = s.active
        ? `alle ${hoursMinutes(s.interval_min)}${operatingText(s.hour_from, s.hour_to, s.days)} · nächste ${s.next >= 0 ? clockAt(s.next) : '–'}`
        : `alle ${hoursMinutes(s.interval_min)}`;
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
/** Finanzen eines Umlaufs: Einnahmen und Ausgaben der letzten 24 Spielstunden, zusammengefasst. */
function scheduleFinanceHTML(s: api.Schedule): string {
  const f = s.finance;
  if (!f) return '';
  if (!f.runs && !f.reservation) return '<h2>Finanzen (letzte 24 h)</h2><p class="muted">Noch keine Fahrten.</p>';
  const costs = f.fees + f.reservation + f.surcharge + f.repairs;
  const saldo = f.revenue - costs;
  const row = (label: string, cents: number, cls = '') => (cents ? `<tr class="${cls}"><td>${label}</td><td>${eur(cents)}</td></tr>` : '');
  return `<h2>Finanzen (letzte 24 h)</h2>
    <p class="muted">${num(f.runs)} Fahrten · ${num(Math.round(f.passengers))} Fahrgäste</p>
    <table class="sched-finance">
      ${row('Einnahmen (Fahrgeld, Fracht)', f.revenue)}
      ${row('Trassengebühren', -f.fees)}
      ${row('Takttrassen', -f.reservation)}
      ${row('Betriebszuschlag (historisch)', -f.surcharge)}
      ${row('Entstören', -f.repairs)}
      <tr class="sum ${saldo < 0 ? 'neg' : ''}"><td>Ergebnis</td><td>${eur(saldo)}</td></tr>
    </table>`;
}

function scheduleDialogHTML(): string {
  const m = me!;
  const s = typeof schedView === 'number' ? schedules?.find((x) => x.id === schedView) : undefined;
  if (schedView === 'new' || (s && schedEditing)) {
    return `${dialogHead(s ? `„${esc(s.name)}“ bearbeiten` : 'Neuer Umlauf')}
      ${scheduleFormHTML(s)}`;
  }
  if (!s) return `${dialogHead('Umlauf')}<p class="muted">Nicht gefunden.</p>`;
  const routeName = (id: number) => saved.find((r) => r.id === id)?.name ?? `Zuglauf ${id}`;
  const trains = s.vehicles
    .map((sv) => {
      const v = m.vehicles.find((x) => x.id === sv.vehicle_id);
      if (!v) return `<li>Zug ${sv.vehicle_id}</li>`;
      const run = runOf(v.id);
      const where = run ? `unterwegs nach ${esc(run.end_name)}` : `steht in ${esc(v.location_name ?? '?')}`;
      const next = routeName(s.routes[sv.next_index] ?? s.routes[0]);
      const part = s.parts ? `<span class="badge">${partName(sv.part)}</span> ` : '';
      return `<li>${part}<b>${esc(v.name)}</b><br><span class="muted">${where} · als Nächstes „${esc(next)}“</span></li>`;
    })
    .join('');
  return `${dialogHead(esc(s.name), `alle ${hoursMinutes(s.interval_min)}${s.offset_min ? `, Versatz ${hoursMinutes(s.offset_min)}` : ''}${operatingText(s.hour_from, s.hour_to, s.days)}`)}
    <div>${s.active ? `nächste Abfahrt <b>${s.next >= 0 ? clockAt(s.next) : '–'}</b>` : s.suspended ? '<span class="warn">ruht</span>' : '<span class="warn">angehalten</span>'}</div>
    ${s.suspended ? `<p class="muted">Das Spiel lässt diesen Umlauf ruhen, weil ${esc(SUSPEND_REASON[s.suspended])}${s.suspended_note ? ` (${esc(s.suspended_note)})` : ''}.
      Takttrassen sind freigegeben, Kosten fallen keine an.${s.suspended === 'network' ? ' Korrigiere den Zuglauf, dann hier wieder aktivieren.' : ''}</p>` : ''}
    <div class="row">
      ${unlocked('timetable') ? `<button data-sched-graph="${s.id}" title="Zeit-Weg-Diagramm: alle Züge auf der Strecke, planmäßige Wartezeiten">Bildfahrplan</button>` : ''}
      <button data-sched-edit="${s.id}">Bearbeiten</button>
      <button data-sched-toggle="${s.id}:${s.active ? 0 : 1}">${s.active ? 'Anhalten' : s.suspended ? 'Wieder aktivieren' : 'Fortsetzen'}</button>
      <button class="danger" data-sched-delete="${s.id}">Löschen</button>
    </div>
    ${scheduleFinanceHTML(s)}
    <h2>Zugläufe</h2>
    <ol class="draft">${s.routes
      .map((id, i) => {
        const ps = s.parts?.[i];
        return `<li>${esc(routeName(id))}${ps ? ` <span class="muted">${ps.map(partLetter).join(' + ')}${couplingBadge(s.parts!, i)}</span>` : ''}</li>`;
      })
      .join('')}</ol>
    <p class="muted">… und dann wieder von vorn.</p>
    <h2>Züge</h2>
    <ul class="sched-trains">${trains}</ul>
    <h2>Fahrgastfluss</h2>
    ${flowHTML('sched', `s:${s.id}`)}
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
        <button type="button" data-draft-add>Zuglauf anhängen</button>`
    : `<span class="muted">Kein gespeicherter Zuglauf beginnt in ${esc(prev?.halts.at(-1)?.name ?? '?')} – plane im Reiter Zugläufe einen von dort.</span>`;
  // wählbar: freie Züge und – beim Bearbeiten – die des Umlaufs selbst
  const own = new Set(s?.vehicles.map((v) => v.vehicle_id) ?? []);
  const unfit = scheduleFitFor(draftRoutes);
  const usableTrain = (v: Vehicle) => !unfit || !unfit[v.id] || draft.vehicles.includes(v.id); // angehakte bleiben sichtbar
  const free = m.vehicles.filter((v) => (!v.schedule || own.has(v.id)) && usableTrain(v));
  const hidden = unfit ? m.vehicles.filter((v) => (!v.schedule || own.has(v.id)) && !usableTrain(v)).length : 0;
  const isEdit = !!s;
  const atLimit = (schedules?.length ?? 0) >= scheduleLimit(m.progress.passengers);
  const draftList = !draftRoutes.length
    ? '<p class="muted">Noch kein Zuglauf gewählt.</p>'
    : fluegel()
      ? fluegelMatrixHTML(routeName)
      : `<ol class="draft">${draftRoutes.map((id, i) => `<li>${esc(routeName(id))} <button class="icon" data-draft-remove="${i}" title="entfernen">✕</button></li>`).join('')}</ol>`;
  const partsControl = !unlocked('fluegel')
    ? ''
    : fluegel()
      ? `<div class="row">${draft.parts < MAX_PARTS ? `<button type="button" data-draft-parts="${draft.parts + 1}">+ Zugteil</button>` : ''}
          <button type="button" data-draft-parts="1">Kein Flügelzug</button></div>`
      : `<div class="row"><button type="button" data-draft-parts="2" title="Zugteile: gemeinsam losfahren, flügeln, stehen lassen, vereinigen">Als Flügelzug (Zugteile)</button></div>`;
  const dup = (v: Vehicle) => {
    const q = unlocked('planner_plus') ? duplicateQuote(v) : null;
    return q
      ? ` <button type="button" class="link" data-dup="${v.id}" ${q.price > m.player.money ? 'disabled' : ''} title="Gleichen Zug an seiner Basis kaufen${q.full ? ' – die Basis ist voll, dazu ein Stellplatz' : ''} und hier zuordnen">${q.full ? 'Stellplatz + Zug' : 'duplizieren'} (${eur(q.price)})</button>`
      : '';
  };
  const partSelect = (v: Vehicle) =>
    fluegel()
      ? ` <select name="vpart_${v.id}" title="Zugteil">${Array.from({ length: draft.parts }, (_, j) => `<option value="${j}" ${(draft.vehicleParts[v.id] ?? 0) === j ? 'selected' : ''}>${partName(j)}</option>`).join('')}</select>`
      : '';
  return `
    <p class="muted">${isEdit ? 'Änderungen gelten ab der nächsten Taktabfahrt. Züge mitten im Umlauf fahren mit dem Zuglauf weiter, der an ihrem Standort beginnt.' : 'Zugläufe in Fahrtreihenfolge anhängen, bis der Umlauf wieder am Start ankommt (z. B. Hin- und Rückfahrt). Mehrere Züge fahren reihum; Gebühren werden bei jeder Abfahrt bezahlt.'}</p>
    <form id="schedule">
      <input name="name" placeholder="Name, z. B. Linie 1" required value="${esc(draft.nameAuto ? scheduleNameSuggestion() : draft.name)}">
      <div class="row">
        ${routeSelect}
      </div>
      ${draftList}
      ${partsControl}
      ${prev && !fluegel() ? '<p class="muted">Zur Auswahl stehen nur Zugläufe, die dort beginnen, wo der letzte endet; ↩ führt zurück zum Start des Umlaufs.</p>' : ''}
      ${fluegel() ? `<p class="muted">Häkchen: Dieser Zugteil fährt den Zuglauf. Alle fahren die erste Zeile gemeinsam (Taktabfahrt).
        Trennen sich die Teile, wird geflügelt (${SPLIT_MIN} min), kommen sie aus verschiedenen Zeilen zusammen, vereinigt (${JOIN_MIN} min);
        ein Teil ohne Häkchen wartet, wo er steht. Jeder Teil braucht eigene Züge (unten zuordnen) und muss zum Start zurückkehren.
        Kommt ein Teil zum Vereinigen viel früher an, nimmt er den anderen Teil einer früheren Taktfahrt mit und braucht so weniger Züge.
        Bis 5 min Verspätung wird trotzdem vereinigt und pünktlich abgefahren; sonst wartet der andere bis zu 10 min und fährt dann allein.</p>` : ''}
      <div class="row">
        <label>Takt alle <input name="interval_h" type="number" min="0" max="24" value="${Math.floor(draft.interval / 60)}" style="width:3.5em"> h
          <input name="interval_m" type="number" min="0" max="59" value="${draft.interval % 60}" style="width:3.5em"> min</label>
        <label title="Verschiebung der ersten Abfahrt gegenüber dem Takt (z. B. 3 h 39 min: im 8-h-Takt um 3:39, 11:39 und 19:39 Uhr)">Versatz
          <input name="offset_h" type="number" min="0" max="23" value="${Math.floor(draft.offset / 60)}" style="width:3.5em"> h
          <input name="offset_m" type="number" min="0" max="59" value="${draft.offset % 60}" style="width:3.5em"> min</label>
      </div>
      <p class="muted">Takt: Eisenbahn 1 h bis 24 h, Straßenbahn 10 min bis 8 h, U-Bahn 5 min bis 8 h (Spielzeit).</p>
      ${operatingFormHTML()}
      <div data-cycle-hint></div>
      <div class="sched-vehicles">${free.length ? free.map((v) => `<label class="check inline-row"><input type="checkbox" name="vehicle" value="${v.id}" ${draft.vehicles.includes(v.id) ? 'checked' : ''}> ${esc(v.name)} <span class="muted">${esc(v.location_name ?? 'unterwegs')}</span>${unfit?.[v.id] ? ` <span class="warn" title="${esc(unfit[v.id])}">⚠ fährt hier nicht</span>` : ''}${partSelect(v)}${dup(v)}</label>`).join('') : '<span class="muted">Kein freier Zug, der diese Zugläufe fahren kann.</span>'}</div>
      ${hidden ? `<p class="muted">${hidden} ${hidden === 1 ? 'Zug ist' : 'Züge sind'} ausgeblendet – ${hidden === 1 ? 'er kann' : 'sie können'} diese Zugläufe nicht fahren (Gleisart, Spurweite, Strom, Profil, zu langsam für eine Schnellfahrstrecke).</p>` : ''}
      ${schedFormError ? `<p class="error" role="alert">${esc(schedFormError)}</p>` : ''}
      <div class="row">
        <button type="submit" ${draftRoutes.length && (isEdit || !atLimit) ? '' : 'disabled'}>${isEdit ? 'Änderungen speichern' : 'Umlauf anlegen'}</button>
        ${unlocked('planner_plus') && unlocked('timetable') ? `<button type="submit" data-then-graph ${draftRoutes.length && (isEdit || !atLimit) ? '' : 'disabled'} title="Speichern und gleich im Bildfahrplan weiterplanen">Speichern &amp; Bildfahrplan</button>` : ''}
        <button type="button" data-sched-cancel>Abbrechen</button>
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
    if (!s) throw new Error('Umlauf nicht gefunden');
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
  return c === 'split' ? ` · flügeln (${SPLIT_MIN} min)` : c === 'join' ? ` · vereinigen (${JOIN_MIN} min)` : '';
}

/** Flügelzug im Formular: Zeilen = Zugläufe, Spalten = Zugteile. */
function fluegelMatrixHTML(routeName: (id: number) => string): string {
  const n = draft.parts;
  const head = Array.from(
    { length: n },
    (_, j) => `<th>${partLetter(j)}${n > 2 ? ` <button type="button" class="icon" data-draft-part-remove="${j}" title="${partName(j)} entfernen">✕</button>` : ''}</th>`,
  ).join('');
  const rows = draftRoutes
    .map((id, i) => {
      const cells = Array.from(
        { length: n },
        (_, j) => `<td><input type="checkbox" data-draft-toggle="${i}:${j}" ${draft.rowParts[i]?.includes(j) ? 'checked' : ''} ${i === 0 ? 'disabled title="Taktabfahrt: alle Teile"' : ''}></td>`,
      ).join('');
      const note = couplingBadge(draft.rowParts, i);
      return `<tr><td>${i + 1}. ${esc(routeName(id))}${note ? `<br><span class="muted">${note.replace(/^ · /, '')}</span>` : ''}</td>${cells}
        <td><button type="button" class="icon" data-draft-remove="${i}" title="entfernen">✕</button></td></tr>`;
    })
    .join('');
  return `<table class="fl-matrix"><tr><th>Zuglauf</th>${head}<th></th></tr>${rows}</table>`;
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
    return `<p>Du hast noch keine Züge.</p>
      <p class="muted">${m.bases.length ? 'Kaufe im Reiter <b>Basen</b> einen Zug.' : 'Gründe im Reiter <b>Basen</b> deine erste Basis.'}</p>`;
  }
  const row = (v: Vehicle) => {
      const run = runOf(v.id);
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
            <span class="fg-count muted">${g.vehicles.length} ${g.vehicles.length === 1 ? 'Zug' : 'Züge'}</span>${alerts ? `<span class="badge bad">⚠ ${alerts}</span>` : ''}</summary>
          <ul class="vehicle-list">${g.vehicles.map(row).join('')}</ul>
        </details>`;
    })
    .join('');
  return `${chartersHTML()}<p class="muted">Zug anklicken für Details und Aktionen.</p>${html}`;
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
      if (!g) scheds.set(key, (g = { key, label: v.schedule ?? 'Umlauf', schedule: true, vehicles: [] }));
      g.vehicles.push(v);
      continue;
    }
    const base = m.bases.find((b) => b.id === v.home_base);
    const mode = base ? baseModeLabel(base) : 'Sonstige';
    const key = `mode:${mode}`;
    let g = free.get(key);
    if (!g) {
      const i = base ? modeOrder.indexOf(base.mode) : -1;
      free.set(key, (g = { key, label: `${mode} ohne Umlauf`, schedule: false, vehicles: [], order: i < 0 ? modeOrder.length : i }));
    }
    g.vehicles.push(v);
  }
  return [
    ...[...free.values()].sort((a, b) => a.order - b.order || a.label.localeCompare(b.label, 'de')),
    ...[...scheds.values()].sort((a, b) => a.label.localeCompare(b.label, 'de')),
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

const CHARTER_STATUS: Record<api.Charter['status'], string> = {
  offered: 'Anfrage', accepted: 'angenommen', running: 'unterwegs', done: 'erledigt', late: 'mit Störung erledigt',
  failed: 'geplatzt', expired: 'verfallen', declined: 'abgelehnt',
};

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
        detail = `Abfahrt ${clockAt(c.depart_at)} · Pauschale <b>${eur(c.fee)}</b> · annehmen bis ${clockAt(c.accept_by)}`;
        actions = `<button data-charter="${c.id}" data-charter-accept="1">Annehmen</button>
          <button class="link" data-charter="${c.id}" data-charter-accept="0">ablehnen</button>`;
      } else if (c.status === 'accepted') {
        detail = `Abfahrt in ${esc(c.from_name)} ${clockAt(c.depart_at)} (${Math.round(w.early / 60)} min früher bis ${Math.round(w.late / 60)} min später) –
          schicke einen historischen Zug auf einem Zuglauf über ${esc(c.from_name)} nach ${esc(c.to_name)} los.
          Pauschale ${eur(c.fee)}, bei Ausfall Vertragsstrafe ${eur(c.penalty)}.`;
      } else if (c.status === 'running') {
        detail = `Der Sonderzug ist unterwegs (geschlossene Gesellschaft) – Pauschale ${eur(c.fee)} bei Ankunft.`;
      } else {
        detail = c.paid > 0 ? `${eur(c.paid)} erhalten` : c.paid < 0 ? `Vertragsstrafe ${eur(-c.paid)}` : '';
      }
      const cls = c.status === 'failed' ? 'bad' : c.status === 'offered' || c.status === 'accepted' ? 'warn' : '';
      return `<li class="charter"><div><b>🚂 ${esc(c.title)}</b> <span class="muted">${route}</span>
          <span class="badge ${cls}">${CHARTER_STATUS[c.status]}</span></div>
          <div class="muted">${detail}</div>${actions ? `<div class="row">${actions}</div>` : ''}</li>`;
    })
    .join('');
  return `<h2>Sonderzug-Aufträge</h2><ul class="charter-list">${rows}</ul>`;
}

/** Fahrender Zug: aktuelle Geschwindigkeit und nächster Halt (mit Ankunft bzw. Abfahrt). */
function motionText(run: api.Run): string {
  const m = live.motion(run.id);
  if (!m) return '';
  const speed = `<b>${Math.round(m.kmh)} km/h</b>`;
  const name = m.halt >= 0 ? run.halt_names[m.halt] : undefined;
  if (!name) return speed;
  const changed = run.halt_tracks?.[m.halt];
  const track = changed ? ` <span class="warn" title="Ausgewichen: das geplante Gleis war belegt">(${esc(changed)})</span>` : '';
  if (m.stopped) return `${speed} · hält in <b>${esc(name)}</b>${track}, Abfahrt in ${duration(m.inReal)}`;
  return `${speed} · nächster Halt <b>${esc(name)}</b>${track} in ${duration(m.inReal)}`;
}

/** Detailansicht eines Zuges (im eigenen Fenster). */
/** Umlauf eines Zuges als Link in den Reiter Takt (Fenster mit den Details des Umlaufs). */
const schedLink = (v: Vehicle) =>
  v.schedule_id
    ? `<button class="link" data-goto-sched="${v.schedule_id}"><b>${esc(v.schedule ?? '')}</b> öffnen</button>`
    : `<b>${esc(v.schedule ?? '')}</b> (Reiter Takt)`;

function vehicleDetailHTML(v: Vehicle): string {
  const run = runOf(v.id);
  const head = dialogHead(esc(v.name), esc(v.spec?.summary ?? ''));
  if (!v.place) {
    return `${head}${stripHTML(v.composition)}
      <div>${run ? `unterwegs nach <b>${esc(run.end_name)}</b>, Ankunft in <span data-eta-run="${run.id}">${duration(live.remainingReal(run))}</span>
        ${run.attached?.length ? `<br><span class="muted">gekuppelt im Flügelzug <b>${esc(run.vehicle_name)}</b></span>` : ''}
        <br><span data-motion-run="${run.id}">${motionText(run)}</span>
        ${breakdownHTML(run)}
        <br><span class="warn" data-wait-run="${run.id}">${esc(waitingState(run))}</span>
        <br><span class="muted" data-load-run="${run.id}">${loadText(run)}</span><br>
        <button class="link" data-follow="${run.id}">${followRun === run.id ? 'Verfolgung beenden' : `${CAMERA} verfolgen`}</button>
        <div data-load-detail="${run.id}" class="muted">Lade Fahrgäste …</div>` : '<span class="muted">unterwegs</span>'}</div>
      ${v.schedule ? `<p class="muted">fährt im Umlauf ${schedLink(v)}</p>` : ''}`;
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
      ? `<div class="warn">in der Werkstatt bis ${new Date(v.repair_until!).toLocaleTimeString(locale(), { hour: '2-digit', minute: '2-digit' })}</div>`
      : '';
  const canGo = !v.broken && !inRepair && !v.schedule;
  return `${head}${stripHTML(v.composition)}${specHTML(v.composition)}
      <div>steht in <b>${esc(v.location_name ?? '?')}</b>${v.at_base ? ' <span class="muted">(Basis)</span>' : ''}
        · ${conditionHTML(v.condition)}</div>
      ${state}
      ${v.schedule ? `<div class="muted">fährt im Umlauf ${schedLink(v)}</div>` : ''}
      ${v.cargo?.length ? `<div>Ladung für den nächsten Zuglauf:<div class="dest-list">${v.cargo.map((c) => `<div><span>${esc(c.good_name)} → ${esc(c.to_name)}${c.via_name ? ` <span class="muted">über ${esc(c.via_name)}</span>` : ''}</span><b>${c.n} Wg</b></div>`).join('')}</div></div>` : ''}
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
  const check = trainCheck(ids, v.home_base);
  return `
    <p class="muted">Zug umbauen – vorne ist links. Fahrzeuge mit ◀ ▶ verschieben, mit ✕ abhängen.</p>
    ${stripHTML(ids, true)}
    ${specHTML(ids)}
    ${check === 'loading' ? '' : check ? `<p class="error">${esc(check)}</p>` : ''}
    ${partsEditHTML(v, ids)}
    ${rebuildCostHTML(v, ids)}
    <div class="row">
      <button data-edit-save="${v.id}">Speichern</button>
      <button data-edit-cancel>Abbrechen</button>
    </div>
    <h2>Fahrzeuge anhängen</h2>
    ${catalogHTML(mode, v.gauge, baseFit(v.home_base))}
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
      .then(() => renderSoon());
  }
  return myPresets ?? [];
}

/** Prüft eine Zusammenstellung beim Server (Kupplung, Länge, Antrieb). null = in Ordnung. */
function trainCheck(ids: string[], baseId?: number): string | null | 'loading' {
  if (!ids.length) return 'Noch kein Fahrzeug gewählt.';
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
      <input data-preset-name placeholder="Name für die Schnellauswahl" maxlength="60">
      <button data-preset-save ${ok ? '' : 'disabled'}>Als Schnellauswahl speichern</button>
    </div>
    <p class="muted">Die Schnellauswahl siehst nur du; du kaufst daraus direkt in der Basen-Übersicht.</p>`;
}

/** Zug-Editor an einer Basis: neuen Zug zusammenstellen, kaufen oder als Schnellauswahl speichern. */
function composeHTML(): string {
  const e = editing!;
  const b = me!.bases.find((x) => x.id === e.baseId);
  const head = dialogHead('Zug zusammenstellen', b && `Basis ${esc(b.station_name)} · ${esc(baseModeLabel(b))}`);
  if (!b) return `${head}<p class="muted">Basis nicht gefunden.</p>`;
  const ids = e.units;
  const check = trainCheck(ids, b.id);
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
    ${catalogHTML(b.mode, b.gauge, baseFit(b.id))}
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
  // Schwellen wie die automatische Wartung (game.MaintDueAt / MaintUrgentAt)
  const pct = Math.round(c * 100);
  const cls = c > 0.8 ? 'ok' : c > 0.6 ? 'warn' : 'error';
  const due = c > 0.8 ? '' : c > 0.6 ? ' · Wartung fällig' : ' · Wartung dringend';
  return `Zustand <span class="${cls}">${pct} %${due}</span>`;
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
    ? `<button disabled>Entstöre …</button>`
    : `<button data-fix="${run.id}" ${(run.fix_price ?? 0) > (me?.player.money ?? 0) ? 'disabled' : ''}>Entstören (${eur(run.fix_price ?? 0)})</button>`;
  return `<div class="error">⚠ Störung – der Zug steht. Ohne Entstören wird er in <span data-tow-run="${run.id}">${duration(left)}</span> abgeschleppt (zurück zur Basis, defekt).</div>
    ${button}`;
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
/** Umbau mit Teilen: je Gelenkfahrzeug Länge (reale Teilzahlen) und Endteil wählen. */
function partsEditHTML(v: Vehicle, ids: string[]): string {
  const rows = articulated(ids, (id) => catalog.get(id), families)
    .map((a, i) => {
      const f = a.family;
      const lens = f.sections.length > 1
        ? `<label>Länge <select data-parts-len="${i}">${f.sections
            .map((n) => `<option value="${n}" ${n === a.sections ? 'selected' : ''}>${n}-teilig</option>`)
            .join('')}</select></label>`
        : '';
      const tails = f.tail && f.tail_cab
        ? `<label>Endteil <select data-parts-cab="${i}">
            <option value="0" ${a.cab ? '' : 'selected'}>ohne Führerstand (→ Einrichtung)</option>
            <option value="1" ${a.cab ? 'selected' : ''}>mit Führerstand (↔ Zweirichtung)</option></select></label>`
        : '';
      return lens || tails ? `<div class="parts-row"><b>${esc(f.name)}</b>${lens}${tails}</div>` : '';
    })
    .join('');
  if (!rows) return '';
  const sched = v.schedule ? `<p class="warn">Fährt im Umlauf „${esc(v.schedule)}“ – Teile umbauen geht erst, wenn der Zug dort herausgenommen ist.</p>` : '';
  return `<h2>Teile umbauen</h2>${rows}${sched}`;
}

function rebuildCostHTML(v: Vehicle, next: string[]): string {
  const old = v.composition;
  const rebuilt = partsRebuild(old, next, (id) => catalog.get(id), families);
  const fee = partsFee(rebuilt, (id) => catalog.get(id), partsFeeShare);
  const workshop = rebuilt.length
    ? `<p class="muted">Werkstattgebühr für den Teile-Umbau: <b>${eur(fee)}</b> (${Math.round(partsFeeShare * 100)} % des Fahrzeugpreises).
        Danach ist der Zug eine Weile in der Werkstatt – so lange wie nach einem Ausfall.</p>`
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
    ? `<p>Umbau kostet <b>${eur(total)}</b>${total > me!.player.money ? ' <span class="error">– nicht genug Geld</span>' : ''}</p>`
    : `<p>Umbau bringt <b>${eur(-total)}</b> (ausgebaute Teile und abgehängte Fahrzeuge werden verkauft)</p>`) + workshop;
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
      <summary>Flügelzug: Züge ankuppeln${chosen.length ? ` <b>(${chosen.length})</b>` : ''}</summary>
      <p class="muted">Gekuppelt fahren die Züge als einer: eine Trasse, eine Gebühr, die Plätze aller Teile. Am Ziel
        stehen sie wieder einzeln und fahren getrennt weiter – oder wieder gekuppelt.</p>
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
    return `${couplingHTML(v, candidates)}<p class="muted">Kein passender Zuglauf ab ${esc(v.location_name ?? '?')}. Plane einen im Reiter <b>Zugläufe</b> – er muss hier beginnen.</p>`;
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
  return `${couplingHTML(v, candidates)}<p class="muted">Zuglauf wählen – Abfahrt sofort, die Trassengebühr wird vorher bezahlt:</p>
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
          <span class="swatch" style="background:${OWN}"></span>
          <span><b>${esc(r.name)}</b><br><span class="muted">${esc(r.halts[0]?.name ?? '?')} → ${esc(r.halts.at(-1)?.name ?? '?')} · ${r.halts.length} Halte · ${km(r.length_m)}</span>${cost}</span>
        </button>`;
      })
      .join('')}`;
}

function basesHTML(): string {
  const m = me!;
  // alphabetisch nach Station, damit man sie in langen Listen findet
  const rows = [...m.bases]
    .sort((a, b) => a.station_name.localeCompare(b.station_name, 'de'))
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
        const title = unfit ? `fährt hier nicht: ${unfit}` : power?.title ?? '';
        const mark = unfit ? '⛔ ' : presetUnlocked(p) ? '' : '🔒 ';
        return `<option value="${value}" ${ok ? '' : 'disabled'} ${value === chosen ? 'selected' : ''} ${title ? `title="${esc(title)}"` : ''}>${mark}${dir}${power ? `${power.icon} ` : ''}${esc(p.name)} – ${eur(presetPrice(p))}</option>`;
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
  const start = m.bases.length || tutStep() >= 0 // bei laufendem Tutorial erklärt das die Karte oben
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
          // Nach einem Neuimport automatisch neu verlegt: übernehmen oder im Planer korrigieren (auch im Umlauf).
          const fixable = r.status === 'review' && r.route.steps.length > 0;
          const accept = fixable
            ? ` <button class="link" data-route-accept="${r.id}" title="Den neu verlegten Fahrweg (auf der Karte anzeigen per Klick auf den Zuglauf) so übernehmen">Übernehmen</button>`
            : '';
          const review =
            r.status === 'review'
              ? `<div class="warn">Prüfen: ${esc(r.problem ?? '')}${accept}${r.route.steps.length ? '' : ' – Fahrweg bitte neu anlegen.'}</div>`
              : '';
          const notes = (r.notes ?? []).map((n) => `<div class="route-note muted">ⓘ ${esc(n)}</div>`).join('');
          const scheds = r.schedules ?? [];
          const inSched = scheds.length
            ? `<div class="route-scheds muted">im Umlauf ${scheds.map((s) => `<button class="link" data-goto-sched="${s.id}">${esc(s.name)}</button>`).join(', ')}</div>`
            : '';
          const replan = fixable
            ? `<button class="icon" data-route-replan="${r.id}" title="Fahrweg im Planer korrigieren${scheds.length ? ' – bleibt im Umlauf, dafür mit gleich vielen Halten' : ''}">⤳</button>`
            : scheds.length
            ? `<button class="icon" disabled title="Fahrweg gesperrt: steckt im Umlauf ${esc(scheds.map((s) => `„${s.name}“`).join(', '))}. Als Variante bearbeiten geht trotzdem.">⤳</button>`
            : `<button class="icon" data-route-replan="${r.id}" title="Fahrweg im Planer nachbearbeiten">⤳</button>`;
          const variant = scheds.length
            ? `<button class="icon" data-route-variant="${r.id}" title="Im Planer als neue Variante bearbeiten">⧉</button>`
            : '';
          return `<li class="${r.id === shownRoute ? 'active' : ''}" data-show="${r.id}">
              <div><b>${esc(r.name)}</b><br>
              <span class="muted">${esc(halts[0]?.name ?? '?')} → ${esc(halts.at(-1)?.name ?? '?')} · ${halts.length} Halte · ${km(r.length_m)}</span>${inSched}${notes}${review}</div>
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
  await act(() => api.updateRoute(id, { accept: true }), `Fahrweg von „${r.name}“ übernommen.`);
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
    `Zuglauf „${name}“ gespeichert.`,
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
  // Baustelle auf dem Weg: befahrbar, aber Langsamfahrstelle
  const site = c.preview.some((s) => graph.path(s.path).construction)
    ? '<span class="warn" title="Gleis im Bau bzw. in Sanierung (OpenStreetMap) – befahrbar mit Langsamfahrstelle (Straßenbahn 20, Eisenbahn 40 km/h)">🚧 Baustelle</span><br>'
    : '';
  // Durchschnittsgeschwindigkeit zuerst (Hauptgleis gegen langsames Nebengleis), dann die Weichenfahrten
  const speed =
    c.kmh !== undefined
      ? `<span title="Durchschnitt bei ausgefahrener Höchstgeschwindigkeit der Strecke (ohne Anfahren, Bremsen und Zug; Züge ohne LZB/ETCS fahren höchstens 160 km/h) – bis ${until.replace(/<[^>]*>/g, '')}">Ø ${Math.round(c.kmh)} km/h</span> · `
      : '';
  const switches =
    c.switches === 0
      ? 'keine Weiche abzweigend'
      : `<span class="warn" title="Im abzweigenden Strang einer Weiche gilt deren Geschwindigkeit – ohne eigene Angabe des Gleises 40 km/h">${c.switches} ${c.switches === 1 ? 'Weiche' : 'Weichen'} abzweigend</span>`;
  const rec = c.recommended
    ? ' <span class="badge" title="Wenigste abzweigende Weichenfahrten, dann der kürzeste Weg">empfohlen</span>'
    : '';
  return `<button class="option" data-option="${i}">
      <span class="swatch" style="${swatchStyle(i)}"></span>
      <span>${site}${name ? `<b>${esc(name)}</b>${rec}<br>` : rec ? `${rec.trim()}<br>` : ''}${c.side ? `<b>${esc(c.side)}</b><br>` : ''}${c.track ? `${esc(c.track)}<br>` : ''}<span class="muted">${speed}${switches}</span><br><span class="muted">${via}${until}, ${km(graph.length(c.preview))}</span></span>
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
  // Filter Stromversorgung: unpassende Ausfahrten ausblenden (Index bleibt der in v.lines)
  const hidden = v.lines.filter((c) => !lineFits(c)).length;
  const lines =
    v.lines.map((c, i) => (lineFits(c) ? lineButton(c, i) : '')).join('') +
    (hidden
      ? `<p class="muted">${hidden} ${hidden === 1 ? 'Ausfahrt' : 'Ausfahrten'} ohne passende Stromversorgung ausgeblendet (Filter oben).</p>`
      : '');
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
      <input name="name" placeholder="Name des Zuglaufs" required value="${esc(routeNameTyped ?? routeNameSuggestion())}" data-route-name>
      <button type="submit" ${result ? '' : 'disabled'}>Speichern</button>
    </form>`;
  const saveErr = saveError && saveError.plan === planKey() ? `<p class="error">${esc(saveError.text)}</p>` : '';
  return `
    <h2>${edit ? `Zuglauf „${esc(edit.name)}“ bearbeiten` : 'Zuglauf planen'}</h2>
    <p>Start: <b>${esc(graph.stopAt(planner.startNode!)?.station ?? '?')}</b></p>
    ${powerFilterHTML()}
    ${view ? decisionHTML(view) : ''}
    <h2>Halte und Haltepositionen unterwegs</h2>
    <p class="muted">Haken = Zug hält. Der Zuglauf endet am letzten Halt. ✂ = ab hier neu planen.</p>
    <ul class="stops">${stops}</ul>
    <p>Länge bis zum letzten Halt: <b>${km(result ? graph.length(result.steps) : 0)}</b></p>
    ${result ? powerHTML(result.steps) : ''}
    ${saveErr}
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
  const ps = steps.filter((s) => graph.hasPath(s.path)).map((s) => graph.path(s.path));
  if (!ps.length || ps.some((p) => p.power === '?')) return ''; // Netz ohne Fahrdraht-Angaben geladen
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
  if (other) {
    const names = [...others].filter((s) => s !== 'rail').map((s) => (s === 'ac' ? 'Bahnstrom (Wechselstrom)' : s === 'dc' ? 'Gleichstrom der Straßen-/Stadtbahn' : systemLabel(s)));
    parts.push(`${km(other)} mit ${own === 'rail' || !names.length ? 'anderem Stromsystem' : names.join(' bzw. ')}`);
  }
  const who = other && !none
    ? tram ? 'nur Zweisystem-, Zweikraft- oder Akkufahrzeuge' : 'nur Zwei-/Mehrsystem-, Diesel-, Zweikraft- oder Akkufahrzeuge'
    : tram ? 'nur Zweikraft- oder Akku-Straßenbahnen' : 'reine Elektrofahrzeuge fahren hier nicht – Diesel, Zweikraft oder Akku';
  return `<p class="warn">⚡ ${parts.join(', ')}: ${who} (längstes Stück ${km(longest)})</p>`;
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
    if (!confirm(`Anmeldung über ${label} lösen?`)) return;
    void act(async () => {
      await api.unlinkIdentity(key);
      account = null;
    }, `${label} ist nicht mehr verknüpft.`);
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
    if (!me || name !== me.player.name || !confirm('Konto wirklich endgültig löschen?')) return;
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
    void act(() => api.rebuildTrain(Number(el.dataset.editSave), units), 'Zug umgebaut.');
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
    }, accept ? 'Auftrag angenommen – schicke den historischen Zug rechtzeitig los.' : 'Auftrag abgelehnt.');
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
    }, 'Zug gekauft und angehakt – Umlauf speichern nicht vergessen.');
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
    // Wie act(), aber ein Fehler erscheint im Formular (dort, wo man ihn behebt), nicht im Panel.
    void (async () => {
      try {
        const saved = id === null ? await api.createSchedule(req) : await api.updateSchedule(id, req);
        resetDraft();
        schedView = saved.id; // danach die Details des Umlaufs zeigen
        schedEditing = false;
        schedules = null;
        message = {
          text: id === null
            ? `Umlauf „${req.name}“ angelegt – die erste Abfahrt kommt mit dem nächsten Takt.`
            : `Umlauf „${req.name}“ geändert – gilt ab der nächsten Taktabfahrt.`,
        };
        quotes.clear();
        if (graph) {
          schedules = await api.loadSchedules();
          openTimetable(saved.id);
        }
      } catch (err) {
        schedFormError = (err as Error).message;
        message = null;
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
    el.textContent = 'Entstöre …';
    void act(async () => {
      try {
        await api.fixRun(id);
      } finally {
        fixing.delete(id);
      }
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
  onEvent('change', '[data-buy-preset]', (el) => buyChoice.set(Number(el.dataset.buyPreset), (el as HTMLSelectElement).value));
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
  qa('[data-load-detail]').forEach((el) => void fillRunLoad(el, Number((el as HTMLElement).dataset.loadDetail)));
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

function messageHTML(): string {
  if (!message) return '';
  return `<p class="${message.error ? 'error' : 'ok'}">${esc(message.text)}</p>`;
}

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
      if (tab === 'stats') renderSoon();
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
  const factor = s.factor.toLocaleString(locale(), { minimumFractionDigits: 2, maximumFractionDigits: 2 });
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
