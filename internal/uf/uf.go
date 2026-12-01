// Package uf: Union-Find (disjunkte Mengen) für Zusammenhangskomponenten – Güternetze,
// Bahnhofsbereiche, Umsteigeknoten, Standseilbahnen, Güter-Verbünde.
package uf

// Sets fasst Elemente zu Gruppen zusammen. Unbekannte Elemente bilden beim ersten Find eine eigene Gruppe.
type Sets[T comparable] struct {
	parent map[T]T
	less   func(a, b T) bool // nil: Union hängt a unter b; sonst gewinnt die kleinere Wurzel
}

// New: Union(a, b) hängt die Gruppe von a unter die von b.
func New[T comparable]() *Sets[T] { return &Sets[T]{parent: map[T]T{}} }

// NewOrdered: Bei Union gewinnt die kleinere Wurzel (nach less) – reproduzierbare Repräsentanten.
func NewOrdered[T comparable](less func(a, b T) bool) *Sets[T] {
	return &Sets[T]{parent: map[T]T{}, less: less}
}

// Add nimmt x als eigene Gruppe auf (falls noch unbekannt).
func (s *Sets[T]) Add(x T) {
	if _, ok := s.parent[x]; !ok {
		s.parent[x] = x
	}
}

// Has: Ist x bekannt?
func (s *Sets[T]) Has(x T) bool {
	_, ok := s.parent[x]
	return ok
}

// Find liefert den Repräsentanten der Gruppe von x (mit Pfadhalbierung).
func (s *Sets[T]) Find(x T) T {
	s.Add(x)
	for s.parent[x] != x {
		s.parent[x] = s.parent[s.parent[x]]
		x = s.parent[x]
	}
	return x
}

// Union vereinigt die Gruppen von a und b.
func (s *Sets[T]) Union(a, b T) {
	ra, rb := s.Find(a), s.Find(b)
	if ra == rb {
		return
	}
	if s.less != nil && s.less(rb, ra) {
		ra, rb = rb, ra
	}
	if s.less != nil {
		s.parent[rb] = ra // kleinere Wurzel bleibt
	} else {
		s.parent[ra] = rb
	}
}

// Elements liefert alle bekannten Elemente (ungeordnet).
func (s *Sets[T]) Elements() []T {
	out := make([]T, 0, len(s.parent))
	for x := range s.parent {
		out = append(out, x)
	}
	return out
}
