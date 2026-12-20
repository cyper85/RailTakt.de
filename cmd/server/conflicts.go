package main

// Trassenkonflikte (docs/spielkonzept.md „Trassenkonflikte“): Muss ein Zuglauf beim Reservieren der
// Takttrassen wegen der Takttrasse eines anderen Umlaufs mindestens conflictMinWait warten, ist das ein
// Konflikt. Lösen muss ihn der jüngere der beiden Umläufe (letzte Änderung durch den Spieler). Ablauf:
// Hinweis (Frist ab der ersten Anzeige) → nach conflictGrace Konfliktzuschlag auf die Takttrassen des
// Umlaufs → nach conflictSuspend ruht der Umlauf. Gelöst ist ein Konflikt, wenn er conflictResolved lang
// beim Reservieren nicht mehr auftritt. Konflikte zwischen eigenen Umläufen: nur Hinweis.
// Bestraft wird nur, wer den Konflikt lösen kann: mit Bildfahrplan immer, ohne nur, wenn eine
// Verschiebung der Startminute (bis zu einem halben Takt) ihn auflöst – dafür gibt es einen Knopf.

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"trainsimulator/internal/game"
	"trainsimulator/internal/msg"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
)

const (
	conflictMinWait  = 5 * 60.0      // Spielsekunden Wartezeit je Zuglauf, ab der ein Konflikt zählt
	conflictResolved = 2 * time.Hour // so lange nicht mehr gesehen: gelöst
	conflictGrace    = 24 * time.Hour
	conflictSuspend  = 24 * time.Hour
	// conflictSurcharge: Konfliktzuschlag als Vielfaches der Reservierungsgebühr, zusätzlich zu ihr
	// (zusammen das Dreifache)
	conflictSurcharge = 2
	// shiftBudget: Rechenzeit für die Suche nach einer Startminute ohne Konflikt. Sie läuft im Hintergrund
	// (shiftWorker), einer nach dem anderen: Lokal mit Kopie der Produktionsdaten brauchte die ganze Suche
	// 1–30 s je Umlauf (bis zu 60 Verschiebungen). Ist die Zeit vorbei, gilt „keine gefunden“.
	shiftBudget = 60 * time.Second
	// suggestFresh: so lange gilt ein Vorschlag für Anzeige und Übernehmen; suggestFreshEnforce: für die
	// Frage, ob ein Spieler ohne Bildfahrplan bestraft werden kann
	suggestFresh        = 10 * time.Minute
	suggestFreshEnforce = 2 * time.Hour
)

// conflictWaits: Wartezeit eines gebuchten Zuglaufs je anderem Umlauf, dessen Takttrasse vorging.
// schedOf ordnet einer Reservierung (ID) ihren Umlauf zu; own wird übergangen. Wartezeit hinter
// laufenden Fahrten (Störungen, spontane Fahrten) zählt nicht.
func conflictWaits(b game.Booking, schedOf map[int]int, own int) map[int]float64 {
	out := map[int]float64{}
	add := func(by int, s float64) {
		if by >= 0 || s <= 0 {
			return
		}
		if sid, ok := schedOf[-by]; ok && sid != own {
			out[sid] += s
		}
	}
	add(b.DelayBy, b.Delay)
	for _, w := range b.Waits {
		add(w.By, w.Seconds)
	}
	return out
}

// younger: Welcher der beiden Umläufe muss lösen? Der zuletzt geänderte, bei Gleichstand der später
// angelegte.
func younger(a, b *store.Schedule) (yields, first *store.Schedule) {
	if a.ChangedAt.After(b.ChangedAt) || a.ChangedAt.Equal(b.ChangedAt) && a.ID > b.ID {
		return a, b
	}
	return b, a
}

// observedConflicts: die Konflikte eines reservierten Zuglaufs von Umlauf s.
func observedConflicts(s *store.Schedule, b game.Booking, routeName string, dep float64,
	schedOf map[int]int, byID map[int]*store.Schedule) []store.Conflict {
	var out []store.Conflict
	for sid, w := range conflictWaits(b, schedOf, s.ID) {
		other := byID[sid]
		if w < conflictMinWait || other == nil {
			continue
		}
		yields, first := younger(s, other)
		out = append(out, store.Conflict{ScheduleID: yields.ID, OtherID: first.ID, WaitingID: s.ID,
			RouteName: routeName, Wait: w, GameTime: dep})
	}
	return out
}

