package api

// The admin console (/admin/, its own front end): settings that used to need
// the config file and a restart, who is listening, each account's devices,
// why a job failed, where a song's lyrics came from, backups and the cache.

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"smplayer/internal/auth"
	"smplayer/internal/jobs"
	"smplayer/internal/lyrics"
	"smplayer/internal/proxycfg"
	"smplayer/internal/store"
)

// Settings are the options an administrator can change while the server
// runs. They start from the config file; once saved from the console they
// live in the database (meta "settings") and win over the file.
type Settings struct {
	ScanWorkers int     `json:"scan_workers"` // files probed at once
	ScanYield   bool    `json:"scan_yield"`   // the scan waits while someone listens
	CD2Interval float64 `json:"cd2_interval"` // seconds between background requests to 115
	CacheMaxGB  int     `json:"cache_max_gb"` // transcode cache limit
	LyricsProxy string  `json:"lyrics_proxy"` // for lyric / photo sites abroad, "" = direct
	OpenSignup  bool    `json:"open_signup"`  // register without an invite code
	ExpiryDays  int     `json:"expiry_days"`  // how long a new account lasts, 0 = forever
}

func (in Settings) check() string {
	switch {
	case in.ScanWorkers < 1 || in.ScanWorkers > 9:
		return "同时扫描几首要在 1 到 9 之间"
	case in.CD2Interval < 0.5 || in.CD2Interval > 30:
		return "访问网盘的间隔要在 0.5 到 30 秒之间"
	case in.CacheMaxGB < 1 || in.CacheMaxGB > 4000:
		return "缓存上限要在 1 到 4000 GB 之间"
	case in.ExpiryDays < 0 || in.ExpiryDays > 3660:
		return "默认有效期最长 10 年"
	}
	return ""
}

func checkProxy(raw string) error {
	_, err := proxycfg.Parse(raw)
	return err
}

var settingsMu sync.Mutex

// LoadSettings applies the saved settings (or the config file's) at startup.
func (s *Server) LoadSettings(ctx context.Context) {
	settingsMu.Lock()
	defer settingsMu.Unlock()
	cur := s.Defaults
	if raw := s.S.Meta(ctx, "settings"); raw != "" {
		saved := cur
		if json.Unmarshal([]byte(raw), &saved) == nil && saved.check() == "" {
			cur = saved
		}
	}
	s.settings = cur
	if s.ApplySettings != nil {
		s.ApplySettings(cur)
	}
}

func (s *Server) adminSettings(w http.ResponseWriter, r *http.Request) {
	settingsMu.Lock()
	cur := s.settings
	settingsMu.Unlock()
	mode := "local"
	if s.Src != nil {
		mode = s.Src.Mode()
	}
	writeJSON(w, map[string]any{"settings": cur, "fixed": s.Fixed, "library_mode": mode, "online_metadata": s.OnlineMetadata})
}

func (s *Server) adminPutSettings(w http.ResponseWriter, r *http.Request) {
	var in Settings
	if readJSON(r, &in) != nil {
		httpErr(w, 400, "请求格式错误")
		return
	}
	in.LyricsProxy = strings.TrimSpace(in.LyricsProxy)
	if msg := in.check(); msg != "" {
		httpErr(w, 400, msg)
		return
	}
	if in.LyricsProxy != "" {
		if err := checkProxy(in.LyricsProxy); err != nil {
			httpErr(w, 400, err.Error())
			return
		}
	}
	raw, _ := json.Marshal(in)
	settingsMu.Lock()
	defer settingsMu.Unlock()
	if err := s.S.SetMeta(r.Context(), "settings", string(raw)); err != nil {
		s.fail(w, err)
		return
	}
	s.settings = in
	if s.ApplySettings != nil {
		s.ApplySettings(in)
	}
	s.Log.Info("settings changed", "by", UserFrom(r.Context()).Username)
	mode := "local"
	if s.Src != nil {
		mode = s.Src.Mode()
	}
	writeJSON(w, map[string]any{"settings": in, "fixed": s.Fixed, "library_mode": mode, "online_metadata": s.OnlineMetadata})
}

