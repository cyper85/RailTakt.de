// Bildfahrplan (Zeit-Weg-Diagramm) eines Umlaufs: waagerecht die Stationen des gewählten
// Zuglaufs, senkrecht die Zeit (nach unten). Jede Fahrt ist eine Linie; senkrecht = Aufenthalt.
// An Halten des eigenen Umlaufs (Vorschau) lässt sich die planmäßige Wartezeit ziehen.
import * as api from './api';
import { esc, eur, hoursMinutes, WEEKDAYS } from './format';
import { locale, t } from './i18n';

/** Taktplaner Plus: Züge eines Umlaufs (je Zugteil) und was ein weiterer kostet. */
export interface PlannerTrains {
  label: string; // Zugteil, leer ohne Flügelzug
  count: number;
  src?: number; // Vorlage zum Duplizieren
  name?: string;
  price?: number; // Cent, bei voller Basis samt Stellplatz
  full?: boolean;
  affordable?: boolean;
}
/** Anbindung an das Hauptfenster (Umläufe, Züge, Geld) – nur mit Freischaltung „Taktplaner Plus“. */
export interface PlannerHooks {
  trains(sid: number): PlannerTrains[] | null;
  add(sid: number, src: number): Promise<void>;
  edit(sid: number): void;
}
let hooks: PlannerHooks | null = null;
export const setPlannerHooks = (h: PlannerHooks) => {
  hooks = h;
};
/** Neu zeichnen, z. B. wenn das Hauptfenster die Umläufe nachgeladen hat. */
export const refreshTimetable = () => {
  if (root && !root.hidden) render();
};

const SPANS = [2, 4, 8, 12]; // Stunden
const MAX_HOLD = 3600; // Wartezeit an einem Halt unterwegs (Spielsekunden)
const MAX_START_HOLD = 12 * 3600; // Aufenthalt vor einem Zuglauf (Endbahnhof, Wartungsfenster)
const SECTION_KM = 200; // lange Zugläufe: Abschnitte etwa so lang

/** Abschnitt der Achse: Stationen i0 bis i1 (die Grenzstation gehört zu beiden Nachbarn). */
export interface Section {
  i0: number;
  i1: number;
}

/** Teilt die Achse in Abschnitte von etwa SECTION_KM, geschnitten bevorzugt an großen Bahnhöfen
 *  (major, bis 40 % neben der idealen Stelle), sonst an der nächsten Station. Kurze Achsen: ein Abschnitt. */
export function sections(stations: { d: number; major?: boolean }[]): Section[] {
  const n = stations.length;
  if (n < 3) return [{ i0: 0, i1: Math.max(0, n - 1) }];
  const d0 = stations[0].d;
  const total = stations[n - 1].d - d0;
  const k = Math.ceil(total / (SECTION_KM * 1000));
  if (k <= 1) return [{ i0: 0, i1: n - 1 }];
  const len = total / k;
  const cuts = [0];
  for (let j = 1; j < k; j++) {
    const target = d0 + j * len;
    let best = -1;
    let bestScore = Infinity;
    for (let i = cuts[cuts.length - 1] + 1; i < n - 1; i++) {
      const dist = Math.abs(stations[i].d - target);
      const score = stations[i].major && dist <= 0.4 * len ? dist : dist + len; // große Bahnhöfe zuerst
      if (score < bestScore) [best, bestScore] = [i, score];
    }
    if (best > 0) cuts.push(best);
  }
  cuts.push(n - 1);
  return cuts.slice(1).map((i1, j) => ({ i0: cuts[j], i1 }));
}
const M = { top: 120, left: 64, right: 24, bottom: 16 };

interface Drag {
  sid: number;
  start: boolean; // Startminute statt Wartezeit
  r: number;
  k: number;
  y0: number;
  s0: number;
  s: number;
}

const st = {
  id: 0, // Umlauf, dessen Zuglauf die Achse ist
  edit: 0, // Umlauf, der bearbeitet wird (Anfasser)
  route: 0,
  span: 4 * 3600,
  start: null as number | null, // null: Live ab jetzt (−30 min) mitlaufen, Planung morgen zur selben Stunde
  plan: true, // Planungsansicht: Musterfahrplan, steht still (kein Neuladen von selbst)
  sec: null as number | null, // Abschnitt der Achse (-1 = ganzer Lauf, null = noch nicht gewählt)
  tak: null as number | null, // Taktabfahrt der Fahrt, der die Abschnitte folgen
  asOf: 0, // Planungsansicht: wann zuletzt geladen (echte Zeit, ms)
  data: null as api.Timetable | null,
  drag: null as Drag | null,
  pick: null as (api.TimetableHold & { sid: number; name: string }) | null, // Anfasser angeklickt: Minuten eintippen
  sym: null as { y0: number; m0: number; m: number } | null, // Symmetrieachse ziehen
  msg: '',
  busy: false,
  timer: 0,
};
let root: HTMLDivElement | null = null;
let onClose: (() => void) | null = null;

