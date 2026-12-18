// Fahrzeugkatalog in der Oberfläche: Einheiten, Vorlagen und Waren (vom Server, einmal beim Start),
// Bildleiste und Kennzahlen eines Zuges, Fahrtrichtungs- und Antriebssymbole, Spurklassen und der
// filterbare Katalog im Kauf- und Umbaufenster.
import * as api from './api';
import type { Preset, UnitType } from './api';
import { app } from './app';
import { dec, esc, eur, goodName } from './format';
import { hasKey, t } from './i18n';
import { facesRear } from './live';

export let units: UnitType[] = [];
export let presets: Preset[] = [];
export const catalog = new Map<string, UnitType>();
export const goods = new Map<string, api.Good>();

/** Katalog vom Server übernehmen (beim Start). */
export function setCatalog(cat: { units: UnitType[]; presets: Preset[]; goods?: api.Good[] }) {
  units = cat.units;
  presets = cat.presets;
  for (const u of units) catalog.set(u.id, u);
  for (const g of cat.goods ?? []) goods.set(g.id, { ...g, name: goodName(g.id, g.name) });
}

export const MODE_LABEL: Record<string, string> = { rail: t('mode.rail'), tram: t('mode.tram'), narrow_gauge: t('mode.narrow_gauge'), subway: t('mode.subway'), monorail: t('mode.monorail') };

export const presetUnlocked = (p: { units: string[] }) => p.units.every((id) => app.unlocked(catalog.get(id)?.unlock));
// Ereignis: Faktor auf Neufahrzeuge (Rabatt/Aufschlag) – kommt mit dem Spielstand (setPriceFactor)
let priceFactor = 1;
export const setPriceFactor = (f: number | undefined) => (priceFactor = f ?? 1);
/** Kaufpreis in Cent für einen Listenpreis in Euro – wie der Server ihn berechnet. */
export const buyPrice = (euro: number) => Math.round(euro * 100 * priceFactor);
export const presetPrice = (p: { units: string[] }) => buyPrice(p.units.reduce((s, id) => s + (catalog.get(id)?.price ?? 0), 0));

export const unitURL = (image: string) => `${import.meta.env.BASE_URL}units/${image}.svg`;

/**
 * Zug als Bildleiste (Draufsichten, maßstäblich) – wie auf der Karte: Die Spitze (erstes Fahrzeug) ist
 * rechts, jedes Bild zeigt mit seiner rechten Seite in Fahrtrichtung. Steuerwagen und Tender in der
 * hinteren Zughälfte sind gespiegelt (Führerstand außen). Vorher lag die Spitze links, und bei
 * Triebzügen zeigten die Führerstände nach innen.
 */
export function stripHTML(ids: string[], editable = false, scale = 3): string {
  const units = ids.map((id) => catalog.get(id));
  const parts: string[] = [];
  // Vorne ist links: Fahrzeuge in Zugreihenfolge. Die Zeichnungen schauen mit der Front nach rechts, daher
  // gespiegelt – außer Fahrzeugen mit Fahrtrichtung (Steuerwagen, Dampflok mit Tender), deren
  // Führerstand nach hinten zeigt (facesRear). Gelenkwagen-Teile werden alle gespiegelt.
  for (let i = 0; i < units.length; i++) {
    const u = units[i];
    if (!u) continue;
    // Teile eines Gelenkwagens ohne Abstand zum nachfolgenden Teil (rechts daneben)
    const next = units[i + 1];
    const joined = next && (next.part === 'mitte' || next.part === 'ende') ? 'margin-right:-2px;' : '';
    const rearFacing = !u.part && facesRear(units, i);
    const flip = rearFacing ? '' : 'transform:scaleX(-1);';
    const img = `<img src="${unitURL(u.image)}" alt="" title="${esc(u.name)}" style="${editable ? '' : joined}${flip}width:${(u.length_m * scale).toFixed(0)}px">`;
    if (!editable) {
      parts.push(img);
      continue;
    }
    parts.push(`<span class="unit" style="${joined}">${img}<span class="unit-tools">
          <button class="icon" data-unit-move="${i}:-1" title="${t('cat.moveFront')}">◀</button>
          <button class="icon" data-unit-move="${i}:1" title="${t('cat.moveBack')}">▶</button>
          <button class="icon" data-unit-remove="${i}" title="${t('cat.detach')}">✕</button></span></span>`);
  }
  return `<div class="strip" title="${t('cat.stripTip')}">${parts.join('')}</div>`;
}

