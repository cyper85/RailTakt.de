# Architektur von RailTakt

Überblick über Aufbau, Datenfluss und Bausteine des Programms – zum Einarbeiten und Wiederfinden.
Was gespielt wird und warum, steht in [spielkonzept.md](spielkonzept.md); der Betrieb auf dem Server in
[installation.md](installation.md); die Technik des Güterverkehrs in
[gueterverkehr-technik.md](gueterverkehr-technik.md). Stand: Dezember 2026.

## 1. Überblick

```
 OpenStreetMap (Geofabrik-Auszüge)          GTFS-Fahrpläne (Bus-Zubringer)
          │
          ▼  scripts/prepare-*.sh  (osmium, im Container „osmium“)
 data/*.osm.pbf, *.geojsonseq, *.geojson
          │
          ▼  cmd/importer  (einmalig bzw. bei Netz-Updates)
 PostgreSQL/PostGIS ── Schema net     (Netz, bei jedem Import neu)
                     ├ Schema custom  (eigene Korrekturen, bleibt)
                     └ Schema game    (Spielstand, bleibt)
          ▲
          │  pgx
 cmd/server  (ein Go-Prozess)
   ├ HTTP-API (/api/…), Vektorkacheln, statische Seiten aus web/
   ├ Netz als Graph im Speicher (graphCache, lädt nach neuem Import selbst neu)
   └ Spielbetrieb im 2-s-Takt: Fahrten, Fahrgast- und Gütermodell, Kasse, Wartung …
          ▲
          │  JSON, Binärblock, Vektorkacheln
 Browser: frontend/ (TypeScript, MapLibre, Vite) → gebaut nach web/play/
```

Grundsätze:

- **Ein Prozess, Zustand im Speicher.** Der Server hält Netz, Fahrgast- und Gütermodell im
  Arbeitsspeicher und sichert das Fahrgastmodell minütlich und beim Beenden in die Datenbank
  (`game.traffic_state`). Alles andere (Spieler, Zugläufe, Umläufe, Buchungen) steht sofort in `game`.
- **Rechnen statt simulieren.** Fahrgäste und Güter werden nicht einzeln bewegt; je Relation gibt es
  einen Bestand, der bei Bedarf mit einer geschlossenen Formel nachgeführt wird (`internal/traffic`).
- **Netz aus OSM, stabil über Importe.** Zugläufe sind an OSM-Objekten verankert
  (`internal/network/route.go`) und werden nach einem Import neu nachgebaut.
- **Spielzeit** läuft viermal so schnell wie echte Zeit (`game.GameSpeed = 4`, Beginn `game.Epoch`,
  Tag 0 = Montag 0:00). Ein Spieltag dauert sechs echte Stunden.

## 2. Verzeichnisse

| Pfad | Inhalt |
|---|---|
| `cmd/server` | Spielserver: HTTP-API, Spielbetrieb, Auslieferung von `web/` |
| `cmd/importer` | baut das Schema `net` aus den aufbereiteten OSM-Daten |
| `cmd/econsim`, `cmd/buildingstats`, `cmd/busstats`, `cmd/unitsvg` | Hilfsprogramme (Abschnitt 8) |
| `internal/…` | Bibliotheken (Abschnitt 5) |
| `frontend/` | Spieloberfläche und Netz-Inspektor (TypeScript, Vite, Vitest) |
| `web/` | statische Seiten (Startseite, Hilfe, Neuigkeiten, Datenschutz, Impressum …), Icons; `web/en/` die englischen Fassungen (Startseite, Hilfe, Neuigkeiten, Datenschutz-Zusammenfassung), `web/news.js` zeigt die Release-Notes auf beiden Neuigkeiten-Seiten, `web/watch.js` auf der Startseite eine Karte „Zuschauen“ je Welt (über `/api/portal/worlds`, ohne Portal bleibt der Link auf `/play/`); `web/play/` ist das gebaute Frontend |
| `scripts/` | Datenaufbereitung und Icons (Abschnitt 8) |
| `data/` | Rohdaten und aufbereitete Dateien (nicht im Repo); `data/raw/` für Downloads |
| `docker/` | Dockerfiles für osmium und den Produktionsserver |
| `docs/` | Spielkonzept, Installation, Güterverkehr-Technik, diese Datei (mit arc42-Sichten), Bedrohungsmodell `threagile.yaml` |
| `AGENTS.md`, `CLAUDE.md`, `.kiro/steering/` | Hinweise für KI-Agenten (Doku nachziehen, Werkzeuge); `CLAUDE.md` und das Kiro-Steering binden `AGENTS.md` ein |

## 3. Importer (`cmd/importer`)

Liest die gefilterten OSM-Daten, baut das befahrbare Netz und schreibt es in einer Transaktion nach
`net` (alte Tabellen werden ersetzt). `-dry-run` rechnet nur und schreibt das Protokoll.

Ablauf (`main.go`):

1. **Laden** (`internal/osmdata`): Bahnobjekte aus `data/rail-<region>.osm.pbf` vollständig in den
   Speicher; Flächen möglicher Güterkunden aus `data/freight-<region>.geojsonseq` samt Korrekturen
   (`custom.freight_override`).
2. **Netz bauen** (`internal/topology`, `Build`), in dieser Reihenfolge:
   Baustellengleise aktivieren → Gleise auswählen → Stationen und Haltepositionen auflösen
   (Korrekturen aus `custom.stop_position_override`) → Güterkunden an Anschlussgleisen → Nachbarschaft
   → Spielwelt (`world.go`: Rand abschneiden, Übergabebahnhöfe an der Grenze) → Knoten klassifizieren →
   Pfade zwischen Knoten → Profile (Strom, Spur, Geschwindigkeit) → isolierte Güterkunden →
   Rangiergleise je Bahnhof (`yards.go`: Gleisgruppen mit `service=yard` ohne Werksflächen →
   `Station.YardKm`, im Protokoll „Rangierbahnhöfe“) → erlaubte Übergänge an Weichen → Signale und Blöcke → Bahnhofsbereiche (Zonen) → Statistik.
3. **Stationskategorie** (`categories.go`, `internal/world/categories.go`): außerhalb Deutschlands das
   Gegenstück zur DB-Preisklasse aus OSM – NS-Stationstypen aus `data/categories-<region>.csv`
   (`-categories`) und gepflegte Bahnhöfe des Gebiets (Belgien nach Einsteigern, Luxembourg Gare von
   Hand), zugeordnet über den Namen im Umkreis von 2,5 km; im Protokoll `category.matched/missing`.
