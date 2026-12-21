# Installation auf dem Produktivserver

Anleitung für den Betrieb von RailTakt auf einem eigenen Server mit Docker und vorgeschaltetem nginx –
als Vorlage für die Aufbauautomatisierung (Ansible, Skript o. Ä.). Die Entwicklungsumgebung
(`docker-compose.yaml` im Repo) ist dafür **nicht** geeignet: Sie baut beim Start aus dem Quellcode,
schaltet Entwicklerfunktionen ein, veröffentlicht die Datenbank und nutzt Standardpasswörter.

## 1. Überblick

```
Internet ──443──▶ nginx (TLS, Header, Ratenbegrenzung, statische Kompression)
                    │  nur 127.0.0.1:8080
                    ▼
                 railtakt-server (Go, ein Prozess: API, Spielbetrieb, statische Seiten aus web/)
                    │  internes Docker-Netz, kein veröffentlichter Port
                    ▼
                 PostGIS 17 (Schemata net, custom, game)
```

| Teil | Aufgabe | Zustand |
|---|---|---|
| `railtakt-server` | HTTP-API, Fahrgast- und Gütermodell, Betrieb im 2-s-Takt, liefert `web/` aus | zustandslos bis auf den Arbeitsspeicher; sichert das Modell minütlich und beim Beenden in die DB |
| PostgreSQL/PostGIS | Netz (`net`, bei jedem Import neu), Korrekturen (`custom`), Spielstand (`game`) | **das einzige, was gesichert werden muss** (`custom`, `game`) |
| `importer` | baut einmalig/bei Netzupdates das Schema `net` aus aufbereiteten OSM-Dateien | läuft nur bei Bedarf |
| nginx | TLS, Weiterleitungen, Sicherheitsheader, Ratenbegrenzung | Konfiguration + Zertifikate |

Die Hintergrundkarte kommt vom eigenen Kachelserver `vtile.stadtplan-ilmenau.de` bzw.
`{a,b,c}.tile.stadtplan-ilmenau.de` – er ist nicht Teil dieser Installation, muss aber in der CSP
erlaubt sein (Abschnitt 6.3).

**Größenordnung** (Stand Dezember 2026, Thüringen): Datenbank ≈ 200 MB plus Netzimport, Server
≈ 1–2 GB RAM, CPU im Mittel 20–40 % eines Kerns. Für die Datenaufbereitung (osmium, Deutschland-PBF
4,9 GB) sind kurzzeitig ≈ 15 GB Plattenplatz und 4 GB RAM nötig – sie kann auch auf dem
Entwicklungsrechner laufen (Abschnitt 4).

## 2. Voraussetzungen

- Linux-Server (z. B. Debian 12/13 oder Ubuntu 24.04) mit Docker Engine und Compose-Plugin.
- nginx auf dem Host (oder als Container – dann `proxy_pass` auf den Containernamen statt 127.0.0.1).
- DNS: `railtakt.de`, `www.railtakt.de`, `railtakt.com`, `www.railtakt.com` → Server (A/AAAA).
- TLS-Zertifikate, z. B. Let's Encrypt mit certbot (`certbot --nginx` oder Webroot).
- Zugangsdaten der OAuth-Anbieter (Abschnitt 5).

## 3. Container bauen

### 3.1 Produktions-Image (`docker/server/Dockerfile`)

Mehrstufig: Frontend bauen, Go-Programme bauen, kleines Laufzeit-Image ohne Compiler und ohne
Quellcode. Der Server liest die statischen Seiten aus `web/` relativ zum Arbeitsverzeichnis.

```dockerfile
# 1) Frontend → web/play
FROM node:22-alpine AS web
WORKDIR /src/frontend
COPY frontend/package*.json ./
RUN npm ci
COPY frontend/ ./
COPY web/ /src/web/
RUN npm run build                      # schreibt nach /src/web/play

# 2) Go-Programme
FROM golang:1.27 AS go
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ENV CGO_ENABLED=0 GOFLAGS=-buildvcs=false
RUN go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server \
 && go build -trimpath -ldflags="-s -w" -o /out/importer ./cmd/importer

# 3) Laufzeit: nur Programme und statische Seiten
FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata wget \
 && adduser -D -H -u 10001 railtakt
WORKDIR /app
COPY --from=go  /out/server /out/importer /app/
COPY --from=web /src/web /app/web
USER railtakt
EXPOSE 8080
ENTRYPOINT ["/app/server"]
```

`ca-certificates` ist Pflicht: Der Server ruft beim Anmelden die Anbieter über https auf.
`wget` dient nur dem Healthcheck. Eine `.dockerignore` hält Rohdaten, `node_modules`, `.env` und `.git`
aus dem Build. Das Image ist ≈ 46 MB groß; Probelauf (Dezember 2026): läuft als UID 10001 mit
schreibgeschütztem Dateisystem, `/api/dev/*` und der Profiler antworten ohne `DEV_MODE` mit 404.

### 3.2 Compose-Datei für den Server (`docker-compose.prod.yaml`)