/** Kennzahlen eines Zuges – im Editor aus dem Katalog gerechnet, sonst vom Server. */
export function specHTML(ids: string[]): string {
  const us = ids.map((id) => catalog.get(id)).filter((u): u is UnitType => !!u);
  if (!us.length) return '';
  const length = us.reduce((s, u) => s + u.length_m, 0);
  const vmax = Math.min(...us.map((u) => u.vmax_kmh));
  const seats = us.reduce((s, u) => s + (u.seats ?? 0), 0);
  const standing = us.reduce((s, u) => s + (u.standing ?? 0), 0);
  const price = us.reduce((s, u) => s + u.price, 0);
  const power = us.reduce((s, u) => s + (u.power_kw ?? 0), 0);
  const mass = us.reduce((s, u) => s + u.mass_t, 0);
  const powered = us.filter((u) => u.kind === 'loco' || u.kind === 'mu');
  const electric = powered.length > 0 && powered.every((u) => u.traction === 'electric');
  const battery = powered.length > 0 && powered.every((u) => u.traction === 'electric' || u.traction === 'battery') && !electric;
  const range = Math.min(...powered.filter((u) => u.traction === 'battery').map((u) => u.battery_km ?? 0));
  const d = trainDir(us);
  const facts = [
    `${length.toFixed(0)} m`,
    `${vmax} km/h`,
    signalFact(us),
    `${dec(power / mass, 1)} kW/t`,
    seats ? (standing ? t('cat.seatsStanding', { seats, standing }) : t('cat.seats', { seats })) : '',
    cargoFacts(us),
    t('cat.newPrice', { price: eur(price * 100) }),
    electric ? t('cat.needsWire') : '',
    battery ? t('cat.batteryRange', { km: range }) : '',
    powered.some((u) => u.traction === 'dual') ? t('cat.dualNoWire') : '',
    isHistoric(us)
      ? t('cat.historicTrain')
      : us.some((u) => u.historic)
        ? t('cat.partlyHistoric', { names: us.filter((u) => !u.historic).map((u) => u.name).filter((v, i, a) => a.indexOf(v) === i).join(', ') })
        : '',
    powered.length && powered.every((u) => u.systems?.includes(';')) ? `${multiName(powered[0].systems)}: ${systemsPair(powered[0].systems)}` : '',
    powered.length ? '' : t('cat.noTraction'),
  ].filter(Boolean);
  const hint =
    d.key === 'both'
      ? t('cat.hintBoth')
      : us[0].mode === 'tram'
        ? t('cat.hintTram')
        : t('cat.hintRail');
  return `<div class="spec">${dirBadge(d.key, d.label, hint)} ${powerBadge(us)}${historicBadge(us)} <span class="muted">${facts.join(' · ')}</span></div>`;
}

export const catFilter = { q: '', dir: '', maker: '', onlyOpen: false, power: '', freight: false };

/** Antrieb für den Filter: wire = braucht Fahrdraht, free = fährt ohne (Diesel, Dampf, Zweikraft, Akku),
 *  leer = ohne Antrieb (Wagen – passen zu beidem). */
function powerKey(us: UnitType[]): string {
  const powered = us.filter((u) => u.kind === 'loco' || u.kind === 'mu');
  if (!powered.length) return '';
  return powered.every((u) => u.traction === 'electric') ? 'wire' : 'free';
}

/** Güterverkehr für den Filter: Vorlage mit Güterwagen bzw. Güterwagen oder Lok (zum Zusammenstellen). */
const freightKey = (us: UnitType[], single: boolean) =>
  us.some((u) => !!u.cargo) || (single && us.every((u) => u.kind === 'loco')) ? '1' : '0';
