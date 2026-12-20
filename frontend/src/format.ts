// Gemeinsame Formatierung der Oberfläche (Texte, Geld, Zahlen, Strecken, Zeiten). Geld immer in ganzen Euro,
// Schreibweise nach der Spielersprache (i18n).

import { hasKey, lang, locale, t } from './i18n';

/** HTML-Sonderzeichen maskieren (für Text in Template-Strings). */
export const esc = (s: string) =>
  s.replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c]!);

/** Geld (Cent) in ganzen Euro: „41.270.255 €“ (en: „€41,270,255“). */
export const eur = (cents: number) => eurFormat().format(Math.round(cents / 100));

let eurFmt: [string, Intl.NumberFormat] | null = null;
function eurFormat(): Intl.NumberFormat {
  if (eurFmt?.[0] !== locale())
    eurFmt = [locale(), new Intl.NumberFormat(locale(), { style: 'currency', currency: 'EUR', minimumFractionDigits: 0, maximumFractionDigits: 0 })];
  return eurFmt[1];
}

/** Kurz für Achsen: „850 €“, „91 T€“, „2,1 Mio €“ (en: „€850“, „€91k“, „€2.1m“). */
export const eurShort = (cents: number) => {
  const e = cents / 100;
  const a = Math.abs(e);
  const sign = e < 0 ? '-' : '';
  if (a >= 1e6) return sign + t('fmt.eurMillion', { n: (a / 1e6).toLocaleString(locale(), { maximumFractionDigits: 1 }) });
  if (a >= 1e4) return sign + t('fmt.eurThousand', { n: Math.round(a / 1000).toLocaleString(locale()) });
  return eur(cents);
};

/** Ganze Zahl mit Tausendertrennzeichen. */
export const num = (n: number) => Math.round(n).toLocaleString(locale());

/** Kurz für Achsen: „12.092“ → „12 T“ (en: „12k“). */
export const numShort = (n: number) => (n >= 1e4 ? t('fmt.numThousand', { n: Math.round(n / 1000).toLocaleString(locale()) }) : num(n));

/** Anteil (0…1) in Prozent: „42 %“ (en: „42%“). */
export const pct = (x: number) => t('fmt.pct', { n: Math.round(x * 100) });

/** Strecke (m) in km mit einer Nachkommastelle: „12,3 km“. */
export const km = (m: number) => `${(m / 1000).toLocaleString(locale(), { maximumFractionDigits: 1, minimumFractionDigits: 1 })} km`;

/** Restzeit (s): „45 s“ bzw. „3 min 07 s“. */
export const duration = (s: number) => (s < 60 ? `${Math.ceil(s)} s` : `${Math.floor(s / 60)} min ${String(Math.floor(s % 60)).padStart(2, '0')} s`);

/** Kopfzeile eines Fensters: Titel (HTML, schon maskiert), optional eine graue Unterzeile, rechts ✕.
 *  close: Datenattribut des Schließknopfs. */
export function dialogHead(title: string, sub?: string, close = 'data-dialog-close', closeTitle = t('fmt.close')): string {
  return `<div class="dialog-head"><div><b>${title}</b>${sub ? `<br><span class="muted">${sub}</span>` : ''}</div>
      <button class="icon" ${close} title="${closeTitle}">✕</button></div>`;
}

/** Minuten als Dauer: „20 min“, „8 h“, „1 h 30 min“ (für Takt und Versatz eines Umlaufs). */
export function hoursMinutes(min: number): string {
  const h = Math.floor(min / 60);
  const m = Math.round(min % 60);
  if (!h) return `${m} min`;
  return m ? `${h} h ${m} min` : `${h} h`;
}

/** Wochentage, Montag zuerst (Spieltag 0 ist ein Montag). */
export const WEEKDAYS = t('fmt.weekdays').split(',');

/** Spielzeit (Spielsekunden) als Wochentag und Uhrzeit: „Mo 07:30“. */
export function clockAt(t: number): string {
  const day = Math.floor(t / 86400);
  const sec = t - day * 86400;
  return `${WEEKDAYS[((day % 7) + 7) % 7]} ${String(Math.floor(sec / 3600)).padStart(2, '0')}:${String(Math.floor((sec % 3600) / 60)).padStart(2, '0')}`;
}

/** Spieluhr: Spielzeit und Browserzeit eines Messpunkts (main.ts setzt sie mit jedem /api/me). Die
 *  Spielzeit ist eine feste Umrechnung der echten Zeit (game.GameTime: GameSpeed-mal so schnell). */
let gameAnchor = { game: 0, real: 0, speed: 4 };
export function setGameAnchor(game: number, real: number, speed: number) {
  gameAnchor = { game, real, speed };
}

