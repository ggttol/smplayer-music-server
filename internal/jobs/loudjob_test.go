package jobs

import "testing"

func TestParseLoudness(t *testing.T) {
	out := []byte(`[Parsed_ebur128_0 @ 0x7f5648003000] Summary:

  Integrated loudness:
    I:         -27.2 LUFS
    Threshold: -37.5 LUFS

  Loudness range:
    LRA:        10.9 LU
    Threshold: -47.4 LUFS
    LRA low:   -34.8 LUFS
    LRA high:  -23.9 LUFS

  Sample peak:
    Peak:       -9.6 dBFS
`)
	g, p, err := parseLoudness(out)
	if err != nil || g != 9.2 || p < 0.33 || p > 0.34 {
		t.Fatalf("got %v %v %v", g, p, err)
	}
	if _, _, err := parseLoudness([]byte("    I:         -inf LUFS\n    Peak:       -inf dBFS\n")); err == nil {
		t.Fatal("silence should fail")
	}
	if _, _, err := parseLoudness([]byte("garbage")); err == nil {
		t.Fatal("garbage should fail")
	}
}