// --- who is listening ---

type playing struct {
	UID    int64
	Client string
	Track  int64
	At     time.Time
	Sure   bool // the client said so (web player, Subsonic now-playing); a bare stream request may be a prefetch
}

// NotePlaying records what a user's client is playing. sure=false (a stream
// request from an app, which may be fetching the next song ahead) never
// replaces a recent sure note.
func (s *Server) NotePlaying(uid int64, client string, track int64, sure bool) {
	if client = strings.TrimSpace(client); client == "" {
		client = "未知 App"
	}
	k := strconv.FormatInt(uid, 10) + "\x00" + client
	if !sure {
		if v, ok := s.playing.Load(k); ok {
			if p := v.(playing); p.Sure && time.Since(p.At) < 10*time.Minute {
				return
			}
		}
	}
	s.playing.Store(k, playing{UID: uid, Client: client, Track: track, At: time.Now(), Sure: sure})
}

func (s *Server) adminLive(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var list []playing
	s.playing.Range(func(k, v any) bool {
		p := v.(playing)
		if time.Since(p.At) > 6*time.Hour {
			s.playing.Delete(k)
		} else if time.Since(p.At) < 30*time.Minute {
			list = append(list, p)
		}
		return true
	})
	sort.Slice(list, func(a, b int) bool { return list[a].At.After(list[b].At) })
	out := []map[string]any{}
	for _, p := range list {
		var user, title, artist string
		var dur int64
		s.S.DB.QueryRowContext(ctx, `SELECT username FROM users WHERE id=?`, p.UID).Scan(&user)
		s.S.DB.QueryRowContext(ctx, `SELECT title, artist, duration_ms FROM tracks WHERE id=?`, p.Track).Scan(&title, &artist, &dur)
		if user == "" || title == "" {
			continue
		}
		// still playing: the song started less than its own length ago
		span := time.Duration(dur) * time.Millisecond
		if span <= 0 {
			span = 5 * time.Minute
		}
		out = append(out, map[string]any{"user_id": p.UID, "username": user, "client": p.Client, "track_id": p.Track, "title": title, "artist": artist,
			"at": p.At.UTC().Format(time.RFC3339), "playing": time.Since(p.At) < span+30*time.Second})
	}
	writeJSON(w, out)
}

// --- one account: sessions and devices ---

func (s *Server) adminUser(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		httpErr(w, 400, "bad id")
		return
	}
	ctx := r.Context()
	var name, created, expires string
	var admin, disabled bool
	if err := s.S.DB.QueryRowContext(ctx, `SELECT username, created_at, is_admin, disabled, COALESCE(expires_at,'') FROM users WHERE id=?`, id).
		Scan(&name, &created, &admin, &disabled, &expires); err != nil {
		s.fail(w, err)
		return
	}
	var invited bool
	s.S.DB.QueryRowContext(ctx, `SELECT count(*)>0 FROM invites WHERE used_by=?`, id).Scan(&invited)
	sessions := []map[string]any{}
	rows, err := s.S.DB.QueryContext(ctx, `SELECT substr(token_hash,1,16), COALESCE(user_agent,''), created_at, COALESCE(last_seen, created_at), ip
		FROM sessions WHERE user_id=? AND expires_at>? ORDER BY COALESCE(last_seen, created_at) DESC`, id, store.Now())
	if err == nil {
		for rows.Next() {
			var sid, ua, at, seen, ip string
			rows.Scan(&sid, &ua, &at, &seen, &ip)
			sessions = append(sessions, map[string]any{"id": sid, "name": browserName(ua), "created_at": at, "last_seen": seen, "ip": ip})
		}
		rows.Close()
	}
	devices := []map[string]any{}
	rows, err = s.S.DB.QueryContext(ctx, `SELECT client, first_seen, last_seen, ip FROM devices WHERE user_id=? ORDER BY last_seen DESC`, id)
	if err == nil {
		for rows.Next() {
			var c, first, last, ip string
			rows.Scan(&c, &first, &last, &ip)
			devices = append(devices, map[string]any{"client": c, "first_seen": first, "last_seen": last, "ip": ip})
		}
		rows.Close()
	}
	plays := []map[string]any{}
	rows, err = s.S.DB.QueryContext(ctx, `SELECT t.title, t.artist, p.played_at FROM plays p JOIN tracks t ON t.id=p.track_id WHERE p.user_id=? ORDER BY p.id DESC LIMIT 5`, id)
	if err == nil {
		for rows.Next() {
			var title, artist, at string
			rows.Scan(&title, &artist, &at)
			plays = append(plays, map[string]any{"title": title, "artist": artist, "played_at": at})
		}
		rows.Close()
	}
	out := userJSON(id, name, admin, disabled, created, expires)
	out["invited"] = invited
	out["sessions"] = sessions
	out["devices"] = devices
	out["recent"] = plays
	writeJSON(w, out)
}