4. **Bahnhofsgröße** (`internal/demand`): Einwohner, Arbeitsplätze, Freizeitwert je Station aus
   Gebäuden (`buildings-<region>.osm.pbf`) und Umgebung (`context-<region>.geojsonseq`), Korrekturen
   der Freizeitziele aus `custom.leisure_override` (`leisure.go`). Bei einer Spielwelt dazu das
   Einzugsgebiet der Übergabebahnhöfe aus den Orten jenseits der Grenze (`handover.go`,
   `places-<region>.osm.pbf`). Danach die Fährhäfen (`ferry.go`, `internal/ferry`,
   `ferry-<region>.geojsonseq`): Inselbewohner und -gäste zählen beim Bahnhof am Anleger der Inselfähre
   (`net.station.ferry`), Gleisnetz-Teile je Station gegen Inseln mit Gleisverbindung.
5. **Schreiben** (`internal/store`): Knoten, Pfade, Übergänge, Stationen, Haltepositionen, Signale,
   Zonen, Auffälligkeiten (`net.issue`), Kennzahlen und Importgebiet (`net.import_meta`: `stats`,
   `imported_at`, `region`).
6. **Bus-Zubringer** (`bus.go`, `internal/busfeed`): je Station Busse je Tag aus GTFS bzw. OSM-Buslinien
   (`net.station_bus`), Binnenfähren eingeschlossen (GTFS-Fährfahrten, sonst OSM-Fährlinien aus
   `ferry-<region>.geojsonseq`; ohne die Fähren zu Inseln mit Fährhafen). Mehrere GTFS-Feeds (je
   Verkehrsbetrieb oder Land, `gtfs-<region>-1.zip` …) wertet er einzeln aus und zählt sie je Station
   zusammen (`busfeed.Merge`). Allein neu berechnen: `-bus-only`.

Wichtige Schalter: `-region thueringen|germany|benelux` (setzt alle Dateinamen und das Rechteck), `-core` und
`-margin` (Spielwelt mit Kerngebiet und Rand), `-dry-run`, `-bus-only`, `-places`, `-ferry`.

Kreuzfahrtterminals und Fernfähren ins Ausland kommen nicht aus dem Import: Die kuratierten Listen in
`internal/network/ships.go` hängt der Server beim Laden des Netzes als Veranstaltungsorte an ihre
Bahnhöfe – nur die Einträge des Importgebiets (`Graph.Region` aus `net.import_meta`; Importe ohne
Angabe gelten als `germany`). Ebenso wählt er die Korridore (`world.Corridors`).

Der laufende Server merkt den neuen Import an `net.import_meta` und lädt Graph und Modelle neu – ohne
Neustart. Dabei bekommen Basen (`game.base.station_name`) und dort stehende Züge den aktuellen
Stationsnamen (`syncBaseNames` in `economy.go`); Halte selbst werden über Lage und OSM-Objekt gefunden,
nicht über den Namen.

## 4. Server (`cmd/server`)

### 4.1 Start (`main.go`)

Verbindung zur Datenbank (`DATABASE_URL`) → Spiel-Schema anlegen/migrieren (`store.MigrateGame`, aus
`internal/store/game.sql`) → Graph-Cache, Wirtschaft (`newEconomy`: Fahrgastmodell aus
`game.traffic_state`, Gütermodell) → HTTP-Routen registrieren → Spielbetrieb (`economy.run`) als
Goroutine → HTTP-Server auf `LISTEN_ADDR` (Standard `:8080`). Beim Beenden (SIGTERM) wird das
Fahrgastmodell gesichert. `DEV_MODE=1` schaltet Entwicklerfunktionen (`dev.go`) und den Profiler
(Port 6060) ein.

Mit `ACCOUNTS_DATABASE_URL` ist der Server eine **Welt** neben anderen (Abschnitt 4.4): Nach den Migrationen
verbindet er sich mit dem Kontenverzeichnis (`connectDirectory`), meldet die Welt an und gleicht seine
Spieler ab. `ROLE=portal` startet statt einer Welt das **Portal** (`runPortal`): kein Netz, keine Takt-Schleife.

### 4.2 Spielbetrieb (`economy.go`, `economy.run`)

Alle 2 Sekunden (`tickInterval`):

1. **Betrieb** (`operations.go`): Störungen auslösen, liegengebliebene Züge abschleppen.
2. **Abrechnung** (`economy.process`): alle fälligen Halte aller Fahrten – Aussteigen, Einsteigen
   (Fahrgastmodell), Laden und Entladen (Gütermodell), Fahrgeld und Frachterlöse buchen, Statistik.
   Fahrgäste und Güter über Zuglaufgrenzen: `paxahead.go`, `cargoahead.go`.
3. **Takt** (`runSchedules` in `schedules.go`, `reservations.go`): fällige Taktfahrten der Umläufe
   losschicken, Takttrassen reservieren (eine Transaktion je Umlauf, höchstens `reserveBudget` = 5 s je
   Takt – geprüft zwischen Umläufen, Taktfahrten und Zugläufen –, der Rest im nächsten; bei Konflikten Gleiswechsel unterwegs über `trackswitch.go`), Flügelzüge (`fluegel.go`), Übergabebahnhöfe (60 min Auslandsumlauf).
   Der Takt hält `bookMu`; Spieleraktionen, die buchen, warten so lange (Entstören höchstens 20 s,
   `fixLockWait`, dann Abbruchmeldung).
   Rechenzeit: Die Trassenbuchung (`game.book`) rechnet einen Zuglauf mit immer neuen Wartehalten
   durch; den wartehalt-unabhängigen Teil der Fahrzeitrechnung (Zellen mit Geschwindigkeitsgrenzen,
   Geschwindigkeiten je Abschnitt zwischen zwei Stopps) hält `profileBase` (`timing.go`) je Buchung;
   sie rechnet ab dem ersten geänderten Stopp weiter (Stand bei jeder Ankunft gemerkt). Der Gleiswechsel
   (`trackswitch.go`) probiert nur Bereiche, in denen ein Konflikt der Buchung liegt (`Booking.Conflicts`).
   Die Gebührenfaktoren je Abfahrt (`playerFeeFactors`, `infra.go`) lesen nur die Zusammensetzungen
   der Fahrzeuge; ihr Verkaufswert ist je Zusammensetzung zwischengespeichert (`vehicleResale`).
   In der Produktion `GOGC=200` und `GOMEMLIMIT` unter `mem_limit` (`docker-compose.prod.yaml`): Das
   Netz liegt dauerhaft im Speicher, sonst kostete die Speicherbereinigung fast die Hälfte der CPU.

