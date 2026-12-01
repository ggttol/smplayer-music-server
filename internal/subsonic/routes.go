package subsonic

import (
	"context"
	"database/sql"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"smplayer/internal/api"
	"smplayer/internal/library"
	"smplayer/internal/lyrics"
	"smplayer/internal/store"
	"smplayer/internal/stream"
)

// hasSingles restricts an artists query (alias a) to artists with singles.
const hasSingles = "EXISTS(SELECT 1 FROM tracks s WHERE s.artist_id=a.id AND s.album_id IS NULL AND s.present=1)"

func (h *Handler) routes() map[string]func(*req) {
	return map[string]func(*req){
		"ping":                      func(q *req) { h.ok(q, nil) },
		"getLicense":                func(q *req) { h.ok(q, func(r *Response) { r.License = &License{Valid: true} }) },
		"getOpenSubsonicExtensions": h.extensions,
		"getMusicFolders": func(q *req) {
			name := "115 音乐"
			if h.isLocal() {
				name = "本地音乐"
			}
			h.ok(q, func(r *Response) { r.MusicFolders = &MusicFolders{Folders: []MusicFolder{{ID: 1, Name: name}}} })
		},
		"getIndexes":        h.getIndexes,
		"getArtists":        h.getArtists,
		"getMusicDirectory": h.getMusicDirectory,
		"getArtist":         h.getArtist,
		"getAlbum":          h.getAlbum,
		"getSong":           h.getSong,
		"getArtistInfo":     h.getArtistInfo,
		"getArtistInfo2":    h.getArtistInfo,
		"getAlbumInfo":      func(q *req) { h.ok(q, func(r *Response) { r.AlbumInfo = &AlbumInfo{} }) },
		"getAlbumInfo2":     func(q *req) { h.ok(q, func(r *Response) { r.AlbumInfo = &AlbumInfo{} }) },
		"getAlbumList2":     h.getAlbumList2,
		"getAlbumList":      h.getAlbumList,
		"getRandomSongs":    h.getRandomSongs,
		"getSongsByGenre":   func(q *req) { h.ok(q, func(r *Response) { r.SongsByGenre = &Songs{Songs: []Child{}} }) },
		"getGenres":         func(q *req) { h.ok(q, func(r *Response) { r.Genres = &Genres{} }) },
		"getTopSongs":       h.getTopSongs,
		"getSimilarSongs2":  h.getSimilarSongs,
		"getSimilarSongs":   h.getSimilarSongs,
		"search3":           h.search3,
		"search2":           h.search2,
		"getStarred2":       h.getStarred2,
		"getStarred":        h.getStarred,
		"star":              func(q *req) { h.star(q, true) },
		"unstar":            func(q *req) { h.star(q, false) },
		"scrobble":          h.scrobble,
		"getPlaylists":      h.getPlaylists,
		"getPlaylist":       h.getPlaylist,
		"createPlaylist":    h.createPlaylist,
		"updatePlaylist":    h.updatePlaylist,
		"deletePlaylist":    h.deletePlaylist,
		"stream":            h.stream,
		"getVideos":         h.getVideos,
		"download":          h.download,
		"getCoverArt":       h.getCoverArt,
		"getLyrics":         h.getLyrics,
		"getLyricsBySongId": h.getLyricsBySongID,
		"getUser":           h.getUser,
		"getScanStatus":     h.getScanStatus,
		"startScan":         h.startScan,
		"getNowPlaying":     func(q *req) { h.ok(q, func(r *Response) { r.NowPlaying = &NowPlaying{Entries: []Child{}} }) },
		"getPlayQueue":      h.getPlayQueue,
		"savePlayQueue":     h.savePlayQueue,
		"getBookmarks":      func(q *req) { h.ok(q, func(r *Response) { r.Bookmarks = &Empty{} }) },
		"setRating":         h.setRating,

		"getInternetRadioStations":   h.getRadioStations,
		"createInternetRadioStation": h.saveRadioStation,
		"updateInternetRadioStation": h.saveRadioStation,
		"deleteInternetRadioStation": h.deleteRadioStation,

		"getPodcasts":            h.getPodcasts,
		"getNewestPodcasts":      h.getNewestPodcasts,
		"createPodcastChannel":   h.createPodcastChannel,
		"deletePodcastChannel":   h.deletePodcastChannel,
		"refreshPodcasts":        h.refreshPodcasts,
		"downloadPodcastEpisode": func(q *req) { h.ok(q, nil) }, // 不用下载：直接从源站转发
		"deletePodcastEpisode":   func(q *req) { h.ok(q, nil) },

		// Music 自己的扩展（getOpenSubsonicExtensions 里的 musicSync）
		"getSmartPlaylists":     h.getSmartPlaylists,
		"saveSmartPlaylists":    h.saveSmartPlaylists,
		"getSmartPlaylistSongs": h.getSmartPlaylistSongs,
		"getPlayStats":          h.getPlayStats,
		"getPlayHistory":        h.getPlayHistory,
		"getMixes":              h.getMixes,
		"getMixSongs":           h.getMixSongs,
		"getDailySongs":         h.getDailySongs,
		"getMixSources":         h.getMixSources,
		"reportBpm":             h.reportBpm,
	}
}

func (h *Handler) extensions(q *req) {
	ext := []Extension{{Name: "songLyrics", Versions: []int{1}}, {Name: "transcodeOffset", Versions: []int{1}}, {Name: "formPost", Versions: []int{1}},
		{Name: "musicSync", Versions: []int{1}}, {Name: "mixes", Versions: []int{1}}, {Name: "dailySongs", Versions: []int{1}}}
	h.ok(q, func(r *Response) { r.OpenSubsonicExtensions = &ext })
}

