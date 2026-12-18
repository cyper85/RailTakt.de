// Package msg: Meldungen an Spieler als Code mit Parametern statt fertiger Sätze.
//
// Der Text steht im Wörterbuch des Frontends (frontend/src/i18n/de.ts, en.ts) unter dem Code; das
// Frontend setzt die Parameter ein und formatiert Zahlen, Geld und Dauer in der Spielersprache.
// So gehen Meldungen als JSON über die Leitung: {"code": "err.vehicleBusy", "params": {"name": "Zug 3"}}.
//
// Parameterwerte: Text (Eigennamen, unverändert), Zahl, Eur (Cent), Min (Dauer in Minuten), Clock
// (Spielzeit), List (Aufzählung), Dec (Dezimalzahl mit fester Stellenzahl) oder wieder eine Meldung (z. B. der Grund hinter einem
// Doppelpunkt). Ein gewöhnlicher error als Parameter wird zu seinem Text (technische Fehler).
package msg

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Msg ist eine Meldung; als error verwendbar.
type Msg struct {
	Code   string
	Params map[string]any
}

// New baut eine Meldung aus Code und Paaren Name, Wert: New("err.busy", "name", v.Name).
func New(code string, kv ...any) *Msg {
	m := &Msg{Code: code}
	if len(kv)%2 != 0 {
		panic("msg.New: ungerade Zahl an Parametern für " + code)
	}
	for i := 0; i < len(kv); i += 2 {
		k, ok := kv[i].(string)
		if !ok {
			panic(fmt.Sprintf("msg.New: Parametername %v ist kein Text (%s)", kv[i], code))
		}
		if m.Params == nil {
			m.Params = map[string]any{}
		}
		m.Params[k] = kv[i+1]
	}
	return m
}

// Error: Code und Parameter, für Protokolle und Tests (Spieler sehen den Text aus dem Wörterbuch).
func (m *Msg) Error() string {
	if len(m.Params) == 0 {
		return m.Code
	}
	keys := make([]string, 0, len(m.Params))
	for k := range m.Params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%s=%v", k, m.Params[k])
	}
	return m.Code + "{" + strings.Join(parts, ", ") + "}"
}

// Eur: Geldbetrag in Cent (das Frontend formatiert ihn in der Spielersprache).
type Eur int64

// Min: Dauer in Minuten („1 h 20 min“).
type Min int

// Clock: Spielzeit (Spielsekunden seit Spielbeginn) als Wochentag und Uhrzeit („Mo 07:30“).
type Clock float64

// List: Aufzählung („Teil A, Teil B“); die Einträge sind selbst Parameterwerte.
type List []any

// Dec: Dezimalzahl mit D Nachkommastellen.
type Dec struct {
	V float64
	D int
}

func (e Eur) String() string   { return fmt.Sprintf("%d ct", int64(e)) }
func (m Min) String() string   { return fmt.Sprintf("%d min", int(m)) }
func (d Dec) String() string   { return fmt.Sprintf("%.*f", d.D, d.V) }
func (c Clock) String() string { return fmt.Sprintf("t=%.0f", float64(c)) }

// wire ist die JSON-Form einer Meldung.
type wire struct {
	Code   string         `json:"code"`
	Params map[string]any `json:"params,omitempty"`
}

func (m *Msg) MarshalJSON() ([]byte, error) {
	w := wire{Code: m.Code}
	if len(m.Params) > 0 {
		w.Params = make(map[string]any, len(m.Params))
		for k, v := range m.Params {
			w.Params[k] = param(v)
		}
	}
	return json.Marshal(w)
}

// UnmarshalJSON liest eine gespeicherte Meldung zurück (Parameter bleiben in ihrer JSON-Form).
func (m *Msg) UnmarshalJSON(b []byte) error {
	var w wire
	if err := json.Unmarshal(b, &w); err != nil {
		return err
	}
	m.Code, m.Params = w.Code, w.Params
	return nil
}

func param(v any) any {
	switch x := v.(type) {
	case Eur:
		return map[string]int64{"eur": int64(x)}
	case Min:
		return map[string]int{"hm": int(x)}
	case Dec:
		return map[string]any{"dec": x.V, "d": x.D}
	case Clock:
		return map[string]float64{"gt": float64(x)}
	case List:
		items := make([]any, len(x))
		for i, v := range x {
			items[i] = param(v)
		}
		return map[string]any{"list": items}
	case *Msg:
		return x
	case error:
		var m *Msg
		if errors.As(x, &m) {
			return m
		}
		return x.Error()
	}
	return v
}

// From: die Meldung in err (auch eingewickelt) oder nil.
func From(err error) *Msg {
	var m *Msg
	if errors.As(err, &m) {
		return m
	}
	return nil
}

// Of: die Meldung in err; ein gewöhnlicher Fehler wird zu „err.text“ mit seinem Text.
func Of(err error) *Msg {
	if m := From(err); m != nil {
		return m
	}
	return New("err.text", "text", err.Error())
}

// JSON: Meldung als JSON-Text zum Speichern (z. B. game.ledger.msg).
func JSON(m *Msg) string {
	b, _ := json.Marshal(m)
	return string(b)
}

// Parse liest eine gespeicherte Meldung (JSON aus JSON); alter Klartext wird zu „err.text“, "" zu nil.
func Parse(s string) *Msg {
	if s == "" {
		return nil
	}
	if strings.HasPrefix(s, "{") {
		var m Msg
		if json.Unmarshal([]byte(s), &m) == nil && m.Code != "" {
			return &m
		}
	}
	return New("err.text", "text", s)
}

// Store: Meldung als Text zum Speichern in einer Textspalte (nil = "").
func Store(m *Msg) string {
	if m == nil {
		return ""
	}
	return JSON(m)
}