export const MAKERS = ['Gotha', 'Tatra', 'Stadler', 'Alstom', 'Bombardier', 'Siemens', 'Hitachi', 'Talgo', 'ÖBB'];
export const makerOf = (name: string) => MAKERS.find((m) => name.startsWith(m)) ?? MAKERS.find((m) => name.includes(m)) ?? t('cat.otherMaker');

/** Fahrtrichtung einer Einheit: both = Zweirichtung, one = Einrichtung, part = ohne Führerstand. */
export function unitDir(u: UnitType): { key: 'both' | 'one' | 'part'; label: string; title: string } {
  if (u.kind === 'car') {
    return { key: 'part', label: u.mode === 'tram' ? t('cat.trailer') : t('cat.car'), title: t('cat.carTip') };
  }
  if (u.part === 'kopf') return { key: 'part', label: t('cat.head'), title: t('cat.headTip') };
  if (u.part === 'mitte') return { key: 'part', label: t('cat.middle'), title: t('cat.middleTip') };
  if (u.part === 'ende') {
    return u.cab_ends
      ? { key: 'one', label: t('cat.endOne'), title: t('cat.endOneTip') }
      : { key: 'both', label: t('cat.endBoth'), title: t('cat.endBothTip') };
  }
  if (u.kind === 'control') return { key: 'both', label: t('cat.control'), title: t('cat.controlTip') };
  if (u.kind === 'loco') return { key: 'both', label: t('cat.loco'), title: t('cat.locoTip') };
  if (u.cab_ends === 'none') return { key: 'part', label: t('cat.noCab'), title: t('cat.noCabTip') };
  if (u.cab_ends === 'front') return { key: 'one', label: t('cat.single'), title: t('cat.singleTip') };
  return { key: 'both', label: t('cat.double'), title: t('cat.doubleTip') };
}

/** Fahrtrichtung eines ganzen Zuges. */
export function trainDir(us: UnitType[]): { key: 'both' | 'one'; label: string } {
  const cab = us.length > 0 && us[0].kind !== 'car' && us[0].cab_ends !== 'none' && us[us.length - 1].kind !== 'car' && !us[us.length - 1].cab_ends;
  if (us[0]?.mode === 'tram') return cab ? { key: 'both', label: t('cat.tramBoth') } : { key: 'one', label: t('cat.tramOne') };
  return cab ? { key: 'both', label: t('cat.pushPull') } : { key: 'one', label: t('cat.runRound') };
}

export const dirBadge = (key: string, label: string, title = '') =>
  `<span class="badge dir-${key}" ${title ? `title="${esc(title)}"` : ''}>${esc(label)}</span>`;

/**
 * Kleines Symbol: braucht der Zug (bzw. das Fahrzeug) Fahrdraht? ⚡ = nur unter Fahrdraht, 🔋 = Akku
 * (begrenzt ohne Fahrdraht), ⚡⛽ = Zweikraft, ⛽ = Diesel, ♨ = Dampf. Wagen ohne Antrieb: nichts.
 * Regel wie game.Train.OffWireKm: ein Diesel-/Dampf-/Zweikraftantrieb genügt für Strecken ohne Fahrdraht.
 */
export function powerBadge(us: UnitType[]): string {
  const p = powerInfo(us);
  return p ? `<span class="badge power" title="${esc(p.title)}">${p.icon}</span>` : '';
}

/** Historisch: komplett (alle Fahrzeuge) – dann doppelte Betriebskosten und mehr Ansehen; teilweise nur ein Hinweis. */
export const isHistoric = (us: UnitType[]) => us.length > 0 && us.every((u) => u.historic);

export function historicBadge(us: UnitType[]): string {
  if (isHistoric(us) && !us.every((u) => u.museum))
    return `<span class="badge hist" title="${t('cat.nostalgiaTip', { what: us.length > 1 ? t('cat.nostalgiaTrain') : t('cat.nostalgiaVehicle') })}">${t('cat.nostalgic')}</span>`;
  if (isHistoric(us))
    return `<span class="badge hist" title="${t('cat.historicTip', { what: us.length > 1 ? t('cat.historicTrainLabel') : t('cat.historicVehicle') })}">${t('cat.historic')}</span>`;
  return '';
}

