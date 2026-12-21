import type { Family } from './parts';
import type { Step } from './graph';
import { hasKey, lang, t } from './i18n';
import { msgReviver } from './format';

// ── Anmeldung ────────────────────────────────────────────────────────────────
// Über OAuth-Anbieter (OpenStreetMap, Google, GitHub, Discord); die Sitzung hält ein Cookie, das der
// Browser von selbst mitschickt. Der Weg zum Anbieter ist ein normaler Seitenwechsel (/auth/login/…).

export interface AuthProvider {
  key: string;
  label: string;
}
export const authProviders = () => request<AuthProvider[]>('/api/auth/providers');
/** Kartenstart der Welt (WORLD_START), wenn die Adresse keinen Ausschnitt trägt. */
export const mapStart = () => request<{ lon: number; lat: number; zoom: number }>('/api/world/start');
/** Angefangene Erstanmeldung (Anbieter hat bestätigt, Name fehlt) – wirft, wenn keine. */
export const authPending = () => request<AuthProvider>('/api/auth/pending');
export const signup = (name: string) => post<Player>('/api/auth/signup', { name });
export const logout = () => request<void>('/api/auth/logout', { method: 'POST' });
export const unlinkIdentity = (provider: string) =>
  request<void>(`/api/auth/identities/${encodeURIComponent(provider)}`, { method: 'DELETE' });
export const loginURL = (provider: string, link = false) =>
  `/auth/login/${encodeURIComponent(provider)}${link ? '?link=1' : ''}`;

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  if (init.body) headers.set('Content-Type', 'application/json');
  const res = await fetch(path, { ...init, headers });
  if (!res.ok) {
    let msg = `${res.status} ${res.statusText}`;
    if (res.status === 502 || res.status === 503 || res.status === 504)
      msg = t('api.timeout');
    try {
      msg = JSON.parse(await res.text(), msgReviver).error ?? msg;
    } catch {
      /* Antwort war kein JSON */
    }
    throw new Error(msg);
  }
  if (res.status === 204) return undefined as T;
  return JSON.parse(await res.text(), msgReviver) as T; // Meldungen gleich als Text
}

const post = <T>(path: string, body: unknown) => request<T>(path, { method: 'POST', body: JSON.stringify(body) });



// ── Zugläufe ─────────────────────────────────────────────────────────────────

export interface HaltRef {
  name?: string;
  track_ref?: string;
  lon?: number;
  lat?: number;
}

export interface RouteData {
  steps: Step[];
  halts: number[];
  any_track?: number[];
  any_pass?: number[]; // Durchfahrten mit beliebigem Gleis (Einfahrtspositionen)
  op_halts?: number[]; // Betriebshalte (Positionen, auch in halts): ohne Fahrgastwechsel, nur zum Warten
}

export interface SavedRoute {
  id: number;
  player_id?: number;
  name: string;
  route: RouteData;
  halts: HaltRef[];
  start_place?: string;
  end_place?: string;
  end_places?: string[]; // Orte, die vom Ziel mit kurzer Verbindungsfahrt erreichbar sind (Umlauf-Auswahl)
  length_m: number;
  status: 'ok' | 'review';
  problem?: string;
  created_at: string;
  schedules?: { id: number; name: string }[]; // Umläufe, in denen der Zuglauf steckt
  notes?: string[]; // Hinweise zum Fahrweg (Schnellfahrstrecke, nur mit ETCS)
  start_node?: number; // Starthalt, wenn der Fahrweg fehlt (nach einem Neuimport) – zum Neuanlegen
}

export const listRoutes = () => request<SavedRoute[]>('/api/routes');
export const saveRoute = (name: string, route: RouteData) => post<SavedRoute>('/api/routes', { name, route });
export const replaceRoute = (id: number, name: string, route: RouteData) =>
  request<SavedRoute>(`/api/routes/${id}`, { method: 'PUT', body: JSON.stringify({ name, route }) });
export const deleteRoute = (id: number) => request<void>(`/api/routes/${id}`, { method: 'DELETE' });
export const updateRoute = (id: number, change: { name?: string; halts?: number[]; op_halts?: number[]; accept?: boolean }) =>
  request<SavedRoute>(`/api/routes/${id}`, { method: 'PATCH', body: JSON.stringify(change) });

// ── Spieler, Basen, Fahrzeuge, Fahrten ───────────────────────────────────────

export interface Player {
  id: number;
  name: string;
  money: number; // Cent
  created_at: string;
  lang: string; // Spielersprache ('' = noch nicht gewählt)
}