function clock(t: number, day = false): string {
  const d = Math.floor(t / 86400);
  const s = t - d * 86400;
  const hm = `${String(Math.floor(s / 3600)).padStart(2, '0')}:${String(Math.floor((s % 3600) / 60)).padStart(2, '0')}`;
  return day ? `${WEEKDAYS[((d % 7) + 7) % 7]} ${hm}` : hm;
}

/** Öffnet den Bildfahrplan eines Umlaufs (über der Karte). */
export function openTimetable(id: number, closed?: () => void): void {
  onClose = closed ?? null;
  Object.assign(st, {
    id,
    edit: id,
    route: 0,
    start: null,
    plan: true,
    sec: null,
    tak: null,
    data: null,
    drag: null,
    pick: null,
    sym: null,
    msg: '',
  });
  if (!root) {
    root = document.createElement('div');
    root.id = 'timetable';
    document.body.append(root);
    root.addEventListener('click', onClick);
    root.addEventListener('change', onChange);
    root.addEventListener('pointerdown', onPointerDown);
    root.addEventListener('submit', (e) => {
      e.preventDefault();
      const input = root?.querySelector<HTMLInputElement>('[data-tt-pickmin]');
      if (input) savePick(Number(input.value) || 0);
    });
    window.addEventListener('keydown', (e) => {
      if (e.key === 'Escape' && root?.isConnected && !root.hidden) closeTimetable();
    });
    window.addEventListener('resize', () => root && !root.hidden && render());
  }
  root.hidden = false;
  render();
  void load();
  clearInterval(st.timer);
  st.timer = window.setInterval(() => {
    if (!st.plan && !st.drag && !st.sym && !st.busy && !document.hidden) void load();
  }, 15000);
}

export function closeTimetable(): void {
  if (!root) return;
  root.hidden = true;
  clearInterval(st.timer);
  onClose?.();
}

async function load(): Promise<void> {
  try {
    st.data = await api.loadTimetable(st.id, st.route, st.start, st.span, st.plan);
    st.route = st.data.axis.route;
    if (st.plan) {
      st.start = st.data.from; // Fenster festhalten: es läuft nicht mit der Uhr
      st.asOf = Date.now();
    }
    if (st.sec === null) {
      // lange Zugläufe beginnen mit dem ersten Abschnitt, das Fenster folgt der Fahrt
      st.sec = sections(st.data.axis.stations).length > 1 ? 0 : -1;
      if (st.sec === 0) return goSection(0);
    }
  } catch (e) {
    st.msg = (e as Error).message;
  }
  render();
}

function render(): void {
  if (!root) return;
  const d = st.data;
  const routes = d?.schedule.routes ?? [];
  const ownConflicts = d?.trains.filter((t) => editing(t) && t.conflicts?.length).length ?? 0;
  const editName = d?.trains.find((t) => t.sid === st.edit)?.schedule ?? d?.schedule.name ?? '';
  root.innerHTML = `<div class="tt-head">
      <div><b>${t('tt.heading')}${d ? ` – ${esc(d.schedule.name)}` : ''}</b>
        <span class="muted">${d ? t('tt.every', { interval: hoursMinutes(d.schedule.interval_min) }) : t('tt.loading')}</span>
        ${st.edit !== st.id && d ? `<br><span class="tt-editing">${t('tt.editing', { name: esc(editName) })}</span> <button data-tt-edit="${st.id}">${t('tt.backTo', { name: esc(d.schedule.name) })}</button> <button data-tt-open="${st.edit}">${t('tt.graphOf', { name: esc(editName) })}</button>` : ''}
        ${ownConflicts ? `<span class="warn">${t('tt.conflicts', { n: ownConflicts })}</span>` : ''}</div>
      ${st.pick ? pickHTML(st.pick) : ''}
      ${d ? sectionsHTML(d) : ''}
      <label>${t('tt.axis')} <select data-tt-route>${routes.map((n, i) => `<option value="${i}" ${i === st.route ? 'selected' : ''}>${esc(n)}</option>`).join('')}</select></label>
      <div class="tt-mode">
        <button data-tt-mode="plan" class="${st.plan ? 'on' : ''}" title="${t('tt.modePlanTip')}">${t('tt.modePlan')}</button>
        <button data-tt-mode="live" class="${st.plan ? '' : 'on'}" title="${t('tt.modeLiveTip')}">${t('tt.modeLive')}</button>
        ${st.plan && d ? `<span class="muted">${t('tt.planFrom', { time: clock(d.from, true) })}</span> <button data-tt-refresh title="${t('tt.refreshTip')}">↻</button> <span class="muted">${t('tt.asOf', { time: new Date(st.asOf).toLocaleTimeString(locale(), { hour: '2-digit', minute: '2-digit' }) })}</span>` : ''}
      </div>
      <div class="tt-nav">
        ${st.plan ? `<button data-tt-shift="-24">◀ ${t('tt.day')}</button>` : ''}
        <button data-tt-shift="-1">◀ 1 h</button>
        ${st.plan ? `<button data-tt-now>${t('tt.tomorrow')}</button>` : `<button data-tt-now ${st.start === null ? 'disabled' : ''}>${t('tt.now')}</button>`}
        <button data-tt-shift="1">1 h ▶</button>
        ${st.plan ? `<button data-tt-shift="24">${t('tt.day')} ▶</button>` : ''}
        <select data-tt-span>${SPANS.map((h) => `<option value="${h}" ${h * 3600 === st.span ? 'selected' : ''}>${h} h</option>`).join('')}</select>
      </div>
      ${d ? plannerHTML() : ''}
      ${d?.symmetry ? symmetryHTML(d) : ''}
      <div class="tt-legend">
        <span><i class="own"></i>${t('tt.legendOwn')}</span><span><i class="mine"></i>${t('tt.legendMine')}</span><span><i class="other"></i>${t('tt.legendOther')}</span>
        <span><i class="res"></i>${t('tt.legendRes')}</span><span><i class="plan"></i>${t('tt.legendPlan')}</span>
        <span><i class="conflict"></i>${t('tt.legendConflict')}</span><span><i class="double"></i>${t('tt.legendDouble')}</span><span>${t('tt.legendBold')}</span>${d?.symmetry ? `<span><i class="sym"></i>${t('tt.legendSym')}</span>` : ''}
      </div>
      <button class="icon" data-tt-close title="${t('tt.closeEsc')}">✕</button>
    </div>
    ${st.msg ? `<div class="tt-msg warn">${esc(st.msg)}</div>` : ''}
    <div class="tt-body"></div>
    <div class="tt-foot muted">${st.plan ? t('tt.footPlan') : ''}${t('tt.foot')}${d?.symmetry ? t('tt.footSym') : ''}</div>`;
  // Diagramm erst jetzt: seine Größe hängt davon ab, wie hoch der Kopf geworden ist
  if (d) root.querySelector('.tt-body')!.innerHTML = svgHTML(d);
}