func (h *Handler) allArtistsIndexed(ctx context.Context, u int64, scope string) ([]Index, error) {
	as, err := h.Lib.QueryArtists(ctx, u, "WHERE a.present=1"+scope+" ORDER BY a.initial='#', a.initial, a.sort")
	if err != nil {
		return nil, err
	}
	st := h.starTimes(ctx, u, "artist")
	var idx []Index
	for _, a := range as {
		if len(idx) == 0 || idx[len(idx)-1].Name != a.Initial {
			idx = append(idx, Index{Name: a.Initial})
		}
		idx[len(idx)-1].Artists = append(idx[len(idx)-1].Artists, h.artistRef(a, st))
	}
	return idx, nil
}

func (h *Handler) getIndexes(q *req) {
	idx, err := h.allArtistsIndexed(q.r.Context(), q.u.ID, h.artistScope(q))
	if err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	h.ok(q, func(r *Response) { r.Indexes = &Indexes{LastModified: 0, IgnoredArticles: "The", Index: idx} })
}

func (h *Handler) getArtists(q *req) {
	idx, err := h.allArtistsIndexed(q.r.Context(), q.u.ID, h.artistScope(q))
	if err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	h.ok(q, func(r *Response) { r.Artists = &Artists{IgnoredArticles: "The", Index: idx} })
}

func (h *Handler) artistAlbums(ctx context.Context, u int64, a library.Artist, full bool) ([]AlbumID3, error) {
	// Most clients get singles only: album tracks are mostly whole-disc
	// WAV+CUE files that must be transcoded first, which some players
	// cannot cope with. Full-library clients (see full.go) also get the
	// real albums, listed after the artist's singles album.
	out := []AlbumID3{}
	if sa, n := h.singlesAlbum(ctx, a); n > 0 {
		out = append(out, sa)
	}
	if full {
		as, err := h.Lib.ArtistAlbums(ctx, u, a.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, h.albums(ctx, u, as)...)
	}
	return out, nil
}

func (h *Handler) getArtist(q *req) {
	ctx := q.r.Context()
	k, id := parseID(q.p("id"))
	if k != "ar" {
		h.fail(q, 70, "artist not found")
		return
	}
	a, err := h.Lib.Artist(ctx, q.u.ID, id)
	if err != nil {
		h.fail(q, 70, "artist not found")
		return
	}
	albums, err := h.artistAlbums(ctx, q.u.ID, *a, h.full(q))
	if err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	ref := h.artistRef(*a, h.starTimes(ctx, q.u.ID, "artist"))
	ref.AlbumCount = len(albums)
	h.ok(q, func(r *Response) { r.Artist = &ArtistFull{ArtistRef: ref, Albums: albums} })
}

// albumTracks resolves al-N (real album) and as-N (artist singles).
func (h *Handler) albumTracks(ctx context.Context, u int64, k string, id int64) (*AlbumID3, []library.Track, error) {
	switch k {
	case "as":
		var ts []library.Track
		var err error
		if id == 0 {
			ts, err = h.Lib.QueryTracks(ctx, u, "WHERE t.artist_id IS NULL AND t.album_id IS NULL AND t.present=1 ORDER BY t.title LIMIT 2000")
		} else {
			ts, err = h.Lib.QueryTracks(ctx, u, "WHERE t.artist_id=? AND t.album_id IS NULL AND t.present=1 ORDER BY t.title", id)
		}
		if err != nil {
			return nil, nil, err
		}
		name := "待确认 · 单曲"
		x := AlbumID3{ID: sid("as", id), Name: name, Title: name, SongCount: len(ts), Created: iso("")}
		if id > 0 {
			if a, err := h.Lib.Artist(ctx, u, id); err == nil {
				x, _ = h.singlesAlbum(ctx, *a)
			}
		}
		return &x, ts, nil
	case "al":
		a, ts, err := h.Lib.Album(ctx, u, id)
		if err != nil {
			return nil, nil, err
		}
		x := albumID3(*a, h.starTimes(ctx, u, "album"))
		return &x, ts, nil
	}
	return nil, nil, sql.ErrNoRows
}

func (h *Handler) getAlbum(q *req) {
	ctx := q.r.Context()
	k, id := parseID(q.p("id"))
	a, ts, err := h.albumTracks(ctx, q.u.ID, k, id)
	if err != nil {
		h.fail(q, 70, "album not found")
		return
	}
	songs := h.children(ctx, q.u.ID, ts)
	h.ok(q, func(r *Response) { r.Album = &AlbumFull{AlbumID3: *a, Songs: songs} })
}

func (h *Handler) getSong(q *req) {
	ctx := q.r.Context()
	_, id := parseID(q.p("id"))
	t, err := h.Lib.Track(ctx, q.u.ID, id)
	if err != nil || (t.AlbumID != 0 && !h.full(q)) { // singles only, unless full library
		h.fail(q, 70, "song not found")
		return
	}
	c := h.child(*t, h.starTimes(ctx, q.u.ID, "track"))
	h.ok(q, func(r *Response) { r.Song = &c })
}