export interface UnitType {
  id: string;
  name: string;
  name_en?: string; // englischer Name (fehlt = wie name)
  kind: 'loco' | 'mu' | 'car' | 'control';
  mode: string;
  traction?: string;
  power_kw?: number;
  mass_t: number;
  length_m: number;
  width_m: number;
  vmax_kmh: number;
  seats?: number;
  standing?: number;
  price: number; // Euro
  railways: string[];
  gauge?: string; // feste Spurweite (mm); fehlt = die der Basis
  systems?: string; // Stromsysteme (dc, ac, rail_<lage>_<volt> für Stromschienen; mehrere mit ;), fehlt = üblich für die Verkehrsart
  battery_km?: number; // Akku: km am Stück ohne Fahrdraht
  image: string;
  unlock?: string; // nötige Freischaltung
  cargo?: string; // Güterwagen: Ladegattung
  signal?: 'lzb' | 'etcs'; // Zugsicherung an Bord über PZB hinaus (fehlt = nur PZB)
  hanging?: string; // Schwebebahn-System (Wuppertal, H-Bahn, Dresden): fährt nur dort
  cab_ends?: string; // Führerstände: leer = beide Enden, front = Einrichtungsfahrzeug, none = keiner
  coupling?: string; // Kupplungsfamilie
  part?: 'kopf' | 'mitte' | 'ende'; // Teil eines Gelenkfahrzeugs
  historic?: boolean; // historisches Fahrzeug (ein Zug nur aus solchen ist ein historischer Zug)
  museum?: boolean; // Museumsfahrzeug (Betriebszuschlag, doppelter Verschleiß); historisch ohne museum = Nostalgie
}

export interface Preset {
  id: string;
  name: string;
  name_en?: string;
  mode: string;
  units: string[];
  shop?: boolean; // direkt in der Kaufauswahl der Basen
}

/** Eigene Zugzusammenstellung (Schnellauswahl) – nur für den Spieler selbst sichtbar. */
export interface PlayerPreset {
  id: number;
  name: string;
  mode: string;
  units: string[];
}
export const loadMyPresets = () => request<PlayerPreset[]>('/api/presets/mine');
export const saveMyPreset = (name: string, units: string[]) => post<PlayerPreset>('/api/presets/mine', { name, units });
export const deleteMyPreset = (id: number) => request<void>(`/api/presets/mine/${id}`, { method: 'DELETE' });
/** baseId: auch prüfen, ob der Zug von dieser Basis losfahren kann (Profil, Stromsystem). */
export const checkTrain = (units: string[], baseId?: number) =>
  post<{ error?: string; mode?: string; name?: string }>('/api/trains/check', { units, base_id: baseId ?? 0 });
/** Was kann von der Basis nicht losfahren? ID → Grund (fehlt = passt). */
export interface BaseFit {
  units: Record<string, string>;
  presets: Record<string, string>;
}
export const loadBaseFit = (baseId: number) => request<BaseFit>(`/api/bases/${baseId}/fit`);

export interface TrainSpec {
  summary: string;
  length_m: number;
  mass_t: number;
  power_kw: number;
  vmax_kmh: number;
  seats: number;
  capacity: number;
  price: number; // Cent
  cab_both_ends: boolean;
  needs_catenary: boolean;
  mode: string;
}

export interface Base {
  id: number;
  mode: string;
  gauge?: string;
  station_name: string;
  place?: string;
  stop_node?: number;
  slots: number;
  used: number;
  size_class: number;
  slot_price: number; // Cent
}

export interface Vehicle {
  id: number;
  cargo?: CargoLine[]; // Güter für den nächsten Zuglauf im Umlauf
  type: string;
  name: string;
  gauge: string;
  composition: string[];
  spec: TrainSpec;
  location_name?: string;
  place?: string; // fehlt = unterwegs
  at_base: boolean;
  value: number; // Verkaufserlös (Cent)
  home_base?: number;
  condition: number; // 1 = neu … 0
  broken: boolean; // nach Ausfall defekt
  repair_until?: string;
  repair_price: number; // Cent
  repair_minutes: number;
  schedule?: string; // Umlauf, in dem der Zug fährt
  schedule_id?: number;
}

export interface Me {
  player: Player;
  bases: Base[];
  vehicles: Vehicle[];
  game_speed: number;
  game_time: number;
  dev_mode: boolean;
  progress: { passengers: number; unlocked: string[] };
  satisfaction?: { score: number; factor: number; no_data?: boolean }; // Kundenzufriedenheit (Statusleiste)
  price_factor?: number; // Ereignis: Faktor auf Fahrzeugpreise (1 = keins)
  tutorial?: TutorialState;
  /** Spielversion und Neuigkeiten seit dem letzten Besuch (neueste zuerst) */
  release?: { current: string; unseen: ReleaseNote[] };
  /** Umläufe, die das Spiel ruhen lässt (Spieler länger weg oder Zuglauf passt nicht zum Netz) */
  suspended?: SuspendedSchedule[];
  /** Trassenkonflikte, die der Spieler lösen muss (Frist ab der ersten Anzeige) */
  conflicts?: ScheduleConflict[];
  world?: { id: string; name: string; name_en: string; portal: string } | null; // mehrere Welten: diese hier
}

