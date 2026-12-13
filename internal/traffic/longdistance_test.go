package traffic

import (
	"fmt"
	"math"
	"testing"
)

// Fernverkehr: Auf 150 km bringt der Fernanteil ein Vielfaches des Nahverkehrsfaktors, auf
// kurzen Wegen fast nichts.
func TestLongFactor(t *testing.T) {
	if r := longFactor(150) / distanceFactor("rail", 150); r < 30 {
		t.Errorf("150 km: Fernanteil nur %.0f-mal Nahverkehr", r)
	}
	if r := longFactor(10) / distanceFactor("rail", 10); r > 0.05 {
		t.Errorf("10 km: Fernanteil %.2f des Nahverkehrs, erwartet kaum etwas", r)
	}
	if longFactor(LongMaxKm+1) != 0 {
		t.Error("jenseits von LongMaxKm noch Fernverkehr")
	}
}

// hub: Großstadt mit Hauptbahnhof, Straßenbahn am Bahnhofsplatz und mehreren Tramzielen; eine
// zweite Großstadt 150 km entfernt. long: ob beide Hauptbahnhöfe Fernverkehrshalte sind.
func hub(long bool) []Station {
	st := []Station{
		{Key: "hbf", Name: "Hbf", Mode: "rail", Lon: 11.56, Lat: 48.14, Residents: 20000, Jobs: 40000, Leisure: 2000, LongDistance: long},
		{Key: "tram_hbf", Name: "Hbf (Tram)", Mode: "tram", Lon: 11.562, Lat: 48.141, Residents: 3000, Jobs: 5000},
		{Key: "fern", Name: "Fernstadt Hbf", Mode: "rail", Lon: 11.08, Lat: 49.45, Residents: 20000, Jobs: 30000, Leisure: 2000, LongDistance: long},
	}
	for i := range 8 {
		st = append(st, Station{Key: fmt.Sprintf("tram%d", i), Mode: "tram", Lon: 11.57 + 0.008*float64(i), Lat: 48.15,
			Residents: 6000, Jobs: 4000})
	}
	for i := range 30 { // S-Bahn-Umland: Normierung wie in einer Großstadt
		st = append(st, Station{Key: fmt.Sprintf("s%d", i), Mode: "rail", Lon: 11.2 + 0.025*float64(i), Lat: 48.05,
			Residents: 8000, Jobs: 5000})
	}
	return st
}

// Wer mit der Straßenbahn am Hbf ankommt, fährt auch mit dem Fernzug weiter – und der Fernzug hat
// direkte Fahrgäste.
func TestTransferToLongDistance(t *testing.T) {
	share := func(long bool) (transfer, direct float64) {
		e := NewEngine()
		e.SetStations(hub(long))
		tram := []string{"tram3", "tram2", "tram1", "tram_hbf", "tram0"}
		ice := []string{"hbf", "fern"}
		e.SetRoutes(0, [][]string{tram, ice, {"tram_hbf", "tram4", "tram5", "tram6", "tram7"}})
		now := 10 * 3600.0
		direct = e.WaitingAt("hbf", now).Total
		var load []Group
		for i := range 4 {
			r := e.Halt(HaltInput{Now: now + float64(i)*120, Halts: tram, Index: i, Load: load, Capacity: 10000})
			load = r.Load
			if i == 3 {
				for _, d := range e.WaitingAt("hbf", now+360).ByDest {
					if d.Key == "fern" {
						transfer = (d.N - direct) / r.Transferred
					}
				}
			}
		}
		return transfer, direct
	}
	offT, offD := share(false)
	onT, onD := share(true)
	t.Logf("Umsteiger zum Fernzug: %.2f %% (vorher %.3f %%), direkt %.1f (vorher %.2f)", 100*onT, 100*offT, onD, offD)
	// fester Fernanteil (LongTransferShare) plus der kleine Anteil aus der allgemeinen Verteilung
	if onT < LongTransferShare || onT > LongTransferShare+0.1 {
		t.Errorf("%.1f %% der Umsteiger fahren mit dem Fernzug, erwartet etwas über %.0f %% (ohne Fernverkehr %.2f %%)",
			100*onT, 100*LongTransferShare, 100*offT)
	}
	if offT > 0.01 {
		t.Errorf("ohne Fernverkehrshalte %.1f %% Umsteiger zum Fernzug – der feste Anteil darf dann nicht greifen", 100*offT)
	}
	if onD < 20*offD {
		t.Errorf("direkte Fernreisende %.2f, ohne Fernverkehr %.2f – erwartet ein Vielfaches", onD, offD)
	}
}

// Große Knoten (Preisklasse 1–2) bekommen mehr Fernreisende, Nahverkehr bleibt gleich.
func TestHubBoost(t *testing.T) {
	a := &node{Station: &Station{Mode: "rail", LongDistance: true}}
	d := &node{Station: &Station{Mode: "rail", LongDistance: true}}
	plain := longPart(a, d, 150)
	d.Hub = true
	if got := longPart(a, d, 150); math.Abs(got-HubBoost*plain) > 1e-12 {
		t.Errorf("Fernanteil mit Knoten %g, erwartet %g", got, HubBoost*plain)
	}
	if math.Abs(pairFactor(a, d, 150)-longPart(a, d, 150)-distanceFactor("rail", 150)) > 1e-12 {
		t.Error("Nahverkehrsanteil verändert")
	}
	a.Mode, d.Mode = "tram", "tram"
	if longPart(a, d, 150) != 0 {
		t.Error("Fernanteil ausserhalb der Eisenbahn")
	}
}