```yaml
name: railtakt

services:
  db:
    image: postgis/postgis:17-3.5
    restart: unless-stopped
    command: postgres -c shared_preload_libraries=pg_stat_statements
    environment:
      POSTGRES_USER: railtakt
      POSTGRES_DB: railtakt
      POSTGRES_PASSWORD_FILE: /run/secrets/db_password
    secrets: [db_password]
    volumes:
      - pgdata:/var/lib/postgresql/data
    networks: [backend]
    # KEIN "ports:" – die Datenbank ist von außen nicht erreichbar
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U railtakt -d railtakt"]
      interval: 5s
      retries: 30
    shm_size: 256m

  server:
    image: railtakt-server:${RAILTAKT_VERSION:-latest}
    build: { context: ., dockerfile: docker/server/Dockerfile }
    restart: unless-stopped
    env_file: /etc/railtakt/server.env       # Zugangsdaten, siehe Abschnitt 5
    environment:
      LISTEN_ADDR: ":8080"
      PUBLIC_URL: https://railtakt.de
      # DEV_MODE NICHT setzen (Entwicklerfunktionen, Profiler auf :6060)
    ports:
      - "127.0.0.1:8080:8080"                # nur für nginx auf dem Host
    networks: [backend]
    depends_on:
      db: { condition: service_healthy }
    stop_grace_period: 60s                    # Zeit, das Fahrgastmodell beim Beenden zu sichern
    read_only: true
    tmpfs: [/tmp]
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
    mem_limit: 3g
    pids_limit: 256
    healthcheck:
      test: ["CMD", "wget", "-q", "-O", "/dev/null", "http://127.0.0.1:8080/api/auth/providers"]
      interval: 30s
      timeout: 5s
      start_period: 120s                      # Netz laden dauert beim Start etwas
    logging:
      driver: json-file
      options: { max-size: "20m", max-file: "5" }

secrets:
  db_password:
    file: /etc/railtakt/db_password

volumes:
  pgdata:

networks:
  backend:
```

`DATABASE_URL` gehört in `/etc/railtakt/server.env` (enthält das Passwort), z. B.
`DATABASE_URL=postgres://railtakt:<passwort>@db:5432/railtakt?sslmode=disable` – `sslmode=disable` ist
hier vertretbar, weil die Verbindung nur im internen Docker-Netz läuft.

Wichtig beim Docker-Host:
- **Ports nur an 127.0.0.1 binden.** Docker trägt veröffentlichte Ports an der Host-Firewall (ufw,
  firewalld) vorbei in iptables ein – ein `"8080:8080"` wäre trotz Firewall aus dem Internet erreichbar.
- Die Entwicklungs-Compose-Datei nie auf dem Server starten (Datenbank auf Port 5433 mit Passwort `train`).

## 4. Netzdaten importieren

Der Server braucht das Schema `net`: Gleisnetz, Stationen mit Größe, Güterkunden, Bus-Zubringer. Es
entsteht in zwei Schritten – **Aufbereiten** (osmium filtert die OSM-Rohdaten, README Schritte 1–2d) und
**Importieren** (`cmd/importer` baut daraus `net`). Der Importer schreibt ausschließlich in `net` (wirft
es weg und baut es neu); `game` und `custom` fasst er nicht an, er **liest** aber die eigenen
Korrekturen aus `custom` (Freizeitziele, Güterkunden, Haltepositionen) und baut sie ins Netz ein.

### 4.1 Empfohlen: auf dem Entwicklungsrechner importieren, nur `net` übertragen

Aufbereitung und Import brauchen viel Platz und Speicher (Deutschland-PBF 4,9 GB, Zwischenstände
≈ 1 GB) – das Ergebnis ist klein: Das Schema `net` umfasst ≈ 37 MB, als Dump ≈ 12 MB (Stand
Dezember 2026). Der Server braucht dann weder osmium noch die Rohdaten noch den Importer.

```sh
# Entwicklungsrechner: aufbereiten und importieren wie im README, im Inspektor prüfen, dann
docker compose exec -T db pg_dump -U train -d train -n net -Fc > net-$(date +%F).dump
scp net-$(date +%F).dump server:/srv/railtakt/import/

# Server: Spielserver anhalten (sichert das Fahrgastmodell), net ersetzen, Server starten
cd /srv/railtakt
docker compose -f docker-compose.prod.yaml stop server
docker compose -f docker-compose.prod.yaml exec -T db \
  pg_restore -U railtakt -d railtakt --clean --if-exists --no-owner -n net < import/net-<datum>.dump
docker compose -f docker-compose.prod.yaml start server
```

- `--clean --if-exists -n net` ersetzt nur `net`; Spielstand und Konten bleiben unberührt.
  `--no-owner`, weil die Rollen lokal (`train`) und auf dem Server (`railtakt`) verschieden heißen.
- Beim Start erkennt der Server den neuen Importstand (`net.import_meta`) und prüft alle gespeicherten
  Zugläufe dagegen (Nachbau auf dem neuen Netz). Am besten einspielen, wenn wenig gefahren wird.
- **Korrekturen (`custom`) pflegst du dann lokal** – sie wirken beim Import. Damit der Server denselben
  Stand hat (der Netz-Inspektor zeigt sie an), `custom` gleich mit übertragen:
  `pg_dump … -n net -n custom` und `pg_restore … -n net -n custom`.
- Vor dem Einspielen eine Sicherung ziehen (Abschnitt 8). Zurück geht es mit dem vorigen `net`-Dump.
- Die PostGIS-Version muss auf beiden Seiten passen (beide `postgis/postgis:17-3.5`).

### 4.2 Alternativ: aufbereitete Dateien übertragen, auf dem Server importieren

Wenn der Server selbst importieren soll (z. B. automatisiert), die gefilterten Dateien aus `data/`
kopieren – zusammen ≈ 300 MB (Standardpfade des Importers): `rail-thueringen.osm.pbf`,
`buildings-thueringen.osm.pbf`, `context-thueringen.geojsonseq`, `freight-thueringen.geojsonseq`,
`bus-thueringen.osm.pbf`, `gtfs-thueringen.zip` (optional). Dann:

```sh
docker compose -f docker-compose.prod.yaml run --rm \
  -v /srv/railtakt/data:/app/data:ro --entrypoint /app/importer server
docker compose -f docker-compose.prod.yaml restart server
```

Hier liest der Importer die Korrekturen aus dem `custom` **des Servers**. Der Import braucht einige
Minuten und kurzzeitig deutlich mehr Speicher als der Spielserver (geschätzt 2–4 GB) – während der Spielserver läuft, also Lastspitze.

### 4.3 Ganz Deutschland auf dem Spielserver aufbereiten und importieren

Gebiet wählen: Skripte mit `REGION=germany`, Importer mit `-region germany` (Standard ist
`thueringen` für die Entwicklung). Für Deutschland entfällt der Ausschnitt: Der Geofabrik-Auszug ist
das Gebiet. Gemessen (nur Netz, Nov. 2026): Import ≈ 8 min, Spitze 4,4 GB; mit Gebäuden, Flächen,
Güterkunden und Bussen deutlich mehr – **nicht auf einem 8-GB-Rechner ohne Swap**. Der Spielserver
(47 GB + Swap) schafft das neben dem laufenden Spiel. Platzbedarf in `data/`: ≈ 15 GB.

Auf dem Server liegt dazu eine Kopie des Repos (für `scripts/` und `docker/osmium/`), z. B. unter
`/srv/railtakt/src`, die Daten unter `/srv/railtakt/data`:

```sh
cd /srv/railtakt/src && git pull
docker build -t railtakt-osmium docker/osmium
OSM="docker run --rm -e REGION=germany -v /srv/railtakt/data:/work/data -v $PWD/scripts:/work/scripts:ro railtakt-osmium"

# 1. Rohdaten (4,9 GB) und Busfahrplan „ÖPNV Deutschland“ (gtfs.de, DELFI e.V., CC BY 4.0, ≈ 320 MB)
mkdir -p /srv/railtakt/data/raw
curl -fL -o /srv/railtakt/data/raw/germany-latest.osm.pbf https://download.geofabrik.de/europe/germany-latest.osm.pbf
curl -fL -o /srv/railtakt/data/gtfs-germany.zip https://download.gtfs.de/germany/nv_free/latest.zip

# 2. Aufbereiten (je einige Minuten bis eine halbe Stunde)
$OSM sh scripts/prepare-data.sh       # → data/rail-germany.osm.pbf
$OSM sh scripts/prepare-context.sh    # → data/buildings-germany.osm.pbf, data/context-germany.geojsonseq
$OSM sh scripts/prepare-freight.sh    # → data/freight-germany.geojsonseq
$OSM sh scripts/prepare-bus.sh osm    # → data/bus-germany.osm.pbf, data/ferry-germany.geojsonseq

# 3. Sicherung (Abschnitt 8), dann importieren – schreibt nur net, liest custom
cd /srv/railtakt
docker compose -f docker-compose.prod.yaml run --rm \
  -v /srv/railtakt/data:/app/data:ro --entrypoint /app/importer server -region germany
docker compose -f docker-compose.prod.yaml restart server
```

- **Spielwelt Deutschland mit Übergabebahnhöfen** (docs/spielkonzept.md, 11a-2): `prepare-data.sh` mit
  `REGION=germany` schreibt zusätzlich `data/core-germany.geojson` (Staatsgrenze) und lädt die
  Nachbarregionen von Geofabrik (≈ 5 GB nach `data/raw/neighbors/`, beim nächsten Lauf wiederverwendet).
  Der Importer mit `-region germany` nimmt beide Dateien von selbst (Rand 15 km, `-margin`) und listet
  am Ende alle Übergabebahnhöfe. Statt auf dem Server aufzubereiten, reicht es, die beiden Dateien vom
  Entwicklungsrechner zu kopieren (≈ 130 MB) – Gebäude, Flächen, Güterkunden und Busse bleiben die vom
  letzten Import:
  ```sh
  scp data/rail-germany.osm.pbf data/core-germany.geojson server:/srv/railtakt/data/
  ```
  Nach dem Import das neue Server-Image starten (Spalte `net.station.handover`, Kennzeichnung im Spiel).
- Der Importer protokolliert Gebiet, Dateien und Laufzeiten; fehlt eine Zusatzdatei, überspringt er
  den Teil mit einer Meldung (dann ohne Bahnhofsgrößen bzw. Busse).
- Speicher beobachten: `docker stats` in einem zweiten Fenster. Nach dem Neustart braucht der
  Spielserver für Deutschland 0,4–1 GB.
- Den Busfahrplan nach einigen Monaten neu laden (er deckt 30 Tage ab) und nur die Zubringer neu
  rechnen: `… --entrypoint /app/importer server -region germany -bus-only`.
- Im Spiel: Das Frontend lädt dann das ganze Netz (≈ 20 s, Browser-Tab ≈ 400–500 MB).

## 5. Anmeldung (OAuth) und Geheimnisse

`/etc/railtakt/server.env` (Eigentümer root, Rechte `600`):

```sh
DATABASE_URL=postgres://railtakt:<passwort>@db:5432/railtakt?sslmode=disable
OAUTH_OSM_ID=…
OAUTH_OSM_SECRET=…
OAUTH_GOOGLE_ID=…
OAUTH_GOOGLE_SECRET=…
OAUTH_GITHUB_ID=…
OAUTH_GITHUB_SECRET=…
OAUTH_DISCORD_ID=…
OAUTH_DISCORD_SECRET=…
```

- `PUBLIC_URL=https://railtakt.de` muss exakt stimmen: Daraus entstehen die Rücksprungadressen
  (`https://railtakt.de/auth/callback/<anbieter>`), und nur bei `https://` setzt der Server das
  `Secure`-Flag der Cookies.