/** Trassenkonflikt: Ein Zuglauf wartet beim Reservieren der Takttrassen mindestens 5 Spielminuten. */
export interface ScheduleConflict {
  schedule_id: number;
  name: string;
  other_id: number;
  other_name: string;
  other_player: string;
  own: boolean; // beide Umläufe gehören dir: keine Strafe
  waiting: boolean; // dein Umlauf wartet (sonst der andere)
  route: string; // Zuglauf, der wartet
  wait_s: number; // Spielsekunden
  game_time: number; // Abfahrt der Taktfahrt
  new?: boolean; // eben zum ersten Mal gezeigt
  stage: 'notice' | 'surcharge';
  next_in?: number; // Sekunden (Echtzeit) bis zur nächsten Stufe
  exempt?: boolean; // ohne Bildfahrplan nicht lösbar: keine Strafe
  checking?: boolean; // Umlauf seit dem Konflikt geändert: wird beim nächsten Reservieren geprüft
}
/** Vorschlag: Startminute um so viele Minuten verschieben (null = keine Verschiebung löst den Konflikt);
 * ready = false: wird noch gesucht, später wieder fragen. */
export const conflictShift = (id: number) =>
  request<{ ready: boolean; minutes?: number | null }>(`/api/schedules/${id}/conflict-shift`);
export const applyConflictShift = (id: number, minutes: number) =>
  post<{ offset_min: number }>(`/api/schedules/${id}/conflict-shift`, { minutes });

export interface ReleaseNote {
  version: string;
  date: string; // JJJJ-MM-TT
  title: string;
  title_en: string;
  items: { kind: 'neu' | 'geändert' | 'behoben'; text: string; text_en: string }[];
}
export interface SuspendedSchedule {
  id: number;
  name: string;
  reason: 'inactive' | 'network' | 'conflict';
  note?: string;
}
/** Neuigkeiten gesehen (seen_release = aktuelle Version). */
export const markReleaseSeen = () => post<void>('/api/releases/seen', {});

/** Tutorial „Erste Schritte“: Zustand und Fahrten (Fortschritt im Browser abgeleitet). */
export interface TutorialState {
  state: '' | 'done' | 'skipped';
  rewarded: boolean;
  runs_started: number;
  runs_arrived: number;
  hints?: string[]; // schon gezeigte Hinweise beim ersten Mal ("*" = keine mehr)
}
export const tutorialAction = (action: 'done' | 'skip' | 'restart' | 'hint' | 'hints_reset', hint?: string) =>
  post<{ rewarded: boolean; amount: number }>('/api/tutorial', { action, hint });

export interface Profile {
  points: { d: number; t: number }[];
  halts: { pos: number; d: number; arr: number; dep: number }[];
  length: number;
  duration: number;
  reversals?: number[];
  offset?: number; // Straßenbahn: Zugmitte so weit hinter der Halteposition
  waits?: { d: number; arr: number; dur: number; by?: number }[]; // by: Fahrt, auf die gewartet wird
  arounds?: number[] | null; // Lok setzt um (m ab Start); fehlt bei älteren Profilen
  push_start?: boolean; // beginnt geschoben (Lok hinten)
  flip_start?: boolean; // Zug mit Führerstand an beiden Enden beginnt umgedreht (Steuerwagen vorn)
  delay_by?: number; // Fahrt, wegen der die Abfahrt später ist
}

export interface Run {
  id: number;
  vehicle_id: number;
  player_id: number;
  player_name: string;
  vehicle_name: string;
  vehicle_type: string;
  composition: string[];
  attached?: number[]; // Flügelzug: angekuppelte eigene Züge (composition ist dann die des ganzen Zuges)
  route_name: string;
  route: RouteData;
  halt_names: string[];
  halt_tracks?: string[]; // je Halt „3|2“ (Gleis 3 statt 2) bzw. „|“, wenn der Zug dort vom festen Gleis ausweicht
  profile: Profile;
  departed_at: string;
  arrives_at: string;
  end_name: string;
  fee: number; // Cent
  charter?: string; // Sonderzug-Auftrag: Besteller (geschlossene Gesellschaft)
  revenue: number; // Cent
  capacity: number;
  halts_done: number;
  on_board: number;
  passengers: number;
  broken_since?: string; // liegengeblieben seit
  wagons: number; // beladene Güterwagen
  cargo_capacity?: Record<string, number>; // Güterwagen je Ladegattung
  fix_price?: number; // Cent
}