function svgHTML(d: api.Timetable): string {
  const body = root!.querySelector('.tt-body') as HTMLElement | null;
  const W = Math.max(600, (body?.clientWidth || root!.clientWidth - 24) - 2);
  const H = Math.max(300, (body?.clientHeight || root!.clientHeight - 140) - 4);
  const stations = d.axis.stations;
  const range = currentSection(d);
  const inRange = (i: number) => i >= range.i0 && i <= range.i1;
  const d0 = stations[range.i0]?.d ?? 0;
  const d1 = stations[range.i1]?.d ?? 1;
  const x = (i: number) => M.left + ((stations[i].d - d0) / Math.max(1, d1 - d0)) * (W - M.left - M.right);
  const y = (t: number) => M.top + ((t - d.from) / (d.to - d.from)) * (H - M.top - M.bottom);
  const pxPerMin = (H - M.top - M.bottom) / ((d.to - d.from) / 60);

  const parts: string[] = [];
  // Zeitraster
  const step = [5, 10, 15, 30, 60, 120].find((m) => m * pxPerMin >= 36) ?? 120;
  for (let t = Math.ceil(d.from / 60 / step) * step * 60; t <= d.to; t += step * 60) {
    const yy = y(t).toFixed(1);
    const full = t % 3600 === 0;
    parts.push(
      `<line class="tt-grid${full ? ' hour' : ''}" x1="${M.left}" x2="${W - M.right}" y1="${yy}" y2="${yy}"/>`,
    );
    parts.push(
      `<text class="tt-time" x="${M.left - 6}" y="${yy}" dy="4" text-anchor="end">${clock(t, t % 86400 === 0)}</text>`,
    );
  }
  // Zweigleisige Abschnitte hinterlegen
  d.axis.double?.forEach((dbl, i) => {
    if (dbl && inRange(i) && inRange(i + 1))
      parts.push(
        `<rect class="tt-double" x="${x(i).toFixed(1)}" y="${M.top}" width="${(x(i + 1) - x(i)).toFixed(1)}" height="${H - M.top - M.bottom}"><title>${t('tt.doubleTip')}</title></rect>`,
      );
  });
  // Stationen
  stations.forEach((s, i) => {
    if (!inRange(i)) return;
    const xx = x(i).toFixed(1);
    const weak = s.name.startsWith('Weichenbereich');
    const cls = s.pass ? ' pass' : weak ? ' weak' : '';
    parts.push(`<line class="tt-station${cls}" x1="${xx}" x2="${xx}" y1="${M.top}" y2="${H - M.bottom}"/>`);
    parts.push(
      `<text class="tt-sname${cls}" transform="translate(${xx},${M.top - 6}) rotate(-50)">${s.pass ? `<title>${t('tt.passTip')}</title>` : ''}${esc(weak ? s.name.replace('Weichenbereich bei ', 'Weichen ') : s.name)}</text>`,
    );
  });
  // Symmetrieachsen und Abweichung je Station
  if (d.symmetry && d.schedule.interval_min > 0) {
    const m = st.sym ? st.sym.m : d.symmetry.minute;
    const half = (d.schedule.interval_min * 60) / 2;
    const first = m * 60 + Math.ceil((d.from - m * 60) / half) * half;
    for (let at = first; at <= d.to; at += half) {
      const yy = y(at).toFixed(1);
      parts.push(`<g class="tt-sym${st.sym ? ' active' : ''}" data-sym="${at}">
        <line x1="${M.left}" x2="${W - M.right}" y1="${yy}" y2="${yy}"/>
        <line class="hit" x1="${M.left}" x2="${W - M.right}" y1="${yy}" y2="${yy}"/>
        <text x="${W - M.right - 4}" y="${yy}" dy="-4" text-anchor="end">${t('tt.symLabel', { m: String(m).padStart(2, '0') })}</text>
        <title>${t('tt.symAxisTip', { m: String(m).padStart(2, '0') })}</title></g>`);
    }
    if (!st.sym && !st.drag)
      for (const [k, dev] of Object.entries(d.symmetry.deviations)) {
        const i = Number(k);
        if (!stations[i] || !inRange(i)) continue;
        const ok = Math.abs(dev) < 60;
        const mins = Math.round(Math.abs(dev) / 60);
        parts.push(
          `<text class="tt-dev${ok ? ' ok' : ''}" x="${x(i).toFixed(1)}" y="${M.top + 12}" text-anchor="middle">${ok ? '✓' : `${dev > 0 ? '+' : '−'}${mins}′`}<title>${esc(stations[i].name)}: ${ok ? t('tt.symmetric') : t(dev > 0 ? 'tt.late' : 'tt.early', { n: mins })}</title></text>`,
        );
      }
  }
  // jetzt (nicht in der Planungsansicht – dort ist es ein Musterfahrplan)
  if (!d.plan && d.now >= d.from && d.now <= d.to) {
    const yy = y(d.now).toFixed(1);
    parts.push(`<line class="tt-now" x1="${M.left}" x2="${W - M.right}" y1="${yy}" y2="${yy}"/>`);
  }
  // Fahrten: fremde zuerst, der eigene Umlauf obenauf
  const order = (t: api.TimetableTrain) => (editing(t) ? 2 : t.mine ? 1 : 0);
  const trains = [...d.trains].sort((a, b) => order(a) - order(b));
  const handles: string[] = [];
  const trainParts: string[] = [];
  const conflicts: string[] = [];
  for (const tr of trains) {
    const cls = `tt-train ${editing(tr) ? 'own' : tr.mine ? 'mine' : 'other'} ${tr.kind}`;
    const title = esc(
      `${tr.label}${tr.kind === 'plan' ? t('tt.titlePlan') : tr.kind === 'res' ? t('tt.titleRes') : ''}`,
    );
    for (const seg of shifted(tr)) {
      const pts: string[] = [];
      for (const v of seg) {
        pts.push(`${x(v.i).toFixed(1)},${y(v.a).toFixed(1)}`, `${x(v.i).toFixed(1)},${y(v.b).toFixed(1)}`);
        if (editing(tr) && tr.kind !== 'run' && v.h) {
          const dragging = st.drag && st.drag.r === v.h.r && st.drag.k === v.h.k;
          const s = dragging ? st.drag!.s : v.h.s;
          const start = v.h.r === 0 && v.h.k === 0;
          const [hx, hy] = [x(v.i).toFixed(1), y(v.b).toFixed(1)];
          const name = esc(d.axis.stations[v.i].name);
          if (v.h.base && !start) {
            const ok = (v.h.wait ?? 0) - v.h.s + s >= (v.h.need ?? 0);
            const need = Math.ceil((v.h.need ?? 0) / 60);
            handles.push(
              `<text class="tt-maint${ok ? ' ok' : ''}" x="${hx}" y="${hy}" dx="-14" dy="4" text-anchor="middle">🔧<title>${ok ? t('tt.maintFits', { name, n: need }) : t('tt.maintShort', { name, n: need })}</title></text>`,
            );
          }
          handles.push(`<g class="tt-hold${dragging ? ' active' : ''}${start ? ' start' : ''}" data-hold="${tr.sid}:${v.h.r}:${v.h.k}:${v.h.s}" data-name="${name}" data-base="${v.h.base ? `${v.h.need ?? 0}:${v.h.wait ?? 0}` : ''}">
            ${
              start
                ? `<rect x="${Number(hx) - 4.5}" y="${Number(hy) - 4.5}" width="9" height="9" transform="rotate(45 ${hx} ${hy})"><title>${t('tt.startTip', { name, m: s / 60 })}</title></rect>`
                : `<circle cx="${hx}" cy="${hy}" r="4.5"><title>${s ? t('tt.holdTip', { name, n: s / 60 }) : t('tt.holdDrag', { name })}</title></circle>`
            }
            ${start ? (dragging ? `<text x="${Number(hx) + 9}" y="${hy}" dy="4">:${String((((s / 60) % 60) + 60) % 60).padStart(2, '0')}</text>` : '') : s ? `<text x="${(x(v.i) + (x(v.i) > W - 60 ? -8 : 8)).toFixed(1)}" text-anchor="${x(v.i) > W - 60 ? 'end' : 'start'}" y="${y(v.b).toFixed(1)}" dy="4">+${s / 60}</text>` : ''}</g>`);
        }
      }
      trainParts.push(`<polyline class="${cls}" points="${pts.join(' ')}"><title>${title}</title></polyline>`);
      // Flügelzug: Zugteil am Anfang jedes Stücks der eigenen Vorschau
      if (tr.part && editing(tr) && seg.length > 1) {
        trainParts.push(
          `<text class="tt-part" x="${(x(seg[0].i) + 5).toFixed(1)}" y="${y(seg[0].b).toFixed(1)}" dy="-4">${esc(tr.part)}</text>`,
        );
      }
      if (tr.sid && !editing(tr))
        trainParts.push(
          `<polyline class="tt-hit" data-sid="${tr.sid}" points="${pts.join(' ')}"><title>${title}${t('tt.titleClick')}</title></polyline>`,
        );
    }
    if (!st.drag) {
      for (const c of tr.conflicts ?? []) {
        for (const seg of tr.segs) {
          const pts = clip(seg, c.from, c.to, x).map(([px, tt]) => `${px.toFixed(1)},${y(tt).toFixed(1)}`);
          if (pts.length)
            conflicts.push(
              `<polyline class="tt-conflict" points="${pts.join(' ')}"><title>${esc(t('tt.conflictTip', { train: tr.label, other: c.with }))}</title></polyline>`,
            );
        }
      }
    }
  }
  const clipDef = `<clipPath id="tt-clip"><rect x="${M.left - 12}" y="${M.top}" width="${W - M.left - M.right + 24}" height="${H - M.top - M.bottom}"/></clipPath>`;
  return `<svg width="${W}" height="${H}" viewBox="0 0 ${W} ${H}" data-ppm="${pxPerMin}">${clipDef}${parts.join('')}<g clip-path="url(#tt-clip)">${trainParts.join('')}${conflicts.join('')}${handles.join('')}</g></svg>`;
}

