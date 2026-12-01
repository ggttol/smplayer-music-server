package jobs

import (
	"context"
	"log/slog"

	"smplayer/internal/recommend"
	"smplayer/internal/store"
)

// PopJob keeps the list of known songs the recommendations draw from
// (recommend.Rebuild) fresh: twice a day, from what is already in the
// database. No network, no audio.
type PopJob struct {
	S *store.Store
}

func (j *PopJob) Name() string  { return "pop" }
func (j *PopJob) Title() string { return "推荐曲库" }

func (j *PopJob) Pending(ctx context.Context) int {
	if recommend.Stale(ctx, j.S) {
		return 1
	}
	return 0
}

func (j *PopJob) Step(ctx context.Context, st *Status) (bool, error) {
	st.setItem("整理大家熟悉的歌")
	n, err := recommend.Rebuild(ctx, j.S)
	if err != nil {
		return false, err
	}
	slog.Info("recommend rebuilt", "songs", n)
	st.addDone()
	return false, nil
}
