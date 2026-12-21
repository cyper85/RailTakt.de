package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"trainsimulator/internal/store"
)

// sseEvent liest das nächste Ereignis (Kommentare und retry überspringen).
func sseEvent(t *testing.T, sc *bufio.Scanner) (string, string) {
	t.Helper()
	var name, data string
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			name = line[7:]
		case strings.HasPrefix(line, "data: "):
			data = line[6:]
		case line == "" && name != "":
			return name, data
		}
	}
	t.Fatalf("Strom zu Ende: %v", sc.Err())
	return "", ""
}

type runsEvent struct {
	Reset bool        `json:"reset"`
	Set   []runStatus `json:"set"`
	Del   []int       `json:"del"`
}

func TestEventHubSendsChanges(t *testing.T) {
	var mu sync.Mutex
	status := []runStatus{{RunStatus: store.RunStatus{ID: 1, Revenue: 10}}, {RunStatus: store.RunStatus{ID: 2}}}
	h := &eventHub{
		runs: func(context.Context) ([]runStatus, error) {
			mu.Lock()
			defer mu.Unlock()
			return append([]runStatus(nil), status...), nil
		},
		waiting: func(context.Context) ([]waitingStation, error) {
			return []waitingStation{{ID: 7, Name: "A", N: 3}}, nil
		},
		clients: map[*sseClient]struct{}{},
		wake:    make(chan struct{}, 1),
		money:   map[int]int64{},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/events", h.serve)
	srv := httptest.NewUnstartedServer(gzipMiddleware(mux))
	srv.Config.ReadTimeout = 100 * time.Millisecond // die offene Verbindung muss das überleben
	srv.Start()
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go h.run(ctx)

	res, err := http.Get(srv.URL + "/api/events") // fordert gzip an und entpackt selbst
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if ct := res.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("Content-Type %q", ct)
	}
	sc := bufio.NewScanner(res.Body)

	name, data := sseEvent(t, sc)
	var ev runsEvent
	if name != "runs" || json.Unmarshal([]byte(data), &ev) != nil || !ev.Reset || len(ev.Set) != 2 {
		t.Fatalf("erst vollständiger Stand erwartet, kam %s %s", name, data)
	}
	if name, _ := sseEvent(t, sc); name != "waiting" {
		t.Fatalf("Wartende erwartet, kam %s", name)
	}

	time.Sleep(300 * time.Millisecond) // länger als ReadTimeout
	mu.Lock()
	status = []runStatus{{RunStatus: store.RunStatus{ID: 2, OnBoard: 5}}, {RunStatus: store.RunStatus{ID: 3}}}
	mu.Unlock()
	if err := h.publish(ctx); err != nil {
		t.Fatal(err)
	}
	name, data = sseEvent(t, sc)
	ev = runsEvent{}
	if name != "runs" || json.Unmarshal([]byte(data), &ev) != nil || ev.Reset {
		t.Fatalf("Änderung erwartet, kam %s %s", name, data)
	}
	ids := []int{}
	for _, s := range ev.Set {
		ids = append(ids, s.ID)
	}
	sort.Ints(ids)
	if len(ids) != 2 || ids[0] != 2 || ids[1] != 3 || len(ev.Del) != 1 || ev.Del[0] != 1 {
		t.Fatalf("set %v del %v, erwartet set [2 3] del [1]", ids, ev.Del)
	}

	// Unveränderter Stand: kein Ereignis; beim Beenden schließt der Strom.
	if err := h.publish(ctx); err != nil {
		t.Fatal(err)
	}
	h.close()
	for sc.Scan() {
		if strings.HasPrefix(sc.Text(), "event: runs") {
			t.Fatal("unveränderter Stand wurde erneut geschickt")
		}
	}
}

// Zuschauer: höchstens eventMaxGuests Verbindungen, Spieler zählen nicht mit.
func TestEventHubGuestLimit(t *testing.T) {
	h := &eventHub{clients: map[*sseClient]struct{}{}, wake: make(chan struct{}, 1)}
	for i := 0; i < eventMaxGuests; i++ {
		if _, ok := h.add(0); !ok {
			t.Fatalf("Zuschauer %d abgewiesen", i+1)
		}
	}
	if _, ok := h.add(0); ok {
		t.Error("Zuschauer über der Grenze angenommen")
	}
	if _, ok := h.add(7); !ok {
		t.Error("Spieler wegen der Zuschauergrenze abgewiesen")
	}
}

// Einnahmen: nicht im öffentlichen Stand, nur als revenue-Ereignis an den Besitzer – und nur Änderungen.
func TestEventHubRevenueToOwner(t *testing.T) {
	status := []runStatus{{RunStatus: store.RunStatus{ID: 1, PlayerID: 7, Revenue: 300}}, {RunStatus: store.RunStatus{ID: 2, PlayerID: 8, Revenue: 900}}}
	h := &eventHub{
		runs:    func(context.Context) ([]runStatus, error) { return append([]runStatus(nil), status...), nil },
		waiting: func(context.Context) ([]waitingStation, error) { return nil, nil },
		clients: map[*sseClient]struct{}{},
		wake:    make(chan struct{}, 1),
		money:   map[int]int64{},
	}
	h.changes = func(context.Context, []int) (map[int]bool, map[int]bool, error) { return nil, nil, nil }
	owner, _ := h.add(7)
	guest, _ := h.add(0)
	if err := h.publish(context.Background()); err != nil {
		t.Fatal(err)
	}
	drain := func(c *sseClient) string {
		var all string
		for {
			select {
			case b := <-c.ch:
				all += string(b)
			default:
				return all
			}
		}
	}
	got, seen := drain(owner), drain(guest)
	if strings.Contains(seen, "revenue") || strings.Contains(got, "900") {
		t.Errorf("fremde Einnahmen verschickt: Zuschauer %q, Spieler %q", seen, got)
	}
	if !strings.Contains(got, "event: revenue\ndata: {\"1\":300}") {
		t.Errorf("eigene Einnahmen fehlen: %q", got)
	}
	if err := h.publish(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := drain(owner); strings.Contains(got, "revenue") {
		t.Errorf("unveränderte Einnahmen erneut geschickt: %q", got)
	}
}
