package subsonic

import "testing"

func TestQueueToSnapshot(t *testing.T) {
	s := queueToSnapshot([]string{"tr-5", "al-3", "tr-9", "tr-12"}, "tr-9", 61500, "loop", 1000)
	if len(s.IDs) != 3 || s.IDs[1] != 9 || s.Index != 1 {
		t.Fatalf("ids/index: %+v", s)
	}
	if s.Position != 61.5 || s.Mode != "loop" || s.At != 1000 {
		t.Fatalf("position/mode: %+v", s)
	}
	if queueToSnapshot([]string{"tr-1"}, "", 0, "", 0).Mode != "order" {
		t.Fatal("default mode")
	}
}