- Bei jedem Anbieter die Produktionsadresse als Rücksprungadresse eintragen. GitHub erlaubt je
  OAuth-App nur eine Adresse → eigene App für Produktion, eigene für lokal.
- Google: App vom Testmodus auf „In Produktion“ stellen; dafür Startseite, Datenschutzerklärung und die
  in der Google Search Console bestätigte Domain (DNS-TXT-Eintrag) hinterlegen. Erlaubter Bereich nur `openid`.
- Produktiv- und Entwicklungs-Zugangsdaten trennen (eigene Apps bzw. Clients); Secrets nie ins Repo,
  nicht in Images backen, nicht ins Log.
- Anbieter ohne Zugangsdaten werden nicht angeboten; das Log zeigt beim Start
  `Anmeldung: osm, google, github, discord über https://railtakt.de`.
- Ein geleaktes Secret beim Anbieter neu erzeugen und `server.env` tauschen; alle Sitzungen beenden
  bei Bedarf mit `DELETE FROM game.session;`.

## 6. nginx

### 6.1 Weiterleitungen

```nginx
# http → https, railtakt.com und www → railtakt.de
server {
    listen 80;  listen [::]:80;
    server_name railtakt.de www.railtakt.de railtakt.com www.railtakt.com;
    location /.well-known/acme-challenge/ { root /var/www/certbot; }
    location / { return 301 https://railtakt.de$request_uri; }
}
server {
    listen 443 ssl;  listen [::]:443 ssl;
    http2 on;
    server_name www.railtakt.de railtakt.com www.railtakt.com;
    ssl_certificate     /etc/letsencrypt/live/railtakt.de/fullchain.pem;   # Zertifikat für alle vier Namen
    ssl_certificate_key /etc/letsencrypt/live/railtakt.de/privkey.pem;
    return 301 https://railtakt.de$request_uri;
}
```

### 6.2 Hauptseite

```nginx
# in http { … } (z. B. /etc/nginx/conf.d/railtakt-limits.conf)
limit_req_zone $binary_remote_addr zone=rt_auth:10m rate=10r/m;   # Anmelden
limit_req_zone $binary_remote_addr zone=rt_api:10m  rate=20r/s;   # Spiel-API
limit_conn_zone $binary_remote_addr zone=rt_conn:10m;

upstream railtakt { server 127.0.0.1:8080; keepalive 16; }

server {
    listen 443 ssl;  listen [::]:443 ssl;
    http2 on;
    server_name railtakt.de;

    ssl_certificate     /etc/letsencrypt/live/railtakt.de/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/railtakt.de/privkey.pem;
    ssl_protocols TLSv1.2 TLSv1.3;
    ssl_prefer_server_ciphers off;
    ssl_session_cache shared:SSL:10m;
    ssl_session_tickets off;

    server_tokens off;
    client_max_body_size 2m;            # größte Anfragen: Zugläufe/Umläufe als JSON
    limit_conn rt_conn 30;

    include /etc/nginx/snippets/railtakt-headers.conf;   # Abschnitt 6.3

    # Kompression für statische Dateien (die API komprimiert der Server selbst)
    gzip on;
    gzip_types text/css application/javascript image/svg+xml application/json application/xml text/plain;

    location / {
        proxy_pass http://railtakt;
        include /etc/nginx/snippets/railtakt-proxy.conf;
    }
    location /api/ {
        limit_req zone=rt_api burst=60 nodelay;
        proxy_pass http://railtakt;
        include /etc/nginx/snippets/railtakt-proxy.conf;
    }
    # Push-Kanal (Server-Sent Events): offene Verbindung, nicht puffern (der Server setzt zusätzlich
    # X-Accel-Buffering: no) und länger warten – Lebenszeichen kommen alle 15 s.
    location = /api/events {
        limit_req zone=rt_api burst=60 nodelay;
        proxy_pass http://railtakt;
        include /etc/nginx/snippets/railtakt-proxy.conf;
        proxy_buffering off;
        proxy_read_timeout 1h;
    }
    location ~ ^/(auth/|api/auth/) {
        limit_req zone=rt_auth burst=10 nodelay;
        proxy_pass http://railtakt;
        include /etc/nginx/snippets/railtakt-proxy.conf;
    }
    # gebaute Frontend-Dateien tragen einen Hash im Namen → lange zwischenspeichern
    location /play/assets/ {
        proxy_pass http://railtakt;
        include /etc/nginx/snippets/railtakt-proxy.conf;
        expires 1y;
        add_header Cache-Control "public, immutable" always;
        include /etc/nginx/snippets/railtakt-headers.conf;   # add_header hier → Header erneut einbinden
    }
    # Fahrzeug-Draufsichten (gut 160 SVGs, beim Start alle geladen): einen Tag zwischenspeichern.
    # Wichtig: limit_conn zählt unter HTTP/2 jede gleichzeitige Anfrage – ohne Cache stoßen die Bilder
    # sonst bei jedem Seitenaufruf an das Limit (das Spiel lädt sie höchstens 6 zugleich und holt
    # fehlgeschlagene nach, aber aus dem Cache geht es schneller).
    location /play/units/ {
        proxy_pass http://railtakt;
        include /etc/nginx/snippets/railtakt-proxy.conf;
        expires 1d;
        add_header Cache-Control "public" always;
        include /etc/nginx/snippets/railtakt-headers.conf;   # add_header hier → Header erneut einbinden
    }
    # Entwicklerfunktionen sind ohne DEV_MODE ohnehin aus – zusätzlich sperren
    location /api/dev/ { return 404; }
}
```

