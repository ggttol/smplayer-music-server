package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"smplayer/internal/auth"
)

var errNoRows = sql.ErrNoRows

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in struct{ Username, Password string }
	if readJSON(r, &in) != nil {
		httpErr(w, 400, "请求格式错误")
		return
	}
	ip := s.Auth.ClientIP(r)
	keys := auth.LoginKeys(in.Username, ip)
	if !auth.PlausibleUsername(in.Username) {
		// 不可能存在的用户名（超长、怪字符）：不查库、不当限流的键，只记来源地址
		s.Auth.Limit.Note("ip:" + ip)
		httpErr(w, http.StatusUnauthorized, auth.ErrBadLogin.Error())
		return
	}
	if s.Auth.Limit.Blocked(keys) {
		httpErr(w, http.StatusTooManyRequests, "失败次数过多，请 15 分钟后再试")
		return
	}
	tok, u, err := s.Auth.Login(r.Context(), in.Username, in.Password, r.UserAgent())
	if err != nil {
		if !errors.Is(err, auth.ErrExpired) {
			s.Auth.Limit.NoteKeys(keys)
		}
		httpErr(w, http.StatusUnauthorized, err.Error())
		return
	}
	s.Auth.SetCookie(w, tok)
	writeJSON(w, s.meJSON(r, u))
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var in struct{ Code, Username, Password string }
	if readJSON(r, &in) != nil {
		httpErr(w, 400, "请求格式错误")
		return
	}
	ip := s.Auth.ClientIP(r)
	inviteKeys, signupKeys := auth.InviteKeys(ip), auth.SignupKeys(ip)
	// 不带邀请码：只有管理后台打开了“谁都能注册”才行，同一地址 15 分钟最多 3 个
	open := strings.TrimSpace(in.Code) == "" && s.Auth.OpenSignup.Load()
	if s.Auth.Limit.Blocked(inviteKeys) || (open && s.Auth.Limit.Blocked(signupKeys)) {
		httpErr(w, http.StatusTooManyRequests, "尝试次数过多，请稍后再试")
		return
	}
	if _, err := s.Auth.Register(r.Context(), in.Code, in.Username, in.Password); err != nil {
		if errors.Is(err, auth.ErrInvite) {
			s.Auth.Limit.NoteKeys(inviteKeys)
		}
		httpErr(w, 400, err.Error())
		return
	}
	if open {
		s.Auth.Limit.NoteKeys(signupKeys)
	}
	tok, u, err := s.Auth.Login(r.Context(), in.Username, in.Password, r.UserAgent())
	if err != nil {
		s.fail(w, err)
		return
	}
	s.Auth.SetCookie(w, tok)
	writeJSON(w, s.meJSON(r, u))
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	n, err := s.Auth.UserCount(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	if n > 0 {
		if s.Setup != nil {
			s.Setup.Invalidate()
		}
		httpErr(w, http.StatusConflict, auth.ErrAlreadySetup.Error())
		return
	}
	var in struct{ Code, Username, Password string }
	if readJSON(r, &in) != nil {
		httpErr(w, http.StatusBadRequest, "请求格式错误")
		return
	}
	if s.Setup == nil {
		httpErr(w, http.StatusNotFound, auth.ErrSetupUnavailable.Error())
		return
	}
	if s.Setup.Exhausted() {
		httpErr(w, http.StatusTooManyRequests, auth.ErrSetupExhausted.Error())
		return
	}
	ip := s.Auth.ClientIP(r)
	keys := auth.SetupKeys(ip)
	if s.Auth.Limit.Blocked(keys) {
		httpErr(w, http.StatusTooManyRequests, "失败次数过多，请 15 分钟后再试")
		return
	}
	if err := s.Setup.Verify(in.Code); err != nil {
		switch {
		case errors.Is(err, auth.ErrBadSetupCode):
			s.Auth.Limit.NoteKeys(keys)
			httpErr(w, http.StatusForbidden, err.Error())
		case errors.Is(err, auth.ErrSetupExhausted):
			s.Auth.Limit.NoteKeys(keys)
			httpErr(w, http.StatusTooManyRequests, err.Error())
		default:
			httpErr(w, http.StatusNotFound, err.Error())
		}
		return
	}
	tok, u, err := s.Auth.SetupAdmin(r.Context(), in.Username, in.Password, r.UserAgent())
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrAlreadySetup):
			s.Setup.Invalidate()
			httpErr(w, http.StatusConflict, err.Error())
		case errors.Is(err, auth.ErrBadUsername), errors.Is(err, auth.ErrWeakPassword), errors.Is(err, auth.ErrUsernameTaken):
			httpErr(w, http.StatusBadRequest, err.Error())
		default:
			s.fail(w, err)
		}
		return
	}
	s.Setup.Invalidate()
	s.dropStatus()
	s.Auth.SetCookie(w, tok)
	writeJSON(w, s.meJSON(r, u))
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := auth.SessionCookie(r); err == nil {
		if expected := r.Header.Get("X-SMPlayer-User"); expected != "" {
			if u, err := s.Auth.Session(r.Context(), c.Value); err == nil && expected != strconv.FormatInt(u.ID, 10) {
				httpErr(w, http.StatusConflict, "浏览器登录账号已切换，请刷新页面")
				return
			}
		}
		if err := s.Auth.Logout(r.Context(), c.Value); err != nil {
			s.fail(w, err)
			return
		}
	}
	s.Auth.ClearCookie(w)
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) meJSON(r *http.Request, u *auth.User) map[string]any {
	var settings map[string]any
	json.Unmarshal([]byte(u.Settings), &settings)
	if settings == nil {
		settings = map[string]any{}
	}
	out := map[string]any{"id": u.ID, "username": u.Username, "display_name": u.DisplayName, "is_admin": u.IsAdmin, "settings": settings,
		"expires": nil, "days_left": nil}
	if u.Expires != "" && !u.IsAdmin {
		// 到期日和剩余天数：客户端在快到期时提醒
		out["expires"] = auth.ExpiryDate(u.Expires)
		if t, err := time.Parse(time.RFC3339, u.Expires); err == nil {
			out["days_left"] = max(0, int(time.Until(t).Hours()/24))
		}
	}
	return out
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.meJSON(r, UserFrom(r.Context())))
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	var in map[string]any
	if readJSON(r, &in) != nil {
		httpErr(w, 400, "请求格式错误")
		return
	}
	raw, _ := json.Marshal(in)
	if len(raw) > 16<<10 {
		httpErr(w, 400, "设置过大")
		return
	}
	u := UserFrom(r.Context())
	if _, err := s.S.DB.ExecContext(r.Context(), `UPDATE users SET settings=? WHERE id=?`, string(raw), u.ID); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	var in struct{ Old, New string }
	if readJSON(r, &in) != nil {
		httpErr(w, 400, "请求格式错误")
		return
	}
	u := UserFrom(r.Context())
	keys := map[string]int{"pwcheck:" + strconv.FormatInt(u.ID, 10): 10}
	if s.Auth.Limit.Blocked(keys) {
		httpErr(w, http.StatusTooManyRequests, "失败次数过多，请 15 分钟后再试")
		return
	}
	if !s.Auth.VerifyPassword(r.Context(), u.ID, in.Old) {
		s.Auth.Limit.NoteKeys(keys)
		httpErr(w, 400, "原密码错误")
		return
	}
	// 改密码的同时退出其他所有设备，只保留当前这个会话
	keep := ""
	if c, err := auth.SessionCookie(r); err == nil {
		keep = c.Value
	}
	if err := s.Auth.SetPassword(r.Context(), u.ID, in.New, keep); err != nil {
		httpErr(w, 400, err.Error())
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// changeUsername 自己改登录用户名，要输当前密码确认；网页会话不受影响，
// App 里要用新用户名重新登录
func (s *Server) changeUsername(w http.ResponseWriter, r *http.Request) {
	var in struct{ Username, Password string }
	if readJSON(r, &in) != nil {
		httpErr(w, 400, "请求格式错误")
		return
	}
	u := UserFrom(r.Context())
	keys := map[string]int{"pwcheck:" + strconv.FormatInt(u.ID, 10): 10}
	if s.Auth.Limit.Blocked(keys) {
		httpErr(w, http.StatusTooManyRequests, "失败次数过多，请 15 分钟后再试")
		return
	}
	if !s.Auth.VerifyPassword(r.Context(), u.ID, in.Password) {
		s.Auth.Limit.NoteKeys(keys)
		httpErr(w, 400, "密码错误")
		return
	}
	if err := s.Auth.Rename(r.Context(), u.ID, in.Username); err != nil {
		httpErr(w, 400, err.Error())
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}
