-- Spielstand. Wird beim Serverstart angelegt, falls nicht vorhanden, und überlebt
-- jeden Neuimport des Netzes.
CREATE SCHEMA IF NOT EXISTS game;

CREATE TABLE IF NOT EXISTS game.route (
    id              serial PRIMARY KEY,
    name            text NOT NULL,
    plan            jsonb NOT NULL,        -- stabile Form: Entscheidungen, verankert an OSM
    steps           jsonb NOT NULL,        -- aufgelöste Form für network_version: [{path, dir}]
    halts           jsonb NOT NULL,        -- Positionen der Halte in steps
    length_m        double precision NOT NULL,
    network_version text NOT NULL,         -- Importstand, zu dem steps/halts passen
    status          text NOT NULL DEFAULT 'ok',  -- ok | review
    problem         text,                  -- Grund, falls status = review
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);

-- Ergänzungen (idempotent, damit bestehende Datenbanken nachziehen)
ALTER TABLE game.route ADD COLUMN IF NOT EXISTS any_track jsonb NOT NULL DEFAULT '[]';
-- Durchfahrten durch Bahnhofsbereiche mit beliebigem Gleis (Einfahrtspositionen), siehe network.Route.AnyPass
ALTER TABLE game.route ADD COLUMN IF NOT EXISTS any_pass jsonb NOT NULL DEFAULT '[]';
-- Betriebshalte (Positionen, auch in halts enthalten), siehe network.Route.OpHalts
ALTER TABLE game.route ADD COLUMN IF NOT EXISTS op_halts jsonb NOT NULL DEFAULT '[]';

-- Spieler (vorerst nur mit Namen, ohne Passwort)
CREATE TABLE IF NOT EXISTS game.player (
    id             serial PRIMARY KEY,
    name           text NOT NULL UNIQUE,
    vehicle_tokens int NOT NULL DEFAULT 2,   -- Startausstattung: 2 Fahrzeuge …
    base_tokens    int NOT NULL DEFAULT 1,   -- … und 1 Basis (bis es eine Wirtschaft gibt)
    created_at     timestamptz NOT NULL DEFAULT now()
);

ALTER TABLE game.route ADD COLUMN IF NOT EXISTS player_id int REFERENCES game.player;

-- Basis: Bahnhof einer Verkehrsart, an dem man Fahrzeuge bekommt, verkauft und umbaut.
CREATE TABLE IF NOT EXISTS game.base (
    id           serial PRIMARY KEY,
    player_id    int NOT NULL REFERENCES game.player,
    mode         text NOT NULL,              -- rail | tram | narrow_gauge
    station_name text NOT NULL,
    stop         jsonb NOT NULL,             -- HaltRef (stabil über Importe)
    gauge        text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now()
);

-- Fahrzeug: steht im Inventar eines Bahnhofs (location) oder ist unterwegs (location = NULL).
CREATE TABLE IF NOT EXISTS game.vehicle (
    id            serial PRIMARY KEY,
    player_id     int NOT NULL REFERENCES game.player,
    type          text NOT NULL,
    name          text NOT NULL,
    gauge         text NOT NULL DEFAULT '',
    location      jsonb,                     -- HaltRef des Bahnhofs, an dem es steht
    location_name text,
    created_at    timestamptz NOT NULL DEFAULT now()
);

-- Fahrt: ein Fahrzeug auf einem Zuglauf, mit berechnetem Fahrtverlauf.
CREATE TABLE IF NOT EXISTS game.run (
    id              serial PRIMARY KEY,
    vehicle_id      int NOT NULL REFERENCES game.vehicle ON DELETE CASCADE,
    player_id       int NOT NULL REFERENCES game.player,
    route_id        int REFERENCES game.route ON DELETE SET NULL,
    route_name      text NOT NULL,
    steps           jsonb NOT NULL,          -- Zuglauf in der Form von network_version
    halts           jsonb NOT NULL,
    halt_names      jsonb NOT NULL,
    profile         jsonb NOT NULL,          -- Fahrtverlauf (Spielsekunden)
    network_version text NOT NULL,
    departed_at     timestamptz NOT NULL,
    arrives_at      timestamptz NOT NULL,
    end_stop        jsonb NOT NULL,          -- HaltRef des Zielbahnhofs
    end_name        text NOT NULL,
    status          text NOT NULL DEFAULT 'running'  -- running | arrived
);
CREATE INDEX IF NOT EXISTS run_running ON game.run (status) WHERE status = 'running';

-- Zugbildung: Reihenfolge der Fahrzeuge (Einheiten-IDs aus dem Katalog), vorne → hinten.
-- NULL bei älteren Zügen – dann gilt die Zusammenstellung des früheren Zugtyps.
ALTER TABLE game.vehicle ADD COLUMN IF NOT EXISTS composition jsonb;

-- ── Wirtschaft (Phase 6) ────────────────────────────────────────────────────
-- Geld ersetzt die Kontingente (vehicle_tokens/base_tokens werden nicht mehr benutzt).
-- Beträge in Cent.
ALTER TABLE game.player ADD COLUMN IF NOT EXISTS money bigint NOT NULL DEFAULT 2000000;

