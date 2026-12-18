// Texte auf Deutsch – Quellsprache (docs/spielkonzept.md 11f). Neue Texte zuerst hier, dann in allen
// anderen Sprachen (en.ts); Fachbegriffe nach dem Glossar in 11f.
//
// Schlüssel: Bereich.Name. Platzhalter {name}; Mehrzahl als { one, other } (Auswahl über params.n,
// Kategorien nach Intl.PluralRules – andere Sprachen brauchen ggf. few/many).

export type Msg = string | ({ other: string } & Partial<Record<Intl.LDMLPluralRule, string>>);

export const de = {
  // Formatierung (format.ts)
  'fmt.eurThousand': '{n} T€',
  'fmt.eurMillion': '{n} Mio €',
  'fmt.numThousand': '{n} T',
  'fmt.pct': '{n} %',
  'fmt.weekdays': 'Mo,Di,Mi,Do,Fr,Sa,So',
  'fmt.close': 'Schließen',

  // Sprachwahl
  'lang.heading': 'Sprache',
  'lang.choose': 'Sprache der Oberfläche',
  'lang.aiNotice': '',
  'lang.unfinished': '(Übersetzung in Arbeit)',
} satisfies Record<string, Msg>;

export type Key = keyof typeof de;