// userJSON is the part of an account every admin answer shares.
func userJSON(id int64, name string, admin, disabled bool, created, expires string) map[string]any {
	out := map[string]any{"id": id, "username": name, "is_admin": admin, "disabled": disabled, "created_at": created,
		"expires": nil, "expired": false, "days_left": nil}
	if expires != "" && !admin {
		out["expires"] = auth.ExpiryDate(expires)
		out["expired"] = auth.Expired(expires)
		if t, err := time.Parse(time.RFC3339, expires); err == nil {
			out["days_left"] = max(0, int(time.Until(t).Hours()/24))
		}
	}
	return out
}

var reBrowser = regexp.MustCompile(`(Edg|OPR|Chrome|CriOS|Firefox|FxiOS|Version)/(\d+)`)

// browserName turns a User-Agent into "Chrome · macOS".
func browserName(ua string) string {
	if ua == "" {
		return "网页"
	}
	name := "浏览器"
	if m := reBrowser.FindStringSubmatch(ua); m != nil {
		name = map[string]string{"Edg": "Edge", "OPR": "Opera", "Chrome": "Chrome", "CriOS": "Chrome", "Firefox": "Firefox", "FxiOS": "Firefox", "Version": "Safari"}[m[1]]
	}
	sys := ""
	switch {
	case strings.Contains(ua, "iPhone"):
		sys = "iPhone"
	case strings.Contains(ua, "iPad"):
		sys = "iPad"
	case strings.Contains(ua, "Android"):
		sys = "安卓"
	case strings.Contains(ua, "Mac OS X"):
		sys = "Mac"
	case strings.Contains(ua, "Windows"):
		sys = "Windows"
	case strings.Contains(ua, "Linux"):
		sys = "Linux"
	}
	if sys == "" {
		return name
	}
	if name == "浏览器" {
		return sys // added to the home screen, or an in-app browser: the device says enough
	}
	return name + " · " + sys
}

