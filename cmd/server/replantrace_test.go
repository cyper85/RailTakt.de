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
// Nur auf Wunsch: REPLAN_TRACE=1 und DATABASE_URL; REPLAN_TRACE=relax nimmt vorher die Wartehalte
// zurück wie nach dem Serverstart.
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

	// REPLAN_WATCH (z. B. 15m): so lange alle paar Sekunden neu laden, bis die Neuplanung einmal nicht
	// zur Ruhe kommt (bei laufendem Server) – solche Zustände halten oft nur Sekunden.
	watch, _ := time.ParseDuration(os.Getenv("REPLAN_WATCH"))
	until := time.Now().Add(watch)
	var active []*activeRun
	var now time.Time
	for {
		runs, err := store.ListActiveRuns(ctx, pool)
		if err != nil {
			t.Fatal(err)
		}
		now = time.Now()
		var kept []*store.Run
		for _, r := range runs {
			if r.BrokenSince == nil || now.Sub(*r.BrokenSince) < game.BreakdownDuration {
				kept = append(kept, r)
			}
		}
		activeCache.Lock()
		clear(activeCache.m) // Fahrten frisch aus der Datenbank, nicht aus dem vorigen Versuch
		activeCache.Unlock()
		active = loadActive(g, kept)
		if os.Getenv("REPLAN_TRACE") == "relax" {
			relaxWaits(g, active, now) // wie nach dem Serverstart: Wartehalte zurücknehmen
		}
		reserved := e.reservedFor(ctx, g, active)
		nRes, broken := 0, 0
		for _, l := range reserved {
			nRes += len(l)
		}
		for _, a := range active {
			if a.run.BrokenSince != nil {
				broken++
			}
		}
		steps = nil
		nowGame := game.GameTime(now)
		const calls = 5 // je Aufruf 6 Durchläufe wie im Betrieb
		calm := false
		for call = 0; call < calls; call++ {
			t0 := time.Now()
			failed, ok := replanRuns(g, active, nowGame, reserved, nil)
			if call == 0 && ok && time.Now().Before(until) {
				calm = true
				break
			}
			if call == 0 {
				t.Logf("%s: %d laufende Fahrten (%d liegengeblieben), %d Takttrassen-Belegungen",
					now.Format("15:04:05"), len(active), broken, nRes)
			}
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
		if !calm {
			break
		}
		time.Sleep(3 * time.Second)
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
			from, to, game.GameTime(now)-a.start, a.run.BrokenSince != nil)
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

	// Paare unter diesen Fahrten, die aufeinander warten: wer steht wo im Weg des anderen?
	nowGame := game.GameTime(now)
	waitsOn := func(x *activeRun, id int) bool {
		for _, w := range x.run.Waits {
			if w.By == id {
				return true
			}
		}
		return false
	}
	for _, r := range list {
		for _, o := range list {
			x, y := byID[r.id], byID[o.id]
			if r.id >= o.id || perRun[r.id] < passes-1 || perRun[o.id] < passes-1 || !waitsOn(x, o.id) || !waitsOn(y, x.run.ID) {
				continue
			}
			ox, oy := x.occupy(g), y.occupy(g)
			for _, d := range [][2]*activeRun{{x, y}, {y, x}} {
				h, n := d[0], d[1]
				oh, on := ox, oy
				if h == y {
					oh, on = oy, ox
				}
				pos, v := h.prof.Position(nowGame - h.start)
				t.Logf("Paar %d/%d: Fahrt %d steht bei %.2f km (%.0f km/h); begonnene Belegungen, die %d noch braucht:",
					x.run.ID, y.run.ID, h.run.ID, pos/1000, v*3.6, n.run.ID)
				need := map[game.Resource][]game.Occupation{}
				for _, q := range on {
					if q.To > nowGame {
						need[q.Res] = append(need[q.Res], q)
					}
				}
				for _, q := range oh {
					if q.From <= nowGame && q.To > nowGame && need[q.Res] != nil {
						nq := need[q.Res][0]
						t.Logf("    %+v ab %.2f km, seit %.0f s, noch %.0f s – %d braucht es ab %.2f km in %.0f s",
							q.Res, q.D/1000, nowGame-q.From, q.To-nowGame, n.run.ID, nq.D/1000, nq.From-nowGame)
					}
				}
			}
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
		x, y := byID[p[0]], byID[p[1]]
		ox, oy := x.occupy(g), y.occupy(g)
		nowGame := game.GameTime(now)
		t.Logf("  %d ↔ %d: %d steht im Weg von %d: %v, umgekehrt: %v; liegengeblieben %v/%v; Vorrang hat %d",
			p[0], p[1], p[0], p[1], holds(ox, oy, nowGame), holds(oy, ox, nowGame),
			x.run.BrokenSince != nil, y.run.BrokenSince != nil,
			map[bool]int{true: p[1], false: p[0]}[precedes(y, x, map[int][]game.Occupation{p[0]: ox, p[1]: oy}, nowGame)])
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
