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
