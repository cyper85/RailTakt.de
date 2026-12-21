package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
)

// Kartenstart je Welt (docs/spielkonzept.md 11i, Stufe 3): Wo die Karte beim ersten Aufruf steht – ohne
// Ausschnitt in der Adresse (#zoom/lat/lon). WORLD_START=lon,lat,zoom; ohne Angabe Erfurt wie bisher.

type mapStart struct {
	Lon  float64 `json:"lon"`
	Lat  float64 `json:"lat"`
	Zoom float64 `json:"zoom"`
}

var defaultMapStart = mapStart{Lon: 11.03, Lat: 50.98, Zoom: 10} // Erfurt

// parseMapStart liest WORLD_START (lon,lat,zoom).
func parseMapStart(v string) (mapStart, error) {
	if strings.TrimSpace(v) == "" {
		return defaultMapStart, nil
	}
	f := strings.Split(v, ",")
	if len(f) != 3 {
		return defaultMapStart, fmt.Errorf("WORLD_START=%q: erwartet lon,lat,zoom", v)
	}
	var n [3]float64
	for i, s := range f {
		x, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil {
			return defaultMapStart, fmt.Errorf("WORLD_START=%q: %v", v, err)
		}
		n[i] = x
	}
	m := mapStart{Lon: n[0], Lat: n[1], Zoom: n[2]}
	if m.Lon < -180 || m.Lon > 180 || m.Lat < -90 || m.Lat > 90 || m.Zoom < 0 || m.Zoom > 22 {
		return defaultMapStart, fmt.Errorf("WORLD_START=%q: außerhalb der Karte", v)
	}
	return m, nil
}

// registerMapStartAPI: GET /api/world/start (öffentlich, vor der Anmeldung gebraucht).
func registerMapStartAPI(mux *http.ServeMux) {
	start, err := parseMapStart(os.Getenv("WORLD_START"))
	if err != nil {
		log.Printf("Kartenstart: %v – nehme Erfurt", err)
	}
	mux.HandleFunc("GET /api/world/start", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		writeJSON(w, http.StatusOK, start)
	})
}
