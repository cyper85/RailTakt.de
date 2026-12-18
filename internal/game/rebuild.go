package game

import (
	"slices"
	"strings"
)

// PartsFeeShare: Pauschale Werkstattgebühr beim Umbau eines Gelenkfahrzeugs (Teile dazu oder
// heraus, Endteil getauscht) – Anteil am Neupreis des umgebauten Fahrzeugs. Dazu kommen wie bei
// jedem Umbau die neuen Teile zum Neupreis, ausgebaute bringen den Restwert (RebuildCost).
const PartsFeeShare = 0.05

// PartsRebuild: Welche Gelenkfahrzeuge ändert ein Umbau? Fahrzeuge, die in alt und neu gleich
// zusammengesetzt sind, gelten als unverändert – auch umsortiert. Je Familie werden die übrigen alten
// und neuen paarweise als Umbau gezählt; was darüber hinaus dazukommt oder wegfällt, ist ganz
// an- bzw. abgekuppelt. Ergebnis: umgebaute Fahrzeuge (neue Zusammenstellung, je eines).
func PartsRebuild(old, new []string) [][]string {
	oldV, newV := articulatedVehicles(old), articulatedVehicles(new)
	var out [][]string
	for fam, nv := range newV {
		ov := oldV[fam]
		var restNew [][]string
		for _, v := range nv {
			if i := slices.IndexFunc(ov, func(o []string) bool { return slices.Equal(o, v) }); i >= 0 {
				ov = slices.Delete(ov, i, i+1)
				continue
			}
			restNew = append(restNew, v)
		}
		out = append(out, restNew[:min(len(restNew), len(ov))]...)
	}
	slices.SortFunc(out, func(a, b []string) int { return strings.Compare(strings.Join(a, ","), strings.Join(b, ",")) })
	return out
}

// PartsFee: Werkstattgebühr für die umgebauten Fahrzeuge (PartsRebuild).
func PartsFee(rebuilt [][]string) Cents {
	var sum Cents
	for _, v := range rebuilt {
		sum += Cents(float64(UnitsPrice(v)) * PartsFeeShare)
	}
	return sum
}

// articulatedVehicles: Gelenkfahrzeuge eines Zuges (Teile-IDs) je Familie, in Zugreihenfolge.
func articulatedVehicles(ids []string) map[string][][]string {
	units := make([]UnitType, 0, len(ids))
	for _, id := range ids {
		u, ok := UnitByID(id)
		if !ok {
			u = UnitType{ID: id}
		}
		units = append(units, u)
	}
	out := map[string][][]string{}
	for _, s := range vehicleSpans(units) {
		if units[s[0]].Part != PartHead {
			continue
		}
		out[units[s[0]].Coupling] = append(out[units[s[0]].Coupling], ids[s[0]:s[1]])
	}
	return out
}

// FamilyInfo: was der Editor über eine Gelenkfahrzeug-Familie wissen muss (Umbau mit Teilen).
type FamilyInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	NameEn   string `json:"name_en,omitempty"`
	Sections []int  `json:"sections"`           // reale Teilzahlen
	Head     string `json:"head"`               // Teile-IDs
	Mid      string `json:"mid,omitempty"`      // fehlt, wenn es nur zweiteilige gibt
	Tail     string `json:"tail,omitempty"`     // Endteil ohne Führerstand (Einrichtung)
	TailCab  string `json:"tail_cab,omitempty"` // Endteil mit Führerstand (Zweirichtung)
}

// Families: alle Gelenkfahrzeug-Familien für den Editor.
func Families() []FamilyInfo {
	var out []FamilyInfo
	for _, f := range artFamilies {
		fi := FamilyInfo{ID: f.ID, Name: f.Name, Sections: f.Sections, Head: f.partID(PartHead, false)}
		if en := f.nameEn(); en != f.Name {
			fi.NameEn = en
		}
		if slices.ContainsFunc(f.Sections, func(n int) bool { return n > 2 }) {
			fi.Mid = f.partID(PartMid, false)
		}
		if f.hasNoCabTail() {
			fi.Tail = f.partID(PartTail, false)
		}
		if f.hasCabTail() {
			fi.TailCab = f.partID(PartTail, true)
		}
		out = append(out, fi)
	}
	return out
}