func (h *Handler) getMusicDirectory(q *req) {
	ctx := q.r.Context()
	k, id := parseID(q.p("id"))
	switch k {
	case "ar":
		a, err := h.Lib.Artist(ctx, q.u.ID, id)
		if err != nil {
			h.fail(q, 70, "directory not found")
			return
		}
		albums, _ := h.artistAlbums(ctx, q.u.ID, *a, h.full(q))
		var kids []Child
		for _, al := range albums {
			kids = append(kids, Child{ID: al.ID, Parent: sid("ar", id), IsDir: true, Title: al.Name, Name: al.Name, Album: al.Name,
				Artist: al.Artist, Year: al.Year, CoverArt: al.CoverArt, Created: al.Created, Starred: al.Starred})
		}
		h.ok(q, func(r *Response) {
			r.Directory = &Directory{ID: sid("ar", id), Parent: "1", Name: a.Name, Children: kids}
		})
	case "al", "as":
		a, ts, err := h.albumTracks(ctx, q.u.ID, k, id)
		if err != nil {
			h.fail(q, 70, "directory not found")
			return
		}
		kids := h.children(ctx, q.u.ID, ts)
		h.ok(q, func(r *Response) {
			r.Directory = &Directory{ID: a.ID, Parent: a.ArtistID, Name: a.Name, Children: kids}
		})
	default:
		h.fail(q, 70, "directory not found")
	}
}

func (h *Handler) getArtistInfo(q *req) {
	k, id := parseID(q.p("id"))
	info := &ArtistInfo{}
	if k == "ar" && id > 0 {
		// clients load these through getCoverArt-compatible absolute URLs is not possible
		// without credentials, so only provide a biography placeholder.
		var name, region string
		var n int
		h.S.DB.QueryRowContext(q.r.Context(), `SELECT name, region, n_tracks FROM artists WHERE id=?`, id).Scan(&name, &region, &n)
		if name != "" {
			info.Biography = name + "（" + region + "）· 曲库收录 " + strconv.Itoa(n) + " 首"
		}
	}
	if strings.HasSuffix(strings.TrimSuffix(q.r.URL.Path, ".view"), "2") {
		h.ok(q, func(r *Response) { r.ArtistInfo2 = info })
		return
	}
	h.ok(q, func(r *Response) { r.ArtistInfo = info })
}

// singlesAlbumList lists artists' singles albums (as-N) for getAlbumList(2).
func (h *Handler) singlesAlbumList(q *req, size, off int) ([]AlbumID3, error) {
	ctx := q.r.Context()
	order := "a.initial='#', a.initial, a.sort"
	switch q.p("type") {
	case "random":
		order = "random()"
	case "newest":
		order = "(SELECT max(s.added_at) FROM tracks s WHERE s.artist_id=a.id AND s.album_id IS NULL AND s.present=1) DESC"
	case "frequent":
		order = "(SELECT count(*) FROM plays p JOIN tracks s ON s.id=p.track_id WHERE s.artist_id=a.id AND s.album_id IS NULL AND p.user_id=?) DESC, a.n_tracks DESC"
	case "recent":
		order = "(SELECT max(p.played_at) FROM plays p JOIN tracks s ON s.id=p.track_id WHERE s.artist_id=a.id AND s.album_id IS NULL AND p.user_id=?) DESC"
	case "starred", "highest":
		order = ""
	case "byYear", "byGenre":
		return []AlbumID3{}, nil
	}
	var as []library.Artist
	var err error
	switch {
	case order == "":
		as, err = h.Lib.QueryArtists(ctx, q.u.ID, `JOIN favorites fv2 ON fv2.user_id=? AND fv2.kind='artist' AND fv2.ref_id=a.id WHERE a.present=1 AND `+hasSingles+` ORDER BY fv2.created_at DESC LIMIT ? OFFSET ?`, q.u.ID, size, off)
	case strings.Contains(order, "p.user_id=?"):
		as, err = h.Lib.QueryArtists(ctx, q.u.ID, "WHERE a.present=1 AND "+hasSingles+" ORDER BY "+order+" LIMIT ? OFFSET ?", q.u.ID, size, off)
	default:
		as, err = h.Lib.QueryArtists(ctx, q.u.ID, "WHERE a.present=1 AND "+hasSingles+" ORDER BY "+order+" LIMIT ? OFFSET ?", size, off)
	}
	if err != nil {
		return nil, err
	}
	out := []AlbumID3{}
	for _, a := range as {
		if sa, n := h.singlesAlbum(ctx, a); n > 0 {
			out = append(out, sa)
		}
	}
	return out, nil
}

func (h *Handler) getAlbumList2(q *req) {
	list, err := h.albumList(q)
	if err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	h.ok(q, func(r *Response) { r.AlbumList2 = &AlbumList{Albums: list} })
}

func albumChildren(as []AlbumID3) []Child {
	out := []Child{}
	for _, a := range as {
		out = append(out, Child{ID: a.ID, Parent: a.ArtistID, IsDir: true, Title: a.Name, Album: a.Name, Artist: a.Artist,
			Year: a.Year, CoverArt: a.CoverArt, Created: a.Created, Starred: a.Starred})
	}
	return out
}

func (h *Handler) getAlbumList(q *req) {
	list, err := h.albumList(q)
	if err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	h.ok(q, func(r *Response) { r.AlbumList = &DirList{Albums: albumChildren(list)} })
}

func (h *Handler) getRandomSongs(q *req) {
	ctx := q.r.Context()
	n := q.i("size", 10)
	if n <= 0 || n > 500 {
		n = 10
	}
	// "play something": songs people know, the listener's kind of music
	// likelier (the apps fill the daily list and the radio with these when
	// they have nothing else to go by), not any of 150 000 tracks
	if h.Srv != nil && h.Srv.Rec != nil && q.p("genre") == "" && q.p("fromYear") == "" && q.p("toYear") == "" {
		if ids, err := h.Srv.Rec.Popular(ctx, q.u.ID, n); err == nil && len(ids) >= min(n, 10) {
			if ts, err := h.Lib.TracksByID(ctx, q.u.ID, ids); err == nil {
				songs := h.children(ctx, q.u.ID, ts)
				h.ok(q, func(r *Response) { r.RandomSongs = &Songs{Songs: songs} })
				return
			}
		}
	}
	ts, err := h.Lib.QueryTracks(ctx, q.u.ID, "WHERE t.present=1 AND t.album_id IS NULL ORDER BY random() LIMIT ?", n)
	if err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	songs := h.children(ctx, q.u.ID, ts)
	h.ok(q, func(r *Response) { r.RandomSongs = &Songs{Songs: songs} })
}

