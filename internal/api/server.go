// Package api is Music's HTTP layer: JSON API for the web client, media
// endpoints, the Subsonic API mount and the embedded single-page app.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"smplayer/internal/art"
	"smplayer/internal/auth"
	"smplayer/internal/config"
	"smplayer/internal/jobs"
	"smplayer/internal/library"
	"smplayer/internal/podcast"
	"smplayer/internal/recommend"
	"smplayer/internal/storage"
	"smplayer/internal/store"
	"smplayer/internal/stream"
)

type Server struct {
	S              *store.Store
	Lib            *library.Lib
	Auth           *auth.Auth
	Setup          *auth.SetupState
	Stream         *stream.Streamer
	Art            *art.Art
	Src            storage.Source
	Jobs           *jobs.Runner
	Rec            *recommend.Engine
	Lyr            *jobs.LyricsJob
	Net            *podcast.Net // podcast feeds, remote audio relay
	Log            *slog.Logger
	Web            fs.FS // the player's built SPA (may be nil in dev)
	Admin          fs.FS // the admin console's built SPA, served under /admin/
	Subsonic       http.Handler
	Import         func(ctx context.Context) (string, error)
	Scan           func(ctx context.Context, allowRemovals bool) (string, error)
	Scanning       func() bool
	OnlineMetadata bool
	SourceURL      string
	// Probe scans one file right away (durations for tracks being played).
	Probe func(ctx context.Context, fid string) error
	// AndroidDir: the Android app's version.json and smplayer.apk (/android)
	AndroidDir string

	// the admin console
	Version       string
	BackupDir     string
	Defaults      Settings       // from the config file
	ApplySettings func(Settings) // pushes settings into the running parts
	Fixed         [][2]string    // what only the config file sets, for display
	settings      Settings       // in force now (settingsMu)

	probing sync.Map
	homes   sync.Map // user id -> homeCache
	playing sync.Map // user id + client -> playing

	statusMu    sync.Mutex
	statusCache statusSlow
	lyricCounts struct {
		sync.Mutex
		at time.Time
		v  map[string]int64
	}
}

type ctxKey int

const userKey ctxKey = 1

func UserFrom(ctx context.Context) *auth.User {
	u, _ := ctx.Value(userKey).(*auth.User)
	return u
}