`/etc/nginx/snippets/railtakt-proxy.conf`:

```nginx
proxy_http_version 1.1;
proxy_set_header Connection "";
proxy_set_header Host $host;                 # PFLICHT: der Server vergleicht Origin mit Host (Schutz vor fremden Seiten)
proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
proxy_set_header X-Forwarded-Proto $scheme;
proxy_read_timeout 30s;
proxy_send_timeout 30s;
```

**Ohne `proxy_set_header Host $host`** sieht der Server den Host `railtakt` (Upstream-Name) und lehnt
jeden schreibenden Aufruf aus dem Browser mit 403 „fremde Herkunft“ ab.

### 6.3 Sicherheitsheader

`/etc/nginx/snippets/railtakt-headers.conf`:

```nginx
add_header Strict-Transport-Security "max-age=63072000; includeSubDomains" always;
add_header X-Content-Type-Options "nosniff" always;
add_header Referrer-Policy "strict-origin-when-cross-origin" always;
add_header Permissions-Policy "geolocation=(), camera=(), microphone=(), payment=()" always;
add_header Cross-Origin-Opener-Policy "same-origin" always;
add_header Content-Security-Policy "default-src 'self'; script-src 'self'; worker-src 'self' blob:; child-src blob:; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob: https://*.tile.stadtplan-ilmenau.de https://vtile.stadtplan-ilmenau.de; connect-src 'self' https://vtile.stadtplan-ilmenau.de https://*.tile.stadtplan-ilmenau.de; font-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'" always;
```

Zur CSP:
- MapLibre startet seine Worker aus `blob:`-Adressen und setzt Inline-Styles → `worker-src blob:` und
  `style-src 'unsafe-inline'` sind nötig. Inline-Skripte gibt es nicht (`script-src 'self'` reicht).
- Kartenstil, Schriften (Glyphs), Sprites und Kacheln kommen vom Kachelserver → `connect-src`/`img-src`.
- Die Anmeldung verlässt die Seite per Link bzw. Weiterleitung (`/auth/login/…` → Anbieter); das
  regelt die CSP nicht, `form-action 'self'` stört also nicht.
- **Erst testen:** zunächst als `Content-Security-Policy-Report-Only` ausliefern, Spiel und
  Netz-Inspektor durchklicken, Browserkonsole auf Verstöße prüfen, dann scharf schalten.
- HSTS mit `includeSubDomains` erst setzen, wenn alle Subdomains https können; `preload` nur bewusst.

### 6.4 Protokolle und Datenschutz

Festgelegt (Datenschutzerklärung, Abschnitte 3 und 6): **IP-Adressen werden vor dem Schreiben
gekürzt**, Zugriffsprotokolle werden **nach 7 Tagen gelöscht**. Gilt genauso für den Kachelserver
(`vtile`/`tile.stadtplan-ilmenau.de`) – dort dieselbe Konfiguration einbauen.

In `http { … }`, z. B. `/etc/nginx/conf.d/anon-log.conf`:

```nginx
# IPv4: letztes Byte → 0 (1.2.3.4 → 1.2.3.0); IPv6: nur die ersten 48 Bit (2001:db8:1:… → 2001:db8:1::)
map $remote_addr $anon_ip {
    ~^(?P<net>\d+\.\d+\.\d+)\.\d+$          $net.0;
    ~^(?P<net>[0-9a-fA-F]+:[0-9a-fA-F]+:[0-9a-fA-F]+):  $net::;
    ~^(?P<net>[0-9a-fA-F]+:[0-9a-fA-F]*)::               $net::;   # verkürzt, z. B. 2001:db8::5
    ~:                                                   ::;       # sonst (::1, …) ganz weg
    default                                              0.0.0.0;
}
# $uri statt $request: ohne Abfrageteil – sonst stünden OAuth-Codes (/auth/callback?code=…&state=…)
# im Protokoll. $http_referer weglassen, er kann ebenfalls solche Adressen enthalten.
log_format anon '$anon_ip - [$time_local] "$request_method $uri $server_protocol" '
                '$status $body_bytes_sent "$http_user_agent" $request_time';
access_log /var/log/nginx/access.log anon;
```

Den `access_log` in **jedem** `server`-Block (auch Weiterleitungen) auf `anon` setzen bzw. nur global
definieren – ein vergessenes `access_log … combined` schreibt wieder volle Adressen.

**Fehlerprotokoll:** `error_log` lässt sich nicht kürzen; nginx schreibt dort bei Fehlern und bei
Ratenbegrenzung `client: <volle IP>`. Deshalb:
- `error_log /var/log/nginx/error.log error;` (keine `info`/`notice`-Stufe)
- `limit_req_log_level warn;` und `limit_conn_log_level warn;` bleiben unter `error` → nicht protokolliert;
  wer Angriffe sehen will, stellt sie kurzzeitig auf `error`.
- Fehlerprotokoll ebenfalls nach 7 Tagen löschen.

Aufbewahrung mit logrotate (`/etc/logrotate.d/nginx`):

```
/var/log/nginx/*.log {
    daily
    rotate 7
    missingok
    notifempty
    compress
    delaycompress
    sharedscripts
    postrotate
        [ -s /run/nginx.pid ] && kill -USR1 $(cat /run/nginx.pid)
    endscript
}
```

Nach dem Einrichten prüfen: `tail /var/log/nginx/access.log` zeigt nur `x.y.z.0` bzw. `…::`, keine
`code=`-Parameter. fail2ban für nginx funktioniert mit gekürzten Adressen nicht sinnvoll (würde ganze
/24-Netze sperren) – für SSH ist es davon unberührt.