/** Gewählter Abschnitt der Achse (ganzer Lauf, wenn keiner gewählt ist). */
function currentSection(d: api.Timetable): Section {
  const secs = sections(d.axis.stations);
  return st.sec !== null && st.sec >= 0 && secs[st.sec]
    ? secs[st.sec]
    : { i0: 0, i1: Math.max(0, d.axis.stations.length - 1) };
}

/** Kopfzeile Abschnitte (nur bei langen Zugläufen): Auswahl, blättern, welcher Fahrt das Fenster folgt. */
function sectionsHTML(d: api.Timetable): string {
  const secs = sections(d.axis.stations);
  if (secs.length < 2) return '';
  const name = (i: number) => esc(d.axis.stations[i].name);
  const cur = st.sec ?? -1;
  return `<div class="tt-secs">
      <button data-tt-secstep="-1" ${cur <= 0 ? 'disabled' : ''} title="${t('tt.secPrev')}">◀</button>
      <select data-tt-sec>
        <option value="-1" ${cur < 0 ? 'selected' : ''}>${t('tt.secAll')}</option>
        ${secs.map((s, j) => `<option value="${j}" ${j === cur ? 'selected' : ''}>${j + 1}: ${name(s.i0)} – ${name(s.i1)}</option>`).join('')}
      </select>
      <button data-tt-secstep="1" ${cur >= secs.length - 1 ? 'disabled' : ''} title="${t('tt.secNext')}">▶</button>
      ${cur >= 0 && st.tak !== null ? `<span class="muted">${t('tt.following', { time: clock(st.tak, true) })}</span>` : ''}
    </div>`;
}

