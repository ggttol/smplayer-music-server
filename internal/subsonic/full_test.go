package subsonic

import "testing"

func TestMergeAlbums(t *testing.T) {
	real := []AlbumID3{{ID: "al-1", Created: "2026-10-01T00:00:00Z"}, {ID: "al-2", Created: "2026-09-01T00:00:00Z"}}
	singles := []AlbumID3{{ID: "as-9", Created: "2026-10-28T00:00:00Z"}}
	got := mergeAlbums("newest", real, singles)
	if got[0].ID != "as-9" || got[1].ID != "al-1" || got[2].ID != "al-2" {
		t.Fatalf("newest merge: %v", got)
	}
	got = mergeAlbums("random", real, singles)
	if got[0].ID != "al-1" || got[1].ID != "as-9" || got[2].ID != "al-2" {
		t.Fatalf("interleave: %v", got)
	}
	if p := pageOf(got, 2, 5); len(p) != 1 || p[0].ID != "al-2" {
		t.Fatalf("page: %v", p)
	}
	if p := pageOf(got, 9, 5); len(p) != 0 {
		t.Fatalf("page past end: %v", p)
	}
}
