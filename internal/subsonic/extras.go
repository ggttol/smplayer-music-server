package subsonic

// 评分、网络电台、播客，以及 Music 自己的扩展（智能歌单、听歌统计、播放历史）：
// 数据都在服务器账号里，网页和 App 看到的是同一份。

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"smplayer/internal/api"
)

func (h *Handler) setRating(q *req) {
	k, id := parseID(q.p("id"))
	kind := map[string]string{"tr": "track", "al": "album", "ar": "artist"}[k]
	if kind == "" || id <= 0 {
		h.fail(q, 70, "not found")
		return
	}
	if err := api.SetRating(q.r.Context(), h.S.DB, q.u.ID, kind, id, q.i("rating", 0)); err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	h.ok(q, nil)
}

// --- internet radio ---

func (h *Handler) getRadioStations(q *req) {
	sts, err := api.RadioStations(q.r.Context(), h.S.DB, q.u.ID)
	if err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	out := make([]RadioStation, 0, len(sts))
	for _, s := range sts {
		out = append(out, RadioStation{ID: strconv.FormatInt(s.ID, 10), Name: s.Name, StreamURL: s.StreamURL, HomePageURL: s.HomeURL})
	}
	h.ok(q, func(r *Response) { r.InternetRadioStations = &RadioStations{Stations: out} })
}

func (h *Handler) saveRadioStation(q *req) {
	st := api.RadioStation{Name: q.p("name"), StreamURL: q.p("streamUrl"), HomeURL: q.p("homepageUrl")}
	if st.HomeURL == "" {
		st.HomeURL = q.p("homePageUrl")
	}
	if strings.HasPrefix(q.r.URL.Path, "/rest/updateInternetRadioStation") {
		st.ID, _ = strconv.ParseInt(q.p("id"), 10, 64)
		if st.ID <= 0 {
			h.fail(q, 70, "not found")
			return
		}
	}
	if _, err := api.SaveRadio(q.r.Context(), h.S.DB, q.u.ID, st); err != nil {
		h.fail(q, 10, err.Error())
		return
	}
	h.ok(q, nil)
}

func (h *Handler) deleteRadioStation(q *req) {
	id, _ := strconv.ParseInt(q.p("id"), 10, 64)
	if err := api.DeleteRadio(q.r.Context(), h.S.DB, q.u.ID, id); err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	h.ok(q, nil)
}

// --- podcasts ---

func episodeOut(e api.PodcastEpisode) PodcastEpisode {
	x := PodcastEpisode{ID: sid("pe", e.ID), StreamID: sid("pe", e.ID), ChannelID: sid("pc", e.ChannelID), Title: e.Title, Description: e.Description,
		PublishDate: e.Published, Status: "completed", Duration: e.Duration, CoverArt: sid("pc", e.ChannelID), ContentType: e.Mime, Size: e.Size, Artist: e.Channel}
	x.Suffix = map[string]string{"audio/mpeg": "mp3", "audio/mp3": "mp3", "audio/mp4": "m4a", "audio/x-m4a": "m4a", "audio/m4a": "m4a",
		"audio/aac": "aac", "audio/ogg": "ogg", "audio/opus": "opus", "audio/wav": "wav", "audio/x-wav": "wav", "audio/flac": "flac"}[strings.ToLower(e.Mime)]
	if x.Suffix == "" {
		x.Suffix = "mp3"
	}
	if x.ContentType == "" {
		x.ContentType = "audio/mpeg"
	}
	return x
}

func channelOut(c api.PodcastChannel) PodcastChannel {
	x := PodcastChannel{ID: sid("pc", c.ID), URL: c.URL, Title: c.Title, Description: c.Description, OriginalImageURL: c.ImageURL,
		Status: c.Status, ErrorMessage: c.Error}
	if c.ImageURL != "" {
		x.CoverArt = sid("pc", c.ID)
	}
	if x.Status == "new" {
		x.Status = "downloading"
	}
	for _, e := range c.Episodes {
		x.Episodes = append(x.Episodes, episodeOut(e))
	}
	return x
}

func channelID(s string) int64 {
	if k, id := parseID(s); k == "pc" || k == "tr" {
		return id // bare numbers parse as "tr"
	}
	return -1
}

func (h *Handler) getPodcasts(q *req) {
	var id int64
	if v := q.p("id"); v != "" {
		if id = channelID(v); id <= 0 {
			h.fail(q, 70, "not found")
			return
		}
	}
	cs, err := h.Srv.PodcastChannels(q.r.Context(), q.u.ID, id, q.p("includeEpisodes") != "false")
	if err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	if id > 0 && len(cs) == 0 {
		h.fail(q, 70, "not found")
		return
	}
	out := make([]PodcastChannel, 0, len(cs))
	for _, c := range cs {
		out = append(out, channelOut(c))
	}
	h.ok(q, func(r *Response) { r.Podcasts = &Podcasts{Channels: out} })
}

func (h *Handler) getNewestPodcasts(q *req) {
	es, err := h.Srv.NewestEpisodes(q.r.Context(), q.u.ID, q.i("count", 20))
	if err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	out := make([]PodcastEpisode, 0, len(es))
	for _, e := range es {
		out = append(out, episodeOut(e))
	}
	h.ok(q, func(r *Response) { r.NewestPodcasts = &NewestPodcasts{Episodes: out} })
}

