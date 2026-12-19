// Popups auf der Karte: gemeinsame Vorlage (Knöpfe schließen das Popup und lösen die Aktion aus),
// Bahnhofsinfo mit Nachfrage und Veranstaltungen sowie Fahrgäste bzw. Wartende nach Ziel.
import maplibregl from 'maplibre-gl';
import * as api from './api';
import type { StationInfo } from './api';
import { app } from './app';
import { MODE_LABEL } from './catalog-ui';
import { bindFlowButton, freightPopupHTML } from './freight-ui';
import { dec, esc, eur, num, pct, WEEKDAYS } from './format';
import { hasKey, locale, t } from './i18n';

/**
 * Popup öffnen. actions: Knopf [data-popup-<name>] → Aktion (das Popup schließt vorher). Der Knopf
 * „Güterströme“ eines Güterkunden wird immer gebunden.
 */
export function openPopup(at: maplibregl.LngLatLike, maxWidth: string, html: string, actions: Record<string, () => void> = {}): maplibregl.Popup {
  const popup = new maplibregl.Popup({ maxWidth }).setLngLat(at).setHTML(html).addTo(app.map);
  for (const [name, fn] of Object.entries(actions)) {
    popup.getElement().querySelector(`[data-popup-${name}]`)?.addEventListener('click', () => {
      popup.remove();
      fn();
    });
  }
  bindFlowButton(popup);
  return popup;
}