// conflictStep: was mit einem Konflikt jetzt geschieht.
type conflictStep int

const (
	stepNone      conflictStep = iota
	stepSurcharge              // Frist abgelaufen: Konfliktzuschlag (wenn lösbar)
	stepSuspend                // Zuschlag lange genug: Umlauf ruht (wenn lösbar)
)

// conflictDue entscheidet ohne Datenbank, ob ein Konflikt jetzt die nächste Stufe erreicht.
func conflictDue(c *store.Conflict, now time.Time) conflictStep {
	switch {
	case c.Own() || c.ShownAt == nil || !c.Active:
		return stepNone // eigene Umläufe, noch nicht gezeigt, Umlauf fährt nicht
	case !c.LastSeen.After(c.ChangedAt):
		return stepNone // seit der letzten Änderung nicht mehr gesehen – vielleicht schon gelöst
	case c.ChangedAt.Before(c.OtherChanged):
		return stepNone // inzwischen ist der andere Umlauf der jüngere
	case c.Surcharge != nil:
		if now.Sub(*c.Surcharge) >= conflictSuspend {
			return stepSuspend
		}
		return stepNone
	case now.Sub(*c.ShownAt) < conflictGrace:
		return stepNone
	case c.CheckedAt != nil && now.Sub(*c.CheckedAt) < conflictGrace:
		return stepNone // ohne Bildfahrplan nicht lösbar – erst morgen wieder prüfen
	}
	return stepSurcharge
}

// enforceConflicts: gelöste Konflikte austragen, fällige Fristen durchsetzen (Wirtschaftsschleife, alle
// 30 s). Ohne Bildfahrplan wird erst nach einer Startminute gesucht (im Hintergrund); bis das Ergebnis da
// ist, wartet die Stufe.
func (e *economy) enforceConflicts(ctx context.Context) error {
	now := time.Now()
	resolved, err := store.ResolveStaleConflicts(ctx, e.pool, now.Add(-conflictResolved))
	if err != nil {
		return err
	}
	for _, c := range resolved {
		if c.ShownAt != nil {
			if err := store.LogSchedule(ctx, e.pool, c.ScheduleID, msg.New("slog.conflictResolved", "other", c.OtherName), true); err != nil {
				return err
			}
		}
	}
	list, err := store.AllConflicts(ctx, e.pool)
	if err != nil {
		return err
	}
	suspended := false
	for _, c := range list {
		step := conflictDue(c, now)
		if step == stepNone {
			continue
		}
		timetable, err := hasUnlock(ctx, e.pool, c.PlayerID, game.UnlockTimetable)
		if err != nil {
			return err
		}
		if !timetable {
			// ohne Bildfahrplan nur strafbar, wenn eine andere Startminute den Konflikt löst
			if c.SuggestAt == nil || now.Sub(*c.SuggestAt) > suggestFreshEnforce {
				e.queueShift(c.ScheduleID)
				continue
			}
			if c.SuggestMin == nil {
				first := c.CheckedAt == nil
				if err := store.SetConflictChecked(ctx, e.pool, c.ScheduleID, c.OtherID); err != nil {
					return err
				}
				if first {
					if err := store.LogSchedule(ctx, e.pool, c.ScheduleID, msg.New("slog.conflictOnlyTimetable", "other", c.OtherName), false); err != nil {
						return err
					}
				}
				continue
			}
		}
		switch step {
		case stepSurcharge:
			if err := store.SetConflictSurcharge(ctx, e.pool, c.ScheduleID, c.OtherID); err != nil {
				return err
			}
			if err := store.LogSchedule(ctx, e.pool, c.ScheduleID, msg.New("slog.conflictSurcharge", "other", c.OtherName), false); err != nil {
				return err
			}
			log.Printf("Umlauf %d (Spieler %d): Konfliktzuschlag wegen Umlauf %d", c.ScheduleID, c.PlayerID, c.OtherID)
		case stepSuspend:
			note := msg.New("susp.conflict", "other", c.OtherName, "route", c.RouteName)
			if _, err := e.suspend(ctx, store.SuspendCandidate{ScheduleID: c.ScheduleID, PlayerID: c.PlayerID,
				Name: c.Name, Reason: store.SuspendConflict, Note: note}); err != nil {
				return err
			}
			if err := store.DeleteConflicts(ctx, e.pool, c.ScheduleID); err != nil {
				return err
			}
			suspended = true
		}
	}
	if suspended {
		e.routesChanged(ctx)
	}
	return nil
}

