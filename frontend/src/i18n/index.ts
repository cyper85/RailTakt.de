// Mehrsprachigkeit (docs/spielkonzept.md 11f): Sprache wählen, Texte übersetzen, Gebietsschema für Intl.
//
// Deutsch ist die Quellsprache (de.ts); jede weitere Sprache muss dieselben Schlüssel haben – sonst
// schlägt die Typprüfung fehl. Texte mit Namen oder Zahlen sind Vorlagen mit Platzhaltern {name}.
// Die Sprache steht beim Laden des Moduls fest; ein Wechsel lädt die Seite neu (die Oberfläche wird aus
// Template-Strings gebaut, auch in Konstanten).

import { de, type Key, type Msg } from './de';
import { en } from './en';

export type Lang = 'de' | 'en';
export type { Key };

interface LangInfo {
  locale: string; // für Intl (Zahlen, Datum, Mehrzahl)
  label: string; // Name der Sprache in ihr selbst
  ai: boolean; // von KI übersetzt, nicht von Muttersprachlern geprüft (Hinweis in der Oberfläche)
  ready: boolean; // fertig übersetzt: wird aus der Browsersprache gewählt und allen angeboten
}

export const LANGS: Record<Lang, LangInfo> = {
  de: { locale: 'de-DE', label: 'Deutsch', ai: false, ready: true },
  // Englisch: bis die Oberfläche übersetzt ist (Stufe 2) nur im Entwicklungsmodus wählbar.
  en: { locale: 'en-GB', label: 'English (UK)', ai: true, ready: false },
};

const DICTS: Record<Lang, Record<Key, Msg>> = { de, en };
const STORE_KEY = 'trainsim.lang';
const inBrowser = typeof window !== 'undefined';

const isLang = (s: unknown): s is Lang => typeof s === 'string' && s in LANGS;

/** Gespeicherte Wahl im Browser (null = keine). */
function stored(): Lang | null {
  if (!inBrowser) return null;
  try {
    const v = localStorage.getItem(STORE_KEY);
    return isLang(v) ? v : null;
  } catch {
    return null;
  }
}

/** Erste fertige Sprache aus den Browsersprachen, sonst Englisch bzw. (solange es nicht fertig ist) Deutsch. */
export function detectLang(browser: readonly string[]): Lang {
  for (const b of browser) {
    const l = b.toLowerCase().split('-')[0];
    if (isLang(l) && LANGS[l].ready) return l;
  }
  return LANGS.en.ready ? 'en' : 'de';
}

function initialLang(): Lang {
  // Ohne Browser (Tests unter Node) gilt die Quellsprache.
  if (!inBrowser) return 'de';
  return stored() ?? detectLang(navigator.languages?.length ? navigator.languages : [navigator.language ?? '']);
}

let current: Lang = initialLang();
if (typeof document !== 'undefined') document.documentElement.lang = LANGS[current].locale;

/** Aktuelle Sprache. */
export const lang = (): Lang => current;

/** Gebietsschema für Intl und toLocaleString. */
export const locale = (): string => LANGS[current].locale;

/** Sprache im Browser merken; true, wenn sie sich ändert (dann neu laden). */
export function rememberLang(l: Lang): boolean {
  try {
    if (inBrowser) localStorage.setItem(STORE_KEY, l);
  } catch {
    // ohne Speicher gilt die Wahl nur bis zum Neuladen
  }
  return l !== current;
}

/** Nur für Tests: Sprache ohne Neuladen umstellen. */
export function useLangForTest(l: Lang) {
  current = l;
}

/** Angebotene Sprachen; noch nicht fertige nur im Entwicklungsmodus oder wenn schon gewählt. */
export function offeredLangs(dev: boolean): Lang[] {
  return (Object.keys(LANGS) as Lang[]).filter((l) => LANGS[l].ready || dev || l === current);
}

const plurals = new Map<string, Intl.PluralRules>();

/** Gibt es den Schlüssel im Wörterbuch? (Meldungen vom Server kommen als Code, siehe msgText.) */
export const hasKey = (key: string): key is Key => key in de;

/** Text zum Schlüssel; {name} wird durch params.name ersetzt. Mehrzahlformen wählt params.n (bzw.
 *  params['#'], wenn n schon als formatierter Text übergeben wird, siehe msgText). */
export function t(key: Key, params?: Record<string, string | number>): string {
  const msg = DICTS[current][key] ?? de[key];
  let s: string;
  if (typeof msg === 'string') s = msg;
  else {
    const n = Number(params?.['#'] ?? params?.n ?? 0);
    let pr = plurals.get(locale());
    if (!pr) plurals.set(locale(), (pr = new Intl.PluralRules(locale())));
    s = msg[pr.select(n)] ?? msg.other;
  }
  if (!params) return s;
  return s.replace(/\{(\w+)\}/g, (all, name: string) => (name in params ? String(params[name]) : all));
}

/** Statische Seiten je Sprache (docs/spielkonzept.md 11f: Deutsch unter den bisherigen Adressen, Englisch
 *  unter /en/). Impressum gibt es nur auf Deutsch. */
const PAGES: Record<Lang, Record<'help' | 'news' | 'privacy' | 'imprint' | 'home', string>> = {
  de: { help: '/hilfe.html', news: '/neuigkeiten.html', privacy: '/datenschutz.html', imprint: '/impressum.html', home: '/' },
  en: { help: '/en/help.html', news: '/en/news.html', privacy: '/en/privacy.html', imprint: '/impressum.html', home: '/en/' },
};

/** Adresse einer statischen Seite in der aktuellen Sprache, optional mit Anker. */
export const pageURL = (page: keyof (typeof PAGES)['de'], anchor?: string) => PAGES[current][page] + (anchor ? `#${anchor}` : '');
