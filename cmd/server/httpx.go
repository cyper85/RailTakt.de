// HTTP-Helfer der API: JSON lesen und schreiben, Fehler, angemeldeter Spieler, Transaktionen.

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/store"
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("JSON schreiben: %v", err)
	}
}

func clientError(w http.ResponseWriter, msg string) {
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": msg})
}

func serverError(w http.ResponseWriter, err error) {
	log.Printf("Fehler: %v", err)
	if errors.Is(err, context.Canceled) {
		return
	}
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "interner Fehler"})
}

// Spieler werden vorerst nur über einen Namen angemeldet. Der Browser schickt die
// Spieler-ID im Header X-Player mit – ohne Passwort, also nur für die Entwicklung.

func currentPlayer(r *http.Request, pool *pgxpool.Pool) (*store.Player, error) {
	id, err := strconv.Atoi(r.Header.Get("X-Player"))
	if err != nil {
		return nil, store.ErrNotFound
	}
	return store.GetPlayer(r.Context(), pool, id)
}

func requirePlayer(w http.ResponseWriter, r *http.Request, pool *pgxpool.Pool) (*store.Player, bool) {
	p, err := currentPlayer(r, pool)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "nicht angemeldet"})
		return nil, false
	}
	return p, true
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		clientError(w, "ungültiges JSON: "+err.Error())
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

// userError ist ein Fehler, der dem Spieler angezeigt wird (HTTP 400).
type userError struct{ msg string }

func (e userError) Error() string { return e.msg }

func userErr(format string, args ...any) error { return userError{fmt.Sprintf(format, args...)} }

func writeErr(w http.ResponseWriter, err error) {
	var ue userError
	if errors.As(err, &ue) {
		clientError(w, ue.msg)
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
		return nil, userErr("Fahrzeug nicht gefunden")
	}
	return v, nil
}
