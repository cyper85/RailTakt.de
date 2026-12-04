// Tutorial „Erste Schritte“: eine Karte oben im Spielfenster, die neben dem Spiel herläuft.
// Jeder Schritt gilt als erledigt, sobald der Spielstand passt – nichts muss weggeklickt werden.
// Gespeichert wird auf dem Server nur der Zustand (läuft / fertig / übersprungen); die Belohnung
// bucht der Server nach eigener Prüfung genau einmal.
import type { Me, SavedRoute } from './api';
import { esc, eur } from './format';

export interface TutorialStep {
  title: string;
  text: string;
  /** Hilfeabschnitt (Anker auf /hilfe.html) */
  help: string;
  /** Was hervorgehoben wird – der erste vorhandene, nicht aktive Treffer pulsiert. */
  targets: string[];
}

export const TUTORIAL_REWARD = 200000; // Cent, wie TutorialReward im Server

export const STEPS: TutorialStep[] = [
  {
    title: 'Erste Basis gründen',
    text: `Öffne den Reiter <b>Basen</b> und klicke auf der Karte einen weißen Punkt an einem kleinen Bahnhof
      oder einer kleinen Straßenbahnhaltestelle an (ab Zoomstufe 10 sichtbar). Die erste Basis an einer Station
      der Klasse 6–7 ist kostenlos – mit Einsteigerzug.`,
    help: 'basen',
    targets: ['[data-tab="bases"]'],
  },
  {
    title: 'Hinfahrt planen',
    text: `Reiter <b>Zugläufe</b>: Klicke den weißen Punkt deiner Basis an. Dann wählst du Abschnitt für
      Abschnitt die farbige Fortsetzung, in Bahnhöfen nur Halt und Ausfahrt. Am Ziel <b>Speichern</b>.
      Tipp: 5–15 km mit zwei, drei größeren Orten.`,
    help: 'zuglaeufe',
    targets: ['[data-tab="routes"]'],
  },
  {
    title: 'Rückfahrt planen',
    text: `Die Rückfahrt ist ein eigener Zuglauf: Klicke im Reiter <b>Zugläufe</b> den Zielbahnhof deiner
      Hinfahrt an und plane zurück zur Basis.`,
    help: 'zuglaeufe',
    targets: ['[data-tab="routes"]'],
  },
  {
    title: 'Zug losschicken',
    text: `Reiter <b>Züge</b>: Öffne deinen Zug und klicke unter „Zuglauf wählen“ die Hinfahrt an. Die
      Trassengebühr wird vorher bezahlt, der Zug fährt sofort ab.`,
    help: 'fahren',
    targets: ['[data-go]:not([disabled])', '[data-open]', '[data-tab="fleet"]'],
  },
  {
    title: 'Ankunft abwarten',
    text: `Dein Zug ist unterwegs. Klicke ihn auf der Karte an: Du siehst nächsten Halt, Ankunftszeit und
      Fahrgäste. Die Spielzeit läuft viermal so schnell – eine kurze Linie dauert wenige echte Minuten.`,
    help: 'fahren',
    targets: [],
  },
  {
    title: 'Rückfahrt losschicken',
    text: `Angekommen! Das Fahrgeld wird Halt für Halt gebucht. Schicke den Zug jetzt im Reiter <b>Züge</b>
      mit der Rückfahrt wieder los.`,
    help: 'fahren',
    targets: ['[data-go]:not([disabled])', '[data-open]', '[data-tab="fleet"]'],
  },
  {
    title: 'Geschafft – wie geht es weiter?',
    text: `Fahre regelmäßig: Je öfter ein Zug kommt, desto mehr Fahrgäste. Ab <b>1.000 beförderten
      Fahrgästen</b> kannst du im Reiter <b>Takt</b> Hin- und Rückfahrt zu einem Umlauf verbinden – dann fährt
      der Betrieb von selbst. ☺ oben zeigt die Kundenzufriedenheit, der Reiter <b>Statistik</b> deinen Verlauf.`,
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
  const finish = reward ? `Abschließen und ${eur(TUTORIAL_REWARD)} erhalten` : 'Abschließen';
  return `<section class="tutorial" id="tutorial">
      <div class="tut-head"><b>Erste Schritte</b><span class="tut-dots" title="Schritt ${step + 1} von ${STEPS.length}">${dots}</span>
        ${last ? '' : '<button class="link muted" data-tut-skip title="Tutorial ausblenden (im Nutzerkonto neu starten)">überspringen</button>'}</div>
      <p><b>${step + 1}. ${esc(s.title)}</b></p>
      <p>${s.text}</p>
      <div class="row">${last ? `<button data-tut-done>${finish}</button>` : ''}
        <a href="/hilfe.html#${s.help}" target="_blank" rel="noopener">Mehr in der Hilfe</a></div>
      ${!last && reward ? `<p class="muted">Am Ende gibt es ${eur(TUTORIAL_REWARD)} Startbonus.</p>` : ''}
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