/** Abschnitt k zeigen; das Zeitfenster folgt einer Fahrt des Umlaufs (st.tak): von ihrer Einfahrt in den
 *  Abschnitt bis zur Ausfahrt. Ohne Zeiten des Umlaufs auf der Achse bleibt das Fenster. */
function goSection(k: number): void {
  const d = st.data;
  if (!d) return;
  st.sec = k;
  const secs = sections(d.axis.stations);
  const iv = d.schedule.interval_min * 60;
  const ot = d.own_times ?? {};
  const sec = secs[k];
  if (k < 0 || !sec || iv <= 0) return render();
  const rel = (i0: number, i1: number) =>
    Object.entries(ot)
      .filter(([i]) => Number(i) >= i0 && Number(i) <= i1)
      .map(([, v]) => v);
  const inSec = rel(sec.i0, sec.i1);
  const all = rel(0, d.axis.stations.length - 1);
  if (!inSec.length) return render();
  if (st.tak === null) {
    // Fahrt wählen: die erste, die ab Fensteranfang auf die Achse kommt
    const first = Math.min(...all.map((v) => v[0]));
    const off = d.schedule.offset_min * 60;
    st.tak = off + Math.ceil((d.from - first - off) / iv) * iv;
  }
  const entry = Math.min(...inSec.map((v) => v[0]));
  const exit = Math.max(...inSec.map((v) => v[1]));
  st.span = (SPANS.find((h) => h * 3600 >= exit - entry + 1800) ?? SPANS[SPANS.length - 1]) * 3600;
  st.start = Math.floor((st.tak + entry - 900) / 60) * 60;
  void load();
}