export const loadMe = () => request<Me>('/api/me');
/** Fahrzeugkatalog; Namen in der Spielersprache (name_en vom Server, sonst der deutsche Name). */
export const loadUnits = () =>
  request<{
    units: UnitType[];
    presets: Preset[];
    game_speed: number;
    resale_share: number;
    goods: Good[];
    families?: Family[];
    parts_fee_share?: number;
  }>('/api/units').then((r) => {
    if (lang() === 'en') for (const x of [...r.units, ...r.presets, ...(r.families ?? [])]) x.name = x.name_en || x.name;
    return r;
  });
export const createBase = (stopNode: number) => post<Base>('/api/bases', { stop_node: stopNode });
export const buyTrain = (baseId: number, what: { preset: string } | { units: string[] }) =>
  post<Vehicle>(`/api/bases/${baseId}/vehicles`, what);
export const rebuildTrain = (id: number, units: string[]) =>
  request<void>(`/api/vehicles/${id}`, { method: 'PATCH', body: JSON.stringify({ units }) });
export const sellVehicle = (id: number) => request<void>(`/api/vehicles/${id}`, { method: 'DELETE' });
export const dispatch = (vehicleId: number, routeId: number, attach: number[] = []) =>
  post<Run>('/api/runs', { vehicle_id: vehicleId, route_id: routeId, attach });
/** Laufende Fahrten (ids: nur diese); sent/received (Browserzeit) für den Abgleich mit der Serveruhr (clock.ts). */
export async function loadRuns(ids?: number[]) {
  const sent = Date.now();
  const res = await request<{ runs: Run[]; server_time: string; game_speed: number; game_time: number }>(
    ids ? `/api/runs?ids=${ids.join(',')}` : '/api/runs',
  );
  return { ...res, sent, received: Date.now() };
}
export const devGrant = (euro: number) => post<void>('/api/dev/grant', { euro });
/** Taktplaner Plus: gleichen Zug an seiner Heimatbasis kaufen (slot: bei voller Basis samt Stellplatz). */
export const duplicateVehicle = (id: number, slot: boolean) => post<Vehicle>(`/api/vehicles/${id}/duplicate`, { slot });
export const addSlot = (baseId: number) => post<void>(`/api/bases/${baseId}/slots`, {});

export interface Fee {
  track: number;
  stations: number;
  total: number;
}

export interface Quote {
  route_id: number;
  fee: Fee;
  duration: number; // Spielsekunden (mit Wartezeiten)
  delay: number; // spätere Abfahrt (Spielsekunden)
  wait: number; // Wartezeit unterwegs (Spielsekunden)
  error?: string;
}
export const loadQuotes = (vehicleId: number, attach: number[] = []) =>
  request<Quote[]>(`/api/vehicles/${vehicleId}/quotes${attach.length ? `?attach=${attach.join(',')}` : ''}`);

export interface LedgerEntry {
  at: string;
  amount: number;
  kind: string;
  text?: string; // alte Einträge
  msg?: string; // Meldung (beim Einlesen übersetzt)
}
export const loadLedger = () => request<LedgerEntry[]>('/api/ledger');

/** Fernfähre ins Ausland: Zielhafen, volle Stunden der Abfahrten und Ankünfte, Bahnreisende je Schiff. */
export interface FerryLine {
  dest: string;
  departs: number[];
  arrives: number[];
  per_week: number;
  passengers: number;
}

export interface StationInfo {
  name: string;
  freight?: FreightInfo; // Ladestelle (dann fehlt der Rest) bzw. Übergabepunkt/Umschlagplatz am Bahnhof
  mode: string;
  size_class: number;
  residents: number;
  jobs: number;
  leisure: number;
  base_price: number; // Cent
  bus: { feeders: number; lines: number; source: string; bonus: number };
  has_base?: boolean;
  handover?: 'passengers' | 'all'; // Übergabebahnhof am Rand des Spielgebiets
  ferry?: string[]; // Fährhafen: Inseln, deren Fährgäste hier umsteigen
  ferries?: FerryLine[]; // Fernfähren ins Ausland ab dem Hafen am Bahnhof
  free_start?: boolean;
  first_base?: boolean;
  departures?: Departure[]; // nächste Abfahrten (alle Betreiber)
  waiting: {
    service: number;
    factor: number;
    connect: Connectivity;
    total: number;
    per_day: number;
    by_destination: { key: string; name: string; n: number }[] | null;
    relations: { key: string; name: string; per_day: number; level: number; demand: number }[] | null; // Takt je Ziel
    events?: EventInfo[];
    excursion_target?: boolean; // Ausflugsziel: Erlebnistarif für Fahrten von und hierher
    excursionists?: number; // davon wartende Ausflügler (nur historische Züge)
  };
}

/** Abfahrt an einer Station; eigene Züge mit Zuglauf und Umlauf. */
export interface Departure {
  at: number; // Spielsekunden
  dest: string;
  own: boolean;
  route?: string;
  schedule_id?: number;
  schedule?: string;
}

