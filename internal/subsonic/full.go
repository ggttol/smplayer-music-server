package subsonic

import (
	"sort"
	"strings"

	"smplayer/internal/library"
)

func (h *Handler) isLocal() bool {
	return h.Srv != nil && h.Srv.Src != nil && h.Srv.Src.Mode() == "local"
}

// Local library mode exposes the full library (albums + singles) to every
// Subsonic client. In CD2 mode, full-library clients (JTplayer, Amplayer,
// Subsonic Music, SMPlayer Android) get real albums plus singles, while other
// clients keep the singles-only view for backward compatibility.
func (h *Handler) full(q *req) bool {
	if h.isLocal() {
		return true
	}
	switch strings.ToLower(q.p("c")) {
	case "jtplayer", "amplayer", "subsonicmusic", "smplayer-android":
		return true
	}
	return false
}

// artistScope 追加到艺人查询（别名 a）：只给单曲的客户端只列有单曲的艺人
func (h *Handler) artistScope(q *req) string {
	if h.full(q) {
		return ""
	}
	return " AND " + hasSingles
}

func pageOf[T any](s []T, off, n int) []T {
	if off > len(s) {
		off = len(s)
	}
	return s[off:min(len(s), off+n)]
}

// albumList answers getAlbumList(2). 完整曲库：真实专辑和单曲专辑合在一起排（各自是独立的卡片）。
func (h *Handler) albumList(q *req) ([]AlbumID3, error) {
	size := q.i("size", 10)
	if size <= 0 {
		size = 10
	}
	if size > 500 {
		size = 500
	}
	off := max(0, q.i("offset", 0))
	if !h.full(q) {
		return h.singlesAlbumList(q, size, off)
	}
	ctx := q.r.Context()
	typ := q.p("type")
	// 扩展参数 region=华语/欧美/日本/韩国/其他：只列这个地区歌手的专辑（和网页专辑页一样）
	region := q.p("region")
	switch typ {
	case "byGenre":
		return []AlbumID3{}, nil
	case "byYear":
		from, to := q.i("fromYear", 0), q.i("toYear", 9999)
		order := "ASC"
		if from > to {
			from, to, order = to, from, "DESC"
		}
		where, args := "WHERE a.present=1 AND a.year BETWEEN ? AND ?", []any{from, to}
		if region != "" {
			where, args = where+" AND ar.region=?", append(args, region)
		}
		as, err := h.Lib.QueryAlbums(ctx, q.u.ID, where+" ORDER BY a.year "+order+", a.id LIMIT ? OFFSET ?", append(args, size, off)...)
		if err != nil {
			return nil, err
		}
		return h.albums(ctx, q.u.ID, as), nil
	}
	n := off + size
	mixed := n <= 500
	// 扩展参数 albumsOnly=true：只要真实专辑，不混“X · 单曲”（Subsonic Music 的专辑页用）
	if q.p("albumsOnly") == "true" {
		mixed = false
	}
	switch typ {
	case "alphabeticalByName", "alphabeticalByArtist", "highest", "hires":
		mixed = false // 单曲专辑没有专辑名、评分可排，这几种只列真实专辑（hires 是扩展：Hi-Res 专辑）
	}
	if region != "" {
		mixed = false
	}
	if !mixed {
		as, err := h.Lib.AlbumList(ctx, q.u.ID, typ, region, off, size)
		if err != nil {
			return nil, err
		}
		return h.albums(ctx, q.u.ID, as), nil
	}
	real, err := h.Lib.AlbumList(ctx, q.u.ID, typ, "", 0, n)
	if err != nil {
		return nil, err
	}
	singles, err := h.singlesAlbumList(q, n, 0)
	if err != nil {
		return nil, err
	}
	return pageOf(mergeAlbums(typ, h.albums(ctx, q.u.ID, real), singles), off, size), nil
}

// mergeAlbums 最近添加按加入时间合并，其余交替排列（两边各自已经排好序）
func mergeAlbums(typ string, a, b []AlbumID3) []AlbumID3 {
	out := make([]AlbumID3, 0, len(a)+len(b))
	if typ == "" || typ == "newest" {
		out = append(append(out, a...), b...)
		sort.SliceStable(out, func(i, j int) bool { return out[i].Created > out[j].Created })
		return out
	}
	for i := 0; i < len(a) || i < len(b); i++ {
		if i < len(a) {
			out = append(out, a[i])
		}
		if i < len(b) {
			out = append(out, b[i])
		}
	}
	return out
}

// searchFull: search2/3 for full-library clients — 艺人、真实专辑 + 匹配到的艺人的单曲专辑、所有歌曲
func (h *Handler) searchFull(q *req, query string, ac, bc, sc, ao, bo, so int) (*searchRes, error) {
	ctx := q.r.Context()
	res := &searchRes{Artists: []library.Artist{}, Albums: []AlbumID3{}, Tracks: []library.Track{}}
	var err error
	if query == "" || query == "*" {
		if ac > 0 {
			if res.Artists, err = h.Lib.QueryArtists(ctx, q.u.ID, "WHERE a.present=1 ORDER BY a.id LIMIT ? OFFSET ?", ac, ao); err != nil {
				return nil, err
			}
		}
		if bc > 0 {
			as, err := h.Lib.QueryAlbums(ctx, q.u.ID, "WHERE a.present=1 ORDER BY a.id LIMIT ? OFFSET ?", bc, bo)
			if err != nil {
				return nil, err
			}
			res.Albums = h.albums(ctx, q.u.ID, as)
		}
		if sc > 0 {
			if res.Tracks, err = h.Lib.QueryTracks(ctx, q.u.ID, "WHERE t.present=1 ORDER BY t.id LIMIT ? OFFSET ?", sc, so); err != nil {
				return nil, err
			}
		}
		return res, nil
	}
	r, err := h.Lib.Search(ctx, q.u.ID, query, ao+ac, bo+bc, so+sc, 0)
	if err != nil {
		return nil, err
	}
	res.Artists = pageOf(r.Artists, ao, ac)
	albums := h.albums(ctx, q.u.ID, r.Albums)
	for _, a := range r.Artists {
		if len(albums) >= bo+bc {
			break
		}
		if sa, n := h.singlesAlbum(ctx, a); n > 0 {
			albums = append(albums, sa)
		}
	}
	res.Albums = pageOf(albums, bo, bc)
	res.Tracks = pageOf(r.Tracks, so, sc)
	return res, nil
}
