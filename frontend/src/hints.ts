// Hinweise beim ersten Mal: kurze Erklärungen, die einmal erscheinen, wenn man etwas zum ersten Mal
// sieht (Takt-Reiter, Bahnhofsbereich im Planer, erster Ausfall …). Gezeigt wird immer nur einer,
// „Verstanden“ merkt ihn sich auf dem Server (Schlüssel in game.player.hints, "*" = keine mehr).
import { esc } from './format';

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

interface Hint {
  key: string;
  title: string;
  text: string;
  help: string; // Anker auf /hilfe.html
  when: (c: HintContext) => boolean;
  /** Auch zeigen, während das Tutorial läuft (sonst doppelt erklärt). */
  withTutorial?: boolean;
}

// Reihenfolge = Vorrang: Dringendes zuerst.
const HINTS: Hint[] = [
  {
    key: 'breakdown',
    title: 'Ein Zug ist liegengeblieben',
    text: `Oben in der Statusleiste blinkt <b>⚠</b>. Anklicken fährt die Karte hin und öffnet den Zug: Mit
      <b>Entstören</b> (5 % des Neupreises) fährt er gleich weiter. Sonst wird er nach 10 echten Minuten
      abgeschleppt – die Fahrgäste sind dann weg, und der Zug muss an der Basis in die Werkstatt.
      Ein liegengebliebener Zug blockiert das Gleis auch für andere.`,
    help: 'stoerungen',
    when: (c) => c.broken > 0,
    withTutorial: true,
  },
  {
    key: 'waiting',
    title: 'Dein Zug wartet auf einen anderen',
    text: `Die Eisenbahn fährt in Blockabschnitten: Wer einen Abschnitt zuerst bucht, fährt zuerst. Auf
      eingleisigen Strecken wartet dein Zug deshalb manchmal im Bahnhof, bis der Gegenzug durch ist.
      Abhilfe: Kreuzungen in Bahnhöfen mit zwei Gleisen planen, Abfahrt verschieben – oder im Takt die
      Trassen im Voraus reservieren.`,
    help: 'fahren',
    when: (c) => c.waiting,
    withTutorial: true,
  },
  {
    key: 'zone',
    title: 'Bahnhofsbereich',
    text: `Im grau hinterlegten Bahnhofsbereich wählst du nur, <b>wo der Zug hält</b> und <b>durch welche
      Ausfahrt</b> er weiterfährt. Den Weg durch die Weichen legt später der Betrieb nach Belegung fest.
      <i>beliebiges Gleis</i> lässt ihn das freieste Gleis nehmen. In Bahnhofs- und Abstellgleisen kannst du
      <i>hier wenden</i>; wer die Weichen selbst stellen will, nimmt <i>Weg selbst wählen</i>.`,
    help: 'zuglaeufe',
    when: (c) => c.planning && c.inZone,
    withTutorial: true,
  },
  {
    key: 'planner',
    title: 'Zuglauf planen',
    text: `Die farbigen Linien sind die möglichen Fortsetzungen bis zur nächsten Abzweigung – anklicken
      auf der Karte oder in der Liste. Mit <b>Rückgängig</b> nimmst du den letzten Schritt zurück, mit ✂
      planst du ab einer Stelle neu. Am Ziel <b>Speichern</b>. Einen Betriebshalt (z. B. zum Kreuzen) setzt du
      später über ✎ am Fahrweg.`,
    help: 'zuglaeufe',
    when: (c) => c.planning && !c.inZone,
  },
  {
    key: 'editor',
    title: 'Zug zusammenstellen',
    text: `Die Bildleiste liest sich von links nach rechts: <b>links ist vorn</b>. Jeder Zug braucht einen
      Antrieb; Elektrozüge fahren nur unter passendem Fahrdraht, Straßenbahnen nur auf Straßenbahngleisen.
      Eine Zusammenstellung, die du öfter brauchst, speicherst du als Schnellauswahl.`,
    help: 'basen',
    when: (c) => c.editing,
    withTutorial: true,
  },
  {
    key: 'takt_unlocked',
    title: 'Takt freigeschaltet!',
    text: `Du hast 1.000 Fahrgäste befördert. Im Reiter <b>Takt</b> verbindest du jetzt Hin- und Rückfahrt zu
      einem <b>Umlauf</b> – der Betrieb schickt die Züge dann selbst los, auch wenn du nicht da bist.
      Regelmäßige Takte bringen deutlich mehr Fahrgäste.`,
    help: 'takt',
    when: (c) => c.unlocked.includes('schedule') && c.tab !== 'takt',
  },
  {
    key: 'takt',
    title: 'Umläufe',
    text: `Hänge Zugläufe in Fahrtreihenfolge an, bis der Zug wieder am Start steht. Das Fenster zeigt, wie
      viele Züge der Takt mindestens braucht (Fahrzeit + Wenden 2 min, Umsetzen 8 min, Bereitstellung
      15 min). Takttrassen werden 2 Stunden im Voraus reserviert (+20 % Gebühr) und verfallen, wenn ein
      Zug mehr als 5 Minuten zu spät ist.`,
    help: 'takt',
    when: (c) => c.tab === 'takt' && c.unlocked.includes('schedule'),
  },
  {
    key: 'stats',
    title: 'Statistik und Zufriedenheit',
    text: `Die Kundenzufriedenheit (☺, 0–100) setzt sich aus Wartezeit, Pünktlichkeit, Störungen,
      Fahrzeugen und Komfort zusammen und vervielfacht die Nachfrage mit ×0,3 bis ×1,5. Hier siehst du,
      woran es hakt – z. B. volle Züge oder alte Fahrzeuge.`,
    help: 'fahrgaeste',
    when: (c) => c.tab === 'stats',
  },
  {
    key: 'freight',
    title: 'Güterverkehr',
    text: `Kunden an Anschlussgleisen erscheinen jetzt auf der Karte (Güterfilter auf der Karte). Jedes Gut
      braucht den passenden Wagentyp; in Anschlussgleise wird oft geschoben. Je zuverlässiger du einen
      Kunden bedienst, desto mehr Ladung gibt er dir.`,
    help: 'gueter',
    when: (c) => c.unlocked.includes('freight'),
  },
  {
    key: 'money_low',
    title: 'Das Geld wird knapp',
    text: `Fahrten, deren Trassengebühr du nicht bezahlen kannst, starten nicht. Verkaufe einen Zug, den du
      nicht brauchst (60 % des Neupreises), fahre kürzere Linien oder dünne einen Takt aus, bis wieder
      Fahrgeld hereinkommt. Im Reiter <b>Finanzen</b> siehst du jede Buchung.`,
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
      <p><b>💡 ${esc(h.title)}</b></p>
      <p>${h.text}</p>
      <div class="row"><button data-hint-ok="${h.key}">Verstanden</button>
        <a href="/hilfe.html#${h.help}" target="_blank" rel="noopener">Mehr in der Hilfe</a>
        <button class="link muted" data-hint-off title="Keine Hinweise mehr zeigen (im Nutzerkonto wieder einschaltbar)">keine Hinweise mehr</button></div>
    </section>`;
}
