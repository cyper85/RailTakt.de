package world

import (
	"slices"
	"strings"
)

// Stationskategorien außerhalb Deutschlands (docs/spielkonzept.md 11i, Stufe 3).
//
// In Deutschland liefert OSM die DB-Preisklasse (railway:station_category, 1 = größte … 7 = kleinste).
// Sie macht einen Bahnhof zum Fernverkehrshalt (1–3) und zum großen Fernverkehrsknoten (1–2) und hebt
// eine zu klein geschätzte Größenklasse an (internal/demand). Anderswo gibt es sie nicht; dort gilt ein
// Gegenstück auf derselben Skala:
//   - Niederlande: der Stationstyp der NS (Liste von Rijden de Treinen, CC0, NSCategory);
//   - Belgien: die Einsteiger je Werktag aus der Reisendenzählung der SNCB/NMBS (BoardingsCategory),
//     gepflegt für die 50 größten Bahnhöfe (Belgium);
//   - Luxemburg: von Hand (Luxembourg).
// Bahnhöfe ohne Kategorie fallen wie bisher auf ihre Größenklasse zurück.

// NSCategory: NS-Stationstyp → Kategorie 1–7 (0 = unbekannt). Schreibweise wie in der Liste von
// Rijden de Treinen (Spalte type).
func NSCategory(t string) int {
	switch t {
	case "megastation":
		return 1
	case "knooppuntIntercitystation":
		return 2
	case "intercitystation":
		return 3
	case "knooppuntSneltreinstation", "sneltreinstation":
		return 4
	case "knooppuntStoptreinstation":
		return 5
	case "stoptreinstation":
		return 6
	case "facultatiefStation":
		return 7
	}
	return 0
}

// BoardingsCategory: Einsteiger je Werktag → Kategorie. Die Schwellen legen die großen Brüsseler
// Bahnhöfe, Gent-Sint-Pieters, Antwerpen-Centraal und Leuven in die 1, die Großstadtbahnhöfe (Mechelen,
// Liège, Namur, Brugge …) in die 2 und die Mittelstädte mit Intercity-Halt in die 3 – wie die DB-Preisklassen
// vergleichbarer deutscher Bahnhöfe.
func BoardingsCategory(perWeekday int) int {
	switch {
	case perWeekday >= 35000:
		return 1
	case perWeekday >= 15000:
		return 2
	case perWeekday >= 5000:
		return 3
	case perWeekday >= 1500:
		return 4
	case perWeekday >= 500:
		return 5
	case perWeekday >= 100:
		return 6
	case perWeekday > 0:
		return 7
	}
	return 0
}

// KnownStation: ein Bahnhof mit gepflegter Kategorie. Names: Namen, unter denen er in OSM stehen kann
// (Teile zweisprachiger Namen zählen einzeln, siehe NameParts); Lon/Lat: ungefähre Lage (gesucht wird im
// Umkreis von MatchKm).
type KnownStation struct {
	Names     []string
	Lon, Lat  float64
	Boardings int // Einsteiger je Werktag (0 = Kategorie von Hand)
	Category  int // von Hand (0 = aus Boardings)
}

// Cat: Kategorie des Bahnhofs.
func (k KnownStation) Cat() int {
	if k.Category > 0 {
		return k.Category
	}
	return BoardingsCategory(k.Boardings)
}

// MatchKm: So weit darf der Bahnhof in OSM von der gepflegten Lage entfernt sein.
const MatchKm = 2.5

