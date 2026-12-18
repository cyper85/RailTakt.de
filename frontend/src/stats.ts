import type { SatisfactionInfo, StatHint, StatPoint, StatRoute, StationSat, StatStation, Statistics } from './api';
import { dialogHead, esc, eur, eurShort, num, numShort, pct, WEEKDAYS } from './format';
import { locale, t } from './i18n';
import { flowHTML } from './passenger-flow';

// Statistikseite: Verlauf (Fahrgäste, Güterwagen, Einnahmen/Ausgaben), Zugläufe, Stationen und
// Engpass-Hinweise. Diagramme als schlichte SVGs; Farben aus der Referenzpalette (dataviz):
// Blau = Fahrgäste/Einnahmen, Rot = Ausgaben (Diverging-Paar), Orange = Güterwagen.

const BLUE = '#257de0';
const RED = '#ec4647';
const ORANGE = '#f47230';

const mins = (s: number) => (s < 60 ? `${Math.round(s)} s` : `${Math.round(s / 60)} min`);

/** Beschriftung eines Zeitabschnitts: „Mo 14 Uhr“ bzw. „Mo (Tag 3)“. */
function bucketLabel(st: Statistics, b: number, short = false): string {
  if (st.bucket === 1) {
    const day = Math.floor(b / 24);
    const h = ((b % 24) + 24) % 24;
    return short ? `${h}` : `${WEEKDAYS[((day % 7) + 7) % 7]} ${t('fmt.hourRange', { from: h, to: h + 1 })}`;
  }
  return short ? WEEKDAYS[((b % 7) + 7) % 7] : t('fmt.gameDay', { weekday: WEEKDAYS[((b % 7) + 7) % 7], day: b });
}

const income = (p: StatPoint) => p.fares + p.freight + p.sales;
const expense = (p: StatPoint) => p.fees - p.repair - p.invest; // Werkstatt/Investitionen sind negativ gebucht

/** Summen über den ganzen Zeitraum. */
function totals(st: Statistics) {
  const s = st.series.reduce(
    (a, p) => ({
      boarded: a.boarded + p.boarded,
      wagons: a.wagons + p.wagons,
      income: a.income + p.fares + p.freight,
      expense: a.expense + p.fees - p.repair, // Betrieb: Trassen und Werkstatt
      invest: a.invest - p.invest - p.sales, // Käufe abzüglich Verkäufe
      pkm: a.pkm + p.pkm,
      ckm: a.ckm + p.ckm,
      runs: a.runs + p.runs,
      delay: a.delay + p.delay_s,
      breakdowns: a.breakdowns + p.breakdowns,
      left: a.left + p.left_behind,
    }),
    { boarded: 0, wagons: 0, income: 0, expense: 0, invest: 0, pkm: 0, ckm: 0, runs: 0, delay: 0, breakdowns: 0, left: 0 },
  );
  return s;
}

// ── Diagramme ────────────────────────────────────────────────────────────────

const W = 660;
const H = 140;
const PAD_L = 52;
const PAD_B = 18;

/** Säulen einer Größe je Zeitabschnitt (eine Reihe: keine Legende, der Titel benennt sie). */
function barChart(st: Statistics, values: number[], color: string, fmt: (v: number) => string, unit: string): string {
  const max = Math.max(1, ...values);
  const n = values.length;
  const slot = (W - PAD_L) / n;
  const bw = Math.max(2, slot - 2); // 2 px Abstand zwischen Säulen
  const ph = H - PAD_B - 6;
  const bars = values
    .map((v, i) => {
      const h = (v / max) * ph;
      const x = PAD_L + i * slot + 1;
      const y = H - PAD_B - h;
      const tip = `${bucketLabel(st, st.series[i].bucket)}: ${fmt(v)} ${unit}`;
      return `<g><title>${esc(tip)}</title><rect x="${x}" y="6" width="${slot}" height="${ph}" fill="transparent"/>
        ${v > 0 ? `<rect x="${x}" y="${y}" width="${bw}" height="${Math.max(1, h)}" rx="${Math.min(4, bw / 2)}" fill="${color}"/>` : ''}</g>`;
    })
    .join('');
  return svgFrame(st, bars, numShort(max), '0');
}