/** Veranstaltung an einer Station (Messe, Konzert, Spiel) – Kalender ist vorhersagbar. */
export interface EventInfo {
  name: string;
  kind: string;
  label: string;
  day: number; // Spieltag
  from: number;
  to: number;
  visitors: number; // Besucher, die mit Bahn/Straßenbahn kommen (wenn verbunden)
}

export interface Connectivity {
  value: number;
  dests: number;
  need: number;
  hubs: { max_class: number; count: number; have: number; names?: string[] }[] | null;
  capacity: number;
  left_pct: number;
}
export const loadStation = (node: number) => request<StationInfo>(`/api/stations/at/${node}`);

export interface DestCount {
  key: string;
  name: string;
  n: number;
}
export interface WaitingAt {
  id: number; // Station
  name: string;
  lon: number;
  lat: number;
  n: number;
}
export const loadWaiting = () => request<WaitingAt[]>('/api/waiting');
export const loadRunLoad = (runId: number) =>
  request<{
    on_board: number;
    capacity: number;
    by_destination: DestCount[];
    cargo: CargoLine[];
    cargo_capacity: Record<string, number> | null;
  }>(`/api/runs/${runId}/load`);

export const fixRun = (runId: number) => post<void>(`/api/runs/${runId}/fix`, {});
export const repairVehicle = (id: number) => post<{ repair_until: string }>(`/api/vehicles/${id}/repair`, {});
export const BREAKDOWN_MINUTES = 10; // so lange steht ein liegengebliebener Zug, dann wird er abgeschleppt

// ── Freischaltungen und Takt ─────────────────────────────────────────────────

export interface UnlockInfo {
  id: string;
  name: string;
  description: string;
  price?: number; // Cent
  passengers?: number;
  requires?: string[];
  has: boolean;
  can_buy: boolean;
  reason?: string;
}
/** Freischaltungen; Name und Beschreibung in der Spielersprache (ul.<id>, ul.<id>.desc), sonst vom Server. */
export const loadUnlocks = () =>
  request<{ passengers: number; unlocks: UnlockInfo[] }>('/api/unlocks').then((r) => {
    for (const u of r.unlocks) {
      const name = `ul.${u.id}`, desc = `ul.${u.id}.desc`;
      if (hasKey(name)) u.name = t(name);
      if (hasKey(desc)) u.description = t(desc);
    }
    return r;
  });
export const buyUnlock = (id: string) => post<void>(`/api/unlocks/${id}`, {});

export interface Schedule {
  id: number;
  name: string;
  routes: number[];
  interval_min: number;
  offset_min: number;
  active: boolean;
  /** vom Spiel deaktiviert (ruhender Umlauf): Grund und Erklärung */
  suspended?: 'inactive' | 'network' | 'conflict';
  suspended_note?: string;
  hour_from: number;
  hour_to: number;
  days: number;
  parts?: number[][]; // Flügelzug: je Zeile die Zugteile (fehlt = gewöhnlicher Umlauf)
  vehicles: { vehicle_id: number; next_index: number; part: number }[];
  log: { at: string; text?: string; msg?: string; ok: boolean }[];
  next: number; // nächste Taktabfahrt (Spielsekunden), -1 = keine
  /** Einnahmen und Ausgaben der letzten 24 Spielstunden (Cent; Ausgaben positiv) */
  finance?: {
    runs: number;
    passengers: number;
    revenue: number;
    fees: number;
    reservation: number;
    surcharge: number;
    repairs: number;
  };
}
export const loadSchedules = () => request<Schedule[]>('/api/schedules');
export interface ScheduleRequest {
  name: string;
  routes: number[];
  interval_min: number;
  offset_min: number;
  vehicles: number[];
  hour_from: number;
  hour_to: number;
  days: number;
  parts?: number[][]; // Flügelzug
  vehicle_parts?: number[]; // Zugteil je Zug (Reihenfolge wie vehicles)
}
export const createSchedule = (s: ScheduleRequest) => post<Schedule>('/api/schedules', s);
export const setScheduleActive = (id: number, active: boolean) =>
  request<void>(`/api/schedules/${id}`, { method: 'PATCH', body: JSON.stringify({ active }) });
export const deleteSchedule = (id: number) => request<void>(`/api/schedules/${id}`, { method: 'DELETE' });