func WithUser(ctx context.Context, u *auth.User) context.Context {
	return context.WithValue(ctx, userKey, u)
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	pub := func(p string, h http.HandlerFunc) { mux.HandleFunc(p, h) }
	usr := func(p string, h http.HandlerFunc) { mux.Handle(p, s.requireUser(h, false)) }
	adm := func(p string, h http.HandlerFunc) { mux.Handle(p, s.requireUser(h, true)) }

	pub("POST /api/auth/login", s.login)
	pub("POST /api/auth/register", s.register)
	pub("POST /api/auth/logout", s.logout)
	pub("POST /api/setup", s.setup)
	pub("GET /android", s.androidPage)
	pub("GET /android/{$}", s.androidPage)
	pub("GET /android/{file}", s.androidFile)
	pub("GET /api/health", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, map[string]any{"ok": true}) })
	// 登录页和前端要知道首次设置状态、注册模式、曲库模式、在线元数据状态及开源地址（AGPL-3.0 §13）
	pub("GET /api/auth/mode", func(w http.ResponseWriter, r *http.Request) {
		mode := "local"
		if s.Src != nil {
			mode = s.Src.Mode()
		}
		srcURL := s.SourceURL
		if srcURL == "" {
			srcURL = config.DefaultSourceURL
		}
		setupNeeded := false
		if n, err := s.Auth.UserCount(r.Context()); err == nil {
			setupNeeded = n == 0
			if n > 0 && s.Setup != nil {
				s.Setup.Invalidate()
			}
		}
		writeJSON(w, map[string]any{
			"open_signup":     s.Auth.OpenSignup.Load(),
			"library_mode":    mode,
			"online_metadata": s.OnlineMetadata,
			"source_url":      srcURL,
			"setup_needed":    setupNeeded,
		})
	})

	usr("GET /api/me", s.me)
	usr("PUT /api/me/settings", s.putSettings)
	usr("POST /api/me/password", s.changePassword)
	usr("POST /api/me/username", s.changeUsername)

	usr("GET /api/home", s.home)
	usr("GET /api/artists", s.artists)
	usr("GET /api/artists/{id}", s.artist)
	usr("GET /api/artists/{id}/tracks", s.artistTracks)
	usr("GET /api/albums", s.albums)
	usr("GET /api/albums/{id}", s.album)
	usr("GET /api/tracks/{id}", s.track)
	usr("POST /api/tracks/batch", s.tracksBatch)
	usr("GET /api/search", s.search)
	usr("GET /api/random", s.random)
	usr("GET /api/radio", s.radio)
	usr("GET /api/daily", s.daily)
	usr("GET /api/mixes", s.mixList)
	usr("GET /api/mixes/{id}", s.mixOne)
	usr("GET /api/mixes/{id}/sources", s.mixSources)
	usr("GET /api/videos", s.videos)

	usr("GET /api/stream/{id}", s.streamTrack)
	usr("GET /api/download/{id}", s.downloadTrack)
	usr("HEAD /api/stream/{id}", s.streamTrack)
	usr("GET /api/video/{fid}", s.streamVideo)
	usr("GET /api/cover/{kind}/{id}", s.cover)
	usr("GET /api/lyrics/{id}", s.lyrics)

	usr("GET /api/favorites/{kind}", s.favorites)
	usr("PUT /api/favorites/{kind}/{id}", s.addFavorite)
	usr("DELETE /api/favorites/{kind}/{id}", s.delFavorite)

	usr("GET /api/playlists", s.playlists)
	usr("POST /api/playlists", s.createPlaylist)
	usr("GET /api/playlists/{id}", s.playlist)
	usr("PATCH /api/playlists/{id}", s.updatePlaylist)
	usr("DELETE /api/playlists/{id}", s.deletePlaylist)
	usr("POST /api/playlists/{id}/tracks", s.addPlaylistTracks)
	usr("PUT /api/playlists/{id}/tracks", s.setPlaylistTracks)

	usr("POST /api/plays", s.recordPlay)
	usr("GET /api/history", s.history)
	usr("GET /api/stats", s.stats)
	usr("GET /api/player", s.getPlayer)

	usr("GET /api/ratings", s.ratings)
	usr("PUT /api/ratings/{kind}/{id}", s.putRating)
	usr("GET /api/me/data/{k}", s.getUserData)
	usr("PUT /api/me/data/{k}", s.putUserData)
	usr("POST /api/smart/generate", s.smartGenerate)

	usr("GET /api/radios", s.radios)
	usr("POST /api/radios", s.saveRadio)
	usr("PUT /api/radios/{id}", s.saveRadio)
	usr("DELETE /api/radios/{id}", s.deleteRadio)
	usr("GET /api/radios/{id}/stream", s.radioStream)

	usr("GET /api/podcasts", s.podcasts)
	usr("POST /api/podcasts", s.addPodcast)
	usr("GET /api/podcasts/newest", s.newestEpisodes)
	usr("POST /api/podcasts/refresh", s.refreshPodcasts)
	usr("GET /api/podcasts/{id}", s.podcastOne)
	usr("DELETE /api/podcasts/{id}", s.deletePodcast)
	usr("POST /api/podcasts/{id}/refresh", s.refreshPodcasts)
	usr("GET /api/podcasts/{id}/cover", s.podcastCover)
	usr("GET /api/episodes/{id}/stream", s.episodeStream)
	usr("HEAD /api/episodes/{id}/stream", s.episodeStream)
	usr("PUT /api/player", s.putPlayer)

	adm("GET /api/admin/status", s.adminStatus)
	adm("GET /api/admin/live", s.adminLive)
	adm("GET /api/admin/settings", s.adminSettings)
	adm("PUT /api/admin/settings", s.adminPutSettings)
	adm("GET /api/admin/users/{id}", s.adminUser)
	adm("DELETE /api/admin/users/{id}/sessions/{sid}", s.adminKickSession)
	adm("GET /api/admin/jobs/{name}/failures", s.adminJobFailures)
	adm("GET /api/admin/lyrics", s.adminLyrics)
	adm("GET /api/admin/lyrics/counts", s.adminLyricsCounts)
	adm("GET /api/admin/lyrics/{id}", s.adminLyricsOne)
	adm("POST /api/admin/lyrics/{id}/refetch", s.adminLyricsRefetch)
	adm("DELETE /api/admin/lyrics/{id}", s.adminLyricsRemove)
	adm("GET /api/admin/backups", s.adminBackups)
	adm("POST /api/admin/backups", s.adminBackupNow)
	adm("GET /api/admin/backups/{name}", s.adminBackupFile)
	adm("POST /api/admin/cache/clear", s.adminClearCache)
	adm("POST /api/admin/covers/bad", s.adminCoversBad)
	adm("GET /api/admin/users", s.adminUsers)
	adm("POST /api/admin/users", s.adminCreateUsers)
	adm("POST /api/admin/users/batch", s.adminBatchUsers)
	adm("PATCH /api/admin/users/{id}", s.adminUpdateUser)
	adm("GET /api/admin/invites", s.adminInvites)
	adm("POST /api/admin/invites", s.adminCreateInvite)
	adm("POST /api/admin/jobs/{name}/{action}", s.adminJob)
	adm("POST /api/admin/import", s.adminImport)
	adm("POST /api/admin/scan", s.adminScan)

	if s.Subsonic != nil {
		mux.Handle("/rest/", s.Subsonic)
	}
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { httpErr(w, http.StatusNotFound, "not found") })
	// the admin console is a front end of its own under /admin/
	mux.HandleFunc("/admin", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/admin/", http.StatusFound) })
	mux.Handle("/admin/", http.StripPrefix("/admin", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { serveSPA(w, r, s.Admin) })))
	mux.HandleFunc("/", s.spa)
	return securityHeaders(s.recoverer(s.csrf(mux)))
}