// hasUnlock: Hat der Spieler die Freischaltung?
func hasUnlock(ctx context.Context, db store.Querier, playerID int, unlock string) (bool, error) {
	prog, err := store.LoadProgress(ctx, db, playerID)
	if err != nil {
		return false, err
	}
	return prog.Has(unlock), nil
}

// scheduleOf: ein Umlauf des Spielers (nil, wenn es ihn nicht gibt).
func (e *economy) scheduleOf(ctx context.Context, playerID, id int) (*store.Schedule, error) {
	list, err := store.ListSchedules(ctx, e.pool, playerID)
	if err != nil {
		return nil, err
	}
	for _, s := range list {
		if s.ID == id {
			return s, nil
		}
	}
	return nil, nil
}

// shiftSuggestion sucht eine Verschiebung der Startminute (ganze Minuten, bis zu einem halben Takt,
// kleinste zuerst), mit der die Taktfahrten im Vorlauf (reserveAhead) ganz ohne Konflikt durchkommen:
// kein Zuglauf wartet conflictMinWait oder länger. nil = keine gefunden (oder Rechenzeit vorbei).
// Gerechnet wie das Reservieren, gegen laufende Fahrten und fremde Takttrassen; schreibt nichts.
func (e *economy) shiftSuggestion(ctx context.Context, s *store.Schedule, deadline time.Time) (*int, error) {
	g, err := e.cache.get(ctx)
	if err != nil {
		return nil, err
	}
	plan, err := umlaufPlanFor(ctx, e.pool, e.cache, s)
	if err != nil {
		return nil, err
	}
	booked, err := bookedOccupations(ctx, e.pool, g)
	if err != nil {
		return nil, err
	}
	own, err := store.OpenReservations(ctx, e.pool, s.ID)
	if err != nil {
		return nil, err
	}
	ids := map[int]bool{}
	for _, r := range own {
		ids[r.ID] = true
	}
	booked = withoutReservations(booked, ids)
	now := gameNow()
	for k := 1; k <= s.IntervalMin/2; k++ {
		for _, d := range []int{k, -k} {
			if time.Now().After(deadline) || ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if shiftFree(g, plan.items, s, d, now, booked, deadline) {
				return &d, nil
			}
		}
	}
	return nil, nil
}

// shiftFree: Kommen die Taktfahrten im Vorlauf mit um d Minuten verschobener Startminute ohne Konflikt
// durch? Gerechnet ohne Gleiswechsel und mit Abbruch beim ersten Zuglauf, der zu lange wartet – sonst
// kostete jede verworfene Verschiebung die Gleiswechsel-Versuche (lokal bis 12 s je Umlauf). Ohne
// Datenbank – testbar.
func shiftFree(g *network.Graph, chain []chainItem, s *store.Schedule, d int, now float64, booked []game.Occupation, deadline time.Time) bool {
	interval := float64(s.IntervalMin) * 60
	offset := float64(s.OffsetMin+d) * 60
	cycle := chainEnd(chain)
	booked = append([]game.Occupation(nil), booked...)
	found := false
	for slot := int64((now - cycle - offset) / interval); float64(slot)*interval+offset <= now+reserveAhead; slot++ {
		t := float64(slot)*interval + offset
		if !game.Operates(s.HourFrom, s.HourTo, s.Days, t) {
			continue
		}
		plans, _, err := planSlotWith(g, chain, t, now, booked, nil, time.Time{}, slotOpts{noSwitch: true, maxWait: conflictMinWait})
		if err != nil || time.Now().After(deadline) {
			return false
		}
		for _, pl := range plans {
			if pl.booking.TotalWait() >= conflictMinWait {
				return false
			}
			found = true
			it := chain[pl.idx]
			booked = append(booked, game.Occupy(g, pl.route, pl.booking.Profile, it.length, pl.dep+pl.booking.Delay,
				pl.train.Mode() == game.ModeTram, 0)...)
		}
	}
	return found
}