/** Liste „Ziel: Anzahl“ – für Wartende an Stationen und Fahrgäste im Zug. */
export function destListHTML(list: api.DestCount[], total: number, what: 'waiting' | 'onboard'): string {
  // Angezeigt werden nur ganze Fahrgäste (das Modell rechnet mit Bruchteilen).
  const shown = roundToTotal(list, total);
  if (!shown.length) {
    return `<div class="muted">${what === 'waiting' ? t('pop.nobodyWaiting') : t('pop.trainEmpty')}</div>`;
  }
  const other = shown.length === 1 ? t('pop.variousDests') : t('pop.otherDests');
  return `<div class="waiting"><b>${t(what === 'waiting' ? 'pop.waitingCount' : 'pop.onBoardCount', { n: num(Math.round(total)) })}</b>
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

// Zuletzt geladene Fahrgastliste je Fahrt. Die Liste ändert sich nur an Halten (Ein- und Aussteigen),
// erkennbar an Besetzung und Wagen aus der Statusmeldung: Solange dieser Schlüssel gleich bleibt, wird
// nicht neu geladen, und beim Neuzeichnen steht sofort die bekannte Liste da statt „lädt …“.
const loadCache = new Map<number, { key: string; html: string }>();
const loadPending = new Map<number, string>();

/** Bekannte Fahrgastliste einer Fahrt (oder undefined, solange noch nichts geladen ist). */
export function cachedRunLoad(runId: number): string | undefined {
  return loadCache.get(runId)?.html;
}

/** Fahrgäste im Zug nach Ziel in ein Element laden. key: Stand der Besetzung – bei gleichem Stand
 *  kommt die Liste aus dem Zwischenspeicher, ohne Abfrage. Ohne key wird immer geladen (Popup). */
export async function fillRunLoad(el: Element | null, runId: number, key?: string) {
  if (!el) return;
  const known = loadCache.get(runId);
  if (key !== undefined && known?.key === key) {
    if (el.innerHTML !== known.html) el.innerHTML = known.html;
    return;
  }
  if (key !== undefined && loadPending.get(runId) === key) return; // läuft schon
  if (key !== undefined) loadPending.set(runId, key);
  try {
    const l = await api.loadRunLoad(runId);
    const cap = Object.entries(l.cargo_capacity ?? {});
    let html = l.capacity > 0 || !cap.length
      ? `${t('pop.seatsTaken', { n: num(l.on_board), cap: num(l.capacity) })}${destListHTML(l.by_destination, l.on_board, 'onboard')}`
      : '';
    if (cap.length) {
      const total = cap.reduce((s, [, n]) => s + n, 0);
      const loaded = l.cargo.reduce((s, c) => s + c.n, 0);
      const wagons = cap.map(([c, n]) => `${n}× ${api.CARGO_LABEL[c] ?? c}`).join(', ');
      html += `<div>${t('pop.wagonsLoaded', { n: loaded, total })} <span class="muted">(${esc(wagons)})</span></div>
        ${l.cargo.length
          ? `<div class="dest-list">${l.cargo.map((c) => `<div><span>${esc(c.good_name)} → ${esc(c.to_name)}${c.via_name ? ` <span class="muted">${t('pop.via', { name: esc(c.via_name) })}</span>` : ''}</span><b>${t('pop.wagonsShort', { n: c.n })}</b></div>`).join('')}</div>`
          : `<div class="muted">${t('pop.noCargo')}</div>`}`;
    }
    if (key !== undefined) loadCache.set(runId, { key, html });
    if (loadCache.size > 200) loadCache.delete(loadCache.keys().next().value!); // beendete Fahrten
    // Das Element kann inzwischen ersetzt sein (Neuzeichnen) – dann das aktuelle füllen.
    const target = el.isConnected || key === undefined ? el : document.querySelector(`[data-load-detail="${runId}"]`);
    if (target && target.innerHTML !== html) target.innerHTML = html;
  } catch {
    if (!known) el.textContent = '';
  } finally {
    if (loadPending.get(runId) === key) loadPending.delete(runId);
  }
}

const SIZE_LABEL = ['', t('pop.size1'), t('pop.size2'), t('pop.size3'), t('pop.size4'), t('pop.size5'), t('pop.size6'), t('pop.size7')];

/** Nachfragefaktoren einer Station: Takt-Versorgung, Anbindung und Bus-Zubringer (Bonus), Kapazität (Abzug). */
/** Takt-Stufen je Verkehrsart (wie taktCurve im Server). */
const TAKT_HINT: Record<string, string> = {
  rail: t('pop.taktHintRail'),
  tram: t('pop.taktHintTram'),
};

function demandHTML(w: StationInfo['waiting'], bus: StationInfo['bus'], mode: string): string {
  const c = w.connect;
  const hubs = (c.hubs ?? [])
    .map((h) => {
      const ok = h.have >= h.count;
      const what = t(h.max_class > 1 ? 'pop.hubNeedOrLarger' : 'pop.hubNeed', { count: h.count, cls: h.max_class });
      const names = h.names?.length ? ` (${h.names.map(esc).join(', ')}${h.have > h.names.length ? ' …' : ''})` : '';
      return `<span class="${ok ? '' : 'warn'}">${ok ? '✓' : '✗'} ${t('pop.hubLine', { what, have: h.have })}${names}</span>`;
    })
    .join('<br>');
  const cap =
    c.capacity < 0.995
      ? `<br><span class="warn">${t('pop.capacityLoss', { loss: pct(1 - c.capacity), left: pct(c.left_pct) })}</span>`
      : '';
  const busLine = bus.lines
    ? t('pop.busLine', { bonus: bus.bonus > 0 ? `+${pct(bus.bonus)}` : '–', lines: t('pop.busLines', { n: bus.lines }), feeders: num(bus.feeders) }) +
      (bus.source === 'osm' ? t('pop.busEstimated') : '')
    : t('pop.noBus');
  // Takt je Ziel: die nachfragestärksten Verbindungen, schwach bediente markiert
  const rels = (w.relations ?? []).slice(0, 8);
  const full = (lvl: number) => (lvl >= 0.995 ? '' : 'warn');
  const relRows = rels
    .map((r) => `<span class="${full(r.level)}">${esc(r.name)}: ${r.per_day < 0.5 ? t('pop.hardlyServed') : t('pop.depsPerDay', { n: num(r.per_day) })} · ${pct(r.level)}</span>`)
    .join('<br>');
  const more = (w.relations?.length ?? 0) > rels.length ? `<br>${t('pop.moreDests', { n: (w.relations?.length ?? 0) - rels.length })}` : '';
  const takt = TAKT_HINT[mode] ?? TAKT_HINT.rail;
  return `<details class="demand"><summary class="muted">${t('pop.demandSummary', { factor: dec(w.factor * (1 + bus.bonus), 2), service: pct(w.service), connect: pct(c.value) })}${bus.bonus >= 0.005 ? t('pop.demandBus', { bonus: pct(bus.bonus) }) : ''}${c.capacity < 0.995 ? t('pop.demandCapacity', { loss: pct(1 - c.capacity) }) : ''}</summary>
    <div class="muted">${t('pop.taktPerDest', { hint: takt })}<br>${relRows || t('pop.noConnection')}${more}<br>
      ${t('pop.connectLine', { dests: c.dests, need: c.need })}<br>${hubs}${cap}<br>
      ${busLine}</div></details>`;
}

/** Veranstaltungen der nächsten Tage (Messe, Konzert, Spiel): Tag, Uhrzeit, Bahnbesucher. */
function eventsHTML(events: api.EventInfo[], gameNow: number): string {
  if (!events.length) return '';
  const today = Math.floor(gameNow / 86400);
  const dayName = (d: number) => (d === today ? t('pop.today') : d === today + 1 ? t('pop.tomorrow') : WEEKDAYS[((d % 7) + 7) % 7]);
  const icon: Record<string, string> = { messe: '🏛', halle: '🎤', stadion: '⚽', kreuzfahrt: '🚢' };
  const label = (e: api.EventInfo) => {
    const key = `venue.${e.kind}`;
    return hasKey(key) ? t(key) : e.label;
  };
  const rows = events
    .slice(0, 6)
    .map(
      (e) =>
        `<div class="${e.day === today ? '' : 'muted'}">${icon[e.kind] ?? '★'} <b>${dayName(e.day)}</b> ${t('pop.eventTime', { from: e.from, to: e.to })}: ${esc(label(e))} ${esc(e.name)}
          <span class="muted">${t('pop.eventVisitors', { n: num(e.visitors) })}</span></div>`,
    )
    .join('');
  return `<div class="events">${rows}<div class="muted">${t('pop.eventsNote')}</div></div>`;
}

/** Fernfähren ins Ausland: Ziel, Abfahrt und Ankunft, Bahnreisende je Schiff. */
function ferriesHTML(lines: api.FerryLine[] | undefined): string {
  if (!lines?.length) return '';
  const hours = (hs: number[]) => hs.map((h) => `${String(h).padStart(2, '0')}:00`).join(', ');
  const rows = lines
    .map((f) => {
      const days = f.per_week >= 7 ? t('pop.ferryDaily') : t('pop.ferryPerWeek', { n: num(f.per_week) });
      return `<div>⛴ ${t('pop.intlFerry', { dest: esc(f.dest), dep: hours(f.departs), arr: hours(f.arrives), days })}
        <span class="muted">${t('pop.intlFerryPax', { n: num(f.passengers) })}</span></div>`;
    })
    .join('');
  return `<div class="ferries">${rows}</div>`;
}

/** Nächste Abfahrten: Uhrzeit, Ziel; eigene Züge mit Zuglauf und Verweis auf den Umlauf. */
function departuresHTML(deps: api.Departure[] | undefined, gameNow: number, loggedIn: boolean): string {
  if (!deps?.length) return '';
  const hhmm = (t: number) => {
    const sec = ((t % 86400) + 86400) % 86400;
    return `${String(Math.floor(sec / 3600)).padStart(2, '0')}:${String(Math.floor((sec % 3600) / 60)).padStart(2, '0')}`;
  };
  const rows = deps
    .map((d) => {
      const inMin = Math.max(0, Math.round((d.at - gameNow) / 60));
      const own = d.own
        ? d.schedule_id
          ? ` <button class="link" data-goto-sched="${d.schedule_id}" title="${t('pop.openSchedule')}">⟳ ${esc(d.schedule ?? '')}</button>`
          : d.route
            ? ` <span class="muted">${esc(d.route)}</span>`
            : ''
        : loggedIn
          ? ` <span class="muted">${t('pop.otherOperator')}</span>`
          : '';
      return `<div><span class="dep-time">${hhmm(d.at)}</span> <span>→ ${esc(d.dest)}</span>${own}
        <span class="muted">${inMin < 60 ? t('pop.inMin', { n: inMin }) : ''}</span></div>`;
    })
    .join('');
  return `<div class="departures"><b>${t('pop.nextDepartures')}</b>${rows}</div>`;
}

/** Was die Bahnhofsinfo vom Spielstand braucht. */
export interface StationContext {
  money: number | null; // Kontostand (null: nicht angemeldet – kein Basis-Angebot)
  offerBase: boolean; // Basis gründen anbieten (beim Gründen bzw. noch ohne Basis)
  gameNow: number; // Spielzeit (s) für „heute/morgen“ bei Veranstaltungen
  night: string | null; // Hinweis bei Nacht
}

/** Bahnhofsinfo: Größe, Nachfrage, Veranstaltungen, Wartende nach Ziel, Güterkunde – und beim Gründen der Preis. */
export function stationPopupHTML(info: StationInfo, o: StationContext): string {
  const w = info.waiting;
  const dests = w.by_destination ?? [];
  let base = '';
  if (info.handover) base = '';
  else if (o.money !== null) {
    if (info.has_base) base = `<p class="muted">${t('pop.hasBase', { mode: esc(MODE_LABEL[info.mode] ?? info.mode) })}</p>`;
    else if (info.first_base && !info.free_start)
      base = `<p class="warn">${t('pop.firstBaseSmall')}</p>`;
    else {
      const price = info.free_start ? 0 : info.base_price;
      const afford = price <= o.money;
      base = `<button data-popup-base ${afford ? '' : 'disabled'}>${t('pop.foundBase', { mode: esc(MODE_LABEL[info.mode] ?? info.mode), price: price ? eur(price) : t('pop.free') })}${info.first_base ? t('pop.withStarter') : ''}</button>
        ${afford ? '' : `<div class="muted">${t('pop.notEnoughMoney')}</div>`}`;
    }
  }
  return (
  `<div class="popup"><b>${esc(info.name)}</b> <span class="muted">${esc(MODE_LABEL[info.mode] ?? info.mode)}</span><br>
       ${t('pop.classLine', { cls: info.size_class, size: SIZE_LABEL[info.size_class] ?? '', residents: num(info.residents), jobs: num(info.jobs) })}${info.leisure ? t('pop.leisure', { n: num(info.leisure) }) : ''}<br>
       <span class="muted">${t('pop.perDay', { n: num(w.per_day) })}</span>
       ${w.excursion_target
         ? `<div class="excursion">${t('pop.excursion')}</div>`
         : ''}
       ${(w.excursionists ?? 0) >= 0.5
         ? `<div class="muted">${t('pop.excursionists', { n: num(Math.round(w.excursionists!)) })}</div>`
         : ''}
       ${info.ferry?.length
         ? `<div class="ferry">${t('pop.ferry', { islands: esc(new Intl.ListFormat(locale(), { type: 'conjunction' }).format(info.ferry)) })}</div>`
         : ''}
       ${info.handover
         ? `<div class="handover">${t('pop.handover')} ${info.handover === 'all' ? t('pop.handoverAll') : t('pop.handoverPax')}</div>`
         : ''}
       ${departuresHTML(info.departures, o.gameNow, o.money !== null)}
       ${demandHTML(w, info.bus, info.mode)}
       ${eventsHTML(w.events ?? [], o.gameNow)}
       ${ferriesHTML(info.ferries)}
       ${o.night ? `<div class="muted">🌙 ${esc(o.night)}</div>` : ''}
       ${dests.length
         ? destListHTML(dests, w.total, 'waiting')
         : w.per_day > 0
           ? `<div class="muted">${t('pop.hardlyWaiting')}</div>`
           : `<div class="muted">${t('pop.noPassengers')}</div>`}
       ${info.freight && app.unlocked('freight') ? `<hr>${freightPopupHTML(info.freight)}` : ''}
       ${o.offerBase ? base : ''}</div>`
  );
}
