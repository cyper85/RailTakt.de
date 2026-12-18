package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"regexp"
	"strings"
	"testing"
)

// Übersetzte Hilfeseiten: Jeder Abschnitt der deutschen Hilfe (Überschrift h1/h2 mit id bis zur nächsten)
// steht auch in der Übersetzung – mit derselben id, damit Links aus dem Spiel (pageURL("help", anker))
// passen – und mit dem Vermerk <!-- de:<id>:<prüfsumme> --> über den Stand der deutschen Quelle. Ändert
// sich ein deutscher Abschnitt, schlägt der Test fehl, bis die Übersetzung nachgezogen ist.
// HELP_SYNC=1 schreibt die aktuellen Prüfsummen in die Übersetzung (erst nach dem Übersetzen!).
var helpTranslations = map[string]string{"en": "../../web/en/help.html"}

var (
	helpHeading = regexp.MustCompile(`<h[12] id="([^"]+)"`)
	helpMarker  = regexp.MustCompile(`<!-- de:([a-z0-9_-]+):([0-9a-fA-Z]+) -->`)
	helpIDs     = regexp.MustCompile(`\sid="([^"]+)"`)
	helpSpace   = regexp.MustCompile(`\s+`)
)

// helpSections: Prüfsumme je Abschnitt der deutschen Hilfe, in Reihenfolge.
func helpSections(src string) (ids []string, sums map[string]string) {
	end := strings.Index(src, "</main>")
	if end < 0 {
		end = len(src)
	}
	sums = map[string]string{}
	locs := helpHeading.FindAllStringSubmatchIndex(src, -1)
	for i, l := range locs {
		to := end
		if i+1 < len(locs) {
			to = locs[i+1][0]
		}
		id := src[l[2]:l[3]]
		text := strings.TrimSpace(helpSpace.ReplaceAllString(src[l[0]:to], " "))
		h := sha256.Sum256([]byte(text))
		ids = append(ids, id)
		sums[id] = hex.EncodeToString(h[:])[:10]
	}
	return ids, sums
}

func TestHelpTranslationsInSync(t *testing.T) {
	de, err := os.ReadFile("../../web/hilfe.html")
	if err != nil {
		t.Skip("Hilfe nicht gefunden:", err)
	}
	ids, sums := helpSections(string(de))
	if len(ids) < 10 {
		t.Fatalf("nur %d Abschnitte in der deutschen Hilfe gefunden", len(ids))
	}
	for lang, path := range helpTranslations {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%s: %v", lang, err)
		}
		src := string(b)
		if os.Getenv("HELP_SYNC") == "1" {
			src = helpMarker.ReplaceAllStringFunc(src, func(m string) string {
				id := helpMarker.FindStringSubmatch(m)[1]
				if s, ok := sums[id]; ok {
					return "<!-- de:" + id + ":" + s + " -->"
				}
				return m
			})
			if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		have := map[string]string{}
		for _, m := range helpMarker.FindAllStringSubmatch(src, -1) {
			have[m[1]] = m[2]
		}
		anchors := map[string]bool{}
		for _, m := range helpIDs.FindAllStringSubmatch(src, -1) {
			anchors[m[1]] = true
		}
		for _, id := range ids {
			switch got, ok := have[id]; {
			case !ok:
				t.Errorf("%s: Abschnitt %q fehlt (Vermerk <!-- de:%s:… -->)", lang, id, id)
			case got != sums[id]:
				t.Errorf("%s: Abschnitt %q ist veraltet – deutsche Quelle geändert (Stand %s, jetzt %s)", lang, id, got, sums[id])
			}
		}
		// Alle Anker der deutschen Hilfe (auch innerhalb von Abschnitten, z. B. #ruhend) gibt es auch übersetzt.
		for _, m := range helpIDs.FindAllStringSubmatch(string(de), -1) {
			if !anchors[m[1]] {
				t.Errorf("%s: Anker #%s fehlt", lang, m[1])
			}
		}
	}
}