// adminKickSession signs one web session out ({sid} = "all": every one).
func (s *Server) adminKickSession(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	sid := r.PathValue("sid")
	if !ok || sid == "" {
		httpErr(w, 400, "bad id")
		return
	}
	var err error
	if sid == "all" {
		keep := ""
		if c, e := auth.SessionCookie(r); e == nil && id == uid(r) {
			keep = c.Value // signing yourself out everywhere keeps this window
		}
		err = s.Auth.RevokeOthers(r.Context(), id, keep)
	} else {
		_, err = s.S.DB.ExecContext(r.Context(), `DELETE FROM sessions WHERE user_id=? AND substr(token_hash,1,16)=?`, id, sid)
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// --- jobs ---

func (s *Server) adminJobFailures(w http.ResponseWriter, r *http.Request) {
	if !s.Jobs.Has(r.PathValue("name")) {
		httpErr(w, 404, "任务不存在")
		return
	}
	writeJSON(w, s.Jobs.Failures(r.PathValue("name")))
}

// --- lyrics ---

const lyricsCols = `t.id, t.title, t.artist, COALESCE(al.title,''), COALESCE(c.source,''), COALESCE(c.grade,-1), COALESCE(c.note,''),
	COALESCE(c.fetched_at,''), COALESCE(instr(c.lrc,'[la:yue]')>0,0)
	FROM tracks t LEFT JOIN albums al ON al.id=t.album_id LEFT JOIN lyrics_cache c ON c.track_id=t.id`

var lyricsFilters = map[string]string{
	"synced":   `c.grade=2`,
	"plain":    `c.grade=1`,
	"none":     `c.source='none' AND instr(c.note,'：')=0 AND c.note NOT IN ('` + jobs.NoteQQLater + `','` + jobs.NoteRemoved + `')`,
	"rejected": `c.source='none' AND instr(c.note,'：')>0`,
	"retry":    `c.note='` + jobs.NoteQQLater + `'`,
	"removed":  `c.note='` + jobs.NoteRemoved + `'`,
	"yue":      `instr(c.lrc,'[la:yue]')>0`,
	"pending":  `c.track_id IS NULL`,
}

var lyricSources = map[string]string{"file": "同名 .lrc 文件", "tag": "文件内嵌", "netease": "网易云音乐", "qq": "QQ 音乐", "kugou": "酷狗", "lrclib": "LRCLIB", "none": ""}

func lyricsRow(id int64, title, artist, album, source string, grade int, note, fetched string, yue bool) map[string]any {
	status := "pending"
	switch {
	case grade == lyrics.Synced:
		status = "synced"
	case grade == lyrics.Plain:
		status = "plain"
	case source == "none" && note == jobs.NoteRemoved:
		status = "removed"
	case source == "none" && note == jobs.NoteQQLater:
		status = "retry"
	case source == "none" && strings.Contains(note, "："):
		status = "rejected"
	case source == "none":
		status = "none"
	}
	name, ok := lyricSources[source]
	if !ok {
		name = source
	}
	if strings.HasPrefix(fetched, "9999") {
		fetched = ""
	}
	return map[string]any{"id": id, "title": title, "artist": artist, "album": album, "source": source, "source_name": name,
		"status": status, "note": note, "fetched_at": fetched, "yue": yue}
}

func (s *Server) adminLyrics(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	filter := r.URL.Query().Get("filter")
	where, args := []string{"t.present=1"}, []any{}
	for _, word := range strings.Fields(q) {
		like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(word) + "%"
		where = append(where, `(t.title LIKE ? ESCAPE '\' OR t.artist LIKE ? ESCAPE '\')`)
		args = append(args, like, like)
	}
	if f, ok := lyricsFilters[filter]; ok {
		where = append(where, f)
	}
	order := "c.fetched_at DESC"
	if q != "" {
		order = "t.artist, t.title, t.id"
	} else if filter == "pending" {
		order = "t.id"
	} else if filter == "" || filter == "all" {
		where = append(where, "c.track_id IS NOT NULL AND c.fetched_at < '9999'")
	}
	lim := min(max(qInt(r, "limit", 100), 1), 500)
	rows, err := s.S.DB.QueryContext(ctx, `SELECT `+lyricsCols+` WHERE `+strings.Join(where, " AND ")+` ORDER BY `+order+` LIMIT ?`, append(args, lim+1)...)
	if err != nil {
		s.fail(w, err)
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		var id int64
		var title, artist, album, source, note, fetched string
		var grade int
		var yue bool
		rows.Scan(&id, &title, &artist, &album, &source, &grade, &note, &fetched, &yue)
		list = append(list, lyricsRow(id, title, artist, album, source, grade, note, fetched, yue))
	}
	more := len(list) > lim
	if more {
		list = list[:lim]
	}
	writeJSON(w, map[string]any{"items": list, "more": more})
}

// adminLyricsCounts: how many songs are in each state (the filter chips).
func (s *Server) adminLyricsCounts(w http.ResponseWriter, r *http.Request) {
	// Count all filters in a single pass and keep the result for a minute.
	s.lyricCounts.Lock()
	defer s.lyricCounts.Unlock()
	if s.lyricCounts.v != nil && time.Since(s.lyricCounts.at) < time.Minute && r.URL.Query().Get("fresh") == "" {
		writeJSON(w, s.lyricCounts.v)
		return
	}
	ctx := context.WithoutCancel(r.Context())
	out := map[string]int64{}
	keys := []string{"all", "pending", "plain", "synced", "none", "retry", "rejected", "removed", "yue"}
	cols := []string{"count(*)"}
	counts := make([]int64, len(keys))
	dest := make([]any, len(keys))
	for i, key := range keys {
		dest[i] = &counts[i]
		if i > 0 {
			cols = append(cols, `count(*) FILTER (WHERE `+lyricsFilters[key]+`)`)
		}
	}
	if err := s.S.DB.QueryRowContext(ctx, `SELECT `+strings.Join(cols, ",")+` FROM tracks t LEFT JOIN lyrics_cache c ON c.track_id=t.id WHERE t.present=1`).Scan(dest...); err != nil {
		s.fail(w, err)
		return
	}
	for i, key := range keys {
		out[key] = counts[i]
	}
	s.lyricCounts.v, s.lyricCounts.at = out, time.Now()
	writeJSON(w, out)
}

func (s *Server) lyricsOne(ctx context.Context, id int64) (map[string]any, error) {
	var title, artist, album, source, note, fetched string
	var grade int
	var yue bool
	if err := s.S.DB.QueryRowContext(ctx, `SELECT `+lyricsCols+` WHERE t.id=?`, id).
		Scan(&id, &title, &artist, &album, &source, &grade, &note, &fetched, &yue); err != nil {
		return nil, err
	}
	out := lyricsRow(id, title, artist, album, source, grade, note, fetched, yue)
	var lrc string
	s.S.DB.QueryRowContext(ctx, `SELECT lrc FROM lyrics_cache WHERE track_id=?`, id).Scan(&lrc)
	out["lrc"] = lyrics.Unmark(lrc)
	return out, nil
}

func (s *Server) adminLyricsOne(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		httpErr(w, 400, "bad id")
		return
	}
	out, err := s.lyricsOne(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, out)
}

// adminLyricsRefetch looks a song's lyrics up again now. With other=true the
// source they came from is left out; when nothing else has them the current
// ones stay.
func (s *Server) adminLyricsRefetch(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		httpErr(w, 400, "bad id")
		return
	}
	var in struct {
		Other bool `json:"other"`
	}
	readJSON(r, &in)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 90*time.Second)
	defer cancel()
	fetch := func(ctx context.Context, rel string) ([]byte, error) {
		raw, err := fetchQuick(ctx, s, rel)
		if err != nil {
			return nil, nil // go on with the tag and online
		}
		return raw, nil
	}
	lctx := ctx
	if in.Other {
		if !s.OnlineMetadata {
			httpErr(w, 400, "服务器已关闭在线元数据（online_metadata=false），无法在线换源")
			return
		}
		var cur string
		s.S.DB.QueryRowContext(ctx, `SELECT source FROM lyrics_cache WHERE track_id=?`, id).Scan(&cur)
		switch cur {
		case "netease", "qq", "kugou", "lrclib":
			lctx = lyrics.WithSkip(ctx, cur)
			fetch = nil
		default:
			httpErr(w, 400, "这份歌词不是网上找的，没有别的来源可换")
			return
		}
	}
	l, err := s.Lyr.Lookup(lctx, id, s.OnlineMetadata, fetch)
	if err != nil {
		s.fail(w, err)
		return
	}
	if in.Other && (l.Grade == 0 || l.Source == "tag" || l.Source == "file") {
		httpErr(w, 409, "别的来源没有找到合适的歌词，原来的保留")
		return
	}
	if err := s.Lyr.SaveFromAdmin(ctx, id, l); err != nil {
		s.fail(w, err)
		return
	}
	out, err := s.lyricsOne(ctx, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, out)
}