/** Sonderzug-Auftrag (historischer Zug von A nach B zu fester Zeit, geschlossene Gesellschaft). */
export interface Charter {
  id: number;
  title: string; // Besteller
  from_name: string;
  to_name: string;
  mode: string;
  gauge: string;
  depart_at: number; // Spielzeit (s)
  accept_by: number;
  fee: number; // Pauschale (Cent)
  penalty: number; // Vertragsstrafe (Cent)
  status: 'offered' | 'accepted' | 'running' | 'done' | 'late' | 'failed' | 'expired' | 'declined';
  run_id?: number;
  paid: number; // Cent (bei Ausfall negativ)
}
export interface CharterList {
  charters: Charter[];
  game_time: number;
  window: { early: number; late: number }; // s Spielzeit
}
export const loadCharters = () => request<CharterList>('/api/charters');
export const answerCharter = (id: number, accept: boolean) =>
  request<void>(`/api/charters/${id}/${accept ? 'accept' : 'decline'}`, { method: 'POST' });

export interface RunStatus {
  id: number;
  on_board: number;
  wagons: number;
  revenue?: number; // nur bei eigenen Fahrten
  broken_since?: string;
  fix_price?: number;
  arrives_at: string;
}
export const loadRunStatus = () => request<RunStatus[]>('/api/runs/status');

/** Rangliste der Welt (cmd/server/ranking.go): die ersten zehn, dazu der eigene Platz. */
export interface RankEntry {
  rank: number;
  name: string;
  boarded: number;
  pkm: number;
  wagons: number;
  me?: boolean;
}
export interface Ranking {
  days: number;
  players: number;
  rows: RankEntry[];
}
export const loadRanking = () => request<Ranking>('/api/ranking');
export const updateSchedule = (id: number, s: ScheduleRequest) =>
  request<Schedule>(`/api/schedules/${id}`, { method: 'PUT', body: JSON.stringify(s) });
// ── Bildfahrplan ─────────────────────────────────────────────────────────────

export interface HoldRef {
  r: number; // Zuglauf im Umlauf (Index)
  k: number; // Halt im Zuglauf (0 = Übergang vor der Abfahrt)
  s: number; // Spielsekunden
}
/** Anfasser im Bildfahrplan; vor einem Zuglauf an einer eigenen Basis (Automatische Wartung) mit
 *  Wartungsfenster: geschätzte Werkstattzeit und verfügbare Zeit (Spielsekunden). */
export interface TimetableHold extends HoldRef {
  base?: boolean;
  need?: number;
  wait?: number;
}
export interface TimetableVisit {
  i: number; // Station auf der Achse
  a: number; // Einfahrt (Spielsekunden)
  b: number; // Ausfahrt
  h?: TimetableHold; // planmäßige Wartezeit hier (eigene Umläufe, Vorschau); r = k = 0: Start, s = Startminute · 60
}
export interface TimetableTrain {
  kind: 'run' | 'res' | 'plan'; // laufend, reservierte Takttrasse, Vorschau
  part?: string; // Flügelzug: Zugteil der Vorschaulinie (A, B, …)
  mine: boolean;
  own: boolean;
  sid?: number; // eigener Umlauf
  interval_min?: number; // dessen Takt (Vorschau)
  label: string;
  player: string;
  schedule?: string;
  segs: TimetableVisit[][];
  conflicts?: { from: number; to: number; with: string }[]; // nur Vorschau: hier müsste jemand warten
}
/** Symmetrieminute (Freischaltung): gültige Minute, Abweichung je Achsenstation (s, + = zu spät). */
export interface TimetableSymmetry {
  minute: number;
  own: boolean; // eigene Minute des Umlaufs statt der des Netzes
  network: number;
  deviations: Record<string, number>;
  align_offset?: number; // Startminute, mit der der Umlauf symmetrisch liegt
}
export interface Timetable {
  schedule: { id: number; name: string; routes: string[]; interval_min: number; offset_min: number };
  symmetry: TimetableSymmetry | null;
  axis: {
    route: number;
    name: string;
    stations: { name: string; d: number; pass?: boolean; major?: boolean }[];
    double: boolean[]; // Abschnitt Station i … i+1 zweigleisig
  };
  now: number;
  from: number;
  to: number;
  plan?: boolean; // Planungsansicht: nur Taktlinien nach Plan
  own_times?: Record<string, [number, number]>; // je Station der Achse: Ein-/Ausfahrt des Umlaufs ab Taktabfahrt (s)
  trains: TimetableTrain[];
}
/** Bildfahrplan; plan: Planungsansicht (Musterfahrplan, ohne Zeitangabe morgen zur selben Stunde). */
export const loadTimetable = (id: number, route: number, from: number | null, span: number, plan = false) =>
  request<Timetable>(
    `/api/schedules/${id}/graph?route=${route}&span=${span}` +
      (from === null ? '' : `&from=${from}&to=${from + span}`) +
      (plan ? '&mode=plan' : ''),
  );
export const setScheduleOffset = (id: number, offsetMin: number) =>
  request<{ offset_min: number }>(`/api/schedules/${id}/offset`, {
    method: 'PUT',
    body: JSON.stringify({ offset_min: offsetMin }),
  });