Alle 30 s nach der Uhr (`houseInterval`; nicht nach Runden – ein langsamer Takt streckte sonst die Abstände): ETCS-Freischaltungen nachladen, automatische Wartung (`maintenance.go`),
Infrastrukturkasse (`infra.go`), Sonderzug-Aufträge (`charters.go`), ruhende Umläufe (`suspend.go`),
abgelaufene Sitzungen und alte Fahrten löschen, Kontoauszug verdichten.

Jede Minute (`saveInterval`): Fahrgastmodell an neue Zugläufe/Stationen anpassen (`refresh`),
Kundenzufriedenheit (`satisfaction.go`), Veranstaltungen, Zustand sichern. Einmal je Spieltag:
Nachrichten und Zufallsereignisse (`news.go`).

Langsame Abschnitte meldet `slowLog`; `querystats.go` zählt Datenbankabfragen je Abschnitt.
Trassenkonflikte (`conflicts.go`): Das Reservieren merkt sich je Zuglauf, wie lange er wegen fremder
Takttrassen wartet (`observedConflicts` → `game.schedule_conflict`) und berechnet bei ungelösten Konflikten
den Konfliktzuschlag (`reserveOne`). Im 30-s-Takt trägt `enforceConflicts` gelöste Konflikte aus und
setzt Fristen durch (Zuschlag, dann ruhend über `suspend`); `/api/me` liefert die Konflikte des Spielers
und startet damit die Frist. `GET/POST /api/schedules/{id}/conflict-shift` schlägt eine andere
Startminute vor (`shiftSuggestion`, gerechnet wie das Reservieren) bzw. übernimmt sie.
Kommt die Neuplanung (`replanRuns`) in 6 Durchläufen nicht zur Ruhe, nennt die Logzeile die
Änderungen je Durchlauf und die Fahrten, die sich jedes Mal änderten – mit Zuwachs an Wartezeit und
auf wen sie neu warten (`replanLog` über den Haken `replanTrace`, `operations.go`).

### 4.3 HTTP-API

Go-Standardrouter (`http.ServeMux` mit Methoden und Platzhaltern), gzip, Same-Origin-Prüfung. Gruppen
(je eine `register…API`):

| Datei | Bereich |
|---|---|
| `routes.go` | Zugläufe planen, prüfen, speichern, nachbauen; `graphCache` |
| `graphbin.go`, `nettiles.go`, `netjson.go` | Netz für den Browser: Binärblock `/api/graph`, Rasterzellen, vorbereitete große Antworten |
| `tiles.go`, `inspector.go` | Vektorkacheln für Spielkarte und Netz-Inspektor; `main.go`: GeoJSON-Ebenen `/api/layer/{name}` |
| `fleet.go`, `bases.go`, `vehicles.go`, `runs.go`, `presets.go` | Spieler, Basen, Fahrzeuge (Kauf, Umbau, Werkstatt), Fahrten (öffentlich lesbar; Einnahmen und Trassengebühr nur für den Besitzer, `ownStatus`), Zug-Editor; `trackswitch.go`: Gleiswahl bei Konflikten (Losschicken und Takttrassen) |
| `schedules.go`, `umlaufplan.go`, `fluegel.go`, `timetable.go`, `symmetry.go` | Umläufe, Taktplanung, Bildfahrplan, Symmetrieminute |
| `stations.go`, `departures.go`, `passengerflow.go` | Bahnhofsinfo, Abfahrten, Fahrgastfluss |
| `freight.go`, `hubs.go`, `corridors.go` | Güterkunden; Umschlagplätze (gepflegte Liste für Deutschland plus große Rangierbahnhöfe); Übergabebahnhöfe als Fahrgast- und Güterquelle (Korridore) |
| `player.go`, `stats.go`, `infra.go`, `news.go`, `charters.go` | Konto und Kontoauszug, Statistik, Infrastrukturkasse, Nachrichten, Sonderzüge |
| `ranking.go` | Rangliste der Welt `GET /api/ranking` (öffentlich): Fahrgäste der letzten 7 Spieltage aus `game.stat_route`, höchstens einmal je Minute berechnet; die ersten zehn plus der eigene Platz |
| `events.go` | Push-Kanal `GET /api/events` (Server-Sent Events): eigene Schleife alle 2 s, einmal für alle Verbindungen – Stand der Fahrten (ohne Einnahmen) und Wartenden nur als Änderungen (`set`/`del`, beim Verbinden `reset`), an Spieler Hinweise (`me`, `news`) ohne Daten und die geänderten Einnahmen der eigenen Fahrten (`revenue`); Lebenszeichen alle 15 s, höchstens 2.000 Verbindungen, davon 50 ohne Anmeldung (Zuschauer), wer nicht nachkommt, wird getrennt |
| `auth.go`, `account.go`, `tutorial.go`, `releases.go` | OAuth-Anmeldung (bzw. Übergabe vom Portal, Abschnitt 4.4), Nutzerkonto (mit Spielersprache `PUT /api/account/lang`), Tutorial und Hinweise, Neuigkeiten |
| `httpx.go` | Helfer: JSON, Fehler, angemeldeter Spieler, Transaktionen |

Alles andere unter `/` liefert `web/` aus.

**Meldungen an Spieler** (`internal/msg`, Konzept in `docs/spielkonzept.md` 11f): Der Server schickt keine
fertigen Sätze, sondern `{"code": "err.baseFull", "params": {"n": 4, "name": "Erfurt Hbf"}}`. Ein
`*msg.Msg` ist zugleich ein `error`: Gibt ein Handler ihn zurück (auch eingewickelt), ist das ein Fehler
des Spielers (HTTP 400, `{"error": <Meldung>}`); jeder andere Fehler wird geloggt und als `err.internal`
(HTTP 500) gemeldet. Parameter sind Text, Zahlen, verschachtelte Meldungen oder getypte Werte, die das
Frontend nach Sprache formatiert: `msg.Eur` (Cent), `msg.Min` (Dauer), `msg.Clock` (Spielzeit), `msg.Dec`
(Dezimalzahl), `msg.List` (Aufzählung). So kommen Fehler, Kontoauszug, Fahrtprotokoll, Nachrichten,
Prüfergebnisse von Zugläufen (`problem`, `notes`), Statistik-Hinweise und die Teilwerte der
Kundenzufriedenheit. Schlüsselgruppen: `err.*` Fehler, `auth.*` Anmeldung (als `?auth_error=<code>` in der
Adresse), `lg.*` Kontoauszug, `slog.*` Fahrtprotokoll, `news.*` Nachrichten, `net.*` Nachbau von
Zugläufen, `sat.*`/`stats.*` Statistik, `ul.<id>` Freischaltungen, `pf.*` Namen im Fahrgaststrom. `TestMessageKeysInDictionary` prüft,
dass jeder Code aus `msg.New("…")` im deutschen Wörterbuch steht; `Error()` liefert für Logs und Tests
`code{k=v}`.

