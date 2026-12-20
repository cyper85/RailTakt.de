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

// TestReplanTrace misst, warum die Neuplanung nicht zur Ruhe kommt: plant die laufenden Fahrten der
// Datenbank wie die volle Neuplanung (alle 10 min) und gibt je Durchlauf aus, welche Fahrten wie viel
// Wartezeit dazubekamen und auf wen sie warten. Schreibt nichts in die Datenbank.
// Nur auf Wunsch: REPLAN_TRACE=1 und DATABASE_URL.
func TestReplanTrace(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if os.Getenv("REPLAN_TRACE") == "" || dsn == "" {
		t.Skip("REPLAN_TRACE=1 und DATABASE_URL setzen")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	e := &economy{pool: pool, cache: &graphCache{pool: pool}}
	g, err := e.cache.get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	runs, err := store.ListActiveRuns(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	var kept []*store.Run
	for _, r := range runs {
		if r.BrokenSince == nil || now.Sub(*r.BrokenSince) < game.BreakdownDuration {
			kept = append(kept, r)
		}
	}
	active := loadActive(g, kept)
	reserved := e.reservedFor(ctx, g, active)
	nRes := 0
	for _, l := range reserved {
		nRes += len(l)
	}
	broken := 0
	for _, a := range active {
		if a.run.BrokenSince != nil {
			broken++
		}
	}
	t.Logf("%d laufende Fahrten (%d liegengeblieben), %d Takttrassen-Belegungen", len(active), broken, nRes)

	type step struct {
		call, pass int
		id         int
		added      float64
		by         []int
		after      []game.Wait
	}
	var steps []step
	call := 0
	sum := func(ws []game.Wait) float64 {
		s := 0.0
		for _, w := range ws {
			s += w.Seconds
		}
		return s
	}
	replanTrace = func(pass int, a *activeRun, before, after []game.Wait) {
		byBefore := map[int]bool{}
		for _, w := range before {
			byBefore[w.By] = true
		}
		var by []int
		for _, w := range after {
			if !byBefore[w.By] {
				by = append(by, w.By)
			}
		}
		steps = append(steps, step{call, pass, a.run.ID, sum(after) - sum(before), by, after})
	}
	defer func() { replanTrace = nil }()

	nowGame := game.GameTime(now)
	const calls = 5 // je Aufruf 6 Durchläufe wie im Betrieb
	for call = 0; call < calls; call++ {
		t0 := time.Now()
		failed, ok := replanRuns(g, active, nowGame, reserved, nil)
		n, total := 0, 0.0
		for _, s := range steps {
			if s.call == call {
				n++
				total += s.added
			}
		}
		t.Logf("Aufruf %d: ruhig=%v, %d Änderungen, +%.0f s Wartezeit, %d ohne Lösung, %v",
			call+1, ok, n, total, len(failed), time.Since(t0).Round(time.Millisecond))
		if ok {
			break
		}
	}

	// Je Durchlauf
	byPass := map[[2]int][]step{}
	var keys [][2]int
	for _, s := range steps {
		k := [2]int{s.call, s.pass}
		if byPass[k] == nil {
			keys = append(keys, k)
		}
		byPass[k] = append(byPass[k], s)
	}
	for _, k := range keys {
		list := byPass[k]
		adds := make([]float64, len(list))
		total := 0.0
		for i, s := range list {
			adds[i] = s.added
			total += s.added
		}
		sort.Float64s(adds)
		t.Logf("  Aufruf %d Durchlauf %d: %3d Fahrten geändert, +%6.0f s (Median %.0f s, max %.0f s)",
			k[0]+1, k[1]+1, len(list), total, adds[len(adds)/2], adds[len(adds)-1])
	}

	// Fahrten nach Zahl der Änderungen, mit Zuwachs und neuen Wartegründen
	type runStat struct {
		id, n int
		added float64
		by    map[int]int
	}
	stats := map[int]*runStat{}
	for _, s := range steps {
		r := stats[s.id]
		if r == nil {
			r = &runStat{id: s.id, by: map[int]int{}}
			stats[s.id] = r
		}
		r.n++
		r.added += s.added
		for _, b := range s.by {
			r.by[b]++
		}
	}
	list := make([]*runStat, 0, len(stats))
	for _, r := range stats {
		list = append(list, r)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].n != list[j].n {
			return list[i].n > list[j].n
		}
		return list[i].id < list[j].id
	})
	t.Logf("%d Fahrten überhaupt geändert; häufigste:", len(list))
	byID := map[int]*activeRun{}
	for _, a := range active {
		byID[a.run.ID] = a
	}
	for i, r := range list {
		if i == 25 {
			break
		}
		var by []string
		for b, n := range r.by {
			mark := ""
			if b > r.id {
				mark = " (später gebucht!)"
			}
			if x := byID[b]; x != nil && x.run.BrokenSince != nil {
				mark += " (liegengeblieben)"
			}
			by = append(by, fmt.Sprintf("%d×%d%s", b, n, mark))
		}
		sort.Strings(by)
		a := byID[r.id]
		t.Logf("  Fahrt %d (%s): %d× geändert, +%.0f s, neu wartend auf %s", r.id, a.run.VehicleName, r.n,
			r.added, strings.Join(by, ", "))
	}

	// Wartehalte je Durchlauf für die Fahrten, die sich im ersten Aufruf in (fast) jedem Durchlauf änderten
	passes := 0
	for _, s := range steps {
		if s.call == 0 && s.pass+1 > passes {
			passes = s.pass + 1
		}
	}
	perRun := map[int]int{}
	for _, s := range steps {
		if s.call == 0 {
			perRun[s.id]++
		}
	}
	for _, r := range list {
		if passes < 6 || perRun[r.id] < passes-1 {
			continue
		}
		a := byID[r.id]
		halts := a.run.HaltNames
		from, to := "", ""
		if len(halts) > 0 {
			from, to = halts[0], halts[len(halts)-1]
		}
		t.Logf("Fahrt %d (%s, %s → %s, Abfahrt vor %.0f s, liegengeblieben %v):", r.id, a.run.VehicleName,
			from, to, nowGame-a.start, a.run.BrokenSince != nil)
		for _, s := range steps {
			if s.id != r.id || s.call != 0 {
				continue
			}
			var ws []string
			for _, w := range s.after {
				ws = append(ws, fmt.Sprintf("%.2f km %.0f s auf %d", w.D/1000, w.Seconds, w.By))
			}
			t.Logf("  Durchlauf %d (+%.0f s): %s", s.pass+1, s.added, strings.Join(ws, " | "))
		}
	}

	// Gegenseitiges Warten: A wartet neu auf B und B neu auf A
	pairs := map[[2]int]bool{}
	for _, r := range list {
		for b := range r.by {
			if o := stats[b]; o != nil && o.by[r.id] > 0 && r.id < b {
				pairs[[2]int{r.id, b}] = true
			}
		}
	}
	t.Logf("%d Paare, die gegenseitig aufeinander warten", len(pairs))
	for p := range pairs {
		t.Logf("  %d ↔ %d", p[0], p[1])
	}
}

// TestReplanLogSummary: Die Logzeile nennt die Änderungen je Durchlauf und nur die Fahrten, die sich in
// jedem Durchlauf änderten, mit Zuwachs und neuen Wartegründen.
func TestReplanLogSummary(t *testing.T) {
	a := &activeRun{run: &store.Run{ID: 5, VehicleName: "A"}}
	b := &activeRun{run: &store.Run{ID: 7, VehicleName: "B"}}
	var l replanLog
	l.add(0, a, nil, []game.Wait{{D: 1, Seconds: 30, By: 9}})
	l.add(0, b, nil, []game.Wait{{D: 1, Seconds: 10, By: 5}})
	l.add(1, a, []game.Wait{{D: 1, Seconds: 30, By: 9}}, []game.Wait{{D: 1, Seconds: 30, By: 9}, {D: 2, Seconds: 20, By: -3}})
	want := "je Durchlauf geändert 2/1; dauernd: Fahrt 5 (A) +50 s, wartet neu auf -3, 9 später"
	if got := l.summary(); got != want {
		t.Fatalf("summary = %q, want %q", got, want)
	}
}