// Belgium: die 50 Bahnhöfe mit den meisten Einsteigern je Werktag (Reisendenzählung der SNCB/NMBS,
// Oktober 2025, nach nl.wikipedia „Lijst van drukste spoorwegstations van België“). Kleinere Bahnhöfe
// fallen auf die Größenklasse zurück – sie liegen ohnehin unter der Schwelle für den Fernverkehr.
var Belgium = []KnownStation{
	{[]string{"Bruxelles-Nord", "Brussel-Noord"}, 4.3606, 50.8604, 61362, 0},
	{[]string{"Bruxelles-Midi", "Brussel-Zuid"}, 4.3365, 50.8357, 60647, 0},
	{[]string{"Bruxelles-Central", "Brussel-Centraal"}, 4.3570, 50.8455, 60595, 0},
	{[]string{"Gent-Sint-Pieters", "Gand-Saint-Pierre"}, 3.7106, 51.0359, 56779, 0},
	{[]string{"Antwerpen-Centraal", "Anvers-Central"}, 4.4212, 51.2172, 38681, 0},
	{[]string{"Leuven", "Louvain"}, 4.7155, 50.8812, 37379, 0},
	{[]string{"Mechelen", "Malines"}, 4.4828, 51.0177, 23621, 0},
	{[]string{"Liège-Guillemins", "Luik-Guillemins"}, 5.5665, 50.6244, 22991, 0},
	{[]string{"Namur", "Namen"}, 4.8622, 50.4687, 21597, 0},
	{[]string{"Brugge", "Bruges"}, 3.2171, 51.1972, 20401, 0},
	{[]string{"Antwerpen-Berchem", "Anvers-Berchem"}, 4.4321, 51.1997, 18892, 0},
	{[]string{"Ottignies"}, 4.5694, 50.6731, 16499, 0},
	{[]string{"Charleroi-Central", "Charleroi-Centraal", "Charleroi-Sud"}, 4.4380, 50.4046, 12647, 0},
	{[]string{"Brussels Airport - Zaventem", "Brussels Airport-Zaventem", "Brussels Airport"}, 4.4825, 50.8977, 12306, 0},
	{[]string{"Kortrijk", "Courtrai"}, 3.2649, 50.8243, 11468, 0},
	{[]string{"Mons", "Bergen"}, 3.9420, 50.4537, 10853, 0},
	{[]string{"Denderleeuw"}, 4.0727, 50.8913, 10239, 0},
	{[]string{"Bruxelles-Luxembourg", "Brussel-Luxemburg"}, 4.3732, 50.8389, 9923, 0},
	{[]string{"Bruxelles-Schuman", "Brussel-Schuman"}, 4.3807, 50.8432, 9874, 0},
	{[]string{"Halle", "Hal"}, 4.2401, 50.7337, 8971, 0},
	{[]string{"Vilvoorde", "Vilvorde"}, 4.4314, 50.9284, 8461, 0},
	{[]string{"Sint-Niklaas", "Saint-Nicolas"}, 4.1428, 51.1702, 8179, 0},
	{[]string{"Hasselt"}, 5.3268, 50.9311, 8126, 0},
	{[]string{"Oostende", "Ostende"}, 2.9256, 51.2283, 7193, 0},
	{[]string{"Aalst", "Alost"}, 4.0386, 50.9425, 7085, 0},
	{[]string{"Gent-Dampoort", "Gand-Dampoort"}, 3.7400, 51.0560, 7043, 0},
	{[]string{"Dendermonde", "Termonde"}, 4.1025, 51.0225, 6980, 0},
	{[]string{"Lier", "Lierre"}, 4.5604, 51.1349, 6691, 0},
	{[]string{"Braine-l'Alleud", "Eigenbrakel"}, 4.3746, 50.6838, 6250, 0},
	{[]string{"Louvain-la-Neuve", "Louvain-la-Neuve-Université"}, 4.6153, 50.6697, 6086, 0},
	{[]string{"Tournai", "Doornik"}, 3.3961, 50.6136, 5961, 0},
	{[]string{"Etterbeek"}, 4.3893, 50.8217, 5918, 0},
	{[]string{"Ath", "Aat"}, 3.7778, 50.6274, 5576, 0},
	{[]string{"Gembloux", "Gembloers"}, 4.6913, 50.5703, 5523, 0},
	{[]string{"Braine-le-Comte", "'s-Gravenbrakel"}, 4.1371, 50.6094, 5511, 0},
	{[]string{"Tienen", "Tirlemont"}, 4.9351, 50.8079, 4919, 0},
	{[]string{"Lokeren"}, 3.9907, 51.1060, 4750, 0},
	{[]string{"Aarschot"}, 4.8240, 50.9846, 4717, 0},
	{[]string{"Verviers-Central", "Verviers-Centraal"}, 5.8556, 50.5880, 4599, 0},
	{[]string{"Zottegem"}, 3.8144, 50.8695, 4501, 0},
	{[]string{"Oudenaarde", "Audenarde"}, 3.6044, 50.8516, 4436, 0},
	{[]string{"Nivelles", "Nijvel"}, 4.3313, 50.5987, 4423, 0},
	{[]string{"La Louvière-Sud", "La Louvière-Zuid"}, 4.1875, 50.4732, 3873, 0},
	{[]string{"Tubize", "Tubeke"}, 4.2046, 50.6906, 3752, 0},
	{[]string{"Roeselare", "Roulers"}, 3.1252, 50.9481, 3671, 0},
	{[]string{"Enghien", "Edingen"}, 4.0430, 50.6946, 3592, 0},
	{[]string{"Geraardsbergen", "Grammont"}, 3.8743, 50.7720, 3573, 0},
	{[]string{"Lichtervelde"}, 3.1406, 51.0250, 3557, 0},
	{[]string{"Diest"}, 5.0505, 50.9908, 3390, 0},
	{[]string{"Liège-Saint-Lambert", "Luik-Sint-Lambertus"}, 5.5730, 50.6455, 3341, 0},
}

