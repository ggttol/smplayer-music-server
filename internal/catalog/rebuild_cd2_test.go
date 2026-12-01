package catalog

import (
	"context"
	"path/filepath"
	"testing"

	"smplayer/internal/store"
)

// TestRebuildTracksCD2Parity verifies that RebuildTracks (used by CD2 mode)
// keeps exact main-branch behavior when cat_title is empty and tag_title is set
// (using cleanTitle(name) instead of raw tag_title), whereas RebuildLocalTracks
// preserves tag_title verbatim (e.g. "21 Guns").
func TestRebuildTracksCD2Parity(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "cd2.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	_, err = st.DB.ExecContext(ctx, `INSERT INTO artists(id, name, sort, initial, present) VALUES(1, 'Artist', 'artist', 'A', 1)`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.DB.ExecContext(ctx, `INSERT INTO albums(id, folder_cid, artist_id, title, kind, path, added_at, present) VALUES(1, 'cid1', 1, 'Album', 'album', '/Artist/Album', '2025-01-01T00:00:00Z', 1)`)
	if err != nil {
		t.Fatal(err)
	}
	// Seed CD2-style audio files where cat_title is empty and tag_title is non-empty.
	_, err = st.DB.ExecContext(ctx, `INSERT INTO files(fid, parent_cid, name, ext, kind, path, size, sha1, role, artist_id, album_id,
		cat_title, tag_title, tag_artist, duration_ms, scan_state, present) VALUES
		('f1', 'cid1', '01 Filename Title.flac', 'flac', 'audio', '/Artist/Album/01 Filename Title.flac', 1000, '', 'album_track', 1, 1, '', '21 Guns', 'Artist', 180000, 1, 1),
		('f2', 'cid1', '02 Track 02.mp3', 'mp3', 'audio', '/Artist/Album/02 Track 02.mp3', 1000, '', 'album_track', 1, 1, 'Track 02', 'Real Generic Fallback', 'Artist', 180000, 1, 1)`)
	if err != nil {
		t.Fatal(err)
	}

	// CD2 mode: RebuildTracks must follow main's exact rule (cat_title=="" -> cleanTitle(name)).
	tx, err := st.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RebuildTracks(ctx, tx); err != nil {
		tx.Rollback()
		t.Fatalf("RebuildTracks: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	var cd2Title1, cd2Title2 string
	if err := st.DB.QueryRowContext(ctx, `SELECT title FROM tracks WHERE fid='f1'`).Scan(&cd2Title1); err != nil {
		t.Fatal(err)
	}
	if err := st.DB.QueryRowContext(ctx, `SELECT title FROM tracks WHERE fid='f2'`).Scan(&cd2Title2); err != nil {
		t.Fatal(err)
	}
	if cd2Title1 != "Filename Title" {
		t.Fatalf("CD2 RebuildTracks f1 title = %q, want %q (main parity)", cd2Title1, "Filename Title")
	}
	if cd2Title2 != "Real Generic Fallback" {
		t.Fatalf("CD2 RebuildTracks f2 title = %q, want %q (generic fallback)", cd2Title2, "Real Generic Fallback")
	}

	// Local mode: RebuildLocalTracks preserves tag_title verbatim when cat_title is empty.
	tx2, err := st.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RebuildLocalTracks(ctx, tx2); err != nil {
		tx2.Rollback()
		t.Fatalf("RebuildLocalTracks: %v", err)
	}
	if err := tx2.Commit(); err != nil {
		t.Fatal(err)
	}
	var localTitle1 string
	if err := st.DB.QueryRowContext(ctx, `SELECT title FROM tracks WHERE fid='f1'`).Scan(&localTitle1); err != nil {
		t.Fatal(err)
	}
	if localTitle1 != "21 Guns" {
		t.Fatalf("Local RebuildLocalTracks f1 title = %q, want %q", localTitle1, "21 Guns")
	}
}
