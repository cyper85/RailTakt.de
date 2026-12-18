package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"trainsimulator/internal/game"
)

// Jede Meldung, die der Server als Code schickt (msg.New("…")), braucht einen Text im deutschen
// Wörterbuch (frontend/src/i18n/de.ts; das englische prüft der Typcheck gegen de.ts). Zusammengesetzte
// Codes (Präfix + ID) prüft der Test für die bekannten Kataloge.
func TestMessageKeysInDictionary(t *testing.T) {
	dict, err := os.ReadFile("../../frontend/src/i18n/de.ts")
	if err != nil {
		t.Skip("Wörterbuch nicht gefunden:", err)
	}
	keys := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^  '([^']+)':`).FindAllStringSubmatch(string(dict), -1) {
		keys[m[1]] = true
	}
	lit := regexp.MustCompile(`msg\.New\("([A-Za-z0-9_.]+)"`)
	for _, dir := range []string{".", "../../internal"} {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for _, m := range lit.FindAllStringSubmatch(string(src), -1) {
				code := m[1]
				if code == "err.text" || strings.HasSuffix(code, ".") || strings.HasSuffix(code, "_") {
					continue // Klartext bzw. Präfix eines zusammengesetzten Codes
				}
				if !keys[code] {
					t.Errorf("%s: Code %q fehlt in de.ts", path, code)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	need := []string{}
	for _, u := range game.Unlocks {
		need = append(need, "ul."+u.ID, "ul."+u.ID+".desc")
	}
	need = append(need, charterClients...)
	for i := range 7 {
		need = append(need, fmt.Sprintf("wd.%d", i))
	}
	for i := range 6 {
		need = append(need, fmt.Sprintf("news.project.%d", i))
	}
	for _, k := range []string{"cityFest", "xmasMarket", "concert", "fair"} {
		need = append(need, "news.demand."+k, "news.demand."+k+"Body")
	}
	for _, k := range []string{"messe", "halle", "stadion"} {
		need = append(need, "venue."+k)
	}
	for _, k := range []string{"fares", "freight", "fee", "reservation"} {
		need = append(need, "lg.sum."+k)
	}
	for _, k := range []string{game.ModeRail, game.ModeTram, game.ModeNarrowGauge, game.ModeSubway} {
		need = append(need, "mode."+k)
	}
	for _, k := range need {
		if !keys[k] {
			t.Errorf("Code %q fehlt in de.ts", k)
		}
	}
}
