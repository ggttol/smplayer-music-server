package beat

import (
	"math"
	"testing"
)

func TestFit(t *testing.T) {
	for _, c := range []struct {
		bpm, cadence, rate float64
		ok                 bool
	}{
		{170, 170, 1, true},
		{86, 172, 1, true}, // two steps a beat
		{180, 90, 1, true}, // a step every two beats
		{160, 170, 1.0625, true},
		{150, 172, 1.1467, true},
		{120, 170, 0.7083, false}, // 1.42 at 120, 0.71 at 240: both too far
		{0, 170, 1, false},
	} {
		r, ok := Fit(c.bpm, c.cadence)
		if ok != c.ok || math.Abs(r-c.rate) > 0.001 {
			t.Errorf("Fit(%v, %v) = %v %v, want %v %v", c.bpm, c.cadence, r, ok, c.rate, c.ok)
		}
	}
}
