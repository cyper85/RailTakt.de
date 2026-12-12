package game

import (
	"fmt"

	"trainsimulator/internal/network"
)

// Zugsicherung an Bord (UnitType.Signal). Jedes Eisenbahnfahrzeug mit Führerstand oder Antrieb hat PZB;
// LZB und ETCS kommen dazu. Ein Zug hat, was alle seine Fahrzeuge mit Führerstand bzw. Antrieb haben
// (Wendezug: Lok und Steuerwagen). ETCS nutzt er nur mit der Freischaltung ETCS (Train.ETCS) – ohne fährt
// ein ETCS-Fahrzeug wie eines mit LZB (Bestandsschutz für Railjet, ICE & Co. auf LZB-Strecken).
const (
	SignalLZB  = "lzb"
	SignalETCS = "etcs"
)

func signalRank(s string) int {
	switch s {
	case SignalETCS:
		return 2
	case SignalLZB:
		return 1
	}
	return 0
}

// Signals: Zugsicherung des Zuges (network.SigPZB, SigLZB, SigETCS).
func (t Train) Signals() uint8 {
	rank, any := 2, false
	for _, u := range t.Units {
		if u.Kind == KindCar {
			continue
		}
		any = true
		rank = min(rank, signalRank(u.Signal))
	}
	if !any {
		return network.SigPZB
	}
	s := network.SigPZB
	if rank >= 1 {
		s |= network.SigLZB
	}
	if rank >= 2 && t.ETCS {
		s |= network.SigETCS
	}
	return s
}

// CabSignalled: Fährt der Zug auf diesem Gleis mit Führerraumsignalisierung (LZB oder ETCS) – darf er
// also schneller als 160 km/h?
func (t Train) CabSignalled(p *network.Path) bool {
	return p.SignalSet()&t.Signals()&(network.SigLZB|network.SigETCS) != 0
}

// signalFit: Darf der Zug auf das Gleis? Nur-ETCS-Strecken brauchen ETCS an Bord und die Freischaltung.
func (t Train) signalFit(p *network.Path) error {
	if !p.ETCSOnly() || t.Signals()&network.SigETCS != 0 {
		return nil
	}
	where := nameSuffix(p.Name)
	if t.hasETCSOnBoard() {
		return fmt.Errorf("Die Strecke%s ist nur mit ETCS befahrbar – dafür braucht es die Freischaltung ETCS", where)
	}
	return fmt.Errorf("Die Strecke%s ist nur mit ETCS befahrbar – der Zug hat kein ETCS an Bord", where)
}

func (t Train) hasETCSOnBoard() bool {
	t.ETCS = true
	return t.Signals()&network.SigETCS != 0
}
