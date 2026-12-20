package main

import (
	"testing"
	"time"

	"trainsimulator/internal/game"
	"trainsimulator/internal/store"
)

// Gezählt wird nur Wartezeit hinter fremden Takttrassen (auch die verschobene Abfahrt) – nicht hinter
// laufenden Fahrten und nicht hinter der eigenen Takttrasse.
func TestConflictWaits(t *testing.T) {
	b := game.Booking{Delay: 120, DelayBy: -5, Waits: []game.Wait{
		{D: 100, Seconds: 200, By: -5}, // Takttrasse 5 von Umlauf 10
		{D: 200, Seconds: 300, By: -6}, // eigene Takttrasse
		{D: 300, Seconds: 400, By: 3},  // laufende Fahrt
		{D: 400, Seconds: 50, By: -7},  // Takttrasse 7 von Umlauf 11
	}}
	got := conflictWaits(b, map[int]int{5: 10, 6: 1, 7: 11}, 1)
	if len(got) != 2 || got[10] != 320 || got[11] != 50 {
		t.Errorf("Wartezeit je Umlauf %v, erwartet 10: 320 s, 11: 50 s", got)
	}
	s := &store.Schedule{ID: 1, ChangedAt: time.Unix(2000, 0)}
	byID := map[int]*store.Schedule{10: {ID: 10, ChangedAt: time.Unix(1000, 0)}, 11: {ID: 11}}
	obs := observedConflicts(s, b, "Zuglauf", 3600, map[int]int{5: 10, 6: 1, 7: 11}, byID)
	if len(obs) != 1 || obs[0].ScheduleID != 1 || obs[0].OtherID != 10 || obs[0].WaitingID != 1 || obs[0].Wait != 320 {
		t.Errorf("Konflikte %+v, erwartet einer: Umlauf 1 (jünger, wartet 320 s) muss lösen, 10 hat Vorrang", obs)
	}
}

// Lösen muss der zuletzt geänderte Umlauf – auch wenn der andere wartet; bei Gleichstand der spätere.
func TestYounger(t *testing.T) {
	old := &store.Schedule{ID: 1, ChangedAt: time.Unix(1000, 0)}
	fresh := &store.Schedule{ID: 2, ChangedAt: time.Unix(2000, 0)}
	if y, f := younger(old, fresh); y != fresh || f != old {
		t.Error("der zuletzt geänderte Umlauf muss lösen")
	}
	same := &store.Schedule{ID: 3, ChangedAt: time.Unix(1000, 0)}
	if y, _ := younger(same, old); y != same {
		t.Error("Gleichstand: der später angelegte muss lösen")
	}
	b := game.Booking{Waits: []game.Wait{{D: 1, Seconds: 600, By: -9}}}
	obs := observedConflicts(old, b, "Zuglauf", 0, map[int]int{9: 2}, map[int]*store.Schedule{2: fresh})
	if len(obs) != 1 || obs[0].ScheduleID != 2 || obs[0].WaitingID != 1 {
		t.Errorf("älterer Umlauf wartet: lösen muss der jüngere – %+v", obs)
	}
}

// Stufen: Frist ab Anzeige, dann Zuschlag, dann ruhend – nicht bei eigenen, nicht gezeigten,
// seit der Änderung nicht mehr gesehenen Konflikten und nicht, wenn der andere inzwischen jünger ist.
func TestConflictDue(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	ago := func(d time.Duration) *time.Time { x := now.Add(-d); return &x }
	base := func() *store.Conflict {
		return &store.Conflict{PlayerID: 1, OtherPlayerID: 2, Active: true, ChangedAt: now.Add(-72 * time.Hour),
			OtherChanged: now.Add(-100 * time.Hour), LastSeen: now.Add(-time.Minute)}
	}
	cases := []struct {
		name string
		mod  func(c *store.Conflict)
		want conflictStep
	}{
		{"nicht gezeigt", func(c *store.Conflict) {}, stepNone},
		{"Frist läuft", func(c *store.Conflict) { c.ShownAt = ago(23 * time.Hour) }, stepNone},
		{"Frist vorbei", func(c *store.Conflict) { c.ShownAt = ago(25 * time.Hour) }, stepSurcharge},
		{"eigene Umläufe", func(c *store.Conflict) { c.ShownAt = ago(25 * time.Hour); c.OtherPlayerID = 1 }, stepNone},
		{"angehalten", func(c *store.Conflict) { c.ShownAt = ago(25 * time.Hour); c.Active = false }, stepNone},
		{"seit Änderung nicht gesehen", func(c *store.Conflict) {
			c.ShownAt = ago(25 * time.Hour)
			c.ChangedAt = now.Add(-30 * time.Second)
		}, stepNone},
		{"anderer jetzt jünger", func(c *store.Conflict) {
			c.ShownAt = ago(25 * time.Hour)
			c.OtherChanged = now.Add(-time.Hour)
		}, stepNone},
		{"ohne Lösung geprüft", func(c *store.Conflict) {
			c.ShownAt = ago(50 * time.Hour)
			c.CheckedAt = ago(time.Hour)
		}, stepNone},
		{"Zuschlag läuft", func(c *store.Conflict) {
			c.ShownAt = ago(30 * time.Hour)
			c.Surcharge = ago(6 * time.Hour)
		}, stepNone},
		{"Zuschlag vorbei", func(c *store.Conflict) {
			c.ShownAt = ago(50 * time.Hour)
			c.Surcharge = ago(25 * time.Hour)
		}, stepSuspend},
	}
	for _, tc := range cases {
		c := base()
		tc.mod(c)
		if got := conflictDue(c, now); got != tc.want {
			t.Errorf("%s: Stufe %d, erwartet %d", tc.name, got, tc.want)
		}
	}
}

// Startminute verschieben: Eine fremde Takttrasse sperrt Mitte–Ostdorf 15 min lang genau dann, wenn
// die Taktfahrt dort ankommt. Ohne Verschiebung wartet sie zu lange; die kleinste Verschiebung, mit der
// sie ohne Konflikt durchkommt, liegt innerhalb eines halben Takts.
func TestShiftFree(t *testing.T) {
	g, chain := testChain(t)
	s := &store.Schedule{ID: 1, IntervalMin: 60, HourFrom: 0, HourTo: 24, Days: 127}
	far := time.Now().Add(time.Minute)
	ref := g.BlockOf(6)
	other := []game.Occupation{{Res: game.Resource{Block: ref.Block}, Dir: -1, From: 3600, To: 3600 + 900, RunID: -5}}
	if shiftFree(g, chain, s, 0, 0, other, far) {
		t.Fatal("ohne Verschiebung konfliktfrei – Testaufbau erzeugt keinen Konflikt")
	}
	found := 0
	for k := 1; k <= s.IntervalMin/2 && found == 0; k++ {
		for _, d := range []int{k, -k} {
			if shiftFree(g, chain, s, d, 0, other, far) {
				found = d
				break
			}
		}
	}
	if found == 0 {
		t.Fatal("keine Verschiebung bis zu einem halben Takt gefunden")
	}
	if !shiftFree(g, chain, s, found, 0, nil, far) {
		t.Error("ohne fremde Belegung nicht konfliktfrei")
	}
	t.Logf("kleinste Verschiebung: %+d min", found)
}
