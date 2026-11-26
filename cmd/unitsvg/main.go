// unitsvg schreibt die Draufsichten der Gelenkfahrzeug-Teile nach frontend/public/units.
//
//	docker compose run --rm go go run ./cmd/unitsvg
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"

	"trainsimulator/internal/game"
)

func main() {
	dir := "frontend/public/units"
	files := game.ModuleSVGs()
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(files[n]), 0o644); err != nil {
			log.Fatal(err)
		}
	}
	fmt.Printf("%d Grafiken geschrieben\n", len(names))
}