**Übrige Texte in zwei Sprachen:** Fahrzeug- und Vorlagennamen hat der Katalog auf Deutsch und Englisch
(`internal/game/names_en.go`, `name_en` in `/api/units`); Zugnamen beim Kauf und Umbau entstehen in der
Spielersprache (`player.lang`). Release-Notes tragen beide Sprachen (`TitleEn`, `text_en`). Die englische
Hilfe `web/en/help.html` hat dieselben Anker wie `web/hilfe.html`; `TestHelpTranslationsInSync`
(`cmd/server/helpsync_test.go`) vergleicht Prüfsummen der deutschen Abschnitte mit den Vermerken in der
Übersetzung (`HELP_SYNC=1` setzt sie neu).

### 4.4 Welten und Portal (`worlds.go`, `portal.go`)

Mehrere Welten teilen sich eine PostgreSQL-Instanz, jede mit eigener Datenbank; dazu kommt das
Kontenverzeichnis (eigene Datenbank, Schema `accounts`, `internal/store/accounts.sql`/`accounts.go`).
Konzept: `docs/spielkonzept.md` 11i.

- **Portal** (`ROLE=portal`, `cmd/server/portal.go`) unter railtakt.de: liefert `web/` (Startseite, Hilfe,
  Rechtliches, Weltauswahl `welt.html`/`en/world.html` mit `world.js`), `/api/releases`,
  `/api/auth/providers`, die OAuth-Anmeldung (`registerOAuth` aus `auth.go`) und `/api/portal/worlds`,
  `/api/portal/pending`, `/api/portal/signup`. `/play/` leitet in die Welt aus Cookie `rt_world`, sonst
  `PORTAL_DEFAULT_WORLD`, sonst die erste offene. Stündlich räumt es abgelaufene Erstanmeldungen und Scheine.
- **Welt** (`cmd/server/worlds.go`): Welt-Angaben aus `WORLD_ID`, `WORLD_NAME`, `WORLD_NAME_EN`,
  `WORLD_REGION`, `WORLD_REGION_EN`, `WORLD_OPEN`, `PUBLIC_URL`; Portal unter `PORTAL_URL`. Statt eigener
  OAuth leitet `/auth/login/{anbieter}` zum Portal; `/auth/handoff?t=…` löst einen Schein ein und legt die
  Sitzung an (`worldPlayer`: vorhandenen Spieler nehmen oder anlegen). `/` leitet nach `/play/`. Konto
  löschen und Anbieter lösen ziehen das Verzeichnis nach, `/api/me` nennt die Welt (`world`).
- **Scheine** (`accounts.ticket`): Zufallswert, gespeichert nur SHA-256, einmalig (`TakeTicket` löscht beim
  Einlösen), an eine Welt gebunden; `login` 2 min, `link`/`linked` (Anbieter verknüpfen über das Portal)
  10 min.
- Ohne `ACCOUNTS_DATABASE_URL` bleibt alles wie zuvor: eine Welt mit eigener Anmeldung (`registerAuthAPI`).
- **Kartenstart** (`mapstart.go`, unabhängig vom Portal): `WORLD_START=lon,lat,zoom` (Standard Erfurt),
  öffentlich unter `GET /api/world/start`; Spiel und Netz-Inspektor springen beim ersten Aufruf ohne
  Ausschnitt in der Adresse dorthin (`jumpToWorldStart` in `frontend/src/basemap.ts`).

## 5. Bibliotheken (`internal/`)

| Paket | Aufgabe |
|---|---|
| `osmdata` | OSM-PBF in einfache eigene Typen laden |
| `geo` | Geometrie auf WGS84: Abstände, Projektion, Polygone (Kerngebiet) |
| `uf` | Union-Find für Zusammenhangskomponenten |
| `topology` | aus rohen OSM-Gleisen ein befahrbares Netz bauen (nur Importer) |
| `demand` | Bahnhofsgröße: Einwohner, Arbeitsplätze, Freizeit, Größenklasse (nur Importer) |
| `busfeed` | Bus-Zubringer aus GTFS und OSM, Binnenfähren eingeschlossen (nur Importer) |
| `ferry` | Fährhäfen: Fährlinien, Inseln und ihre Einwohner, Zuordnung Insel → Bahnhof am Anleger (nur Importer) |
| `store` | alle Datenbankzugriffe: Netz schreiben, Spielstand lesen/schreiben, Kontenverzeichnis (`accounts.go`), Schemata (`schema.sql`, `game.sql`, `accounts.sql`) |
| `network` | das Netz als Graph im Server: Fortsetzungen, Prüfung und Verankerung von Zugläufen, Blöcke, Güternetze, Strom, Profile |
| `game` | Spielregeln: Fahrzeugkatalog und Zugbildung (`units.go`, `modules.go`, `historic.go`), Fahrzeitrechnung (`timing.go`), Signale und Blöcke, Ausfälle, Wartung, Wirtschaft, Freischaltungen, Zufriedenheit |
| `traffic` | Fahrgastmodell: Nachfrage (Gravitationsmodell), Wartende, Ein-/Aus-/Umsteigen, Takt, Ausflüge, Veranstaltungen, Korridore |
| `freight` | Gütermodell: Kunden, Waren, Chargen zu festen Zielen, Umschlag, Übergabepunkte |
| `world` | gepflegte Angaben je Spielwelt: Korridore an Übergabebahnhöfen, Stationskategorien außerhalb Deutschlands |
| `release` | Spielversion und Neuigkeiten (`notes.go`, Versionen JJJJ.MM.N) |
| `msg` | Meldungen an Spieler als Code mit Parametern (Abschnitt 4.3) |

Abhängigkeiten grob: `cmd/importer` → `topology`, `demand`, `ferry`, `busfeed`, `store`; `cmd/server` →
`network`, `game`, `traffic`, `freight`, `world`, `store`. `traffic` und `freight` kennen weder
Datenbank noch HTTP – der Server übersetzt Stationen und Fahrten in ihre Eingaben.

## 6. Datenbank

PostgreSQL 17 mit PostGIS, drei Schemata:

- **`net`** – vom Importer, bei jedem Import ersetzt: `node`, `path` (Gleisstücke mit Geometrie und
  Eigenschaften), `transition` (erlaubte Übergänge an Knoten), `station` (mit Größe, Art, Übergabe, Rangiergleisen `yard_km`, Fährhafen `ferry`),
  `stop_position`, `signal`, `zone` (+ `zone_node`, `zone_path`, `zone_port`), `station_bus`,
  `station_venue`, `issue`, `import_meta`.
