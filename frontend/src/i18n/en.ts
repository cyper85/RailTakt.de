// Texte auf Englisch (UK), von KI aus dem Deutschen übersetzt (de.ts ist die Quelle, Glossar in
// docs/spielkonzept.md 11f). Fehlt ein Schlüssel oder ist einer zu viel, schlägt die Typprüfung fehl.

import type { Key, Msg } from './de';

export const en: Record<Key, Msg> = {
  'fmt.eurThousand': '€{n}k',
  'fmt.eurMillion': '€{n}m',
  'fmt.numThousand': '{n}k',
  'fmt.pct': '{n}%',
  'fmt.weekdays': 'Mon,Tue,Wed,Thu,Fri,Sat,Sun',
  'fmt.close': 'Close',

  'lang.heading': 'Language',
  'lang.choose': 'Interface language',
  'lang.aiNotice': 'This translation was made by AI and has not been checked by a native speaker.',
  'lang.unfinished': '(translation in progress)',
};
