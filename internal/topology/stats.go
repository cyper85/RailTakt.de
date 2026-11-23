package topology

import "math"

// computeStats zählt, was beim Import entstanden ist. Die Schlüssel sind bewusst
// sprechend, damit man die Statistik direkt lesen kann.
func (b *builder) computeStats() {
	s := b.net.Stats
	for _, n := range b.net.Nodes {
		s["nodes."+string(n.Kind)]++
		if n.Kind == KindSwitch {
			if n.Tagged {
				s["switches.tagged"]++
			} else {
				s["switches.implicit"]++
			}
		}
	}
	km := make(map[string]float64)
	for _, p := range b.net.Paths {
		s["paths."+p.Attrs.Railway]++
		key := p.Attrs.Railway
		if p.Attrs.Service != "" {
			key += "." + p.Attrs.Service
		}
		km[key] += p.Length / 1000
	}
	for k, v := range km {
		s["track_km."+k] = int(math.Round(v))
	}
	s["transitions"] = len(b.net.Transitions)
	s["stations"] = len(b.net.Stations)
	for _, st := range b.net.Stations {
		s["stations."+st.Mode]++
	}
	withStop := make(map[int]bool)
	for _, sp := range b.net.Stops {
		s["stops."+sp.Source]++
		withStop[sp.Station] = true
	}
	s["stations.with_stop"] = len(withStop)
	for _, sig := range b.net.Signals {
		s["signals."+sig.Source+"."+sig.Type]++
	}
	s["zones"] = len(b.net.Zones)
	for _, z := range b.net.Zones {
		s["zones.ports"] += len(z.Ports)
		s["zones.switches"] += z.Switches
		s["zones.with_stop"] += min(z.Stops, 1)
	}
	for k, v := range b.issueCount {
		s["issues."+k] = v
	}
}
