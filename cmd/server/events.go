// Push-Kanal zum Browser: Server-Sent Events unter GET /api/events.
//
// Eine eigene Schleife (unabhängig vom Betriebstakt, der unter Last länger dauern kann) ermittelt alle
// eventInterval den Stand – einmal für alle Verbindungen statt einer Abfrage je Browser – und schickt
// nur Änderungen:
//
//	runs     {reset?, set: [Stand je Fahrt], del: [Fahrt-Nummern]} – an alle; reset: vollständiger Stand
//	         (ohne Einnahmen – die sieht nur der Besitzer)
//	waiting  {reset?, set: [Wartende je Station], del: [Stations-IDs]} – an alle, ebenso nur Änderungen
//	revenue  {Fahrt-Nummer: Einnahmen in Cent} – an den Spieler: geänderte Einnahmen seiner Fahrten
//	me       {} – an den Spieler: Kontostand geändert, /api/me neu laden
//	news     {} – an den Spieler (globale Nachrichten an alle Angemeldeten): /api/news neu laden
//
// Spieler-Ereignisse tragen keine Daten, nur den Hinweis zum Nachladen; was der Spieler sehen darf,
// prüfen weiter die gewohnten Endpunkte mit der Sitzung. Ohne Verbindung fragt der Browser wie früher
// selbst ab (frontend/src/events.ts). Zuschauer (nicht angemeldet) bekommen höchstens eventMaxGuests
// Verbindungen; wer darüber liegt, fragt selten selbst ab.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	eventInterval   = 2 * time.Second
	eventPing       = 15 * time.Second // Lebenszeichen, unter nginx proxy_read_timeout (30 s)
	eventMaxClients = 2000
	eventMaxGuests  = 50 // Zuschauer je Welt
	eventQueue      = 32 // Ereignisse je Verbindung im Puffer; wer nicht nachkommt, wird getrennt
	waitingEvery    = 2  // Wartende jeden 2. Durchgang (wie früher alle 4 s)
)

type sseClient struct {
	player int // 0: nicht angemeldet
	ch     chan []byte
}

type eventHub struct {
	pool    *pgxpool.Pool
	runs    func(ctx context.Context) ([]runStatus, error)
	waiting func(ctx context.Context) ([]waitingStation, error)
	changes func(ctx context.Context, players []int) (money, news map[int]bool, err error) // nil: playerChanges

	mu      sync.Mutex
	clients map[*sseClient]struct{}
	closed  bool
	wake    chan struct{} // erste Verbindung: Schleife sofort laufen lassen

	// Zustand der Schleife (unter mu, weil neue Verbindungen den letzten Stand bekommen)
	runState     diffState[int] // je Fahrt
	waitingState diffState[int] // je Station
	money        map[int]int64
	revenue      map[int]map[int]int64 // je Spieler mit Verbindung: zuletzt geschickte Einnahmen je Fahrt
	newsID       int
	round        int
}

func newEventHub(pool *pgxpool.Pool, cache *graphCache, econ *economy) *eventHub {
	return &eventHub{
		pool:    pool,
		runs:    func(ctx context.Context) ([]runStatus, error) { return runStatusList(ctx, pool) },
		waiting: func(ctx context.Context) ([]waitingStation, error) { return waitingList(ctx, cache, econ) },
		clients: map[*sseClient]struct{}{},
		wake:    make(chan struct{}, 1),
		money:   map[int]int64{},
		revenue: map[int]map[int]int64{},
	}
}

// frame: ein SSE-Ereignis.
func frame(event string, data []byte) []byte {
	return fmt.Appendf(nil, "event: %s\ndata: %s\n\n", event, data)
}

func (h *eventHub) add(player int) (*sseClient, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || len(h.clients) >= eventMaxClients || player == 0 && h.guests() >= eventMaxGuests {
		return nil, false
	}
	c := &sseClient{player: player, ch: make(chan []byte, eventQueue)}
	h.clients[c] = struct{}{}
	// Letzten Stand mitgeben; ohne Stand kommt er mit dem nächsten Durchgang (reset an alle).
	if h.runState.last != nil {
		c.ch <- frame("runs", h.runState.full())
	}
	if h.waitingState.last != nil {
		c.ch <- frame("waiting", h.waitingState.full())
	}
	if rev := h.revenue[player]; player != 0 && len(rev) > 0 {
		c.ch <- revenueFrame(rev)
	}
	select {
	case h.wake <- struct{}{}:
	default:
	}
	return c, true
}

// guests: Verbindungen ohne Anmeldung. Nur unter mu aufrufen.
func (h *eventHub) guests() int {
	n := 0
	for c := range h.clients {
		if c.player == 0 {
			n++
		}
	}
	return n
}

func revenueFrame(rev map[int]int64) []byte {
	b, _ := json.Marshal(rev)
	return frame("revenue", b)
}

