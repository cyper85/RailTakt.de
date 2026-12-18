// Tutorial „Erste Schritte“: eine Karte oben im Spielfenster, die neben dem Spiel herläuft.
// Jeder Schritt gilt als erledigt, sobald der Spielstand passt – nichts muss weggeklickt werden.
// Gespeichert wird auf dem Server nur der Zustand (läuft / fertig / übersprungen); die Belohnung
// bucht der Server nach eigener Prüfung genau einmal.
import type { Me, SavedRoute } from './api';
import { esc, eur } from './format';
import { pageURL, t } from './i18n';

type StepId = 'base' | 'outward' | 'return' | 'send' | 'wait' | 'sendBack' | 'next';

export interface TutorialStep {
  id: StepId; // Texte: tut.<id>.title / .text
  /** Hilfeabschnitt (Anker auf /hilfe.html) */
  help: string;
  /** Was hervorgehoben wird – der erste vorhandene, nicht aktive Treffer pulsiert. */
  targets: string[];
}

export const TUTORIAL_REWARD = 200000; // Cent, wie TutorialReward im Server

export const STEPS: TutorialStep[] = [
  {
    id: 'base',
    help: 'basen',
    targets: ['[data-tab="bases"]'],
  },
  {
    id: 'outward',
    help: 'zuglaeufe',
    targets: ['[data-tab="routes"]'],
  },
  {
    id: 'return',
    help: 'zuglaeufe',
    targets: ['[data-tab="routes"]'],
  },
  {
    id: 'send',
    help: 'fahren',
    targets: ['[data-go]:not([disabled])', '[data-open]', '[data-tab="fleet"]'],
  },
  {
    id: 'wait',
    help: 'fahren',
    targets: [],
  },
  {
    id: 'sendBack',
    help: 'fahren',
    targets: ['[data-go]:not([disabled])', '[data-open]', '[data-tab="fleet"]'],
  },
  {
    id: 'next',
    help: 'takt',
    targets: [],
  },
];

/** Ein Zuglauf, der dort beginnt, wo ein anderer endet: die Rückfahrt. */
function hasReturn(routes: SavedRoute[]): boolean {
  return routes.some((a) =>
    routes.some((b) => a.id !== b.id && !!a.end_place && b.start_place === a.end_place),
  );
}

/** Aktueller Schritt (Index in STEPS); -1 = Tutorial nicht aktiv. */
export function tutorialStep(me: Me, routes: SavedRoute[]): number {
  const t = me.tutorial;
  if (!t || t.state) return -1;
  const done = [
    me.bases.length > 0,
    routes.length > 0,
    hasReturn(routes),
    t.runs_started >= 1,
    t.runs_arrived >= 1,
    t.runs_started >= 2,
  ];
  const i = done.indexOf(false);
  return i < 0 ? STEPS.length - 1 : i;
}

export function tutorialHTML(step: number, reward: boolean): string {
  if (step < 0) return '';
  const s = STEPS[step];
  const last = step === STEPS.length - 1;
  const dots = STEPS.map((_, i) => `<span class="${i < step ? 'done' : i === step ? 'now' : ''}"></span>`).join('');
  const finish = reward ? t('tut.finishReward', { amount: eur(TUTORIAL_REWARD) }) : t('tut.finish');
  return `<section class="tutorial" id="tutorial">
      <div class="tut-head"><b>${t('tut.heading')}</b><span class="tut-dots" title="${t('tut.stepOf', { step: step + 1, total: STEPS.length })}">${dots}</span>
        ${last ? '' : `<button class="link muted" data-tut-skip title="${esc(t('tut.skipTitle'))}">${t('tut.skip')}</button>`}</div>
      <p><b>${step + 1}. ${esc(t(`tut.${s.id}.title`))}</b></p>
      <p>${t(`tut.${s.id}.text`)}</p>
      <div class="row">${last ? `<button data-tut-done>${finish}</button>` : ''}
        <a href="${pageURL('help', s.help)}" target="_blank" rel="noopener">${t('hint.moreHelp')}</a></div>
      ${!last && reward ? `<p class="muted">${t('tut.rewardNote', { amount: eur(TUTORIAL_REWARD) })}</p>` : ''}
    </section>`;
}

/** Nächsten Bedienschritt hervorheben (pulsierender Rahmen). */
export function highlightTarget(root: ParentNode, step: number) {
  root.querySelectorAll('.tut-pulse').forEach((el) => el.classList.remove('tut-pulse'));
  if (step < 0) return;
  for (const sel of STEPS[step].targets) {
    const el = root.querySelector(sel);
    if (el && !el.classList.contains('active')) {
      el.classList.add('tut-pulse');
      return;
    }
    if (el) return; // Reiter schon offen – nichts weiter hervorheben
  }
}