export function powerInfo(us: UnitType[]): { icon: string; title: string } | null {
  const powered = us.filter((u) => u.kind === 'loco' || u.kind === 'mu');
  if (!powered.length) return null;
  const tr = new Set(powered.map((u) => u.traction ?? ''));
  const two = powered.every((u) => u.systems?.includes(';')) ? ` (${multiName(powered[0].systems)}: ${systemsPair(powered[0].systems)})` : '';
  const rail = powered.every((u) => u.systems?.startsWith('rail_') && !u.systems.includes(';'));
  const dcMain = powered.every((u) => u.systems?.startsWith('dc_') && !u.systems.includes(';'));
  let icon: string, title: string;
  if (tr.has('dual')) [icon, title] = ['⚡⛽', t('cat.powerDual')];
  else if (tr.has('diesel') && tr.size === 1) [icon, title] = ['⛽', t('cat.powerDiesel')];
  else if (tr.has('steam') && tr.size === 1) [icon, title] = ['♨', t('cat.powerSteam')];
  else if (tr.has('diesel') || tr.has('steam')) [icon, title] = ['⛽', t('cat.powerMixed')];
  else if (tr.has('battery')) {
    const km = Math.min(...powered.filter((u) => u.traction === 'battery').map((u) => u.battery_km ?? 0));
    [icon, title] = ['🔋', t('cat.powerBattery', { km }) + two];
  } else if (rail) [icon, title] = ['⚡', t('cat.powerRail', { system: railSystemLabel(powered[0].systems ?? '') })];
  else if (dcMain) [icon, title] = ['⚡', t('cat.powerDc', { system: systemLabel(powered[0].systems ?? '') })];
  else [icon, title] = ['⚡', t('cat.powerWire') + two];
  return { icon, title };
}

/** Antrieb in Worten (nur, wo er für die Strecke zählt: Zweikraft, Akku, Zweisystem, Stadtbahn). */
export function tractionFact(u: UnitType): string {
  const parts: string[] = [];
  if (u.traction === 'dual') parts.push(t('cat.factDual'));
  if (u.traction === 'battery') parts.push(u.battery_km ? t('cat.factBatteryKm', { km: u.battery_km }) : t('cat.factBattery'));
  if (u.systems?.includes(';')) parts.push(`${multiName(u.systems)} (${systemsPair(u.systems)})`);
  else if (u.systems?.startsWith('rail_')) parts.push(railSystemLabel(u.systems));
  if (u.mode === 'subway' && u.width_m) parts.push(t('cat.width', { m: dec(u.width_m, 2) }));
  const hang = `hang.${u.hanging ?? ''}`;
  if (u.hanging && hasKey(hang)) parts.push(t('cat.onlyHanging', { system: t(hang) }));
  if (u.mode === 'tram' && u.railways.includes('rail')) parts.push(t('cat.alsoRail'));
  return parts.join(', ');
}

/** Ein Stromsystem in Worten (wie network.PowerNames im Server, kurz). */
export function systemLabel(sys: string): string {
  if (sys.startsWith('rail_')) return t('cat.sysRail');
  return { ac: t('cat.sysAc'), dc: t('cat.sysDc'), dc_1500: t('cat.sysDc1500'), dc_3000: t('cat.sysDc3000') }[sys] ?? sys;
}

/** Die Systeme eines Zwei- bzw. Mehrsystemfahrzeugs in Worten. */
const systemsPair = (sys: string | undefined) => {
  const names = (sys ?? '').split(';').map(systemLabel).filter((v, i, a) => a.indexOf(v) === i);
  return names.length > 1 ? t('cat.and', { list: names.slice(0, -1).join(', '), last: names.at(-1)! }) : names.join('');
};

