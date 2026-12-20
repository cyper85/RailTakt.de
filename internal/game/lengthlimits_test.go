package game

import (
	"math"
	"math/rand/v2"
	"testing"
)

// lengthLimitsNaive: die frühere Rechnung (je Zelle das ganze Fenster) als Vergleich.
func lengthLimitsNaive(cells []cell, bound []float64, length, off float64) {
	orig := make([]float64, len(cells))
	for i, c := range cells {
		orig[i] = c.vlim
	}
	lo := 0
	for i := range cells {
		mid := (bound[i] + bound[i+1]) / 2
		rear, front := mid-off-length/2, mid-off+length/2
		for lo < len(cells) && bound[lo+1] <= rear {
			lo++
		}
		v := orig[i]
		for j := lo; j < len(cells) && bound[j] < front; j++ {
			v = math.Min(v, orig[j])
		}
		cells[i].vlim = v
	}
}

// Das gleitende Minimum ergibt genau dasselbe wie die frühere Rechnung – auch mit Versatz
// (Straßenbahn), sehr kurzen und sehr langen Zügen und ungleich langen Zellen.
func TestLengthLimitsMatchesNaive(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for run := range 500 {
		n := 1 + rng.IntN(200)
		a := make([]cell, n)
		for i := range a {
			a[i] = cell{dx: 1 + rng.Float64()*15, vlim: float64(5 + rng.IntN(40))}
		}
		bound := make([]float64, n+1)
		for i, c := range a {
			bound[i+1] = bound[i] + c.dx
		}
		length := rng.Float64() * 800
		off := 0.0
		if run%3 == 0 {
			off = rng.Float64() * length / 2
		}
		b := append([]cell(nil), a...)
		lengthLimits(a, bound, length, off)
		lengthLimitsNaive(b, bound, length, off)
		for i := range a {
			if a[i].vlim != b[i].vlim {
				t.Fatalf("Lauf %d, Zelle %d: %v statt %v (Länge %.1f, Versatz %.1f)", run, i, a[i].vlim, b[i].vlim, length, off)
			}
		}
	}
}
