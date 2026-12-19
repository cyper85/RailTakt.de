package traffic

import (
	"fmt"
	"testing"
)

// Häufigkeit und Wochentage über zwei Jahre Spielzeit, für viele Orte.
func TestEventCalendar(t *testing.T) {
	const days = 728
	for _, kind := range []string{"messe", "halle", "stadion"} {
		total := 0
		var byWeekday [7]int
		for i := range 20 {
			v := Venue{Key: fmt.Sprintf("way/%d", 1000+i), Kind: kind}
			for d := range days {
				if EventOn(v, d) {
					total++
					byWeekday[d%7]++
				}
				if EventOn(v, d) != EventOn(v, d) {
					t.Fatal("Kalender nicht wiederholbar")
				}
			}
		}
		perWeek := float64(total) / 20 / (days / 7)
		t.Logf("%s: %.2f Tage je Woche, Mo–So %v", kind, perWeek, byWeekday)
		switch kind {
		case "messe":
			if perWeek < 1.5 || perWeek > 2.5 {
				t.Errorf("Messe %.2f Tage/Woche, erwartet etwa 2", perWeek)
			}
		case "halle":
			if perWeek < 1.2 || perWeek > 2 || byWeekday[5] < 4*byWeekday[0] {
				t.Errorf("Halle %.2f Abende/Woche, Mo–So %v", perWeek, byWeekday)
			}
		case "stadion":
			if perWeek < 0.4 || perWeek > 0.6 || byWeekday[0]+byWeekday[1]+byWeekday[2]+byWeekday[3]+byWeekday[4] > 0 {
				t.Errorf("Stadion %.2f Spiele/Woche, Mo–So %v", perWeek, byWeekday)
			}
		}
	}
}

// An einem Messetag fahren vormittags viel mehr Fahrgäste zur Messe, nachmittags zurück.
func TestEventDemand(t *testing.T) {
	st := branchLine()
	st[0].Venues = []Venue{{Key: "way/42", Name: "Messe", Kind: "messe", Visitors: 8000}}
	e := NewEngine()
	e.SetStations(st)
	e.SetRoutes(0, [][]string{keys("dorf1", "stadt"), keys("stadt", "dorf1")})
	pr := e.reach["dorf1"]["stadt"]
	back := e.reach["stadt"]["dorf1"]
	fair, quiet := -1, -1
	for d := range 28 {
		if EventOn(st[0].Venues[0], d) && d%7 < 5 && fair < 0 {
			fair = d
		}
		if !EventOn(st[0].Venues[0], d) && d%7 < 5 && quiet < 0 {
			quiet = d
		}
	}
	if fair < 0 || quiet < 0 {
		t.Fatal("kein Messetag bzw. kein freier Werktag in vier Wochen")
	}
	at := func(day, hour int) float64 { return float64(day*86400 + hour*3600) }
	to, toQuiet := pr.ratePerSecond(at(fair, 9)), pr.ratePerSecond(at(quiet, 9))
	if to < 2*toQuiet {
		t.Errorf("Messetag 9 Uhr: %.4f/s, sonst %.4f/s – erwartet deutlich mehr", to, toQuiet)
	}
	if b, bq := back.ratePerSecond(at(fair, 16)), back.ratePerSecond(at(quiet, 16)); b < 2*bq {
		t.Errorf("Messetag 16 Uhr zurück: %.4f/s, sonst %.4f/s", b, bq)
	}
	if ev := UpcomingEvents(st[0].Venues, at(fair, 7), 7); len(ev) == 0 || ev[0].Day != fair || ev[0].From != 9 {
		t.Errorf("Vorschau %+v", ev)
	}
}

// Kreuzfahrt: Anläufe je Woche wie eingetragen, Bahnanteil CruiseShare, Abreise vor Anreise.
func TestCruiseCalendar(t *testing.T) {
	const days = 728
	total := 0
	for i := range 20 {
		v := Venue{Key: fmt.Sprintf("cruise/%d", i), Kind: "kreuzfahrt", PerWeek: 3}
		for d := range days {
			if EventOn(v, d) {
				total++
			}
		}
	}
	if perWeek := float64(total) / 20 / (days / 7); perWeek < 2.7 || perWeek > 3.3 {
		t.Errorf("%.2f Anläufe/Woche, erwartet 3", perWeek)
	}
	v := Venue{Key: "cruise/1", Name: "Terminal", Kind: "kreuzfahrt", Visitors: 3000, PerWeek: 7}
	ev := UpcomingEvents([]Venue{v}, 0, 1)
	if len(ev) != 1 || ev[0].Visitors != 450 {
		t.Fatalf("Anlauf heute mit 450 Bahnreisenden erwartet: %+v", ev)
	}
	k := eventKinds["kreuzfahrt"]
	first := func(h [24]float64) int {
		for i, x := range h {
			if x > 0 {
				return i
			}
		}
		return -1
	}
	if first(k.depart) >= first(k.arrive) {
		t.Error("die alten Gäste reisen ab, bevor die neuen kommen")
	}
}

// Fernfähre: täglich, Anreise vor der Abfahrt, Weiterfahrt nach der Ankunft, nicht im Kalender.
func TestFerryEvents(t *testing.T) {
	v := Venue{Key: "ferry/1", Name: "Oslo", Kind: "faehre", Visitors: 2000, PerWeek: 7, Departs: []int{14}, Arrives: []int{10}}
	k, ok := kindOf(v)
	if !ok || k.arrive[12] != 1.0/3 || k.arrive[13] != 2.0/3 || k.depart[10] != 2.0/3 || k.depart[11] != 1.0/3 {
		t.Fatalf("Tagesgang: an %v, ab %v", k.arrive, k.depart)
	}
	for d := range 14 {
		if !EventOn(v, d) {
			t.Fatalf("Tag %d ohne Fähre", d)
		}
	}
	if ev := UpcomingEvents([]Venue{v}, 0, 7); len(ev) != 0 {
		t.Errorf("Fähre im Veranstaltungskalender: %+v", ev)
	}
	f := Ferries([]Venue{v})
	if len(f) != 1 || f[0].Passengers != 100 || f[0].Dest != "Oslo" {
		t.Errorf("Anzeige: %+v", f)
	}
	// Nachtfähre: Anreise vor 1 Uhr liegt am Vortag
	k, _ = kindOf(Venue{Kind: "faehre", Departs: []int{1}})
	if k.arrive[23] == 0 || k.arrive[0] == 0 {
		t.Errorf("Anreise vor 1 Uhr: %v", k.arrive)
	}
}