/** Einnahmen nach oben (blau), Ausgaben nach unten (rot) – je Zeitabschnitt. */
function financeChart(st: Statistics): string {
  const inc = st.series.map(income);
  const exp = st.series.map(expense);
  const max = Math.max(1, ...inc, ...exp);
  const n = st.series.length;
  const slot = (W - PAD_L) / n;
  const bw = Math.max(2, slot - 2);
  const mid = (H - PAD_B) / 2 + 3;
  const half = mid - 6;
  const bars = st.series
    .map((p, i) => {
      const x = PAD_L + i * slot + 1;
      const hi = (inc[i] / max) * half;
      const he = (exp[i] / max) * half;
      const sales = p.sales ? t('stats.tipSales', { n: eur(p.sales) }) : '';
      const tip = [
        bucketLabel(st, p.bucket),
        t('stats.tipIncome', { total: eur(inc[i]), fares: eur(p.fares), freight: eur(p.freight), sales }),
        t('stats.tipExpense', { total: eur(exp[i]), fees: eur(p.fees), repair: eur(-p.repair), invest: eur(-p.invest) }),
        t('stats.tipBalance', { n: eur(inc[i] - exp[i]) }),
      ].join('\n');
      return `<g><title>${esc(tip)}</title><rect x="${x}" y="6" width="${slot}" height="${H - PAD_B - 6}" fill="transparent"/>
        ${hi > 0.5 ? `<rect x="${x}" y="${mid - hi}" width="${bw}" height="${hi}" rx="${Math.min(4, bw / 2)}" fill="${BLUE}"/>` : ''}
        ${he > 0.5 ? `<rect x="${x}" y="${mid}" width="${bw}" height="${he}" rx="${Math.min(4, bw / 2)}" fill="${RED}"/>` : ''}</g>`;
    })
    .join('');
  const zero = `<line x1="${PAD_L}" x2="${W}" y1="${mid}" y2="${mid}" stroke="var(--border)" stroke-width="1"/>`;
  return svgFrame(st, zero + bars, `+${eurShort(max)}`, `−${eurShort(max)}`, true);
}

/** Rahmen: Achsenbeschriftung (oben/unten), Zeitachse; Raster zurückhaltend. */
function svgFrame(st: Statistics, body: string, top: string, bottom: string, centered = false): string {
  const n = st.series.length;
  const slot = (W - PAD_L) / n;
  const every = st.bucket === 1 ? 6 : 5;
  const ticks = st.series
    .map((p, i) =>
      i % every === 0
        ? `<text x="${PAD_L + i * slot + slot / 2}" y="${H - 4}" text-anchor="middle">${esc(bucketLabel(st, p.bucket, true))}</text>`
        : '',
    )
    .join('');
  return `<svg class="stat-chart" viewBox="0 0 ${W} ${H}" preserveAspectRatio="none" role="img">
    <line x1="${PAD_L}" x2="${W}" y1="6" y2="6" stroke="var(--border)" stroke-dasharray="2 3"/>
    ${centered ? '' : `<line x1="${PAD_L}" x2="${W}" y1="${H - PAD_B}" y2="${H - PAD_B}" stroke="var(--border)"/>`}
    <text x="${PAD_L - 4}" y="12" text-anchor="end">${esc(top)}</text>
    <text x="${PAD_L - 4}" y="${H - PAD_B}" text-anchor="end">${esc(bottom)}</text>
    ${body}${ticks}</svg>`;
}

/** Tagesprofil: Fahrgäste je Tagesstunde (Mittel je Tag), darauf die Zurückgelassenen, darunter der
 *  Anteil Stehender – wann es voll ist. */