/** „Zweisystem“ bzw. „Mehrsystem“ (ab drei Systemen). */
const multiName = (sys: string | undefined) => ((sys ?? '').split(';').length > 2 ? t('cat.multiSystem') : t('cat.dualSystem'));

/** Stromschiene in Worten, z. B. „Stromschiene 750 V von unten“ (wie network.PowerName im Server). */
export function railSystemLabel(sys: string): string {
  const [, contact, volt] = sys.split('_');
  const where = { top: t('cat.railTop'), side: t('cat.railSide'), bottom: t('cat.railBottom') }[contact] ?? '';
  return t('cat.railLabel', { volt, where });
}

/** Zugsicherung eines Zuges (wie game.Train.Signals): die schwächste der Einheiten mit Führerstand oder Antrieb. */
function signalFact(us: UnitType[]): string {
  const cabs = us.filter((u) => u.kind !== 'car' && u.mode === 'rail');
  if (!cabs.length) return '';
  const rank = (u: UnitType) => (u.signal === 'etcs' ? 2 : u.signal === 'lzb' ? 1 : 0);
  return ['', 'LZB', 'ETCS'][Math.min(...cabs.map(rank))];
}

export function unitFacts(u: UnitType): string {
  return [
    `${u.length_m} m`,
    `${u.vmax_kmh} km/h`,
    u.kind !== 'car' && u.mode === 'rail' ? signalFact([u]) : '',
    tractionFact(u),
    u.seats || u.standing ? t('cat.places', { seats: u.seats ?? 0, standing: u.standing ?? 0 }) : '',
    u.cargo ? cargoFacts([u]) : '',
    eur(buyPrice(u.price)),
  ]
    .filter(Boolean)
    .join(' · ');
}

/** Verkehrsart einer Basis, bei Schmalspur mit Spurklasse (Meterspur / 750 mm). */
export function baseModeLabel(b: api.Base): string {
  const m = MODE_LABEL[b.mode] ?? b.mode;
  if (b.mode !== 'narrow_gauge') return m;
  const c = gaugeClass(b.gauge);
  return c === 'meter' ? t('cat.meterGauge', { mode: m }) : c === 'schmal' ? t('cat.gauge750', { mode: m }) : m;
}

/** Spurklasse wie network.GaugeClass im Server: Regelspur (auch Breitspur), Meterspur, Schmalspur (750 mm), Feldbahn. */
export function gaugeClass(gauge: string | undefined): string {
  const mm = parseInt((gauge ?? '').split(';')[0], 10);
  if (!(mm > 0)) return '';
  return mm >= 1350 ? 'regel' : mm >= 900 ? 'meter' : mm >= 700 ? 'schmal' : 'feld';
}

/** Passt ein Fahrzeug zur Spurweite (Basis bzw. Zug)? Ohne feste Spurweite passt es immer. */
export function fitsGauge(u: UnitType, gauge: string | undefined): boolean {
  const a = gaugeClass(u.gauge), b = gaugeClass(gauge);
  return !a || !b || a === b;
}

/** Passt eine Vorlage zu Verkehrsart und Spurweite? */
export function presetFits(p: { mode: string; units: string[] }, mode: string | undefined, gauge: string | undefined): boolean {
  return p.mode === mode && p.units.every((id) => { const u = catalog.get(id); return !u || fitsGauge(u, gauge); });
}

/** Grund, warum eine Zusammenstellung nicht von der Basis losfahren kann ("" = passt). Vorlagen kennt
 *  der Server direkt, eigene Züge gelten als unpassend, sobald ein Fahrzeug nicht passt. */
export function fitReason(fit: api.BaseFit | undefined, p: { id?: string; units: string[] }): string {
  if (!fit) return '';
  if (p.id && fit.presets[p.id] !== undefined) return fit.presets[p.id];
  for (const id of p.units) if (fit.units[id]) return fit.units[id];
  return '';
}

/** Katalog: Vorlagen (fertige Züge) und einzelne Fahrzeuge, filterbar – gemeinsam für Umbau und Kauf.
 *  fit: was an der Basis nicht fahren kann – ausgegraut mit Grund. */
