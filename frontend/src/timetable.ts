// Bildfahrplan (Zeit-Weg-Diagramm) eines Umlaufs: waagerecht die Stationen des gewählten
// Zuglaufs, senkrecht die Zeit (nach unten). Jede Fahrt ist eine Linie; senkrecht = Aufenthalt.
// An Halten des eigenen Umlaufs (Vorschau) lässt sich die planmäßige Wartezeit ziehen.
import * as api from './api';
import { esc, eur, hoursMinutes } from './format';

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

const WEEKDAYS = ['Mo', 'Di', 'Mi', 'Do', 'Fr', 'Sa', 'So'];
const SPANS = [2, 4, 8, 12]; // Stunden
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
  start: null as number | null, // null: ab jetzt (−30 min) mitlaufen
  data: null as api.Timetable | null,
  drag: null as Drag | null,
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
    data: null,
    drag: null,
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
    if (!st.drag && !st.sym && !st.busy && !document.hidden) void load();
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
    st.data = await api.loadTimetable(st.id, st.route, st.start, st.span);
    st.route = st.data.axis.route;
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
      <div><b>Bildfahrplan${d ? ` – ${esc(d.schedule.name)}` : ''}</b>
        <span class="muted">${d ? `alle ${hoursMinutes(d.schedule.interval_min)}` : 'lädt …'}</span>
        ${st.edit !== st.id && d ? `<br><span class="tt-editing">Bearbeitet: <b>${esc(editName)}</b></span> <button data-tt-edit="${st.id}">zurück zu „${esc(d.schedule.name)}“</button> <button data-tt-open="${st.edit}">Bildfahrplan von „${esc(editName)}“</button>` : ''}
        ${ownConflicts ? `<span class="warn">⚠ ${ownConflicts} Taktfahrt${ownConflicts > 1 ? 'en' : ''} mit Konflikt – rot markiert</span>` : ''}</div>
      <label>Achse <select data-tt-route>${routes.map((n, i) => `<option value="${i}" ${i === st.route ? 'selected' : ''}>${esc(n)}</option>`).join('')}</select></label>
      <div class="tt-nav">
        <button data-tt-shift="-1">◀ 1 h</button>
        <button data-tt-now ${st.start === null ? 'disabled' : ''}>jetzt</button>
        <button data-tt-shift="1">1 h ▶</button>
        <select data-tt-span>${SPANS.map((h) => `<option value="${h}" ${h * 3600 === st.span ? 'selected' : ''}>${h} h</option>`).join('')}</select>
      </div>
      ${d ? plannerHTML() : ''}
      ${d?.symmetry ? symmetryHTML(d) : ''}
      <div class="tt-legend">
        <span><i class="own"></i>bearbeiteter Umlauf</span><span><i class="mine"></i>eigene</span><span><i class="other"></i>andere Spieler</span>
        <span><i class="res"></i>reserviert</span><span><i class="plan"></i>Vorschau</span>
        <span><i class="conflict"></i>Konflikt</span><span><i class="double"></i>zweigleisig</span><span><b>fett</b> = Kreuzungshalt</span>${d?.symmetry ? '<span><i class="sym"></i>Symmetrieachse</span>' : ''}
      </div>
      <button class="icon" data-tt-close title="Schließen (Esc)">✕</button>
    </div>
    ${st.msg ? `<div class="tt-msg warn">${esc(st.msg)}</div>` : ''}
    <div class="tt-body"></div>
    <div class="tt-foot muted">Linien: schräg = Fahrt, senkrecht = Aufenthalt im Bahnhof. Kreuzen sich zwei Linien
      zwischen zwei Stationen, begegnen sich die Züge auf der Strecke – das geht nur auf zweigleisigen (grün hinterlegten) Abschnitten.
      Rot: Hier streitet sich die Vorschau mit einer anderen Fahrt um Strecke oder Weiche – einer müsste warten.
      ○ an Kreuzungshalten des bearbeiteten Umlaufs ziehen = planmäßig länger warten, ◇ am Start = Startminute des
      Takts verschieben (ganze Minuten, gilt für jede Taktfahrt). Klick auf die Linie eines anderen eigenen Umlaufs = diesen bearbeiten.${
        d?.symmetry
          ? ` Gestrichelt: Symmetrieachsen – liegen Hin- und Rückfahrt spiegelbildlich dazu, passen Anschlüsse in beiden
      Richtungen; ziehen verschiebt die Symmetrieminute. Über den Stationen: Abweichung des Umlaufs von der Symmetrie.`
          : ''
      }</div>`;
  // Diagramm erst jetzt: seine Größe hängt davon ab, wie hoch der Kopf geworden ist
  if (d) root.querySelector('.tt-body')!.innerHTML = svgHTML(d);
}

function svgHTML(d: api.Timetable): string {
  const body = root!.querySelector('.tt-body') as HTMLElement | null;
  const W = Math.max(600, (body?.clientWidth || root!.clientWidth - 24) - 2);
  const H = Math.max(300, (body?.clientHeight || root!.clientHeight - 140) - 4);
  const stations = d.axis.stations;
  const d0 = stations[0]?.d ?? 0;
  const d1 = stations[stations.length - 1]?.d ?? 1;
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
    if (dbl)
      parts.push(
        `<rect class="tt-double" x="${x(i).toFixed(1)}" y="${M.top}" width="${(x(i + 1) - x(i)).toFixed(1)}" height="${H - M.top - M.bottom}"><title>zweigleisig – hier können sich Züge auf der Strecke begegnen</title></rect>`,
      );
  });
  // Stationen
  stations.forEach((s, i) => {
    const xx = x(i).toFixed(1);
    const weak = s.name.startsWith('Weichenbereich');
    const cls = s.pass ? ' pass' : weak ? ' weak' : '';
    parts.push(`<line class="tt-station${cls}" x1="${xx}" x2="${xx}" y1="${M.top}" y2="${H - M.bottom}"/>`);
    parts.push(
      `<text class="tt-sname${cls}" transform="translate(${xx},${M.top - 6}) rotate(-50)">${s.pass ? '<title>Kreuzungsstelle: zwei Bahnsteiggleise oder ein Überholgleis (dort mit Betriebshalt)</title>' : ''}${esc(weak ? s.name.replace('Weichenbereich bei ', 'Weichen ') : s.name)}</text>`,
    );
  });
  // Symmetrieachsen und Abweichung je Station
  if (d.symmetry && d.schedule.interval_min > 0) {
    const m = st.sym ? st.sym.m : d.symmetry.minute;
    const half = (d.schedule.interval_min * 60) / 2;
    const first = m * 60 + Math.ceil((d.from - m * 60) / half) * half;
    for (let t = first; t <= d.to; t += half) {
      const yy = y(t).toFixed(1);
      parts.push(`<g class="tt-sym${st.sym ? ' active' : ''}" data-sym="${t}">
        <line x1="${M.left}" x2="${W - M.right}" y1="${yy}" y2="${yy}"/>
        <line class="hit" x1="${M.left}" x2="${W - M.right}" y1="${yy}" y2="${yy}"/>
        <text x="${W - M.right - 4}" y="${yy}" dy="-4" text-anchor="end">Symmetrie :${String(m).padStart(2, '0')}</text>
        <title>Symmetrieachse :${String(m).padStart(2, '0')} – ziehen verschiebt die Symmetrieminute</title></g>`);
    }
    if (!st.sym && !st.drag)
      for (const [k, dev] of Object.entries(d.symmetry.deviations)) {
        const i = Number(k);
        if (!stations[i]) continue;
        const ok = Math.abs(dev) < 60;
        const mins = Math.round(Math.abs(dev) / 60);
        parts.push(
          `<text class="tt-dev${ok ? ' ok' : ''}" x="${x(i).toFixed(1)}" y="${M.top + 12}" text-anchor="middle">${ok ? '✓' : `${dev > 0 ? '+' : '−'}${mins}′`}<title>${esc(stations[i].name)}: ${ok ? 'symmetrisch' : `${mins} min ${dev > 0 ? 'zu spät' : 'zu früh'} gegenüber der Symmetrie (beide Richtungen)`}</title></text>`,
        );
      }
  }
  // jetzt
  if (d.now >= d.from && d.now <= d.to) {
    const yy = y(d.now).toFixed(1);
    parts.push(`<line class="tt-now" x1="${M.left}" x2="${W - M.right}" y1="${yy}" y2="${yy}"/>`);
  }
  // Fahrten: fremde zuerst, der eigene Umlauf obenauf
  const order = (t: api.TimetableTrain) => (editing(t) ? 2 : t.mine ? 1 : 0);
  const trains = [...d.trains].sort((a, b) => order(a) - order(b));
  const handles: string[] = [];
  const trainParts: string[] = [];
  const conflicts: string[] = [];
  for (const t of trains) {
    const cls = `tt-train ${editing(t) ? 'own' : t.mine ? 'mine' : 'other'} ${t.kind}`;
    const title = esc(
      `${t.label}${t.kind === 'plan' ? ' – Vorschau' : t.kind === 'res' ? ' – Takttrasse reserviert' : ''}`,
    );
    for (const seg of shifted(t)) {
      const pts: string[] = [];
      for (const v of seg) {
        pts.push(`${x(v.i).toFixed(1)},${y(v.a).toFixed(1)}`, `${x(v.i).toFixed(1)},${y(v.b).toFixed(1)}`);
        if (editing(t) && t.kind !== 'run' && v.h) {
          const dragging = st.drag && st.drag.r === v.h.r && st.drag.k === v.h.k;
          const s = dragging ? st.drag!.s : v.h.s;
          const start = v.h.r === 0 && v.h.k === 0;
          const [hx, hy] = [x(v.i).toFixed(1), y(v.b).toFixed(1)];
          const name = esc(d.axis.stations[v.i].name);
          handles.push(`<g class="tt-hold${dragging ? ' active' : ''}${start ? ' start' : ''}" data-hold="${t.sid}:${v.h.r}:${v.h.k}:${v.h.s}">
            ${
              start
                ? `<rect x="${Number(hx) - 4.5}" y="${Number(hy) - 4.5}" width="9" height="9" transform="rotate(45 ${hx} ${hy})"><title>${name}: Start des Takts zur Minute ${s / 60} – ziehen verschiebt alle Taktfahrten</title></rect>`
                : `<circle cx="${hx}" cy="${hy}" r="4.5"><title>${name}: ${s ? `${s / 60} min planmäßige Wartezeit` : 'ziehen für planmäßige Wartezeit'}</title></circle>`
            }
            ${start ? (dragging ? `<text x="${Number(hx) + 9}" y="${hy}" dy="4">:${String((((s / 60) % 60) + 60) % 60).padStart(2, '0')}</text>` : '') : s ? `<text x="${(x(v.i) + (x(v.i) > W - 60 ? -8 : 8)).toFixed(1)}" text-anchor="${x(v.i) > W - 60 ? 'end' : 'start'}" y="${y(v.b).toFixed(1)}" dy="4">+${s / 60}</text>` : ''}</g>`);
        }
      }
      trainParts.push(`<polyline class="${cls}" points="${pts.join(' ')}"><title>${title}</title></polyline>`);
      // Flügelzug: Zugteil am Anfang jedes Stücks der eigenen Vorschau
      if (t.part && editing(t) && seg.length > 1) {
        trainParts.push(
          `<text class="tt-part" x="${(x(seg[0].i) + 5).toFixed(1)}" y="${y(seg[0].b).toFixed(1)}" dy="-4">${esc(t.part)}</text>`,
        );
      }
      if (t.sid && !editing(t))
        trainParts.push(
          `<polyline class="tt-hit" data-sid="${t.sid}" points="${pts.join(' ')}"><title>${title} – klicken zum Bearbeiten</title></polyline>`,
        );
    }
    if (!st.drag) {
      for (const c of t.conflicts ?? []) {
        for (const seg of t.segs) {
          const pts = clip(seg, c.from, c.to, x).map(([px, tt]) => `${px.toFixed(1)},${y(tt).toFixed(1)}`);
          if (pts.length)
            conflicts.push(
              `<polyline class="tt-conflict" points="${pts.join(' ')}"><title>${esc(`Konflikt: ${t.label} – ${c.with}`)}</title></polyline>`,
            );
        }
      }
    }
  }
  const clipDef = `<clipPath id="tt-clip"><rect x="${M.left - 12}" y="${M.top}" width="${W - M.left - M.right + 24}" height="${H - M.top - M.bottom}"/></clipPath>`;
  return `<svg width="${W}" height="${H}" viewBox="0 0 ${W} ${H}" data-ppm="${pxPerMin}">${clipDef}${parts.join('')}<g clip-path="url(#tt-clip)">${trainParts.join('')}${conflicts.join('')}${handles.join('')}</g></svg>`;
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
          ? ` <button data-tt-add="${p.src}" ${p.affordable && !st.busy ? '' : 'disabled'} title="Gleichen Zug wie ${esc(p.name ?? '')} an seiner Basis kaufen${p.full ? ' (Basis voll: samt Stellplatz)' : ''} und dem Umlauf zuordnen">+ Zug${p.full ? ' + Stellplatz' : ''} (${eur(p.price)})</button>`
          : '';
      return `<span>${p.label ? `${esc(p.label)}: ` : ''}<b>${p.count}</b> ${p.count === 1 ? 'Zug' : 'Züge'}${add}</span>`;
    })
    .join(' · ');
  return `<div class="tt-planner">Züge im Umlauf: ${items}
      <button data-tt-editsched title="Umlauf-Formular öffnen (Zugläufe, Takt, Züge)">Umlauf bearbeiten</button></div>`;
}

/** Kopfzeile Symmetrieminute: Minute, eigene für den Umlauf, Ausrichten. */
function symmetryHTML(d: api.Timetable): string {
  const s = d.symmetry!;
  const devs = Object.values(s.deviations);
  const worst = devs.length ? Math.max(...devs.map(Math.abs)) : 0;
  const align =
    s.align_offset !== undefined && s.align_offset !== d.schedule.offset_min
      ? `<button data-tt-align="${s.align_offset}" title="Startminute so verschieben, dass der Umlauf im Mittel symmetrisch liegt">Symmetrisch ausrichten (Start :${String(s.align_offset % 60).padStart(2, '0')})</button>`
      : '';
  const state = !devs.length
    ? '<span class="muted">keine Station in beiden Richtungen</span>'
    : worst < 60
      ? '<span class="ok">✓ symmetrisch</span>'
      : `<span class="warn">bis ${Math.round(worst / 60)} min daneben</span>`;
  return `<div class="tt-symctl">
      <label title="Minute, zu der Hin- und Rückfahrten spiegelbildlich liegen (gilt für alle Umläufe ohne eigene)">Symmetrie :<input type="number" min="0" max="59" step="1" value="${s.minute}" data-tt-sym></label>
      <label title="Nur dieser Umlauf nutzt eine eigene Minute; sonst die des Netzes (:${String(s.network).padStart(2, '0')})"><input type="checkbox" data-tt-symown ${s.own ? 'checked' : ''}> eigene für diesen Umlauf</label>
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
    '[data-tt-close],[data-tt-shift],[data-tt-now],[data-tt-edit],[data-tt-open],[data-tt-align],[data-tt-add],[data-tt-editsched],[data-sid]',
  );
  if (!el) return;
  if (el.dataset.ttClose !== undefined) return closeTimetable();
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
    Object.assign(st, { id: Number(el.dataset.ttOpen), edit: Number(el.dataset.ttOpen), route: 0, msg: '' });
  }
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
  if (el.dataset.ttRoute !== undefined) st.route = Number(el.value);
  if (el.dataset.ttSpan !== undefined) st.span = Number(el.value) * 3600;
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
      : Math.min(3600, Math.max(0, dr.s0 + step));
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
      st.drag = null;
      render();
      return;
    }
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
