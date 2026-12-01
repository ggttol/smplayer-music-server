package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"smplayer/internal/auth"
	"smplayer/internal/localscan"
	"smplayer/internal/store"
)

// statusSlow is the part of the admin status that reads the whole library and
// the cache directory: can take seconds on slow disks, so it is kept for a while
// (the page asks every few seconds) and only one request at a time rebuilds it.
type statusSlow struct {
	at         time.Time
	counts     map[string]int64
	cacheBytes int64
	cacheFiles int
	users      map[string]int64
	nextDate   any
	nextN      int64
}

const statusSlowFor = 30 * time.Second

func (s *Server) slowStatus(ctx context.Context) statusSlow {
	s.statusMu.Lock()
	defer s.statusMu.Unlock()
	if time.Since(s.statusCache.at) < statusSlowFor {
		return s.statusCache
	}
	start := time.Now()
	var v statusSlow
	v.cacheBytes, v.cacheFiles = s.Stream.Usage()
	tUsage := time.Since(start)
	v.counts = s.Lib.Counts(ctx)
	tCounts := time.Since(start) - tUsage
	now := time.Now().UTC()
	var total, admins, disabled, expired, expiring, unused int64
	s.S.DB.QueryRowContext(ctx, `SELECT count(*), COALESCE(sum(is_admin),0), COALESCE(sum(disabled),0),
		COALESCE(sum(is_admin=0 AND expires_at IS NOT NULL AND expires_at<=?),0),
		COALESCE(sum(is_admin=0 AND expires_at>? AND expires_at<?),0) FROM users`,
		now.Format(time.RFC3339), now.Format(time.RFC3339), now.AddDate(0, 0, 31).Format(time.RFC3339)).
		Scan(&total, &admins, &disabled, &expired, &expiring)
	s.S.DB.QueryRowContext(ctx, `SELECT count(*) FROM users u WHERE u.id NOT IN (SELECT user_id FROM plays)
		AND u.id NOT IN (SELECT user_id FROM sessions) AND u.id NOT IN (SELECT user_id FROM devices)`).Scan(&unused)
	v.users = map[string]int64{"total": total, "admins": admins, "disabled": disabled, "expired": expired, "expiring": expiring, "unused": unused}
	// the soonest expiry among accounts that have not run out yet (the "going to expire" notice)
	var next *string
	s.S.DB.QueryRowContext(ctx, `SELECT min(expires_at) FROM users WHERE is_admin=0 AND disabled=0 AND expires_at>?`, now.Format(time.RFC3339)).Scan(&next)
	if next != nil {
		s.S.DB.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE is_admin=0 AND disabled=0 AND expires_at=?`, *next).Scan(&v.nextN)
		v.nextDate = auth.ExpiryDate(*next)
	}
	if took := time.Since(start); took > 2*time.Second {
		s.Log.Warn("admin status is slow", "took", took.String(), "cache_walk", tUsage.String(), "counts", tCounts.String())
	}
	if ctx.Err() == nil {
		v.at = time.Now()
		s.statusCache = v
	}
	return v
}

func (s *Server) adminStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	v := s.slowStatus(context.WithoutCancel(ctx))
	mode := "local"
	ready := true
	if s.Src != nil {
		mode = s.Src.Mode()
		ready = s.Src.Ready()
	}
	scanning := false
	if s.Scanning != nil {
		scanning = s.Scanning()
	}
	writeJSON(w, map[string]any{
		"version":         s.Version,
		"library_mode":    mode,
		"storage_ready":   ready,
		"cd2_ready":       ready,
		"online_metadata": s.OnlineMetadata,
		"source_url":      s.SourceURL,
		"counts":          v.counts,
		"jobs":            s.Jobs.Statuses(ctx),
		"cache_bytes":     v.cacheBytes,
		"cache_files":     v.cacheFiles,
		"cache_max":       s.Stream.Max(),
		"imported_at":     s.S.Meta(ctx, "imported_at"),
		"catalog_time":    s.S.Meta(ctx, "catalog_generated_at"),
		"scan_at":         s.S.Meta(ctx, "last_scan_at"),
		"scan_msg":        s.S.Meta(ctx, "last_scan_msg"),
		"scanning":        scanning,
		"can_scan":        s.Scan != nil,
		"can_import":      s.Import != nil,
		"users":           v.users,
		"next_expiry":     map[string]any{"date": v.nextDate, "count": v.nextN},
	})
}

func (s *Server) adminUsers(w http.ResponseWriter, r *http.Request) {
	// 最近使用 = 最后一次播放、网页会话最后一次用、App 最后一次连上来，三个里最晚的
	rows, err := s.S.DB.QueryContext(r.Context(), `SELECT u.id, u.username, u.is_admin, u.disabled, u.created_at, COALESCE(u.expires_at,''),
		(SELECT count(*) FROM plays p WHERE p.user_id=u.id), (SELECT max(played_at) FROM plays p WHERE p.user_id=u.id),
		(SELECT max(COALESCE(last_seen, created_at)) FROM sessions x WHERE x.user_id=u.id),
		(SELECT count(*) FROM sessions x WHERE x.user_id=u.id AND x.expires_at>?),
		(SELECT group_concat(client, char(31)) FROM devices d WHERE d.user_id=u.id),
		(SELECT max(last_seen) FROM devices d WHERE d.user_id=u.id)
		FROM users u ORDER BY u.id`, store.Now())
	if err != nil {
		s.fail(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, plays, sessions int64
		var name, created, expires string
		var admin, disabled bool
		var last, login, clients, seen *string
		rows.Scan(&id, &name, &admin, &disabled, &created, &expires, &plays, &last, &login, &sessions, &clients, &seen)
		active := last
		for _, t := range []*string{login, seen} {
			if t != nil && (active == nil || *t > *active) {
				active = t
			}
		}
		devices := []string{}
		if sessions > 0 {
			devices = append(devices, "网页")
		}
		if clients != nil {
			devices = append(devices, strings.Split(*clients, "\x1f")...)
		}
		u := userJSON(id, name, admin, disabled, created, expires)
		u["plays"], u["last_played"], u["last_active"], u["devices"] = plays, last, active, devices
		out = append(out, u)
	}
	writeJSON(w, out)
}

// adminCreateUsers 批量建普通账号（前缀 + 编号，随机密码），返回明文密码给管理员导出，服务器不留明文
func (s *Server) adminCreateUsers(w http.ResponseWriter, r *http.Request) {
	defer s.dropStatus()
	var in struct {
		Prefix string `json:"prefix"`
		Count  int    `json:"count"`
	}
	if readJSON(r, &in) != nil {
		httpErr(w, 400, "请求格式错误")
		return
	}
	list, err := s.Auth.CreateBatch(r.Context(), in.Prefix, in.Count)
	if err != nil {
		httpErr(w, 400, err.Error())
		return
	}
	writeJSON(w, list)
}

// adminBatchUsers 批量操作：停用 / 启用（跳过自己），改到期时间（跳过管理员）。
// action: disable | enable | expires（expires 填日期，空 = 永久）| extend（days 天）
func (s *Server) adminBatchUsers(w http.ResponseWriter, r *http.Request) {
	defer s.dropStatus()
	var in struct {
		IDs      []int64 `json:"ids"`
		Action   string  `json:"action"`
		Disabled *bool   `json:"disabled"` // 旧写法，等同 action=disable/enable
		Expires  string  `json:"expires"`
		Days     int     `json:"days"`
	}
	if readJSON(r, &in) != nil || len(in.IDs) == 0 || len(in.IDs) > 5000 {
		httpErr(w, 400, "请求格式错误")
		return
	}
	if in.Action == "" && in.Disabled != nil {
		in.Action = map[bool]string{true: "disable", false: "enable"}[*in.Disabled]
	}
	var until string
	switch in.Action {
	case "disable", "enable":
	case "expires":
		var err error
		if until, err = auth.ExpiryFromDate(in.Expires); err != nil {
			httpErr(w, 400, err.Error())
			return
		}
	case "extend":
		if in.Days < 1 || in.Days > 3660 {
			httpErr(w, 400, "延长的天数不对")
			return
		}
	default:
		httpErr(w, 400, "请求格式错误")
		return
	}
	ctx := r.Context()
	tx, err := s.S.DB.BeginTx(ctx, nil)
	if err != nil {
		s.fail(w, err)
		return
	}
	defer tx.Rollback()
	n := 0
	seen := make(map[int64]bool, len(in.IDs))
	for _, id := range in.IDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		var res sql.Result
		switch in.Action {
		case "disable", "enable":
			if id == uid(r) {
				continue
			}
			off := in.Action == "disable"
			res, err = tx.ExecContext(ctx, `UPDATE users SET disabled=? WHERE id=? AND disabled<>?`, off, id, off)
			if err == nil && off {
				_, err = tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id=?`, id)
			}
		case "expires":
			res, err = tx.ExecContext(ctx, `UPDATE users SET expires_at=? WHERE id=? AND is_admin=0`, sql.NullString{String: until, Valid: until != ""}, id)
		case "extend":
			var cur sql.NullString
			err = tx.QueryRowContext(ctx, `SELECT expires_at FROM users WHERE id=? AND is_admin=0`, id).Scan(&cur)
			if err != nil && err != sql.ErrNoRows {
				s.fail(w, err)
				return
			}
			if !cur.Valid {
				continue // 管理员和永久账号不动
			}
			res, err = tx.ExecContext(ctx, `UPDATE users SET expires_at=? WHERE id=?`, auth.ExtendExpiry(cur.String, in.Days), id)
		}
		if err != nil {
			s.fail(w, err)
			return
		}
		if c, _ := res.RowsAffected(); c > 0 {
			n++
		}
	}
	if err := tx.Commit(); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, map[string]int{"changed": n})
}