Der Spielserver selbst protokolliert keine IP-Adressen; Docker-Logs des Servers enthalten keine.

## 7. Host absichern

- **SSH:** nur Schlüssel (`PasswordAuthentication no`), kein Root-Login (`PermitRootLogin no`),
  ggf. eigener Port oder Zugriff nur über VPN/Bastion; fail2ban oder sshguard.
- **Firewall:** eingehend nur 22 (bzw. SSH-Port), 80, 443. Docker-Ports zusätzlich nur an 127.0.0.1
  binden (siehe 3.2) – die Firewall allein reicht wegen Docker nicht.
- **Updates:** `unattended-upgrades` (Sicherheitsupdates), Docker-Images regelmäßig neu bauen
  (`docker compose build --pull`), PostGIS-Minor-Updates einspielen. Major-Updates von PostgreSQL
  (17 → 18) brauchen Dump/Restore oder `pg_upgrade` – nie einfach das Image-Tag hochsetzen.
- **Container:** läuft als Nutzer `railtakt` (UID 10001), schreibgeschütztes Dateisystem, keine
  Capabilities, `no-new-privileges`, Speicher- und Prozesslimit (siehe 3.2). Kein Docker-Socket in
  Container einbinden.
- **Geheimnisse:** `/etc/railtakt/` nur für root lesbar; die Automatisierung legt Secrets aus einem
  Tresor (Ansible Vault, sops, …) ab, nicht aus dem Repo.
- **Zeit:** NTP/chrony aktiv – Spielzeit, Sitzungsablauf und Takt hängen an der Uhr.
- **Entwicklerfunktionen:** `DEV_MODE` darf produktiv nie gesetzt sein (Geld aufs Konto, Neuplanung,
  Profiler auf Port 6060). Prüfen: `curl -s -o /dev/null -w '%{http_code}' -X POST https://railtakt.de/api/dev/grant` → 404.

## 8. Sicherung und Wiederherstellung

Zu sichern sind die Schemata `game` (Spielstand, Konten, Anmeldungen, Sitzungen) und `custom` (eigene
Netzkorrekturen). `net` lässt sich jederzeit neu importieren.

```sh
# täglich, z. B. per systemd-Timer oder cron
docker compose -f docker-compose.prod.yaml exec -T db \
  pg_dump -U railtakt -d railtakt -n game -n custom -Fc > /srv/backup/railtakt-$(date +%F).dump
find /srv/backup -name 'railtakt-*.dump' -mtime +14 -delete   # 14 Tage – so in der Datenschutzerklärung
```

- Sicherungen verschlüsselt **außerhalb** des Servers ablegen (restic, borg, …).
- Wiederherstellung regelmäßig testen: neue Datenbank, `pg_restore -d … railtakt-<datum>.dump`,
  Netz importieren, Server starten.
- Gelöschte Konten (Art. 17 DSGVO) verschwinden aus den Sicherungen erst mit deren Ablauf – die
  Datenschutzerklärung (Abschnitt 4) nennt die Frist.

## 9. Aktualisieren (Deployment)

```sh
git pull                                              # oder fertiges Image aus der Registry
docker compose -f docker-compose.prod.yaml build --pull server
docker compose -f docker-compose.prod.yaml up -d server
docker compose -f docker-compose.prod.yaml logs -f server   # bis "Server läuft auf …"
```

- Das Spielschema migriert der Server beim Start selbst (`CREATE … IF NOT EXISTS`, `ALTER … ADD
  COLUMN IF NOT EXISTS`). Vor Updates trotzdem sichern.
- Beim Stoppen sichert der Server das Fahrgast- und Gütermodell → `stop_grace_period` nicht verkürzen,
  Container nie mit `kill -9` beenden. Fahrende Züge laufen nach dem Neustart weiter (sie stehen in der DB).
- Während des Neustarts (Netz laden, ≈ 20–60 s) antwortet der Server nicht; nginx liefert 502. Wer das
  vermeiden will, hinterlegt eine statische Wartungsseite (`error_page 502 /wartung.html`).

## 10. Überwachung

- Healthcheck des Containers (siehe 3.2) und ein externer Prüfdienst auf `https://railtakt.de/`.
- Log beobachten auf `Fehler:`, `Betrieb:`, `Takt:`, `Anmeldung …` (z. B. mit Loki/Promtail oder
  einfach `docker compose logs`).
- Datenbank: `pg_stat_statements` zeigt teure Abfragen; Plattenplatz von `pgdata` und Sicherungen.
- Zertifikatsablauf (certbot erneuert automatisch, `certbot renew --dry-run` testen).

## 11. Checkliste vor dem Start

- [ ] `PUBLIC_URL=https://railtakt.de`, kein `DEV_MODE`
- [ ] Datenbank ohne veröffentlichten Port, eigenes starkes Passwort
- [ ] Server-Port nur an 127.0.0.1
- [ ] nginx: `Host $host` weitergereicht, http→https, railtakt.com→railtakt.de, Sicherheitsheader, CSP getestet
- [ ] OAuth: Produktions-Rücksprungadressen bei allen vier Anbietern, Google-App „In Produktion“, Domain bestätigt
- [ ] Vertrag zur Auftragsverarbeitung mit Hetzner abgeschlossen (Robot → Einstellungen); Standort Deutschland – so steht es in der Datenschutzerklärung
- [ ] nginx-Protokolle mit gekürzten IP-Adressen und ohne Abfrageteil, Löschung nach 7 Tagen (auch Kachelserver)
- [ ] Sicherung läuft, Wiederherstellung einmal getestet
- [ ] Firewall: nur SSH, 80, 443; SSH nur mit Schlüssel
- [ ] `POST /api/dev/grant` liefert 404
- [ ] Anmeldung mit jedem Anbieter einmal durchgespielt
- [ ] Google Search Console: Domain bestätigt, `https://railtakt.de/sitemap.xml` eingereicht; strukturierte Daten mit dem Rich-Results-Test geprüft

