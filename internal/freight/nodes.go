package freight

// NodeDef ist ein Übergabepunkt oder Umschlagplatz – gepflegt, nicht aus OSM erkannt. Er liegt an
// einem vorhandenen Bahnhof (Name und ungefähre Lage, um den richtigen zu finden); Züge laden und
// entladen dort wie an einer Ladestelle.
//
// Übergabepunkte liegen an Strecken, die das Importgebiet verlassen (am Rand des Rechtecks
// 9,59–12,94 °O / 50,02–51,83 °N, siehe scripts/prepare-data.sh). Hinterland: wohin die Ware
// draußen geht – bei einem späteren Deutschland-Server werden daraus echte Bahnhöfe (Häfen,
// Fähranleger), der Grenzbahnhof fällt dann weg.
type NodeDef struct {
	Kind      string   // KindGateway oder KindHub
	Station   string   // Name des Bahnhofs
	Lon, Lat  float64  // ungefähre Lage (der Bahnhof muss im Umkreis von 3 km liegen)
	Name      string   // Anzeige (leer = Bahnhofsname)
	OutsideKm float64  // Übergabepunkt: Weg außerhalb (Übergabezuschlag)
	Goods     []string // Übergabepunkt: Waren (leer = alle)
}

// TransferDef ergänzt die automatisch erkannten Umladestellen (cmd/server: freightTransfers): zwei
// Bahnhöfe verschiedener Spurweite, zwischen denen umgeladen wird, auch wenn sie weiter als 300 m
// auseinander liegen. Lage: ungefähr, beide Bahnhöfe im Umkreis von 3 km.
type TransferDef struct {
	Station, Partner string
	Lon, Lat         float64
}

// Transfers: gepflegte Umladestellen (bisher keine nötig – die automatische Erkennung findet
// Nordhausen Nord – Nordhausen, Quedlinburg, Benndorf – Klostermannsfeld u. a.).
var Transfers = []TransferDef{}

// Nodes ist die gepflegte Liste (Entwurf Nov. 2026 – zum Durchsehen).
var Nodes = []NodeDef{
	// Übergabepunkte – Norden
	{Kind: KindGateway, Station: "Einbeck-Salzderhelden", Lon: 9.9228, Lat: 51.7982, OutsideKm: 300,
		Name:  "Übergabe Richtung Hannover · Seehäfen Hamburg, Bremerhaven",
		Goods: []string{"container", "autos", "chemie", "kali", "stahl", "papier", "holz", "getreide", "oel"}},
	{Kind: KindGateway, Station: "Wulfen", Lon: 11.9219, Lat: 51.8189, OutsideKm: 250,
		Name:  "Übergabe Richtung Magdeburg · Seehafen Rostock",
		Goods: []string{"container", "getreide", "kali", "chemie", "oel"}},
	{Kind: KindGateway, Station: "Bergwitz", Lon: 12.5764, Lat: 51.8037, OutsideKm: 100,
		Name:  "Übergabe Richtung Berlin",
		Goods: []string{"container", "stueckgut", "autos", "kies", "zement", "stahl"}},
	{Kind: KindGateway, Station: "Gatersleben", Lon: 11.2913, Lat: 51.8281, OutsideKm: 100,
		Name:  "Übergabe Richtung Halberstadt · Salzgitter, Braunschweig",
		Goods: []string{"stahl", "schrott", "kohle", "autos", "zement"}},
	// Osten
	{Kind: KindGateway, Station: "Mockrehna", Lon: 12.8195, Lat: 51.5056, OutsideKm: 200,
		Name:  "Übergabe Richtung Torgau · Cottbus, Polen",
		Goods: []string{"kohle", "holz", "container", "stahl", "chemie"}},
	{Kind: KindGateway, Station: "Kühren", Lon: 12.8337, Lat: 51.3494, OutsideKm: 150,
		Name:  "Übergabe Richtung Dresden · Tschechien",
		Goods: []string{"container", "chemie", "autos", "stueckgut", "papier"}},
	// Süden
	{Kind: KindGateway, Station: "Arzberg (Oberfr)", Lon: 12.1977, Lat: 50.0547, OutsideKm: 150,
		Name:  "Übergabe Richtung Cheb · Tschechien",
		Goods: []string{"kohle", "holz", "chemie", "container", "autos"}},
	{Kind: KindGateway, Station: "Wunsiedel-Holenbrunn", Lon: 12.0339, Lat: 50.0511, OutsideKm: 200,
		Name:  "Übergabe Richtung Marktredwitz · Regensburg",
		Goods: []string{"container", "chemie", "holz", "kies"}},
	{Kind: KindGateway, Station: "Zapfendorf", Lon: 10.9300, Lat: 50.0184, OutsideKm: 200,
		Name: "Übergabe Richtung Bamberg · Nürnberg, München"},
	{Kind: KindGateway, Station: "Schweinfurt Hbf", Lon: 10.2120, Lat: 50.0351, OutsideKm: 200,
		Name:  "Übergabe Richtung Würzburg · Stuttgart",
		Goods: []string{"container", "autos", "stahl", "stueckgut", "getreide"}},
	// Westen
	{Kind: KindGateway, Station: "Sterbfritz", Lon: 9.6255, Lat: 50.3129, OutsideKm: 100,
		Name: "Übergabe Richtung Hanau · Rhein-Main"},
	{Kind: KindGateway, Station: "Morschen Altmorschen", Lon: 9.6109, Lat: 51.0674, OutsideKm: 300,
		Name: "Übergabe Richtung Kassel · Ruhrgebiet, Rotterdam"},

	// Umschlagplätze (Rangier- und Güterbahnhöfe; der Personenbahnhof steht für den Güterbahnhof)
	{Kind: KindHub, Station: "Arnstadt Hbf", Lon: 10.9481, Lat: 50.8421, Name: "Umschlag Arnstadt Rbf"},
	{Kind: KindHub, Station: "Vieselbach", Lon: 11.1384, Lat: 50.9929, Name: "Umschlag Erfurt-Vieselbach"},
	{Kind: KindHub, Station: "Eisenach West", Lon: 10.3051, Lat: 50.9789, Name: "Umschlag Eisenach"},
	{Kind: KindHub, Station: "Saalfeld (Saale)", Lon: 11.3746, Lat: 50.6504, Name: "Umschlag Saalfeld"},
	{Kind: KindHub, Station: "Gera Hauptbahnhof", Lon: 12.0772, Lat: 50.8833, Name: "Umschlag Gera"},
	{Kind: KindHub, Station: "Nordhausen", Lon: 10.7892, Lat: 51.4928, Name: "Umschlag Nordhausen"},
	{Kind: KindHub, Station: "Großkorbetha", Lon: 12.0220, Lat: 51.2672, Name: "Umschlag Großkorbetha"},
	{Kind: KindHub, Station: "Halle (Saale) Hauptbahnhof", Lon: 11.9873, Lat: 51.4775, Name: "Umschlag Halle (Saale)"},
}
