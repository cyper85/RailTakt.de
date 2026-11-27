import type { InfraInfo, News } from './api';

// Infrastrukturkasse (Reiter Finanzen) und Nachrichtenfenster.
// Farben wie in der Statistik: Blau = Einnahmen der Kasse, Rot = Ausgaben (Diverging-Paar).

const BLUE = '#257de0';
const RED = '#ec4647';
const WEEKDAYS = ['Mo', 'Di', 'Mi', 'Do', 'Fr', 'Sa', 'So'];

const esc = (s: string) => s.replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c]!);
const eur = (cents: number) => Math.round(cents / 100).toLocaleString('de-DE') + ' €';
const fx = (f: number) => `×${f.toLocaleString('de-DE', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
const eurShort = (cents: number) => {
  const e = cents / 100;
  if (Math.abs(e) >= 1e6) return `${(e / 1e6).toLocaleString('de-DE', { maximumFractionDigits: 1 })} Mio €`;
  if (Math.abs(e) >= 1e4) return `${Math.round(e / 1000).toLocaleString('de-DE')} T€`;
  return `${Math.round(e).toLocaleString('de-DE')} €`;
};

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
    inf.bucket === 1 ? `${WEEKDAYS[Math.floor(b / 24) % 7]} ${b % 24}–${(b % 24) + 1} Uhr` : `${WEEKDAYS[b % 7]}, Spieltag ${b}`;
  const bars = pts
    .map((x, i) => {
      const p = x.p;
      const hi = (inc[i] / max) * half;
      const ho = (out[i] / max) * half;
      const tip = p
        ? `${label(x.b)}\nGebühren ${eur(p.fees)} (davon deine ${eur(p.own)})\nInstandhaltung ${eur(-(p.wear + p.track + p.stations))} (Verschleiß ${eur(-p.wear)}, Strecken ${eur(-p.track)}, Bahnhöfe ${eur(-p.stations)})${p.state ? `\nan das Land ${eur(-p.state)}` : ''}`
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
  if (!inf) return '<h2>Infrastrukturkasse</h2><p class="muted">Lade …</p>';
  const f = inf.factors;
  const sum = (k: 'fees' | 'own') => inf.series.reduce((s, p) => s + p[k], 0);
  const upkeep = inf.series.reduce((s, p) => s - (p.wear + p.track + p.stations), 0);
  const reserve = inf.warming
    ? 'Die Instandhaltung je Tag wird noch gemessen (ein ganzer Spieltag)'
    : inf.upkeep_day > 0
      ? inf.reserve_days < 0
        ? '<span class="error">im Minus – Gebühren steigen</span>'
        : `reicht für ${Math.floor(inf.reserve_days)} Tage Instandhaltung`
      : '';
  const event = f.event !== 1 ? ` · Ereignis ${fx(f.event)}` : '';
  return `<h2>Deine Trassen- und Stationsentgelte</h2>
    <div class="fee-factor"><b>${fx(f.total)}</b> <span class="muted">auf die Grundgebühr: Netz ${fx(f.level)} · Unternehmensgröße ${fx(f.size)}${event}</span></div>
    <p class="muted">Größe: ${eur(f.assets)} Vermögen (Geld + Fahrzeugwert), ${eur(f.week)} Umsatz in 7 Spieltagen – der höhere Wert zählt (ab 1 Mio € bzw. 500.000 €, höchstens ×2).</p>
    ${inf.price_factor !== 1 ? `<p class="warn">Fahrzeugpreise zurzeit ${fx(inf.price_factor)} (Ereignis)</p>` : ''}
    <h2>Infrastrukturkasse (öffentliche Hand)</h2>
    <div class="stat-tiles">
      <div class="stat-tile"><div class="muted">Bestand</div><b class="${inf.balance < 0 ? 'error' : ''}">${eur(inf.balance)}</b></div>
      <div class="stat-tile"><div class="muted">Instandhaltung je Tag</div><b>${eur(inf.upkeep_day)}</b></div>
    </div>
    <p class="muted">${reserve}. Alle Spieler zahlen ein; die Kasse hält Strecken und Bahnhöfe instand – je mehr ein Abschnitt genutzt wird, desto teurer. Ist sie knapp, steigen die Gebühren, ist sie übervoll, bedient sich das Land.</p>
    <div class="row stat-range">
      <button data-infra-range="hours" class="${range === 'hours' ? 'active' : ''}">48 Spielstunden</button>
      <button data-infra-range="days" class="${range === 'days' ? 'active' : ''}">30 Spieltage</button>
    </div>
    <div class="legend"><span><i style="background:${BLUE}"></i>Gebühren</span><span><i style="background:${RED}"></i>Instandhaltung</span></div>
    ${infraChart(inf)}
    <p class="muted">Im Zeitraum: Gebühren ${eur(sum('fees'))} (davon deine ${eur(sum('own'))}), Instandhaltung ${eur(upkeep)}.</p>`;
}

// ── Nachrichten ──────────────────────────────────────────────────────────────

const NEWS_ICON: Record<News['kind'], string> = { event: '🎟', fee: '💶', state: '🏛', unlock: '🔓', size: '📈', random: '📰' };

function newsTime(n: News): string {
  const day = Math.floor(n.game_time / 86400);
  const sec = n.game_time - day * 86400;
  return `${WEEKDAYS[((day % 7) + 7) % 7]} ${String(Math.floor(sec / 3600)).padStart(2, '0')}:${String(Math.floor((sec % 3600) / 60)).padStart(2, '0')}`;
}

/** Nachrichtenfenster: eingeklappt nur die Kopfzeile mit Zahl der neuen Meldungen. */
export function newsHTML(list: News[], open: boolean, seen: number): string {
  const unread = list.filter((n) => n.id > seen).length;
  const head = `<button class="news-head" data-news-toggle title="${open ? 'einklappen' : 'aufklappen'}">📰 Nachrichten${unread ? ` <span class="news-new">${unread} neu</span>` : ''}<span class="news-caret">${open ? '▾' : '▴'}</span></button>`;
  if (!open) return head;
  const items = list.length
    ? list
        .map(
          (n) => `<li class="${n.id > seen ? 'unread' : ''} ${n.lon !== undefined ? 'has-loc' : ''}" ${n.lon !== undefined ? `data-news-go="${n.lon},${n.lat}"` : ''}>
            <span class="news-icon">${NEWS_ICON[n.kind] ?? '📰'}</span>
            <span><span class="muted">${newsTime(n)}</span> <b>${esc(n.title)}</b><br><span class="news-body">${esc(n.body)}</span></span></li>`,
        )
        .join('')
    : '<li class="muted">Noch keine Nachrichten.</li>';
  return `${head}<ul class="news-list">${items}</ul>`;
}