export const setSymmetry = (id: number, minute: number, scope: 'network' | 'schedule' | 'reset') =>
  request<void>(`/api/schedules/${id}/symmetry`, { method: 'PUT', body: JSON.stringify({ minute, scope }) });
export const setHold = (id: number, h: HoldRef) =>
  request<void>(`/api/schedules/${id}/holds`, { method: 'PUT', body: JSON.stringify(h) });

/** Züge, die diese Zugläufe nicht fahren können (Vehikel-ID → Grund). */
export const scheduleFit = (routes: number[]) => post<{ unfit: Record<string, string> }>('/api/schedules/fit', { routes });

export const checkSchedule = (
  routes: number[],
  vehicles: number[],
  id?: number,
  parts?: number[][],
  vehicleParts?: number[],
  intervalMin?: number, // Flügelzug: Takt (ein Teil kann mit einer früheren Taktfahrt vereinigen)
) =>
  post<{ cycle_min?: number; parts_cycle_min?: number[]; error?: string }>('/api/schedules/check', {
    routes,
    vehicles,
    id,
    parts,
    vehicle_parts: vehicleParts,
    interval_min: intervalMin,
  });

// ── Nutzerkonto ──────────────────────────────────────────────────────────────

export interface AccountInfo {
  player: Player;
  stats: {
    runs: number;
    passengers: number;
    revenue: number;
    vehicles: number;
    bases: number;
    routes: number;
    schedules: number;
  };
  linked: string[]; // verknüpfte Anbieter
  providers: AuthProvider[]; // angebotene Anbieter
}
/** Spielersprache am Konto speichern (gilt auf allen Geräten). */
export const setLang = (lang: string) => request<void>('/api/account/lang', { method: 'PUT', body: JSON.stringify({ lang }) });
export const loadAccount = () => request<AccountInfo>('/api/account');
export const deleteAccount = (confirm: string) =>
  request<void>('/api/account', { method: 'DELETE', body: JSON.stringify({ confirm }) });

// ── Güterverkehr ─────────────────────────────────────────────────────────────

export interface Good {
  id: string;
  name: string;
  cargo: string; // Ladegattung
  tons: number;
  per_km: number;
}

export interface FreightOffer {
  to: string;
  to_name: string;
  good: string;
  good_name: string;
  cargo: string;
  km: number;
  wagons: number; // wartende Wagenladungen
  per_day: number;
  max: number;
  pay: number; // Euro je Wagen
  transfer?: boolean; // umgeschlagene Ladung, die am Umschlagplatz auf die Weiterfahrt wartet
}

export interface FreightInfo {
  key: string;
  name: string;
  category: string;
  label: string;
  produces: string[];
  consumes: string[];
  offers: FreightOffer[];
  waiting: number;
}

export interface FreightCustomer {
  key: string;
  name: string;
  label: string;
  produces: string[];
  consumes: string[];
  waiting: number;
  lon: number;
  lat: number;
  stops: number[];
  kind?: 'gateway' | 'hub' | 'transfer'; // Übergabepunkt, Umschlagplatz bzw. Umladestelle (Spurwechsel)
  waiting_goods?: Record<string, number>; // wartende Wagenladungen je Ware
}
export const loadFreightCustomers = () => request<FreightCustomer[]>('/api/freight/customers');

/** Güterströme eines Kunden: Punkt (Kunde, Umlade- oder Umschlagstelle). */
export interface FlowPoint {
  key: string;
  name: string;
  kind?: 'gateway' | 'hub' | 'transfer';
  lon: number;
  lat: number;
}
export interface Flow {
  from: FlowPoint;
  to: FlowPoint;
  via?: FlowPoint[];
  good: string;
  good_name: string;
  per_day: number;
  max: number;
  waiting: number;
  served: boolean;
}
export const loadFlows = (key: string) =>
  request<{ out: Flow[]; in: Flow[] }>(`/api/freight/flows?key=${encodeURIComponent(key)}`);

export interface CargoLine {
  to: string;
  to_name: string;
  via?: string; // fährt bis zu diesem Umschlagplatz
  via_name?: string;
  good: string;
  good_name: string;
  n: number;
}

/** Ladegattungen der Güterwagen (siehe internal/freight). */
export const CARGO_LABEL: Record<string, string> = {
  schuett: t('cargo.schuett'),
  silo: t('cargo.silo'),
  kessel: t('cargo.kessel'),
  flach: t('cargo.flach'),
  stueck: t('cargo.stueck'),
  container: t('cargo.container'),
  auto: t('cargo.auto'),
};

// ── Statistik ───────────────────────────────────────────────────────────────