// conflictOut: ein Trassenkonflikt für die Anzeige (in /api/me).
type conflictOut struct {
	ScheduleID  int     `json:"schedule_id"`
	Name        string  `json:"name"`
	OtherID     int     `json:"other_id"`
	OtherName   string  `json:"other_name"`
	OtherPlayer string  `json:"other_player"`
	Own         bool    `json:"own"`               // beide Umläufe gehören dem Spieler: keine Strafe
	Waiting     bool    `json:"waiting"`           // der eigene Umlauf wartet (sonst der andere)
	Route       string  `json:"route"`             // Zuglauf, der wartet
	Wait        float64 `json:"wait_s"`            // Spielsekunden
	GameTime    float64 `json:"game_time"`         // Abfahrt der Taktfahrt
	New         bool    `json:"new,omitempty"`     // eben zum ersten Mal gezeigt
	Stage       string  `json:"stage"`             // notice | surcharge
	NextIn      float64 `json:"next_in,omitempty"` // Sekunden (Echtzeit) bis zur nächsten Stufe
	Exempt      bool    `json:"exempt,omitempty"`  // ohne Bildfahrplan nicht lösbar: keine Strafe
	// Checking: Umlauf seit dem letzten Auftreten geändert – ob der Konflikt gelöst ist, zeigt das nächste
	// Reservieren (bis dahin keine Strafe)
	Checking bool `json:"checking,omitempty"`
}

// playerConflicts: die Konflikte, die der Spieler lösen muss; markiert sie als gezeigt (Beginn der Frist).
func playerConflicts(ctx context.Context, db store.Querier, playerID int) ([]conflictOut, error) {
	list, err := store.PlayerConflicts(ctx, db, playerID)
	if err != nil {
		return nil, err
	}
	out := []conflictOut{}
	if len(list) == 0 {
		return out, nil
	}
	if err := store.MarkConflictsShown(ctx, db, playerID); err != nil {
		return nil, err
	}
	now := time.Now()
	for _, c := range list {
		o := conflictOut{ScheduleID: c.ScheduleID, Name: c.Name, OtherID: c.OtherID, OtherName: c.OtherName,
			OtherPlayer: c.OtherPlayer, Own: c.Own(), Waiting: c.WaitingID == c.ScheduleID, Route: c.RouteName,
			Wait: c.Wait, GameTime: c.GameTime, Stage: "notice", New: c.ShownAt == nil}
		shown := now
		if c.ShownAt != nil {
			shown = *c.ShownAt
		}
		switch {
		case o.Own:
		case !c.LastSeen.After(c.ChangedAt):
			o.Checking = true
		case c.Surcharge != nil:
			o.Stage, o.NextIn = "surcharge", max(0, (conflictSuspend-now.Sub(*c.Surcharge)).Seconds())
		case c.CheckedAt != nil:
			o.Exempt = true
		default:
			o.NextIn = max(0, (conflictGrace - now.Sub(shown)).Seconds())
		}
		out = append(out, o)
	}
	return out, nil
}

// queueShift: Startminute für einen Umlauf im Hintergrund suchen lassen (ist die Schlange voll, beim
// nächsten Mal).
func (e *economy) queueShift(scheduleID int) {
	select {
	case e.shifts <- scheduleID:
	default:
	}
}

