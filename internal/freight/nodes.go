package freight

// NodeDef ist ein Umschlagplatz – gepflegt, nicht aus OSM erkannt. Er liegt an einem vorhandenen
// Bahnhof (Name und ungefähre Lage, um den richtigen zu finden); Züge laden und entladen dort wie an
// einer Ladestelle. (Übergabepunkte standen bis Dez. 2026 auch hier, für das frühere Thüringen-Rechteck;
// heute sind es die Übergabebahnhöfe an der Grenze, siehe cmd/server/freight.go und internal/world.)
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

// Nodes ist die gepflegte Liste der Umschlagplätze.
var Nodes = []NodeDef{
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