/** Segmente eines Zuges – beim Ziehen mit der geänderten Wartezeit (Vorschau des eigenen Umlaufs). */
function shifted(t: api.TimetableTrain): api.TimetableVisit[][] {
  const dr = st.drag;
  if (!dr || t.sid !== dr.sid || t.kind === 'run' || dr.s === dr.s0) return t.segs;
  const delta = dr.s - dr.s0;
  let on = dr.start; // Startminute: die ganze Fahrt verschiebt sich
  return t.segs.map((seg) =>
    seg.map((v) => {
      if (on) return { ...v, a: v.a + delta, b: v.b + delta };
      if (v.h && v.h.r === dr.r && v.h.k === dr.k) {
        on = true;
        return { ...v, b: v.b + delta };
      }
      return v;
    }),
  );
}

/** Gehört der Zug zum gerade bearbeiteten Umlauf? */
const editing = (t: api.TimetableTrain) => t.sid !== undefined && t.sid === st.edit;

/** Kopfzeile Taktplaner Plus: Züge des bearbeiteten Umlaufs, weiteren dazukaufen, Rücksprung ins Formular. */
function plannerHTML(): string {
  const list = hooks?.trains(st.edit);
  if (!list) return '';
  const items = list
    .map((p) => {
      const add =
        p.src !== undefined && p.price !== undefined
          ? ` <button data-tt-add="${p.src}" ${p.affordable && !st.busy ? '' : 'disabled'} title="${t(p.full ? 'tt.addTipFull' : 'tt.addTip', { name: esc(p.name ?? '') })}">${t(p.full ? 'tt.addTrainSlot' : 'tt.addTrain', { price: eur(p.price) })}</button>`
          : '';
      return `<span>${p.label ? `${esc(p.label)}: ` : ''}${t('tt.trains', { n: p.count })}${add}</span>`;
    })
    .join(' · ');
  return `<div class="tt-planner">${t('tt.trainsInSchedule', { items })}
      <button data-tt-editsched title="${t('tt.editSchedTip')}">${t('tt.editSched')}</button></div>`;
}

/** Kopfzeile Symmetrieminute: Minute, eigene für den Umlauf, Ausrichten. */
function symmetryHTML(d: api.Timetable): string {
  const s = d.symmetry!;
  const devs = Object.values(s.deviations);
  const worst = devs.length ? Math.max(...devs.map(Math.abs)) : 0;
  const align =
    s.align_offset !== undefined && s.align_offset !== d.schedule.offset_min
      ? `<button data-tt-align="${s.align_offset}" title="${t('tt.alignTip')}">${t('tt.align', { m: String(s.align_offset % 60).padStart(2, '0') })}</button>`
      : '';
  const state = !devs.length
    ? `<span class="muted">${t('tt.noBothWays')}</span>`
    : worst < 60
      ? `<span class="ok">✓ ${t('tt.symmetric')}</span>`
      : `<span class="warn">${t('tt.offBy', { n: Math.round(worst / 60) })}</span>`;
  return `<div class="tt-symctl">
      <label title="${t('tt.symMinuteTip')}">${t('tt.symMinute')}<input type="number" min="0" max="59" step="1" value="${s.minute}" data-tt-sym></label>
      <label title="${t('tt.symOwnTip', { m: String(s.network).padStart(2, '0') })}"><input type="checkbox" data-tt-symown ${s.own ? 'checked' : ''}> ${t('tt.symOwn')}</label>
      ${state} ${align}
    </div>`;
}

/** Symmetrieminute speichern – für den Umlauf, wenn er eine eigene hat, sonst fürs Netz. */
function saveSymmetry(minute: number, scope?: 'network' | 'schedule' | 'reset'): void {
  const d = st.data;
  if (!d?.symmetry) return;
  st.busy = true;
  api
    .setSymmetry(d.schedule.id, ((minute % 60) + 60) % 60, scope ?? (d.symmetry.own ? 'schedule' : 'network'))
    .then(() => {
      st.msg = '';
    })
    .catch((err: Error) => {
      st.msg = err.message;
    })
    .finally(() => {
      st.sym = null;
      st.busy = false;
      void load();
    });
}