export interface StatPoint {
  bucket: number; // Spielstunde bzw. Spieltag
  runs: number;
  boarded: number;
  wagons: number;
  fares: number; // Cent
  freight: number;
  fees: number;
  left_behind: number;
  delay_s: number;
  breakdowns: number;
  pkm: number;
  ckm: number;
  repair: number; // Cent, negativ
  invest: number; // Cent, negativ
  sales: number; // Cent, positiv
}

export interface StatRoute {
  route_id: number;
  route_name: string;
  schedule?: string;
  runs: number;
  starter_runs: number;
  boarded: number;
  left_behind: number;
  peak: number;
  peak_at: string;
  fares: number;
  freight: number;
  fees: number;
  wagons: number;
  breakdowns: number;
  load: number;
  crowd: number;
  result: number; // Cent
  delay_per_run: number; // Spielsekunden
}

export interface StatStation {
  key: string;
  name: string;
  boarded: number;
  alighted: number;
  left_behind: number;
  halts: number;
  left_share: number;
}

export interface StatHint {
  level: 'bad' | 'warn' | 'info';
  text: string;
  route_id?: number;
  station?: string;
}

export interface Statistics {
  range: 'hours' | 'days';
  now: number;
  bucket: number;
  series: StatPoint[];
  routes: StatRoute[];
  top_stations: StatStation[];
  bottom_stations: StatStation[];
  hints: StatHint[];
  satisfaction: SatisfactionInfo;
  sat_top: StationSat[];
  sat_bottom: StationSat[];
  day: HourSums[]; // Tagesprofil (24 Stunden), Summen über den Zeitraum
  day_span: number; // so viele Tage umfasst der Zeitraum (für das Mittel je Tag)
}

export interface HourSums {
  hour: number;
  boarded: number;
  left_behind: number;
  pkm: number;
  crowd_pkm: number;
}

/** Fahrgastfluss je Halt (Summen über die Fahrten; durch runs geteilt: Mittel je Fahrt). */
export interface HaltFlow {
  idx: number;
  key: string;
  name: string;
  runs: number;
  boarded: number;
  alighted: number;
  left_behind: number;
  load: number; // Fahrgäste nach dem Halt
  seats: number;
  capacity: number;
  through: number; // Durchfahrende (Umlauf, Flügelzug): bleiben im Zug, nicht bei ein/aus
}

export interface PassengerFlow {
  targets: { key: string; name: string; boarded: number }[];
  target: string; // „s:12“ Umlauf, „r:7“ Zuglauf ohne Umlauf
  routes: { route_id: number; name: string; runs: number; halts: HaltFlow[] }[];
  hours: [number, number];
  keep_days: number;
}

export const loadPassengerFlow = (target: string, hours: string) =>
  request<PassengerFlow>(`/api/statistics/flow?target=${encodeURIComponent(target)}&hours=${encodeURIComponent(hours)}`);

export const loadStatistics = (range: 'hours' | 'days') => request<Statistics>(`/api/statistics?range=${range}`);

export interface SatPart {
  key: string;
  label: string;
  weight: number;
  score: number; // 0–100
  detail: string;
}

export interface SatisfactionInfo {
  score: number;
  factor: number;
  no_data?: boolean;
  parts: SatPart[];
  bonus?: { label: string; points: number; detail: string }; // Ansehen (historische Züge), schon in score enthalten
  malus?: { label: string; points: number; detail: string }; // Ansehen: Gleiswechsel (points negativ), schon in score enthalten
}

export interface StationSat {
  key: string;
  name: string;
  score: number;
  worst: SatPart;
}

// ── Infrastrukturkasse und Nachrichten ──────────────────────────────────────

export interface InfraPoint {
  bucket: number;
  fees: number; // Cent, Gebühren aller Spieler
  own: number; // davon eigene
  wear: number; // negativ
  track: number; // negativ
  stations: number; // negativ
  state: number; // negativ (Entnahme des Landes)
  other: number;
}

export interface FeeFactors {
  level: number;
  size: number;
  event: number;
  total: number;
  assets: number; // Cent
  week: number; // Cent
}

export interface InfraInfo {
  balance: number; // Cent
  fee_level: number;
  upkeep_day: number; // Cent, letzte 24 Spielstunden
  reserve_days: number;
  warming?: boolean; // noch kein ganzer Spieltag gemessen
  factors: FeeFactors;
  price_factor: number;
  event_fee_until: number;
  event_price_until: number;
  series: InfraPoint[];
  bucket: number;
  first: number;
  now: number;
}

export interface News {
  id: number;
  at: string;
  game_time: number;
  kind: 'event' | 'fee' | 'state' | 'unlock' | 'size' | 'random' | 'charter' | 'suspended';
  title: string;
  body?: string;
  lon?: number;
  lat?: number;
}

export const loadInfra = (range: 'hours' | 'days') => request<InfraInfo>(`/api/infra?range=${range}`);
export const loadNews = () => request<News[]>('/api/news');
