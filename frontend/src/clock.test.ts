import { describe, expect, it } from 'vitest';
import { ServerClock } from './clock';

describe('ServerClock', () => {
  it('misst den Abstand zur Mitte der Anfrage', () => {
    const c = new ServerClock();
    // Server geht 5 s vor; Anfrage 200 ms unterwegs, Serverzeit genau in der Mitte
    c.add(1_000_100 + 5000, 1_000_000, 1_000_200);
    expect(c.offset(1_000_200)).toBe(5000);
  });

  it('bevorzugt die Messung mit der kürzesten Laufzeit', () => {
    const c = new ServerClock();
    c.add(10_000 + 50, 10_000, 10_100); // 100 ms, Abstand 0
    // langsame Antwort (2 s): Serverzeit früh gemessen – wäre 900 ms zu wenig
    c.add(20_000 + 100, 20_000, 22_000);
    expect(c.offset(22_000)).toBe(0);
  });

  it('springt nicht zurück, sondern gleicht allmählich an', () => {
    const c = new ServerClock();
    c.add(10_000 + 1000 + 500, 10_000, 12_000); // 2 s Laufzeit: Abstand 500
    c.add(20_000 + 50 + 400, 20_000, 20_100); // genauer: Abstand 400
    // der Abstand sinkt höchstens um 25 % der vergangenen Zeit
    expect(c.offset(20_100)).toBe(500);
    expect(c.offset(20_200)).toBe(475);
    expect(c.offset(21_000)).toBe(400);
    // die angezeigte Serverzeit läuft dabei weiter vorwärts
    let last = -Infinity;
    for (let t = 20_100; t < 21_000; t += 16) {
      const server = t + c.offset(t);
      expect(server).toBeGreaterThan(last);
      last = server;
    }
  });

  it('übernimmt große Sprünge sofort', () => {
    const c = new ServerClock();
    c.add(10_050, 10_000, 10_100);
    c.add(3_600_000 + 50 + 60_000, 3_600_000, 3_600_100); // Uhr um eine Minute verstellt, schnellere Messung
    expect(c.offset(3_600_100)).toBe(60_000);
  });
});
