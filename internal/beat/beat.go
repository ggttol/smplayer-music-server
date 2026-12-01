// Package beat matches song tempos to a runner's cadence, for the players'
// running mode. The tempo itself is measured on the phones (the server has
// no CPU to spare) and reported back with reportBpm.
package beat

import "math"

const (
	// MaxStretch is how far the players time-stretch a song (±15%): beyond
	// that the sound smears, so running mode leaves the song out.
	MaxStretch = 0.15
	// MinConfidence below which a reported tempo is no steady beat (rubato,
	// speech, ambient).
	MinConfidence = 0.2
)

// Fit returns the playback rate that puts a song of bpm on the runner's
// cadence (steps per minute), one step per beat, two per beat for slow
// songs or one every two beats for fast ones, whichever is closest to
// unchanged; ok is false beyond MaxStretch.
func Fit(bpm, cadence float64) (rate float64, ok bool) {
	if bpm <= 0 || cadence <= 0 {
		return 1, false
	}
	rate = math.Inf(1)
	for _, m := range []float64{1, 2, 0.5} {
		if r := cadence / (bpm * m); math.Abs(math.Log(r)) < math.Abs(math.Log(rate)) {
			rate = r
		}
	}
	return rate, math.Abs(rate-1) <= MaxStretch
}
