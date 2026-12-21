// Push-Kanal vom Server (Server-Sent Events, GET /api/events, cmd/server/events.go): Stand der Fahrten
// als Änderungen, Wartende, Einnahmen der eigenen Fahrten, Hinweise auf neuen Kontostand und neue
// Nachrichten. Solange keine Verbindung steht (connected = false), fragt main.ts wie früher selbst ab.

import type { RunStatus, WaitingAt } from './api';

export interface EventHandlers {
  runs(status: RunStatus[]): void;
  waiting(list: WaitingAt[]): void;
  /** Einnahmen eigener Fahrten (Fahrt-Nummer → Cent), nur Änderungen. */
  revenue(byRun: Record<string, number>): void;
  me(): void;
  news(): void;
}

export interface DiffEvent<T> {
  reset?: boolean;
  set?: T[];
  del?: number[];
}

/** Hält eine vollständige Liste (je id) aus den Änderungen des Servers. */
export class DiffStore<T extends { id: number }> {
  private byId = new Map<number, T>();
  /** false bis zum ersten vollständigen Stand: Änderungen davor lassen sich nicht anwenden. */
  complete = false;

  apply(ev: DiffEvent<T>): T[] | null {
    if (ev.reset) {
      this.byId.clear();
      this.complete = true;
    }
    if (!this.complete) return null;
    for (const s of ev.set ?? []) this.byId.set(s.id, s);
    for (const id of ev.del ?? []) this.byId.delete(id);
    return [...this.byId.values()];
  }

  clear() {
    this.byId.clear();
    this.complete = false;
  }
}

export class ServerEvents {
  private es?: EventSource;
  private store = new DiffStore<RunStatus>();
  private waiting = new DiffStore<WaitingAt>();
  private retry?: number;

  constructor(private h: EventHandlers) {}

  /** Verbunden und mit vollständigem Stand versorgt. */
  get connected() {
    return this.es?.readyState === EventSource.OPEN && this.store.complete;
  }

  start() {
    if (typeof EventSource === 'undefined' || this.es) return;
    const es = (this.es = new EventSource('/api/events'));
    es.addEventListener('runs', (e) => {
      const list = this.store.apply(JSON.parse((e as MessageEvent).data) as DiffEvent<RunStatus>);
      if (list) this.h.runs(list);
    });
    es.addEventListener('waiting', (e) => {
      const list = this.waiting.apply(JSON.parse((e as MessageEvent).data) as DiffEvent<WaitingAt>);
      if (list) this.h.waiting(list);
    });
    es.addEventListener('revenue', (e) => this.h.revenue(JSON.parse((e as MessageEvent).data) as Record<string, number>));
    es.addEventListener('me', () => this.h.me());
    es.addEventListener('news', () => this.h.news());
    es.onerror = () => {
      // Der Browser verbindet sich selbst neu (retry vom Server) und bekommt dann den vollen Stand.
      this.store.clear();
      this.waiting.clear();
      if (es.readyState === EventSource.CLOSED) {
        // aufgegeben (z. B. Server antwortete mit Fehler): später selbst neu versuchen
        this.es = undefined;
        clearTimeout(this.retry);
        this.retry = window.setTimeout(() => this.start(), 30000);
      }
    };
  }

  /** Neu verbinden, z. B. nach dem Anmelden (der Server ordnet die Verbindung beim Aufbau zu). */
  restart() {
    this.es?.close();
    this.es = undefined;
    this.store.clear();
    this.waiting.clear();
    this.start();
  }
}
