package main

// Bildfahrplan (Zeit-Weg-Diagramm) für die Taktplanung: Auf der Achse eines Zuglaufs stehen die
// Stationen (Bahnhofsbereiche und Haltepunkte); jede Fahrt, die diese Stationen berührt, erscheint
// als Linie aus Stationsbesuchen (Ein- und Ausfahrt). Gezeigt werden laufende Fahrten aller Spieler
// und die Vorschau künftiger Taktfahrten aller aktiven Umläufe (ohne Trassenkonflikte gerechnet).

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5/pgxpool"

	"trainsimulator/internal/game"
	"trainsimulator/internal/msg"
	"trainsimulator/internal/network"
	"trainsimulator/internal/store"
)

// stationVisit: Aufenthalt eines Zuglaufs in einer Station (Zeiten relativ zur Abfahrt).
type stationVisit struct {
	Place  string
	Name   string
	DA, DB float64       // Strecke ab Start (m): erster und letzter Knoten in der Station
	A, B   float64       // Zugmitte erreicht DA bzw. verlässt DB (Spielsekunden ab Abfahrt)
	K      int           // Halt Nummer K des Zuglaufs (-1 = Durchfahrt)
	Pass   bool          // Bahnhof mit Kreuzungs- bzw. Überholgleis
	PA, PB int           // Positionen im Zuglauf: erster und letzter Knoten in der Station
	Zone   *network.Zone // Bahnhofsbereich (nil bei einfachem Haltepunkt)
}

// routeVisits: Stationen eines Zuglaufs in Fahrtreihenfolge. Ohne Profil (prof == nil) nur die Strecke.
func routeVisits(g *network.Graph, r network.Route, prof *game.Profile) []stationVisit {
	haltK := map[int]int{}
	for k, h := range r.Halts {
		haltK[h] = k
	}
	var out []stationVisit
	gap := true // seit dem letzten Besuch kam freie Strecke
	d := 0.0
	for pos := 0; pos <= len(r.Steps); pos++ {
		node := g.NodeAt(r, pos)
		place := g.PlaceOf(node)
		if strings.HasPrefix(place, "node:") {
			gap = true
		} else {
			k, isHalt := haltK[pos]
			if !isHalt {
				k = -1
			}
			v := stationVisit{Place: place, DA: d, DB: d, K: k, PA: pos, PB: pos}
			if z := g.ZoneOf(node); z != nil {
				v.Zone = z
				v.Name = z.Name
				v.Pass = canPass(g, z)
			} else if st := g.StopAt(node); st != nil {
				v.Name = st.Name
			}
			if prof != nil && len(prof.Points) > 0 {
				v.A, v.B = prof.EnterTime(d), prof.LeaveTime(d)
				if isHalt {
					for _, h := range prof.Halts {
						if h.Pos == pos {
							v.A, v.B = math.Min(v.A, h.Arr), math.Max(v.B, h.Dep)
						}
					}
				}
			}
			if n := len(out); n > 0 && !gap && out[n-1].Place == place {
				last := &out[n-1]
				last.DB, last.PB, last.A, last.B = d, pos, math.Min(last.A, v.A), math.Max(last.B, v.B)
				if k >= 0 {
					last.K = k
				}
			} else {
				out = append(out, v)
			}
			gap = false
		}
		if pos < len(r.Steps) {
			d += g.Paths[r.Steps[pos].Path].Length
		}
	}
	return out
}

type ttStation struct {
	Name  string  `json:"name"`
	D     float64 `json:"d"`
	Pass  bool    `json:"pass,omitempty"`  // Kreuzen/Überholen möglich
	Major bool    `json:"major,omitempty"` // großer Bahnhof (Fernverkehrshalt): hier beginnen Abschnitte
}

// majorVisit: Liegt im Stationsbesuch ein Fernverkehrshalt (Abschnittsgrenze im Bildfahrplan)?
func majorVisit(g *network.Graph, r network.Route, v stationVisit) bool {
	for pos := v.PA; pos <= v.PB; pos++ {
		if st := g.StationAt(g.NodeAt(r, pos)); st != nil && st.LongDistance() {
			return true
		}
	}
	return false
}

// ttConflict: Zeitraum, in dem eine Vorschaufahrt mit einer anderen Fahrt um Strecke oder Weiche konkurriert.
type ttConflict struct {
	From float64 `json:"from"`
	To   float64 `json:"to"`
	With string  `json:"with"`
}

type ttHold struct {
	R int `json:"r"`
	K int `json:"k"`
	S int `json:"s"`
	// Aufenthalt vor einem Zuglauf an einer eigenen Basis (mit Automatischer Wartung): Wartungsfenster.
	// Need: geschätzte Werkstattzeit (Spielsekunden), wenn der Zug jeden Umlauf gewartet wird; Wait:
	// verfügbare Zeit (Wenden plus Aufenthalt).
	Base bool `json:"base,omitempty"`
	Need int  `json:"need,omitempty"`
	Wait int  `json:"wait,omitempty"`
}

type ttVisit struct {
	I int     `json:"i"` // Station auf der Achse
	A float64 `json:"a"` // Einfahrt (Spielsekunden)
	B float64 `json:"b"` // Ausfahrt
	H *ttHold `json:"h,omitempty"`
}