export function catalogHTML(mode: string | undefined, gauge?: string, fit?: api.BaseFit): string {
  const list = units.filter((u) => u.mode === mode && fitsGauge(u, gauge));
  const tpl = presets.filter((p) => presetFits(p, mode, gauge));
  const makers = [...new Set([...list.map((u) => makerOf(u.name))])];
  // Hersteller-Filter aus einem anderen Katalog (andere Verkehrsart) gilt hier nicht – sonst blieb
  // die Liste leer, ohne dass ein Filter zu sehen war (bei nur einem Hersteller fehlt die Auswahl).
  if (catFilter.maker && (makers.length < 2 || !makers.includes(catFilter.maker))) catFilter.maker = '';
  const unitRows = list
    .map((u) => {
      const d = unitDir(u);
      const unfit = fit?.units[u.id] ?? '';
      const open = app.unlocked(u.unlock) && !unfit;
      const w = Math.min(110, u.length_m * 3);
      // gespiegelt wie in der Bildleiste: vorne ist links (die Zeichnungen schauen nach rechts)
      return `<li class="cat-row ${open ? '' : 'locked'}" data-cat data-search="${esc(u.name.toLowerCase())}" data-dir="${d.key}"
          data-maker="${makerOf(u.name)}" data-avail="${open ? 1 : 0}" data-power="${powerKey([u])}" data-freight="${freightKey([u], true)}">
        <span class="cat-img"><img src="${unitURL(u.image)}" alt="" style="transform:scaleX(-1);width:${w.toFixed(0)}px"></span>
        <span class="cat-main"><b>${app.unlocked(u.unlock) ? '' : '🔒 '}${esc(u.name)}</b> ${dirBadge(d.key, d.label, d.title)} ${powerBadge([u])}${historicBadge([u])}
          <br><span class="muted">${unitFacts(u)}</span>${unfit ? `<br><span class="warn">${t('cat.unfit', { reason: esc(unfit) })}</span>` : ''}</span>
        <span class="cat-add">${open
          ? `<button class="icon" data-add="front" data-add-id="${u.id}" title="${t('cat.addFront')}">◀ +</button>
             <button class="icon" data-add="back" data-add-id="${u.id}" title="${t('cat.addBack')}">+ ▶</button>`
          : `<span class="muted">${unfit ? t('cat.doesNotFit') : t('cat.locked')}</span>`}</span>
      </li>`;
    })
    .join('');
  const tplRows = tpl
    .map((p) => {
      const us = p.units.map((id) => catalog.get(id)).filter((u): u is UnitType => !!u);
      if (!us.length) return '';
      const d = trainDir(us);
      const unfit = fitReason(fit, p);
      const unlockedP = presetUnlocked(p);
      const open = unlockedP && !unfit;
      const seats = us.reduce((s, u) => s + (u.seats ?? 0), 0);
      const standing = us.reduce((s, u) => s + (u.standing ?? 0), 0);
      const length = us.reduce((s, u) => s + u.length_m, 0);
      return `<li class="cat-row ${open ? '' : 'locked'}" data-cat data-search="${esc(p.name.toLowerCase())}" data-dir="${d.key}"
          data-maker="${makerOf(us[0].name)}" data-avail="${open ? 1 : 0}" data-power="${powerKey(us)}" data-freight="${freightKey(us, false)}">
        <span class="cat-img">${stripHTML(p.units, false, Math.min(3, 108 / length))}</span>
        <span class="cat-main"><b>${unlockedP ? '' : '🔒 '}${esc(p.name)}</b> ${dirBadge(d.key, d.label)} ${powerBadge(us)}${historicBadge(us)}
          <br><span class="muted">${length.toFixed(0)} m · ${seats ? `${t('cat.places', { seats, standing })} · ` : ''}${eur(presetPrice(p))}</span>${unfit ? `<br><span class="warn">${t('cat.unfit', { reason: esc(unfit) })}</span>` : ''}</span>
        <span class="cat-add">${open ? `<button data-preset-use="${p.id}">${t('cat.use')}</button>` : `<span class="muted">${unfit ? t('cat.doesNotFit') : t('cat.locked')}</span>`}</span>
      </li>`;
    })
    .join('');
  const opt = (v: string, label: string, cur: string) => `<option value="${v}" ${v === cur ? 'selected' : ''}>${label}</option>`;
  return `<div class="catalog">
      <div class="cat-filter">
        <input type="search" data-cat-q placeholder="${t('cat.search')}" value="${esc(catFilter.q)}">
        <select data-cat-dir>${opt('', t('cat.allDirs'), catFilter.dir)}${opt('both', t('cat.double'), catFilter.dir)}${opt('one', t('cat.single'), catFilter.dir)}${opt('part', t('cat.carsParts'), catFilter.dir)}</select>
        ${makers.length > 1 ? `<select data-cat-maker>${opt('', t('cat.allMakers'), catFilter.maker)}${makers.map((m) => opt(m, m, catFilter.maker)).join('')}</select>` : ''}
        <select data-cat-power>${opt('', t('cat.allPower'), catFilter.power)}${opt('wire', t('cat.withWire'), catFilter.power)}${opt('free', t('cat.withoutWire'), catFilter.power)}</select>
        <label class="muted"><input type="checkbox" data-cat-open ${catFilter.onlyOpen ? 'checked' : ''}> ${t('cat.onlyAvail')}</label>
        <label class="muted"><input type="checkbox" data-cat-freight ${catFilter.freight ? 'checked' : ''}> ${t('cat.onlyFreight')}</label>
      </div>
      <div class="cat-scroll" data-keep-scroll="catalog">
        ${tplRows ? `<div class="cat-head">${t('cat.presets')}</div><ul class="cat-list">${tplRows}</ul>` : ''}
        <div class="cat-head">${t('cat.singleVehicles')}</div><ul class="cat-list">${unitRows}</ul>
        <p class="muted cat-empty" hidden>${t('cat.nothingFound')}</p>
      </div>
    </div>`;
}

