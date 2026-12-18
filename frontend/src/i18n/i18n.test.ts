import { afterEach, describe, expect, it } from 'vitest';
import { de, type Key, type Msg } from './de';
import { en } from './en';
import { detectLang, LANGS, t, useLangForTest, type Lang } from './index';
import { eur, eurShort, pct, WEEKDAYS } from '../format';

// Vollständigkeit der Schlüssel prüft schon die Typprüfung (Record<Key, Msg>); hier: gleiche Platzhalter
// und gültige Mehrzahlformen in jeder Sprache.
const DICTS: Record<Lang, Record<Key, Msg>> = { de, en };

const forms = (m: Msg) => (typeof m === 'string' ? [m] : Object.values(m).filter((v): v is string => !!v));
const placeholders = (m: Msg) => new Set(forms(m).flatMap((s) => [...s.matchAll(/\{(\w+)\}/g)].map((x) => x[1])));

describe('Wörterbücher', () => {
  for (const l of Object.keys(LANGS) as Lang[]) {
    it(`${l}: dieselben Schlüssel und Platzhalter wie Deutsch`, () => {
      expect(Object.keys(DICTS[l]).sort()).toEqual(Object.keys(de).sort());
      for (const k of Object.keys(de) as Key[]) expect(placeholders(DICTS[l][k]), k).toEqual(placeholders(de[k]));
    });
    it(`${l}: Mehrzahlformen passen zur Sprache`, () => {
      const cats = new Set<string>(new Intl.PluralRules(LANGS[l].locale).resolvedOptions().pluralCategories);
      for (const [k, m] of Object.entries(DICTS[l])) {
        if (typeof m === 'string') continue;
        for (const c of Object.keys(m)) expect(cats.has(c), `${k}: ${c}`).toBe(true);
      }
    });
  }
});

describe('t', () => {
  afterEach(() => useLangForTest('de'));

  it('Quellsprache ohne Browser', () => {
    expect(t('fmt.close')).toBe('Schließen');
    expect(WEEKDAYS[0]).toBe('Mo');
  });

  it('ersetzt Platzhalter, unbekannte bleiben stehen', () => {
    expect(t('fmt.pct', { n: 42 })).toBe('42 %');
    expect(t('fmt.pct')).toBe('{n} %');
  });

  it('Englisch', () => {
    useLangForTest('en');
    expect(t('fmt.close')).toBe('Close');
    expect(pct(0.42)).toBe('42%');
    expect(eur(4127025500)).toBe('€41,270,255');
    expect(eurShort(9100000)).toBe('€91k');
    expect(eurShort(-210000000)).toBe('-€2.1m');
  });

  it('Deutsch', () => {
    expect(eur(4127025500).replace(/\s/g, ' ')).toBe('41.270.255 €');
    expect(eurShort(9100000)).toBe('91 T€');
    expect(eurShort(-210000000)).toBe('-2,1 Mio €');
  });
});

describe('detectLang', () => {
  it('nimmt nur fertige Sprachen', () => {
    expect(detectLang(['de-AT', 'en'])).toBe('de');
    expect(detectLang(['fr-FR'])).toBe(LANGS.en.ready ? 'en' : 'de');
    expect(detectLang(['en-US'])).toBe(LANGS.en.ready ? 'en' : 'de');
  });
});

describe('Server-Meldungen', () => {
  afterEach(() => useLangForTest('de'));
  const body = JSON.stringify({
    error: { code: 'err.noMoney', params: { what: { code: 'lg.buy', params: { name: 'Zug 1' } }, price: { eur: 123456 } } },
    notes: [{ code: 'route.noteEtcs', params: { lines: { list: ['SFS', { code: 'route.unnamed' }] } } }],
    plain: { code: 'x' , other: 1 },
  });
  it('werden beim Einlesen zum Text in der Spielersprache', async () => {
    const { msgReviver } = await import('../format');
    useLangForTest('en');
    const r = JSON.parse(body, msgReviver);
    expect(r.error).toBe(`Not enough money: Purchase Zug 1 costs ${eur(123456)}.`);
    expect(r.notes[0]).toContain('ETCS only (SFS, unnamed)');
    expect(r.plain).toEqual({ code: 'x', other: 1 }); // kein Meldungsobjekt
  });
  it('übersetzen Güter, Ladestellen und erzeugte Namen, Eigennamen bleiben', async () => {
    const { msgReviver } = await import('../format');
    useLangForTest('en');
    const r = JSON.parse(
      JSON.stringify({
        offer: { good: 'kohle', good_name: 'Kohle', to_name: 'Übergabe Salzburg Hbf' },
        customer: { name: 'Leuna', category: 'chemie', label: 'Chemiewerk' },
        halts: ['Erfurt Hbf', 'Betriebshalt Neudietendorf', 'Betriebshalt'],
      }),
      msgReviver,
    );
    expect(r.offer).toEqual({ good: 'kohle', good_name: 'Coal', to_name: 'Exchange Salzburg Hbf' });
    expect(r.customer.label).toBe('Chemical plant');
    expect(r.halts).toEqual(['Erfurt Hbf', 'Operational stop Neudietendorf', 'Operational stop']);
  });
  it('Klartext und unbekannte Codes bleiben stehen', async () => {
    const { msgText } = await import('../format');
    expect(msgText({ code: 'err.text', params: { text: 'alt' } })).toBe('alt');
    expect(msgText({ code: 'gibt.es.nicht' })).toBe('gibt.es.nicht');
    expect(msgText('alter Text')).toBe('alter Text');
  });
});