type ttTrain struct {
	Kind     string       `json:"kind"`                   // run (laufend) | plan (Taktvorschau)
	SID      int          `json:"sid,omitempty"`          // Umlauf (nur eigene)
	Interval int          `json:"interval_min,omitempty"` // Takt (nur eigene Vorschau)
	Mine     bool         `json:"mine"`
	Own      bool         `json:"own"` // gehört zum angezeigten Umlauf
	Label    string       `json:"label"`
	Player   string       `json:"player"`
	Schedule string       `json:"schedule,omitempty"`
	Segs     [][]ttVisit  `json:"segs"`
	Conflict []ttConflict `json:"conflicts,omitempty"`
	Part     string       `json:"part,omitempty"` // Flügelzug: Zugteil(e) der Vorschaulinie, z. B. „A“ oder „A+B“
}

// previewLine: eine Linie der Taktvorschau – beim gewöhnlichen Umlauf alle Zeilen, beim Flügelzug je
// Zugteil seine Zeilen. Gekuppelte Zeilen zeichnet nur der erste beteiligte Teil (sonst lägen zwei
// Linien übereinander); die anderen haben dort eine Lücke.
type previewLine struct {
	rows    []int
	partIdx int // Zugteil (0 = A; gewöhnlicher Umlauf: 0)
	part    string
	suffix  string
	draws   func(row int) bool
}

func previewLines(sc *store.Schedule, chain []chainItem) []previewLine {
	if !sc.Fluegel() {
		rows := make([]int, len(chain))
		for i := range rows {
			rows[i] = i
		}
		return []previewLine{{rows: rows, draws: func(int) bool { return true }}}
	}
	var out []previewLine
	for j := range sc.NumParts() {
		draws := func(row int) bool { return sc.RowParts(row)[0] == j }
		rows := partRows(sc, j)
		// gekuppelte Abschnitte, die diese Linie zeichnet (z. B. „A+B“)
		var coupled []string
		for _, row := range rows {
			if ps := sc.RowParts(row); len(ps) > 1 && draws(row) {
				var l []string
				for _, k := range ps {
					l = append(l, string(rune('A'+k)))
				}
				if c := strings.Join(l, "+"); !slices.Contains(coupled, c) {
					coupled = append(coupled, c)
				}
			}
		}
		suffix := " · " + string(rune('A'+j))
		if len(coupled) > 0 {
			suffix += " (" + strings.Join(coupled, ", ") + ")"
		}
		out = append(out, previewLine{rows: rows, partIdx: j, part: string(rune('A' + j)), suffix: suffix, draws: draws})
	}
	return out
}

// chainItem: ein Zuglauf im Umlauf mit Fahrtverlauf und Abfahrt relativ zur Taktabfahrt.
type chainItem struct {
	idx    int
	rec    *store.RouteRecord
	route  network.Route
	visits []stationVisit
	off    float64
	prof   game.Profile
	length float64
	tram   bool
	push   bool // beginnt geschoben
	train  game.Train
	turn   float64 // Übergang zum nächsten Zuglauf (Wenden, Verbindungsfahrt; am Ende: Abstellung)
	// Flügelzug (sonst nil): Zugteile dieser Zeile, je Teil die Mindestzeit nach seiner Ankunft (Wenden,
	// Flügeln, Vereinigen) und die Zeilen, nach deren Ankunft diese abfährt.
	parts []int
	wait  map[int]float64
	preds []int
	// Vereinigen über Taktfahrten (joinLags): lag je Teil – um so viele Taktfahrten später fuhr sein Zug
	// die vorige Zeile; predLag dasselbe je Vorgängerzeile; shift je Teil aufsummiert seit der Taktabfahrt.
	lag     map[int]int
	predLag map[int]int
	shift   map[int]int
}

// planChain rechnet einen Umlauf für einen Zug durch: Zugläufe (recs in Umlauf-Reihenfolge, Gleise
// schon gewählt) mit Wartezeiten, Übergänge.
// Beginnt mit der Lok vorn – außer der Umlauf endet mit der Lok hinten (Lokzug, der im Kopfbahnhof
// schiebt und erst vor der Ausfahrt umsetzt): dann beginnt er auch so (wie cycleMinutes).
func planChain(g *network.Graph, recs []*store.RouteRecord, s *store.Schedule, t game.Train) ([]chainItem, error) {
	out, endPush, err := planChainFrom(g, recs, s, t, false)
	if err == nil && endPush {
		out, _, err = planChainFrom(g, recs, s, t, true)
	}
	return out, err
}

func planChainFrom(g *network.Graph, recs []*store.RouteRecord, s *store.Schedule, t game.Train, push bool) ([]chainItem, bool, error) {
	var out []chainItem
	off := 0.0
	for i, rec := range recs {
		next := recs[(i+1)%len(recs)]
		t.PushStart = push
		revs, err := t.Check(g, rec.Route)
		if err != nil {
			return nil, false, err
		}
		start, holds := s.HoldsFor(i)
		if i > 0 {
			off += start
		}
		r := rec.Route
		r.Holds = holds
		prof := game.Compute(g, r, t, revs)
		out = append(out, chainItem{idx: i, rec: rec, route: r, visits: routeVisits(g, r, &prof), off: off,
			prof: prof, length: t.Length(), tram: t.Mode() == game.ModeTram, push: t.PushStart, train: t})
		off += prof.Duration
		turn, startPush, err := transitionTime(g, rec, next, t, t.EndPushing(revs))
		if err != nil && i == len(s.Routes)-1 {
			turn, startPush, err = layoverSeconds, false, nil
		}
		if err != nil {
			return nil, false, err
		}
		out[len(out)-1].turn = turn
		off += turn
		push = startPush
	}
	return out, push, nil
}

func holdSeconds(s *store.Schedule, r, k int) int {
	for _, h := range s.Holds {
		if h.R == r && h.K == k && r < len(s.Routes) && h.Route == s.Routes[r] {
			return h.S
		}
	}
	return 0
}