/** Filter auf die Katalogzeilen anwenden (ohne neu zu zeichnen – das Suchfeld behält den Fokus). */
export function applyCatalogFilter() {
  const rows = document.getElementById('dialog')!.querySelectorAll<HTMLElement>('[data-cat]');
  const q = catFilter.q.trim().toLowerCase();
  let shown = 0;
  rows.forEach((el) => {
    const ok =
      (!q || el.dataset.search!.includes(q)) &&
      (!catFilter.dir || el.dataset.dir === catFilter.dir) &&
      (!catFilter.maker || el.dataset.maker === catFilter.maker) &&
      (!catFilter.onlyOpen || el.dataset.avail === '1') &&
      (!catFilter.power || !el.dataset.power || el.dataset.power === catFilter.power) &&
      (!catFilter.freight || el.dataset.freight === '1');
    el.hidden = !ok;
    if (ok) shown++;
  });
  document.getElementById('dialog')!.querySelectorAll<HTMLElement>('.cat-list').forEach((ul) => {
    const head = ul.previousElementSibling as HTMLElement | null;
    const any = [...ul.children].some((li) => !(li as HTMLElement).hidden);
    ul.hidden = !any;
    if (head?.classList.contains('cat-head')) head.hidden = !any;
  });
  const empty = document.getElementById('dialog')!.querySelector<HTMLElement>('.cat-empty');
  if (empty) empty.hidden = shown > 0 || rows.length === 0;
}

/** „Als Schnellauswahl speichern“ für die Zusammenstellung im Editor. */
export function cargoFacts(us: UnitType[]): string {
  const by = new Map<string, number>();
  for (const u of us) if (u.cargo) by.set(u.cargo, (by.get(u.cargo) ?? 0) + 1);
  if (!by.size) return '';
  const what = [...by].map(([c, n]) => {
    const loads = [...goods.values()].filter((g) => g.cargo === c).map((g) => g.name);
    return `${n}× ${api.CARGO_LABEL[c] ?? c}${loads.length ? ` (${loads.join(', ')})` : ''}`;
  });
  return t('cat.wagons', { list: what.join(', ') });
}

