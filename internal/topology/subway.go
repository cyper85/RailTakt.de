package topology

// U-Bahn-Profil bzw. Schwebebahn-System ergänzen: Nur ein Teil der Gleise trägt loading_gauge, einen
// bekannten Betreiber oder (Schwebebahn) Name und Stromangaben. Gleise ohne Profil übernehmen es von
// ihrer Umgebung: Zusammenhängende Gleise derselben Art ohne Profil bilden ein Stück; grenzt es nur an
// ein einziges Profil, gilt dieses. Grenzt es an mehrere (Berlin: Betriebsgleis zwischen Klein- und
// Großprofil) oder an keins, bleibt es unbekannt – auf einer Schwebebahn fährt dann kein Fahrzeug.

import (
	"fmt"

	"trainsimulator/internal/uf"
)

func (b *builder) propagateProfiles() {
	b.propagateProfilesOf("subway")
	b.propagateProfilesOf("monorail")
}

func (b *builder) propagateProfilesOf(railway string) {
	var unknown []*Path
	known := map[int64]map[string]bool{} // Knoten → Profile der angrenzenden Gleise
	for _, p := range b.net.Paths {
		if p.Attrs.Railway != railway {
			continue
		}
		if p.Attrs.Profile == "" {
			unknown = append(unknown, p)
			continue
		}
		for _, n := range []int64{p.From, p.To} {
			if known[n] == nil {
				known[n] = map[string]bool{}
			}
			known[n][p.Attrs.Profile] = true
		}
	}
	set := uf.New[int64]()
	for _, p := range unknown {
		set.Add(p.From)
		set.Add(p.To)
		set.Union(p.From, p.To)
	}
	profiles := map[int64]map[string]bool{} // Stück → angrenzende Profile
	for _, n := range set.Elements() {
		r := set.Find(n)
		for prof := range known[n] {
			if profiles[r] == nil {
				profiles[r] = map[string]bool{}
			}
			profiles[r][prof] = true
		}
	}
	for _, p := range unknown {
		if ps := profiles[set.Find(p.From)]; len(ps) == 1 {
			for prof := range ps {
				p.Attrs.Profile = prof
			}
			b.net.Stats[railway+".profile_inferred"]++
		} else {
			b.net.Stats[railway+".profile_unknown"]++
		}
		if railway == "monorail" && len(p.WayIDs) > 0 && len(p.Points) > 0 {
			// Schwebebahn: Das System folgt aus Name, Betreiber und Strom – fehlt das am Gleis, ist es in
			// OSM nachzutragen (Inspektor). Ohne System fährt dort kein Fahrzeug.
			if p.Attrs.Profile == "" {
				b.issue("monorail_system_unknown", "Schwebebahn ohne erkennbares System (Name, Betreiber oder electrified/voltage/frequency fehlen) – hier fährt kein Fahrzeug",
					"way", p.WayIDs[0], p.Points[0])
			} else {
				b.issue("monorail_system_inferred", fmt.Sprintf("Schwebebahn ohne eigene Angaben (Name, Betreiber, Strom) – System %s vom angrenzenden Gleis übernommen", p.Attrs.Profile),
					"way", p.WayIDs[0], p.Points[0])
			}
		}
	}
}