func (h *Handler) getTopSongs(q *req) {
	ctx := q.r.Context()
	var id int64
	h.S.DB.QueryRowContext(ctx, `SELECT id FROM artists WHERE name=?`, q.p("artist")).Scan(&id)
	songs := []Child{}
	if id > 0 && h.Srv != nil && h.Srv.Rec != nil {
		// the artist's best known songs (NetEase top songs, the curated
		// playlists, plays here), one version each
		if ids := h.Srv.Rec.Top(ctx, id, q.i("count", 50)); len(ids) >= 3 {
			if ts, err := h.Lib.TracksByID(ctx, q.u.ID, ids); err == nil {
				songs = h.children(ctx, q.u.ID, ts)
				h.ok(q, func(r *Response) { r.TopSongs = &Songs{Songs: songs} })
				return
			}
		}
	}
	if id > 0 {
		ts, _ := h.Lib.QueryTracks(ctx, q.u.ID, `WHERE t.artist_id=? AND t.album_id IS NULL AND t.present=1
			ORDER BY (SELECT count(*) FROM plays p WHERE p.track_id=t.id) DESC, t.id LIMIT ?`, id, q.i("count", 50))
		songs = h.children(ctx, q.u.ID, ts)
	}
	h.ok(q, func(r *Response) { r.TopSongs = &Songs{Songs: songs} })
}

func (h *Handler) getSimilarSongs(q *req) {
	ctx := q.r.Context()
	k, id := parseID(q.p("id"))
	var artist int64
	switch k {
	case "ar":
		artist = id
	case "al":
		h.S.DB.QueryRowContext(ctx, `SELECT COALESCE(artist_id,0) FROM albums WHERE id=?`, id).Scan(&artist)
	default:
		h.S.DB.QueryRowContext(ctx, `SELECT COALESCE(artist_id,0) FROM tracks WHERE id=?`, id).Scan(&artist)
	}
	var region string
	h.S.DB.QueryRowContext(ctx, `SELECT region FROM artists WHERE id=?`, artist).Scan(&region)
	n := q.i("count", 50)
	if n <= 0 || n > 500 {
		n = 50
	}
	// the radio of package recommend around that artist: its known songs,
	// artists like it, a little of the listener's own; the apps build 随心听
	// and their daily list from this
	if h.Srv != nil && h.Srv.Rec != nil {
		var seedTrack int64
		if k != "ar" && k != "al" {
			seedTrack = id
		}
		if ids, err := h.Srv.Rec.Radio(ctx, q.u.ID, artist, seedTrack, n); err == nil && len(ids) >= min(n, 8) {
			if ts, err := h.Lib.TracksByID(ctx, q.u.ID, ids); err == nil {
				songs := h.children(ctx, q.u.ID, ts)
				if strings.Contains(q.r.URL.Path, "Songs2") {
					h.ok(q, func(r *Response) { r.SimilarSongs2 = &Songs{Songs: songs} })
				} else {
					h.ok(q, func(r *Response) { r.SimilarSongs = &Songs{Songs: songs} })
				}
				return
			}
		}
	}
	same, _ := h.Lib.QueryTracks(ctx, q.u.ID, "WHERE t.artist_id=? AND t.album_id IS NULL AND t.present=1 ORDER BY random() LIMIT ?", artist, n/3+1)
	more, _ := h.Lib.QueryTracks(ctx, q.u.ID, `WHERE t.album_id IS NULL AND t.present=1
		AND t.artist_id IN (SELECT id FROM artists WHERE region=?) ORDER BY random() LIMIT ?`, region, n-len(same))
	songs := h.children(ctx, q.u.ID, append(same, more...))
	if strings.Contains(q.r.URL.Path, "Songs2") {
		h.ok(q, func(r *Response) { r.SimilarSongs2 = &Songs{Songs: songs} })
		return
	}
	h.ok(q, func(r *Response) { r.SimilarSongs = &Songs{Songs: songs} })
}

type searchRes struct {
	Artists []library.Artist
	Albums  []AlbumID3
	Tracks  []library.Track
}