function dayChart(st: Statistics): string {
  const days = Math.max(st.day_span, 1 / 24);
  const boarded = st.day.map((h) => h.boarded / days);
  const left = st.day.map((h) => h.left_behind / days);
  const max = Math.max(1, ...boarded.map((b, i) => b + left[i]));
  const slot = (W - PAD_L) / 24;
  const bw = Math.max(2, slot - 3);
  const ph = H - PAD_B - 6;
  const bars = st.day
    .map((h, i) => {
      const x = PAD_L + i * slot + 1;
      const hb = (boarded[i] / max) * ph;
      const hl = (left[i] / max) * ph;
      const base = H - PAD_B;
      const crowd = h.pkm > 0 ? h.crowd_pkm / h.pkm : 0;
      const tip = [
        t('stats.dayTipHead', { range: t('fmt.hourRange', { from: h.hour, to: h.hour + 1 }) }),
        t('stats.dayTipPax', { boarded: num(boarded[i]), left: num(left[i]) }),
        t('stats.standingShare', { p: pct(crowd) }),
      ].join('\n');
      return `<g><title>${esc(tip)}</title><rect x="${x}" y="6" width="${slot}" height="${ph}" fill="transparent"/>
        ${hb > 0.5 ? `<rect x="${x}" y="${base - hb}" width="${bw}" height="${hb}" fill="${BLUE}"/>` : ''}
        ${hl > 0.5 ? `<rect x="${x}" y="${base - hb - hl}" width="${bw}" height="${hl}" fill="${RED}"/>` : ''}</g>`;
    })
    .join('');
  const ticks = st.day
    .map((h, i) => (i % 3 === 0 ? `<text x="${PAD_L + i * slot + slot / 2}" y="${H - 4}" text-anchor="middle">${h.hour}</text>` : ''))
    .join('');
  const chart = `<svg class="stat-chart" viewBox="0 0 ${W} ${H}" preserveAspectRatio="none" role="img">
    <line x1="${PAD_L}" x2="${W}" y1="6" y2="6" stroke="var(--border)" stroke-dasharray="2 3"/>
    <line x1="${PAD_L}" x2="${W}" y1="${H - PAD_B}" y2="${H - PAD_B}" stroke="var(--border)"/>
    <text x="${PAD_L - 4}" y="12" text-anchor="end">${esc(numShort(max))}</text>
    <text x="${PAD_L - 4}" y="${H - PAD_B}" text-anchor="end">0</text>${bars}${ticks}</svg>`;
  // Stehende: schmale Leiste, Höhe = Anteil (100 % oben)
  const SH = 46;
  const crowdBars = st.day
    .map((h, i) => {
      const c = h.pkm > 0 ? h.crowd_pkm / h.pkm : 0;
      const hh = c * (SH - 14);
      const x = PAD_L + i * slot + 1;
      return `<g><title>${esc(`${t('fmt.hourRange', { from: h.hour, to: h.hour + 1 })}: ${t('stats.standingShare', { p: pct(c) })}`)}</title>
        <rect x="${x}" y="2" width="${slot}" height="${SH - 14}" fill="transparent"/>
        ${hh > 0.5 ? `<rect x="${x}" y="${SH - 12 - hh}" width="${bw}" height="${hh}" fill="${ORANGE}"/>` : ''}</g>`;
    })
    .join('');
  const crowd = `<svg class="stat-chart stat-chart-small" viewBox="0 0 ${W} ${SH}" preserveAspectRatio="none" role="img">
    <line x1="${PAD_L}" x2="${W}" y1="${SH - 12}" y2="${SH - 12}" stroke="var(--border)"/>
    <text x="${PAD_L - 4}" y="10" text-anchor="end">${pct(1)}</text>
    <text x="${PAD_L - 4}" y="${SH - 12}" text-anchor="end">0</text>${crowdBars}</svg>`;
  return `<div class="legend"><span><i style="background:${BLUE}"></i>${t('stats.legendPax')}</span><span><i style="background:${RED}"></i>${t('stats.legendLeft')}</span><span><i style="background:${ORANGE}"></i>${t('stats.legendStanding')}</span></div>
    ${chart}${crowd}`;
}

// ── Seitenteile ──────────────────────────────────────────────────────────────

const HINT_ICON: Record<StatHint['level'], string> = { bad: '⛔', warn: '⚠', info: 'ℹ' };
const HINT_LABEL: Record<StatHint['level'], string> = { bad: t('stats.hintBad'), warn: t('stats.hintWarn'), info: t('stats.hintInfo') };

export function hintsHTML(st: Statistics): string {
  if (!st.hints.length) return `<p class="muted">${t('stats.noBottlenecks')}</p>`;
  return `<ul class="stat-hints">${st.hints
    .map(
      (h) => `<li class="hint-${h.level}"><span class="hint-icon" title="${HINT_LABEL[h.level]}">${HINT_ICON[h.level]}</span>
        <span><b>${HINT_LABEL[h.level]}:</b> ${esc(h.text)}</span></li>`,
    )
    .join('')}</ul>`;
}

/** Stufe einer Zufriedenheit für Farbe und Text (Status: nie ohne Text). */
export function satLevel(score: number): { cls: string; label: string } {
  if (score >= 75) return { cls: 'sat-good', label: t('stats.satGood') };
  if (score >= 50) return { cls: 'sat-ok', label: t('stats.satOk') };
  if (score >= 25) return { cls: 'sat-warn', label: t('stats.satWarn') };
  return { cls: 'sat-bad', label: t('stats.satBad') };
}