// axisStations: Stationen der Achse aus den Besuchen des Achsen-Zuglaufs, bis eine Station ein zweites Mal
// kommt (Ring, Pendel hin und zurück). Zusammengefasst werden gleichnamige Haltepunkte dicht hintereinander
// (je Richtung einer) und ein Bahnhof, den der Zug nach kurzer Fahrt nur über Weichenbereiche gleich wieder
// erreicht (zweiter Bahnsteig, Halt vor und hinter der Weiche) – sonst endete die Achse nach wenigen Metern.
// axisOf ordnet jeden Ort (Station oder Weichenbereich) seiner Station auf der Achse zu.
func axisStations(visits []stationVisit, major func(stationVisit) bool) ([]ttStation, []stationVisit, map[string]int) {
	const near = 2000 // m
	axisOf := map[string]int{}
	var stations []ttStation
	var axisVisits []stationVisit // je Station der Besuch des Achsen-Zuglaufs
	lastDB := 0.0
	merge := func(j int, v stationVisit) {
		axisVisits[j].PB, axisVisits[j].DB = v.PB, v.DB
		if axisVisits[j].Zone == nil {
			axisVisits[j].Zone = v.Zone
		}
		stations[j].Pass = stations[j].Pass || v.Pass
		stations[j].Major = stations[j].Major || major(v)
		lastDB = v.DB
	}
	for _, v := range visits {
		if j, seen := axisOf[v.Place]; seen {
			// derselbe Bahnhof gleich wieder, dazwischen nur Weichenbereiche: alles eine Station
			onlySwitches := v.DA-axisVisits[j].DB < near
			for i := j + 1; i < len(stations) && onlySwitches; i++ {
				onlySwitches = strings.HasPrefix(axisVisits[i].Place, "zone:") && axisVisits[i].K < 0
			}
			if !onlySwitches {
				break
			}
			for _, w := range axisVisits[j+1:] {
				merge(j, w)
			}
			for place, i := range axisOf {
				if i > j {
					axisOf[place] = j
				}
			}
			stations, axisVisits = stations[:j+1], axisVisits[:j+1]
			merge(j, v)
			stations[j].D = math.Round((axisVisits[j].DA + axisVisits[j].DB) / 2)
			continue
		}
		// gleichnamige Haltepunkte dicht hintereinander (je Richtung einer) sind eine Station
		if n := len(stations); n > 0 && stations[n-1].Name == v.Name && v.DA-lastDB < near {
			axisOf[v.Place] = n - 1
			merge(n-1, v)
			continue
		}
		lastDB = v.DB
		axisOf[v.Place] = len(stations)
		stations = append(stations, ttStation{Name: v.Name, D: math.Round((v.DA + v.DB) / 2), Pass: v.Pass, Major: major(v)})
		axisVisits = append(axisVisits, v)
	}
	return stations, axisVisits, axisOf
}

// axisSegments ordnet Stationsbesuche (absolute Zeiten) der Achse zu: zusammenhängende Stücke, solange der Zug
// keine Station außerhalb der Achse berührt (Stationen der Achse darf er auslassen, z. B. Haltepunkte am Gegengleis).
func axisSegments(visits []ttVisit, onAxis []bool) [][]ttVisit {
	var segs [][]ttVisit
	var cur []ttVisit
	flush := func() {
		if len(cur) > 0 {
			segs = append(segs, cur)
		}
		cur = nil
	}
	for i, v := range visits {
		if !onAxis[i] {
			flush()
			continue
		}
		if n := len(cur); n > 0 {
			if last := &cur[n-1]; last.I == v.I { // wieder dieselbe Station (z. B. Wende in der Abstellung)
				last.B = math.Max(last.B, v.B)
				if v.H != nil && (last.H == nil || last.H.R != 0 || last.H.K != 0) { // Startminute bleibt anfassbar
					last.H = v.H
				}
				continue
			}
		}
		cur = append(cur, v)
	}
	flush()
	return segs
}

