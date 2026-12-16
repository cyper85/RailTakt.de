// Fahrzeugkatalog in der Oberfläche: Einheiten, Vorlagen und Waren (vom Server, einmal beim Start),
// Bildleiste und Kennzahlen eines Zuges, Fahrtrichtungs- und Antriebssymbole, Spurklassen und der
// filterbare Katalog im Kauf- und Umbaufenster.
import * as api from './api';
import type { Preset, UnitType } from './api';
import { app } from './app';
import { esc, eur } from './format';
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
  for (const g of cat.goods ?? []) goods.set(g.id, g);
}

export const MODE_LABEL: Record<string, string> = { rail: 'Eisenbahn', tram: 'Straßenbahn', narrow_gauge: 'Schmalspur', subway: 'U-Bahn' };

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
          <button class="icon" data-unit-move="${i}:-1" title="nach vorne">◀</button>
          <button class="icon" data-unit-move="${i}:1" title="nach hinten">▶</button>
          <button class="icon" data-unit-remove="${i}" title="abhängen">✕</button></span></span>`);
  }
  return `<div class="strip" title="Fahrtrichtung ← (vorne ist links)">${parts.join('')}</div>`;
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
    `${(power / mass).toFixed(1)} kW/t`,
    seats ? `${seats} Sitz-${standing ? ` + ${standing} Steh` : ''}plätze` : '',
    cargoFacts(us),
    `Neupreis ${eur(price * 100)}`,
    electric ? 'braucht Fahrdraht' : '',
    battery ? `Akku: höchstens ${range} km am Stück ohne Fahrdraht` : '',
    powered.some((u) => u.traction === 'dual') ? 'Zweikraft: fährt auch ohne Fahrdraht' : '',
    isHistoric(us)
      ? 'historischer Zug: doppelte Betriebskosten, steigert das Ansehen'
      : us.some((u) => u.historic)
        ? `nicht komplett historisch (${us.filter((u) => !u.historic).map((u) => u.name).filter((v, i, a) => a.indexOf(v) === i).join(', ')}) – zählt als normaler Zug`
        : '',
    powered.length && powered.every((u) => u.systems?.includes(';')) ? `${multiName(powered[0].systems)}: ${systemsPair(powered[0].systems)}` : '',
    powered.length ? '' : '⚠ ohne Antrieb',
  ].filter(Boolean);
  const hint =
    d.key === 'both'
      ? 'Führerstand an beiden Zugenden – wendet überall, wo das Gleis es erlaubt'
      : us[0].mode === 'tram'
        ? 'Kein Führerstand am Zugende – wendet nur in Wendeschleifen (oder hinten einen Zweirichtungswagen anhängen)'
        : 'Ohne Führerstand am Zugende: wenden durch Umsetzen der Lok (nur im Bahnhofsbereich) oder geschoben als Rangierfahrt – höchstens 25 km/h und 3 km, nur auf Nebengleisen und in Bahnhöfen (z. B. in ein Anschlussgleis)';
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
export const makerOf = (name: string) => MAKERS.find((m) => name.startsWith(m)) ?? MAKERS.find((m) => name.includes(m)) ?? 'Sonstige';

/** Fahrtrichtung einer Einheit: both = Zweirichtung, one = Einrichtung, part = ohne Führerstand. */
export function unitDir(u: UnitType): { key: 'both' | 'one' | 'part'; label: string; title: string } {
  if (u.kind === 'car') {
    return { key: 'part', label: u.mode === 'tram' ? 'Beiwagen' : 'Wagen', title: 'ohne Führerstand und Antrieb' };
  }
  if (u.part === 'kopf') return { key: 'part', label: 'Kopfteil', title: 'vorderes Teil eines Gelenkfahrzeugs, mit Führerstand – dahinter Mittelteile und ein Endteil' };
  if (u.part === 'mitte') return { key: 'part', label: 'Mittelteil', title: 'zwischen Kopf- und Endteil' };
  if (u.part === 'ende') {
    return u.cab_ends
      ? { key: 'one', label: 'Endteil → Einrichtung', title: 'ohne Führerstand: mehr Sitzplätze, günstiger – das Fahrzeug wendet nur in Wendeschleifen' }
      : { key: 'both', label: 'Endteil ↔ Zweirichtung', title: 'mit Führerstand: wendet überall, kostet aber Sitzplätze und mehr Geld' };
  }
  if (u.kind === 'control') return { key: 'both', label: 'Steuerwagen', title: 'Führerstand für den Wendezug' };
  if (u.kind === 'loco') return { key: 'both', label: 'Lok', title: 'Führerstände an beiden Enden' };
  if (u.cab_ends === 'none') return { key: 'part', label: 'Teil ohne Führerstand', title: 'z. B. hintere Hälfte eines Gelenkwagens' };
  if (u.cab_ends === 'front') return { key: 'one', label: '→ Einrichtung', title: 'nur vorn ein Führerstand – wendet allein nur in Wendeschleifen' };
  return { key: 'both', label: '↔ Zweirichtung', title: 'Führerstände an beiden Enden – wendet überall, wo das Gleis es erlaubt' };
}

/** Fahrtrichtung eines ganzen Zuges. */
export function trainDir(us: UnitType[]): { key: 'both' | 'one'; label: string } {
  const cab = us.length > 0 && us[0].kind !== 'car' && us[0].cab_ends !== 'none' && us[us.length - 1].kind !== 'car' && !us[us.length - 1].cab_ends;
  if (us[0]?.mode === 'tram') return cab ? { key: 'both', label: '↔ wendefähig' } : { key: 'one', label: '→ nur Wendeschleifen' };
  return cab ? { key: 'both', label: '↔ Wendezug' } : { key: 'one', label: '→ Lok setzt um oder schiebt' };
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
    return `<span class="badge hist" title="${us.length > 1 ? 'Nostalgiezug' : 'Nostalgiefahrzeug'}: steigert das Ansehen und zieht Ausflügler an – ohne Betriebszuschlag; nur wenn der ganze Zug historisch ist">nostalgisch</span>`;
  if (isHistoric(us))
    return `<span class="badge hist" title="${us.length > 1 ? 'Historischer Zug' : 'Historisches Fahrzeug'}: doppelte Betriebskosten (Zuschlag in Höhe der Trassengebühr, doppelter Verschleiß), steigert das Ansehen – nur wenn der ganze Zug historisch ist">historisch</span>`;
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
  if (tr.has('dual')) [icon, title] = ['⚡⛽', 'Zweikraft: unter Fahrdraht elektrisch, sonst Diesel – fährt überall'];
  else if (tr.has('diesel') && tr.size === 1) [icon, title] = ['⛽', 'Diesel – braucht keinen Fahrdraht'];
  else if (tr.has('steam') && tr.size === 1) [icon, title] = ['♨', 'Dampf – braucht keinen Fahrdraht'];
  else if (tr.has('diesel') || tr.has('steam')) [icon, title] = ['⛽', 'mit Diesel- bzw. Dampfantrieb – braucht keinen Fahrdraht'];
  else if (tr.has('battery')) {
    const km = Math.min(...powered.filter((u) => u.traction === 'battery').map((u) => u.battery_km ?? 0));
    [icon, title] = ['🔋', `Akku – höchstens ${km} km am Stück ohne Fahrdraht${two}`];
  } else if (rail) [icon, title] = ['⚡', `braucht eine ${railSystemLabel(powered[0].systems ?? '')}`];
  else if (dcMain) [icon, title] = ['⚡', `braucht Fahrdraht mit ${systemLabel(powered[0].systems ?? '')}`];
  else [icon, title] = ['⚡', `braucht Fahrdraht${two}`];
  return { icon, title };
}

/** Antrieb in Worten (nur, wo er für die Strecke zählt: Zweikraft, Akku, Zweisystem, Stadtbahn). */
export function tractionFact(u: UnitType): string {
  const parts: string[] = [];
  if (u.traction === 'dual') parts.push('Zweikraft (Fahrdraht + Diesel)');
  if (u.traction === 'battery') parts.push(`Akku${u.battery_km ? ` bis ${u.battery_km} km ohne Fahrdraht` : ''}`);
  if (u.systems?.includes(';')) parts.push(`${multiName(u.systems)} (${systemsPair(u.systems)})`);
  else if (u.systems?.startsWith('rail_')) parts.push(railSystemLabel(u.systems));
  if (u.mode === 'subway' && u.width_m) parts.push(`${u.width_m.toFixed(2).replace('.', ',')} m breit`);
  if (u.mode === 'tram' && u.railways.includes('rail')) parts.push('auch auf Eisenbahngleisen');
  return parts.join(', ');
}

/** Ein Stromsystem in Worten (wie network.PowerNames im Server, kurz). */
export function systemLabel(sys: string): string {
  if (sys.startsWith('rail_')) return 'Stromschiene';
  return { ac: 'Bahnstrom', dc: 'Straßenbahnstrom', dc_1500: 'Gleichstrom 1,5 kV', dc_3000: 'Gleichstrom 3 kV' }[sys] ?? sys;
}

/** Die Systeme eines Zwei- bzw. Mehrsystemfahrzeugs in Worten. */
const systemsPair = (sys: string | undefined) => {
  const names = (sys ?? '').split(';').map(systemLabel).filter((v, i, a) => a.indexOf(v) === i);
  return names.length > 1 ? `${names.slice(0, -1).join(', ')} und ${names.at(-1)}` : names.join('');
};

/** „Zweisystem“ bzw. „Mehrsystem“ (ab drei Systemen). */
const multiName = (sys: string | undefined) => ((sys ?? '').split(';').length > 2 ? 'Mehrsystem' : 'Zweisystem');

/** Stromschiene in Worten, z. B. „Stromschiene 750 V von unten“ (wie network.PowerName im Server). */
export function railSystemLabel(sys: string): string {
  const [, contact, volt] = sys.split('_');
  const where = { top: ' von oben', side: ' seitlich', bottom: ' von unten' }[contact] ?? '';
  return `Stromschiene ${volt} V${where}`;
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
    u.seats || u.standing ? `${u.seats ?? 0} + ${u.standing ?? 0} Plätze` : '',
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
  return c === 'meter' ? `${m} (Meterspur)` : c === 'schmal' ? `${m} (750 mm)` : m;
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
          <br><span class="muted">${unitFacts(u)}</span>${unfit ? `<br><span class="warn">⛔ fährt hier nicht: ${esc(unfit)}</span>` : ''}</span>
        <span class="cat-add">${open
          ? `<button class="icon" data-add="front" data-add-id="${u.id}" title="vorne anhängen">◀ +</button>
             <button class="icon" data-add="back" data-add-id="${u.id}" title="hinten anhängen">+ ▶</button>`
          : `<span class="muted">${unfit ? 'passt nicht' : 'gesperrt'}</span>`}</span>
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
          <br><span class="muted">${length.toFixed(0)} m · ${seats ? `${seats} + ${standing} Plätze · ` : ''}${eur(presetPrice(p))}</span>${unfit ? `<br><span class="warn">⛔ fährt hier nicht: ${esc(unfit)}</span>` : ''}</span>
        <span class="cat-add">${open ? `<button data-preset-use="${p.id}">übernehmen</button>` : `<span class="muted">${unfit ? 'passt nicht' : 'gesperrt'}</span>`}</span>
      </li>`;
    })
    .join('');
  const opt = (v: string, label: string, cur: string) => `<option value="${v}" ${v === cur ? 'selected' : ''}>${label}</option>`;
  return `<div class="catalog">
      <div class="cat-filter">
        <input type="search" data-cat-q placeholder="Suchen …" value="${esc(catFilter.q)}">
        <select data-cat-dir>${opt('', 'alle Richtungen', catFilter.dir)}${opt('both', '↔ Zweirichtung', catFilter.dir)}${opt('one', '→ Einrichtung', catFilter.dir)}${opt('part', 'Wagen & Teile', catFilter.dir)}</select>
        ${makers.length > 1 ? `<select data-cat-maker>${opt('', 'alle Hersteller', catFilter.maker)}${makers.map((m) => opt(m, m, catFilter.maker)).join('')}</select>` : ''}
        <select data-cat-power>${opt('', 'alle Antriebe', catFilter.power)}${opt('wire', '⚡ mit Fahrdraht', catFilter.power)}${opt('free', 'ohne Fahrdraht', catFilter.power)}</select>
        <label class="muted"><input type="checkbox" data-cat-open ${catFilter.onlyOpen ? 'checked' : ''}> nur verfügbare</label>
        <label class="muted"><input type="checkbox" data-cat-freight ${catFilter.freight ? 'checked' : ''}> nur Güterzüge</label>
      </div>
      <div class="cat-scroll" data-keep-scroll="catalog">
        ${tplRows ? `<div class="cat-head">Vorlagen – ganzer Zug</div><ul class="cat-list">${tplRows}</ul>` : ''}
        <div class="cat-head">Einzelne Fahrzeuge</div><ul class="cat-list">${unitRows}</ul>
        <p class="muted cat-empty" hidden>Nichts gefunden – Filter anpassen.</p>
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
  return `Güterwagen: ${what.join(', ')}`;
}

