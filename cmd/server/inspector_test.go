package main

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Die Kachelabfrage des Netz-Inspektors läuft auf jeder Zoomstufe ohne Fehler (Spalten der Ebenen
// passen zu den Abfragen in layers). Braucht die Datenbank mit importiertem Netz (DATABASE_URL).
func TestInspectorTileSQL(t *testing.T) {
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
	var hasNet bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('net.path') IS NOT NULL`).Scan(&hasNet); err != nil || !hasNet {
		t.Skip("kein importiertes Netz")
	}
	// Kachel um einen Punkt des Netzes, auf allen Zoomstufen, ab denen Ebenen dazukommen
	var lon, lat float64
	if err := pool.QueryRow(ctx, `SELECT ST_X(geom), ST_Y(geom) FROM net.node ORDER BY id LIMIT 1`).Scan(&lon, &lat); err != nil {
		t.Skip("Netz leer")
	}
	query := inspectorTileSQL()
	for _, z := range []int{5, 8, 10, 12, 13, 14} {
		var x, y int
		if err := pool.QueryRow(ctx, `
			SELECT floor(($1::float8 + 180) / 360 * 2 ^ $3::int)::int,
			       floor((1 - ln(tan(radians($2::float8)) + 1 / cos(radians($2::float8))) / pi()) / 2 * 2 ^ $3::int)::int`,
			lon, lat, z).Scan(&x, &y); err != nil {
			t.Fatal(err)
		}
		var tile []byte
		if err := pool.QueryRow(ctx, query, z, x, y).Scan(&tile); err != nil {
			t.Fatalf("Zoom %d: %v", z, err)
		}
		if len(tile) == 0 {
			t.Errorf("Zoom %d (%d/%d): leere Kachel", z, x, y)
		}
	}
}
