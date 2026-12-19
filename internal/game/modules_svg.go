package game

import (
	"fmt"
	"strings"
)

// Draufsichten der Gelenkfahrzeug-Teile (frontend/public/units/<Image>_<teil>.svg), erzeugt aus
// den Familiendaten: go run ./cmd/unitsvg. Front rechts, 1 Einheit = 10 cm – wie die übrigen
// Grafiken. Mittel- und Endteile tragen rechts den Faltenbalg zum Teil davor.

type svgStyle struct {
	Body, Stripe, Stroke string
	Rail                 bool // Eisenbahn-Triebzug: helle Wagenkästen, farbige Kopfenden
}

var familyStyles = map[string]svgStyle{
	"kt4d":             {Body: "#c1121f", Stripe: "#f1e6c8", Stroke: "#334155"},
	"kt8d5":            {Body: "#c1121f", Stripe: "#f1e6c8", Stroke: "#334155"},
	"variobahn":        {Body: "#f8fafc", Stripe: "#2563eb", Stroke: "#334155"},
	"tina":             {Body: "#f8fafc", Stripe: "#16a34a", Stroke: "#334155"},
	"tango":            {Body: "#f8fafc", Stripe: "#ea580c", Stroke: "#334155"},
	"citadis":          {Body: "#e2e8f0", Stripe: "#475569", Stroke: "#334155"},
	"flexity":          {Body: "#facc15", Stripe: "#1f2937", Stroke: "#334155"},
	"citadis_akku":     {Body: "#e2e8f0", Stripe: "#16a34a", Stroke: "#334155"},
	"combino_duo":      {Body: "#f8fafc", Stripe: "#0f766e", Stroke: "#334155"},
	"avenio":           {Body: "#f8fafc", Stripe: "#0065ae", Stroke: "#334155"},
	"avenio_hes":       {Body: "#f8fafc", Stripe: "#059669", Stroke: "#334155"},
	"flexity2":         {Body: "#f8fafc", Stripe: "#6d28d9", Stroke: "#334155"},
	"flexity2_primove": {Body: "#f8fafc", Stripe: "#65a30d", Stroke: "#334155"},
	"citylink":         {Body: "#f8fafc", Stripe: "#dc2626", Stroke: "#334155"},
	"gt8_2s":           {Body: "#fde047", Stripe: "#b91c1c", Stroke: "#334155"},
	"vt_regio":         {Body: "#f3f4f6", Stripe: "#1e40af", Stroke: "#9ca3af", Rail: true},
	"et_regio":         {Body: "#f3f4f6", Stripe: "#c8102e", Stroke: "#9ca3af", Rail: true},
	"br612":            {Body: "#f3f4f6", Stripe: "#c8102e", Stroke: "#9ca3af", Rail: true},
	"talent2":          {Body: "#f3f4f6", Stripe: "#b91c1c", Stroke: "#9ca3af", Rail: true},
	"talent3":          {Body: "#f3f4f6", Stripe: "#7c3aed", Stroke: "#9ca3af", Rail: true},
	"mireo":            {Body: "#f3f4f6", Stripe: "#0e7490", Stroke: "#9ca3af", Rail: true},
	"mireo_b":          {Body: "#f3f4f6", Stripe: "#65a30d", Stroke: "#9ca3af", Rail: true},
	"kiss":             {Body: "#f3f4f6", Stripe: "#15803d", Stroke: "#9ca3af", Rail: true},
	"desiro_hc":        {Body: "#f3f4f6", Stripe: "#c8102e", Stroke: "#9ca3af", Rail: true},
	"coradia_max":      {Body: "#f3f4f6", Stripe: "#facc15", Stroke: "#9ca3af", Rail: true},
	"ddemu2":           {Body: "#f3f4f6", Stripe: "#0f766e", Stroke: "#9ca3af", Rail: true},
	"ice4":             {Body: "#f8fafc", Stripe: "#c8102e", Stroke: "#9ca3af", Rail: true},
	"frecciarossa":     {Body: "#c8102e", Stripe: "#374151", Stroke: "#7f1d1d", Rail: true},
	"e320":             {Body: "#f3f4f6", Stripe: "#1e3a8a", Stroke: "#9ca3af", Rail: true},
	"smile":            {Body: "#f3f4f6", Stripe: "#dc2626", Stroke: "#9ca3af", Rail: true},
	"tgvm":             {Body: "#e5e7eb", Stripe: "#7c2d12", Stroke: "#6b7280", Rail: true},
	"svt_goerlitz":     {Body: "#f1e6c8", Stripe: "#7f1d1d", Stroke: "#7f1d1d", Rail: true},
	"talgo230":         {Body: "#f8fafc", Stripe: "#c8102e", Stroke: "#9ca3af", Rail: true},
	"br481":            {Body: "#b91c1c", Stripe: "#d97706", Stroke: "#7f1d1d", Rail: true},
	"br483":            {Body: "#b91c1c", Stripe: "#facc15", Stroke: "#7f1d1d", Rail: true},
	"br474":            {Body: "#f3f4f6", Stripe: "#c8102e", Stroke: "#9ca3af", Rail: true},
	"br490":            {Body: "#f3f4f6", Stripe: "#e11d48", Stroke: "#9ca3af", Rail: true},
	"c2":               {Body: "#e5e7eb", Stripe: "#0065ae", Stroke: "#6b7280", Rail: true},
	"g1":               {Body: "#f1f5f9", Stripe: "#e2001a", Stroke: "#6b7280", Rail: true},
	"bvg_j":            {Body: "#facc15", Stripe: "#1f2937", Stroke: "#a16207", Rail: true},
	"bvg_jk":           {Body: "#facc15", Stripe: "#1f2937", Stroke: "#a16207", Rail: true},
	"dt5":              {Body: "#e5e7eb", Stripe: "#c8102e", Stroke: "#6b7280", Rail: true},
	"mf19":             {Body: "#f8fafc", Stripe: "#00a88f", Stroke: "#6b7280", Rail: true},
	"wsw_gtw15":        {Body: "#5bb5e5", Stripe: "#ffffff", Stroke: "#1e4f73"},
	"wsw_gtw72":        {Body: "#ea7a24", Stripe: "#e5e7eb", Stroke: "#7c2d12"},
}

