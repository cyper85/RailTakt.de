import type maplibregl from 'maplibre-gl';
import type { UnitType } from './api';
import type { LngLat } from './graph';
import { placeUnits, type LiveTrains } from './live';
import { FREIGHT, MAIN_TRACK_OPACITY, OTHER, OWN, RAILWAY_COLORS, mainTrackWidth } from './colors';
import { t } from './i18n';

// Fahrende Züge werden auf einer eigenen Zeichenfläche über der Karte gezeichnet – in jedem
// Bild, mit der aktuellen Kartenansicht. (Über GeoJSON-Quellen der Karte ginge jede
// Aktualisierung erst durch einen Hintergrund-Worker; bei 60 Bildern pro Sekunde kommt der
// nicht hinterher, die Züge würden ruckeln.)

export const UNIT_MIN_ZOOM = 15; // ab hier Draufsicht statt Punkt
export const LABEL_MIN_ZOOM = 11; // ab hier Wartende und Besetzung als Zahl

/** Wartende Fahrgäste an einer Station (Anzeige als Zahl). */
export interface WaitingLabel {
  coord: LngLat;
  n: number;
}

interface Hit {
  runId: number;
  // Bildschirm-Geometrie zum Anklicken: Punkt (Radius) oder Fahrzeug (Strecke + halbe Breite)
  x1: number;
  y1: number;
  x2: number;
  y2: number;
  r: number;
}

export class TrainOverlay {
  private readonly canvas: HTMLCanvasElement;
  private readonly ctx: CanvasRenderingContext2D;
  private hits: Hit[] = [];
  private readonly outlines = new Map<string, HTMLCanvasElement>(); // blaue Silhouetten je Bild
  waiting: WaitingLabel[] = [];
  freight: WaitingLabel[] = []; // wartende Wagenladungen an Ladestellen

  constructor(
    private readonly map: maplibregl.Map,
    private readonly live: LiveTrains,
    private readonly catalog: Map<string, UnitType>,
    private readonly images: Map<string, CanvasImageSource>,
    private readonly ownPlayer: () => number | undefined,
    onFrame: () => void, // z. B. Verfolgen-Kamera nachführen – vor dem Zeichnen
  ) {
    this.canvas = document.createElement('canvas');
    this.canvas.className = 'train-overlay';
    // in den Container der Kartenfläche: über der Karte, unter Popups und Bedienelementen
    map.getCanvasContainer().appendChild(this.canvas);
    this.ctx = this.canvas.getContext('2d')!;
    // Gezeichnet wird immer direkt nach der Karte – so passen Karte und Züge im selben Bild.
    map.on('render', () => this.draw());
    // Solange Züge fahren, die Karte jedes Bild neu zeichnen lassen (sonst nur bei Bewegung).
    const loop = () => {
      this.live.beginFrame();
      onFrame();
      if (this.live.runs.length) map.triggerRepaint();
      requestAnimationFrame(loop);
    };
    requestAnimationFrame(loop);
  }

  /** Zeichnet alle fahrenden Züge mit der aktuellen Kartenansicht. */
  draw() {
    const { map, ctx, canvas } = this;
    const mapCanvas = map.getCanvas();
    const w = mapCanvas.clientWidth;
    const h = mapCanvas.clientHeight;
    const dpr = window.devicePixelRatio || 1;
    if (canvas.width !== Math.round(w * dpr) || canvas.height !== Math.round(h * dpr)) {
      canvas.width = Math.round(w * dpr);
      canvas.height = Math.round(h * dpr);
      canvas.style.width = `${w}px`;
      canvas.style.height = `${h}px`;
    }
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, w, h);
    this.hits = [];
    const own = this.ownPlayer();
    const px = (c: LngLat) => map.project(c);
    const labels = map.getZoom() >= LABEL_MIN_ZOOM;

