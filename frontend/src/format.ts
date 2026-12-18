// Gemeinsame Formatierung der Oberfläche (Texte, Geld, Zahlen, Strecken, Zeiten). Geld immer in ganzen Euro,
// Schreibweise nach der Spielersprache (i18n).

import { locale, t } from './i18n';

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

/** Dezimalzahl mit fester Zahl Nachkommastellen in der Schreibweise der Sprache: „1,5“ (en: „1.5“). */
export const dec = (n: number, digits: number) =>
  n.toLocaleString(locale(), { minimumFractionDigits: digits, maximumFractionDigits: digits });