function onClick(e: Event): void {
  const el = (e.target as Element).closest<HTMLElement | SVGElement>(
    '[data-tt-close],[data-tt-pickclose],[data-tt-shift],[data-tt-now],[data-tt-mode],[data-tt-secstep],[data-tt-refresh],[data-tt-edit],[data-tt-open],[data-tt-align],[data-tt-add],[data-tt-editsched],[data-sid]',
  );
  if (!el) return;
  if (el.dataset.ttClose !== undefined) return closeTimetable();
  if (el.dataset.ttPickclose !== undefined) {
    st.pick = null;
    return render();
  }
  if (el.dataset.ttMode) {
    const plan = el.dataset.ttMode === 'plan';
    if (plan !== st.plan) Object.assign(st, { plan, start: null, msg: '', sec: null, tak: null });
    return void load();
  }
  if (el.dataset.ttRefresh !== undefined) return void load();
  if (!st.data) return;
  if (el.dataset.ttEditsched !== undefined && hooks) {
    const sid = st.edit;
    closeTimetable();
    return hooks.edit(sid);
  }
  if (el.dataset.ttAdd && hooks) {
    st.busy = true;
    render();
    hooks
      .add(st.edit, Number(el.dataset.ttAdd))
      .then(() => {
        st.msg = '';
      })
      .catch((err: Error) => {
        st.msg = err.message;
      })
      .finally(() => {
        st.busy = false;
        void load();
      });
    return;
  }
  if (el.dataset.ttAlign) {
    st.busy = true;
    api
      .setScheduleOffset(st.data.schedule.id, Number(el.dataset.ttAlign))
      .then(() => {
        st.msg = '';
      })
      .catch((err: Error) => {
        st.msg = err.message;
      })
      .finally(() => {
        st.busy = false;
        void load();
      });
    return;
  }
  const edit = el.dataset.sid ?? el.dataset.ttEdit;
  if (edit) {
    st.edit = Number(edit); // anderen eigenen Umlauf bearbeiten – die Achse bleibt
    st.msg = '';
    return render();
  }
  if (el.dataset.ttOpen) {
    Object.assign(st, { id: Number(el.dataset.ttOpen), edit: Number(el.dataset.ttOpen), route: 0, msg: '', sec: null });
  }
  if (el.dataset.ttSecstep) return goSection((st.sec ?? -1) + Number(el.dataset.ttSecstep));
  st.tak = null; // Fenster von Hand verschoben: beim nächsten Abschnitt die Fahrt neu wählen
  if (el.dataset.ttNow !== undefined) st.start = null;
  if (el.dataset.ttShift) st.start = (st.start ?? st.data.from) + Number(el.dataset.ttShift) * 3600;
  void load();
}

function onChange(e: Event): void {
  const el = e.target as HTMLSelectElement;
  if (el.dataset.ttSym !== undefined) return saveSymmetry(Math.round(Number(el.value) || 0));
  if (el.dataset.ttSymown !== undefined) {
    const m = st.data?.symmetry?.minute ?? 0;
    return saveSymmetry(m, (el as unknown as HTMLInputElement).checked ? 'schedule' : 'reset');
  }
  if (el.dataset.ttSec !== undefined) return goSection(Number(el.value));
  if (el.dataset.ttRoute !== undefined) Object.assign(st, { route: Number(el.value), sec: null });
  if (el.dataset.ttSpan !== undefined) st.span = Number(el.value) * 3600;
  st.tak = null;
  void load();
}

function onPointerDown(e: PointerEvent): void {
  const sym = (e.target as Element).closest<SVGGElement>('[data-sym]');
  if (sym && st.data?.symmetry) return dragSymmetry(e, st.data.symmetry.minute);
  const g = (e.target as Element).closest<SVGGElement>('[data-hold]');
  if (!g) return;
  e.preventDefault();
  const [sid, r, k, s] = g.dataset.hold!.split(':').map(Number);
  st.drag = { sid, start: r === 0 && k === 0, r, k, y0: e.clientY, s0: s, s };
  const ppm = Number(root!.querySelector('svg')?.dataset.ppm) || 1;
  const move = (ev: PointerEvent) => {
    const dr = st.drag!;
    const step = Math.round((ev.clientY - dr.y0) / ppm) * 60;
    // Start: früher oder später (höchstens um einen Takt); Wartezeit: 0 bis 60 min
    const iv = (st.data?.trains.find((t) => t.sid === dr.sid && t.interval_min)?.interval_min ?? 60) * 60;
    const s = dr.start
      ? Math.min(dr.s0 + iv - 60, Math.max(dr.s0 - iv + 60, dr.s0 + step))
      : Math.min(dr.k === 0 ? MAX_START_HOLD : MAX_HOLD, Math.max(0, dr.s0 + step));
    if (s !== dr.s) {
      dr.s = s;
      render();
    }
  };
  const up = () => {
    window.removeEventListener('pointermove', move);
    window.removeEventListener('pointerup', up);
    const dr = st.drag!;
    if (dr.s === dr.s0) {
      // nur angeklickt: Wartezeit eintippen (nicht am Start – dort gilt die Startminute)
      st.drag = null;
      const [need, wait] = (g.dataset.base ?? '').split(':').map(Number);
      st.pick = dr.start
        ? null
        : { sid: dr.sid, r: dr.r, k: dr.k, s: dr.s0, name: g.dataset.name ?? '', base: !!g.dataset.base, need, wait };
      render();
      root?.querySelector<HTMLInputElement>('[data-tt-pickmin]')?.focus();
      return;
    }
    st.pick = null;
    st.busy = true;
    (dr.start
      ? api.setScheduleOffset(dr.sid, Math.round(dr.s / 60))
      : api.setHold(dr.sid, { r: dr.r, k: dr.k, s: dr.s })
    )
      .then(() => {
        st.msg = '';
      })
      .catch((err: Error) => {
        st.msg = err.message;
      })
      .finally(() => {
        st.drag = null;
        st.busy = false;
        void load();
      });
  };
  window.addEventListener('pointermove', move);
  window.addEventListener('pointerup', up);
}

