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
    geom        geometry(LineString, 4326) NOT NULL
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
    geom     geometry(Point, 4326) NOT NULL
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