// shiftWorker sucht nacheinander Startminuten ohne Konflikt und merkt sie am Konflikt
// (schedule_conflict.suggest_*). Ein Umlauf, dessen Vorschlag noch frisch ist, wird übersprungen.
func (e *economy) shiftWorker(ctx context.Context) {
	for {
		var id int
		select {
		case <-ctx.Done():
			return
		case id = <-e.shifts:
		}
		list, err := store.ScheduleConflicts(ctx, e.pool, id)
		if err != nil || len(list) == 0 {
			continue
		}
		c := list[0]
		if c.SuggestAt != nil && time.Since(*c.SuggestAt) < suggestFresh {
			continue
		}
		s, err := e.scheduleOf(ctx, c.PlayerID, id)
		if err != nil || s == nil {
			continue
		}
		t0 := time.Now()
		sug, err := e.shiftSuggestion(ctx, s, time.Now().Add(shiftBudget))
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("Startminute für Umlauf %d: %v", id, err)
			}
			continue
		}
		if d := time.Since(t0); d > slowPhase {
			log.Printf("Langsam: Startminute für Umlauf %d gesucht %v", id, d.Round(time.Millisecond))
		}
		if err := store.SetConflictSuggestion(ctx, e.pool, id, sug); err != nil && ctx.Err() == nil {
			log.Printf("Startminute für Umlauf %d: %v", id, err)
		}
	}
}

// registerConflicts: Vorschlag und Übernahme einer anderen Startminute (auch ohne Bildfahrplan).
func registerConflicts(mux *http.ServeMux, e *economy) {
	pool := e.pool
	// Vorschlag: um wie viele Minuten verschieben, damit der Umlauf ohne Konflikt fährt?
	mux.HandleFunc("GET /api/schedules/{id}/conflict-shift", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		ctx := r.Context()
		id := pathID(r)
		list, err := store.PlayerConflicts(ctx, pool, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		var c *store.Conflict
		for _, x := range list {
			if x.ScheduleID == id {
				c = x
			}
		}
		if c == nil {
			writeJSON(w, http.StatusOK, map[string]any{"ready": true, "minutes": nil})
			return
		}
		if c.SuggestAt != nil && time.Since(*c.SuggestAt) < suggestFresh {
			writeJSON(w, http.StatusOK, map[string]any{"ready": true, "minutes": c.SuggestMin})
			return
		}
		e.queueShift(id) // im Hintergrund suchen; das Frontend fragt wieder
		writeJSON(w, http.StatusOK, map[string]any{"ready": false})
	}))

	// Übernehmen: nur die zuletzt vorgeschlagene Verschiebung (sonst wäre es das Ziehen der Startminute
	// im Bildfahrplan – eine Freischaltung).
	mux.HandleFunc("POST /api/schedules/{id}/conflict-shift", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		var req struct {
			Minutes int `json:"minutes"`
		}
		if !decode(w, r, &req) {
			return
		}
		ctx := r.Context()
		id := pathID(r)
		list, err := store.PlayerConflicts(ctx, pool, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		ok := false
		for _, c := range list {
			if c.ScheduleID == id && c.SuggestMin != nil && *c.SuggestMin == req.Minutes && c.SuggestAt != nil &&
				time.Since(*c.SuggestAt) < suggestFresh {
				ok = true
			}
		}
		if !ok {
			writeErr(w, msg.New("err.shiftStale"))
			return
		}
		bookMu.Lock()
		defer bookMu.Unlock()
		s := scheduleByID(ctx, pool, p.ID, id, nil)
		if s == nil {
			http.NotFound(w, r)
			return
		}
		s.OffsetMin = ((s.OffsetMin+req.Minutes)%s.IntervalMin + s.IntervalMin) % s.IntervalMin
		if _, err := store.SetScheduleOffset(ctx, pool, id, p.ID, s.OffsetMin, currentSlot(s, gameNow())); err != nil {
			serverError(w, err)
			return
		}
		if err := cancelReservations(ctx, pool, id); err != nil {
			serverError(w, err)
			return
		}
		if err := store.ClearConflictSuggestion(ctx, pool, id); err != nil {
			serverError(w, err)
			return
		}
		_ = store.LogSchedule(ctx, pool, id, msg.New("slog.conflictShifted", "n", fmt.Sprintf("%+d", req.Minutes)), true)
		writeJSON(w, http.StatusOK, map[string]int{"offset_min": s.OffsetMin})
	}))
}
