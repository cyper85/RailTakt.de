package topology

import (
	"strings"

	"trainsimulator/internal/geo"
)

const (
	virtualSwitchOffset = 50.0  // virtuelles Signal so viele Meter vor der Weiche (hinter dem Grenzzeichen)
	virtualStopOffset   = 5.0   // virtuelles Ausfahrsignal so viele Meter hinter der Halteposition
	realSwitchSearch    = 400.0 // echtes Hauptsignal in diesem Abstand vor der Weiche ersetzt das virtuelle
	realStopSearch      = 300.0 // echtes Ausfahrsignal in diesem Abstand hinter der Halteposition
)

// signalType leitet die Signalart aus den OpenRailwayMap-Tags ab.
func signalType(t map[string]string) (typ string, block bool) {
	switch {
	case t["railway:signal:combined"] != "":
		return "combined", true
	case t["railway:signal:main"] != "":
		return "main", true
	case t["railway:signal:distant"] != "":
		return "distant", false
	case t["railway:signal:minor"] != "" || t["railway:signal:shunting"] != "":
		return "shunting", false
	}
	for k := range t {
		if strings.HasPrefix(k, "railway:signal:") {
			return "other", false
		}
	}
	return "unknown", false
}

// buildSignals übernimmt die OSM-Signale und ergänzt virtuelle Blocksignale.
func (b *builder) buildSignals() {
	b.buildOSMSignals()
	b.signalsByPath = make(map[int][]*Signal)
	for _, s := range b.net.Signals {
		b.signalsByPath[s.Path] = append(b.signalsByPath[s.Path], s)
	}
	for _, p := range b.net.Paths {
		if p.Attrs.Railway == "tram" {
			continue // Straßenbahn fährt auf Sicht – keine virtuellen Blocksignale
		}
		from, to := b.net.Nodes[p.From], b.net.Nodes[p.To]

		// Vor Weichen und Kreuzungen, jeweils in Fahrtrichtung auf den Knoten zu.
		if isSwitchLike(to.Kind) {
			off := max(p.Length-virtualSwitchOffset, p.Length/2)
			if !b.hasBlockSignal(p, +1, p.Length-realSwitchSearch, p.Length) {
				b.addVirtual(p, off, +1)
			}
		}
		if isSwitchLike(from.Kind) {
			off := min(virtualSwitchOffset, p.Length/2)
			if !b.hasBlockSignal(p, -1, 0, realSwitchSearch) {
				b.addVirtual(p, off, -1)
			}
		}

		// Ausfahrsignale hinter Haltepositionen, in beide Richtungen.
		if b.passengerStop(p.From) {
			off := min(virtualStopOffset, p.Length/2)
			if !b.hasBlockSignal(p, +1, 0, realStopSearch) {
				b.addVirtual(p, off, +1)
			}
		}
		if b.passengerStop(p.To) {
			off := max(p.Length-virtualStopOffset, p.Length/2)
			if !b.hasBlockSignal(p, -1, p.Length-realStopSearch, p.Length) {
				b.addVirtual(p, off, -1)
			}
		}
	}
}

func isSwitchLike(k NodeKind) bool {
	return k == KindSwitch || k == KindCrossing || k == KindSlip
}

// buildOSMSignals legt für jedes railway=signal auf einem Gleis ein Signal an.
func (b *builder) buildOSMSignals() {
	done := make(map[int64]bool)
	for _, p := range b.net.Paths {
		for i, id := range p.NodeIDs {
			n := b.data.Nodes[id]
			if n.Tags["railway"] != "signal" || done[id] {
				continue
			}
			done[id] = true

			// Richtung relativ zum OSM-Way → relativ zum Pfad umrechnen.
			seg := min(i, len(p.segForward)-1)
			wayForward := p.segForward[seg]
			typ, block := signalType(n.Tags)
			var dirs []int
			switch n.Tags["railway:signal:direction"] {
			case "backward":
				dirs = []int{-1}
			case "both":
				dirs = []int{+1, -1}
			default: // "forward" oder nicht angegeben
				dirs = []int{+1}
			}
			for _, d := range dirs {
				if !wayForward {
					d = -d
				}
				b.net.Signals = append(b.net.Signals, &Signal{
					ID: len(b.net.Signals) + 1, Path: p.ID, Offset: p.Cum[i], Direction: d,
					Source: "osm", Block: block, Type: typ, Ref: n.Tags["ref"], OSMID: id, Point: n.Point,
				})
			}
		}
	}
	for id, n := range b.data.Nodes {
		if n.Tags["railway"] == "signal" && b.onTrack[id] && !done[id] {
			b.issueCount["signal_unplaced"]++
		}
	}
}

func (b *builder) hasBlockSignal(p *Path, dir int, fromOff, toOff float64) bool {
	for _, s := range b.signalsByPath[p.ID] {
		if s.Direction == dir && s.Block && s.Offset >= fromOff && s.Offset <= toOff {
			return true
		}
	}
	return false
}

func (b *builder) addVirtual(p *Path, offset float64, dir int) {
	b.net.Signals = append(b.net.Signals, &Signal{
		ID: len(b.net.Signals) + 1, Path: p.ID, Offset: offset, Direction: dir,
		Source: "virtual", Block: true, Type: "virtual", Point: geo.PointAlong(p.Points, offset),
	})
}
