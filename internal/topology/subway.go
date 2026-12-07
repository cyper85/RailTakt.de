package topology

// U-Bahn-Profil ergänzen: Nur ein Teil der U-Bahn-Gleise trägt loading_gauge oder einen bekannten
// Betreiber. Gleise ohne Profil übernehmen es von ihrer Umgebung: Zusammenhängende U-Bahn-Gleise
// ohne Profil bilden ein Stück; grenzt es nur an ein einziges Profil, gilt dieses. Grenzt es an
// mehrere (Berlin: Betriebsgleis zwischen Klein- und Großprofil) oder an keins, bleibt es unbekannt.

import "trainsimulator/internal/uf"

func (b *builder) propagateProfiles() {
	var unknown []*Path
	known := map[int64]map[string]bool{} // Knoten → Profile der angrenzenden Gleise
	for _, p := range b.net.Paths {
		if p.Attrs.Railway != "subway" {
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
			b.net.Stats["subway.profile_inferred"]++
		} else {
			b.net.Stats["subway.profile_unknown"]++
		}
	}
}