    // Wartende an den Stationen (unter den Zügen)
    if (labels) {
      for (const wl of this.waiting) {
        const s = px(wl.coord);
        if (s.x < -40 || s.y < -40 || s.x > w + 40 || s.y > h + 40) continue;
        this.badge(s.x + 8, s.y - 16, `👤 ${wl.n}`, '#fff7ed', '#c2410c');
      }
      for (const fl of map.getZoom() >= 12 ? this.freight : []) {
        const s = px(fl.coord);
        if (s.x < -40 || s.y < -40 || s.x > w + 40 || s.y > h + 40) continue;
        this.badge(s.x + 8, s.y - 16, `▣ ${t('pop.wagonsShort', { n: fl.n })}`, FREIGHT.badgeBg, FREIGHT.customerEdge);
      }
    }
    // Besetzung der Züge (über den Zügen, nach dem Zeichnen)
    const occupancy = () => {
      for (const p of this.live.positions()) {
        const s = px(p.coord);
        if (s.x < -40 || s.y < -40 || s.x > w + 40 || s.y > h + 40) continue;
        if (p.run.broken_since) {
          this.badge(s.x + 10, s.y + 10, t('map.breakdown'), '#b91c1c', '#ffffff');
          continue;
        }
        if (!labels) continue;
        const wagons = Object.values(p.run.cargo_capacity ?? {}).reduce((a, n) => a + n, 0);
        if (!p.run.capacity && wagons) {
          this.badge(s.x + 10, s.y + 10, `${p.run.wagons}/${wagons} Wg`, FREIGHT.badgeBg, FREIGHT.customerEdge);
          continue;
        }
        if (!p.run.capacity) continue;
        const full = p.run.on_board >= p.run.capacity - 0.5;
        this.badge(s.x + 10, s.y + 10, `${Math.round(p.run.on_board)}/${p.run.capacity}`, full ? '#fee2e2' : '#eff6ff', full ? '#b91c1c' : '#1d4ed8');
      }
    };

    if (map.getZoom() < UNIT_MIN_ZOOM) {
      const r = Math.max(5, Math.min(9, 5 + (map.getZoom() - 8) * 0.5));
      for (const p of this.live.positions()) {
        const s = px(p.coord);
        if (s.x < -20 || s.y < -20 || s.x > w + 20 || s.y > h + 20) continue;
        ctx.beginPath();
        ctx.arc(s.x, s.y, r, 0, 2 * Math.PI);
        ctx.fillStyle = p.run.player_id === own ? OWN : OTHER;
        ctx.fill();
        ctx.lineWidth = 2.5;
        ctx.strokeStyle = '#fff';
        ctx.stroke();
        this.hits.push({ runId: p.run.id, x1: s.x, y1: s.y, x2: s.x, y2: s.y, r: r + 3 });
      }
      occupancy();
      return;
    }

