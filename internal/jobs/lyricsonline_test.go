package jobs

import (
	"context"
	"path/filepath"
	"testing"

	"smplayer/internal/store"
)

func TestOnlineLyricsChanged(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	count := func() (n int) {
		st.DB.QueryRow(`SELECT count(*) FROM lyrics_cache`).Scan(&n)
		return
	}
	if _, err := st.DB.Exec(`INSERT INTO lyrics_cache(track_id,source,lrc,fetched_at) VALUES(1,'none','',''),(2,'file','[00:01.00]x','')`); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		online bool
		want   int
	}{{false, 2}, {false, 2}, {true, 1}, {true, 1}} {
		if err := OnlineLyricsChanged(ctx, st, step.online); err != nil {
			t.Fatal(err)
		}
		if n := count(); n != step.want {
			t.Fatalf("online=%v: %d rows, want %d", step.online, n, step.want)
		}
	}
}