func (s *Server) adminUpdateUser(w http.ResponseWriter, r *http.Request) {
	defer s.dropStatus()
	id, ok := pathID(r)
	if !ok {
		httpErr(w, 400, "bad id")
		return
	}
	if id == uid(r) {
		httpErr(w, 400, "不能修改自己的权限")
		return
	}
	var in struct {
		Disabled *bool   `json:"disabled"`
		IsAdmin  *bool   `json:"is_admin"`
		Password *string `json:"password"`
		Username *string `json:"username"`
		Expires  *string `json:"expires"` // 日期，空 = 永久
		Days     *int    `json:"days"`    // 在现有到期日上延长
	}
	if readJSON(r, &in) != nil {
		httpErr(w, 400, "请求格式错误")
		return
	}
	ctx := r.Context()
	if in.Expires != nil {
		until, err := auth.ExpiryFromDate(*in.Expires)
		if err != nil {
			httpErr(w, 400, err.Error())
			return
		}
		if _, err := s.S.DB.ExecContext(ctx, `UPDATE users SET expires_at=? WHERE id=? AND is_admin=0`, sql.NullString{String: until, Valid: until != ""}, id); err != nil {
			httpErr(w, 500, err.Error())
			return
		}
	}
	if in.Days != nil && *in.Days > 0 && *in.Days <= 3660 {
		var cur sql.NullString
		if s.S.DB.QueryRowContext(ctx, `SELECT expires_at FROM users WHERE id=? AND is_admin=0`, id).Scan(&cur) == nil && cur.Valid {
			if _, err := s.S.DB.ExecContext(ctx, `UPDATE users SET expires_at=? WHERE id=?`, auth.ExtendExpiry(cur.String, *in.Days), id); err != nil {
				httpErr(w, 500, err.Error())
				return
			}
		}
	}
	if in.Username != nil {
		if err := s.Auth.Rename(ctx, id, *in.Username); err != nil {
			httpErr(w, 400, err.Error())
			return
		}
	}
	if in.Disabled != nil {
		// 停用和踢下线放在同一个事务里：不会出现停用了却还登着的情况
		tx, err := s.S.DB.BeginTx(ctx, nil)
		if err != nil {
			httpErr(w, 500, err.Error())
			return
		}
		_, err = tx.ExecContext(ctx, `UPDATE users SET disabled=? WHERE id=?`, *in.Disabled, id)
		if err == nil && *in.Disabled {
			_, err = tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id=?`, id)
		}
		if err == nil {
			err = tx.Commit()
		} else {
			tx.Rollback()
		}
		if err != nil {
			httpErr(w, 500, err.Error())
			return
		}
	}
	if in.IsAdmin != nil {
		if _, err := s.S.DB.ExecContext(ctx, `UPDATE users SET is_admin=? WHERE id=?`, *in.IsAdmin, id); err != nil {
			httpErr(w, 500, err.Error())
			return
		}
	}
	if in.Password != nil {
		// 重置密码同时撤销这个用户的所有会话（同一事务）
		if err := s.Auth.SetPassword(ctx, id, *in.Password, ""); err != nil {
			httpErr(w, 400, err.Error())
			return
		}
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) adminInvites(w http.ResponseWriter, r *http.Request) {
	rows, err := s.S.DB.QueryContext(r.Context(), `SELECT i.code, i.created_at, i.expires_at, i.used_at, u.username
		FROM invites i LEFT JOIN users u ON u.id=i.used_by ORDER BY i.created_at DESC LIMIT 100`)
	if err != nil {
		s.fail(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	now := time.Now()
	for rows.Next() {
		var code, created, expires string
		var usedAt, usedBy *string
		rows.Scan(&code, &created, &expires, &usedAt, &usedBy)
		t, _ := time.Parse(time.RFC3339, expires)
		out = append(out, map[string]any{"code": code, "created_at": created, "expires_at": expires, "used_at": usedAt, "used_by": usedBy, "expired": now.After(t)})
	}
	writeJSON(w, out)
}

func (s *Server) adminCreateInvite(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Days int `json:"days"`
	}
	if readJSON(r, &in) != nil || in.Days < 1 || in.Days > 3660 {
		httpErr(w, 400, "邀请码有效期应为 1 到 3660 天")
		return
	}
	code, err := s.Auth.CreateInvite(r.Context(), uid(r), in.Days)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, map[string]string{"code": code})
}

func (s *Server) adminJob(w http.ResponseWriter, r *http.Request) {
	name, action := r.PathValue("name"), r.PathValue("action")
	if !s.Jobs.Has(name) {
		httpErr(w, 404, "任务不存在")
		return
	}
	switch action {
	case "pause", "resume":
		if err := s.Jobs.SetPaused(r.Context(), name, action == "pause"); err != nil {
			s.fail(w, err)
			return
		}
	case "kick":
		s.Jobs.Kick(name)
	default:
		httpErr(w, 400, "unknown action")
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) adminImport(w http.ResponseWriter, r *http.Request) {
	defer s.dropStatus()
	if s.Import == nil {
		httpErr(w, 400, "未配置目录库")
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Minute)
	defer cancel()
	msg, err := s.Import(ctx)
	if err != nil {
		httpErr(w, 500, err.Error())
		return
	}
	s.S.SetMeta(ctx, "last_import_msg", msg)
	writeJSON(w, map[string]string{"result": msg, "at": store.Now()})
}

func (s *Server) adminScan(w http.ResponseWriter, r *http.Request) {
	defer s.dropStatus()
	if s.Scan == nil {
		httpErr(w, 400, "当前模式不支持本地目录扫描")
		return
	}
	var in struct {
		AllowRemovals bool `json:"allow_removals"`
	}
	if r.Body != nil && r.ContentLength != 0 {
		_ = readJSON(r, &in)
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 30*time.Minute)
	defer cancel()
	msg, err := s.Scan(ctx, in.AllowRemovals)
	if err != nil {
		var mr *localscan.MassRemovalError
		if errors.As(err, &mr) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusConflict)
			writeJSON(w, map[string]any{
				"error":        mr.Error(),
				"need_confirm": true,
				"existing":     mr.Existing,
				"removing":     mr.Removing,
				"dir":          mr.Dir,
			})
			return
		}
		httpErr(w, 500, err.Error())
		return
	}
	writeJSON(w, map[string]string{"result": msg, "at": store.Now()})
}