- **`custom`** – eigene Korrekturen, überleben Importe: `stop_position_override`, `freight_override`,
  `leisure_override`.
- **`game`** – Spielstand: `player`, `identity`, `session`, `auth_pending`, `base`, `vehicle`,
  `route` (Zugläufe), `schedule`, `schedule_vehicle`, `schedule_log`, `schedule_conflict` (Umläufe, Trassenkonflikte), `run` (Fahrten),
  `reservation` (Takttrassen), `ledger`, `player_totals` (Konto), `unlock`, `player_preset`,
  `stat_route`, `stat_station`, `stat_schedule`, `stat_halt` (Statistik), `infra`, `infra_ledger`,
  `infra_path_use`, `infra_station_use` (Infrastrukturkasse), `news`, `demand_event`, `charter`,
  `traffic_state` (gesichertes Fahrgastmodell).

`game.player.lang` hält die Spielersprache (`de`, `en`; leer = noch nicht gewählt). Meldungen
(Abschnitt 4.3) stehen als JSON in `game.ledger.msg` und `game.schedule_log.msg` (jsonb; `text` bleibt
für alte Einträge) sowie als JSON-Text in den bisherigen Textspalten `game.route.problem`,
`game.schedule.suspended_note` und `game.news.title`/`body`; beim Lesen macht `msg.Parse` aus altem
deutschem Klartext eine Meldung `err.text`. Sonderzüge speichern als Besteller den Schlüssel
(`client.*`).

**Kontenverzeichnis** (nur mit mehreren Welten, eigene Datenbank, Schema `accounts`): `world` (Welten,
meldet jede beim Start an), `account` (Spielername weltweit eindeutig, Welt, Spieler-ID dort),
`identity` (Anbieter + Kennung → Konto), `pending` (Erstanmeldung, 30 min), `ticket` (Übergabescheine).

Gesichert werden müssen nur `custom` und `game` jeder Welt und das Kontenverzeichnis. Migrationen laufen beim Serverstart (`game.sql` ist
idempotent: `CREATE … IF NOT EXISTS`, `ALTER … ADD COLUMN IF NOT EXISTS`).

## 7. Frontend (`frontend/src`)

TypeScript ohne Framework, Karte mit MapLibre GL, gebaut mit Vite nach `web/play/`. Einstieg `main.ts`;
`app.ts` hält die gemeinsamen Objekte (Karte, Overlay, Helfer).

| Modul | Aufgabe |
|---|---|
| `api.ts` | alle Aufrufe der Server-API |
| `graph.ts`, `planner.ts`, `route-edit.ts` | Netz im Browser (gleiche Logik wie `internal/network`), Zuglauf planen und bearbeiten |
| `basemap.ts`, `map-layers.ts`, `colors.ts`, `popups.ts` | Hintergrundkarte, Kartenebenen, Farben, Popups |
| `live.ts`, `overlay.ts`, `clock.ts` | fahrende Züge auf eigener Zeichenfläche, Abgleich mit der Serveruhr. Den schlanken Stand aller Fahrten schickt der Push-Kanal (`events.ts`, ohne Verbindung alle 2 s `/api/runs/status`, Zuschauer alle 20 s); vollständige Fahrten mit Profil lädt `live.ts` nur für neue oder neu geplante nach (`/api/runs?ids=…`, höchstens 500). Fahrten, die der Server nicht liefert (älterer Netzstand), merkt es sich und fragt sie nicht erneut an. Ladestellen alle 10 s, Konto bei Hinweis vom Push-Kanal (sonst alle 10 s), voller Abgleich aller Fahrten alle 5 min |
| `catalog-ui.ts`, `parts.ts` | Fahrzeugkatalog, Umbau von Gelenkfahrzeugen |
| `timetable.ts`, `fluegel.ts`, `passenger-flow.ts` | Bildfahrplan, Flügelzüge, Fahrgastfluss |
| `freight-ui.ts`, `infra.ts`, `stats.ts`, `ranking.ts` | Güterverkehr, Infrastrukturkasse und Nachrichten, Statistik, Rangliste (Reiter Statistik und Zuschauer-Panel – die Spielseite ohne Anmeldung) |
| `tutorial.ts`, `hints.ts`, `actions.ts`, `format.ts`, `geo.ts` | Tutorial, Hinweise beim ersten Mal, Ereignisverteilung, Formatierung, Geometrie |
| `i18n/` | Mehrsprachigkeit: `t()`, Sprachwahl, Gebietsschema für `Intl`; Wörterbücher `de.ts` (Quelle), `en.ts` |
| `inspector.ts` | Netz-Inspektor (`/play/inspector/`) |

**Sprache** (`i18n/index.ts`, Konzept in `docs/spielkonzept.md` 11f): steht beim Laden fest – gespeicherte
Wahl im Browser (`localStorage` `trainsim.lang`), sonst die erste angebotene Browsersprache. Nach
`/api/me` gilt die am Konto gespeicherte (`player.lang`, abweichend: merken und neu laden); hat das Konto
noch keine, speichert das Spiel die aktuelle. Ein Wechsel lädt die Seite neu, weil die Oberfläche aus
Template-Strings gebaut wird, auch in Konstanten. Beide Wörterbücher sind fest eingebunden (klein, kein
Nachladen). `format.ts` formatiert Geld, Zahlen, Dezimalzahlen (`dec`) und Wochentage nach der Sprache,
dazu Spielzeit: `clockAt` (Spielsekunden) und `gameClockAt` (echter Zeitstempel → Spieluhr; Bezugspunkt
`setGameAnchor` aus `/api/me`).