func (s *Server) adminLyricsRemove(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		httpErr(w, 400, "bad id")
		return
	}
	if err := s.Lyr.Remove(r.Context(), id); err != nil {
		s.fail(w, err)
		return
	}
	out, err := s.lyricsOne(r.Context(), id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, out)
}

// --- backups and the cache ---

var reBackup = regexp.MustCompile(`^(smplayer|music)-[0-9]{8}-[0-9]{6}\.db$`)

func (s *Server) backupList() []map[string]any {
	out := []map[string]any{}
	ents, _ := os.ReadDir(s.BackupDir)
	for _, e := range ents {
		if e.IsDir() || !reBackup.MatchString(e.Name()) {
			continue
		}
		if fi, err := e.Info(); err == nil {
			out = append(out, map[string]any{"name": e.Name(), "size": fi.Size(), "at": fi.ModTime().UTC().Format(time.RFC3339)})
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a]["name"].(string) > out[b]["name"].(string) })
	return out
}

func (s *Server) adminBackups(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"items": s.backupList(), "keep": backupKeep})
}

const backupKeep = 14

var backupMu sync.Mutex

func (s *Server) adminBackupNow(w http.ResponseWriter, r *http.Request) {
	if !backupMu.TryLock() {
		httpErr(w, 409, "正在备份，稍等")
		return
	}
	defer backupMu.Unlock()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Minute)
	defer cancel()
	if _, err := s.S.Backup(ctx, s.BackupDir, backupKeep); err != nil {
		s.Log.Error("backup", "err", err)
		httpErr(w, 500, "备份失败："+err.Error())
		return
	}
	writeJSON(w, map[string]any{"items": s.backupList(), "keep": backupKeep})
}

