package t2s

import "testing"

func TestConvert(t *testing.T) {
	for in, want := range map[string]string{
		"想你的時候":      "想你的时候",
		"愛斷情傷 (粵語版)": "爱断情伤 (粤语版)",
		"一目瞭然":       "一目了然",
		"後來":         "后来",
		"Hello 世界":   "Hello 世界",
	} {
		if got := Convert(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
	if !Foreign("金魚すくい") || Foreign("想你的時候") {
		t.Error("Foreign")
	}
}
