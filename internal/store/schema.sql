-- Ebene 1: aus OSM abgeleitetes Netz. Wird bei jedem Import komplett neu aufgebaut.
DROP SCHEMA IF EXISTS net CASCADE;
CREATE SCHEMA net;

CREATE TABLE net.node (
    id          bigint PRIMARY KEY,          -- OSM-Node-ID; negativ = von uns erzeugt
    kind        text NOT NULL,               -- switch, crossing, slip, end, border, stop, joint
    degree      int NOT NULL,
    can_reverse boolean NOT NULL,
    tagged      boolean NOT NULL,
    geom        geometry(Point, 4326) NOT NULL
);

CREATE TABLE net.path (
    id          int PRIMARY KEY,
    from_node   bigint NOT NULL REFERENCES net.node,
    to_node     bigint NOT NULL REFERENCES net.node,
    railway     text NOT NULL,
    gauge       text,
    electrified text,
    voltage     text,
    service     text,
    usage       text,
    maxspeed    text,
    name        text,
    ref         text,
    length_m    double precision NOT NULL,
    osm_ways    bigint[] NOT NULL,
    node_ids    bigint[] NOT NULL,           -- alle Nodes entlang des Pfades (für stabile Verankerung von Zugläufen)
    geom        geometry(LineString, 4326) NOT NULL,
    speeds      jsonb,                       -- Höchstgeschwindigkeit je Abschnitt und Richtung (network.SpeedSeg)
    construction boolean NOT NULL DEFAULT false, -- Baustellengleis (befahrbar, Langsamfahrstelle)
    rail_contact text,                       -- Stromschiene: top, side, bottom (OSM electrified:rail)
    profile      text,                       -- U-Bahn-Lichtraumprofil (network.ProfileWidth)
    protection   text                        -- Zugsicherung: etcs, lzb, pzb (mit ;), aus railway:etcs/lzb/pzb
);

-- Erlaubte Übergänge an einem Knoten (in beide Richtungen befahrbar).
-- end_x: 0 = Pfadanfang (from_node), 1 = Pfadende (to_node)
CREATE TABLE net.transition (
    node_id bigint NOT NULL REFERENCES net.node,
    path_a  int NOT NULL REFERENCES net.path,
    end_a   smallint NOT NULL,
    path_b  int NOT NULL REFERENCES net.path,
    end_b   smallint NOT NULL,
    angle   real NOT NULL
);

CREATE TABLE net.station (
    id       int PRIMARY KEY,
    osm_type text,
    osm_id   bigint,
    name     text,
    mode     text NOT NULL,
    db_category int,                         -- Stationskategorie 1–7: DB-Preisklasse aus OSM bzw. ihr Gegenstück (internal/world/categories.go)
    residents   double precision,            -- Einwohner im Einzugsgebiet (aus Gebäuden)
    jobs        double precision,            -- Arbeits-/Ausbildungsplätze
    leisure     double precision,            -- Freizeitwert
    top_leisure text,
    size_score  double precision,
    size_class  int,                         -- 1 sehr groß … 7 sehr klein
    kind        text NOT NULL DEFAULT 'passenger', -- passenger | freight (Güterkunde) | handover (Übergabebahnhof)
    handover    text,                        -- Übergabebahnhof: passengers | all (auch Güter und Fernverkehr)
    freight_cat text,                        -- Kundenart (siehe internal/freight)
    freight_area_ha double precision,        -- Fläche des Kunden
    yard_km     double precision,            -- Rangiergleise im Umkreis (km, ohne Werksflächen) → Umschlagplätze
    ferry       text,                        -- Fährhafen: Inseln, deren Fährgäste hier umsteigen (getrennt durch |)
    geom     geometry(Point, 4326) NOT NULL
);

-- Bus-Zubringer je Station (internal/busfeed): aus GTFS, sonst OSM-Buslinien. Wird beim Import
-- und mit importer -bus-only neu berechnet.
CREATE TABLE net.station_bus (
    station_id int PRIMARY KEY REFERENCES net.station ON DELETE CASCADE,
    feeders    double precision NOT NULL,   -- Zubringer-Busse je Tag
    lines      int NOT NULL,                -- Buslinien in der Nähe
    source     text NOT NULL                -- gtfs | osm
);