// securityHeaders: no MIME sniffing, no framing (clickjacking), no full URLs in
// Referer to other sites, and HTTPS only from now on once a browser has seen it.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		if r.TLS != nil {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

// csrf rejects cross-site state-changing requests: the SPA always sends the
// X-SMPlayer header (or the pre-rename X-Music / X-GTM) (custom headers cannot be sent cross-origin without CORS).
func (s *Server) csrf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("X-SMPlayer") != "1" && r.Header.Get("X-Music") != "1" && r.Header.Get("X-GTM") != "1" {
			httpErr(w, http.StatusForbidden, "missing X-SMPlayer header")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				s.Log.Error("panic", "path", r.URL.Path, "err", v)
				httpErr(w, 500, "internal error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireUser(h http.HandlerFunc, admin bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := auth.SessionCookie(r)
		if err != nil {
			httpErr(w, http.StatusUnauthorized, "请先登录")
			return
		}
		u, err := s.Auth.Session(r.Context(), c.Value)
		if errors.Is(err, auth.ErrExpired) {
			// the session stays: once the account is renewed it works again
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusUnauthorized)
			json.NewEncoder(w).Encode(map[string]any{"error": err.Error(), "expired": true})
			return
		}
		if err != nil {
			httpErr(w, http.StatusUnauthorized, "请先登录")
			return
		}
		if expected := r.Header.Get("X-SMPlayer-User"); expected != "" && expected != strconv.FormatInt(u.ID, 10) {
			httpErr(w, http.StatusUnauthorized, "浏览器登录账号已切换")
			return
		}
		s.Auth.SessionSeen(c.Value, s.Auth.ClientIP(r))
		if c.Name == auth.OldCookieName {
			// signed in before the rename: move the session to the new cookie
			s.Auth.SetCookie(w, c.Value)
			http.SetCookie(w, &http.Cookie{Name: auth.OldCookieName, Value: "", Path: "/", HttpOnly: true, Secure: s.Auth.Secure, MaxAge: -1})
		}
		if admin && !u.IsAdmin {
			httpErr(w, http.StatusForbidden, "需要管理员权限")
			return
		}
		h(w, r.WithContext(WithUser(r.Context(), u)))
	})
}

func (s *Server) spa(w http.ResponseWriter, r *http.Request) { serveSPA(w, r, s.Web) }

// serveSPA serves a built single-page app: its files, and index.html for
// every other path (the app's own routes).
func serveSPA(w http.ResponseWriter, r *http.Request, web fs.FS) {
	if web == nil {
		http.Error(w, "web client not built", http.StatusNotFound)
		return
	}
	p := strings.TrimPrefix(r.URL.Path, "/")
	if p != "" {
		if f, err := web.Open(p); err == nil {
			st, _ := f.Stat()
			f.Close()
			if st != nil && !st.IsDir() {
				if strings.HasPrefix(p, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else if p == "sw.js" {
					w.Header().Set("Cache-Control", "no-cache")
				}
				http.FileServerFS(web).ServeHTTP(w, r)
				return
			}
		}
	}
	// a missing script/style is a 404, not the page itself (that turns a stale build into a blank page)
	if strings.HasPrefix(p, "assets/") {
		http.NotFound(w, r)
		return
	}
	idx, err := fs.ReadFile(web, "index.html")
	if err != nil {
		http.Error(w, "web client not built", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(idx)
}

// --- helpers ---

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func httpErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errNotFound), errors.Is(err, errNoRows):
		httpErr(w, http.StatusNotFound, "不存在")
	case errors.Is(err, context.Canceled):
	default:
		s.Log.Error("api error", "err", err)
		httpErr(w, 500, "服务器错误")
	}
}

var errNotFound = errors.New("not found")

func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	return dec.Decode(v)
}

func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

func qInt(r *http.Request, k string, def int) int {
	if v, err := strconv.Atoi(r.URL.Query().Get(k)); err == nil {
		return v
	}
	return def
}

// qLimit reads a page size, clamped to 1..5000.
func qLimit(r *http.Request, def int) int {
	return min(max(qInt(r, "limit", def), 1), 5000)
}

// qOffset reads a non-negative offset.
func qOffset(r *http.Request) int { return max(qInt(r, "offset", 0), 0) }

func qInt64(r *http.Request, k string) int64 {
	v, _ := strconv.ParseInt(r.URL.Query().Get(k), 10, 64)
	return v
}
