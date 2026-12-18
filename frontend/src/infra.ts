import type { InfraInfo, News } from './api';
import { esc, eur, eurShort, WEEKDAYS } from './format';
import { locale, t } from './i18n';

// Infrastrukturkasse (Reiter Finanzen) und Nachrichtenfenster.
// Farben wie in der Statistik: Blau = Einnahmen der Kasse, Rot = Ausgaben (Diverging-Paar).

const BLUE = '#257de0';
const RED = '#ec4647';

const fx = (f: number) => `×${f.toLocaleString(locale(), { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;

/** Kassenbewegungen: Einnahmen nach oben, Ausgaben nach unten. */
function infraChart(inf: InfraInfo): string {
  const W = 300;
  const H = 110;
  const L = 44;
  const byB = new Map(inf.series.map((p) => [p.bucket, p]));
  const pts = [];
  for (let b = inf.first; b <= inf.now; b++) pts.push({ b, p: byB.get(b) });
  const inc = pts.map((x) => (x.p ? x.p.fees + Math.max(0, x.p.other) : 0));
  const out = pts.map((x) => (x.p ? -(x.p.wear + x.p.track + x.p.stations + x.p.state + Math.min(0, x.p.other)) : 0));
  const max = Math.max(1, ...inc, ...out);
  const slot = (W - L) / pts.length;
  const bw = Math.max(1, slot - 1);
  const mid = H / 2;
  const half = mid - 8;
  const label = (b: number) =>
    inf.bucket === 1
      ? `${WEEKDAYS[Math.floor(b / 24) % 7]} ${t('fmt.hourRange', { from: b % 24, to: (b % 24) + 1 })}`
      : t('fmt.gameDay', { weekday: WEEKDAYS[b % 7], day: b });
  const bars = pts
    .map((x, i) => {
      const p = x.p;
      const hi = (inc[i] / max) * half;
      const ho = (out[i] / max) * half;
      const tip = p
        ? `${label(x.b)}\n${t('infra.tipFees', { fees: eur(p.fees), own: eur(p.own) })}\n${t('infra.tipUpkeep', { total: eur(-(p.wear + p.track + p.stations)), wear: eur(-p.wear), track: eur(-p.track), stations: eur(-p.stations) })}${p.state ? `\n${t('infra.tipState', { n: eur(-p.state) })}` : ''}`
        : label(x.b);
      const xx = L + i * slot;
      return `<g><title>${esc(tip)}</title><rect x="${xx}" y="4" width="${slot}" height="${H - 8}" fill="transparent"/>
        ${hi > 0.5 ? `<rect x="${xx}" y="${mid - hi}" width="${bw}" height="${hi}" rx="${Math.min(3, bw / 2)}" fill="${BLUE}"/>` : ''}
        ${ho > 0.5 ? `<rect x="${xx}" y="${mid}" width="${bw}" height="${ho}" rx="${Math.min(3, bw / 2)}" fill="${RED}"/>` : ''}</g>`;
    })
    .join('');
  return `<svg class="stat-chart infra-chart" viewBox="0 0 ${W} ${H}" preserveAspectRatio="none" role="img">
    <line x1="${L}" x2="${W}" y1="${mid}" y2="${mid}" stroke="var(--border)"/>
    <text x="${L - 4}" y="12" text-anchor="end">+${esc(eurShort(max))}</text>
    <text x="${L - 4}" y="${H - 4}" text-anchor="end">−${esc(eurShort(max))}</text>${bars}</svg>`;
}

/** Abschnitt „Infrastrukturkasse“ im Reiter Finanzen. */
export function infraHTML(inf: InfraInfo | null, range: 'hours' | 'days'): string {
  if (!inf) return `<h2>${t('infra.heading')}</h2><p class="muted">${t('common.loading')}</p>`;
  const f = inf.factors;
  const sum = (k: 'fees' | 'own') => inf.series.reduce((s, p) => s + p[k], 0);
  const upkeep = inf.series.reduce((s, p) => s - (p.wear + p.track + p.stations), 0);
  const reserve = inf.warming
    ? t('infra.warming')
    : inf.upkeep_day > 0
      ? inf.reserve_days < 0
        ? `<span class="error">${t('infra.negative')}</span>`
        : t('infra.reserveDays', { n: Math.floor(inf.reserve_days) })
      : '';
  const event = f.event !== 1 ? t('infra.event', { f: fx(f.event) }) : '';
  return `<h2>${t('infra.feesHeading')}</h2>
    <div class="fee-factor"><b>${fx(f.total)}</b> <span class="muted">${t('infra.factorLine', { level: fx(f.level), size: fx(f.size) })}${event}</span></div>
    <p class="muted">${t('infra.sizeLine', { assets: eur(f.assets), week: eur(f.week) })}</p>
    ${inf.price_factor !== 1 ? `<p class="warn">${t('infra.priceEvent', { f: fx(inf.price_factor) })}</p>` : ''}
    <h2>${t('infra.fundHeading')}</h2>
    <div class="stat-tiles">
      <div class="stat-tile"><div class="muted">${t('infra.balance')}</div><b class="${inf.balance < 0 ? 'error' : ''}">${eur(inf.balance)}</b></div>
      <div class="stat-tile"><div class="muted">${t('infra.upkeepDay')}</div><b>${eur(inf.upkeep_day)}</b></div>
    </div>
    <p class="muted">${reserve ? `${reserve}. ` : ''}${t('infra.explain')}</p>
    <div class="row stat-range">
      <button data-infra-range="hours" class="${range === 'hours' ? 'active' : ''}">${t('infra.range48h')}</button>
      <button data-infra-range="days" class="${range === 'days' ? 'active' : ''}">${t('infra.range30d')}</button>
    </div>
    <div class="legend"><span><i style="background:${BLUE}"></i>${t('infra.legendFees')}</span><span><i style="background:${RED}"></i>${t('infra.legendUpkeep')}</span></div>
    ${infraChart(inf)}
    <p class="muted">${t('infra.periodSum', { fees: eur(sum('fees')), own: eur(sum('own')), upkeep: eur(upkeep) })}</p>`;
}

// ── Nachrichten ──────────────────────────────────────────────────────────────

const NEWS_ICON: Record<News['kind'], string> = { event: '🎟', fee: '💶', state: '🏛', unlock: '🔓', size: '📈', random: '📰', charter: '🚂', suspended: '⏸' };

function newsTime(n: News): string {
  const day = Math.floor(n.game_time / 86400);
  const sec = n.game_time - day * 86400;
  return `${WEEKDAYS[((day % 7) + 7) % 7]} ${String(Math.floor(sec / 3600)).padStart(2, '0')}:${String(Math.floor((sec % 3600) / 60)).padStart(2, '0')}`;
}

/** Nachrichtenfenster: eingeklappt nur die Kopfzeile mit Zahl der neuen Meldungen. */
export function newsHTML(list: News[], open: boolean, seen: number): string {
  const unread = list.filter((n) => n.id > seen).length;
  const head = `<button class="news-head" data-news-toggle title="${open ? t('news.collapse') : t('news.expand')}">📰 ${t('news.heading')}${unread ? ` <span class="news-new">${t('news.unread', { n: unread })}</span>` : ''}<span class="news-caret">${open ? '▾' : '▴'}</span></button>`;
  if (!open) return head;
  const items = list.length
    ? list
        .map(
          (n) => `<li class="${n.id > seen ? 'unread' : ''} ${n.lon !== undefined ? 'has-loc' : ''}" ${n.lon !== undefined ? `data-news-go="${n.lon},${n.lat}"` : ''}>
            <span class="news-icon">${NEWS_ICON[n.kind] ?? '📰'}</span>
            <span><span class="muted">${newsTime(n)}</span> <b>${esc(n.title)}</b><br><span class="news-body">${esc(n.body ?? "")}</span></span></li>`,
        )
        .join('')
    : `<li class="muted">${t('news.none')}</li>`;
  return `${head}<ul class="news-list">${items}</ul>`;
}
