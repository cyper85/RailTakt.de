// HTTP-Helfer der API: JSON lesen und schreiben, Fehler, angemeldeter Spieler, Transaktionen.

package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/msg"
	"trainsimulator/internal/store"
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("JSON schreiben: %v", err)
	}
}

// clientError: Meldung an den Spieler (HTTP 400), als Code mit Parametern (internal/msg).
func clientError(w http.ResponseWriter, m *msg.Msg) {
	writeJSON(w, http.StatusBadRequest, map[string]any{"error": m})
}

func serverError(w http.ResponseWriter, err error) {
	if errors.Is(err, context.Canceled) {
		return // Browser hat die Anfrage abgebrochen (z. B. Kartenkacheln beim Verschieben) – kein Fehler
	}
	log.Printf("Fehler: %v", err)
	writeJSON(w, http.StatusInternalServerError, map[string]any{"error": msg.New("err.internal")})
}

// Angemeldet wird über OAuth-Anbieter und ein Sitzungs-Cookie (auth.go, currentPlayer).

func requirePlayer(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool) (*store.Player, bool) {
	p, err := currentPlayer(r, pool)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": msg.New("err.notSignedIn")})
		return nil, false
	}
	return p, true
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		clientError(w, msg.New("err.badJSON", "text", err.Error()))
		return false
	}
	return true
}

// inTx führt fn in einer Transaktion aus. Gibt fn einen Fehler zurück, wird alles
// zurückgerollt – z. B. wird dann auch kein Kontingent verbraucht.
func inTx(ctx context.Context, pool *pgxpool.Pool, fn func(tx pgx.Tx) error) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Fehler, die der Spieler sehen soll, sind Meldungen (*msg.Msg, auch eingewickelt): HTTP 400 mit Code
// und Parametern. Alle anderen Fehler sind intern (HTTP 500, nur im Protokoll).
func writeErr(w http.ResponseWriter, err error) {
	if m := msg.From(err); m != nil {
		clientError(w, m)
		return
	}
	serverError(w, err)
}

// withPlayer: Handler nur für angemeldete Spieler (sonst 401).
func withPlayer(pool *pgxpool.Pool, fn func(w http.ResponseWriter, r *http.Request, p *store.Player)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if p, ok := requirePlayer(w, r, pool); ok {
			fn(w, r, p)
		}
	}
}

// pathID: ganzzahliger Pfadparameter {id} (0, wenn er fehlt oder keine Zahl ist).
func pathID(r *http.Request) int {
	id, _ := strconv.Atoi(r.PathValue("id"))
	return id
}

// devMode: Entwicklerfunktionen eingeschaltet (DEV_MODE=1).
var devMode = os.Getenv("DEV_MODE") == "1"

// ownVehicle lädt ein Fahrzeug des Spielers; fremde oder fehlende Fahrzeuge (und Lesefehler)
// sind für ihn „nicht gefunden“.
func ownVehicle(ctx context.Context, db store.Querier, playerID, id int) (*store.Vehicle, error) {
	v, err := store.GetVehicle(ctx, db, id)
	if err != nil || v.PlayerID != playerID {
		return nil, msg.New("err.vehicleNotFound")
	}
	return v, nil
}

// unlockName: Name einer Freischaltung als Meldung (Schlüssel ul.<id>, Text im Frontend).
func unlockName(id string) *msg.Msg { return msg.New("ul." + id) }
