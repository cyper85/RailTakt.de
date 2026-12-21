-- Kontenverzeichnis (eigene Datenbank, z. B. railtakt_accounts): welche Welten es gibt und auf welcher
-- Welt ein Konto spielt. Gemeinsam für Portal und alle Welten; der Spielstand selbst liegt in der
-- Datenbank der Welt. Wird beim Start von Portal und Welten angelegt, falls nicht vorhanden.
CREATE SCHEMA IF NOT EXISTS accounts;

-- Welt: trägt sich beim Start ihres Servers selbst ein (WORLD_ID, WORLD_NAME, … , PUBLIC_URL).
CREATE TABLE IF NOT EXISTS accounts.world (
    id         text PRIMARY KEY,                -- kurz, z. B. de, de2, benelux (Subdomain)
    name       text NOT NULL,                   -- Anzeige deutsch, z. B. Deutschland
    name_en    text NOT NULL DEFAULT '',        -- … englisch (leer = name)
    region     text NOT NULL DEFAULT '',        -- Spielgebiet deutsch, z. B. Deutschland
    region_en  text NOT NULL DEFAULT '',
    url        text NOT NULL,                   -- öffentliche Adresse ohne / am Ende
    open       boolean NOT NULL DEFAULT true,   -- false: keine neuen Spieler
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- Konto: ein Spieler auf genau einer Welt. Der Name gilt über alle Welten. player_id ist die ID in der
-- Datenbank der Welt (NULL, bis die Welt das Konto bei der ersten Übergabe angelegt hat).
CREATE TABLE IF NOT EXISTS accounts.account (
    id         serial PRIMARY KEY,
    name       text NOT NULL UNIQUE,
    world_id   text NOT NULL REFERENCES accounts.world,
    player_id  int,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (world_id, player_id)
);

-- Anmeldungen bei OAuth-Anbietern (nur deren feste Kennung, wie game.identity) – je Anbieter höchstens
-- eine pro Konto.
CREATE TABLE IF NOT EXISTS accounts.identity (
    provider   text NOT NULL,
    subject    text NOT NULL,
    account_id int NOT NULL REFERENCES accounts.account ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (provider, subject),
    UNIQUE (account_id, provider)
);

-- Erstanmeldung im Portal: Anbieter hat bestätigt, Welt und Name fehlen noch (kurzlebig).
CREATE TABLE IF NOT EXISTS accounts.pending (
    token_hash bytea PRIMARY KEY,
    provider   text NOT NULL,
    subject    text NOT NULL,
    expires_at timestamptz NOT NULL
);

-- Einmalige Schlüssel zwischen Portal und Welt (nur ihr SHA-256):
--   login  – Portal → Welt: anmelden (beim ersten Mal Spieler anlegen)
--   link   – Welt → Portal: dieses Konto will einen weiteren Anbieter verknüpfen
--   linked – Portal → Welt: Anbieter ist verknüpft, in der Welt nachtragen
CREATE TABLE IF NOT EXISTS accounts.ticket (
    token_hash bytea PRIMARY KEY,
    kind       text NOT NULL,
    world_id   text NOT NULL,
    account_id int NOT NULL REFERENCES accounts.account ON DELETE CASCADE,
    provider   text NOT NULL DEFAULT '',
    subject    text NOT NULL DEFAULT '',
    expires_at timestamptz NOT NULL
);