func registerTimetableAPI(mux *http.ServeMux, pool *pgxpool.Pool, cache *graphCache) {
	mux.HandleFunc("GET /api/schedules/{id}/graph", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		if err := requireTimetable(r.Context(), pool, p.ID); err != nil {
			writeErr(w, err)
			return
		}
		id := pathID(r)
		axisIdx, _ := strconv.Atoi(r.URL.Query().Get("route"))
		ctx := r.Context()
		g, routes, err := loadRoutes(ctx, pool, cache, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		own, err := store.ListSchedules(ctx, pool, p.ID)
		if err != nil {
			serverError(w, err)
			return
		}
		var sched *store.Schedule
		for _, s := range own {
			if s.ID == id {
				sched = s
			}
		}
		if sched == nil {
			http.NotFound(w, r)
			return
		}
		if axisIdx < 0 || axisIdx >= len(sched.Routes) {
			axisIdx = 0
		}
		var axisRec *store.RouteRecord
		for _, rec := range routes {
			if rec.ID == sched.Routes[axisIdx] {
				axisRec = rec
			}
		}
		if axisRec == nil || axisRec.Status != "ok" {
			clientError(w, msg.New("err.routeMissingOrReview"))
			return
		}

		// Achse: Stationen des Zuglaufs bis zur ersten Wiederholung
		stations, axisVisits, axisOf := axisStations(routeVisits(g, axisRec.Route, nil),
			func(v stationVisit) bool { return majorVisit(g, axisRec.Route, v) })
		// Zweigleisige Abschnitte zwischen benachbarten Bahnhofsbereichen (Haltepunkte dazwischen
		// teilen das Ergebnis): double[i] gilt für den Abschnitt zwischen Station i und i+1.
		double := make([]bool, max(0, len(stations)-1))
		last := -1
		for i, v := range axisVisits {
			if v.Zone == nil {
				continue
			}
			if last >= 0 && doubleTrack(g, axisRec.Route, axisVisits[last].PB, v.PA, axisVisits[last].Zone, v.Zone) {
				for j := last; j < i; j++ {
					double[j] = true
				}
			}
			last = i
		}

		now := gameNow()
		// Planungsansicht (mode=plan): Musterfahrplan aller Umläufe nach Takt – ohne laufende und
		// gebuchte Fahrten, ohne „jetzt“; ohne Zeitangabe morgen zur selben vollen Stunde.
		planMode := r.URL.Query().Get("mode") == "plan"
		from, to := now-1800, now+3*3600
		if planMode {
			from = math.Floor(now/3600)*3600 + 86400
			to = from + 4*3600
		}
		if x, err := strconv.ParseFloat(r.URL.Query().Get("span"), 64); err == nil {
			to = from + x
		}
		if x, err := strconv.ParseFloat(r.URL.Query().Get("from"), 64); err == nil {
			from = x
		}
		if x, err := strconv.ParseFloat(r.URL.Query().Get("to"), 64); err == nil {
			to = x
		}
		to = math.Min(math.Max(to, from+600), from+12*3600)

		place := func(vs []stationVisit, t0 float64, hold func(stationVisit) *ttHold) ([]ttVisit, []bool) {
			out, on := make([]ttVisit, len(vs)), make([]bool, len(vs))
			for i, v := range vs {
				idx, ok := axisOf[v.Place]
				out[i], on[i] = ttVisit{I: idx, A: math.Round(t0 + v.A), B: math.Round(t0 + v.B)}, ok
				if hold != nil {
					out[i].H = hold(v)
				}
			}
			return out, on
		}
		inWindow := func(segs [][]ttVisit) [][]ttVisit {
			var keep [][]ttVisit
			for _, s := range segs {
				if s[len(s)-1].B >= from && s[0].A <= to {
					keep = append(keep, s)
				}
			}
			return keep
		}

		// Umläufe aller Spieler (aktive) – der angezeigte auch, wenn er pausiert
		all, err := store.ListSchedules(ctx, pool, 0)
		if err != nil {
			serverError(w, err)
			return
		}
		if !sched.Active {
			all = append(all, sched)
		}
		schedOfVehicle := map[int]*store.Schedule{}
		for _, s := range all {
			for _, v := range s.Vehicles {
				schedOfVehicle[v.VehicleID] = s
			}
		}

		var trains []ttTrain
		// Belegungen für die Konfliktanzeige: je Ressource, mit Zug (Index in trains, -1 = nicht gezeigt)
		type occOf struct {
			train int
			group int // derselbe Zug (laufende Fahrt und die Vorschau seiner nächsten Zugläufe)
			label string
			o     game.Occupation
		}
		occs := map[game.Resource][]occOf{}
		addOcc := func(train, group int, label string, os []game.Occupation) {
			for _, o := range os {
				if o.To >= from-3600 && o.From <= to {
					occs[o.Res] = append(occs[o.Res], occOf{train: train, group: group, label: label, o: o})
				}
			}
		}
		// Laufende Fahrten (nicht in der Planungsansicht)
		runs, err := store.ListActiveRuns(ctx, pool)
		if err != nil {
			serverError(w, err)
			return
		}
		if planMode {
			runs = nil
		}
		// „Derselbe Zug“ für die Konflikte: alle Zugläufe einer Taktfahrt (laufend, reserviert, Vorschau)
		slotGroup := func(sched int, slot int64) int {
			return -1 - sched*1_000_000 - int(((slot%1_000_000)+1_000_000)%1_000_000)
		}
		slotOfVehicle := map[int]*int64{}
		for _, s := range all {
			for _, v := range s.Vehicles {
				slotOfVehicle[v.VehicleID] = v.Slot
			}
		}
		openRes, err := store.ListReservations(ctx, pool, 0, true)
		if err != nil {
			serverError(w, err)
			return
		}
		if planMode {
			openRes = nil
		}
		reserved := map[resKey]bool{}
		for _, r := range openRes {
			reserved[resKey{r.ScheduleID, r.Slot, r.RouteIdx}] = true
		}
		// Wartungsfenster: eigene Basen (nur mit Automatischer Wartung)
		basePlaces := map[string]bool{}
		if prog, err := store.LoadProgress(ctx, pool, p.ID); err == nil && prog.Has(game.UnlockAutoRepair) {
			if bases, err := store.ListBases(ctx, pool, p.ID); err == nil {
				for _, b := range bases {
					basePlaces[placeOf(g, b.Stop)+"|"+b.Mode] = true
				}
			}
		}
		// holdFor: Anfasser an den Halten eines eigenen Umlaufs (Zuglauf idx mit n Halten)
		holdFor := func(sc *store.Schedule, idx, n int) func(stationVisit) *ttHold {
			if sc == nil || sc.PlayerID != p.ID {
				return nil
			}
			return func(v stationVisit) *ttHold {
				if v.K == 0 && idx == 0 { // Start des Umlaufs: Startminute verschieben
					return &ttHold{R: 0, K: 0, S: sc.OffsetMin * 60}
				}
				if v.K == 0 && idx > 0 {
					h := &ttHold{R: idx, K: 0, S: holdSeconds(sc, idx, 0)}
					if plan, err := umlaufPlanFor(ctx, pool, cache, sc); err == nil && idx < len(plan.items) {
						if t := plan.items[idx].train; basePlaces[v.Place+"|"+t.Mode()] {
							h.Base, h.Need = true, maintWindowNeed(plan.items, t)
							h.Wait = int(math.Round(plan.items[idx-1].turn)) + h.S
						}
					}
					return h
				}
				if v.K > 0 && v.K < n-1 && v.Pass {
					return &ttHold{R: idx, K: v.K, S: holdSeconds(sc, idx, v.K)}
				}
				return nil
			}
		}
		type runKey struct{ sched, route int }
		type runAt struct {
			t0 float64
			id int
		}
		running := map[runKey][]runAt{}
		for _, run := range runs {
			if run.NetworkVersion != g.Version {
				continue
			}
			var prof game.Profile
			if json.Unmarshal(run.Profile, &prof) != nil {
				continue
			}
			t0 := game.GameTime(run.DepartedAt)
			sc := schedOfVehicle[run.VehicleID]
			group := run.ID
			if sl := slotOfVehicle[run.VehicleID]; sc != nil && sl != nil {
				group = slotGroup(sc.ID, *sl)
			}
			if sc != nil && run.RouteID != nil {
				running[runKey{sc.ID, *run.RouteID}] = append(running[runKey{sc.ID, *run.RouteID}], runAt{t0, group})
			}
			vs, on := place(routeVisits(g, run.Route, &prof), t0, nil)
			segs := inWindow(axisSegments(vs, on))
			label := run.VehicleName + " · " + run.RouteName
			if run.PlayerID != p.ID {
				label += " (" + run.PlayerName + ")"
			}
			comp := run.Composition
			if len(comp) == 0 {
				comp = game.LegacyComposition(run.VehicleType)
			}
			if tr, err := game.NewTrain(comp, ""); err == nil {
				idx := -1 // nicht im Diagramm, kann aber Vorschaufahrten behindern
				if len(segs) > 0 {
					idx = len(trains)
				}
				addOcc(idx, group, label, game.Occupy(g, run.Route, prof, tr.Length(), t0, tr.Mode() == game.ModeTram, run.ID))
			}
			if len(segs) == 0 {
				continue
			}
			tr := ttTrain{Kind: "run", Mine: run.PlayerID == p.ID, Label: run.VehicleName + " · " + run.RouteName,
				Player: run.PlayerName, Segs: segs}
			if sc != nil {
				tr.Schedule, tr.Own = sc.Name, sc.ID == sched.ID
				if sc.PlayerID == p.ID {
					tr.SID = sc.ID
				}
			}
			trains = append(trains, tr)
		}

		// Taktvorschau
		players := map[int]string{}
		for _, sc := range all {
			if len(sc.Vehicles) == 0 || len(sc.Routes) == 0 || sc.IntervalMin <= 0 {
				continue
			}
			plan, err := umlaufPlanFor(ctx, pool, cache, sc) // gespeicherter Umlaufplan
			if err != nil {
				continue
			}
			chain := plan.items
			touches := false
			for _, it := range chain {
				for _, v := range it.visits {
					_, ok := axisOf[v.Place]
					touches = touches || ok
				}
			}
			if !touches {
				continue
			}
			if _, ok := players[sc.PlayerID]; !ok {
				if pl, err := store.GetPlayer(ctx, pool, sc.PlayerID); err == nil {
					players[sc.PlayerID] = pl.Name
				}
			}
			ownSched := sc.ID == sched.ID
			interval := float64(sc.IntervalMin) * 60
			cycle := chainEnd(chain) + 1
			first := int64(math.Floor((from - cycle - float64(sc.OffsetMin)*60) / interval))
			lines := previewLines(sc, chain)
			for slot := first; float64(slot)*interval+float64(sc.OffsetMin)*60 <= to; slot++ {
				t := float64(slot)*interval + float64(sc.OffsetMin)*60
				if !game.Operates(sc.HourFrom, sc.HourTo, sc.Days, t) {
					continue
				}
				for _, line := range lines {
					var vs []ttVisit
					var on []bool
					var pocc []game.Occupation
					group := slotGroup(sc.ID, slot) // derselbe Zug wie die laufende bzw. reservierte Fahrt dieses Takts
					prevIncluded := false
					for _, row := range line.rows {
						it := chain[row]
						// Flügelzug: Hat der Teil mit einer früheren Taktfahrt vereinigt, gehört die Zeile zu ihr
						rowSl := slot - int64(it.shift[line.partIdx])
						dep := float64(rowSl)*interval + float64(sc.OffsetMin)*60 + it.off
						skip := (dep < now && !planMode) || dep > to || reserved[resKey{sc.ID, rowSl, it.idx}] || // reserviert: eigene Linie
							!line.draws(row) // gekuppelte Zeile: gezeichnet beim ersten Teil

						for _, rt := range running[runKey{sc.ID, it.rec.ID}] {
							if math.Abs(rt.t0-dep) < interval/2 {
								skip, group = true, rt.id
							}
						}
						if skip {
							prevIncluded = false
							if len(vs) > 0 {
								on = append(on, false) // Lücke
								vs = append(vs, ttVisit{})
							}
							continue
						}
						ivs, ion := place(it.visits, dep, holdFor(sc, it.idx, len(it.route.Halts)))
						pocc = append(pocc, game.Occupy(g, it.route, it.prof, it.length, dep, it.tram, 0)...)
						if prevIncluded && len(ivs) > 0 && len(vs) > 0 && on[len(on)-1] && ion[0] && vs[len(vs)-1].I == ivs[0].I {
							// Übergang im selben Bahnhof: Ankunft und nächste Abfahrt als ein Aufenthalt
							last := &vs[len(vs)-1]
							last.B = ivs[0].B
							last.H = ivs[0].H
							ivs, ion = ivs[1:], ion[1:]
						}
						vs, on = append(vs, ivs...), append(on, ion...)
						prevIncluded = true
					}
					segs := inWindow(axisSegments(vs, on))
					if len(segs) == 0 {
						continue
					}
					name := sc.Name + " " + clockHM(t) + line.suffix
					label := name
					if sc.PlayerID != p.ID {
						label += " (" + players[sc.PlayerID] + ")"
					}
					addOcc(len(trains), group, label+" (Vorschau)", pocc)
					sid, iv := 0, 0
					if sc.PlayerID == p.ID {
						sid, iv = sc.ID, sc.IntervalMin
					}
					trains = append(trains, ttTrain{Kind: "plan", Mine: sc.PlayerID == p.ID, Own: ownSched, SID: sid, Interval: iv,
						Label: name, Player: players[sc.PlayerID], Schedule: sc.Name, Segs: segs, Part: line.part})
				}
			}
		}

		// Reservierte Takttrassen (noch nicht abgefahren)
		schedByID := map[int]*store.Schedule{}
		for _, s := range all {
			schedByID[s.ID] = s
		}
		for _, r := range openRes {
			if r.NetworkVersion != g.Version {
				continue
			}
			var prof game.Profile
			if json.Unmarshal(r.Profile, &prof) != nil || len(prof.Points) == 0 {
				continue
			}
			sc := schedByID[r.ScheduleID]
			vs, on := place(routeVisits(g, r.Route, &prof), r.Dep, holdFor(sc, r.RouteIdx, len(r.Route.Halts)))
			segs := inWindow(axisSegments(vs, on))
			if len(segs) == 0 {
				continue
			}
			mine := r.PlayerID == p.ID
			label := r.RouteName + " " + clockHM(r.Dep)
			if !mine {
				if _, ok := players[r.PlayerID]; !ok {
					if pl, err := store.GetPlayer(ctx, pool, r.PlayerID); err == nil {
						players[r.PlayerID] = pl.Name
					}
				}
				label += " (" + players[r.PlayerID] + ")"
			}
			addOcc(len(trains), slotGroup(r.ScheduleID, r.Slot), label+" (reserviert)", reservationOcc(g, r))
			tr := ttTrain{Kind: "res", Mine: mine, Own: r.ScheduleID == sched.ID, Label: label, Segs: segs}
			if sc != nil && sc.Fluegel() && r.RouteIdx < len(sc.Parts) { // Flügelzug: welche Teile fahren
				var l []string
				for _, k := range sc.RowParts(r.RouteIdx) {
					l = append(l, string(rune('A'+k)))
				}
				tr.Part = strings.Join(l, "+")
				tr.Label += " · " + tr.Part
			}
			if sc != nil {
				tr.Schedule = sc.Name
				if mine {
					tr.SID, tr.Interval = sc.ID, sc.IntervalMin
				}
			}
			trains = append(trains, tr)
		}

		// Konflikte: Vorschaufahrten, die sich mit einer anderen Fahrt um Block oder Weiche streiten
		// (so, wie die Trassenbuchung es sähe – einer von beiden müsste warten).
		type pairKey struct{ a, b int }
		found := map[pairKey]*ttConflict{}
		mark := func(a occOf, b occOf) {
			if a.train < 0 || trains[a.train].Kind != "plan" {
				return
			}
			lo, hi := math.Max(a.o.From, b.o.From), math.Min(a.o.To, b.o.To)
			if hi < lo {
				lo, hi = hi, lo // nur der Sicherheitsabstand fehlt
			}
			key := pairKey{a.train, b.train}
			if b.train < 0 {
				key.b = -1 - b.group // nicht gezeigte Fahrt (laufend): je Fahrt
			}
			if c := found[key]; c != nil {
				c.From, c.To = math.Min(c.From, lo), math.Max(c.To, hi)
				return
			}
			found[key] = &ttConflict{From: lo, To: hi, With: b.label}
		}
		for _, list := range occs {
			for i := range list {
				for j := i + 1; j < len(list); j++ {
					a, b := list[i], list[j]
					if a.group == b.group || !game.Conflict(a.o, b.o) {
						continue
					}
					mark(a, b)
					mark(b, a)
				}
			}
		}
		for key, c := range found {
			c.From, c.To = math.Round(c.From-20), math.Round(c.To+20)
			trains[key.a].Conflict = append(trains[key.a].Conflict, *c)
		}

		names := make([]string, len(sched.Routes))
		for i, rid := range sched.Routes {
			for _, rec := range routes {
				if rec.ID == rid {
					names[i] = rec.Name
				}
			}
		}
		// Symmetrieminute (Freischaltung): Achsen, Abweichung je Station, Startminute zum Ausrichten
		var sym map[string]any
		if requireSymmetry(ctx, pool, p.ID) == nil {
			minute, own := symMinuteOf(ctx, pool, sched)
			network, _ := store.PlayerSymMinute(ctx, pool, p.ID)
			sym = map[string]any{"minute": minute, "own": own, "network": network, "deviations": map[int]float64{}}
			if plan, err := umlaufPlanFor(ctx, pool, cache, sched); err == nil && sched.IntervalMin > 0 {
				iv := float64(sched.IntervalMin) * 60
				devs := symmetryDeviations(plan.items, axisOf, float64(sched.OffsetMin)*60, float64(minute)*60, iv)
				out := map[int]float64{}
				for i, d := range devs {
					out[i] = math.Round(d)
				}
				sym["deviations"] = out
				if off, ok := alignOffset(sched.OffsetMin, sched.IntervalMin, devs); ok {
					sym["align_offset"] = off
				}
			}
		}
		// Zeiten des angezeigten Umlaufs an den Stationen der Achse, ab der Taktabfahrt: Damit folgt das
		// Frontend einer Fahrt durch die Abschnitte langer Zugläufe (Zeitfenster je Abschnitt).
		ownTimes := map[int][2]float64{}
		if plan, err := umlaufPlanFor(ctx, pool, cache, sched); err == nil {
			for _, it := range plan.items {
				if it.idx != axisIdx {
					continue
				}
				for _, v := range it.visits {
					if i, ok := axisOf[v.Place]; ok {
						if _, seen := ownTimes[i]; !seen {
							ownTimes[i] = [2]float64{math.Round(it.off + v.A), math.Round(it.off + v.B)}
						}
					}
				}
				break
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"own_times": ownTimes,
			"symmetry":  sym,
			"schedule": map[string]any{"id": sched.ID, "name": sched.Name, "routes": names, "interval_min": sched.IntervalMin,
				"offset_min": sched.OffsetMin},
			"axis": map[string]any{"route": axisIdx, "name": axisRec.Name, "stations": stations, "double": double},
			"now":  now, "from": from, "to": to, "plan": planMode,
			"trains": nonNilSlice(trains),
		})
	}))

	// Startminute des Takts verschieben (Bildfahrplan: Anfasser am Start) – keine Wartezeit, der ganze
	// Takt fährt früher bzw. später. Wie beim Bearbeiten wird nichts nachgeholt.
	mux.HandleFunc("PUT /api/schedules/{id}/offset", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		if err := requireTimetable(r.Context(), pool, p.ID); err != nil {
			writeErr(w, err)
			return
		}
		var req struct {
			OffsetMin int `json:"offset_min"`
		}
		if !decode(w, r, &req) {
			return
		}
		id := pathID(r)
		bookMu.Lock()
		defer bookMu.Unlock()
		s := scheduleByID(r.Context(), pool, p.ID, id, nil)
		if s == nil {
			http.NotFound(w, r)
			return
		}
		s.OffsetMin = ((req.OffsetMin % s.IntervalMin) + s.IntervalMin) % s.IntervalMin
		slot := currentSlot(s, gameNow())
		if _, err := store.SetScheduleOffset(r.Context(), pool, id, p.ID, s.OffsetMin, slot); err != nil {
			serverError(w, err)
			return
		}
		if err := cancelReservations(r.Context(), pool, id); err != nil {
			serverError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]int{"offset_min": s.OffsetMin})
	}))

	// Planmäßige Wartezeit eines Umlaufs setzen (s = 0 entfernt sie).
	mux.HandleFunc("PUT /api/schedules/{id}/holds", withPlayer(pool, func(w http.ResponseWriter, r *http.Request, p *store.Player) {
		var req ttHold
		if !decode(w, r, &req) {
			return
		}
		id := pathID(r)
		ctx := r.Context()
		err := setHold(ctx, pool, cache, p.ID, id, req)
		if err != nil {
			writeErr(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
}

// maxHold: längste planmäßige Wartezeit an einem Halt unterwegs (Spielsekunden); vor einem Zuglauf
// (Aufenthalt am Endbahnhof, etwa als Wartungsfenster) bis maxStartHold.
const (
	maxHold      = 60 * 60
	maxStartHold = 12 * 60 * 60
)

// maintWindowNeed: geschätzte Werkstattzeit (Spielsekunden), wenn der Zug in jedem Umlauf einmal gewartet
// wird – Verschleiß eines ganzen Umlaufs, höchstens bis zur Schwelle des Wartungsfensters.
func maintWindowNeed(items []chainItem, t game.Train) int {
	km := 0.0
	for _, it := range items {
		km += it.prof.Length / 1000
	}
	cond := 1 - math.Max(1-game.MaintPlannedAt, km*t.WearPerKm())
	return int(math.Round(game.RepairDuration(t, math.Max(0, cond), false).Seconds() * game.GameSpeed))
}

func setHold(ctx context.Context, pool *pgxpool.Pool, cache *graphCache, playerID, id int, h ttHold) error {
	if err := requireTimetable(ctx, pool, playerID); err != nil {
		return err
	}
	bookMu.Lock() // nicht mitten in einer Taktabfahrt ändern
	defer bookMu.Unlock()
	g, routes, err := loadRoutes(ctx, pool, cache, playerID)
	if err != nil {
		return err
	}
	list, err := store.ListSchedules(ctx, pool, playerID)
	if err != nil {
		return err
	}
	var s *store.Schedule
	for _, x := range list {
		if x.ID == id {
			s = x
		}
	}
	if s == nil {
		return msg.New("err.scheduleNotFound")
	}
	if h.R < 0 || h.R >= len(s.Routes) {
		return msg.New("err.routeNotInSchedule")
	}
	byID := byRouteID(routes)
	rec := byID[s.Routes[h.R]]
	if rec == nil {
		return msg.New("err.routeNotFound")
	}
	n := len(rec.Route.Halts)
	if h.K < 0 || h.K >= n-1 || (h.K == 0 && h.R == 0) {
		return msg.New("err.holdAtStart")
	}
	if h.K > 0 && !canPass(g, g.ZoneOf(g.NodeAt(rec.Route, rec.Route.Halts[h.K]))) {
		return msg.New("err.holdNoPassing")
	}
	h.S = int(math.Round(float64(h.S)/60)) * 60
	limit := maxHold
	if h.K == 0 {
		limit = maxStartHold
	}
	if h.S < 0 || h.S > limit {
		return msg.New("err.holdRange", "max", limit/60)
	}
	holds := slices.DeleteFunc(slices.Clone(s.Holds), func(x store.ScheduleHold) bool {
		return x.R >= len(s.Routes) || x.Route != s.Routes[x.R] || (x.R == h.R && x.K == h.K)
	})
	if h.S > 0 {
		holds = append(holds, store.ScheduleHold{R: h.R, Route: s.Routes[h.R], K: h.K, S: h.S})
	}
	s.Holds = holds
	// Reichen die Züge noch für den Takt?
	var trains []game.Train
	for _, sv := range s.Vehicles {
		if v, err := store.GetVehicle(ctx, pool, sv.VehicleID); err == nil {
			if t, err := trainOf(v); err == nil {
				trains = append(trains, t)
			}
		}
	}
	if len(trains) > 0 {
		cycle, err := cycleMinutes(g, routes, s.Routes, trains, s)
		if err != nil {
			return err
		}
		if need := neededVehicles(cycle, s.IntervalMin); len(trains) < need {
			return msg.New("err.holdTooFewTrains", "cycle", msg.Min(math.Round(cycle)), "interval", msg.Min(s.IntervalMin),
				"need", need, "n", len(trains))
		}
	}
	found, err := store.SetScheduleHolds(ctx, pool, id, playerID, holds)
	if err == nil && !found {
		return msg.New("err.scheduleNotFound")
	}
	if err != nil {
		return err
	}
	if err := cancelReservations(ctx, pool, id); err != nil { // neu reservieren mit der neuen Wartezeit
		return err
	}
	warmPlan(ctx, pool, cache, playerID, id)
	return nil
}

func byRouteID(routes []*store.RouteRecord) map[int]*store.RouteRecord {
	m := make(map[int]*store.RouteRecord, len(routes))
	for _, r := range routes {
		m[r.ID] = r
	}
	return m
}

// canPass: Können sich in diesem Bahnhofsbereich zwei Züge begegnen bzw. überholen? Ja, wenn er
// mindestens zwei Haltepositionen hat (zwei Bahnsteiggleise) – oder zwei Weichen, also ein Gleis
// neben dem durchgehenden (Überholgleis ohne Bahnsteig; dort mit einem Betriebshalt).
var (
	passMu      sync.Mutex
	passVersion string // Importstand des Caches – bei neuem Netz geleert (sonst wüchse er mit jedem Import)
	passCache   = map[int]bool{}
)

func canPass(g *network.Graph, z *network.Zone) bool {
	if z == nil {
		return false
	}
	passMu.Lock()
	defer passMu.Unlock()
	if passVersion != g.Version {
		passVersion, passCache = g.Version, map[int]bool{}
	}
	if v, ok := passCache[z.ID]; ok {
		return v
	}
	n, switches := 0, 0
	for node := range z.Nodes {
		if g.StopAt(node) != nil {
			n++
		}
		if nd := g.Nodes[node]; nd != nil && (nd.Kind == "switch" || nd.Kind == "slip") {
			switches++
		}
	}
	ok := n >= 2 || switches >= 2
	passCache[z.ID] = ok
	return ok
}

// doubleTrack: Ist der Abschnitt der Achse zwischen den Bahnhofsbereichen za (Position from) und zb
// (Position to) zweigleisig? Ja, wenn man von zb nach za zurückkommt, ohne einen Block des Zuglaufs
// zwischen den beiden zu benutzen, und der Weg nicht viel länger ist – dann hat die Gegenrichtung
// eigene Blöcke, und die Trassenbuchung lässt Begegnungen zu.
func doubleTrack(g *network.Graph, r network.Route, from, to int, za, zb *network.Zone) bool {
	blocks := map[int]bool{}
	gap := 0.0
	for p := from; p < to && p < len(r.Steps); p++ {
		s := r.Steps[p]
		if za.Paths[s.Path] || zb.Paths[s.Path] {
			continue
		}
		blocks[g.BlockOf(s.Path).Block] = true
		gap += g.Paths[s.Path].Length
	}
	if gap < 1 {
		return false
	}
	limit := gap*1.5 + 1000
	type item struct {
		s network.Step
		d float64
	}
	best := map[network.Step]float64{}
	var queue []item
	push := func(s network.Step, d float64) {
		p := g.Paths[s.Path]
		if p == nil || (!za.Paths[s.Path] && !zb.Paths[s.Path] && blocks[g.BlockOf(s.Path).Block]) {
			return
		}
		d += p.Length
		if d > limit {
			return
		}
		if old, ok := best[s]; ok && old <= d {
			return
		}
		best[s] = d
		queue = append(queue, item{s, d})
	}
	for node := range zb.Nodes {
		for _, s := range g.Departures(node) {
			if !zb.Paths[s.Path] {
				push(s, 0)
			}
		}
	}
	for len(queue) > 0 {
		it := queue[0]
		queue = queue[1:]
		if za.Nodes[g.Exit(it.s)] && !za.Paths[it.s.Path] {
			return true
		}
		for _, n := range g.Continuations(it.s) {
			push(n, it.d)
		}
	}
	return false
}

// requireTimetable: Der Bildfahrplan (und das Ziehen von Wartezeiten und Startminute) ist eine
// Freischaltung.
func requireTimetable(ctx context.Context, db store.Querier, playerID int) error {
	prog, err := store.LoadProgress(ctx, db, playerID)
	if err != nil {
		return err
	}
	if !prog.Has(game.UnlockTimetable) {
		u, _ := game.UnlockByID(game.UnlockTimetable)
		return msg.New("err.needUnlockPrice", "unlock", unlockName(u.ID), "price", msg.Eur(u.Price))
	}
	return nil
}

// euros: ganze Euro mit Tausenderpunkten („20.000“).
func euros(c game.Cents) string {
	s := strconv.FormatInt(c/100, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	return s
}
