package release

import (
	"fmt"
	"regexp"
	"testing"
	"time"
)

var versionRe = regexp.MustCompile(`^(\d{4})\.(\d{2})\.(\d+)$`)

// Versionen: Format JJJJ.MM.N, passend zum Datum, eindeutig und absteigend; jeder Eintrag hat Punkte.
func TestNotes(t *testing.T) {
	if len(Notes) == 0 {
		t.Fatal("keine Einträge")
	}
	seen := map[string]bool{}
	var prev string
	for i, n := range Notes {
		m := versionRe.FindStringSubmatch(n.Version)
		if m == nil {
			t.Errorf("%q: Version nicht im Format JJJJ.MM.N", n.Version)
			continue
		}
		d, err := time.Parse("2006-01-02", n.Date)
		if err != nil {
			t.Errorf("%s: Datum %q: %v", n.Version, n.Date, err)
		} else if m[1]+"."+m[2] != d.Format("2006.01") {
			t.Errorf("%s: passt nicht zum Datum %s", n.Version, n.Date)
		}
		if seen[n.Version] {
			t.Errorf("%s doppelt", n.Version)
		}
		seen[n.Version] = true
		if i > 0 && key(n.Version) >= key(prev) {
			t.Errorf("%s steht vor %s – neueste zuerst", prev, n.Version)
		}
		prev = n.Version
		if n.Title == "" || len(n.Items) == 0 {
			t.Errorf("%s: Titel oder Punkte fehlen", n.Version)
		}
		if n.TitleEn == "" {
			t.Errorf("%s: englischer Titel fehlt", n.Version)
		}
		for _, it := range n.Items {
			if it.En == "" {
				t.Errorf("%s: englischer Text fehlt bei %.40q", n.Version, it.Text)
			}
			if it.Kind != New && it.Kind != Changed && it.Kind != Fixed {
				t.Errorf("%s: unbekannte Art %q", n.Version, it.Kind)
			}
		}
	}
}

func key(v string) string {
	m := versionRe.FindStringSubmatch(v)
	var n int
	fmt.Sscan(m[3], &n)
	return fmt.Sprintf("%s.%s.%04d", m[1], m[2], n)
}

func TestSince(t *testing.T) {
	if got := len(Since("")); got != len(Notes) {
		t.Errorf("leer: %d Einträge, erwartet alle (%d)", got, len(Notes))
	}
	if got := len(Since(Current())); got != 0 {
		t.Errorf("aktuelle Version: %d Einträge, erwartet keine", got)
	}
}