func (h *Handler) createPodcastChannel(q *req) {
	if _, err := h.Srv.AddPodcast(q.r.Context(), q.u.ID, q.p("url")); err != nil {
		h.fail(q, 10, err.Error())
		return
	}
	h.ok(q, nil)
}

func (h *Handler) deletePodcastChannel(q *req) {
	if err := h.Srv.DeletePodcast(q.r.Context(), q.u.ID, channelID(q.p("id"))); err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	h.ok(q, nil)
}

func (h *Handler) refreshPodcasts(q *req) {
	go func(u int64) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		h.Srv.RefreshPodcasts(ctx, u)
	}(q.u.ID)
	h.ok(q, nil)
}

func (h *Handler) streamEpisode(q *req, id int64) {
	raw, err := h.Srv.EpisodeURL(q.r.Context(), q.u.ID, id)
	if err != nil {
		h.fail(q, 70, "not found")
		return
	}
	h.Srv.Net.Relay(q.w, q.r, raw)
}

// --- Music extensions ---

func (h *Handler) getSmartPlaylists(q *req) {
	v, at := api.UserData(q.r.Context(), h.S.DB, q.u.ID, "smart")
	h.ok(q, func(r *Response) { r.SmartPlaylists = &SmartPlaylists{Changed: at, Data: v} })
}

func (h *Handler) saveSmartPlaylists(q *req) {
	if err := api.PutUserData(q.r.Context(), h.S.DB, q.u.ID, "smart", q.p("data")); err != nil {
		h.fail(q, 10, err.Error())
		return
	}
	h.ok(q, nil)
}

// getSmartPlaylistSongs：按一条规则（rule=JSON，和 saveSmartPlaylists 里的一样）挑歌，和网页同一套逻辑
func (h *Handler) getSmartPlaylistSongs(q *req) {
	var p api.SmartRule
	if err := json.Unmarshal([]byte(q.p("rule")), &p); err != nil {
		h.fail(q, 10, "rule: "+err.Error())
		return
	}
	ts, err := h.Srv.GenerateSmart(q.r.Context(), q.u.ID, p)
	if err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	h.ok(q, func(r *Response) { r.RandomSongs = &Songs{Songs: h.children(q.r.Context(), q.u.ID, ts)} })
}

// getPlayStats: year=YYYY（按自然年）或 days=N（最近 N 天，默认 365）
func (h *Handler) getPlayStats(q *req) {
	ctx := q.r.Context()
	from, to := api.StatsRange(q.i("year", 0), q.i("days", 365))
	st := h.Srv.PlayStats(ctx, q.u.ID, from, to)
	out := &PlayStats{Plays: st.Plays, Minutes: st.MsPlayed / 60000, Songs: st.Tracks, Artists: st.Artists, BusiestDay: st.BusiestDay,
		BusiestDayPlays: st.BusiestN, Hours: st.Hours, Months: st.Months, TopSongs: []Child{}, TopArtists: []StatItem{}, TopAlbums: []StatItem{}}
	ts := make([]Child, 0, len(st.TopTracks))
	for _, t := range st.TopTracks {
		ts = append(ts, h.child(t.Track, nil))
	}
	rt := api.Ratings(ctx, h.S.DB, q.u.ID, "track")
	stars := h.starTimes(ctx, q.u.ID, "track")
	for i, t := range st.TopTracks {
		ts[i].PlayCount = t.Count
		ts[i].UserRating = rt[t.ID]
		ts[i].Starred = stars[t.ID]
	}
	out.TopSongs = ts
	for _, a := range st.TopArtists {
		out.TopArtists = append(out.TopArtists, StatItem{ID: sid("ar", a.ID), Name: a.Name, CoverArt: sid("ar", a.ID), Count: a.Count})
	}
	for _, a := range st.TopAlbums {
		out.TopAlbums = append(out.TopAlbums, StatItem{ID: sid("al", a.ID), Name: a.Name, Artist: a.Artist, CoverArt: sid("al", a.ID), Count: a.Count})
	}
	if st.First != nil {
		c := h.child(*st.First, nil)
		c.Played = st.FirstAt
		out.FirstSong = &c
	}
	h.ok(q, func(r *Response) { r.PlayStats = out })
}

// getPlayHistory：最近播放（每首歌一条，按最后一次播放时间倒序），offset、size
func (h *Handler) getPlayHistory(q *req) {
	ctx := q.r.Context()
	size := min(max(q.i("size", 100), 1), 500)
	rows, err := h.S.DB.QueryContext(ctx, `SELECT track_id, max(played_at) m, count(*) FROM plays WHERE user_id=? GROUP BY track_id ORDER BY m DESC LIMIT ? OFFSET ?`,
		q.u.ID, size, max(q.i("offset", 0), 0))
	if err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	var ids []int64
	when, cnt := map[int64]string{}, map[int64]int{}
	for rows.Next() {
		var id int64
		var m string
		var c int
		rows.Scan(&id, &m, &c)
		ids = append(ids, id)
		when[id], cnt[id] = m, c
	}
	rows.Close()
	ts, err := h.Lib.TracksByID(ctx, q.u.ID, ids)
	if err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	out := h.children(ctx, q.u.ID, ts)
	for i, t := range ts {
		out[i].Played, out[i].PlayCount = when[t.ID], cnt[t.ID]
	}
	h.ok(q, func(r *Response) { r.PlayHistory = &PlayHistory{Entries: out} })
}