// searchAll answers search2/search3 with singles only: songs outside any
// album, artists that have singles, and those artists' singles albums. An
// empty query lists everything (clients such as Symfonium use it to sync the
// whole library page by page).
func (h *Handler) searchAll(q *req) (*searchRes, error) {
	ctx := q.r.Context()
	query := strings.Trim(strings.TrimSpace(q.p("query")), `"`)
	ac, bc, sc := q.i("artistCount", 20), q.i("albumCount", 20), q.i("songCount", 20)
	ao, bo, so := q.i("artistOffset", 0), q.i("albumOffset", 0), q.i("songOffset", 0)
	clamp := func(n int) int {
		if n > 500 {
			return 500
		}
		if n < 0 {
			return 0
		}
		return n
	}
	ac, bc, sc = clamp(ac), clamp(bc), clamp(sc)
	res := &searchRes{Artists: []library.Artist{}, Albums: []AlbumID3{}, Tracks: []library.Track{}}
	page := func(n, off, total int) (int, int) {
		if off > total {
			off = total
		}
		return off, min(total, off+n)
	}
	singlesAlbums := func(as []library.Artist) {
		for _, a := range as {
			if sa, n := h.singlesAlbum(ctx, a); n > 0 {
				res.Albums = append(res.Albums, sa)
			}
		}
	}
	if h.full(q) {
		return h.searchFull(q, query, ac, bc, sc, ao, bo, so)
	}
	var err error
	if query == "" || query == "*" {
		if ac > 0 {
			if res.Artists, err = h.Lib.QueryArtists(ctx, q.u.ID, "WHERE a.present=1 AND "+hasSingles+" ORDER BY a.id LIMIT ? OFFSET ?", ac, ao); err != nil {
				return nil, err
			}
		}
		if bc > 0 {
			as, err := h.Lib.QueryArtists(ctx, q.u.ID, "WHERE a.present=1 AND "+hasSingles+" ORDER BY a.id LIMIT ? OFFSET ?", bc, bo)
			if err != nil {
				return nil, err
			}
			singlesAlbums(as)
		}
		if sc > 0 {
			if res.Tracks, err = h.Lib.QueryTracks(ctx, q.u.ID, "WHERE t.present=1 AND t.album_id IS NULL ORDER BY t.id LIMIT ? OFFSET ?", sc, so); err != nil {
				return nil, err
			}
		}
		return res, nil
	}
	r, err := h.Lib.Search(ctx, q.u.ID, query, 1000, 0, 100000, 0)
	if err != nil {
		return nil, err
	}
	var arts []library.Artist
	for _, a := range r.Artists {
		var n int
		h.S.DB.QueryRowContext(ctx, `SELECT count(*) FROM tracks WHERE artist_id=? AND album_id IS NULL AND present=1`, a.ID).Scan(&n)
		if n > 0 {
			arts = append(arts, a)
		}
	}
	i, j := page(ac, ao, len(arts))
	res.Artists = append(res.Artists, arts[i:j]...)
	i, j = page(bc, bo, len(arts))
	singlesAlbums(arts[i:j])
	var songs []library.Track
	for _, t := range r.Tracks {
		if t.AlbumID == 0 {
			songs = append(songs, t)
		}
	}
	i, j = page(sc, so, len(songs))
	res.Tracks = append(res.Tracks, songs[i:j]...)
	return res, nil
}

func (h *Handler) search3(q *req) {
	res, err := h.searchAll(q)
	if err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	ctx := q.r.Context()
	st := h.starTimes(ctx, q.u.ID, "artist")
	out := &SearchResult3{Artists: []ArtistRef{}, Albums: res.Albums, Songs: h.children(ctx, q.u.ID, res.Tracks)}
	for _, a := range res.Artists {
		out.Artists = append(out.Artists, h.artistRef(a, st))
	}
	h.ok(q, func(r *Response) { r.SearchResult3 = out })
}

func (h *Handler) search2(q *req) {
	res, err := h.searchAll(q)
	if err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	ctx := q.r.Context()
	st := h.starTimes(ctx, q.u.ID, "artist")
	out := &SearchResult2{Artists: []ArtistRef{}, Albums: albumChildren(res.Albums), Songs: h.children(ctx, q.u.ID, res.Tracks)}
	for _, a := range res.Artists {
		out.Artists = append(out.Artists, h.artistRef(a, st))
	}
	h.ok(q, func(r *Response) { r.SearchResult2 = out })
}

func (h *Handler) starredLists(q *req) ([]library.Artist, []library.Album, []library.Track, error) {
	ctx, u := q.r.Context(), q.u.ID
	ar, err := h.Lib.QueryArtists(ctx, u, `JOIN favorites fv2 ON fv2.user_id=? AND fv2.kind='artist' AND fv2.ref_id=a.id ORDER BY fv2.created_at DESC`, u)
	if err != nil {
		return nil, nil, nil, err
	}
	if h.full(q) {
		al, err := h.Lib.QueryAlbums(ctx, u, `JOIN favorites fv2 ON fv2.user_id=? AND fv2.kind='album' AND fv2.ref_id=a.id WHERE a.present=1 ORDER BY fv2.created_at DESC`, u)
		if err != nil {
			return nil, nil, nil, err
		}
		tr, err := h.Lib.QueryTracks(ctx, u, `JOIN favorites fv2 ON fv2.user_id=? AND fv2.kind='track' AND fv2.ref_id=t.id WHERE t.present=1 ORDER BY fv2.created_at DESC`, u)
		return ar, al, tr, err
	}
	tr, err := h.Lib.QueryTracks(ctx, u, `JOIN favorites fv2 ON fv2.user_id=? AND fv2.kind='track' AND fv2.ref_id=t.id WHERE t.present=1 AND t.album_id IS NULL ORDER BY fv2.created_at DESC`, u)
	return ar, []library.Album{}, tr, err
}

func (h *Handler) getStarred2(q *req) {
	ar, al, tr, err := h.starredLists(q)
	if err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	ctx := q.r.Context()
	st := h.starTimes(ctx, q.u.ID, "artist")
	out := &SearchResult3{Artists: []ArtistRef{}, Albums: h.albums(ctx, q.u.ID, al), Songs: h.children(ctx, q.u.ID, tr)}
	for _, a := range ar {
		out.Artists = append(out.Artists, h.artistRef(a, st))
	}
	h.ok(q, func(r *Response) { r.Starred2 = out })
}

func (h *Handler) getStarred(q *req) {
	ar, al, tr, err := h.starredLists(q)
	if err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	ctx := q.r.Context()
	st := h.starTimes(ctx, q.u.ID, "artist")
	out := &SearchResult2{Artists: []ArtistRef{}, Albums: albumChildren(h.albums(ctx, q.u.ID, al)), Songs: h.children(ctx, q.u.ID, tr)}
	for _, a := range ar {
		out.Artists = append(out.Artists, h.artistRef(a, st))
	}
	h.ok(q, func(r *Response) { r.Starred = out })
}