const factorText = (f: number) => `×${f.toLocaleString(locale(), { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;

/** Kundenzufriedenheit: Wert, Wirkung auf die Nachfrage, Teile als Balken. */
function satisfactionHTML(s: SatisfactionInfo): string {
  const lvl = satLevel(s.score);
  const head = `<div class="sat-head ${lvl.cls}"><span class="sat-score">${Math.round(s.score)}</span>
      <span><b>${t('stats.satHead', { level: lvl.label })}</b><br><span class="muted">${t('stats.satSub', { f: factorText(s.factor) })}</span></span></div>`;
  if (s.no_data) return `${head}<p class="muted">${t('stats.satNoData')}</p>`;
  const parts = s.parts
    .map(
      (p) => `<div class="sat-part" title="${esc(p.detail)} – ${t('stats.weight', { n: p.weight })}">
        <span>${esc(p.label)}</span><span class="sat-bar"><i class="${satLevel(p.score).cls}" style="width:${Math.max(2, p.score)}%"></i></span>
        <b>${Math.round(p.score)}</b><span class="muted">${esc(p.detail)}</span></div>`,
    )
    .join('');
  const bonus = s.bonus
    ? `<p class="sat-bonus">✚ <b>${t('stats.reputation', { label: esc(s.bonus.label), points: `+${s.bonus.points.toLocaleString(locale())}` })}</b>
        <span class="muted">· ${esc(s.bonus.detail)}</span></p>`
    : '';
  const malus = s.malus
    ? `<p class="sat-malus">− <b>${t('stats.reputation', { label: esc(s.malus.label), points: s.malus.points.toLocaleString(locale()) })}</b>
        <span class="muted">· ${esc(s.malus.detail)}</span></p>`
    : '';
  return `${head}<div class="sat-parts">${parts}</div>${bonus}${malus}`;
}

function satStationList(list: StationSat[]): string {
  if (!list.length) return `<p class="muted">${t('stats.tooFewPax')}</p>`;
  return `<ol class="stat-stations">${list
    .map((s) => {
      const lvl = satLevel(s.score);
      return `<li><span>${esc(s.name)}</span><b class="${lvl.cls}-text">${Math.round(s.score)}</b><span class="muted">${s.score >= 99.5 ? t('stats.allGood') : `${esc(s.worst.label)}: ${esc(s.worst.detail)}`}</span></li>`;
    })
    .join('')}</ol>`;
}

/** Kennzahlen und Hinweise im Panel (schmal). */
export function statsPanelHTML(st: Statistics | null, range: 'hours' | 'days'): string {
  const toggle = `<div class="row stat-range">
      <button data-stats-range="hours" class="${range === 'hours' ? 'active' : ''}">${t('infra.range48h')}</button>
      <button data-stats-range="days" class="${range === 'days' ? 'active' : ''}">${t('infra.range30d')}</button>
    </div>`;
  if (!st) return `${toggle}<p class="muted">${t('stats.loading')}</p>`;
  const tot = totals(st);
  const tiles = [
    [t('stats.tilePax'), num(tot.boarded)],
    [t('stats.tileResult'), eur(tot.income - tot.expense)],
    [t('stats.tileInvest'), eur(tot.invest)],
    [t('stats.tileRuns'), num(tot.runs)],
    [t('stats.tileLoad'), tot.ckm > 0 ? pct(tot.pkm / tot.ckm) : '–'],
    [t('stats.tileLeft'), num(tot.left)],
    [t('stats.tileWait'), tot.runs ? mins(tot.delay / tot.runs) : '–'],
    [t('stats.tileBreakdowns'), num(tot.breakdowns)],
  ]
    .map(([k, v]) => `<div class="stat-tile"><div class="muted">${k}</div><b>${v}</b></div>`)
    .join('');
  return `${toggle}${satisfactionHTML(st.satisfaction)}<div class="stat-tiles">${tiles}</div>
    <h2>${t('stats.bottlenecksHeading')}</h2>${hintsHTML(st)}
    <p class="muted">${t('stats.panelNote')}</p>`;
}

function routesTable(routes: StatRoute[], span: string): string {
  if (!routes.length) return `<p class="muted">${t('stats.noRuns', { span })}</p>`;
  const rows = routes
    .map((r) => {
      const name = `${esc(r.route_name)}${r.schedule && r.schedule !== r.route_name ? `<br><span class="muted">⟳ ${esc(r.schedule)}</span>` : ''}`;
      const flag = (bad: boolean) => (bad ? ' class="flag"' : '');
      return `<tr><td>${name}</td><td>${num(r.runs)}</td><td>${num(r.boarded)}</td>
        <td${flag(r.load < 0.12 && r.runs >= 4)}>${pct(r.load)}</td>
        <td${flag(r.peak >= 0.95)} title="${esc(r.peak_at)}">${pct(r.peak)}${r.peak_at ? `<br><span class="muted">${esc(r.peak_at)}</span>` : ''}</td>
        <td${flag(r.crowd > 0.3)}>${pct(r.crowd)}</td>
        <td${flag(r.left_behind > 0)}>${num(r.left_behind)}</td>
        <td${flag(r.result < 0)}>${eur(r.result)}</td>
        <td${flag(r.delay_per_run > 300)}>${mins(r.delay_per_run)}</td>
        <td${flag(r.breakdowns >= 2)}>${num(r.breakdowns)}</td></tr>`;
    })
    .join('');
  return `<div class="stat-table-wrap"><table class="stat-table">
    <thead><tr><th>${t('stats.colRoute')}</th><th>${t('stats.colRuns')}</th><th>${t('stats.colPax')}</th><th>${t('stats.colLoad')}</th><th>${t('stats.colPeak')}</th><th>${t('stats.colStanding')}</th>
      <th>${t('stats.colLeft')}</th><th>${t('stats.colResult')}</th><th>${t('stats.colWait')}</th><th>${t('stats.colBreakdowns')}</th></tr></thead>
    <tbody>${rows}</tbody></table></div>
    <p class="muted">${t('stats.tableNote')}</p>`;
}

function stationList(list: StatStation[], kind: 'top' | 'bottom'): string {
  if (!list.length) return `<p class="muted">${kind === 'top' ? t('stats.noHalts') : t('stats.nobodyLeft')}</p>`;
  return `<ol class="stat-stations">${list
    .map((s) =>
      kind === 'top'
        ? `<li><span>${esc(s.name)}</span><b>${num(s.boarded)}</b><span class="muted">${t('stats.stationTop', { off: num(s.alighted), halts: s.halts })}</span></li>`
        : `<li><span>${esc(s.name)}</span><b>${num(s.left_behind)}</b><span class="muted">${t('stats.stationBottom', { p: pct(s.left_share) })}</span></li>`,
    )
    .join('')}</ol>`;
}

/** Fenster: Verlauf, Zugläufe, Stationen. */
export function statsDialogHTML(st: Statistics): string {
  const span = st.range === 'hours' ? t('stats.span24h') : t('stats.span7d');
  const per = st.range === 'hours' ? t('stats.perHour') : t('stats.perDay');
  const wagons = st.series.some((p) => p.wagons > 0);
  return `${dialogHead(t('stats.heading'), t(st.range === 'hours' ? 'stats.sub48h' : 'stats.sub30d', { span }))}
    <div class="stats">
      <h2>${t('stats.paxPer', { per })}</h2>
      ${barChart(st, st.series.map((p) => p.boarded), BLUE, num, t('stats.unitPax'))}
      ${wagons ? `<h2>${t('stats.wagonsPer', { per })}</h2>${barChart(st, st.series.map((p) => p.wagons), ORANGE, num, t('stats.unitWagons'))}` : ''}
      <h2>${t('stats.financePer', { per })}</h2>
      <div class="legend"><span><i style="background:${BLUE}"></i>${t('stats.legendIncome')}</span><span><i style="background:${RED}"></i>${t('stats.legendExpense')}</span></div>
      ${financeChart(st)}
      <h2>${t('stats.dayHeading')} <span class="muted">${t('stats.daySub')}</span></h2>
      ${dayChart(st)}
      <h2>${t('stats.routesHeading')}</h2>
      ${routesTable(st.routes, span)}
      <h2>${t('stats.flowHeading')}</h2>
      ${flowHTML('stats')}
      <div class="stat-cols">
        <div><h2>${t('stats.topPax')}</h2>${stationList(st.top_stations, 'top')}</div>
        <div><h2>${t('stats.bottomLeft')}</h2>${stationList(st.bottom_stations, 'bottom')}</div>
      </div>
      <div class="stat-cols">
        <div><h2>${t('stats.topSat')}</h2>${satStationList(st.sat_top)}</div>
        <div><h2>${t('stats.bottomSat')}</h2>${satStationList(st.sat_bottom)}</div>
      </div>
      <p class="muted">${t('stats.satNote')}</p>
    </div>`;
}
