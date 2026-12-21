// Rangliste der Welt (GET /api/ranking, cmd/server/ranking.go): Spieler nach Fahrgästen der letzten
// Spieltage – im Zuschauer-Panel und im Reiter Statistik. Kein Geld: Einnahmen sieht nur der Spieler selbst.

import type { Ranking } from './api';
import { esc, num } from './format';
import { t } from './i18n';

export function rankingHTML(r: Ranking | null): string {
  const head = `<h2>${t('rank.heading')}</h2>`;
  if (!r) return `${head}<p class="muted">${t('rank.loading')}</p>`;
  if (!r.rows.length) return `${head}<p class="muted">${t('rank.empty')}</p>`;
  const rows = r.rows
    .map(
      (e, i) =>
        `${i > 0 && e.rank > r.rows[i - 1].rank + 1 ? '<tr class="muted"><td colspan="5">…</td></tr>' : ''}<tr class="${e.me ? 'me' : ''}">
          <td class="num">${e.rank}</td><td>${esc(e.name)}</td><td class="num">${num(e.boarded)}</td>
          <td class="num">${num(e.pkm)}</td><td class="num">${num(e.wagons)}</td></tr>`,
    )
    .join('');
  return `${head}<p class="muted">${t('rank.span', { days: r.days })}</p>
    <table class="ranking"><thead><tr><th></th><th>${t('rank.player')}</th><th class="num">${t('rank.pax')}</th>
      <th class="num">${t('rank.pkm')}</th><th class="num">${t('rank.wagons')}</th></tr></thead><tbody>${rows}</tbody></table>`;
}
