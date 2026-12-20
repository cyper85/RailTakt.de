package main

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/msg"
	"trainsimulator/internal/store"
)

// Takttrassen eines Umlaufs in einer Transaktion: Fehlt das Geld für die zweite Trasse, bleibt die
// erste (Savepoint), samt Buchung. Braucht die Datenbank (DATABASE_URL); alles in einer Transaktion,
// die am Ende zurückgerollt wird – es bleibt nichts zurück.
func TestReserveOneSavepoint(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL fehlt")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := store.MigrateGame(ctx, pool); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)

	var pid, rid int
	if err := tx.QueryRow(ctx, `INSERT INTO game.player (name, money) VALUES ($1, 150) RETURNING id`,
		fmt.Sprint("trasse-", time.Now().UnixNano())).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, `INSERT INTO game.route (name, plan, steps, halts, length_m, network_version, status, player_id)
		VALUES ('Testlauf', '{}', '[]', '[]', 0, 'v', 'ok', $1) RETURNING id`, pid).Scan(&rid); err != nil {
		t.Fatal(err)
	}
	s := &store.Schedule{PlayerID: pid, Name: "Testumlauf", Routes: []int{rid}, IntervalMin: 60, Active: true, HourTo: 24, Days: 127}
	if err := store.InsertSchedule(ctx, tx, s); err != nil {
		t.Fatal(err)
	}
	res := func(slot int64) *store.Reservation {
		return &store.Reservation{ScheduleID: s.ID, PlayerID: pid, Slot: slot, RouteID: rid, RouteName: "Testlauf",
			Dep: float64(slot) * 3600, Profile: []byte(`{}`), NetworkVersion: "v", Fee: 100}
	}
	if err := reserveOne(ctx, tx, res(1), pid, 0, msg.New("lg.reservation", "route", "Testlauf", "time", msg.Clock(3600)), 0); err != nil {
		t.Fatalf("erste Trasse: %v", err)
	}
	if err := reserveOne(ctx, tx, res(2), pid, 0, msg.New("lg.reservation", "route", "Testlauf", "time", msg.Clock(7200)), 0); err == nil {
		t.Fatal("zweite Trasse ohne Geld reserviert")
	}
	// Transaktion ist nach dem Fehler weiter benutzbar, die erste Trasse steht
	open, err := store.OpenReservations(ctx, tx, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	var money int64
	var lines int
	if err := tx.QueryRow(ctx, `SELECT money, (SELECT count(*) FROM game.ledger WHERE player_id = $1) FROM game.player WHERE id = $1`,
		pid).Scan(&money, &lines); err != nil {
		t.Fatal(err)
	}
	if len(open) != 1 || open[0].Slot != 1 || money != 50 || lines != 1 {
		t.Errorf("nach dem Fehlschlag: %d Trassen, Kontostand %d, %d Buchungen – erwartet 1, 50, 1", len(open), money, lines)
	}
}