-- Basis: Stellplätze (Fahrzeuglimit) und Größenklasse beim Kauf
ALTER TABLE game.base ADD COLUMN IF NOT EXISTS slots int NOT NULL DEFAULT 2;
ALTER TABLE game.base ADD COLUMN IF NOT EXISTS size_class int NOT NULL DEFAULT 7;

-- Fahrzeug gehört zu einer Heimatbasis (belegt dort einen Stellplatz)
ALTER TABLE game.vehicle ADD COLUMN IF NOT EXISTS home_base int REFERENCES game.base ON DELETE SET NULL;
UPDATE game.vehicle v SET home_base = (SELECT min(b.id) FROM game.base b WHERE b.player_id = v.player_id)
WHERE home_base IS NULL;

-- Fahrt: Gebühr, Fahrgäste und Abrechnung Halt für Halt
ALTER TABLE game.run ADD COLUMN IF NOT EXISTS fee bigint NOT NULL DEFAULT 0;
ALTER TABLE game.run ADD COLUMN IF NOT EXISTS revenue bigint NOT NULL DEFAULT 0;
ALTER TABLE game.run ADD COLUMN IF NOT EXISTS capacity int NOT NULL DEFAULT 0;
ALTER TABLE game.run ADD COLUMN IF NOT EXISTS halt_keys jsonb;              -- Stationsschlüssel je Halt
ALTER TABLE game.run ADD COLUMN IF NOT EXISTS halts_done int NOT NULL DEFAULT 0;  -- schon abgerechnete Halte
ALTER TABLE game.run ADD COLUMN IF NOT EXISTS load jsonb NOT NULL DEFAULT '[]';    -- Fahrgäste im Zug
ALTER TABLE game.run ADD COLUMN IF NOT EXISTS passengers double precision NOT NULL DEFAULT 0; -- eingestiegen insgesamt
-- Fahrten von vor der Wirtschaft gelten als abgerechnet
UPDATE game.run SET halts_done = jsonb_array_length(halts) WHERE halt_keys IS NULL AND halts_done = 0;
CREATE INDEX IF NOT EXISTS run_pending ON game.run (id) WHERE halt_keys IS NOT NULL;

-- Kontobuchungen
CREATE TABLE IF NOT EXISTS game.ledger (
    id        bigserial PRIMARY KEY,
    player_id int NOT NULL REFERENCES game.player,
    at        timestamptz NOT NULL DEFAULT now(),
    amount    bigint NOT NULL,            -- Cent, negativ = Ausgabe
    kind      text NOT NULL,              -- start, base, slot, vehicle, rebuild, sale, fee, fares, dev
    text      text NOT NULL,
    run_id    int REFERENCES game.run ON DELETE SET NULL
);
CREATE INDEX IF NOT EXISTS ledger_player ON game.ledger (player_id, id DESC);
CREATE UNIQUE INDEX IF NOT EXISTS ledger_run_fares ON game.ledger (run_id) WHERE kind = 'fares';

-- Zustand des Fahrgastmodells (Wartende, Versorgung) – regelmäßig gesichert
CREATE TABLE IF NOT EXISTS game.traffic_state (
    id       int PRIMARY KEY,
    data     jsonb NOT NULL,
    saved_at timestamptz NOT NULL DEFAULT now()
);

-- ── Betrieb (Phase 7) ───────────────────────────────────────────────────────
-- Wartehalte der Trassenbuchung (zum Nachrechnen bei Neuplanung)
ALTER TABLE game.run ADD COLUMN IF NOT EXISTS waits jsonb NOT NULL DEFAULT '[]';
-- Störung: verdeckt ausgewürfelte Stelle (m ab Start); NULL = keine
ALTER TABLE game.run ADD COLUMN IF NOT EXISTS breakdown_d double precision;
ALTER TABLE game.run ADD COLUMN IF NOT EXISTS push_start boolean NOT NULL DEFAULT false; -- Zug beginnt geschoben (Lok hinten)
-- liegengeblieben seit / an Stelle (Zugmitte, m ab Start)
ALTER TABLE game.run ADD COLUMN IF NOT EXISTS broken_since timestamptz;
ALTER TABLE game.run ADD COLUMN IF NOT EXISTS broken_at_d double precision;

-- Verschleiß: Zustand 1 (neu) … 0; nach einem Ausfall defekt bis zur Reparatur
ALTER TABLE game.vehicle ADD COLUMN IF NOT EXISTS condition double precision NOT NULL DEFAULT 1;
ALTER TABLE game.vehicle ADD COLUMN IF NOT EXISTS broken boolean NOT NULL DEFAULT false;
ALTER TABLE game.vehicle ADD COLUMN IF NOT EXISTS repair_until timestamptz;

-- ── Freischaltungen und Takt (Phase 8) ──────────────────────────────────────
CREATE TABLE IF NOT EXISTS game.unlock (
    player_id int NOT NULL REFERENCES game.player,
    unlock_id text NOT NULL,
    at        timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (player_id, unlock_id)
);

