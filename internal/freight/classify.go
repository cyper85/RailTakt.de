package freight

import (
	"regexp"
	"strings"
)

// Category ist eine Kundenart mit den Waren, die sie versendet und empfängt.
type Category struct {
	ID       string
	Label    string // für Namen unbenannter Kunden, z. B. "Steinbruch"
	Produces []string
	Consumes []string
	match    *regexp.Regexp
}

// Generic ist der Kunde, bei dem nichts Genaueres erkennbar ist.
const Generic = "gewerbe"

// Die Regeln werden der Reihe nach geprüft; die erste passende gewinnt. Geprüft wird der Text
// aus Name, Betreiber und den Tags industrial, product, resource, man_made, power, plant:source und
// landuse (siehe matchText). Ohne Verarbeitungsketten: Wer etwas empfängt, braucht es
// einfach (später sollen gelieferte Waren neue erzeugen).
var categories = []Category{
	{ID: "raffinerie", Label: "Raffinerie", Produces: []string{"oel", "chemie"},
		match: re(`raffinerie|refinery`)},
	{ID: "kohle", Label: "Tagebau", Produces: []string{"kohle"},
		match: re(`mibrag|kohle|tagebau|\bcoal|lignite|brikett`)},
	{ID: "zement", Label: "Zementwerk", Produces: []string{"zement"}, Consumes: []string{"kohle"},
		match: re(`zement|cement|kalkwerk|\blime\b`)},
	{ID: "steine", Label: "Steinbruch", Produces: []string{"kies"},
		match: re(`kies|\bsand\b|sandwerk|steinbruch|schotter|basalt|hartstein|granit|porphyr|gips|knauf|quarry`)},
	{ID: "baustoff", Label: "Betonwerk", Consumes: []string{"zement", "kies"},
		match: re(`beton|concrete|fertigteil|asphalt|baustoff`)},
	{ID: "stahl", Label: "Stahlwerk", Produces: []string{"stahl"}, Consumes: []string{"schrott"},
		match: re(`stahlwerk|steel|hütte|walzwerk|stahl`)},
	{ID: "schrott", Label: "Recyclinghof", Produces: []string{"schrott"},
		match: re(`schrott|scrap|recycling|entsorgung|wertstoff|rohstoffverwertung`)},
	{ID: "metall", Label: "Metallwerk", Produces: []string{"stueckgut"}, Consumes: []string{"stahl"},
		match: re(`metall|draht|guss|kme|alumin|maschinenbau|pressen`)},
	{ID: "papier", Label: "Papierfabrik", Produces: []string{"papier"}, Consumes: []string{"holz", "chemie"},
		match: re(`zellstoff|papier|pappe|paper|pulp`)},
	{ID: "holz", Label: "Sägewerk", Produces: []string{"holz"},
		match: re(`holz|säge|sawmill|timber|palette|\bwood`)},
	{ID: "kali", Label: "Kaliwerk", Produces: []string{"kali"},
		match: re(`k\+s|\bkali|\bsalz\b|salzwerk|saline|potash|\bsalt\b`)},
	{ID: "chemie", Label: "Chemiewerk", Produces: []string{"chemie"}, Consumes: []string{"oel"},
		match: re(`chemi|paraffin|olefin|\bdow\b|\bgas\b|natural_gas|kunststoff|plast`)},
	{ID: "kraftwerk", Label: "Kraftwerk", Consumes: []string{"kohle"},
		match: re(`kraftwerk|\bplant\b|\bhkw\b`)},
	{ID: "tanklager", Label: "Tanklager", Consumes: []string{"oel"},
		match: re(`tanklager|mineralöl|distillat|\boil\b|storage_tank|\btank`)},
	{ID: "muehle", Label: "Mühle", Produces: []string{"stueckgut"}, Consumes: []string{"getreide"},
		match: re(`mühle|\bmill\b|brennerei|stärke|starch|zucker|sugar|malz|brauerei|brewery`)},
	{ID: "agrar", Label: "Agrarsilo", Produces: []string{"getreide"}, Consumes: []string{"kali"},
		match: re(`silo|agrar|getreide|landhandel|baywa|raiffeisen|farmyard|grain`)},
	{ID: "auto", Label: "Autowerk", Produces: []string{"autos"}, Consumes: []string{"stahl", "container"},
		match: re(`opel|volkswagen|porsche|\bbmw\b|automobil|fahrzeugwerk|automotive`)},
	{ID: "logistik", Label: "Terminal", Produces: []string{"container"}, Consumes: []string{"container", "autos", "papier"},
		match: re(`\bgvz\b|terminal|container|logistik|umschlag|güterverkehrszentrum|spedition|kombi`)},
	{ID: "glas", Label: "Glaswerk", Produces: []string{"stueckgut"}, Consumes: []string{"kies"},
		match: re(`\bglas|glass`)},
	{ID: Generic, Label: "Gleisanschluss", Produces: []string{"stueckgut"}, Consumes: []string{"stueckgut"}},
}

// excluded: Anlagen, die zufällig an Gleisen liegen, aber keine Güter mit der Bahn bekommen.
var excluded = re(`solar|photovolt|\bwind|wasserkraft|hydro|umspann|substation`)

func re(s string) *regexp.Regexp { return regexp.MustCompile(s) }

var categoryByID = func() map[string]*Category {
	m := map[string]*Category{}
	for i := range categories {
		m[categories[i].ID] = &categories[i]
	}
	return m
}()

// CategoryByID liefert eine Kundenart (nil, wenn unbekannt).
func CategoryByID(id string) *Category { return categoryByID[id] }

// matchText baut den Text, an dem die Regeln geprüft werden (klein geschrieben).
func matchText(tags map[string]string) string {
	var parts []string
	for _, k := range []string{"name", "operator", "industrial", "product", "resource", "man_made", "power", "plant:source", "generator:source"} {
		if v := tags[k]; v != "" {
			parts = append(parts, v)
		}
	}
	if lu := tags["landuse"]; lu == "quarry" || lu == "farmyard" {
		parts = append(parts, lu)
	}
	return strings.ToLower(strings.Join(parts, " "))
}

// Classify ordnet eine Fläche einer Kundenart zu. ok = false: kein Güterkunde (z. B. Solarpark).
func Classify(tags map[string]string) (cat *Category, ok bool) {
	text := matchText(tags)
	if excluded.MatchString(text) {
		return nil, false
	}
	for i := range categories {
		c := &categories[i]
		if c.match != nil && c.match.MatchString(text) {
			return c, true
		}
	}
	return categoryByID[Generic], true
}
