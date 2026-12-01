// Güterverkehr in der Karte: Warenfilter (Versender/Empfänger einer Ware), Popup eines Güterkunden
// und seine Güterströme (Luftlinien über Umlade- und Umschlagstellen).
import maplibregl from 'maplibre-gl';
import * as api from './api';
import { app } from './app';
import { FREIGHT } from './colors';
import { dialogHead, esc, num } from './format';
import type { LngLat } from './graph';

// Warenfilter der Karte: Versender (grün) und Empfänger (pink – blau sind die eigenen Züge) hervorheben
export let freightList: api.FreightCustomer[] = [];
let freightGood: string | null = (() => {
  try {
    return localStorage.getItem('trainsim.freightGood');
  } catch {
    return null;
  }
})();

/** Neue Kundenliste übernehmen (alle 10 s) und den Filter neu zeichnen. */
export function setFreightList(list: api.FreightCustomer[]) {
  freightList = list;
  renderFreightFilter();
}

/**
 * Warenfilter: Ist eine Ware gewählt, werden ihre Versender grün, Empfänger pink (beides: grün mit pinkem
 * Rand) markiert, die übrigen Güterkunden blass; die Etiketten zeigen die wartenden Wagen dieser Ware.
 */
export function renderFreightFilter() {
  const on = app.unlocked('freight');
  const good = on ? freightGood : null;
  const roleOf = (c: api.FreightCustomer) => {
    const send = c.produces.includes(good!);
    const recv = c.consumes.includes(good!);
    return send && recv ? 'both' : send ? 'send' : recv ? 'recv' : null;
  };
  app.setData(
    'freight-filter',
    good
      ? freightList.flatMap((c) => {
          const role = roleOf(c);
          return role ? [{ type: 'Feature', geometry: { type: 'Point', coordinates: [c.lon, c.lat] }, properties: { role } }] : [];
        })
      : [],
  );
  if (app.map.getLayer('freight-stops')) {
    app.map.setPaintProperty('freight-stops', 'circle-opacity', good ? 0.25 : 1);
    app.map.setPaintProperty('freight-stops', 'circle-stroke-opacity', good ? 0.25 : 1);
  }
  if (app.overlay) {
    app.overlay.freight = !on
      ? []
      : good
        ? freightList.filter((c) => (c.waiting_goods?.[good] ?? 0) >= 1).map((c) => ({ coord: [c.lon, c.lat] as LngLat, n: c.waiting_goods![good] }))
        : freightList.filter((c) => c.waiting >= 1).map((c) => ({ coord: [c.lon, c.lat] as LngLat, n: c.waiting }));
    app.map.triggerRepaint();
  }
  freightControl?.update();
}

let freightControl: FreightFilterControl | null = null;

/** Legendenpunkt in einer Palettenfarbe (optional mit farbigem Rand). */
const legendDot = (fill: string, ring?: string) =>
  `<span class="dot" style="background:${fill}${ring ? `;box-shadow:0 0 0 2px ${ring}` : ''}"></span>`;

/** Auswahl „Ware“ oben rechts auf der Karte (nur mit freigeschaltetem Güterverkehr). */
export class FreightFilterControl implements maplibregl.IControl {
  private el = document.createElement('div');
  onAdd(): HTMLElement {
    this.el.className = 'maplibregl-ctrl maplibregl-ctrl-group freight-filter';
    freightControl = this;
    this.update();
    return this.el;
  }
  onRemove() {
    this.el.remove();
    freightControl = null;
  }
  update() {
    const show = app.unlocked('freight') && app.goods.size > 0;
    this.el.hidden = !show;
    if (!show) return;
    const list = [...app.goods.values()].sort((a, b) => a.name.localeCompare(b.name, 'de'));
    this.el.innerHTML = `<label title="Versender (grün) und Empfänger (pink) einer Ware auf der Karte zeigen">Ware
      <select data-freight-good><option value="">– alle Güterkunden –</option>${list
        .map((g) => `<option value="${esc(g.id)}" ${g.id === freightGood ? 'selected' : ''}>${esc(g.name)}</option>`)
        .join('')}</select></label>
      ${freightGood ? `<div class="legend">${legendDot(FREIGHT.send)}versendet ${legendDot(FREIGHT.recv)}empfängt ${legendDot(FREIGHT.send, FREIGHT.recv)}beides</div>` : ''}`;
    this.el.querySelector<HTMLSelectElement>('[data-freight-good]')!.addEventListener('change', (ev) => {
      freightGood = (ev.target as HTMLSelectElement).value || null;
      try {
        if (freightGood) localStorage.setItem('trainsim.freightGood', freightGood);
        else localStorage.removeItem('trainsim.freightGood');
      } catch {
        /* ohne Speicher: nur für diese Sitzung */
      }
      renderFreightFilter();
    });
  }
}