func (s *Server) adminBackupFile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !reBackup.MatchString(name) {
		httpErr(w, 404, "不存在")
		return
	}
	p := filepath.Join(s.BackupDir, name)
	if _, err := os.Stat(p); err != nil {
		httpErr(w, 404, "不存在")
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, p)
}

func (s *Server) adminClearCache(w http.ResponseWriter, r *http.Request) {
	freed, n := s.Stream.Clear()
	s.dropStatus()
	s.Log.Info("cache cleared", "by", UserFrom(r.Context()).Username, "bytes", freed, "files", n)
	writeJSON(w, map[string]any{"freed": freed, "files": n})
}

// adminCoversBad marks albums whose folder picture is unusable (a watermark):
// the cover job finds them another one. {"ids":[...], "bad":true}
func (s *Server) adminCoversBad(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []int64 `json:"ids"`
		Bad bool    `json:"bad"`
	}
	if err := readJSON(r, &in); err != nil || len(in.IDs) == 0 {
		httpErr(w, 400, "bad request")
		return
	}
	n := 0
	for _, id := range in.IDs {
		// cover_state back to pending: the cover job looks for another one
		res, err := s.S.DB.ExecContext(r.Context(), `UPDATE albums SET cover_bad=?, cover_state=0 WHERE id=? AND cover_fid IS NOT NULL AND cover_bad<>?`, in.Bad, id, in.Bad)
		if err != nil {
			httpErr(w, 500, err.Error())
			return
		}
		if c, _ := res.RowsAffected(); c > 0 {
			n++
		}
	}
	s.Jobs.Kick("cover")
	s.Log.Info("covers marked", "by", UserFrom(r.Context()).Username, "bad", in.Bad, "albums", n)
	writeJSON(w, map[string]any{"changed": n})
}

// dropStatus makes the next admin status read everything again (after a change it shows).
func (s *Server) dropStatus() {
	s.statusMu.Lock()
	s.statusCache.at = time.Time{}
	s.statusMu.Unlock()
}
