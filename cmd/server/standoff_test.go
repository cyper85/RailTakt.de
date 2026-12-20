package main

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/game"
	"trainsimulator/internal/store"
)

// TestStandoffOrigin beobachtet bei laufendem Server, wie ein Gegenüber entsteht (zwei Züge stehen
// jeder in einem Abschnitt, den der andere noch braucht, und warten aufeinander): Alle paar Sekunden den Betrieb aus der
// Datenbank lesen, je Fahrt Position, Wartehalte und die Fahrten merken, denen sie im Weg steht; bei
// einem neuen Gegenüber den Verlauf beider Fahrten ausgeben. Schreibt nichts.
// Nur auf Wunsch: STANDOFF_WATCH=15m und DATABASE_URL.
func TestStandoffOrigin(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	watch, _ := time.ParseDuration(os.Getenv("STANDOFF_WATCH"))
	if watch == 0 || dsn == "" {
		t.Skip("STANDOFF_WATCH=15m und DATABASE_URL setzen")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	gc := &graphCache{pool: pool}
	g, err := gc.get(ctx)
	if err != nil {
		t.Fatal(err)
	}

	type snap struct {
		at       time.Time
		pos, v   float64
		waits    string
		blocks   string // Fahrten, denen sie im Weg steht, mit Abschnitt
		departed float64
	}
	waitsFor := func(a *activeRun, id int) bool {
		for _, w := range a.run.Waits {
			if w.By == id {
				return true
			}
		}
		return false
	}
	history := map[int][]snap{}
	names := map[int]string{}
	seen := map[[2]int]bool{}
	found := 0
	first := true // beim ersten Lesen bestehende Gegenüber nur nennen (kein Verlauf)
	until := time.Now().Add(watch)
	for time.Now().Before(until) && found < 4 {
		runs, err := store.ListActiveRuns(ctx, pool)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Now()
		nowGame := game.GameTime(now)
		active := loadActive(g, runs)
		occ := map[int][]game.Occupation{}
		byID := map[int]*activeRun{}
		need := map[game.Resource][]game.Occupation{} // wer braucht die Ressource noch
		for _, a := range active {
			id := a.run.ID
			byID[id] = a
			names[id] = a.run.VehicleName
			occ[id] = a.occupy(g)
			for _, o := range occ[id] {
				if o.To > nowGame {
					need[o.Res] = append(need[o.Res], o)
				}
			}
		}
		// x steht y im Weg: x belegt schon eine Ressource, die y noch braucht (erste davon)
		blocks := map[[2]int]game.Occupation{}
		for _, a := range active {
			for _, o := range occ[a.run.ID] {
				if o.From > nowGame || o.To <= nowGame {
					continue
				}
				for _, q := range need[o.Res] {
					k := [2]int{a.run.ID, q.RunID}
					if _, ok := blocks[k]; !ok && q.RunID != a.run.ID && !game.Shareable(o, q) {
						blocks[k] = o
					}
				}
			}
		}
		perRun := map[int][]string{}
		for k, o := range blocks {
			perRun[k[0]] = append(perRun[k[0]], fmt.Sprintf("%d@%.2fkm", k[1], o.D/1000))
		}
		for _, a := range active {
			id := a.run.ID
			pos, v := a.prof.Position(nowGame - a.start)
			var ws []string
			for _, w := range a.run.Waits {
				ws = append(ws, fmt.Sprintf("%.2fkm %.0fs/%d", w.D/1000, w.Seconds, w.By))
			}
			bl := perRun[id]
			sort.Strings(bl)
			s := snap{now, pos, v, strings.Join(ws, " "), strings.Join(bl, " "), nowGame - a.start}
			h := history[id]
			if n := len(h); n == 0 || h[n-1].waits != s.waits || h[n-1].blocks != s.blocks ||
				(h[n-1].v > 0) != (s.v > 0) {
				history[id] = append(h, s)
			}
		}
		for k := range blocks {
			x, y := k[0], k[1]
			if x > y {
				continue
			}
			if _, ok := blocks[[2]int{y, x}]; !ok || seen[k] || !waitsFor(byID[x], y) || !waitsFor(byID[y], x) {
				continue // echtes Gegenüber: jeder steht dem anderen im Weg und wartet auf ihn
			}
			seen[k] = true
			if first {
				t.Logf("schon beim Start: %d (%s) ↔ %d (%s)", x, names[x], y, names[y])
				continue
			}
			found++
			t.Logf("=== %s Gegenüber %d (%s) ↔ %d (%s)", now.Format("15:04:05"), x, names[x], y, names[y])
			for _, id := range []int{x, y} {
				a := byID[id]
				halts := a.run.HaltNames
				t.Logf("Fahrt %d %s → %s:", id, halts[0], halts[len(halts)-1])
				for _, s := range history[id] {
					t.Logf("  %s  %7.2f km %4.0f km/h | wartet: %s | im Weg von: %s", s.at.Format("15:04:05"),
						s.pos/1000, s.v*3.6, s.waits, s.blocks)
				}
			}
		}
		first = false
		time.Sleep(3 * time.Second)
	}
	t.Logf("%d Gegenüber beobachtet", found)
}
