package main

import (
	"net/http"

	"github.com/jackc/pgx/v5/pgxpool"
)

// registerFleetAPI registriert die Spieler-, Stations-, Basis-, Fahrzeug- und Fahrten-API.
func registerFleetAPI(mux *http.ServeMux, pool *pgxpool.Pool, cache *graphCache, econ *economy) {
	registerPlayerAPI(mux, pool, cache, econ)
	registerStationAPI(mux, pool, cache, econ)
	registerBaseAPI(mux, pool, cache, econ)
	registerVehicleAPI(mux, pool, cache, econ)
	registerRunAPI(mux, pool, cache, econ)
	registerDevAPI(mux, pool, cache, econ)
}
