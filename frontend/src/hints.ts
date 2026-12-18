// Hinweise beim ersten Mal: kurze Erklärungen, die einmal erscheinen, wenn man etwas zum ersten Mal
// sieht (Takt-Reiter, Bahnhofsbereich im Planer, erster Ausfall …). Gezeigt wird immer nur einer,
// „Verstanden“ merkt ihn sich auf dem Server (Schlüssel in game.player.hints, "*" = keine mehr).
import { esc } from './format';
import { pageURL, t } from './i18n';

/** Was der Browser gerade weiß – daraus entscheidet sich, welcher Hinweis passt. */
export interface HintContext {
  tab: string;
  planning: boolean; // Zuglauf in Planung
  inZone: boolean; // … und die Spitze steht in einem Bahnhofsbereich
  editing: boolean; // Zug-Editor (Kauf/Umbau) offen
  broken: number; // eigene liegengebliebene Züge
  waiting: boolean; // ein eigener Zug wartet planmäßig auf einen anderen
  unlocked: string[];
  money: number; // Cent
  hasBases: boolean;
  tutorial: boolean; // Tutorial „Erste Schritte“ läuft
}

type HintId = 'breakdown' | 'waiting' | 'zone' | 'planner' | 'editor' | 'taktUnlocked' | 'takt' | 'stats' | 'freight' | 'moneyLow';

interface Hint {
  key: string;
  i18n: HintId; // Texte: hint.<i18n>.title / .text
  help: string; // Anker auf /hilfe.html
  when: (c: HintContext) => boolean;
  /** Auch zeigen, während das Tutorial läuft (sonst doppelt erklärt). */
  withTutorial?: boolean;
}

// Reihenfolge = Vorrang: Dringendes zuerst.
const HINTS: Hint[] = [
  {
    key: 'breakdown',
    i18n: 'breakdown',
    help: 'stoerungen',
    when: (c) => c.broken > 0,
    withTutorial: true,
  },
  {
    key: 'waiting',
    i18n: 'waiting',
    help: 'fahren',
    when: (c) => c.waiting,
    withTutorial: true,
  },
  {
    key: 'zone',
    i18n: 'zone',
    help: 'zuglaeufe',
    when: (c) => c.planning && c.inZone,
    withTutorial: true,
  },
  {
    key: 'planner',
    i18n: 'planner',
    help: 'zuglaeufe',
    when: (c) => c.planning && !c.inZone,
  },
  {
    key: 'editor',
    i18n: 'editor',
    help: 'basen',
    when: (c) => c.editing,
    withTutorial: true,
  },
  {
    key: 'takt_unlocked',
    i18n: 'taktUnlocked',
    help: 'takt',
    when: (c) => c.unlocked.includes('schedule') && c.tab !== 'takt',
  },
  {
    key: 'takt',
    i18n: 'takt',
    help: 'takt',
    when: (c) => c.tab === 'takt' && c.unlocked.includes('schedule'),
  },
  {
    key: 'stats',
    i18n: 'stats',
    help: 'fahrgaeste',
    when: (c) => c.tab === 'stats',
  },
  {
    key: 'freight',
    i18n: 'freight',
    help: 'gueter',
    when: (c) => c.unlocked.includes('freight'),
  },
  {
    key: 'money_low',
    i18n: 'moneyLow',
    help: 'geld',
    when: (c) => c.hasBases && c.money < 100000,
    withTutorial: true,
  },
];

/** Der Hinweis, der jetzt passt (oder undefined). */
export function currentHint(c: HintContext, seen: Set<string>): Hint | undefined {
  if (seen.has('*')) return undefined;
  return HINTS.find((h) => !seen.has(h.key) && (h.withTutorial || !c.tutorial) && h.when(c));
}

export function hintHTML(h: Hint | undefined): string {
  if (!h) return '';
  return `<section class="hint" id="hint" data-hint-key="${h.key}">
      <p><b>💡 ${esc(t(`hint.${h.i18n}.title`))}</b></p>
      <p>${t(`hint.${h.i18n}.text`)}</p>
      <div class="row"><button data-hint-ok="${h.key}">${t('hint.ok')}</button>
        <a href="${pageURL('help', h.help)}" target="_blank" rel="noopener">${t('hint.moreHelp')}</a>
        <button class="link muted" data-hint-off title="${esc(t('hint.offTitle'))}">${t('hint.off')}</button></div>
    </section>`;
}
