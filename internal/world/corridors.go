// Package world: gepflegte Angaben je Spielwelt, die sich nicht aus OSM ablesen lassen.
//
// Korridore (docs/spielkonzept.md 11a-2, Stufe 3): Übergabebahnhöfe auf Hauptstrecken stehen nicht nur
// für ihr Umland jenseits der Grenze (das berechnet der Importer aus den Orten dort), sondern auch für
// große Verkehrsströme dahinter – Skandinavien über Padborg, Rotterdam über Emmerich, die Alpenquerung
// nach Italien. Ein Korridor hängt sich an den Übergabebahnhof (mit Güter- und Fernverkehr), der seinem
// Ankerpunkt am nächsten liegt, und bringt dort:
//   - Fernreisende: so viele je Tag und Richtung bei voller Bedienung, verteilt auf die Fernverkehrshalte
//     im Inland nach Größe und Entfernung vom Hinterland (internal/traffic, Station.Corridors);
//   - Güter: einen Übergabepunkt mit eigener Obergrenze, Weg außerhalb und Transit (internal/freight).
//
// Die Zahlen sind grobe Schätzungen zum Abstimmen, keine Verkehrsstatistik.
package world

// Corridor: ein großer Verkehrsstrom über einen Übergabebahnhof.
type Corridor struct {
	Name     string
	Lon, Lat float64 // Ankerpunkt: der Übergabebahnhof (der nächste im Umkreis von AnchorKm)
	// Hinterland: Schwerpunkt der Fernreisenden (für die Entfernung zu den Zielen im Inland)
	ToLon, ToLat float64
	Passengers   float64  // Fernreisende je Tag und Richtung bei voller Bedienung (0 = keine)
	Freight      float64  // Güter: Wagen je Tag und Ware höchstens (0 = nur das Grundangebot des Übergabebahnhofs)
	OutsideKm    float64  // Güter: Weg außerhalb (Übergabezuschlag)
	Goods        []string // Güter: Waren (leer = alle)
}

// AnchorKm: So weit darf der Übergabebahnhof vom Ankerpunkt entfernt sein.
const AnchorKm = 15.0

// Germany: Korridore der Spielwelt Deutschland.
var Germany = []Corridor{
	{Name: "Skandinavien", Lon: 9.3590, Lat: 54.8236, ToLon: 12.568, ToLat: 55.676, // Padborg → Kopenhagen
		Passengers: 4000, Freight: 60, OutsideKm: 500},
	{Name: "Rotterdam und Amsterdam", Lon: 6.0720, Lat: 51.9230, ToLon: 4.70, ToLat: 52.20, // Zevenaar (Emmerich)
		Passengers: 6000, Freight: 120, OutsideKm: 200},
	{Name: "Antwerpen und Eindhoven", Lon: 6.1710, Lat: 51.3650, ToLon: 4.90, ToLat: 51.30, // Venlo
		Passengers: 2000, Freight: 60, OutsideKm: 180},
	{Name: "Brüssel", Lon: 5.9750, Lat: 50.6600, ToLon: 4.35, ToLat: 50.85, // Welkenraedt (Aachen)
		Passengers: 4000, Freight: 40, OutsideKm: 250},
	{Name: "Paris über Saarbrücken", Lon: 6.9010, Lat: 49.1890, ToLon: 2.35, ToLat: 48.85, // Forbach
		Passengers: 3000, Freight: 30, OutsideKm: 300},
	{Name: "Paris über Straßburg", Lon: 7.7530, Lat: 48.5640, ToLon: 2.35, ToLat: 48.85, // Krimmeri Meinau (Kehl)
		Passengers: 3000, Freight: 20, OutsideKm: 200},
	{Name: "Schweiz und Italien (Gotthard)", Lon: 7.6070, Lat: 47.5670, ToLon: 8.54, ToLat: 47.38, // Basel Bad Bf → Zürich
		Passengers: 5000, Freight: 100, OutsideKm: 600},
	{Name: "Tirol und Italien (Brenner)", Lon: 12.1660, Lat: 47.5830, ToLon: 11.39, ToLat: 47.26, // Kufstein → Innsbruck
		Passengers: 3000, Freight: 80, OutsideKm: 500},
	{Name: "Wien", Lon: 13.0459, Lat: 47.8131, ToLon: 16.37, ToLat: 48.21, // Salzburg Hbf
		Passengers: 5000, Freight: 40, OutsideKm: 300},
	{Name: "Donau und Südosteuropa", Lon: 13.4425, Lat: 48.4638, ToLon: 14.29, ToLat: 48.30, // Schärding (Passau) → Linz
		Passengers: 1500, Freight: 80, OutsideKm: 600},
	{Name: "Prag", Lon: 14.2152, Lat: 50.8464, ToLon: 14.43, ToLat: 50.08, // Dolní Žleb (Bad Schandau)
		Passengers: 3000, Freight: 80, OutsideKm: 400},
	{Name: "Westböhmen", Lon: 12.3806, Lat: 50.0735, ToLon: 13.38, ToLat: 49.75, // Cheb → Pilsen
		Passengers: 1000, Freight: 20, OutsideKm: 250},
	{Name: "Posen und Warschau", Lon: 14.8153, Lat: 52.3499, ToLon: 21.01, ToLat: 52.23, // Rzepin (Frankfurt/Oder)
		Passengers: 3000, Freight: 60, OutsideKm: 500},
	{Name: "Breslau und Schlesien", Lon: 15.2230, Lat: 51.2900, ToLon: 17.03, ToLat: 51.11, // Węgliniec (Horka)
		Passengers: 1000, Freight: 60, OutsideKm: 400},
	{Name: "Seehafen Stettin", Lon: 14.4980, Lat: 53.3980, ToLon: 14.55, ToLat: 53.43, // Szczecin Gumieńce
		Freight: 30, OutsideKm: 30},
}

