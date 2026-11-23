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