-- Umlauf: Zugläufe im Kreis, erster Zuglauf im festen Takt (Spielzeit), Fahrzeuge fahren reihum.
CREATE TABLE IF NOT EXISTS game.schedule (
    id           serial PRIMARY KEY,
    player_id    int NOT NULL REFERENCES game.player,
    name         text NOT NULL,
    routes       jsonb NOT NULL,          -- Zuglauf-IDs in Reihenfolge
    interval_min int NOT NULL,            -- Takt in Spielminuten
    offset_min   int NOT NULL DEFAULT 0,  -- Minute der ersten Abfahrt (ab Mitternacht Spielzeit)
    active       boolean NOT NULL DEFAULT true,
    last_slot    bigint,                  -- zuletzt bediente Abfahrt (Nummer ab Spielbeginn)
    created_at   timestamptz NOT NULL DEFAULT now()
);

-- Fahrzeuge eines Umlaufs und welcher Zuglauf als Nächstes dran ist (0 = wartet auf die Taktabfahrt)
CREATE TABLE IF NOT EXISTS game.schedule_vehicle (
    schedule_id int NOT NULL REFERENCES game.schedule ON DELETE CASCADE,
    vehicle_id  int NOT NULL REFERENCES game.vehicle ON DELETE CASCADE,
    next_index  int NOT NULL DEFAULT 0,
    PRIMARY KEY (schedule_id, vehicle_id)
);
CREATE UNIQUE INDEX IF NOT EXISTS schedule_vehicle_once ON game.schedule_vehicle (vehicle_id);

CREATE TABLE IF NOT EXISTS game.schedule_log (
    id          bigserial PRIMARY KEY,
    schedule_id int NOT NULL REFERENCES game.schedule ON DELETE CASCADE,
    at          timestamptz NOT NULL DEFAULT now(),
    text        text NOT NULL,
    ok          boolean NOT NULL DEFAULT true
);
CREATE INDEX IF NOT EXISTS schedule_log_recent ON game.schedule_log (schedule_id, id DESC);

-- ── Güterverkehr ─────────────────────────────────────────────────────────────
-- Güterwagen je Ladegattung und geladene Wagenladungen (siehe internal/freight)
ALTER TABLE game.run ADD COLUMN IF NOT EXISTS cargo_capacity jsonb NOT NULL DEFAULT '{}';
ALTER TABLE game.run ADD COLUMN IF NOT EXISTS cargo jsonb NOT NULL DEFAULT '[]';
ALTER TABLE game.run ADD COLUMN IF NOT EXISTS wagons_loaded int NOT NULL DEFAULT 0;
CREATE UNIQUE INDEX IF NOT EXISTS ledger_run_freight ON game.ledger (run_id) WHERE kind = 'freight';

-- Betriebszeit eines Umlaufs (Freischaltungen „Betriebszeiten“/„Betriebstage“):
-- Stunden [hour_from, hour_to), über Mitternacht wenn hour_from > hour_to; Wochentage als Bitmaske (Bit 0 = Mo)
ALTER TABLE game.schedule ADD COLUMN IF NOT EXISTS hour_from int NOT NULL DEFAULT 0;
ALTER TABLE game.schedule ADD COLUMN IF NOT EXISTS hour_to int NOT NULL DEFAULT 24;
ALTER TABLE game.schedule ADD COLUMN IF NOT EXISTS days int NOT NULL DEFAULT 127;

-- Einsteiger-Straßenbahn ist jetzt der Gotha T57: alte Zweiachser (und ihre Beiwagen) umstellen
UPDATE game.vehicle SET composition = replace(replace(composition::text, '"tram_beiwagen"', '"b57"'), '"tram_alt"', '"t57"')::jsonb
  WHERE composition::text LIKE '%"tram_alt"%';
UPDATE game.vehicle SET name = replace(name, 'Alte Straßenbahn', 'Gotha T57') WHERE name LIKE 'Alte Straßenbahn%';

-- Bus-Zubringer (Netzdaten, sonst in schema.sql): für Datenbanken von vor der Einführung
CREATE TABLE IF NOT EXISTS net.station_bus (
    station_id int PRIMARY KEY REFERENCES net.station ON DELETE CASCADE,
    feeders    double precision NOT NULL,
    lines      int NOT NULL,
    source     text NOT NULL
);