**Meldungen:** Das Ergebnis einer Aktion steht in `message` (`main.ts`); `renderToast` zeigt es in
`#toast`, einer festen Leiste außerhalb von Panel und Fenstern (Fehler bis ✕, Erfolge 6 s). Aktionen
melden sich über `act()` oder setzen `message` selbst – keine eigenen Fehlerabsätze in Formularen.
Meldungen des Servers (Abschnitt 4.3) übersetzt `api.ts` schon beim Einlesen: `JSON.parse` mit
`msgReviver` ersetzt jedes Objekt `{code, params}` durch den Text in der Spielersprache (`msgText`), die
Oberfläche bekommt also Zeichenketten. Unbekannte Codes bleiben als Code stehen, alter Klartext wie er
ist. Derselbe Reviver benennt Güter (`good.<id>`, Objekte mit `good` und `good_name`) und Arten der
Ladestellen (`fcat.<id>`, Objekte mit `category` und `label`) und übersetzt den Zusatz erzeugter Namen
(„Übergabe …“, „Betriebshalt …“, `serverName`). Freischaltungen benennt `loadUnlocks` über ihre ID
(`ul.<id>`, `ul.<id>.desc`), Fahrzeuge `loadUnits` über `name_en`.
Ohne Browser (Vitest) gilt Deutsch. Feste Texte der Spielseite (`index.html`: Kopf, Ladehinweis, Fußzeile)
tragen `data-i18n` mit dem Schlüssel und werden beim Start ersetzt (`localizeStatic` in `main.ts`); Links
mit `data-page` zeigen über `pageURL` auf die Seiten der Sprache, bei KI-Übersetzung steht der Hinweis in
der Fußzeile. Der Netz-Inspektor bleibt deutsch.

Tests mit Vitest (`*.test.ts`, kleines Testnetz in `testnet.ts`).

## 8. Hilfsprogramme

### 8.1 Datenaufbereitung (`scripts/`, im Container `osmium` bzw. `go`)

Alle Skripte lesen `REGION` (`thueringen` Standard, `germany` Spielwelt Deutschland, `benelux`) über
`scripts/region.sh`. Deutschland und Thüringen erwarten den Deutschland-Auszug in
`data/raw/germany-latest.osm.pbf`; Benelux lädt die Länderauszüge selbst und führt sie zusammen
(`RAW_PARTS`, `ensure_raw`, Zwischenspeicher `data/raw/neighbors/`). Das Kerngebiet darf aus mehreren
Grenzrelationen bestehen (`CORE_RELATION`), `GTFS_URL` mehrere Adressen haben.

| Skript | Erzeugt | Zweck |
|---|---|---|
| `region.sh` | – (wird eingebunden) | setzt Rohdatei, Ausschnitt, GTFS-Quellen, Stationsliste; bei einer Spielwelt Kerngebiet und Nachbarauszüge; `ensure_raw` führt Länderauszüge zum Rohauszug zusammen |
| `prepare-data.sh` | `rail-<region>.osm.pbf`; Spielwelt: `core-<region>.geojson`, `places-<region>.osm.pbf`; Benelux: `categories-<region>.csv` | Bahnobjekte filtern und ausschneiden; Spielwelt: Grenzpolygon (nur die genannten Relationen; eine im Auszug unvollständige Grenze wie die niederländische Seegrenze einmalig von der OSM-API nach `data/raw/boundary-r<id>.osm`, `OSM_USER_AGENT`), Nachbarauszüge (zwischengespeichert in `data/raw/neighbors/`) zusammenführen, Orte jenseits der Grenze; NS-Stationsliste laden |
| `prepare-context.sh` | `buildings-<region>.osm.pbf`, `context-<region>.geojsonseq` | Gebäude mit Koordinaten, Flächennutzung, Orte, Freizeitziele für die Bahnhofsgröße |
| `prepare-freight.sh` | `freight-<region>.geojsonseq` | Flächen möglicher Güterkunden |
| `prepare-bus.sh osm` / `gtfs` | `bus-<region>.osm.pbf`, `ferry-<region>.geojsonseq`, `gtfs-<region>.zip` bzw. `gtfs-<region>-<n>.zip` | Buslinien aus OSM; Fährlinien, Inseln und Orte; GTFS-Fahrpläne herunterladen (Adressen `…/api/1/datasets/…` von data.public.lu stehen für die neueste Datei; `GTFS_USER_AGENT` für Anbieter, die eine Kennung wünschen) |
| `icons.sh` | PNG-Icons in `web/` und `frontend/public/` | Logografiken aus den SVG-Quellen |

Reihenfolge für einen vollständigen Import: `prepare-data` → `prepare-context` → `prepare-freight` →
`prepare-bus` (osm, gtfs) → `cmd/importer`.

**Welten anlegen** (`scripts/world-db.sh`, läuft auf dem Host, spricht per `docker compose exec` mit dem
Dienst `db`): `accounts` legt das Kontenverzeichnis an, `create <welt>` eine Welt-Datenbank
`railtakt_<welt>` mit PostGIS samt Kopie von `net` und `custom` aus der Quelle (zweite Welt auf demselben
Netz), `empty <welt>` nur die Datenbank (anderes Gebiet, danach importieren). Immer mit `template0`,
wiederholbar. Umgebung `COMPOSE`, `DB_USER`, `SRC_DB`, `DB_PREFIX`; lokal z. B.
`COMPOSE="docker compose" DB_USER=train SRC_DB=train scripts/world-db.sh create test`.

### 8.2 Go-Werkzeuge (`cmd/`)

Analysewerkzeuge zum Abstimmen, nicht Teil des Spiels. Aufruf jeweils mit
`docker compose run --rm go go run ./cmd/<name> …`.

| Programm | Zweck | Wichtige Schalter |
|---|---|---|
| `econsim` | spielt einen gespeicherten Zuglauf mit echten Stationsdaten im festen Takt durch und zeigt Fahrgäste und Erlöse im eingeschwungenen Zustand | `-route`, `-back`, `-train`, `-every`, `-days`, `-weekday` |
| `buildingstats` | Gebäude und Wohnflächen im Umkreis einzelner Punkte (Kalibrierung der Bahnhofsgröße) | `-in`, `-r` |
| `busstats` | Busanbindung der Stationen: Stichproben, Verteilung je Größenklasse, Abgleich OSM ↔ GTFS | `-in`, `-gtfs`, `-day`, `-probe` |
| `unitsvg` | schreibt die Draufsichten der Gelenkfahrzeug-Teile nach `frontend/public/units` | – |

Messung der Neuplanung an der lokalen Datenbank (schreibt nichts): `TestReplanTrace`
(`cmd/server/replantrace_test.go`) plant die laufenden Fahrten wie die volle Neuplanung, bis zu fünfmal
hintereinander, und zeigt je Durchlauf die geänderten Fahrten, ihre Wartehalte und Paare, die
gegenseitig aufeinander warten. Aufruf:
`docker compose run --rm -e REPLAN_TRACE=1 go go test ./cmd/server -run TestReplanTrace -v -count=1`
(sinnvoll bei laufendem Server, sonst sind die Fahrten veraltet). `REPLAN_WATCH=10m` lädt so lange alle
paar Sekunden neu, bis ein Zustand ohne Ruhe auftritt, und zeigt dann für Paare, die aufeinander warten,
wer wo schon im Weg des anderen steht; `REPLAN_TRACE=relax` nimmt vorher die Wartehalte zurück wie nach
dem Serverstart.
`TestStandoffOrigin` (`cmd/server/standoff_test.go`, `STANDOFF_WATCH=15m`) liest bei laufendem Server
alle paar Sekunden den Betrieb, merkt sich je Fahrt Position, Wartehalte und wem sie im Weg steht, und
gibt bei einem neuen Gegenüber (beide im Weg des anderen, beide warten aufeinander) den Verlauf beider
Fahrten aus.