## 12. Tests (Gitea Actions) und Abhängigkeiten (Renovate)

- **CI:** `.gitea/workflows/ci.yaml` läuft bei jedem Push auf `main` und bei jedem Pull Request auf dem Runner
  mit dem Label `docker-host`. Zwei Jobs: Go (`gofmt`, `go vet ./...`, `go test ./...`, Build) und Frontend
  (`npm ci`, `tsc`, `vitest`, `vite build`). Ohne Datenbank: Tests mit `DATABASE_URL` überspringen sich.
  Voraussetzung: Actions im Repo aktiviert (Einstellungen → Actions), der Runner braucht Internetzugang für
  `setup-go`/`setup-node`.
- **Renovate:** `renovate.json` im Repo. Der Bot braucht Schreibrechte am Repo (Mitarbeiter) und muss das
  Repo kennen (Liste `repositories` oder `autodiscover`). Läuft montags früh, höchstens 5 offene PRs, Go-Version
  (go.mod + golang-Images) und Vite/Vitest jeweils gebündelt; neue Hauptversionen von PostGIS (Dump/Restore!)
  und MapLibre erst nach Freigabe im Dependency Dashboard (Issue im Repo). Nichts wird automatisch gemergt.

## 13. Mehrere Welten (Portal und Subdomains)

Konzept: `docs/spielkonzept.md` 11i, Aufbau: `docs/architektur.md` 4.4. Ohne `ACCOUNTS_DATABASE_URL` läuft
der Server wie bisher als einzelne Welt unter railtakt.de – die Umstellung ist erst nötig, wenn eine zweite
Welt dazukommt.

Zielbild: **railtakt.de** = Portal (Startseite, Hilfe, Neuigkeiten, zentrale Anmeldung, Weltauswahl),
**de.railtakt.de** = bisherige Welt, weitere Welten als eigene Subdomains. Alle in derselben
PostgreSQL-Instanz, jede Welt mit eigener Datenbank, dazu die Datenbank des Kontenverzeichnisses.

### 13.1 Kontenverzeichnis anlegen

```sh
# template0: template1 kann eine veraltete Collation-Version tragen ("collation version mismatch")
docker compose -f docker-compose.prod.yaml exec -T db \
  createdb -U railtakt -T template0 railtakt_accounts
```

Das Schema `accounts` legen Portal und Welten beim Start selbst an.

### 13.2 Dienste

Dasselbe Image, je Dienst eigene Umgebung. Geheimnisse wie in Abschnitt 5 in `/etc/railtakt/*.env`:

| | Portal (`portal.env`) | Welt de (`server.env`) |
|---|---|---|
| Rolle | `ROLE=portal` | – |
| Datenbanken | `ACCOUNTS_DATABASE_URL=…/railtakt_accounts` | `DATABASE_URL=…/railtakt`, `ACCOUNTS_DATABASE_URL=…/railtakt_accounts` |
| Adressen | `PUBLIC_URL=https://railtakt.de`, `PORTAL_DEFAULT_WORLD=de` | `PUBLIC_URL=https://de.railtakt.de`, `PORTAL_URL=https://railtakt.de` |
| Welt | – | `WORLD_ID=de`, `WORLD_NAME=Deutschland`, `WORLD_NAME_EN=Germany`, `WORLD_REGION=…`, `WORLD_REGION_EN=…`, `WORLD_OPEN=1` (0 = keine neuen Spieler) |
| Anbieter | `OAUTH_<ANBIETER>_ID` **und** `_SECRET` | nur `OAUTH_<ANBIETER>_ID` (welche Knöpfe erscheinen); keine Secrets |

In `docker-compose.prod.yaml` einen zweiten Dienst `portal` nach dem Muster von `server` ergänzen:
`env_file: /etc/railtakt/portal.env`, Port `127.0.0.1:8081:8080`, `mem_limit: 256m`, kein
`stop_grace_period` nötig (kein Spielbetrieb), Healthcheck wie beim Server. Weitere Welten: je ein Dienst
mit eigener Datenbank, eigener `WORLD_ID`, eigenem Port.

### 13.3 nginx

- `railtakt.de` → Portal (`127.0.0.1:8081`), `de.railtakt.de` → Welt (`127.0.0.1:8080`); die Blöcke aus
  Abschnitt 6.2 je Name übernehmen (Upstream anpassen). Zertifikat um `de.railtakt.de` erweitern (oder
  ein Wildcard-Zertifikat per DNS-Challenge, dann brauchen neue Welten kein neues Zertifikat).
- `proxy_set_header Host $host` bleibt Pflicht – Portal und Welt prüfen die Herkunft gegen den Host.
- Die Rücksprungadressen der Anbieter bleiben `https://railtakt.de/auth/callback/<anbieter>` – bei den
  Anbietern ändert sich nichts; neue Welten brauchen dort keinen Eintrag.
- Protokoll wie Abschnitt 6.4 ohne Abfrageteil: Die Übergabe `/auth/handoff?t=…` trägt einen (einmaligen,
  2 Minuten gültigen) Schein in der Adresse.

### 13.4 Bestehende Welt umstellen

1. Sichern (Abschnitt 8), Verzeichnis anlegen (13.1).
2. `server.env` um die Welt-Angaben ergänzen, `PUBLIC_URL=https://de.railtakt.de`; Portal-Dienst starten,
   nginx umstellen, dann die Welt neu starten. Im Log: `Kontenverzeichnis: n Spieler eingetragen`.