func (h *eventHub) remove(c *sseClient) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.clients[c]; ok {
		delete(h.clients, c)
		close(c.ch)
	}
}

// close trennt alle Verbindungen (beim Beenden des Servers, srv.RegisterOnShutdown).
func (h *eventHub) close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for c := range h.clients {
		delete(h.clients, c)
		close(c.ch)
	}
}

// send: an eine Verbindung, ohne zu warten. Volle Puffer trennen die Verbindung; der Browser verbindet
// sich neu und bekommt den vollständigen Stand. Nur unter mu aufrufen.
func (h *eventHub) send(c *sseClient, b []byte) {
	select {
	case c.ch <- b:
	default:
		delete(h.clients, c)
		close(c.ch)
	}
}

func (h *eventHub) run(ctx context.Context) {
	tick := time.NewTicker(eventInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-h.wake:
		}
		if err := h.publish(ctx); err != nil && ctx.Err() == nil {
			log.Printf("Push-Kanal: %v", err)
		}
	}
}

// players: angemeldete Spieler mit offener Verbindung.
func (h *eventHub) players() (ids []int, open bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	seen := map[int]bool{}
	for c := range h.clients {
		if c.player != 0 && !seen[c.player] {
			seen[c.player] = true
			ids = append(ids, c.player)
		}
	}
	return ids, len(h.clients) > 0
}

