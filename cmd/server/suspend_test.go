package main

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/store"
)

// Ruhende Umläufe in der Datenbank: Zuglauf passt nicht zum Netz → Umlauf ruht (network), seine Zugläufe
// zählen nicht für die Nachfrage, Fortsetzen weckt ihn; Spieler länger weg → ruht (inactive).
// Braucht die Datenbank (DATABASE_URL); legt Testspieler, Zuglauf und Umlauf an und löscht sie.
func TestSuspendSchedules(t *testing.T) {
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

	var pid, rid int
	if err := pool.QueryRow(ctx, `INSERT INTO game.player (name) VALUES ($1) RETURNING id`,
		fmt.Sprint("ruht-", time.Now().UnixNano())).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO game.route (name, plan, steps, halts, length_m, network_version, status, problem, player_id)
		VALUES ('Testlauf', '{}', '[]', '[]', 0, 'alt', 'review', 'Gleis abgebaut', $1) RETURNING id`, pid).Scan(&rid); err != nil {
		t.Fatal(err)
	}
	s := &store.Schedule{PlayerID: pid, Name: "Testumlauf", Routes: []int{rid}, IntervalMin: 60, Active: true, HourTo: 24, Days: 127}
	if err := store.InsertSchedule(ctx, pool, s); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = pool.Exec(ctx, `DELETE FROM game.schedule WHERE player_id = $1`, pid)
		_, _ = pool.Exec(ctx, `DELETE FROM game.route WHERE player_id = $1`, pid)
		_, _ = pool.Exec(ctx, `DELETE FROM game.player WHERE id = $1`, pid)
	}()

	cand := func() *store.SuspendCandidate {
		list, err := store.SuspendCandidates(ctx, pool)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range list {
			if c.ScheduleID == s.ID {
				return &c
			}
		}
		return nil
	}

	// Zuglauf passt nicht zum Netz
	c := cand()
	if c == nil || c.Reason != store.SuspendNetwork || c.Note == nil || c.Note.Code != "sched.routeProblem" || c.Note.Params["route"] != "Testlauf" {
		t.Fatalf("Kandidat (Netz): %+v", c)
	}
	if ok, err := store.SuspendSchedule(ctx, pool, s.ID, c.Reason, c.Note); err != nil || !ok {
		t.Fatalf("ruhen lassen: %v %v", ok, err)
	}
	if ok, _ := store.SuspendSchedule(ctx, pool, s.ID, c.Reason, c.Note); ok {
		t.Error("ruht schon – zweites Mal darf nichts ändern")
	}
	if cand() != nil {
		t.Error("ruhender Umlauf ist wieder Kandidat")
	}
	sus, err := store.SuspendedRoutes(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if !sus[rid] {
		t.Error("Zuglauf des ruhenden Umlaufs zählt noch für die Nachfrage")
	}
	list, err := store.ListSchedules(ctx, pool, pid)
	if err != nil || len(list) != 1 || list[0].Active || list[0].Suspended != store.SuspendNetwork || list[0].SuspendedNote == nil {
		t.Fatalf("nach dem Ruhen: %+v %v", list, err)
	}

	// Fortsetzen weckt ihn
	if ok, err := store.SetScheduleActive(ctx, pool, s.ID, pid, true, nil); err != nil || !ok {
		t.Fatalf("fortsetzen: %v %v", ok, err)
	}
	list, _ = store.ListSchedules(ctx, pool, pid)
	if !list[0].Active || list[0].Suspended != "" {
		t.Errorf("nach dem Fortsetzen: active=%v suspended=%q", list[0].Active, list[0].Suspended)
	}
	if sus, _ = store.SuspendedRoutes(ctx, pool); sus[rid] {
		t.Error("Zuglauf zählt nach dem Fortsetzen nicht wieder")
	}

	// Spieler länger weg
	if _, err := pool.Exec(ctx, `UPDATE game.player SET last_seen_at = now() - interval '15 days' WHERE id = $1`, pid); err != nil {
		t.Fatal(err)
	}
	if c := cand(); c == nil || c.Reason != store.SuspendInactive {
		t.Errorf("Kandidat (inaktiv): %+v", c)
	}
	// … kommt zurück: Besuch zählt sofort (letzter Besuch älter als eine Stunde)
	if err := store.TouchPlayer(ctx, pool, pid); err != nil {
		t.Fatal(err)
	}
	if c := cand(); c == nil || c.Reason != store.SuspendNetwork {
		t.Errorf("nach dem Besuch: %+v (erwartet wieder nur der Netz-Grund)", c)
	}
}