    // Draufsicht: jedes Fahrzeug als Bild zwischen seinen beiden Enden
    const beams: LngLat[][] = [];
    for (const u of placeUnits(this.live, this.catalog, own)) {
      const a = px(u.rear);
      const b = px(u.front);
      const dx = b.x - a.x;
      const dy = b.y - a.y;
      const len = Math.hypot(dx, dy);
      if (len < 0.5) continue;
      const mx = (a.x + b.x) / 2;
      const my = (a.y + b.y) / 2;
      if (mx < -len || my < -len || mx > w + len || my > h + len) continue;
      const height = (len * u.widthM) / u.lengthM;
      const img = this.images.get(u.image);
      ctx.save();
      ctx.translate(mx, my);
      ctx.rotate(Math.atan2(dy, dx));
      if (u.own && img) {
        // eigene Züge blau umrandet: Silhouette des Bildes etwas größer darunter – folgt der Form
        // (runde Ecken), statt eines Kastens
        const o = this.outline(u.image, img);
        const pad = 1.5;
        ctx.drawImage(o, -len / 2 - pad, -height / 2 - pad, len + 2 * pad, height + 2 * pad);
      }
      if (img) {
        ctx.drawImage(img, -len / 2, -height / 2, len, height);
      } else {
        ctx.fillStyle = '#6b7280';
        ctx.fillRect(-len / 2, -height / 2, len, height);
      }
      ctx.restore();
      this.hits.push({ runId: u.runId, x1: a.x, y1: a.y, x2: b.x, y2: b.y, r: height / 2 + 3 });
      if (u.beam) beams.push(u.beam);
    }
    // Schwebebahn: Die Fahrzeuge hängen unter dem Träger – ihn über sie zeichnen (nur über
    // Schwebebahnfahrzeugen, die Gleise auf der Karte liegen sonst unter allen Zügen). Farbe, Deckkraft
    // und Breite wie das Gleis im Netz (net-main), damit er dessen Fortsetzung über dem Fahrzeug ist.
    ctx.lineCap = 'butt';
    ctx.lineJoin = 'round';
    ctx.globalAlpha = MAIN_TRACK_OPACITY;
    for (const pts of beams) {
      ctx.beginPath();
      pts.forEach((c, i) => {
        const s = px(c);
        if (i === 0) ctx.moveTo(s.x, s.y);
        else ctx.lineTo(s.x, s.y);
      });
      ctx.strokeStyle = RAILWAY_COLORS.monorail;
      ctx.lineWidth = mainTrackWidth(this.map.getZoom());
      ctx.stroke();
    }
    ctx.globalAlpha = 1;
    occupancy();
  }

  /** Blaue Silhouette eines Fahrzeugbildes (zwischengespeichert). */
  private outline(key: string, img: CanvasImageSource): HTMLCanvasElement {
    let c = this.outlines.get(key);
    if (c) return c;
    const src = img as HTMLCanvasElement; // in main.ts schon gerastert
    const k = Math.max(1, Math.ceil(240 / (src.width || 60))); // fein genug für einen 1,5-px-Rand
    c = document.createElement('canvas');
    c.width = (src.width || 60) * k;
    c.height = (src.height || 12) * k;
    const g = c.getContext('2d')!;
    g.drawImage(img, 0, 0, c.width, c.height);
    g.globalCompositeOperation = 'source-in';
    g.fillStyle = 'rgba(37, 99, 235, 0.95)';
    g.fillRect(0, 0, c.width, c.height);
    this.outlines.set(key, c);
    return c;
  }

  /** Kleines Schild mit Text (linke obere Ecke bei x, y). */
  private badge(x: number, y: number, text: string, bg: string, fg: string) {
    const ctx = this.ctx;
    ctx.font = '600 11px system-ui, sans-serif';
    const tw = ctx.measureText(text).width;
    ctx.beginPath();
    ctx.roundRect(x, y, tw + 8, 16, 4);
    ctx.fillStyle = bg;
    ctx.fill();
    ctx.lineWidth = 1;
    ctx.strokeStyle = fg;
    ctx.stroke();
    ctx.fillStyle = fg;
    ctx.textBaseline = 'middle';
    ctx.fillText(text, x + 4, y + 8.5);
  }

  /** Welcher Zug liegt unter diesem Bildschirmpunkt? */
  hitTest(x: number, y: number): number | null {
    for (let i = this.hits.length - 1; i >= 0; i--) {
      const h = this.hits[i];
      if (distToSegment(x, y, h.x1, h.y1, h.x2, h.y2) <= h.r) return h.runId;
    }
    return null;
  }
}

function distToSegment(px: number, py: number, ax: number, ay: number, bx: number, by: number): number {
  const dx = bx - ax;
  const dy = by - ay;
  const l2 = dx * dx + dy * dy;
  const t = l2 ? Math.max(0, Math.min(1, ((px - ax) * dx + (py - ay) * dy) / l2)) : 0;
  return Math.hypot(px - (ax + t * dx), py - (ay + t * dy));
}
