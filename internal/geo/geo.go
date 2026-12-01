// Package geo enthält einfache Geometrie-Hilfsfunktionen für WGS84-Koordinaten.
//
// Für Abstände entlang von Gleisen nutzen wir die Haversine-Formel. Für räumliche
// Suchen (nächstes Gleis, Projektion auf ein Gleis) rechnen wir in einer lokalen,
// flachen Projektion in Metern – für ein Gebiet von der Größe Thüringens ist der
// Fehler vernachlässigbar.
package geo

import "math"

// Point ist eine Koordinate in Grad (WGS84).
type Point struct {
	Lon, Lat float64
}

const earthRadius = 6371008.8 // mittlerer Erdradius in Metern

func rad(deg float64) float64 { return deg * math.Pi / 180 }

// Distance liefert die Entfernung zwischen zwei Punkten in Metern.
func Distance(a, b Point) float64 {
	dLat := rad(b.Lat - a.Lat)
	dLon := rad(b.Lon - a.Lon)
	h := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(rad(a.Lat))*math.Cos(rad(b.Lat))*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * earthRadius * math.Asin(math.Sqrt(h))
}

// Meters: Entfernung zwischen zwei Koordinaten (Grad) in Metern – für Aufrufer ohne Point.
func Meters(lon1, lat1, lon2, lat2 float64) float64 {
	return Distance(Point{Lon: lon1, Lat: lat1}, Point{Lon: lon2, Lat: lat2})
}

// Bearing liefert die Richtung von a nach b in Grad (0 = Nord, 90 = Ost).
func Bearing(a, b Point) float64 {
	midLat := rad((a.Lat + b.Lat) / 2)
	dx := (b.Lon - a.Lon) * math.Cos(midLat)
	dy := b.Lat - a.Lat
	deg := math.Atan2(dx, dy) * 180 / math.Pi
	if deg < 0 {
		deg += 360
	}
	return deg
}

// AngleBetween liefert den kleineren Winkel zwischen zwei Richtungen (0–180°).
func AngleBetween(b1, b2 float64) float64 {
	d := math.Abs(b1 - b2)
	if d > 180 {
		d = 360 - d
	}
	return d
}

// LineLength liefert die Länge eines Linienzugs in Metern.
func LineLength(line []Point) float64 {
	total := 0.0
	for i := 1; i < len(line); i++ {
		total += Distance(line[i-1], line[i])
	}
	return total
}

// PointAlong liefert den Punkt, der dist Meter vom Anfang des Linienzugs entfernt liegt.
// Ist dist größer als die Linie, wird der Endpunkt geliefert.
func PointAlong(line []Point, dist float64) Point {
	if dist <= 0 || len(line) == 1 {
		return line[0]
	}
	for i := 1; i < len(line); i++ {
		seg := Distance(line[i-1], line[i])
		if dist <= seg && seg > 0 {
			t := dist / seg
			return Point{
				Lon: line[i-1].Lon + t*(line[i].Lon-line[i-1].Lon),
				Lat: line[i-1].Lat + t*(line[i].Lat-line[i-1].Lat),
			}
		}
		dist -= seg
	}
	return line[len(line)-1]
}

// Reverse liefert eine umgedrehte Kopie des Linienzugs.
func Reverse(line []Point) []Point {
	out := make([]Point, len(line))
	for i, p := range line {
		out[len(line)-1-i] = p
	}
	return out
}

// Projection ist eine lokale, flache Projektion (Meter) um einen Bezugspunkt.
type Projection struct {
	lon0, lat0 float64
	kx, ky     float64 // Meter pro Grad
}

// NewProjection erzeugt eine Projektion mit Bezugspunkt (lon0, lat0).
func NewProjection(lon0, lat0 float64) Projection {
	ky := earthRadius * math.Pi / 180
	return Projection{lon0: lon0, lat0: lat0, kx: ky * math.Cos(rad(lat0)), ky: ky}
}

// ToXY rechnet einen Punkt in lokale Meter-Koordinaten um.
func (p Projection) ToXY(pt Point) (x, y float64) {
	return (pt.Lon - p.lon0) * p.kx, (pt.Lat - p.lat0) * p.ky
}

// ToPoint rechnet lokale Meter-Koordinaten zurück in Grad.
func (p Projection) ToPoint(x, y float64) Point {
	return Point{Lon: p.lon0 + x/p.kx, Lat: p.lat0 + y/p.ky}
}

// ProjectOnSegment projiziert (px,py) auf die Strecke (ax,ay)–(bx,by).
// t ist die Lage auf der Strecke (0 = a, 1 = b), dist der Abstand in Metern.
func ProjectOnSegment(px, py, ax, ay, bx, by float64) (t, dist float64) {
	dx, dy := bx-ax, by-ay
	l2 := dx*dx + dy*dy
	if l2 > 0 {
		t = ((px-ax)*dx + (py-ay)*dy) / l2
		t = math.Max(0, math.Min(1, t))
	}
	qx, qy := ax+t*dx, ay+t*dy
	return t, math.Hypot(px-qx, py-qy)
}