// Benelux: Korridore der Spielwelt Benelux – die Übergabebahnhöfe liegen hier in Deutschland und
// Frankreich (15-km-Rand).
var Benelux = []Corridor{
	{Name: "Ruhrgebiet und Köln über Emmerich", Lon: 6.2556, Lat: 51.8343, ToLon: 6.96, ToLat: 51.45, // Emmerich
		Passengers: 6000, Freight: 120, OutsideKm: 200},
	{Name: "Ruhrgebiet über Kaldenkirchen", Lon: 6.1964, Lat: 51.3197, ToLon: 6.78, ToLat: 51.43, // Kaldenkirchen (Venlo)
		Passengers: 1000, Freight: 60, OutsideKm: 150},
	{Name: "Köln und Frankfurt über Aachen", Lon: 6.0912, Lat: 50.7678, ToLon: 6.96, ToLat: 50.94, // Aachen Hbf
		Passengers: 4000, Freight: 40, OutsideKm: 250},
	{Name: "Hannover und Berlin", Lon: 7.1597, Lat: 52.3069, ToLon: 9.74, ToLat: 52.38, // Bad Bentheim
		Passengers: 1500, Freight: 30, OutsideKm: 300},
	{Name: "Trier und Koblenz", Lon: 6.6516, Lat: 49.7570, ToLon: 7.59, ToLat: 50.35, // Trier Hbf (Luxemburg)
		Passengers: 1500, Freight: 20, OutsideKm: 150},
	{Name: "Paris über Lille", Lon: 3.0707, Lat: 50.6366, ToLon: 2.35, ToLat: 48.85, // Lille-Flandres
		Passengers: 8000, Freight: 40, OutsideKm: 250},
	{Name: "London (Eurostar)", Lon: 3.0754, Lat: 50.6390, ToLon: -0.12, ToLat: 51.53, // Lille-Europe
		Passengers: 4000, OutsideKm: 350},
	{Name: "Champagne und Paris über Aulnoye", Lon: 4.1028, Lat: 50.2944, ToLon: 3.83, ToLat: 50.20, // Jeumont
		Passengers: 300, Freight: 40, OutsideKm: 250},
	{Name: "Lothringen und Elsass", Lon: 6.1695, Lat: 49.3550, ToLon: 6.18, ToLat: 49.11, // Thionville (Luxemburg)
		Passengers: 6000, Freight: 60, OutsideKm: 300},
	{Name: "Longwy", Lon: 5.7600, Lat: 49.5180, ToLon: 6.18, ToLat: 49.11, // Longwy (Athus, Rodange)
		Passengers: 1500, Freight: 30, OutsideKm: 80},
}

// Corridors: Korridore eines Importgebiets (net.import_meta region) – leer, wo es keine gibt
// (Thüringen-Rechteck ohne Übergabebahnhöfe).
func Corridors(region string) []Corridor {
	switch region {
	case "germany":
		return Germany
	case "benelux":
		return Benelux
	}
	return nil
}
