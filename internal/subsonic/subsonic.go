// Package subsonic implements the Subsonic / OpenSubsonic REST API so that
// existing apps (Amplayer, JTplayer, Feishin, Symfonium, DSub…) can use the
// Music library. Authentication uses each user's separate app password.
package subsonic

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"smplayer/internal/api"
	"smplayer/internal/auth"
	"smplayer/internal/library"
	"smplayer/internal/store"
	"smplayer/internal/stream"
)

const apiVersion = "1.16.1"

type Handler struct {
	S      *store.Store
	Lib    *library.Lib
	Auth   *auth.Auth
	Stream *stream.Streamer
	Srv    *api.Server
}

func New(s *store.Store, lib *library.Lib, a *auth.Auth, st *stream.Streamer, srv *api.Server) *Handler {
	return &Handler{S: s, Lib: lib, Auth: a, Stream: st, Srv: srv}
}

type req struct {
	w    http.ResponseWriter
	r    *http.Request
	u    *auth.User
	json bool
	cb   string
}

func (q *req) p(k string) string { return q.r.Form.Get(k) }
func (q *req) all(k string) []string {
	return q.r.Form[k]
}
func (q *req) i(k string, def int) int {
	if v, err := strconv.Atoi(q.p(k)); err == nil {
		return v
	}
	return def
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	name := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/rest/"), ".view")
	f := r.Form.Get("f")
	q := &req{w: w, r: r, json: f == "json" || f == "jsonp", cb: r.Form.Get("callback")}
	u, code, msg := h.authenticate(r)
	if u == nil {
		h.fail(q, code, msg)
		return
	}
	q.u = u
	h.Auth.DeviceSeen(u.ID, r.Form.Get("c"), h.Auth.ClientIP(r), r.UserAgent())
	r = r.WithContext(api.WithUser(r.Context(), u))
	q.r = r
	fn, ok := h.routes()[name]
	if !ok {
		h.fail(q, 0, "unknown method: "+name)
		return
	}
	fn(q)
}

func (h *Handler) authenticate(r *http.Request) (*auth.User, int, string) {
	f := r.Form
	if f.Get("apiKey") != "" {
		return nil, 42, "apiKey authentication is not supported; sign in with your account password"
	}
	user := f.Get("u")
	if user == "" {
		return nil, 10, "required parameter u is missing"
	}
	p := f.Get("p")
	switch {
	case p != "":
		if strings.HasPrefix(p, "enc:") {
			b, err := hex.DecodeString(p[4:])
			if err != nil {
				return nil, 40, "wrong username or password"
			}
			p = string(b)
		}
		// 和网页登录共用失败计数：网页锁住以后这里也不能继续猜密码
		if !auth.PlausibleUsername(user) {
			return nil, 40, "wrong username or password"
		}
		keys := auth.LoginKeys(user, h.Auth.ClientIP(r))
		if h.Auth.Limit.Blocked(keys) {
			return nil, 40, "too many failed attempts, try again in 15 minutes"
		}
		u, err := h.Auth.SubsonicLogin(r.Context(), user, p)
		if err == nil {
			return u, 0, ""
		}
		if errors.Is(err, auth.ErrExpired) {
			// 密码是对的：不算猜密码，直接告诉 App 账号到期了
			return nil, 40, err.Error()
		}
		h.Auth.Limit.NoteKeys(keys)
	case f.Get("t") != "":
		return nil, 41, "token authentication is not supported; sign in with your account password"
	default:
		return nil, 10, "required authentication parameters are missing"
	}
	return nil, 40, "wrong username or password"
}

func base() *Response {
	return &Response{Xmlns: "http://subsonic.org/restapi", Status: "ok", Version: apiVersion, Type: "smplayer", ServerVersion: "1.0", OpenSubsonic: true}
}

func (h *Handler) write(q *req, resp *Response) {
	if q.json {
		body, _ := json.Marshal(map[string]*Response{"subsonic-response": resp})
		if q.cb != "" && regexp.MustCompile(`^[A-Za-z_$][\w$.]*$`).MatchString(q.cb) {
			q.w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprintf(q.w, "%s(%s)", q.cb, body)
			return
		}
		q.w.Header().Set("Content-Type", "application/json; charset=utf-8")
		q.w.Write(body)
		return
	}
	q.w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	q.w.Write([]byte(xml.Header))
	xml.NewEncoder(q.w).Encode(resp)
}

func (h *Handler) ok(q *req, fill func(*Response)) {
	r := base()
	if fill != nil {
		fill(r)
	}
	h.write(q, r)
}

func (h *Handler) fail(q *req, code int, msg string) {
	r := base()
	r.Status = "failed"
	r.Error = &Error{Code: code, Message: msg}
	h.write(q, r)
}

// --- id mapping ---

func parseID(s string) (string, int64) {
	k, v, ok := strings.Cut(s, "-")
	if !ok {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return "", 0
		}
		return "tr", n // bare numbers are song ids
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return "", 0
	}
	return k, n
}

func sid(prefix string, id int64) string { return prefix + "-" + strconv.FormatInt(id, 10) }

func iso(t string) string {
	if t == "" {
		return time.Now().UTC().Format(time.RFC3339)
	}
	return t
}

func (h *Handler) starTimes(ctx context.Context, u int64, kind string) map[int64]string {
	out := map[int64]string{}
	rows, err := h.S.DB.QueryContext(ctx, `SELECT ref_id, created_at FROM favorites WHERE user_id=? AND kind=?`, u, kind)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var t string
		rows.Scan(&id, &t)
		out[id] = t
	}
	return out
}