func (h *Handler) star(q *req, on bool) {
	ctx := q.r.Context()
	apply := func(kind string, id int64) {
		if id <= 0 {
			return
		}
		if on {
			h.S.DB.ExecContext(ctx, `INSERT OR IGNORE INTO favorites(user_id, kind, ref_id, created_at) VALUES(?,?,?,?)`, q.u.ID, kind, id, store.Now())
		} else {
			h.S.DB.ExecContext(ctx, `DELETE FROM favorites WHERE user_id=? AND kind=? AND ref_id=?`, q.u.ID, kind, id)
		}
	}
	for _, v := range q.all("id") {
		switch k, id := parseID(v); k {
		case "tr":
			apply("track", id)
		case "al":
			apply("album", id)
		case "ar":
			apply("artist", id)
		}
	}
	for _, v := range q.all("albumId") {
		if k, id := parseID(v); k == "al" {
			apply("album", id)
		}
	}
	for _, v := range q.all("artistId") {
		if k, id := parseID(v); k == "ar" {
			apply("artist", id)
		}
	}
	h.ok(q, nil)
}

func (h *Handler) scrobble(q *req) {
	ctx := q.r.Context()
	if q.p("submission") == "false" {
		// “正在播放”：管理后台的“正在听”以它为准
		if k, id := parseID(q.p("id")); k == "tr" && id > 0 && h.Srv != nil {
			h.Srv.NotePlaying(q.u.ID, q.p("c"), id, true)
		}
		h.ok(q, nil)
		return
	}
	for _, v := range q.all("id") {
		if k, id := parseID(v); k == "tr" && id > 0 {
			var dur int64
			h.S.DB.QueryRowContext(ctx, `SELECT duration_ms FROM tracks WHERE id=?`, id).Scan(&dur)
			api.RecordPlay(ctx, h.S.DB, q.u.ID, id, dur, "subsonic")
		}
	}
	h.ok(q, nil)
}

func plRef(p api.Playlist) PlaylistRef {
	r := PlaylistRef{ID: strconv.FormatInt(p.ID, 10), Name: p.Name, Comment: p.Comment, Owner: p.Owner, Public: p.Public,
		SongCount: p.NTracks, Duration: int(p.DurationMs / 1000), Created: p.CreatedAt, Changed: p.UpdatedAt}
	if p.CoverTrack > 0 {
		r.CoverArt = sid("tr", p.CoverTrack)
	}
	return r
}

func (h *Handler) getPlaylists(q *req) {
	ps, err := api.PlaylistsFor(q.r.Context(), h.S.DB, q.u.ID, "")
	if err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	out := &Playlists{Playlists: []PlaylistRef{}}
	for _, p := range ps {
		out.Playlists = append(out.Playlists, plRef(p))
	}
	h.ok(q, func(r *Response) { r.Playlists = out })
}

// playlistEntries returns the playlist's tracks as this client sees them (missing tracks
// dropped; album tracks dropped for singles-only clients) and each entry's position in
// playlist_tracks, so songIndexToRemove can be mapped back.
func (h *Handler) playlistEntries(ctx context.Context, u, id int64, full bool) ([]library.Track, []int, error) {
	ids, err := api.PlaylistTrackIDs(ctx, h.S.DB, id)
	if err != nil {
		return nil, nil, err
	}
	found, err := h.Lib.TracksByID(ctx, u, ids)
	if err != nil {
		return nil, nil, err
	}
	byID := make(map[int64]library.Track, len(found))
	for _, t := range found {
		byID[t.ID] = t
	}
	var ts []library.Track
	var pos []int
	for i, tid := range ids {
		if t, ok := byID[tid]; ok && (full || t.AlbumID == 0) {
			ts = append(ts, t)
			pos = append(pos, i)
		}
	}
	return ts, pos, nil
}

func (h *Handler) playlistFull(ctx context.Context, u, id int64, full bool) (*PlaylistFull, error) {
	ps, err := api.PlaylistsFor(ctx, h.S.DB, u, "AND p.id=?", id)
	if err != nil {
		return nil, err
	}
	if len(ps) == 0 {
		return nil, sql.ErrNoRows
	}
	ts, _, err := h.playlistEntries(ctx, u, id, full)
	if err != nil {
		return nil, err
	}
	ref := plRef(ps[0])
	ref.SongCount = len(ts)
	return &PlaylistFull{PlaylistRef: ref, Entries: h.children(ctx, u, ts)}, nil
}

func (h *Handler) getPlaylist(q *req) {
	id, _ := strconv.ParseInt(q.p("id"), 10, 64)
	p, err := h.playlistFull(q.r.Context(), q.u.ID, id, h.full(q))
	if err != nil {
		h.fail(q, 70, "playlist not found")
		return
	}
	h.ok(q, func(r *Response) { r.Playlist = p })
}

func songIDs(vals []string) []int64 {
	var out []int64
	for _, v := range vals {
		if k, id := parseID(v); k == "tr" && id > 0 {
			out = append(out, id)
		}
	}
	return out
}

func (h *Handler) ownPlaylist(ctx context.Context, u, id int64) bool {
	var owner int64
	return h.S.DB.QueryRowContext(ctx, `SELECT user_id FROM playlists WHERE id=?`, id).Scan(&owner) == nil && owner == u
}