// publish: einen Durchgang ermitteln und verschicken. Ohne Verbindungen wird nichts abgefragt und der
// Stand verworfen – die nächste Verbindung bekommt dann einen frischen.
func (h *eventHub) publish(ctx context.Context) error {
	players, open := h.players()
	if !open {
		h.mu.Lock()
		h.runState.last, h.waitingState.last, h.money, h.revenue = nil, nil, map[int]int64{}, map[int]map[int]int64{}
		h.mu.Unlock()
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, eventInterval*5)
	defer cancel()

	runs, err := h.runs(ctx)
	if err != nil {
		return fmt.Errorf("Fahrten: %w", err)
	}
	revenue := map[int]map[int]int64{} // je Spieler, vor dem Entfernen aus dem öffentlichen Stand
	for _, p := range players {
		revenue[p] = map[int]int64{}
	}
	for _, r := range runs {
		if own := revenue[r.PlayerID]; own != nil {
			own[r.ID] = r.Revenue
		}
	}
	now, err := keyed(ownStatus(runs, 0), func(r runStatus) int { return r.ID })
	if err != nil {
		return err
	}
	var waiting map[int][]byte
	if h.round%waitingEvery == 0 {
		list, err := h.waiting(ctx)
		if err != nil {
			return fmt.Errorf("Wartende: %w", err)
		}
		if waiting, err = keyed(list, func(w waitingStation) int { return w.ID }); err != nil {
			return err
		}
	}
	h.round++
	changes := h.changes
	if changes == nil {
		changes = h.playerChanges
	}
	money, news, err := changes(ctx, players)
	if err != nil {
		return err
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	var all [][]byte
	if ev := h.runState.diff(now); ev != nil {
		all = append(all, frame("runs", ev))
	}
	if waiting != nil {
		if ev := h.waitingState.diff(waiting); ev != nil {
			all = append(all, frame("waiting", ev))
		}
	}
	revFrames := map[int][]byte{} // nur geänderte Einnahmen
	for p, cur := range revenue {
		changed := map[int]int64{}
		for id, v := range cur {
			if old, ok := h.revenue[p][id]; !ok || old != v {
				changed[id] = v
			}
		}
		if len(changed) > 0 {
			revFrames[p] = revenueFrame(changed)
		}
	}
	h.revenue = revenue // nicht mehr verbundene Spieler und beendete Fahrten fallen heraus
	meFrame, newsFrame := frame("me", []byte("{}")), frame("news", []byte("{}"))
	for c := range h.clients {
		for _, b := range all {
			h.send(c, b)
		}
		if c.player == 0 {
			continue
		}
		if b := revFrames[c.player]; b != nil {
			h.send(c, b)
		}
		if money[c.player] {
			h.send(c, meFrame)
		}
		if news[c.player] || news[0] {
			h.send(c, newsFrame)
		}
	}
	return nil
}

// diffState: letzter verschickter Stand einer Liste, je Eintrag als JSON. Ereignisse tragen nur die
// geänderten Einträge (set) und die weggefallenen Schlüssel (del); reset: vollständiger Stand.
type diffState[K comparable] struct {
	last map[K][]byte // nil: noch kein Stand – der nächste Abgleich schickt reset
}

func (d *diffState[K]) full() []byte {
	var buf bytes.Buffer
	buf.WriteString(`{"reset":true,"set":[`)
	first := true
	for _, b := range d.last {
		if !first {
			buf.WriteByte(',')
		}
		first = false
		buf.Write(b)
	}
	buf.WriteString(`]}`)
	return buf.Bytes()
}

// diff: Ereignis gegenüber dem letzten Stand (nil: nichts geändert); now wird der neue Stand.
func (d *diffState[K]) diff(now map[K][]byte) []byte {
	if d.last == nil {
		d.last = now
		return d.full()
	}
	var set [][]byte
	del := []K{}
	for k, b := range now {
		if !bytes.Equal(d.last[k], b) {
			set = append(set, b)
		}
	}
	for k := range d.last {
		if _, ok := now[k]; !ok {
			del = append(del, k)
		}
	}
	d.last = now
	if len(set) == 0 && len(del) == 0 {
		return nil
	}
	var buf bytes.Buffer
	buf.WriteString(`{"set":[`)
	buf.Write(bytes.Join(set, []byte(",")))
	buf.WriteString(`],"del":`)
	dj, _ := json.Marshal(del)
	buf.Write(dj)
	buf.WriteByte('}')
	return buf.Bytes()
}

// keyed: Liste als Einträge je Schlüssel (JSON) für diffState.
func keyed[T any, K comparable](list []T, key func(T) K) (map[K][]byte, error) {
	out := make(map[K][]byte, len(list))
	for _, v := range list {
		b, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		out[key(v)] = b
	}
	return out, nil
}

// playerChanges: Spieler, deren Kontostand sich seit dem letzten Durchgang geändert hat, und Spieler
// mit neuen Nachrichten (0: globale Nachricht). Beim ersten Blick auf einen Spieler gilt nichts als neu.
func (h *eventHub) playerChanges(ctx context.Context, players []int) (money, news map[int]bool, err error) {
	money, news = map[int]bool{}, map[int]bool{}
	if len(players) == 0 {
		return money, news, nil
	}
	rows, err := h.pool.Query(ctx, `SELECT id, money FROM game.player WHERE id = ANY($1)`, players)
	if err != nil {
		return nil, nil, fmt.Errorf("Kontostand: %w", err)
	}
	cur := map[int]int64{}
	for rows.Next() {
		var id int
		var m int64
		if err := rows.Scan(&id, &m); err != nil {
			rows.Close()
			return nil, nil, err
		}
		cur[id] = m
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	var top int
	if err := h.pool.QueryRow(ctx, `SELECT coalesce(max(id), 0) FROM game.news`).Scan(&top); err != nil {
		return nil, nil, fmt.Errorf("Nachrichten: %w", err)
	}
	var fresh []int
	if h.newsID > 0 && top > h.newsID {
		rows, err := h.pool.Query(ctx, `SELECT DISTINCT coalesce(player_id, 0) FROM game.news WHERE id > $1`, h.newsID)
		if err != nil {
			return nil, nil, fmt.Errorf("Nachrichten: %w", err)
		}
		for rows.Next() {
			var p int
			if err := rows.Scan(&p); err != nil {
				rows.Close()
				return nil, nil, err
			}
			fresh = append(fresh, p)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, nil, err
		}
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	for id, m := range cur {
		if old, ok := h.money[id]; ok && old != m {
			money[id] = true
		}
	}
	h.money = cur // nicht mehr verbundene Spieler fallen heraus
	for _, p := range fresh {
		news[p] = true
	}
	if top > h.newsID {
		h.newsID = top
	}
	return money, news, nil
}

// serve: GET /api/events.
func (h *eventHub) serve(w http.ResponseWriter, r *http.Request) {
	player := 0
	if p, err := currentPlayer(r, h.pool); err == nil {
		player = p.ID
	}
	c, ok := h.add(player)
	if !ok {
		http.Error(w, "zu viele Verbindungen", http.StatusServiceUnavailable)
		return
	}
	defer h.remove(c)
	rc := http.NewResponseController(w)
	// Die Lese-Frist des Servers (ReadTimeout) gilt sonst auch für die offene Verbindung: Nach Ablauf
	// bricht net/http den Kontext ab.
	_ = rc.SetReadDeadline(time.Time{})
	hd := w.Header()
	hd.Set("Content-Type", "text/event-stream")
	hd.Set("Cache-Control", "no-store")
	hd.Set("X-Accel-Buffering", "no") // nginx: nicht puffern
	w.WriteHeader(http.StatusOK)
	write := func(b []byte) bool {
		if _, err := w.Write(b); err != nil {
			return false
		}
		return rc.Flush() == nil
	}
	if !write([]byte("retry: 5000\n\n")) {
		return
	}
	ping := time.NewTicker(eventPing)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case b, ok := <-c.ch:
			if !ok || !write(b) {
				return
			}
		case <-ping.C:
			if !write([]byte(": ping\n\n")) {
				return
			}
		}
	}
}
