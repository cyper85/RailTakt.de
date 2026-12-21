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

// Umschlagplätze entstehen automatisch an großen Rangierbahnhöfen (cmd/server/hubs.go): Der Importer
// misst je Personenbahnhof die Rangiergleise im Umkreis ohne Werksflächen (net.station.yard_km). Ab
// HubYardKm wird der Bahnhof Umschlagplatz, wenn im Umkreis von HubSpacingKm noch keiner liegt – der
// größere Rangierbahnhof zuerst. Die Liste Nodes ergänzt die Erkennung und hat Vorrang; NoHub schließt
// Stellen aus (Abstellanlagen des Personenverkehrs, Werksbahnen ohne Fläche in OSM …).
const (
	HubYardKm    = 25.0 // km Rangiergleis, ab dem ein Bahnhof Umschlagplatz wird
	HubSpacingKm = 20.0 // km Mindestabstand zwischen zwei Umschlagplätzen
	NoHubKm      = 3.0  // km: Umkreis eines Ausschlusses um seine Lage
)

// NoHubDef: Hier entsteht kein automatischer Umschlagplatz (Bahnhöfe im Umkreis von NoHubKm).
type NoHubDef struct {
	Name     string // zur Orientierung, nicht ausgewertet
	Lon, Lat float64
	Reason   string
}

// NoHub: Ausschlüsse der automatischen Erkennung.
var NoHub = []NoHubDef{
	{Name: "Berlin-Lichtenberg", Lon: 13.4961, Lat: 52.5098, Reason: "Betriebsbahnhof Rummelsburg: Abstellanlage des Personenverkehrs"},
	{Name: "Berlin-Charlottenburg", Lon: 13.3026, Lat: 52.5043, Reason: "Abstellbahnhof Grunewald: Personenverkehr"},
}

// Nodes ist die gepflegte Liste der Umschlagplätze in Deutschland (andere Gebiete: nur die automatisch
// erkannten, cmd/server/freight.go).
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

	// Große Rangierbahnhöfe, die die automatische Erkennung findet, aber nach einem S-Bahnhof benennen
	// würde (Name des zugeordneten Bahnhofs) – hier mit dem Namen des Rangierbahnhofs.
	{Kind: KindHub, Station: "Mannheim ARENA/Maimarkt", Lon: 8.5159, Lat: 49.4600, Name: "Umschlag Mannheim Rbf"},
	{Kind: KindHub, Station: "Galluswarte", Lon: 8.6444, Lat: 50.1044, Name: "Umschlag Frankfurt (Main)"},
	{Kind: KindHub, Station: "Leipzig Werkstättenstraße", Lon: 12.4564, Lat: 51.3406, Name: "Umschlag Leipzig-Engelsdorf"},
	{Kind: KindHub, Station: "Landschaftspark Duisburg Nord", Lon: 6.7807, Lat: 51.4796, Name: "Umschlag Duisburg"},
	{Kind: KindHub, Station: "Nürnberg-Dutzendteich", Lon: 11.1177, Lat: 49.4368, Name: "Umschlag Nürnberg Rbf"},
	{Kind: KindHub, Station: "Hamm (Westf) Süd RLG", Lon: 7.8174, Lat: 51.6692, Name: "Umschlag Hamm Rbf"},
	{Kind: KindHub, Station: "Köln Frankfurter Straße", Lon: 7.0515, Lat: 50.9154, Name: "Umschlag Köln-Gremberghoven"},
	{Kind: KindHub, Station: "Eidelstedt Zentrum", Lon: 9.9012, Lat: 53.6100, Name: "Umschlag Hamburg-Eidelstedt"},
	// München: der Rangierbahnhof München Nord (Allach) statt der Abstellanlagen an der Donnersbergerbrücke
	{Kind: KindHub, Station: "Allach", Lon: 11.4681, Lat: 48.1900, Name: "Umschlag München Nord Rbf"},
}
