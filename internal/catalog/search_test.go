package catalog

import (
	"context"
	"path/filepath"
	"testing"

	"smplayer/internal/store"
)

func TestRebuildSearchAliases(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	db := st.DB
	for _, q := range []string{
		`INSERT INTO artists(id, name, aliases) VALUES(1, 'Céline Dion', '席琳·迪翁')`,
		`INSERT INTO albums(id, folder_cid, artist_id, title, added_at) VALUES(3, 'c3', 1, 'Falling Into You', '2026-01-01T00:00:00Z')`,
		`INSERT INTO albums(id, folder_cid, title, added_at) VALUES(4, 'c4', '金曲合辑', '2026-01-01T00:00:00Z')`,
		`INSERT INTO tracks(id, key, fid, title, artist, artist_id, album_id, added_at) VALUES(7, 'k7', 'f1', 'Because You Loved Me', 'Céline Dion', 1, 3, '2026-01-01T00:00:00Z')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := rebuildSearch(ctx, tx); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		q    string
		want int
	}{{"席琳迪翁", 3}, {"席琳·迪翁", 3}, {"celine", 3}} {
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM search WHERE search MATCH ?`, `{name sub py} : "`+c.q+`"`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != c.want {
			t.Errorf("%s: %d rows, want %d", c.q, n, c.want)
		}
	}
	var sub string
	if err := db.QueryRow(`SELECT sub FROM search WHERE kind='album' AND ref=4`).Scan(&sub); err != nil || sub != "群星" {
		t.Errorf("compilation sub %q %v", sub, err)
	}
}
