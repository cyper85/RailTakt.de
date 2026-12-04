package main

import "testing"

func TestBaseName(t *testing.T) {
	for in, want := range map[string]string{
		"Talent 7": "Talent", "BR 642 12": "BR 642", "Saalfeld": "Saalfeld", "RE 1 Flirt": "RE 1 Flirt", "Zug": "Zug",
	} {
		if got := baseName(in); got != want {
			t.Errorf("baseName(%q) = %q, erwartet %q", in, got, want)
		}
	}
}