/** Güterkunde: was er versendet (Chargen je Ziel) und was er empfängt. */
export function freightPopupHTML(f: api.FreightInfo): string {
  const names = (ids: string[]) => ids.map((id) => esc(app.goods.get(id)?.name ?? id)).join(', ');
  const offers = f.offers.length
    ? `<table class="offers"><tr><th>Ware → Ziel</th><th title="wartende Wagenladungen">wartet</th><th title="Angebot je Spieltag (Obergrenze)">je Tag</th><th title="Fracht je Wagen">€/Wg</th></tr>
        ${f.offers
          .map(
            (o) => `<tr><td>${esc(o.good_name)} → ${esc(o.to_name)} <span class="muted">${o.km} km, ${esc(api.CARGO_LABEL[o.cargo] ?? o.cargo)}</span></td>
              <td><b>${Math.floor(o.wagons)}</b></td><td>${o.transfer ? '<span class="muted" title="umgeschlagen – wartet hier auf die Weiterfahrt">↻</span>' : `${o.per_day.toFixed(1)} <span class="muted">(${o.max.toFixed(1)})</span>`}</td><td>${num(o.pay)}</td></tr>`,
          )
          .join('')}</table>
       <div class="muted">Wagenladungen verfallen nach etwa einem Spieltag. Wer eine Relation regelmäßig bedient,
         bekommt mehr angeboten – bis zur Obergrenze in Klammern.</div>`
    : f.produces.length
      ? '<div class="muted">Kein Empfänger für diese Ware in Reichweite.</div>'
      : '';
  const flows = f.produces.length || f.consumes.length
    ? `<div class="row"><button class="link" data-flows="${esc(f.key)}">${flowKey === f.key ? 'Güterströme ausblenden' : '⇄ Güterströme zeigen'}</button></div>`
    : '';
  return `<div class="popup"><b>${esc(f.name)}</b> <span class="muted">${esc(f.label)}${f.category === 'uebergabe' || f.category === 'umschlag' ? '' : ' · Ladestelle'}</span><br>
    ${f.produces.length ? `versendet: <b>${names(f.produces)}</b><br>` : ''}
    ${f.consumes.length ? `empfängt: <b>${names(f.consumes)}</b><br>` : ''}
    ${offers}${flows}</div>`;
}


// ── Güterströme eines Kunden ─────────────────────────────────────────────────

let flowKey: string | null = null; // Kunde, dessen Güterströme gerade gezeigt werden

export function bindFlowButton(popup: maplibregl.Popup) {
  const btn = popup.getElement().querySelector<HTMLElement>('[data-flows]');
  btn?.addEventListener('click', () => {
    const key = btn.dataset.flows!;
    popup.remove();
    void showFlows(flowKey === key ? null : key);
  });
}

/** Güterströme zeigen (key) bzw. ausblenden (null): Linien vom Versender über Umlade- und Umschlagstellen
 *  zum Empfänger, die beteiligten Punkte, und eine Übersicht im Kartenrand. */
export async function showFlows(key: string | null) {
  flowKey = key;
  if (!key) {
    app.setData('freight-flows', []);
    app.setData('freight-flow-pts', []);
    flowPanel.hidden = true;
    return;
  }
  let res: { out: api.Flow[]; in: api.Flow[] };
  try {
    res = await api.loadFlows(key);
  } catch {
    flowKey = null;
    return;
  }
  const lines: GeoJSON.Feature[] = [];
  const pts = new Map<string, GeoJSON.Feature>();
  const point = (p: api.FlowPoint, kind: string) => {
    if (!pts.has(p.key) || kind === 'self')
      pts.set(p.key, { type: 'Feature', geometry: { type: 'Point', coordinates: [p.lon, p.lat] }, properties: { kind, name: p.name } });
  };
  for (const [dir, list] of [['out', res.out], ['in', res.in]] as const) {
    for (const f of list) {
      const path = [f.from, ...(f.via ?? []), f.to];
      lines.push({
        type: 'Feature',
        geometry: { type: 'LineString', coordinates: path.map((p) => [p.lon, p.lat]) },
        properties: { dir, served: f.served, per_day: f.per_day },
      });
      const other = dir === 'out' ? f.to : f.from;
      point(other, other.kind ?? dir);
      for (const v of f.via ?? []) point(v, v.kind ?? 'hub');
    }
  }
  const self = res.out[0]?.from ?? res.in[0]?.to;
  if (self) point(self, 'self');
  app.setData('freight-flows', lines);
  app.setData('freight-flow-pts', [...pts.values()]);
  const row = (f: api.Flow, dir: 'out' | 'in') => {
    const other = dir === 'out' ? f.to : f.from;
    const via = f.via?.length ? ` <span class="muted">über ${f.via.map((v) => esc(v.name)).join(', ')}</span>` : '';
    return `<li><span class="flow-mark ${f.served ? 'served' : ''}" style="border-color:${dir === 'out' ? FREIGHT.send : FREIGHT.recv}"></span>${esc(f.good_name)} ${dir === 'out' ? '→' : '←'} ${esc(other.name)}${via}
      <span class="muted">· ${f.per_day.toFixed(1)}/Tag${f.waiting ? ` · ${f.waiting} wartet` : ''}${f.served ? ' · bedient' : ''}</span></li>`;
  };
  flowPanel.innerHTML = `${dialogHead(`Güterströme ${esc(self?.name ?? '')}`, undefined, 'data-flows-close', 'Ausblenden')}
    <p class="muted">Grün: versendet · Pink: empfängt · durchgezogen = bedient, gestrichelt = noch nicht · Breite = Angebot je Tag.
      Braun = Umladestelle (Spurwechsel), türkis = Umschlagplatz mit wartender Ladung.</p>
    <ul class="flow-list">${res.out.map((f) => row(f, 'out')).join('')}${res.in.map((f) => row(f, 'in')).join('')}</ul>`;
  flowPanel.hidden = false;
  flowPanel.querySelector('[data-flows-close]')?.addEventListener('click', () => void showFlows(null));
  const all = [...pts.values()].map((p) => (p.geometry as GeoJSON.Point).coordinates as LngLat);
  if (all.length > 1) app.fitTo(all);
}

const flowPanel = (() => {
  const el = document.createElement('aside');
  el.id = 'flows';
  el.hidden = true;
  document.body.appendChild(el);
  return el;
})();