var mimeOf = map[string]string{"mp3": "audio/mpeg", "flac": "audio/flac", "wav": "audio/wav", "ape": "audio/x-ape",
	"dsf": "audio/x-dsf", "dff": "audio/x-dff", "dts": "audio/vnd.dts", "m4a": "audio/mp4", "ogg": "audio/ogg"}

func (h *Handler) child(t library.Track, starred map[int64]string) Child {
	c := Child{ID: sid("tr", t.ID), Title: t.Title, Album: t.Album, Artist: t.Artist, Track: t.TrackNo, Year: t.Year,
		CoverArt: sid("tr", t.ID), Size: t.Size, Suffix: t.Ext, ContentType: mimeOf[t.Ext], Duration: int(t.DurationMs / 1000),
		DiscNumber: t.Disc, Created: iso(t.CreatedAt), Type: "music", MediaType: "song", SampleRate: t.SampleRate, BitDepth: t.Bits}
	if c.ContentType == "" {
		c.ContentType = "application/octet-stream"
	}
	if t.GainDb != nil {
		c.ReplayGain = &ReplayGain{TrackGain: *t.GainDb}
		if t.Peak != nil {
			c.ReplayGain.TrackPeak = *t.Peak
		}
	}
	if t.BPM != nil {
		c.BPM = int(math.Round(*t.BPM))
	}
	if t.AlbumID > 0 {
		c.AlbumID = sid("al", t.AlbumID)
	} else {
		c.AlbumID = sid("as", t.ArtistID)
		if c.Album == "" {
			c.Album = "单曲"
		}
	}
	c.Parent = c.AlbumID
	if t.ArtistID > 0 {
		c.ArtistID = sid("ar", t.ArtistID)
	}
	if out, direct := stream.OrigOutput(t.Ext, t.Cue); !direct {
		// CUE segments and formats that are always transcoded (APE, DSD, …)
		// arrive as FLAC/MP3; the source size says nothing about that output
		c.Suffix, c.ContentType, c.Size = out, mimeOf[out], 0
	} else if t.DurationMs > 0 && t.Size > 0 {
		c.BitRate = int(t.Size * 8 / t.DurationMs)
	}
	c.Path = fmt.Sprintf("%s/%s/%s.%s", safe(t.Artist), safe(c.Album), safe(t.Title), c.Suffix)
	if s, ok := starred[t.ID]; ok {
		c.Starred = s
	}
	return c
}

func safe(s string) string { return strings.ReplaceAll(s, "/", "_") }

func (h *Handler) children(ctx context.Context, u int64, ts []library.Track) []Child {
	st := h.starTimes(ctx, u, "track")
	rt := api.Ratings(ctx, h.S.DB, u, "track")
	out := make([]Child, 0, len(ts))
	for _, t := range ts {
		c := h.child(t, st)
		c.UserRating = rt[t.ID]
		c.Why = t.Why
		out = append(out, c)
	}
	return out
}

func albumID3(a library.Album, starred map[int64]string) AlbumID3 {
	x := AlbumID3{ID: sid("al", a.ID), Name: a.Title, Title: a.Title, Artist: a.Artist, CoverArt: sid("al", a.ID),
		SongCount: a.NTracks, Duration: int(a.DurationMs / 1000), Created: iso(a.AddedAt), Year: a.Year, Version: a.Edition}
	if a.ArtistID > 0 {
		x.ArtistID = sid("ar", a.ArtistID)
		x.Parent = x.ArtistID
	}
	if s, ok := starred[a.ID]; ok {
		x.Starred = s
	}
	return x
}

func (h *Handler) albums(ctx context.Context, u int64, as []library.Album) []AlbumID3 {
	st := h.starTimes(ctx, u, "album")
	rt := api.Ratings(ctx, h.S.DB, u, "album")
	out := make([]AlbumID3, 0, len(as))
	for _, a := range as {
		x := albumID3(a, st)
		x.UserRating = rt[a.ID]
		out = append(out, x)
	}
	return out
}

func (h *Handler) artistRef(a library.Artist, starred map[int64]string) ArtistRef {
	x := ArtistRef{ID: sid("ar", a.ID), Name: a.Name, AlbumCount: a.NAlbums, Region: a.Region, Kind: a.Kind, SongCount: a.NTracks}
	if a.CoverAlbumID > 0 || a.HasImage {
		x.CoverArt = sid("ar", a.ID)
	}
	if s, ok := starred[a.ID]; ok {
		x.Starred = s
	}
	return x
}

// singlesAlbum is the virtual album holding an artist's loose singles.
func (h *Handler) singlesAlbum(ctx context.Context, a library.Artist) (AlbumID3, int) {
	var n, dur int
	var added string
	h.S.DB.QueryRowContext(ctx, `SELECT count(*), COALESCE(sum(duration_ms),0)/1000, COALESCE(max(added_at),'') FROM tracks WHERE artist_id=? AND album_id IS NULL AND present=1`, a.ID).Scan(&n, &dur, &added)
	return AlbumID3{ID: sid("as", a.ID), Name: a.Name + " · 单曲", Title: a.Name + " · 单曲", Artist: a.Name, ArtistID: sid("ar", a.ID),
		Parent: sid("ar", a.ID), CoverArt: sid("ar", a.ID), SongCount: n, Duration: dur, Created: iso(added)}, n
}
