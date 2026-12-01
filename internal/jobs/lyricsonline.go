package jobs

import (
	"context"

	"smplayer/internal/store"
)

// OnlineLyricsChanged remembers whether online lyrics are enabled. When they
// have just been switched on, songs stored as "no lyrics" while they were off
// are looked up again instead of waiting for the usual retry interval.
func OnlineLyricsChanged(ctx context.Context, s *store.Store, online bool) error {
	now := "0"
	if online {
		now = "1"
	}
	var was string
	s.DB.QueryRowContext(ctx, `SELECT v FROM meta WHERE k='lyrics_online'`).Scan(&was)
	if online && was == "0" {
		if _, err := s.DB.ExecContext(ctx, `DELETE FROM lyrics_cache WHERE source='none'`); err != nil {
			return err
		}
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO meta(k,v) VALUES('lyrics_online',?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, now)
	return err
}