// ModuleSVGs liefert Dateiname → Inhalt für alle Teile mit eigener Grafik.
func ModuleSVGs() map[string]string {
	out := map[string]string{}
	for _, f := range artFamilies {
		st, ok := familyStyles[f.ID]
		if !ok {
			continue // z. B. G4-65: vorhandene Grafiken
		}
		for _, u := range familyUnits() {
			if u.Coupling == f.ID {
				out[u.Image+".svg"] = moduleSVG(f, st, u)
			}
		}
	}
	return out
}

func moduleSVG(f artFamily, st svgStyle, u UnitType) string {
	w, h := u.LengthM*10, u.WidthM*10
	cabFront := u.Part == PartHead && u.FrontCab()
	cabRear := u.Part == PartTail && u.CabEnds == ""
	jointFront := u.Part != PartHead // Faltenbalg rechts zum Teil davor
	var b strings.Builder
	part := map[string]string{PartHead: "Kopfteil", PartMid: "Mittelteil", PartTail: "Endteil"}[u.Part]
	if cabRear {
		part += " mit Führerstand"
	}
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %.0f %.0f" width="%.0f" height="%.0f">`+"\n", w, h, w, h)
	fmt.Fprintf(&b, "  <title>%s – %s, Draufsicht (Front rechts, 1 Einheit = 10 cm)</title>\n", f.Name, part)
	x0, x1 := 1.0, w-1
	if jointFront {
		x1 = w - 2 // Platz für den Balg
	}
	rx := 1.0
	if cabFront || cabRear {
		rx = 5
	}
	if st.Rail {
		rx = 3
		if cabFront || cabRear {
			rx = 8
		}
	}
	fmt.Fprintf(&b, `  <rect x="%.1f" y="1" width="%.1f" height="%.1f" rx="%.0f" fill="%s" stroke="%s" stroke-width="1.2"/>`+"\n",
		x0, x1-x0, h-2, rx, st.Body, st.Stroke)
	if st.Rail {
		// farbige Kopfenden, Fensterband
		if cabFront {
			fmt.Fprintf(&b, `  <rect x="%.1f" y="1" width="28" height="%.1f" rx="8" fill="%s"/>`+"\n", x1-28, h-2, st.Stripe)
		}
		if cabRear {
			fmt.Fprintf(&b, `  <rect x="%.1f" y="1" width="28" height="%.1f" rx="8" fill="%s"/>`+"\n", x0, h-2, st.Stripe)
		}
		l, r := x0+6, x1-6
		if cabFront {
			r = x1 - 32
		}
		if cabRear {
			l = x0 + 32
		}
		fmt.Fprintf(&b, `  <rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" rx="2" fill="#d1d5db"/>`+"\n", l, h/2-6, r-l, 12.0)
	} else {
		fmt.Fprintf(&b, `  <rect x="%.1f" y="%.1f" width="%.1f" height="4" fill="%s"/>`+"\n", x0+3, h/2-2, x1-x0-6, st.Stripe)
		// Frontscheiben
		if cabFront {
			fmt.Fprintf(&b, `  <rect x="%.1f" y="4" width="4" height="%.1f" rx="1.5" fill="#0f172a"/>`+"\n", x1-5, h-8)
		}
		if cabRear {
			fmt.Fprintf(&b, `  <rect x="%.1f" y="4" width="4" height="%.1f" rx="1.5" fill="#0f172a"/>`+"\n", x0+1, h-8)
		}
	}
	if jointFront {
		fmt.Fprintf(&b, `  <rect x="%.1f" y="4" width="3" height="%.1f" fill="#1f2937"/>`+"\n", w-3, h-8)
	}
	// Auf dem Kopfteil: Fahrzeuge am Fahrdraht tragen einen Stromabnehmer (Draufsicht: Rahmen mit
	// Schleifleiste quer), Fahrzeuge ohne (Diesel) einen Pfeil in Fahrtrichtung. Reine
	// Stromschienen-Fahrzeuge (U-Bahn, S-Bahn Berlin/Hamburg) haben keinen Stromabnehmer auf dem Dach.
	if u.Part == PartHead {
		c := w / 2
		switch {
		case hasPantograph(f):
			fmt.Fprintf(&b, `  <g stroke="#374151" stroke-width="1.4" fill="none"><rect x="%.1f" y="6" width="12" height="%.1f"/><line x1="%.1f" y1="4" x2="%.1f" y2="%.1f"/></g>`+"\n",
				c-6, h-12, c, c, h-4)
		case cabFront && !thirdRailOnly(f) && f.Mode != ModeMonorail:
			fmt.Fprintf(&b, `  <g stroke="#374151" stroke-width="1.4" fill="none"><path d="M%.0f %.0f L%.0f %.0f L%.0f %.0f"/></g>`+"\n",
				c-5, h/2-6, c+5, h/2, c-5, h/2+6)
		}
	}
	b.WriteString("</svg>\n")
	return b.String()
}

// thirdRailOnly: Bezieht die Familie Strom nur aus einer Stromschiene (kein Fahrdraht)?
func thirdRailOnly(f artFamily) bool {
	if f.Systems == "" {
		return false
	}
	for _, sys := range strings.Split(f.Systems, ";") {
		if !strings.HasPrefix(sys, "rail_") {
			return false
		}
	}
	return true
}

// hasPantograph: Nimmt die Familie Strom aus dem Fahrdraht ab (elektrisch, Akku, Zweikraft – außer
// reinen Stromschienen-Fahrzeugen und Wagenzügen, deren Lok das übernimmt)?
func hasPantograph(f artFamily) bool {
	if f.Mode == ModeMonorail {
		return false // Schwebebahn: Strom aus der Stromschiene am Träger
	}
	switch f.Traction {
	case "electric", "battery", "dual":
		return !f.Hauled && !thirdRailOnly(f)
	}
	return false
}
