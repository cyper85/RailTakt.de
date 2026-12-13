package main

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// queryStats zählt Datenbankabfragen eines Abschnitts (z. B. eines Betriebstakts): Anzahl und Zeit je
// Abfrage. Nur Abfragen mit einem Kontext aus withQueryStats werden gezählt – alles andere kostet nichts.
type queryStats struct {
	mu    sync.Mutex
	total time.Duration
	n     int
	by    map[string]*queryStat
}

type queryStat struct {
	n int
	d time.Duration
}

type queryStatsKey struct{}
type queryStartKey struct{}

type queryStart struct {
	at  time.Time
	sql string
}

func withQueryStats(ctx context.Context) (context.Context, *queryStats) {
	qs := &queryStats{by: map[string]*queryStat{}}
	return context.WithValue(ctx, queryStatsKey{}, qs), qs
}

// queryTracer: pgx-Tracer für queryStats (in main am Pool eingetragen).
type queryTracer struct{}

func (queryTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	if ctx.Value(queryStatsKey{}) == nil {
		return ctx
	}
	return context.WithValue(ctx, queryStartKey{}, queryStart{time.Now(), data.SQL})
}

func (queryTracer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryEndData) {
	qs, _ := ctx.Value(queryStatsKey{}).(*queryStats)
	st, ok := ctx.Value(queryStartKey{}).(queryStart)
	if qs == nil || !ok {
		return
	}
	d := time.Since(st.at)
	key := strings.Join(strings.Fields(st.sql), " ")
	if len(key) > 80 {
		key = key[:80]
	}
	qs.mu.Lock()
	qs.total += d
	qs.n++
	s := qs.by[key]
	if s == nil {
		s = &queryStat{}
		qs.by[key] = s
	}
	s.n++
	s.d += d
	qs.mu.Unlock()
}

// summary: Gesamtzeit und die teuersten Abfragen (top), für das Log.
func (qs *queryStats) summary(top int) string {
	qs.mu.Lock()
	defer qs.mu.Unlock()
	keys := make([]string, 0, len(qs.by))
	for k := range qs.by {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return qs.by[keys[i]].d > qs.by[keys[j]].d })
	var b strings.Builder
	fmt.Fprintf(&b, "%d Abfragen %v", qs.n, qs.total.Round(time.Millisecond))
	for i, k := range keys {
		if i >= top {
			break
		}
		s := qs.by[k]
		fmt.Fprintf(&b, "\n    %4d× %8v  %s", s.n, s.d.Round(time.Millisecond), k)
	}
	return b.String()
}
