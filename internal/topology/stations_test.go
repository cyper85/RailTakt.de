package topology

import "testing"

func TestTrackRef(t *testing.T) {
	cases := []struct {
		tags map[string]string
		want string
	}{
		{map[string]string{"local_ref": "1"}, "1"},
		{map[string]string{"railway:track_ref": "3", "local_ref": "1", "ref": "9"}, "3"},
		{map[string]string{"ref": "2"}, "2"},      // Jena West: Gleis in ref
		{map[string]string{"ref": "12a"}, "12a"},  // mit Buchstabe
		{map[string]string{"ref": "RB 22"}, ""},   // Linie, kein Gleis
		{map[string]string{"ref": "8011957"}, ""}, // Bahnhofsnummer
		{map[string]string{}, ""},
	}
	for _, c := range cases {
		if got := trackRef(c.tags); got != c.want {
			t.Errorf("trackRef(%v) = %q, erwartet %q", c.tags, got, c.want)
		}
	}
}