/** Spielzeit (Spielsekunden) zu einem echten Zeitpunkt (ms seit 1970). */
export const gameTimeAt = (ms: number) => gameAnchor.game + ((ms - gameAnchor.real) / 1000) * gameAnchor.speed;

/** Echter Zeitpunkt (Zeitstempel vom Server oder ms) als Spieluhr „Mo 07:30“. Absolute Zeitangaben
 *  zeigt das Spiel immer in Spielzeit (docs/spielkonzept.md, Spielzeit). */
export const gameClockAt = (at: string | number) => clockAt(gameTimeAt(typeof at === 'string' ? Date.parse(at) : at));

/** Dezimalzahl mit fester Zahl Nachkommastellen in der Schreibweise der Sprache: „1,5“ (en: „1.5“). */
export const dec = (n: number, digits: number) =>
  n.toLocaleString(locale(), { minimumFractionDigits: digits, maximumFractionDigits: digits });

/** Meldung vom Server: Code aus dem Wörterbuch mit Parametern (internal/msg). */
export interface Msg {
  code: string;
  params?: Record<string, MsgParam>;
}
export type MsgParam = string | number | { eur: number } | { hm: number } | { gt: number } | { dec: number; d: number } | { list: MsgParam[] } | Msg;

function paramText(v: MsgParam): string {
  if (typeof v === 'number') return v.toLocaleString(locale(), { maximumFractionDigits: 2 });
  if (typeof v === 'string') return v;
  if ('eur' in v) return eur(v.eur);
  if ('hm' in v) return hoursMinutes(v.hm);
  if ('gt' in v) return clockAt(v.gt);
  if ('dec' in v) return dec(v.dec, v.d);
  if ('list' in v) return v.list.map(paramText).join(', ');
  return msgText(v);
}

/** msgReviver für JSON.parse: Jede Server-Meldung ({code, params}) wird beim Einlesen zum Text in der
 * Spielersprache – Felder wie error, problem, notes oder News-Titel kommen so als fertige Texte an. */
export function msgReviver(_key: string, v: unknown): unknown {
  if (typeof v === 'string') return lang() === 'de' ? v : serverName(v);
  if (v && typeof v === 'object' && !Array.isArray(v)) {
    if (typeof (v as Msg).code === 'string') {
      const keys = Object.keys(v);
      if (keys.every((k) => k === 'code' || k === 'params')) return msgText(v as Msg);
    }
    // Güter und Arten der Ladestellen kommen mit ID: Bezeichnung in der Spielersprache
    const o = v as Record<string, unknown>;
    if (typeof o.good === 'string' && typeof o.good_name === 'string') o.good_name = goodName(o.good, o.good_name);
    if (typeof o.category === 'string' && typeof o.label === 'string') {
      const k = `fcat.${o.category}`;
      if (hasKey(k)) o.label = t(k);
    }
  }
  return v;
}

/** Name einer Ware in der Spielersprache (good.<id>), sonst der Name vom Server. */
export function goodName(id: string, name: string): string {
  const k = `good.${id}`;
  return hasKey(k) ? t(k) : name;
}

// Vom Server zusammengesetzte Namen: „Übergabe <Bahnhof>“ (Übergabepunkt im Güterverkehr),
// „Betriebshalt <Bahnhofsbereich>“. Eigennamen bleiben, der Zusatz kommt aus dem Wörterbuch.
const HANDOVER = /^Übergabe (.+)$/;
const OP_HALT = /^Betriebshalt(?: (.+))?$/;

/** Erzeugter Name vom Server in der Spielersprache; jeder andere Text bleibt, wie er ist. */
export function serverName(s: string): string {
  let m = HANDOVER.exec(s);
  if (m) return t('name.handover', { name: m[1] });
  m = OP_HALT.exec(s);
  if (m) return m[1] ? t('name.opHaltZone', { zone: m[1] }) : t('name.opHalt');
  return s;
}

/** Text einer Meldung in der Spielersprache: Geld, Dauer und Zahlen formatiert, verschachtelte Meldungen
 *  eingesetzt. Ein Text (alte Einträge, Antworten ohne Code) bleibt, wie er ist. Ergebnis ist reiner Text. */
export function msgText(m: Msg | string | null | undefined): string {
  if (!m) return '';
  if (typeof m === 'string') return m;
  const ps: Record<string, string | number> = {};
  for (const [k, v] of Object.entries(m.params ?? {})) {
    ps[k] = paramText(v);
    if (k === 'n' && typeof v === 'number') ps['#'] = v; // Mehrzahl nach der Zahl, nicht nach dem Text
  }
  if (m.code === 'err.text') return String(ps.text ?? '');
  return hasKey(m.code) ? t(m.code, ps) : m.code;
}
