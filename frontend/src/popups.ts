// Popups auf der Karte: gemeinsame Vorlage (Knöpfe schließen das Popup und lösen die Aktion aus),
// Bahnhofsinfo mit Nachfrage und Veranstaltungen sowie Fahrgäste bzw. Wartende nach Ziel.
import maplibregl from 'maplibre-gl';
import * as api from './api';
import type { StationInfo } from './api';
import { app } from './app';
import { MODE_LABEL } from './catalog-ui';
import { bindFlowButton, freightPopupHTML } from './freight-ui';
import { esc, eur, num, WEEKDAYS } from './format';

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
export function destListHTML(list: api.DestCount[], total: number, what: string): string {
  // Angezeigt werden nur ganze Fahrgäste (das Modell rechnet mit Bruchteilen).
  const shown = roundToTotal(list, total);
  if (!shown.length) {
    return `<div class="muted">${what === 'warten' ? 'Gerade wartet niemand.' : 'Der Zug ist leer.'}</div>`;
  }
  const other = shown.length === 1 ? 'verschiedene Ziele' : 'weitere Ziele';
  return `<div class="waiting"><b>${num(Math.round(total))} ${what}</b>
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

/** Fahrgäste im Zug nach Ziel in ein Element laden. */
export async function fillRunLoad(el: Element | null, runId: number) {
  if (!el) return;
  try {
    const l = await api.loadRunLoad(runId);
    const cap = Object.entries(l.cargo_capacity ?? {});
    let html = l.capacity > 0 || !cap.length
      ? `${num(l.on_board)} von ${l.capacity} Plätzen besetzt${destListHTML(l.by_destination, l.on_board, 'an Bord')}`
      : '';
    if (cap.length) {
      const total = cap.reduce((s, [, n]) => s + n, 0);
      const loaded = l.cargo.reduce((s, c) => s + c.n, 0);
      const wagons = cap.map(([c, n]) => `${n}× ${api.CARGO_LABEL[c] ?? c}`).join(', ');
      html += `<div>${loaded} von ${total} Güterwagen beladen <span class="muted">(${esc(wagons)})</span></div>
        ${l.cargo.length
          ? `<div class="dest-list">${l.cargo.map((c) => `<div><span>${esc(c.good_name)} → ${esc(c.to_name)}${c.via_name ? ` <span class="muted">über ${esc(c.via_name)}</span>` : ''}</span><b>${c.n} Wg</b></div>`).join('')}</div>`
          : '<div class="muted">Keine Ladung.</div>'}`;
    }
    el.innerHTML = html;
  } catch {
    el.textContent = '';
  }
}

const SIZE_LABEL = ['', 'sehr groß', 'groß', 'größer', 'mittel', 'kleiner', 'klein', 'sehr klein'];

/** Nachfragefaktoren einer Station: Takt-Versorgung, Anbindung und Bus-Zubringer (Bonus), Kapazität (Abzug). */
/** Takt-Stufen je Verkehrsart (wie taktCurve im Server). */
const TAKT_HINT: Record<string, string> = {
  rail: '100 % ab 2-h-Takt, 130 % im Stundentakt, 150 % ab 30-min-Takt',
  tram: '100 % ab 60-min-Takt, 130 % im 20-min-Takt, 150 % ab 10-min-Takt',
};

function demandHTML(w: StationInfo['waiting'], bus: StationInfo['bus'], mode: string): string {
  const c = w.connect;
  const pct = (x: number) => `${Math.round(x * 100)} %`;
  const hubs = (c.hubs ?? [])
    .map((h) => {
      const ok = h.have >= h.count;
      const what = `${h.count}× Klasse ${h.max_class}${h.max_class > 1 ? ' oder größer' : ''}`;
      const names = h.names?.length ? ` (${h.names.map(esc).join(', ')}${h.have > h.names.length ? ' …' : ''})` : '';
      return `<span class="${ok ? '' : 'warn'}">${ok ? '✓' : '✗'} Anschluss ${what}: ${h.have}${names}</span>`;
    })
    .join('<br>');
  const cap =
    c.capacity < 0.995
      ? `<br><span class="warn">Kapazität −${pct(1 - c.capacity)}: ${pct(c.left_pct)} der Fahrgäste wurden zuletzt zurückgelassen (Zug voll)</span>`
      : '';
  const busLine = bus.lines
    ? `🚌 Bus-Zubringer ${bus.bonus > 0 ? `+${pct(bus.bonus)}` : '–'}: ${bus.lines} Buslinie${bus.lines === 1 ? '' : 'n'} in der Nähe, etwa ${num(bus.feeders)} Zubringer-Busse am Tag${bus.source === 'osm' ? ' (geschätzt aus OpenStreetMap)' : ''}`
    : '🚌 kein Bus in der Nähe';
  // Takt je Ziel: die nachfragestärksten Verbindungen, schwach bediente markiert
  const rels = (w.relations ?? []).slice(0, 8);
  const full = (lvl: number) => (lvl >= 0.995 ? '' : 'warn');
  const relRows = rels
    .map((r) => `<span class="${full(r.level)}">${esc(r.name)}: ${r.per_day < 0.5 ? 'kaum bedient' : `${num(r.per_day)} Abfahrten/Tag`} · ${pct(r.level)}</span>`)
    .join('<br>');
  const more = (w.relations?.length ?? 0) > rels.length ? `<br>… und ${(w.relations?.length ?? 0) - rels.length} weitere Ziele` : '';
  const takt = TAKT_HINT[mode] ?? TAKT_HINT.rail;
  return `<details class="demand"><summary class="muted">Nachfrage ×${(w.factor * (1 + bus.bonus)).toFixed(2)} · Takt ${pct(w.service)} · Anbindung ${pct(c.value)}${bus.bonus >= 0.005 ? ` · Bus +${pct(bus.bonus)}` : ''}${c.capacity < 0.995 ? ` · Kapazität −${pct(1 - c.capacity)}` : ''}</summary>
    <div class="muted">Takt je Ziel (direkte Abfahrten im letzten Spieltag; ${takt}):<br>${relRows || 'noch keine Verbindung'}${more}<br>
      Anbindung (bis +50 %): direkt erreichte Ziele ${c.dests} von ${c.need}<br>${hubs}${cap}<br>
      ${busLine}</div></details>`;
}

/** Veranstaltungen der nächsten Tage (Messe, Konzert, Spiel): Tag, Uhrzeit, Bahnbesucher. */
function eventsHTML(events: api.EventInfo[], gameNow: number): string {
  if (!events.length) return '';
  const today = Math.floor(gameNow / 86400);
  const dayName = (d: number) => (d === today ? 'heute' : d === today + 1 ? 'morgen' : WEEKDAYS[((d % 7) + 7) % 7]);
  const icon: Record<string, string> = { messe: '🏛', halle: '🎤', stadion: '⚽' };
  const rows = events
    .slice(0, 6)
    .map(
      (e) =>
        `<div class="${e.day === today ? '' : 'muted'}">${icon[e.kind] ?? '★'} <b>${dayName(e.day)}</b> ${e.from}–${e.to} Uhr: ${esc(e.label)} ${esc(e.name)}
          <span class="muted">· bis ${num(e.visitors)} Fahrgäste</span></div>`,
    )
    .join('');
  return `<div class="events">${rows}<div class="muted">Anreise vorher, Abreise danach – planbar im Takt (Betriebszeiten/-tage).</div></div>`;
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
          ? ` <button class="link" data-goto-sched="${d.schedule_id}" title="Umlauf öffnen">⟳ ${esc(d.schedule ?? '')}</button>`
          : d.route
            ? ` <span class="muted">${esc(d.route)}</span>`
            : ''
        : loggedIn
          ? ' <span class="muted">(anderer Betreiber)</span>'
          : '';
      return `<div><span class="dep-time">${hhmm(d.at)}</span> <span>→ ${esc(d.dest)}</span>${own}
        <span class="muted">${inMin < 60 ? `in ${inMin} min` : ''}</span></div>`;
    })
    .join('');
  return `<div class="departures"><b>Nächste Abfahrten</b>${rows}</div>`;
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
    if (info.has_base) base = `<p class="muted">Hier hast du schon eine ${esc(MODE_LABEL[info.mode] ?? '')}-Basis.</p>`;
    else if (info.first_base && !info.free_start)
      base = `<p class="warn">Die erste Basis muss an einem kleinen Bahnhof liegen (Klasse 6–7).</p>`;
    else {
      const price = info.free_start ? 0 : info.base_price;
      const afford = price <= o.money;
      base = `<button data-popup-base ${afford ? '' : 'disabled'}>${MODE_LABEL[info.mode] ?? ''}-Basis gründen – ${price ? eur(price) : 'kostenlos'}${info.first_base ? ', mit Einsteigerzug' : ''}</button>
        ${afford ? '' : '<div class="muted">Nicht genug Geld</div>'}`;
    }
  }
  return (
  `<div class="popup"><b>${esc(info.name)}</b> <span class="muted">${esc(MODE_LABEL[info.mode] ?? info.mode)}</span><br>
       Klasse ${info.size_class} (${SIZE_LABEL[info.size_class] ?? ''}) ·
       ${num(info.residents)} Einwohner · ${num(info.jobs)} Arbeitsplätze${info.leisure ? ` · Freizeit ${num(info.leisure)}` : ''}<br>
       <span class="muted">etwa ${num(w.per_day)} Fahrgäste am Tag</span>
       ${w.excursion_target
         ? '<div class="excursion">⛰ <b>Ausflugsziel</b> – Erlebnistarif: doppeltes Fahrgeld für Fahrten von und hierher, mit jedem Zug</div>'
         : ''}
       ${(w.excursionists ?? 0) >= 0.5
         ? `<div class="muted">davon ${num(Math.round(w.excursionists!))} Ausflügler – fahren nur mit historischen Zügen (Nostalgiezuschlag)</div>`
         : ''}
       ${info.handover
         ? `<div class="handover">⇄ <b>Übergabebahnhof</b> – hier endet das Spielgebiet. Züge können enden und wenden, eine Basis gibt es hier nicht. ${
             info.handover === 'all' ? 'Hauptstrecke: Übergabe von Fahrgästen, Gütern und Fernverkehr.' : 'Übergabe von Fahrgästen.'}</div>`
         : ''}
       ${departuresHTML(info.departures, o.gameNow, o.money !== null)}
       ${demandHTML(w, info.bus, info.mode)}
       ${eventsHTML(w.events ?? [], o.gameNow)}
       ${o.night ? `<div class="muted">🌙 ${esc(o.night)}</div>` : ''}
       ${dests.length
         ? destListHTML(dests, w.total, 'warten')
         : w.per_day > 0
           ? '<div class="muted">Gerade wartet kaum jemand.</div>'
           : '<div class="muted">Keine Fahrgäste – kein Zuglauf verbindet diese Station mit einem Ziel.</div>'}
       ${info.freight && app.unlocked('freight') ? `<hr>${freightPopupHTML(info.freight)}` : ''}
       ${o.offerBase ? base : ''}</div>`
  );
}