-- Veranstaltungsorte je Station (internal/demand, Veranstaltungskalender in internal/traffic)
CREATE TABLE net.station_venue (
    station_id int NOT NULL REFERENCES net.station ON DELETE CASCADE,
    osm_type   text,
    osm_id     bigint,
    name       text,
    kind       text NOT NULL,             -- messe | halle | stadion
    visitors   double precision NOT NULL  -- Besucher je Veranstaltung
);

CREATE TABLE net.stop_position (
    id        int PRIMARY KEY,
    station_id int NOT NULL REFERENCES net.station,
    node_id   bigint NOT NULL REFERENCES net.node,
    source    text NOT NULL,                 -- osm, platform, generated
    track_ref text,
    name      text,
    osm_type  text,
    osm_id    bigint,
    geom      geometry(Point, 4326) NOT NULL
);

CREATE TABLE net.signal (
    id        int PRIMARY KEY,
    path_id   int NOT NULL REFERENCES net.path,
    offset_m  double precision NOT NULL,
    direction smallint NOT NULL,             -- +1 in Pfadrichtung, -1 dagegen
    source    text NOT NULL,                 -- osm, virtual
    block     boolean NOT NULL,
    type      text NOT NULL,
    ref       text,
    osm_id    bigint,
    geom      geometry(Point, 4326) NOT NULL
);

-- Vorfeld-Zonen: Bereiche, in denen der Betrieb den Weg wählt.
CREATE TABLE net.zone (
    id       int PRIMARY KEY,
    name     text NOT NULL,
    switches int NOT NULL,
    stops    int NOT NULL,
    ports    int NOT NULL,
    track_m  double precision NOT NULL,
    geom     geometry(Geometry, 4326)          -- Umriss (nach dem Import aus den Pfaden berechnet)
);
CREATE TABLE net.zone_node (zone_id int NOT NULL REFERENCES net.zone, node_id bigint NOT NULL REFERENCES net.node);
CREATE TABLE net.zone_path (zone_id int NOT NULL REFERENCES net.zone, path_id int NOT NULL REFERENCES net.path);
-- Ein- und Ausgänge: Pfad-Ende am Zonenknoten, der Pfad führt aus der Zone hinaus.
CREATE TABLE net.zone_port (zone_id int NOT NULL REFERENCES net.zone, path_id int NOT NULL REFERENCES net.path, path_end smallint NOT NULL);

CREATE TABLE net.issue (
    id       serial PRIMARY KEY,
    kind     text NOT NULL,
    message  text NOT NULL,
    osm_type text,
    osm_id   bigint,
    geom     geometry(Point, 4326)
);

CREATE TABLE net.import_meta (
    key   text PRIMARY KEY,
    value jsonb NOT NULL
);

-- Ebene 2: eigene Ergänzungen und Korrekturen. Überlebt jeden Neuimport.
-- Verankert über OSM-Referenzen + Geometrie, nicht über interne IDs.
CREATE SCHEMA IF NOT EXISTS custom;

CREATE TABLE IF NOT EXISTS custom.stop_position_override (
    id          serial PRIMARY KEY,
    station_osm_type text NOT NULL,
    station_osm_id   bigint NOT NULL,
    track_ref   text,
    geom        geometry(Point, 4326) NOT NULL,   -- gewünschte Position (wird aufs Gleis gelegt)
    note        text,
    created_at  timestamptz NOT NULL DEFAULT now()
);

-- Korrekturen der Güterkunden: Kundenart oder Name festlegen bzw. Fläche ausschließen.
-- Verankert über das OSM-Objekt der Fläche (siehe scripts/prepare-freight.sh).
CREATE TABLE IF NOT EXISTS custom.freight_override (
    osm_type   text NOT NULL,
    osm_id     bigint NOT NULL,
    category   text,                 -- leer = automatisch erkannt
    name       text,                 -- leer = aus OSM
    exclude    boolean NOT NULL DEFAULT false,
    note       text,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (osm_type, osm_id)
);

-- Korrekturen der Freizeitziele (Freizeitwert, Veranstaltungsort). Verankert über das OSM-Objekt
-- (siehe scripts/prepare-context.sh, Export mit @type/@id). Leere Felder = automatisch.
CREATE TABLE IF NOT EXISTS custom.leisure_override (
    osm_type       text NOT NULL,
    osm_id         bigint NOT NULL,
    visitors       double precision,  -- Freizeitwert (Besucher pro Tag im Alltag)
    event_kind     text,              -- messe | halle | stadion; '' = kein Veranstaltungsort
    event_visitors double precision,  -- Besucher je Veranstaltung
    name           text,
    note           text,
    created_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (osm_type, osm_id)
);