### 8.3 Docker-Compose-Dienste (Entwicklung, `docker-compose.yaml`)

| Dienst | Aufgabe |
|---|---|
| `db` | PostGIS 17 mit `pg_stat_statements` |
| `server` | baut und startet `cmd/server` mit `DEV_MODE=1` |
| `frontend` | Vite-Entwicklungsserver, Typprüfung, Tests |
| `go` (Profil `tools`) | Go-Werkzeuge: Tests, Importer, Hilfsprogramme |
| `osmium` (Profil `tools`) | osmium-tool für die Datenaufbereitung (mountet `./data`) |

Produktion: `docker-compose.prod.yaml` und [installation.md](installation.md) – Dienste `db`, `server`
(Welt de), `portal` (Profil `worlds`) und `world-de2` (Profil `de2`); Welt-Dienste teilen die Einstellungen
aus `x-world`. Feste Umgebung je Dienst eingecheckt in `docker/worlds/<welt>.env` bzw.
`docker/portal.env`, Zugangsdaten und Abweichungen in `/etc/railtakt/*.env` (gewinnt).

## 9. Entwickeln und Prüfen

```sh
docker compose run --rm go sh -c "gofmt -l ./cmd ./internal; go vet ./... && go test ./..."
docker compose run --rm --no-deps frontend sh -c "npm run typecheck && npx vitest run"
docker compose run --rm go go run ./cmd/importer -region germany -dry-run    # Import nur rechnen
docker compose exec -T db psql -U train -d train                             # Datenbank
```

Konventionen:

- Spieler-sichtbare Änderungen bekommen einen Eintrag in `internal/release/notes.go` (Spielersprache,
  Deutsch und Englisch, Version JJJJ.MM.N), dazu bei Bedarf `web/hilfe.html` und `web/en/help.html`.
- Konzept und Entscheidungen stehen in `docs/spielkonzept.md`; diese Datei beschreibt nur den Aufbau.
- Parameter der Modelle stehen gesammelt oben in ihren Dateien (`traffic/model.go`, `freight/engine.go`,
  `game/economy.go`), damit man sie beim Abstimmen findet.

## 10. Sichten nach arc42 (Mermaid)

