import * as api from './api';
import type { HaltFlow, PassengerFlow } from './api';
import { esc } from './format';
import { locale } from './i18n';

// Fahrgastfluss je Halt: Belastungsprofil eines Umlaufs (bzw. eines Zuglaufs ohne Umlauf) – wo der
// Zug voll wird, wo Fahrgäste zurückbleiben. Im Statistik-Fenster mit Auswahl des Umlaufs, im
// Umlauf-Fenster fest für diesen Umlauf. Daten laden nach, das Fenster zeichnet sich dann neu.

type Ctx = 'stats' | 'sched';

interface FlowState {
  target: string; // gewünscht („“ = der Server wählt den mit den meisten Fahrgästen)
  hours: string; // all | am | pm | 0…23
  data: PassengerFlow | null;
  key: string; // target|hours der geladenen Daten
  loadedAt: number;
  loading: boolean;
}

const state: Record<Ctx, FlowState> = {
  stats: { target: '', hours: 'all', data: null, key: '', loadedAt: 0, loading: false },
  sched: { target: '', hours: 'all', data: null, key: '', loadedAt: 0, loading: false },
};

let redraw: () => void = () => undefined;

/** Wie das Fenster neu gezeichnet wird, wenn Daten nachgeladen sind. */
export function setFlowRedraw(fn: () => void) {
  redraw = fn;
}

export function setFlowTarget(ctx: Ctx, target: string) {
  state[ctx].target = target;
  redraw();
}

export function setFlowHours(ctx: Ctx, hours: string) {
  state[ctx].hours = hours;
  redraw();
}

function ensure(ctx: Ctx) {
  const s = state[ctx];
  const key = `${s.target}|${s.hours}`;
  if (s.loading || (s.key === key && Date.now() - s.loadedAt < 60000)) return;
  s.loading = true;
  const { target, hours } = s;
  void api
    .loadPassengerFlow(target, hours)
    .then((d) => {
      const t = target || d.target; // leer: vom Server gewählt – dabei bleiben
      if (s.target && s.target !== t) return; // inzwischen anderer Umlauf gewählt
      if (!s.target) s.target = t;
      s.data = d;
      s.key = `${t}|${hours}`;
    })
    .catch(() => {
      s.key = key; // nicht sofort erneut versuchen
    })
    .finally(() => {
      s.loadedAt = Date.now();
      s.loading = false;
      redraw();
    });
}

const HOUR_OPTIONS: [string, string][] = [
  ['all', 'ganzer Tag'],
  ['am', 'Berufsverkehr früh (6–9 Uhr)'],
  ['pm', 'Berufsverkehr nachmittags (15–19 Uhr)'],
  ...Array.from({ length: 24 }, (_, h): [string, string] => [String(h), `${h}–${h + 1} Uhr`]),
];

/** Mittel je Fahrt, bei kleinen Zahlen mit einer Nachkommastelle. */
function avg(v: number, runs: number): string {
  if (!runs) return '–';
  const x = v / runs;
  if (x < 0.05) return '0';
  return x.toLocaleString(locale(), { maximumFractionDigits: x < 10 ? 1 : 0 });
}

/** Besetzung nach dem Halt als Balken: Anteil an allen Plätzen, Strich bei den Sitzplätzen. */
function loadBar(h: HaltFlow, last: boolean): string {
  if (last) return '<span class="muted">Endhalt</span>';
  if (!h.runs || h.capacity <= 0) return '–';
  const load = h.load / h.runs;
  const cap = h.capacity / h.runs;
  const seats = h.seats / h.runs;
  const share = Math.min(1, load / cap);
  const cls = share >= 0.95 ? 'full' : load > seats ? 'standing' : '';
  const tip = `Ø ${Math.round(load)} Fahrgäste nach dem Halt · ${Math.round(seats)} Sitz- und ${Math.round(cap - seats)} Stehplätze`;
  return `<div class="flow-bar ${cls}" title="${esc(tip)}"><i style="width:${(share * 100).toFixed(1)}%"></i>
      <b style="left:${((seats / cap) * 100).toFixed(1)}%"></b></div>
    <span class="flow-load">${Math.round(load)} / ${Math.round(cap)}</span>`;
}