func (h *Handler) createPlaylist(q *req) {
	ctx := q.r.Context()
	ids := songIDs(q.all("songId"))
	var id int64
	if pid := q.p("playlistId"); pid != "" {
		id, _ = strconv.ParseInt(pid, 10, 64)
		if !h.ownPlaylist(ctx, q.u.ID, id) {
			h.fail(q, 50, "not your playlist")
			return
		}
		if err := api.SetPlaylistTracks(ctx, h.S.DB, id, ids, false); err != nil {
			h.fail(q, 0, err.Error())
			return
		}
	} else {
		name := strings.TrimSpace(q.p("name"))
		if name == "" {
			h.fail(q, 10, "name is required")
			return
		}
		now := store.Now()
		res, err := h.S.DB.ExecContext(ctx, `INSERT INTO playlists(user_id, name, created_at, updated_at) VALUES(?,?,?,?)`, q.u.ID, name, now, now)
		if err != nil {
			h.fail(q, 0, err.Error())
			return
		}
		id, _ = res.LastInsertId()
		if len(ids) > 0 {
			api.SetPlaylistTracks(ctx, h.S.DB, id, ids, false)
		}
	}
	p, err := h.playlistFull(ctx, q.u.ID, id, h.full(q))
	if err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	h.ok(q, func(r *Response) { r.Playlist = p })
}

func (h *Handler) updatePlaylist(q *req) {
	ctx := q.r.Context()
	id, _ := strconv.ParseInt(q.p("playlistId"), 10, 64)
	if !h.ownPlaylist(ctx, q.u.ID, id) {
		h.fail(q, 50, "not your playlist")
		return
	}
	if v := strings.TrimSpace(q.p("name")); v != "" {
		h.S.DB.ExecContext(ctx, `UPDATE playlists SET name=? WHERE id=?`, v, id)
	}
	if _, ok := q.r.Form["comment"]; ok {
		h.S.DB.ExecContext(ctx, `UPDATE playlists SET comment=? WHERE id=?`, q.p("comment"), id)
	}
	if v := q.p("public"); v != "" {
		h.S.DB.ExecContext(ctx, `UPDATE playlists SET public=? WHERE id=?`, v == "true", id)
	}
	// songIndexToRemove counts entries as getPlaylist returned them to this client
	remove := map[int]bool{}
	if idx := q.all("songIndexToRemove"); len(idx) > 0 {
		_, pos, _ := h.playlistEntries(ctx, q.u.ID, id, h.full(q))
		for _, v := range idx {
			if n, err := strconv.Atoi(v); err == nil && n >= 0 && n < len(pos) {
				remove[pos[n]] = true
			}
		}
	}
	add := songIDs(q.all("songIdToAdd"))
	if len(remove) > 0 || len(add) > 0 {
		cur, _ := api.PlaylistTrackIDs(ctx, h.S.DB, id)
		var next []int64
		for i, t := range cur {
			if !remove[i] {
				next = append(next, t)
			}
		}
		next = append(next, add...)
		api.SetPlaylistTracks(ctx, h.S.DB, id, next, false)
	}
	h.S.DB.ExecContext(ctx, `UPDATE playlists SET updated_at=? WHERE id=?`, store.Now(), id)
	h.ok(q, nil)
}

func (h *Handler) deletePlaylist(q *req) {
	ctx := q.r.Context()
	id, _ := strconv.ParseInt(q.p("id"), 10, 64)
	if !h.ownPlaylist(ctx, q.u.ID, id) {
		h.fail(q, 50, "not your playlist")
		return
	}
	h.S.DB.ExecContext(ctx, `DELETE FROM playlists WHERE id=?`, id)
	h.ok(q, nil)
}

func (h *Handler) streamQuality(q *req) string {
	format := strings.ToLower(q.p("format"))
	br := q.i("maxBitRate", 0)
	switch {
	case format == "raw":
		return stream.QOrig
	case br > 0 && br <= 160:
		return stream.QLow
	case br > 0 && br <= 400, format == "mp3", format == "aac", format == "opus":
		return stream.QHigh
	}
	return stream.QLossless
}

// getVideos：MV 列表。扩展参数 artistId（只看某位歌手的）、offset、size（默认 120）
func (h *Handler) getVideos(q *req) {
	var artist int64
	if a := q.p("artistId"); a != "" {
		if k, id := parseID(a); k == "ar" {
			artist = id
		}
	}
	vs, err := h.Lib.Videos(q.r.Context(), artist, q.i("offset", 0), q.i("size", 120))
	if err != nil {
		h.fail(q, 0, err.Error())
		return
	}
	out := make([]Child, 0, len(vs))
	for _, v := range vs {
		c := Child{ID: "vi-" + v.FID, Title: v.Title, Artist: v.Artist, CoverArt: "vi-" + v.FID, Size: v.Size,
			Suffix: v.Ext, ContentType: mime.TypeByExtension("." + v.Ext), Type: "video", MediaType: "video", IsVideo: true}
		if v.ArtistID > 0 {
			c.ArtistID = sid("ar", v.ArtistID)
		}
		out = append(out, c)
	}
	h.ok(q, func(r *Response) { r.Videos = &Videos{Video: out} })
}

func (h *Handler) stream(q *req) {
	k, id := parseID(q.p("id"))
	if k == "pe" {
		h.streamEpisode(q, id)
		return
	}
	if k == "vi" {
		// MV：原样转发（客户端自己解码，支持拖动进度）
		src, err := h.Lib.VideoSource(q.r.Context(), strconv.FormatInt(id, 10))
		if err != nil {
			http.Error(q.w, "not found", 404)
			return
		}
		h.Stream.Serve(q.w, q.r, *src, stream.QOrig)
		return
	}
	if k != "tr" {
		http.Error(q.w, "not found", 404)
		return
	}
	src, err := h.Lib.Source(q.r.Context(), id)
	if err != nil {
		http.Error(q.w, "not found", 404)
		return
	}
	if h.Srv != nil {
		h.Srv.ProbeOnPlay(q.r.Context(), id, src)
		h.Srv.NotePlaying(q.u.ID, q.p("c"), id, false)
	}
	r := q.r
	if off := q.p("timeOffset"); off != "" {
		u := *r.URL
		v := u.Query()
		v.Set("t", off)
		u.RawQuery = v.Encode()
		r = r.Clone(r.Context())
		r.URL = &u
	}
	h.Stream.Serve(q.w, r, *src, h.streamQuality(q))
}

