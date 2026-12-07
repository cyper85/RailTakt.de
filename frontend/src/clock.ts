// Abgleich der Browseruhr mit der Serveruhr für die Live-Karte.
//
// Die Züge stehen dort, wo sie zur Serverzeit sind; der Browser braucht dazu den Abstand seiner Uhr
// zur Serveruhr. Eine einzelne Messung ist ungenau: Zwischen Server und Browser liegen Netz, Antwort-
// größe und Rechenzeit. Wie bei NTP gilt deshalb: Abstand = Serverzeit − Mitte von Senden und
// Empfangen, und die Messung mit der kürzesten Laufzeit ist die genaueste. Ändert sich der Abstand,
// gleicht die Uhr das allmählich an (höchstens SLEW ms je ms) – ein Zug fährt dann kurz etwas
// langsamer oder schneller, springt aber nicht zurück.

interface Sample {
  offset: number; // Serverzeit − Browserzeit (ms)
  rtt: number; // Laufzeit der Anfrage (ms)
  at: number; // Browserzeit der Messung (ms)
}

const KEEP_MS = 10 * 60 * 1000; // Messungen so lange berücksichtigen
const MAX_SAMPLES = 30;
const SLEW = 0.25; // höchstens 25 % schneller oder langsamer, bis der Abstand stimmt
const SNAP_MS = 30_000; // größere Sprünge (Rechner war im Ruhezustand, Uhr umgestellt) sofort übernehmen

export class ServerClock {
  private samples: Sample[] = [];
  private target: number | null = null;
  private current = 0;
  private currentAt = 0;

  /** Messung aus einer Antwort: Serverzeit (ms) sowie Senden und Empfangen im Browser (ms). */
  add(serverMs: number, sent: number, received: number) {
    if (!Number.isFinite(serverMs) || received < sent) return;
    const s: Sample = { offset: serverMs - (sent + received) / 2, rtt: received - sent, at: received };
    this.samples = [...this.samples.filter((x) => received - x.at <= KEEP_MS), s].slice(-MAX_SAMPLES);
    const best = this.samples.reduce((a, b) => (b.rtt < a.rtt ? b : a));
    if (this.target === null || Math.abs(best.offset - this.offset(received)) > SNAP_MS) {
      this.current = best.offset;
      this.currentAt = received;
    }
    this.target = best.offset;
  }

  /** Abstand Serverzeit − Browserzeit (ms) zum Browserzeitpunkt now – nähert sich dem Ziel stetig. */
  offset(now: number): number {
    if (this.target === null) return 0;
    const dt = Math.max(0, now - this.currentAt);
    const diff = this.target - this.current;
    this.current += Math.max(-dt * SLEW, Math.min(dt * SLEW, diff));
    this.currentAt = Math.max(this.currentAt, now);
    return this.current;
  }
}