function routeHTML(r: PassengerFlow['routes'][number]): string {
  // Durchfahrende (bleiben am Anfang bzw. Ende des Zuglaufs im Zug): eigene Spalte, nur wenn es welche gibt
  const through = r.halts.some((h) => h.runs && (h.through ?? 0) / h.runs >= 0.05);
  const rows = r.halts
    .map((h, i) => {
      const last = i === r.halts.length - 1;
      const th = through ? `<td title="bleiben im Zug (Weiterfahrt im Umlauf bzw. Flügelzug)">${h.through ? avg(h.through, h.runs) : ''}</td>` : '';
      return `<tr><td>${esc(h.name || '–')}</td><td>${avg(h.boarded, h.runs)}</td><td>${avg(h.alighted, h.runs)}</td>${th}
        <td${h.left_behind / Math.max(1, h.runs) >= 0.5 ? ' class="flag"' : ''}>${avg(h.left_behind, h.runs)}</td>
        <td class="flow-cell">${loadBar(h, last)}</td></tr>`;
    })
    .join('');
  return `<h3>${esc(r.name || `Zuglauf ${r.route_id}`)} <span class="muted">· ${r.runs} Fahrt${r.runs === 1 ? '' : 'en'}</span></h3>
    <div class="stat-table-wrap"><table class="stat-table flow-table">
      <thead><tr><th>Halt</th><th>ein</th><th>aus</th>${through ? '<th>durch</th>' : ''}<th>zurück</th><th>Besetzung danach</th></tr></thead>
      <tbody>${rows}</tbody></table></div>`;
}

/** Fahrgastfluss: im Statistik-Fenster (alle Umläufe zur Auswahl) bzw. für einen Umlauf (target „s:ID“). */
export function flowHTML(ctx: Ctx, fixedTarget?: string): string {
  const s = state[ctx];
  if (fixedTarget !== undefined && s.target !== fixedTarget) {
    s.target = fixedTarget;
    s.data = null;
  }
  ensure(ctx);
  const d = s.data;
  const hours = `<select data-flow-hours="${ctx}" aria-label="Tageszeit">${HOUR_OPTIONS.map(
    ([v, label]) => `<option value="${v}" ${v === s.hours ? 'selected' : ''}>${label}</option>`,
  ).join('')}</select>`;
  const targets =
    ctx === 'stats' && d && d.targets.length > 1
      ? `<select data-flow-target="${ctx}" aria-label="Umlauf">${d.targets
          .map((t) => `<option value="${esc(t.key)}" ${t.key === d.target ? 'selected' : ''}>${esc(t.name)}</option>`)
          .join('')}</select>`
      : '';
  const head = `<div class="row flow-controls">${targets}${hours}</div>`;
  if (!d) return `${head}<p class="muted">Lade Fahrgastfluss …</p>`;
  if (ctx === 'stats' && !d.targets.length) return `<p class="muted">Noch keine Fahrten mit Fahrgästen in den letzten ${d.keep_days} Spieltagen.</p>`;
  const body = d.routes.length
    ? d.routes.map(routeHTML).join('')
    : `<p class="muted">Keine Fahrten ${s.hours === 'all' ? `in den letzten ${d.keep_days} Spieltagen` : 'zu dieser Tageszeit'}.</p>`;
  return `${head}${body}
    <p class="muted">Mittel je Fahrt über die letzten ${d.keep_days} Spieltage${s.hours === 'all' ? '' : ' zur gewählten Tageszeit'}.
      Balken: Besetzung bis zum nächsten Halt, Strich = Sitzplätze; orange = es wird gestanden, rot = voll.
      „zurück“: Wartende, die nicht mehr hineinpassten. „durch“: bleiben am Anfang bzw. Ende des Zuglaufs
      im Zug sitzen – derselbe Zug fährt im Umlauf gleich weiter (beim Flügelzug im passenden Zugteil).</p>`;
}
