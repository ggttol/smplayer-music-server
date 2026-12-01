package mixes

import "testing"

func TestDefinitions(t *testing.T) {
	cats := map[string]bool{}
	for _, c := range Categories {
		cats[c] = true
	}
	ids := map[string]bool{}
	for _, m := range All {
		if ids[m.ID] {
			t.Errorf("duplicate id %s", m.ID)
		}
		ids[m.ID] = true
		if !cats[m.Category] {
			t.Errorf("%s: unknown category %s", m.ID, m.Category)
		}
		if m.Tag == "" && len(m.Keywords) == 0 {
			t.Errorf("%s: no source", m.ID)
		}
	}
	if Find("run") == nil || !Find("run").Running || Find("nope") != nil {
		t.Fatal("Find")
	}
}
