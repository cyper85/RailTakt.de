// Farbpalette der Karte und ihrer Legenden – eine Stelle für alle Kartenebenen, Popups und Legenden.

/** Gleisarten (Netz auf der Karte). */
export const RAILWAY_COLORS: Record<string, string> = {
  rail: '#4b5563',
  light_rail: '#7c3aed',
  tram: '#f87171',
  narrow_gauge: '#b45309',
  subway: '#0369a1',
  monorail: '#0f5132', // Schwebebahn (Träger über den Fahrzeugen)
  funicular: '#0f766e', // Standseilbahn (gestrichelt, nicht befahrbar)
};

/** Hauptgleise im Netz: Deckkraft und Breite je Zoomstufe (linear von 1 px bei Zoom 8 bis 3 px bei 16) –
 *  auch für den Schwebebahn-Träger über den Fahrzeugen, damit er aussieht wie das Gleis darunter. */
export const MAIN_TRACK_OPACITY = 0.8;
export const MAIN_TRACK_WIDTH: [number, number][] = [[8, 1], [16, 3]];
export function mainTrackWidth(zoom: number): number {
  const [[z0, w0], [z1, w1]] = MAIN_TRACK_WIDTH;
  const f = Math.min(1, Math.max(0, (zoom - z0) / (z1 - z0)));
  return w0 + f * (w1 - w0);
}

/** Eigene Züge bzw. eigene Auswahl (Haltepunkte, Basen). */
export const OWN = '#1d4ed8';
export const OTHER = '#6b7280';
export const INK = '#111827';

/** Güterverkehr: Rollen im Warenfilter und in den Güterströmen, Knotenarten. */
export const FREIGHT = {
  send: '#16a34a', // versendet (Lieferant, Abnehmer-Linie)
  recv: '#db2777', // empfängt (pink – blau sind die eigenen Züge)
  gateway: '#7c3aed', // Übergabepunkt
  hub: '#0d9488', // Umschlagplatz
  transfer: '#b45309', // Umladestelle (Spurwechsel)
  customer: '#fde68a', // Güterkunde (Füllung)
  customerEdge: '#92400e',
  badgeBg: '#fef3c7', // Etikett „▣ n Wg“
};

/** Betriebshalt (Achteck wie ein Stoppschild). */
export const STOP_RED = '#dc2626';