/** Kopfzeile: Wartezeit eines angeklickten Anfassers in Minuten eintippen, mit Wartungsfenster. */
function pickHTML(p: NonNullable<typeof st.pick>): string {
  const max = (p.k === 0 ? MAX_START_HOLD : MAX_HOLD) / 60;
  const need = Math.ceil((p.need ?? 0) / 60);
  const maint = p.base
    ? (p.wait ?? 0) >= (p.need ?? 0)
      ? `<span class="ok">🔧 ${t('tt.maintFits', { name: p.name, n: need })}</span>`
      : `<span class="warn">🔧 ${t('tt.maintShort', { name: p.name, n: need })}</span>`
    : p.k === 0
      ? `<span class="muted">${t('tt.maintNoBase')}</span>`
      : '';
  return `<form class="tt-pick" data-tt-pick>
      <label>${t(p.k === 0 ? 'tt.pickStart' : 'tt.pickHold', { name: p.name })}
        <input type="number" min="0" max="${max}" step="1" value="${p.s / 60}" data-tt-pickmin> min</label>
      <button type="submit">${t('tt.pickApply')}</button> <button type="button" data-tt-pickclose>✕</button> ${maint}
    </form>`;
}

/** Eingetippte Wartezeit speichern. */
function savePick(minutes: number): void {
  const p = st.pick;
  if (!p) return;
  const max = p.k === 0 ? MAX_START_HOLD : MAX_HOLD;
  const s = Math.min(max, Math.max(0, Math.round(minutes) * 60));
  st.busy = true;
  api
    .setHold(p.sid, { r: p.r, k: p.k, s })
    .then(() => {
      st.msg = '';
      st.pick = null;
    })
    .catch((err: Error) => {
      st.msg = err.message;
    })
    .finally(() => {
      st.busy = false;
      void load();
    });
}

/** Symmetrieachse ziehen: verschiebt die Minute (alle Achsen gemeinsam). */
function dragSymmetry(e: PointerEvent, m0: number): void {
  e.preventDefault();
  st.sym = { y0: e.clientY, m0, m: m0 };
  const ppm = Number(root!.querySelector('svg')?.dataset.ppm) || 1;
  const move = (ev: PointerEvent) => {
    const m = (((m0 + Math.round((ev.clientY - st.sym!.y0) / ppm)) % 60) + 60) % 60;
    if (m !== st.sym!.m) {
      st.sym!.m = m;
      render();
    }
  };
  const up = () => {
    window.removeEventListener('pointermove', move);
    window.removeEventListener('pointerup', up);
    if (st.sym!.m === m0) {
      st.sym = null;
      render();
      return;
    }
    saveSymmetry(st.sym!.m);
  };
  window.addEventListener('pointermove', move);
  window.addEventListener('pointerup', up);
}

/** Teil der Linie eines Zuges (Punkte x-Pixel, Zeit) zwischen den Zeiten from und to. */
function clip(seg: api.TimetableVisit[], from: number, to: number, x: (i: number) => number): [number, number][] {
  const pts: [number, number][] = [];
  for (const v of seg) pts.push([x(v.i), v.a], [x(v.i), v.b]);
  const out: [number, number][] = [];
  const at = (p: [number, number], q: [number, number], t: number): [number, number] =>
    q[1] === p[1] ? [q[0], t] : [p[0] + ((q[0] - p[0]) * (t - p[1])) / (q[1] - p[1]), t];
  for (let k = 0; k + 1 < pts.length; k++) {
    const [p, q] = [pts[k], pts[k + 1]];
    if (q[1] < from || p[1] > to) continue;
    const a = p[1] < from ? at(p, q, from) : p;
    const b = q[1] > to ? at(p, q, to) : q;
    if (!out.length || out[out.length - 1][0] !== a[0] || out[out.length - 1][1] !== a[1]) out.push(a);
    out.push(b);
  }
  return out;
}
