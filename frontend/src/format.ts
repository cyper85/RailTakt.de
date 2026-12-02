// Gemeinsame Formatierung der Oberfläche (Texte, Geld, Zahlen, Strecken, Zeiten). Geld immer in ganzen Euro.

/** HTML-Sonderzeichen maskieren (für Text in Template-Strings). */
export const esc = (s: string) =>
  s.replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c]!);

/** Geld (Cent) in ganzen Euro: „41.270.255 €“. */
export const eur = (cents: number) => `${Math.round(cents / 100).toLocaleString('de-DE')} €`;

/** Kurz für Achsen: „850 €“, „91 T€“, „2,1 Mio €“. */
export const eurShort = (cents: number) => {
  const e = cents / 100;
  if (Math.abs(e) >= 1e6) return `${(e / 1e6).toLocaleString('de-DE', { maximumFractionDigits: 1 })} Mio €`;
  if (Math.abs(e) >= 1e4) return `${Math.round(e / 1000).toLocaleString('de-DE')} T€`;
  return `${Math.round(e).toLocaleString('de-DE')} €`;
};

/** Ganze Zahl mit Tausenderpunkten. */
export const num = (n: number) => Math.round(n).toLocaleString('de-DE');

/** Kurz für Achsen: „12.092“ → „12 T“. */
export const numShort = (n: number) => (n >= 1e4 ? `${Math.round(n / 1000).toLocaleString('de-DE')} T` : num(n));

/** Anteil (0…1) in Prozent: „42 %“. */
export const pct = (x: number) => `${Math.round(x * 100)} %`;

/** Strecke (m) in km mit einer Nachkommastelle: „12,3 km“. */
export const km = (m: number) => `${(m / 1000).toLocaleString('de-DE', { maximumFractionDigits: 1, minimumFractionDigits: 1 })} km`;

/** Restzeit (s): „45 s“ bzw. „3 min 07 s“. */
export const duration = (s: number) => (s < 60 ? `${Math.ceil(s)} s` : `${Math.floor(s / 60)} min ${String(Math.floor(s % 60)).padStart(2, '0')} s`);

/** Kopfzeile eines Fensters: Titel (HTML, schon maskiert), optional eine graue Unterzeile, rechts ✕.
 *  close: Datenattribut des Schließknopfs. */
export function dialogHead(title: string, sub?: string, close = 'data-dialog-close', closeTitle = 'Schließen'): string {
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
export const WEEKDAYS = ['Mo', 'Di', 'Mi', 'Do', 'Fr', 'Sa', 'So'];
