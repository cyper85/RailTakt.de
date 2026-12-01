// Gemeinsamer Zugriff der Oberflächenmodule auf Karte, Overlay und zentrale Helfer. main.ts füllt das
// Objekt beim Start; die Module lesen nur daraus (so braucht kein Modul main.ts zu importieren).
import type maplibregl from 'maplibre-gl';
import type * as api from './api';
import type { Graph, LngLat } from './graph';
import type { TrainOverlay } from './overlay';

export interface App {
  map: maplibregl.Map;
  /** Gleisnetz (nach dem Laden gesetzt). */
  graph: Graph;
  overlay?: TrainOverlay;
  goods: Map<string, api.Good>;
  /** Kartenquelle (GeoJSON) neu füllen. */
  setData(source: string, features: GeoJSON.Feature[]): void;
  /** Ist eine Freischaltung gekauft bzw. freigespielt (ohne id: immer)? */
  unlocked(id?: string): boolean;
  /** Karte auf diese Punkte zoomen (Panel links frei lassen). */
  fitTo(coords: LngLat[]): void;
  /** Panel und Fenster neu zeichnen. */
  render(): void;
}

export const app = {} as App;
