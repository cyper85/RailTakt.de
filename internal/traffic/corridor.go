package traffic

import "trainsimulator/internal/geo"

// Korridore (internal/world): Ein Übergabebahnhof bringt Fernreisende aus dem Hinterland dahinter
// (Kopenhagen hinter Padborg, Prag hinter Bad Schandau). Ihre Zahl je Tag steht im Korridor; verteilt
// werden sie auf die Fernverkehrshalte im Inland nach Größe und Fernverkehrsfaktor der Entfernung vom
// Hinterland (nicht vom Grenzbahnhof) – nach Dresden fahren viele aus Prag, nach Hamburg wenige.
// Ebenso viele fahren zurück. Sie haben einen eigenen, flachen Tagesgang rund um die Uhr
// (corridorProfile, auch für Nachtzüge) und warten wie alle Fernreisenden länger (LongTau).

// Corridor: Hinterland eines Übergabebahnhofs aus Sicht des Fahrgastmodells.
type Corridor struct {
	Name     string
	Lon, Lat float64 // Schwerpunkt des Hinterlands
	Daily    float64 // Fernreisende je Tag und Richtung bei voller Bedienung
}

// corridorWeight: Anziehung eines Ziels für die Fernreisenden aus dem Hinterland c.
func corridorWeight(c Corridor, d *node) float64 {
	if !d.LongDistance || d.Mode != "rail" || len(d.Corridors) > 0 {
		return 0 // nur Fernverkehrshalte im Inland, nicht von einem Korridor zum anderen
	}
	f := longFactor(geo.Meters(c.Lon, c.Lat, d.Lon, d.Lat) / 1000)
	if d.Hub {
		f *= HubBoost
	}
	return d.mass * f
}

// corridorNorm: Summe der Gewichte aller Ziele eines Korridors am Übergabebahnhof h.
func corridorNorm(h *node, c Corridor, list []*node) float64 {
	sum := 0.0
	for _, d := range list {
		if d != h && d.cluster != h.cluster {
			sum += corridorWeight(c, d)
		}
	}
	return sum
}

// corridorDaily: Fernreisende je Tag aus den Korridoren von h nach d.
func corridorDaily(h, d *node) float64 {
	if h.cluster == d.cluster {
		return 0
	}
	sum := 0.0
	for i, c := range h.Corridors {
		if i < len(h.corrNorm) && h.corrNorm[i] > 0 {
			sum += c.Daily * corridorWeight(c, d) / h.corrNorm[i]
		}
	}
	return sum
}