func (h *Handler) download(q *req) {
	k, id := parseID(q.p("id"))
	if k != "tr" {
		http.Error(q.w, "not found", 404)
		return
	}
	if h.Srv != nil {
		h.Srv.DownloadTrack(q.w, q.r, id)
		return
	}
	src, err := h.Lib.Source(q.r.Context(), id)
	if err != nil {
		http.Error(q.w, "not found", 404)
		return
	}
	h.Stream.Serve(q.w, q.r, *src, stream.QOrig)
}

func (h *Handler) getCoverArt(q *req) {
	k, id := parseID(q.p("id"))
	kind := map[string]string{"al": "album", "ar": "artist", "tr": "track", "as": "artist", "vi": "video"}[k]
	if k == "pc" {
		h.Srv.ServePodcastCover(q.w, q.r, q.u.ID, id, q.i("size", 600))
		return
	}
	if kind == "" {
		http.Error(q.w, "not found", 404)
		return
	}
	h.Srv.ServeCover(q.w, q.r, kind, id, q.i("size", 600))
}

var reLRC = regexp.MustCompile(`\[(\d{1,3}):(\d{1,2})(?:[.:](\d{1,3}))?\]`)

func structured(lrc string) ([]LyricLine, bool) {
	var lines []LyricLine
	synced := lyrics.IsSynced(lrc)
	for _, raw := range strings.Split(strings.ReplaceAll(lrc, "\r", ""), "\n") {
		ms := reLRC.FindAllStringSubmatch(raw, -1)
		text := strings.TrimSpace(reLRC.ReplaceAllString(raw, ""))
		if !synced {
			if strings.HasPrefix(strings.TrimSpace(raw), "[") && strings.Contains(raw, ":") && !strings.Contains(raw, "]") {
				continue
			}
			lines = append(lines, LyricLine{Value: text})
			continue
		}
		for _, m := range ms {
			mm, _ := strconv.ParseInt(m[1], 10, 64)
			ss, _ := strconv.ParseInt(m[2], 10, 64)
			frac := int64(0)
			if m[3] != "" {
				frac, _ = strconv.ParseInt(m[3], 10, 64)
				switch len(m[3]) {
				case 1:
					frac *= 100
				case 2:
					frac *= 10
				}
			}
			start := mm*60000 + ss*1000 + frac
			lines = append(lines, LyricLine{Start: &start, Value: text})
		}
	}
	return lines, synced
}

func (h *Handler) getLyricsBySongID(q *req) {
	ctx := q.r.Context()
	_, id := parseID(q.p("id"))
	t, err := h.Lib.Track(ctx, q.u.ID, id)
	if err != nil {
		h.fail(q, 70, "song not found")
		return
	}
	out := &LyricsList{StructuredLyrics: []StructuredLyrics{}}
	if _, lrc, err := h.Srv.LyricsFor(ctx, q.u, id, false); err == nil && strings.TrimSpace(lrc) != "" {
		lines, synced := structured(lrc)
		sort := lines
		if synced {
			sortLines(sort)
		}
		out.StructuredLyrics = append(out.StructuredLyrics, StructuredLyrics{Lang: "und", Synced: synced, DisplayArtist: t.Artist, DisplayTitle: t.Title, Lines: sort})
	}
	h.ok(q, func(r *Response) { r.LyricsList = out })
}

func sortLines(l []LyricLine) {
	for i := 1; i < len(l); i++ {
		for j := i; j > 0 && *l[j].Start < *l[j-1].Start; j-- {
			l[j], l[j-1] = l[j-1], l[j]
		}
	}
}

func (h *Handler) getLyrics(q *req) {
	ctx := q.r.Context()
	artist, title := q.p("artist"), q.p("title")
	out := &Lyrics{Artist: artist, Title: title}
	var id int64
	h.S.DB.QueryRowContext(ctx, `SELECT t.id FROM tracks t WHERE t.present=1 AND t.title=? AND (?='' OR t.artist LIKE '%'||?||'%') LIMIT 1`, title, artist, artist).Scan(&id)
	if id > 0 {
		if _, lrc, err := h.Srv.LyricsFor(ctx, q.u, id, false); err == nil {
			lines, _ := structured(lrc)
			var b strings.Builder
			for _, l := range lines {
				b.WriteString(l.Value)
				b.WriteByte('\n')
			}
			out.Value = strings.TrimSpace(b.String())
		}
	}
	h.ok(q, func(r *Response) { r.Lyrics = out })
}

func (h *Handler) getUser(q *req) {
	h.ok(q, func(r *Response) {
		r.User = &User{Username: q.u.Username, AdminRole: q.u.IsAdmin, StreamRole: true, DownloadRole: true, PlaylistRole: true,
			CoverArtRole: true, ScrobblingEnabled: true, Folders: []int{1}}
	})
}

func (h *Handler) getScanStatus(q *req) {
	var n int64
	h.S.DB.QueryRowContext(q.r.Context(), `SELECT count(*) FROM tracks WHERE present=1`).Scan(&n)
	scanning := h.Srv != nil && h.Srv.Scanning != nil && h.Srv.Scanning()
	h.ok(q, func(r *Response) { r.ScanStatus = &ScanStatus{Scanning: scanning, Count: n} })
}

func (h *Handler) startScan(q *req) {
	if q.u != nil && q.u.IsAdmin && h.Srv != nil && h.Srv.Scan != nil {
		go h.Srv.Scan(context.Background(), false)
	}
	h.getScanStatus(q)
}