// Luxembourg: von Hand – der Hauptbahnhof ist der große Fernverkehrsknoten des Landes.
var Luxembourg = []KnownStation{
	{[]string{"Luxembourg", "Gare de Luxembourg", "Lëtzebuerg", "Luxemburg"}, 6.1338, 49.6000, 0, 1},
}

// KnownStations: gepflegte Kategorien je Importgebiet.
func KnownStations(region string) []KnownStation {
	if region == "benelux" {
		return append(append([]KnownStation(nil), Belgium...), Luxembourg...)
	}
	return nil
}

// NameParts: Teile eines Bahnhofsnamens zum Vergleichen – zweisprachige Namen („Bruxelles-Nord -
// Brussel-Noord“, „… / …“) zählen je Sprache einzeln, jeder Teil nach NormName.
func NameParts(name string) []string {
	norm := NormName(name)
	parts := []string{abbrev.Replace(" " + strings.ToLower(name) + " ")}
	for _, sep := range []string{" - ", " / ", "/"} {
		var next []string
		for _, p := range parts {
			for _, q := range strings.Split(p, sep) {
				if q = NormName(q); q != "" {
					next = append(next, q)
				}
			}
		}
		parts = next
	}
	if len(parts) > 1 && !slices.Contains(parts, norm) {
		parts = append(parts, norm) // der ganze Name zählt auch
	}
	return parts
}

var accents = strings.NewReplacer("à", "a", "â", "a", "ä", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
	"î", "i", "ï", "i", "ô", "o", "ö", "o", "û", "u", "ü", "u", "ç", "c", "’", "'")

// abbrev: Abkürzungen der NS-Liste ausschreiben, bevor „/“ zweisprachige Teile trennt.
var abbrev = strings.NewReplacer(" a/d ", " aan den ", " a/h ", " aan het ")

// NormName: Name zum Vergleichen – ohne Groß-/Kleinschreibung und Akzente, Bindestrich wie Leerzeichen,
// „ij“ wie „y“ (Randwyck/Randwijck) und die Abkürzungen der NS-Liste („a/d“, „v“, „St.“) ausgeschrieben.
func NormName(s string) string {
	s = abbrev.Replace(" " + strings.ToLower(s) + " ")
	s = strings.ReplaceAll(accents.Replace(s), "-", " ")
	words := strings.Fields(s)
	for i, w := range words {
		switch w {
		case "v", "v.":
			w = "van"
		case "st.", "st":
			w = "sint"
		}
		words[i] = strings.ReplaceAll(w, "ij", "y")
	}
	return strings.Join(words, " ")
}
