# Produktions-Image für RailTakt (siehe docs/installation.md, Abschnitt 3).
# Bauen: docker compose -f docker-compose.prod.yaml build server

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
FROM alpine:3.25
RUN apk add --no-cache ca-certificates tzdata wget \
 && adduser -D -H -u 10001 railtakt
WORKDIR /app
COPY --from=go  /out/server /out/importer /app/
COPY --from=web /src/web /app/web
USER railtakt
EXPOSE 8080
ENTRYPOINT ["/app/server"]