Die Diagramme folgen den Sichten von [arc42](https://arc42.org) (Kapitel 3, 5, 6, 7). Das
Bedrohungsmodell mit denselben Bausteinen, Daten und Vertrauensgrenzen steht in
[threagile.yaml](threagile.yaml) (Abschnitt 11).

### 10.1 Kontextabgrenzung (arc42 Kap. 3)

```mermaid
flowchart LR
    spieler(["Spieler<br/>Browser"])
    admin(["Betreiber<br/>SSH, Git"])
    rt["RailTakt"]
    oauth["OAuth-Anbieter<br/>OSM, Google, GitHub, Discord"]
    tiles["Kachelserver<br/>Hintergrundkarte"]
    geofabrik["Geofabrik<br/>OSM-Auszüge"]
    gtfs["Verkehrsverbünde<br/>GTFS-Fahrpläne"]
    backup[("Sicherungsziel<br/>außer Haus")]

    spieler -- "Spiel-API, Seiten (HTTPS)" --> rt
    spieler -- "Kacheln (HTTPS)" --> tiles
    spieler -- "Anmeldung (Weiterleitung)" --> oauth
    rt -- "Token und Kennung" --> oauth
    admin -- "Deployment, Import, Logs" --> rt
    rt -- "Aufbereitung lädt" --> geofabrik
    rt -- "Aufbereitung lädt" --> gtfs
    rt -- "pg_dump game, custom" --> backup
```

### 10.2 Bausteinsicht Ebene 1 (arc42 Kap. 5)

```mermaid
flowchart TB
    subgraph browser["Browser"]
        fe["Frontend<br/>frontend/src, MapLibre"]
    end
    subgraph offline["Bei Netz-Updates"]
        prep["Datenaufbereitung<br/>scripts/prepare-*.sh, osmium"]
        files[("data/<br/>pbf, geojsonseq, GTFS")]
        imp["Importer<br/>cmd/importer"]
    end
    subgraph online["Laufend"]
        srv["Server<br/>cmd/server"]
        db[("PostgreSQL/PostGIS<br/>net, custom, game")]
    end

    prep --> files --> imp
    imp -- "schreibt net, liest custom" --> db
    srv -- "liest net, schreibt game" --> db
    fe -- "JSON, /api/graph, Kacheln" --> srv
```

### 10.3 Bausteinsicht Ebene 2: Server und Bibliotheken

```mermaid
flowchart TB
    subgraph server["cmd/server"]
        http["HTTP-API<br/>routes, fleet, schedules, stations,<br/>freight, stats, auth …"]
        tiles["Netz für den Browser<br/>graphbin, nettiles, tiles, inspector"]
        loop["Spielbetrieb<br/>economy.run: operations, process,<br/>runSchedules, maintenance, infra"]
        cache["graphCache"]
    end
    network["internal/network<br/>Graph, Zugläufe, Blöcke"]
    game["internal/game<br/>Fahrzeuge, Fahrzeiten, Regeln"]
    traffic["internal/traffic<br/>Fahrgastmodell"]
    freight["internal/freight<br/>Gütermodell"]
    world["internal/world<br/>Korridore"]
    release["internal/release"]
    msgpkg["internal/msg<br/>Meldungen als Code"]
    store["internal/store<br/>alle DB-Zugriffe"]
    db[("PostgreSQL")]

    http --> cache
    tiles --> cache
    loop --> cache
    cache --> network
    http --> game
    loop --> game
    loop --> traffic
    loop --> freight
    loop --> world
    http --> release
    http --> msgpkg
    loop --> msgpkg
    http --> store
    loop --> store
    cache --> store
    store --> db
```

### 10.4 Bausteinsicht Ebene 2: Importer

```mermaid
flowchart LR
    osmdata["internal/osmdata<br/>PBF laden"] --> topology["internal/topology<br/>Netz bauen, Spielwelt"]
    topology --> demand["internal/demand<br/>Bahnhofsgröße"]
    demand --> handover["cmd/importer/handover.go<br/>Einzugsgebiet Übergabebahnhöfe"]
    handover --> ferry["internal/ferry<br/>Fährhäfen"]
    ferry --> store["internal/store<br/>net schreiben"]
    store --> busfeed["internal/busfeed<br/>Bus- und Fähr-Zubringer"]
    ferry -.-> busfeed
    geo["internal/geo, internal/uf"] -.-> topology
    geo -.-> demand
```

### 10.5 Laufzeitsicht: ein Betriebstakt (arc42 Kap. 6)

```mermaid
sequenceDiagram
    autonumber
    participant T as Ticker 2 s
    participant E as economy
    participant TR as traffic.Engine
    participant FR as freight.Engine
    participant DB as PostgreSQL
    T->>E: Takt
    E->>DB: operations: Störungen, Abschleppen
    E->>DB: fällige Halte aller Fahrten lesen
    loop je Halt
        E->>TR: Aussteigen, Einsteigen, Umsteigen
        E->>FR: Entladen, Laden
    end
    E->>DB: Fahrgeld, Frachterlöse, Statistik buchen
    E->>DB: runSchedules: Taktfahrten losschicken, Trassen reservieren
    opt jede 15. Runde
        E->>DB: Wartung, Infrastrukturkasse, Sonderzüge, Aufräumen
    end
    opt jede Minute
        E->>TR: refresh: neue Zugläufe und Stationen
        E->>DB: Modellzustand sichern (game.traffic_state)
    end
```

### 10.6 Laufzeitsicht: Anmeldung über OAuth

```mermaid
sequenceDiagram
    autonumber
    actor S as Spieler
    participant B as Browser
    participant R as RailTakt-Server
    participant A as OAuth-Anbieter
    participant DB as PostgreSQL
    S->>B: Anmelden mit Anbieter
    B->>R: GET /auth/login/{anbieter}
    R-->>B: Cookie rt_oauth (state, PKCE), Weiterleitung
    B->>A: Anmeldung beim Anbieter
    A-->>B: Weiterleitung mit Code
    B->>R: GET /auth/callback/{anbieter}
    R->>A: Code gegen Token tauschen, Kennung abfragen
    A-->>R: Kennung (sub bzw. id)
    R->>DB: game.identity suchen
    alt bekannt
        R->>DB: Sitzung anlegen (nur SHA-256)
        R-->>B: Cookie rt_session
    else neu
        R-->>B: Cookie rt_signup, Spielername wählen
    end
```

Mit mehreren Welten (Abschnitt 4.4) läuft die Anmeldung über das Portal:

```mermaid
sequenceDiagram
    autonumber
    actor S as Spieler
    participant B as Browser
    participant P as Portal (railtakt.de)
    participant A as OAuth-Anbieter
    participant K as Kontenverzeichnis
    participant W as Welt (de.railtakt.de)
    S->>B: Anmelden
    B->>W: GET /auth/login/{anbieter}
    W-->>B: Weiterleitung zum Portal
    B->>P: GET /auth/login/{anbieter}
    P-->>B: Cookie rt_oauth, Weiterleitung
    B->>A: Anmeldung beim Anbieter
    A-->>B: Weiterleitung mit Code
    B->>P: GET /auth/callback/{anbieter}
    P->>A: Code tauschen, Kennung abfragen
    P->>K: Konto zur Kennung?
    alt bekannt
        P->>K: Schein (nur SHA-256, 2 min)
    else neu
        P-->>B: Cookie rt_signup, Weltauswahl
        B->>P: POST /api/portal/signup (Welt, Name)
        P->>K: Konto anlegen, Schein
    end
    P-->>B: Cookie rt_world, Weiterleitung /auth/handoff?t=…
    B->>W: GET /auth/handoff?t=…
    W->>K: Schein einlösen (einmalig)
    W->>W: Spieler nehmen oder anlegen, Sitzung
    W-->>B: Cookie rt_session
```

### 10.7 Laufzeitsicht: Netz-Update

```mermaid
sequenceDiagram
    autonumber
    actor A as Betreiber
    participant P as prepare-*.sh
    participant I as Importer
    participant DB as PostgreSQL
    participant R as Server
    A->>P: Daten aufbereiten (REGION)
    P->>P: Geofabrik/GTFS laden, filtern, ausschneiden
    A->>I: go run ./cmd/importer -region …
    I->>I: Netz bauen, Größen, Übergabebahnhöfe
    I->>DB: net in einer Transaktion ersetzen, import_meta
    R->>DB: import_meta geändert?
    R->>R: graphCache neu laden, Modelle anpassen
    R->>DB: Zugläufe an OSM-Anker neu nachbauen
```

### 10.8 Verteilungssicht (arc42 Kap. 7)

```mermaid
flowchart TB
    internet(["Internet"])
    subgraph host["Spielserver (Linux, Docker)"]
        nginx["nginx auf dem Host<br/>TLS, Header, Ratenbegrenzung<br/>:443"]
        subgraph backend["Docker-Netz backend"]
            server["railtakt-server<br/>Go-Binary, read_only, cap_drop ALL<br/>127.0.0.1:8080"]
            portal["Portal (bei mehreren Welten)<br/>dasselbe Binary, ROLE=portal"]
            db[("db: postgis/postgis:17<br/>je Welt eine Datenbank + Kontenverzeichnis<br/>kein veröffentlichter Port")]
        end
        tools["Werkzeug-Container bei Bedarf<br/>Importer, osmium"]
        etc["/etc/railtakt<br/>server.env, db_password"]
    end
    backup[("Sicherung außer Haus")]
    tilesrv["Kachelserver<br/>getrennt betrieben"]

    internet --> nginx --> server --> db
    nginx --> portal --> db
    tools --> db
    etc -.-> server
    db -. "pg_dump täglich" .-> backup
    internet --> tilesrv
```

## 11. Bedrohungsmodell (Threagile)

[threagile.yaml](threagile.yaml) beschreibt Datenwerte (Konten, Sitzungen, Spielstand, Geheimnisse,
Protokolle …), technische Bausteine, Datenflüsse und Vertrauensgrenzen (Spielserver, Docker-Netz
backend) im Format von [Threagile](https://threagile.io). Auswertung mit Bericht (PDF), Diagrammen und
Risikoliste:

```sh
docker run --rm -v "$PWD/docs:/app/model:ro" -v "$PWD/threagile-out:/app/out" \
  threagile/threagile -model /app/model/threagile.yaml -output /app/out
```

`threagile-out/` gehört nicht ins Repository. Bewertete Risiken (gemindert, akzeptiert, falsch
erkannt) werden in `risk_tracking` der YAML-Datei festgehalten.