3. Sitzungs-Cookies gelten je Rechnername: Alle Spieler melden sich einmal neu an; die Anmeldung führt sie
   direkt in ihre Welt. Alte Lesezeichen auf `railtakt.de/play` leitet das Portal weiter.

### 13.5 Zweite Welt

- Neue Datenbank mit PostGIS (das Image richtet die Erweiterung nur in der ersten Datenbank ein):
  `createdb -U railtakt -T template0 railtakt_de2`, dann
  `psql -U railtakt -d railtakt_de2 -c 'CREATE EXTENSION postgis'`.
- **Gleiches Netz** (zweite Deutschland-Welt): Netz und Korrekturen übernehmen wie in Abschnitt 4.1, nur
  mit `-n net -n custom` und `-d railtakt_de2`; den Spielstand (`game`) legt der Server leer an.
- **Anderes Gebiet:** Daten aufbereiten und importieren wie in Abschnitt 4 mit
  `DATABASE_URL` auf die neue Datenbank.
- Dienst, nginx-Block und DNS-Eintrag ergänzen; die Welt meldet sich beim Start im Verzeichnis an und
  erscheint in der Weltauswahl. Zum Ausprobieren erst mit `WORLD_OPEN=0` starten (13.6).

### 13.6 Welt aktivieren und deaktivieren

Eine Welt hat drei Zustände. Maßgeblich ist der Eintrag in `accounts.world`, den die Welt bei **jedem
Start** aus ihrer Umgebung neu schreibt (Name, Adresse, `open`). Eine Änderung an `WORLD_*` wirkt also
erst nach dem Neustart der Welt; das Portal muss nicht neu starten.

| Zustand | Weltauswahl im Portal | Neue Spieler | Wer dort spielt |
|---|---|---|---|
| **Inaktiv** (Dienst nie gestartet) | nicht sichtbar | nein | – |
| **Geschlossen** (`WORLD_OPEN=0`) | sichtbar, grau, „geschlossen“ | nein | meldet sich normal an |
| **Offen** (`WORLD_OPEN=1` oder nicht gesetzt) | sichtbar, wählbar | ja | meldet sich normal an |

**Vorbereiten, aber noch nicht anbieten** (z. B. die zweite Deutschland-Welt): Datenbank, Dienst,
nginx und DNS einrichten (13.5), aber den Dienst **nicht starten** – solange er nie lief, kennt das
Verzeichnis die Welt nicht. Soll sie schon laufen (zum Prüfen unter ihrer Subdomain), mit `WORLD_OPEN=0`
starten: Sie steht dann als „geschlossen“ in der Auswahl, niemand kann sie wählen.

**Aktivieren (öffnen):**

```sh
# in der env-Datei der Welt (z. B. /etc/railtakt/world-de2.env): WORLD_OPEN=1
docker compose -f docker-compose.prod.yaml up -d world-de2      # startet bzw. startet neu
docker compose -f docker-compose.prod.yaml logs world-de2 | grep -i kontenverzeichnis
# prüfen: erscheint mit "open": true
curl -s https://railtakt.de/api/portal/worlds
```

**Für neue Spieler schließen** (Bestand spielt weiter): `WORLD_OPEN=0` setzen und die Welt neu starten.

**Ganz abschalten** (Dienst aus):

1. Erst schließen (`WORLD_OPEN=0`, Neustart) – sonst bietet das Portal die Welt weiter an und schickt
   neue Spieler auf einen Server, der nicht antwortet.
2. Dienst anhalten: `docker compose -f docker-compose.prod.yaml stop world-de2` (sichert das Fahrgastmodell).
3. Hat die Welt **keine Spieler**, den Eintrag löschen – dann verschwindet sie aus der Auswahl:

   ```sh
   docker compose -f docker-compose.prod.yaml exec -T db psql -U railtakt -d railtakt_accounts -c \
     "DELETE FROM accounts.world w WHERE id = 'de2' AND NOT EXISTS (SELECT 1 FROM accounts.account a WHERE a.world_id = w.id)"
   ```

   Hat sie Spieler, lässt die Datenbank das Löschen nicht zu (Fremdschlüssel): Die Welt bleibt als
   „geschlossen“ sichtbar, und ihre Spieler landen nach der Anmeldung auf der abgeschalteten Subdomain
   (nginx 502, besser eine Wartungsseite, 9.). Eine Welt mit Spielern daher nur kurz abschalten oder
   die Spieler vorher informieren.

Ist die Welt schon gelaufen und der Dienst gestoppt, lässt sie sich auch ohne Neustart schließen:
`UPDATE accounts.world SET open = false WHERE id = 'de2'` – beim nächsten Start gilt wieder `WORLD_OPEN`.

`PORTAL_DEFAULT_WORLD` (Ziel von `railtakt.de/play` ohne vorherigen Besuch) muss auf eine laufende Welt
zeigen, normalerweise `de`.

### 13.7 Sicherung

Zusätzlich zu `game` und `custom` jeder Welt die Datenbank des Kontenverzeichnisses sichern:

```sh
docker compose -f docker-compose.prod.yaml exec -T db \
  pg_dump -U railtakt -d railtakt_accounts -n accounts -Fc > /srv/backup/railtakt-accounts-$(date +%F).dump
```

Verzeichnis und Welten nach Möglichkeit zusammen zurückspielen; ein älteres Verzeichnis gleicht die Welt
beim Start mit ihren Spielern ab, nur in der Zwischenzeit verknüpfte Anbieter fehlen dann.