-- Schnellauswahl: eigene Zugzusammenstellungen eines Spielers (nur für ihn sichtbar)
CREATE TABLE IF NOT EXISTS game.player_preset (
    id         serial PRIMARY KEY,
    player_id  int NOT NULL REFERENCES game.player ON DELETE CASCADE,
    name       text NOT NULL,
    mode       text NOT NULL,
    units      jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS player_preset_player ON game.player_preset (player_id);

-- Statistik je Spieler, Zuglauf und Spielstunde (hour = Spielsekunden / 3600, abgerundet).
-- route_id 0 = keinem Zuglauf zugeordnet. Werte werden nur aufaddiert (siehe store/stats.go).
CREATE TABLE IF NOT EXISTS game.stat_route (
    player_id    int NOT NULL REFERENCES game.player ON DELETE CASCADE,
    route_id     int NOT NULL DEFAULT 0,
    hour         bigint NOT NULL,
    route_name   text NOT NULL DEFAULT '',
    runs         int NOT NULL DEFAULT 0,
    starter_runs int NOT NULL DEFAULT 0,               -- Fahrten mit Einsteiger-Material
    boarded      double precision NOT NULL DEFAULT 0,
    alighted     double precision NOT NULL DEFAULT 0,
    left_behind  double precision NOT NULL DEFAULT 0,  -- wollten mit, passten nicht hinein
    pkm          double precision NOT NULL DEFAULT 0,  -- Personenkilometer
    ckm          double precision NOT NULL DEFAULT 0,  -- Platzkilometer
    crowd_pkm    double precision NOT NULL DEFAULT 0,  -- Personenkilometer über den Sitzplätzen (Stehende)
    peak         double precision NOT NULL DEFAULT 0,  -- höchste Auslastung eines Abschnitts (0…1)
    peak_at      text NOT NULL DEFAULT '',             -- … auf welchem Abschnitt
    fares        bigint NOT NULL DEFAULT 0,            -- Cent
    freight      bigint NOT NULL DEFAULT 0,
    fees         bigint NOT NULL DEFAULT 0,
    wagons       int NOT NULL DEFAULT 0,               -- beladene Güterwagen
    delay_s      double precision NOT NULL DEFAULT 0,  -- Wartezeit gegenüber dem Plan (Spielsekunden)
    breakdowns   int NOT NULL DEFAULT 0,
    PRIMARY KEY (player_id, route_id, hour)
);
CREATE INDEX IF NOT EXISTS stat_route_hour ON game.stat_route (player_id, hour);

-- Statistik je Spieler, Station und Spielstunde (Halte der eigenen Züge).
CREATE TABLE IF NOT EXISTS game.stat_station (
    player_id   int NOT NULL REFERENCES game.player ON DELETE CASCADE,
    station_key text NOT NULL,
    hour        bigint NOT NULL,
    boarded     double precision NOT NULL DEFAULT 0,
    alighted    double precision NOT NULL DEFAULT 0,
    left_behind double precision NOT NULL DEFAULT 0,
    halts       int NOT NULL DEFAULT 0,
    PRIMARY KEY (player_id, station_key, hour)
);
CREATE INDEX IF NOT EXISTS stat_station_hour ON game.stat_station (player_id, hour);

-- Infrastrukturkasse (öffentliche Hand, gemeinsam für alle Spieler): Trassen- und Stationsentgelte
-- fließen hinein, die Instandhaltung geht ab. fee_level ist der Regelkreis-Faktor auf die Gebühren.
CREATE TABLE IF NOT EXISTS game.infra (
    id          int PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    balance     bigint NOT NULL,                    -- Cent
    fee_level   double precision NOT NULL DEFAULT 1,
    last_hour   bigint NOT NULL,                    -- zuletzt abgerechnete Spielstunde (Grundkosten)
    last_day    bigint NOT NULL,                    -- zuletzt ausgewerteter Spieltag (Regelkreis, Nachrichten)
    event_fee   double precision NOT NULL DEFAULT 1, -- Ereignis: Faktor auf die Gebühren …
    event_fee_until bigint NOT NULL DEFAULT 0,      -- … bis zu dieser Spielstunde
    event_price double precision NOT NULL DEFAULT 1, -- Ereignis: Faktor auf Fahrzeugpreise …
    event_price_until bigint NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS game.infra_ledger (
    id        bigserial PRIMARY KEY,
    at        timestamptz NOT NULL DEFAULT now(),
    hour      bigint NOT NULL,                      -- Spielstunde
    amount    bigint NOT NULL,                      -- Cent, + Einnahme der Kasse, − Ausgabe
    kind      text NOT NULL,                        -- fees, wear, track, stations, state, event
    player_id int REFERENCES game.player ON DELETE SET NULL,
    text      text NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS infra_ledger_hour ON game.infra_ledger (hour);
-- Wann wurde eine Strecke bzw. Station zuletzt genutzt (für die Grundkosten der Instandhaltung)?
CREATE TABLE IF NOT EXISTS game.infra_path_use (
    path_id   int PRIMARY KEY,
    last_hour bigint NOT NULL
);
CREATE TABLE IF NOT EXISTS game.infra_station_use (
    station_key text PRIMARY KEY,
    class       int NOT NULL,
    last_hour   bigint NOT NULL
);

-- Nachrichten (Fenster „Nachrichten“): global (player_id NULL) oder für einen Spieler.
-- key verhindert doppelte Meldungen (z. B. dieselbe Veranstaltung).
CREATE TABLE IF NOT EXISTS game.news (
    id        bigserial PRIMARY KEY,
    at        timestamptz NOT NULL DEFAULT now(),
    game_time double precision NOT NULL,
    player_id int REFERENCES game.player ON DELETE CASCADE,
    kind      text NOT NULL,                        -- event, fee, state, unlock, size, random
    key       text NOT NULL,
    title     text NOT NULL,
    body      text NOT NULL DEFAULT '',
    lon       double precision,
    lat       double precision
);
CREATE UNIQUE INDEX IF NOT EXISTS news_key ON game.news (coalesce(player_id, 0), key);
CREATE INDEX IF NOT EXISTS news_recent ON game.news (id DESC);

-- Zufallsereignisse mit Wirkung auf die Nachfrage (Stadtfest u. Ä.): Faktor je Station bis …
CREATE TABLE IF NOT EXISTS game.demand_event (
    station_key text NOT NULL,
    factor      double precision NOT NULL,
    until_hour  bigint NOT NULL,
    PRIMARY KEY (station_key, until_hour)
);

-- Taktplanung: planmäßige Wartezeiten je Umlauf ([{r, route, k, s}]) und an der Fahrt ([{k, s}])
ALTER TABLE game.schedule ADD COLUMN IF NOT EXISTS holds jsonb NOT NULL DEFAULT '[]';
ALTER TABLE game.run ADD COLUMN IF NOT EXISTS holds jsonb NOT NULL DEFAULT '[]';
ALTER TABLE game.run ADD COLUMN IF NOT EXISTS op_halts jsonb NOT NULL DEFAULT '[]';

-- Takttrassen (Ausbaustufe B): Reservierung je Taktfahrt (Slot) und Zuglauf im Umlauf
CREATE TABLE IF NOT EXISTS game.reservation (
    id              serial PRIMARY KEY,
    schedule_id     int NOT NULL REFERENCES game.schedule ON DELETE CASCADE,
    player_id       int NOT NULL,
    slot            bigint NOT NULL,
    route_idx       int NOT NULL,
    route_id        int NOT NULL,
    route_name      text NOT NULL,
    dep             double precision NOT NULL,  -- Abfahrt (Spielsekunden)
    steps           jsonb NOT NULL,
    halts           jsonb NOT NULL,
    holds           jsonb NOT NULL DEFAULT '[]',
    profile         jsonb NOT NULL,
    length_m        double precision NOT NULL,
    tram            boolean NOT NULL DEFAULT false,
    network_version text NOT NULL,
    fee             bigint NOT NULL,            -- Reservierungsgebühr (Cent)
    status          text NOT NULL DEFAULT 'reserved',  -- reserved | used | expired
    run_id          int,
    created_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (schedule_id, slot, route_idx)
);
CREATE INDEX IF NOT EXISTS reservation_open ON game.reservation (status) WHERE status = 'reserved';
-- Taktfahrt, die ein Zug gerade fährt (für die Reservierungen seiner weiteren Zugläufe)
ALTER TABLE game.schedule_vehicle ADD COLUMN IF NOT EXISTS slot bigint;

-- Historische Züge (Dez. 2026): Fahrten je Zuglauf und Stunde – für das Ansehen (Bonus auf die Zufriedenheit).
ALTER TABLE game.stat_route ADD COLUMN IF NOT EXISTS historic_runs int NOT NULL DEFAULT 0;

-- Sonderzug-Aufträge (Dez. 2026, historische Züge Stufe D, siehe store/charters.go). Zeiten in Spielsekunden.
CREATE TABLE IF NOT EXISTS game.charter (
    id          serial PRIMARY KEY,
    player_id   int NOT NULL REFERENCES game.player ON DELETE CASCADE,
    title       text NOT NULL,                     -- Besteller
    from_key    text NOT NULL,                     -- Stationsschlüssel Start …
    to_key      text NOT NULL,                     -- … und Ziel
    from_name   text NOT NULL,
    to_name     text NOT NULL,
    mode        text NOT NULL,
    gauge       text NOT NULL DEFAULT '',
    depart_at   double precision NOT NULL,         -- Abfahrt am Start
    accept_by   double precision NOT NULL,         -- annehmen bis
    fee         bigint NOT NULL,                   -- Pauschale (Cent)
    penalty     bigint NOT NULL,                   -- Vertragsstrafe bei Ausfall (Cent)
    status      text NOT NULL DEFAULT 'offered',   -- offered | accepted | running | done | late | failed | expired | declined
    run_id      int REFERENCES game.run ON DELETE SET NULL,
    to_index    int NOT NULL DEFAULT 0,            -- Halt der Fahrt am Ziel
    paid        bigint NOT NULL DEFAULT 0,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS charter_player ON game.charter (player_id, status);

-- Buchungen je Fahrt (Finanzen je Umlauf, siehe store/schedule_finance.go)
CREATE INDEX IF NOT EXISTS ledger_run ON game.ledger (run_id);

-- Leistung (Dez. 2026): Fahrten mit noch nicht abgerechneten Halten (ListPendingRuns, alle 2 s) nur unter
-- den jüngsten suchen – sonst wird die ganze Fahrtentabelle durchsucht; Takttrassen nach Abfahrt.
DROP INDEX IF EXISTS game.run_pending;
CREATE INDEX IF NOT EXISTS run_departed ON game.run (departed_at);
CREATE INDEX IF NOT EXISTS reservation_dep ON game.reservation (dep);
-- letzte Ankunft eines Fahrzeugs (Standort, Wende) und beförderte Fahrgäste eines Spielers (Freischaltungen)
CREATE INDEX IF NOT EXISTS run_vehicle ON game.run (vehicle_id, arrives_at);
CREATE INDEX IF NOT EXISTS run_player ON game.run (player_id) INCLUDE (passengers);
-- Takttrasse: Ankunft als Spalte (ReservationSlots liest sonst die Fahrdauer aus jedem Profil);
-- Umsatz eines Spielers je Buchungsart und Zeit (WeekRevenue, häufig)
ALTER TABLE game.reservation ADD COLUMN IF NOT EXISTS arr double precision
    GENERATED ALWAYS AS (dep + coalesce((profile->>'duration')::float8, 0)) STORED;
-- mit amount, damit die Summe allein aus dem Index kommt (Index-Only-Scan statt Tabellenzugriff je Zeile)
CREATE INDEX IF NOT EXISTS ledger_player_kind_amount ON game.ledger (player_id, kind, at) INCLUDE (amount);
DROP INDEX IF EXISTS game.ledger_player_kind;
-- Das Ledger wächst nur: Ohne häufiges Vacuum sind gerade die frischen Zeilen (die WeekRevenue liest)
-- nicht als sichtbar markiert, und der Index-Only-Scan muss doch in die Tabelle. Standard wäre erst
-- nach 20 % neuen Zeilen.
-- Verdichtung (CompactLedger): Routinebuchungen werden nach LedgerCompactAge je Spieler, Art und Stunde
-- zu einer Zeile zusammengefasst; entries = Zahl der Einzelbuchungen (NULL = Einzelbuchung).
ALTER TABLE game.ledger ADD COLUMN IF NOT EXISTS entries int;
CREATE UNIQUE INDEX IF NOT EXISTS ledger_compact ON game.ledger (player_id, kind, at) WHERE entries IS NOT NULL;
ALTER TABLE game.ledger SET (autovacuum_vacuum_insert_scale_factor = 0.01, autovacuum_vacuum_insert_threshold = 2000);

-- Gefahrene Fahrten werden nach einiger Zeit gelöscht (PurgeRuns) – was daraus gezählt wird, steht hier:
-- Gesamtsummen der gelöschten Fahrten je Spieler (Freischaltungen, Nutzerkonto) …
CREATE TABLE IF NOT EXISTS game.player_totals (
    player_id  int PRIMARY KEY REFERENCES game.player ON DELETE CASCADE,
    runs       bigint NOT NULL DEFAULT 0,
    passengers double precision NOT NULL DEFAULT 0,
    revenue    bigint NOT NULL DEFAULT 0
);
-- … und Finanzen je Umlauf und Spielstunde (beim Buchen gezählt).
CREATE TABLE IF NOT EXISTS game.stat_schedule (
    schedule_id int NOT NULL REFERENCES game.schedule ON DELETE CASCADE,
    player_id   int NOT NULL,
    hour        bigint NOT NULL,
    runs        int NOT NULL DEFAULT 0,
    passengers  double precision NOT NULL DEFAULT 0,
    revenue     bigint NOT NULL DEFAULT 0,
    fees        bigint NOT NULL DEFAULT 0,
    reservation bigint NOT NULL DEFAULT 0,
    surcharge   bigint NOT NULL DEFAULT 0,
    repairs     bigint NOT NULL DEFAULT 0,
    PRIMARY KEY (schedule_id, hour)
);
CREATE INDEX IF NOT EXISTS stat_schedule_player ON game.stat_schedule (player_id, hour);
CREATE INDEX IF NOT EXISTS reservation_run ON game.reservation (run_id) WHERE run_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS charter_run ON game.charter (run_id) WHERE run_id IS NOT NULL;

-- Anmeldung über OAuth-Anbieter (OpenStreetMap, Google, GitHub, Discord). Vom Anbieter nur seine feste
-- Kennung des Nutzers (subject) – keine E-Mail, kein Name. Ein Spieler kann mehrere Anbieter verknüpfen.
CREATE TABLE IF NOT EXISTS game.identity (
    provider   text NOT NULL,
    subject    text NOT NULL,
    player_id  int NOT NULL REFERENCES game.player ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (provider, subject),
    UNIQUE (player_id, provider)
);
-- Sitzungen: im Cookie ein Zufallsschlüssel, hier nur sein SHA-256.
CREATE TABLE IF NOT EXISTS game.session (
    token_hash bytea PRIMARY KEY,
    player_id  int NOT NULL REFERENCES game.player ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS session_player ON game.session (player_id);
-- Erstanmeldung: Anbieter hat bestätigt, der Spielername fehlt noch (kurzlebig).
CREATE TABLE IF NOT EXISTS game.auth_pending (
    token_hash bytea PRIMARY KEY,
    provider   text NOT NULL,
    subject    text NOT NULL,
    expires_at timestamptz NOT NULL
);
-- Tutorial „Erste Schritte“ (Dez. 2026): NULL = läuft, 'done' = abgeschlossen, 'skipped' = übersprungen.
-- Spieler von vorher bekommen es nicht (Standardwert beim Anlegen der Spalte), neue schon.
ALTER TABLE game.player ADD COLUMN IF NOT EXISTS tutorial text DEFAULT 'skipped';
ALTER TABLE game.player ALTER COLUMN tutorial SET DEFAULT NULL;
-- Belohnung höchstens einmal je Spieler – auch nach einem Neustart des Tutorials.
CREATE UNIQUE INDEX IF NOT EXISTS ledger_tutorial ON game.ledger (player_id) WHERE kind = 'tutorial';
-- Hinweise beim ersten Mal (Dez. 2026): Schlüssel der schon gezeigten Hinweise.
ALTER TABLE game.player ADD COLUMN IF NOT EXISTS hints text[] NOT NULL DEFAULT '{}';
-- Baustellengleise (Dez. 2026): Spalte für Netzstände von vorher (der Importer legt sie selbst an).
ALTER TABLE IF EXISTS net.path ADD COLUMN IF NOT EXISTS construction boolean NOT NULL DEFAULT false;
-- U-Bahn (Dez. 2026): Lage der Stromschiene und Lichtraumprofil – bis zum nächsten Import leer
ALTER TABLE IF EXISTS net.path ADD COLUMN IF NOT EXISTS rail_contact text;
ALTER TABLE IF EXISTS net.path ADD COLUMN IF NOT EXISTS profile text;
-- Zugsicherung (Dez. 2026): ETCS, LZB, PZB je Gleis – bis zum nächsten Import leer
ALTER TABLE IF EXISTS net.path ADD COLUMN IF NOT EXISTS protection text;
-- Güter über Zuglaufgrenzen im Umlauf (Dez. 2026): cargo_ahead = Haltekeys der folgenden Zugläufe
-- (Vorausschau beim Beladen); vehicle.cargo = Ladung, die der Zug in den nächsten Zuglauf mitnimmt.
ALTER TABLE game.run ADD COLUMN IF NOT EXISTS cargo_ahead jsonb;
ALTER TABLE game.vehicle ADD COLUMN IF NOT EXISTS cargo jsonb;
-- Flügelzug (Dez. 2026): gekuppelte Fahrt mehrerer eigener Züge. attached = weitere Fahrzeuge hinter
-- dem führenden (vehicle_id), composition = Zugbildung der ganzen Fahrt (NULL: die des Fahrzeugs),
-- breakdown_vehicle = welches Fahrzeug bei einem Ausfall defekt ist (NULL: das führende).
ALTER TABLE game.run ADD COLUMN IF NOT EXISTS attached int[] NOT NULL DEFAULT '{}';
ALTER TABLE game.run ADD COLUMN IF NOT EXISTS composition jsonb;
ALTER TABLE game.run ADD COLUMN IF NOT EXISTS breakdown_vehicle int;
CREATE INDEX IF NOT EXISTS run_attached ON game.run USING gin (attached) WHERE attached <> '{}';
-- Flügelzug im Umlauf (Dez. 2026): parts = je Zeile (Zuglauf) die Zugteile, die ihn fahren, z. B.
-- [[0,1],[0],[1],[0],[1],[0,1]]; NULL = ein Zug fährt alle Zeilen (gewöhnlicher Umlauf).
-- schedule_vehicle.part: Zugteil (Fahrzeugpool), in dem der Zug fährt.
ALTER TABLE game.schedule ADD COLUMN IF NOT EXISTS parts jsonb;
ALTER TABLE game.schedule_vehicle ADD COLUMN IF NOT EXISTS part int NOT NULL DEFAULT 0;
-- Symmetrieminute (Dez. 2026): je Spieler (Netz) und optional je Umlauf (NULL = die des Netzes).
ALTER TABLE game.player ADD COLUMN IF NOT EXISTS sym_minute int NOT NULL DEFAULT 0;
ALTER TABLE game.schedule ADD COLUMN IF NOT EXISTS sym_minute int;
-- Neuigkeiten und Besuche (Dez. 2026): seen_release = zuletzt gesehene Spielversion (internal/release;
-- NULL = noch keine, dann zeigt das Spiel alle Einträge), last_seen_at = letzter Besuch (höchstens
-- stündlich nachgeführt). Bestehende Spieler beginnen mit „jetzt“ – sonst ruhten ihre Umläufe sofort.
ALTER TABLE game.player ADD COLUMN IF NOT EXISTS seen_release text;
ALTER TABLE game.player ADD COLUMN IF NOT EXISTS last_seen_at timestamptz NOT NULL DEFAULT now();
-- Ruhende Umläufe (Dez. 2026): vom Spiel deaktiviert (active = false), ohne Kosten für den Spieler.
-- suspended = Grund ('inactive': Spieler länger weg, 'network': Zuglauf nach einem Import nicht fahrbar),
-- NULL = nicht vom Spiel deaktiviert (vom Spieler angehalten oder aktiv).
ALTER TABLE game.schedule ADD COLUMN IF NOT EXISTS suspended text;
ALTER TABLE game.schedule ADD COLUMN IF NOT EXISTS suspended_at timestamptz;
ALTER TABLE game.schedule ADD COLUMN IF NOT EXISTS suspended_note text;
-- Komfort nach Verkehrsart (Dez. 2026): crowd_wpkm = Stehenden-Personenkilometer, gewichtet nach Zugart
-- (Straßenbahn/U-Bahn ¼, S-Bahn-Bauart ½, sonst voll; game.StandingWeight) – zählt für die Zufriedenheit.
-- crowd_pkm bleibt der tatsächliche Wert. Ältere Zeilen übernehmen ihn (Gewicht 1).
ALTER TABLE game.stat_route ADD COLUMN IF NOT EXISTS crowd_wpkm double precision NOT NULL DEFAULT 0;
UPDATE game.stat_route SET crowd_wpkm = crowd_pkm WHERE crowd_wpkm = 0 AND crowd_pkm > 0;
-- Fahrgastfluss (Dez. 2026): je Umlauf (0 = Fahrt ohne Umlauf), Zuglauf, Halt (Index) und Spielstunde.
-- load/seats/capacity: Summen über die Fahrten (Besetzung nach dem Halt) – geteilt durch runs ergibt
-- das den Mittelwert je Fahrt. Bleibt 7 Spieltage.
CREATE TABLE IF NOT EXISTS game.stat_halt (
    player_id   int NOT NULL REFERENCES game.player ON DELETE CASCADE,
    schedule_id int NOT NULL DEFAULT 0,
    route_id    int NOT NULL DEFAULT 0,
    idx         int NOT NULL,
    hour        bigint NOT NULL,
    station_key text NOT NULL DEFAULT '',
    name        text NOT NULL DEFAULT '',
    runs        int NOT NULL DEFAULT 0,
    boarded     double precision NOT NULL DEFAULT 0,
    alighted    double precision NOT NULL DEFAULT 0,
    left_behind double precision NOT NULL DEFAULT 0,
    load        double precision NOT NULL DEFAULT 0,
    seats       double precision NOT NULL DEFAULT 0,
    capacity    double precision NOT NULL DEFAULT 0,
    PRIMARY KEY (player_id, schedule_id, route_id, idx, hour)
);
CREATE INDEX IF NOT EXISTS stat_halt_hour ON game.stat_halt (hour);

-- Durchgehende Fahrgäste im Umlauf und Flügelzug (Dez. 2026): pax_ahead = je Weiterfahrt desselben Zuges
-- die Haltekeys (Liste von Listen); through = Durchfahrende am Halt (Endhalt: übergeben, Starthalt:
-- aus der vorigen Fahrt) – sie zählen nicht bei ein/aus.
ALTER TABLE game.run ADD COLUMN IF NOT EXISTS pax_ahead jsonb;
ALTER TABLE game.stat_halt ADD COLUMN IF NOT EXISTS through double precision NOT NULL DEFAULT 0;

-- Gleiswechsel bei Konflikten (Dez. 2026): Halte der Fahrten (ohne Start und Betriebshalte) und davon die
-- mit festem Gleis, an denen der Zug auf ein anderes ausgewichen ist – Abzug „Gleiswechsel“ auf die Zufriedenheit.
ALTER TABLE game.stat_route ADD COLUMN IF NOT EXISTS halts int NOT NULL DEFAULT 0;
ALTER TABLE game.stat_route ADD COLUMN IF NOT EXISTS track_changes int NOT NULL DEFAULT 0;
-- je Halt der Fahrt „Gl. 3 statt 2“, wenn der Zug dort vom festen Gleis ausgewichen ist (sonst leer; NULL = nirgends)
ALTER TABLE game.run ADD COLUMN IF NOT EXISTS halt_tracks jsonb;
-- Spielersprache (Dez. 2026, docs/spielkonzept.md 11f): 'de' | 'en'; '' = noch nicht gewählt (das Spiel
-- übernimmt dann die des Browsers). Bestehende Spieler haben auf Deutsch angefangen und behalten es.
ALTER TABLE game.player ADD COLUMN IF NOT EXISTS lang text NOT NULL DEFAULT 'de';
ALTER TABLE game.player ALTER COLUMN lang SET DEFAULT '';
-- Meldungen als Code mit Parametern statt deutschem Text (Dez. 2026, Mehrsprachigkeit Stufe 3,
-- internal/msg): neue Einträge speichern die Meldung als JSON, alte behalten ihren Text (Rückfall).
ALTER TABLE game.ledger ADD COLUMN IF NOT EXISTS msg jsonb;
ALTER TABLE game.schedule_log ADD COLUMN IF NOT EXISTS msg jsonb;
-- Trassenkonflikte (Dez. 2026, docs/spielkonzept.md „Trassenkonflikte“): changed_at = letzte Änderung des
-- Umlaufs durch den Spieler (NULL: seit dem Anlegen unverändert) – der jüngere zweier Umläufe muss einen
-- Konflikt lösen. schedule_conflict: je Paar (schedule_id muss lösen, other_id hat Vorrang) der zuletzt
-- beim Reservieren gesehene Konflikt; shown_at = dem Spieler zuerst gezeigt (Beginn der Frist),
-- surcharge_at = Konfliktzuschlag seit, checked_at = ohne Bildfahrplan und ohne Lösung per Startminute
-- zuletzt geprüft (dann keine Strafe), suggest_min = zuletzt vorgeschlagene Verschiebung der Startminute.
ALTER TABLE game.schedule ADD COLUMN IF NOT EXISTS changed_at timestamptz;
CREATE TABLE IF NOT EXISTS game.schedule_conflict (
    schedule_id  int NOT NULL REFERENCES game.schedule ON DELETE CASCADE,
    other_id     int NOT NULL REFERENCES game.schedule ON DELETE CASCADE,
    waiting_id   int NOT NULL,
    route_name   text NOT NULL,
    wait_s       double precision NOT NULL,
    game_time    double precision NOT NULL,
    seen         int NOT NULL DEFAULT 1,
    first_seen   timestamptz NOT NULL DEFAULT now(),
    last_seen    timestamptz NOT NULL DEFAULT now(),
    shown_at     timestamptz,
    surcharge_at timestamptz,
    checked_at   timestamptz,
    suggest_min  int,
    suggest_at   timestamptz,
    PRIMARY KEY (schedule_id, other_id)
);
