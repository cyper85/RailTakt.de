package uf

import "testing"

func TestSets(t *testing.T) {
	s := NewOrdered(func(a, b int) bool { return a < b })
	s.Union(5, 3)
	s.Union(3, 9)
	s.Add(7)
	if s.Find(9) != 3 || s.Find(5) != 3 {
		t.Errorf("kleinste Wurzel erwartet: Find(9)=%d, Find(5)=%d", s.Find(9), s.Find(5))
	}
	if s.Find(7) != 7 || len(s.Elements()) != 4 {
		t.Errorf("einzelnes Element: Find(7)=%d, %d Elemente", s.Find(7), len(s.Elements()))
	}
	d := New[string]()
	d.Union("a", "b")
	if d.Find("a") != "b" || !d.Has("a") || d.Has("x") {
		t.Errorf("Union(a, b) hängt a unter b: Find(a)=%q", d.Find("a"))
	}
}
