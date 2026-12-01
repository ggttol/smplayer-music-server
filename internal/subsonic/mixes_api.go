package subsonic

import (
	"math"
	"strconv"

	"smplayer/internal/beat"
	"smplayer/internal/mixes"
)

// getMixes lists the curated playlists (extension mixes) that have enough
// songs, built weekly from public NetEase playlists (jobs.MixJob), in
// category order.
func (h *Handler) getMixes(q *req) {
	ms, err := h.Lib.Mixes(q.r.Context())
	if err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	out := make([]Mix, 0, len(ms))
	for _, m := range ms {
		x := Mix{ID: m.ID, Name: m.Name, Category: m.Category, SongCount: m.NTracks, Running: m.Running, Playlists: m.Playlists, Updated: iso(m.Updated)}
		if m.CoverTrack > 0 {
			x.CoverArt = sid("tr", m.CoverTrack)
		}
		out = append(out, x)
	}
	h.ok(q, func(r *Response) { r.Mixes = &Mixes{Mixes: out} })
}

// getMixSources lists the public NetEase playlists a mix was gathered from.
func (h *Handler) getMixSources(q *req) {
	ss, err := h.Lib.MixSources(q.r.Context(), q.p("id"))
	if err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	out := make([]MixSource, len(ss))
	for i, s := range ss {
		out[i] = MixSource{ID: s.ID, Name: s.Name, Plays: s.Plays}
	}
	h.ok(q, func(r *Response) { r.MixSources = &MixSources{Sources: out} })
}

// getMixSongs lists a curated playlist (extension mixes), picked by
// library.MixTrackIDs: by default the most shared songs first, shuffled with
// shuffle=true, and for a running mix with a cadence only songs whose tempo
// fits.
//
//	getMixSongs?id=run&cadence=170&shuffle=true&count=100
func (h *Handler) getMixSongs(q *req) {
	ctx := q.r.Context()
	l := mixes.Find(q.p("id"))
	if l == nil {
		h.fail(q, 70, "mix not found")
		return
	}
	n := q.i("count", 200)
	if n <= 0 || n > 500 {
		n = 200
	}
	ids, err := h.Lib.MixTrackIDs(ctx, q.u.ID, l, float64(q.i("cadence", 0)), q.p("shuffle") == "true", n)
	if err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	ts, err := h.Lib.TracksByID(ctx, q.u.ID, ids)
	if err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	songs := []Child{}
	if len(ts) > 0 {
		songs = h.children(ctx, q.u.ID, ts)
	}
	h.ok(q, func(r *Response) { r.MixSongs = &Songs{Songs: songs} })
}

// reportBpm stores a song's tempo as measured on a phone (extension mixes):
// the server measures nothing itself. A steady beat once stored is kept.
//
//	reportBpm?id=tr-123&bpm=172.3&confidence=0.62
func (h *Handler) reportBpm(q *req) {
	k, id := parseID(q.p("id"))
	bpm, err1 := strconv.ParseFloat(q.p("bpm"), 64)
	conf, err2 := strconv.ParseFloat(q.p("confidence"), 64)
	if k != "tr" || id <= 0 || err1 != nil || err2 != nil || bpm < 0 || bpm > 300 || conf < 0 || conf > 1 {
		h.fail(q, 10, "id, bpm (0–300) and confidence (0–1) are required")
		return
	}
	state := 1
	if bpm < 30 || conf < beat.MinConfidence {
		state = 3 // no steady beat
	}
	if _, err := h.S.DB.ExecContext(q.r.Context(), `UPDATE tracks SET bpm=?, bpm_state=? WHERE id=? AND bpm_state<>1`,
		math.Round(bpm*10)/10, state, id); err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	h.ok(q, nil)
}

// getDailySongs is the listener's list of the day (extension dailySongs):
// the same 30 songs till midnight China time, each with why it is there
// (recommend.Engine.Daily). The apps used to piece a daily list together
// on the phone from getSimilarSongs and getTopSongs.
//
//	getDailySongs?count=30
func (h *Handler) getDailySongs(q *req) {
	ctx := q.r.Context()
	n := q.i("count", 30)
	if n <= 0 || n > 30 {
		n = 30
	}
	ts, err := h.Srv.DailyTracks(ctx, q.u.ID, n)
	if err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	songs := h.children(ctx, q.u.ID, ts)
	h.ok(q, func(r *Response) { r.DailySongs = &Songs{Songs: songs} })
}
