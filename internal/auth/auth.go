// Package auth implements accounts, sessions and invites.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/bcrypt"

	"smplayer/internal/store"
)

const (
	CookieName = "smplayer_session"
	// OldCookieName (Music) and OlderCookieName (GTMusic) are the session
	// cookies from before the renames, still accepted.
	OldCookieName   = "music_session"
	OlderCookieName = "gtm_session"
	sessionLife     = 90 * 24 * time.Hour
)

var (
	ErrBadLogin      = errors.New("用户名或密码错误")
	ErrInvite        = errors.New("邀请码无效或已过期")
	ErrUsernameTaken = errors.New("用户名已被使用")
	ErrWeakPassword  = errors.New("密码至少 8 位")
	ErrBadUsername   = errors.New("用户名为 2–32 位字母、数字、下划线或中文")
	ErrExpired       = errors.New("账号已到期，请联系管理员续期")
	ErrBadDate       = errors.New("到期日要写成 2027-02-07 这样")
)

type User struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	IsAdmin     bool   `json:"is_admin"`
	Settings    string `json:"-"`
	// Expires is the instant the account stops working (RFC 3339), "" = never.
	Expires string `json:"-"`
}

type Auth struct {
	S              *store.Store
	key            []byte
	Secure         bool
	TrustedProxies []netip.Prefix
	okLogins       sync.Map // Subsonic logins recently verified: sha256(hash, password) -> expiry
	Limit          Limiter  // failed logins, shared by the web and the Subsonic API

	// OpenSignup lets anyone register without an invite code; DefaultDays is
	// how long a new account (invite, open signup, batch) lasts, 0 = forever.
	// Both are changed from the admin console while the server runs.
	OpenSignup  atomic.Bool
	DefaultDays atomic.Int64
	seen        sync.Map // session or device key -> time last written to the database
}

// New loads (or creates) the 32-byte server secret.
func New(s *store.Store, secretPath string, secure bool) (*Auth, error) {
	key, err := os.ReadFile(secretPath)
	if errors.Is(err, os.ErrNotExist) {
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		if err := os.WriteFile(secretPath, key, 0o600); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, errors.New("secret.key must be 32 bytes")
	}
	return &Auth{S: s, key: key, Secure: secure}, nil
}

func randToken(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

func validUsername(u string) bool {
	n := len([]rune(u))
	if n < 2 || n > 32 {
		return false
	}
	for _, r := range u {
		if !(r == '_' || r == '-' || r == '.' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= 0x4E00 && r <= 0x9FFF)) {
			return false
		}
	}
	return true
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// newUser validates and hashes outside any transaction (bcrypt is slow).
func newUser(username, password string) (string, string, error) {
	username = strings.TrimSpace(username)
	if !validUsername(username) {
		return "", "", ErrBadUsername
	}
	if len(password) < 8 {
		return "", "", ErrWeakPassword
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", "", err
	}
	return username, string(h), nil
}

func insertUser(ctx context.Context, db execer, username, hash string, admin bool, expires sql.NullString) (int64, error) {
	res, err := db.ExecContext(ctx, `INSERT INTO users(username, display_name, pass_hash, is_admin, created_at, expires_at) VALUES(?,?,?,?,?,?)`,
		username, username, hash, admin, store.Now(), expires)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return 0, ErrUsernameTaken
		}
		return 0, err
	}
	return res.LastInsertId()
}

// CreateUser adds an account (used by the CLI).
func (a *Auth) CreateUser(ctx context.Context, username, password string, admin bool) (int64, error) {
	name, hash, err := newUser(username, password)
	if err != nil {
		return 0, err
	}
	return insertUser(ctx, a.S.DB, name, hash, admin, sql.NullString{})
}

// UserCount returns the total number of user accounts in the database.
func (a *Auth) UserCount(ctx context.Context) (int64, error) {
	var n int64
	err := a.S.DB.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&n)
	return n, err
}

// BootstrapAdmin creates the initial administrator account when no users exist
// yet (e.g. first run with SMPLAYER_ADMIN_USER / SMPLAYER_ADMIN_PASSWORD).
// If any user already exists, it does nothing and returns (false, nil).
func (a *Auth) BootstrapAdmin(ctx context.Context, username, password string) (bool, error) {
	n, err := a.UserCount(ctx)
	if err != nil {
		return false, err
	}
	if n > 0 {
		return false, nil
	}
	name, hash, err := newUser(username, password)
	if err != nil {
		return false, err
	}
	tx, err := a.S.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&n); err != nil {
		return false, err
	}
	if n > 0 {
		return false, nil
	}
	if _, err := insertUser(ctx, tx, name, hash, true, sql.NullString{}); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// cst is the zone expiry dates are read in: an account that expires on a day
// works until the end of that day in China.
var cst = time.FixedZone("CST", 8*3600)

// ExpiryFromDate turns a date (2027-02-07) into the stored instant: the end
// of that day. "" stays "" (never expires).
func ExpiryFromDate(date string) (string, error) {
	date = strings.TrimSpace(date)
	if date == "" {
		return "", nil
	}
	t, err := time.ParseInLocation("2006-01-02", date, cst)
	if err != nil {
		return "", ErrBadDate
	}
	return t.AddDate(0, 0, 1).UTC().Format(time.RFC3339), nil
}

// ExpiryDate is the last day an account works, for display ("" = never).
func ExpiryDate(expires string) string {
	t, err := time.Parse(time.RFC3339, expires)
	if err != nil {
		return ""
	}
	return t.In(cst).Add(-time.Second).Format("2006-01-02")
}

// Expired reports whether an expiry instant has passed.
func Expired(expires string) bool {
	if expires == "" {
		return false
	}
	t, err := time.Parse(time.RFC3339, expires)
	return err != nil || !time.Now().Before(t)
}

// ExtendExpiry moves an expiry days further on, counted from today when it
// has already passed. Accounts that never expire stay that way.
func ExtendExpiry(expires string, days int) string {
	if expires == "" {
		return ""
	}
	t, err := time.Parse(time.RFC3339, expires)
	now := time.Now()
	if err != nil || t.Before(now) {
		y, m, d := now.In(cst).Date()
		t = time.Date(y, m, d+1, 0, 0, 0, 0, cst)
	}
	return t.In(cst).AddDate(0, 0, days).UTC().Format(time.RFC3339)
}

// newExpiry is the expiry of an account created now.
func (a *Auth) newExpiry() sql.NullString {
	days := int(a.DefaultDays.Load())
	if days <= 0 {
		return sql.NullString{}
	}
	y, m, d := time.Now().In(cst).Date()
	return sql.NullString{String: time.Date(y, m, d+1+days, 0, 0, 0, 0, cst).UTC().Format(time.RFC3339), Valid: true}
}

// SetPassword changes the password and, in the same transaction, signs the
// user out everywhere except the session keep ("" = everywhere). Logins that
// verified the old password but had not stored their session yet fail too,
// because Login only inserts while the hash it checked is still current.
func (a *Auth) SetPassword(ctx context.Context, uid int64, password, keep string) error {
	if len(password) < 8 {
		return ErrWeakPassword
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	tx, err := a.S.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE users SET pass_hash=? WHERE id=?`, string(h), uid); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id=? AND token_hash<>?`, uid, hashToken(keep)); err != nil {
		return err
	}
	return tx.Commit()
}

// VerifyPassword checks a user's current password without creating a session.
func (a *Auth) VerifyPassword(ctx context.Context, uid int64, password string) bool {
	var hash string
	if a.S.DB.QueryRowContext(ctx, `SELECT pass_hash FROM users WHERE id=? AND disabled=0`, uid).Scan(&hash) != nil {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// Login verifies credentials and returns a new session token.
func (a *Auth) Login(ctx context.Context, username, password, ua string) (string, *User, error) {
	var u User
	var hash string
	var disabled bool
	err := a.S.DB.QueryRowContext(ctx, `SELECT id, username, display_name, is_admin, pass_hash, disabled, settings, COALESCE(expires_at,'') FROM users WHERE username=?`,
		strings.TrimSpace(username)).Scan(&u.ID, &u.Username, &u.DisplayName, &u.IsAdmin, &hash, &disabled, &u.Settings, &u.Expires)
	if err != nil {
		return "", nil, ErrBadLogin
	}
	if disabled {
		return "", nil, ErrBadLogin
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return "", nil, ErrBadLogin
	}
	// only after the password: whether an account exists or has run out is not for strangers
	if u.lapsed() {
		return "", nil, ErrExpired
	}
	tok, err := a.insertSession(ctx, u.ID, hash, ua)
	if err != nil {
		return "", nil, err
	}
	return tok, &u, nil
}

// insertSession stores a new session only while checkedHash is still the
// user's password hash (and the account is enabled): a password change between
// verifying and storing makes it insert nothing, so the old password cannot
// mint a session after the change revoked the others.
func (a *Auth) insertSession(ctx context.Context, uid int64, checkedHash, ua string) (string, error) {
	tok := randToken(32)
	now := time.Now().UTC()
	if len(ua) > 200 {
		ua = ua[:200]
	}
	res, err := a.S.DB.ExecContext(ctx, `INSERT INTO sessions(token_hash, user_id, created_at, expires_at, user_agent)
		SELECT ?,?,?,?,? WHERE EXISTS (SELECT 1 FROM users WHERE id=? AND pass_hash=? AND disabled=0)`,
		hashToken(tok), uid, now.Format(time.RFC3339), now.Add(sessionLife).Format(time.RFC3339), ua, uid, checkedHash)
	if err != nil {
		return "", err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return "", ErrBadLogin
	}
	return tok, nil
}

// lapsed: the account has run out (administrators never do).
func (u *User) lapsed() bool { return !u.IsAdmin && Expired(u.Expires) }

func (a *Auth) Logout(ctx context.Context, tok string) error {
	_, err := a.S.DB.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash=?`, hashToken(tok))
	return err
}

// Session resolves a session token.
func (a *Auth) Session(ctx context.Context, tok string) (*User, error) {
	if tok == "" {
		return nil, ErrBadLogin
	}
	var u User
	var exp string
	err := a.S.DB.QueryRowContext(ctx, `SELECT u.id, u.username, u.display_name, u.is_admin, u.settings, s.expires_at, COALESCE(u.expires_at,'')
		FROM sessions s JOIN users u ON u.id=s.user_id WHERE s.token_hash=? AND u.disabled=0`, hashToken(tok)).
		Scan(&u.ID, &u.Username, &u.DisplayName, &u.IsAdmin, &u.Settings, &exp, &u.Expires)
	if err != nil {
		return nil, ErrBadLogin
	}
	if t, err := time.Parse(time.RFC3339, exp); err != nil || time.Now().After(t) {
		a.Logout(ctx, tok)
		return nil, ErrBadLogin
	}
	if u.lapsed() {
		return nil, ErrExpired
	}
	return &u, nil
}

func (a *Auth) SetCookie(w http.ResponseWriter, tok string) {
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: tok, Path: "/", HttpOnly: true, Secure: a.Secure,
		SameSite: http.SameSiteLaxMode, MaxAge: int(sessionLife.Seconds())})
}

func (a *Auth) ClearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: CookieName, Value: "", Path: "/", HttpOnly: true, Secure: a.Secure, MaxAge: -1})
	http.SetCookie(w, &http.Cookie{Name: OldCookieName, Value: "", Path: "/", HttpOnly: true, Secure: a.Secure, MaxAge: -1})
	http.SetCookie(w, &http.Cookie{Name: OlderCookieName, Value: "", Path: "/", HttpOnly: true, Secure: a.Secure, MaxAge: -1})
}

// --- invites ---

func (a *Auth) CreateInvite(ctx context.Context, by int64, days int) (string, error) {
	if days <= 0 {
		days = 7
	}
	code := strings.ToUpper(randToken(9))
	now := time.Now().UTC()
	// by == 0: created from the command line, no user behind it
	creator := sql.NullInt64{Int64: by, Valid: by > 0}
	_, err := a.S.DB.ExecContext(ctx, `INSERT INTO invites(code, created_by, created_at, expires_at) VALUES(?,?,?,?)`,
		code, creator, now.Format(time.RFC3339), now.Add(time.Duration(days)*24*time.Hour).Format(time.RFC3339))
	return code, err
}

// Register consumes an invite and creates a normal user, in one transaction:
// either both happen or neither (no account left behind with the invite unused).
func (a *Auth) Register(ctx context.Context, code, username, password string) (int64, error) {
	code = strings.TrimSpace(code)
	if code == "" && a.OpenSignup.Load() {
		name, hash, err := newUser(username, password)
		if err != nil {
			return 0, err
		}
		return insertUser(ctx, a.S.DB, name, hash, false, a.newExpiry())
	}
	if !a.inviteUsable(ctx, a.S.DB, code) {
		return 0, ErrInvite
	}
	name, hash, err := newUser(username, password)
	if err != nil {
		return 0, err
	}
	tx, err := a.S.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if !a.inviteUsable(ctx, tx, code) {
		return 0, ErrInvite
	}
	id, err := insertUser(ctx, tx, name, hash, false, a.newExpiry())
	if err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `UPDATE invites SET used_by=?, used_at=? WHERE code=? AND used_by IS NULL`, id, store.Now(), code)
	if err != nil {
		return 0, err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return 0, ErrInvite
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return id, nil
}

func (a *Auth) inviteUsable(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, code string) bool {
	var exp string
	var used sql.NullInt64
	if db.QueryRowContext(ctx, `SELECT expires_at, used_by FROM invites WHERE code=?`, code).Scan(&exp, &used) != nil || used.Valid {
		return false
	}
	t, err := time.Parse(time.RFC3339, exp)
	return err == nil && time.Now().Before(t)
}

// SubsonicLogin checks a Subsonic client's username and account password.
// A match is remembered for a while (keyed on the stored hash, so a
// password change drops it): clients send the password with every request
// and bcrypt is slow.
func (a *Auth) SubsonicLogin(ctx context.Context, username, password string) (*User, error) {
	var u User
	var hash string
	err := a.S.DB.QueryRowContext(ctx, `SELECT id, username, display_name, is_admin, settings, pass_hash, COALESCE(expires_at,'') FROM users WHERE username=? AND disabled=0`,
		username).Scan(&u.ID, &u.Username, &u.DisplayName, &u.IsAdmin, &u.Settings, &hash, &u.Expires)
	if err != nil || password == "" {
		return nil, ErrBadLogin
	}
	sum := sha256.Sum256([]byte(hash + "\x00" + password))
	k := string(sum[:])
	if exp, ok := a.okLogins.Load(k); !ok || !time.Now().Before(exp.(time.Time)) {
		if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
			return nil, ErrBadLogin
		}
		a.okLogins.Store(k, time.Now().Add(10*time.Minute))
	}
	if u.lapsed() {
		return nil, ErrExpired
	}
	return &u, nil
}

// SessionCookie returns the session cookie, accepting the pre-rename names.
func SessionCookie(r *http.Request) (*http.Cookie, error) {
	if c, err := r.Cookie(CookieName); err == nil {
		return c, nil
	}
	if c, err := r.Cookie(OldCookieName); err == nil {
		return c, nil
	}
	return r.Cookie(OlderCookieName)
}

// RevokeOthers signs the user out everywhere except the session keep.
func (a *Auth) RevokeOthers(ctx context.Context, uid int64, keep string) error {
	_, err := a.S.DB.ExecContext(ctx, `DELETE FROM sessions WHERE user_id=? AND token_hash<>?`, uid, hashToken(keep))
	return err
}

// Prune deletes expired sessions.
func (a *Auth) Prune(ctx context.Context) {
	a.S.DB.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < ?`, time.Now().UTC().Format(time.RFC3339))
}

// seenEvery is how often "last used" is written for one session or app.
const seenEvery = 5 * time.Minute

func (a *Auth) seenDue(key string) bool {
	now := time.Now()
	if t, ok := a.seen.Load(key); ok && now.Sub(t.(time.Time)) < seenEvery {
		return false
	}
	a.seen.Store(key, now)
	return true
}

// SessionSeen notes that a web session was just used (written every few minutes).
func (a *Auth) SessionSeen(tok, ip string) {
	h := hashToken(tok)
	if !a.seenDue("s:" + h) {
		return
	}
	go a.S.DB.ExecContext(context.Background(), `UPDATE sessions SET last_seen=?, ip=? WHERE token_hash=?`, store.Now(), ip, h)
}

// DeviceSeen notes that a user's app (the Subsonic client name) just made a request.
func (a *Auth) DeviceSeen(uid int64, client, ip, ua string) {
	client = strings.TrimSpace(client)
	if client == "" {
		client = "未知 App"
	}
	if r := []rune(client); len(r) > 60 {
		client = string(r[:60])
	}
	if len(ua) > 200 {
		ua = ua[:200]
	}
	if !a.seenDue("d:" + strconv.FormatInt(uid, 10) + ":" + client) {
		return
	}
	now := store.Now()
	go a.S.DB.ExecContext(context.Background(), `INSERT INTO devices(user_id, client, first_seen, last_seen, ip, user_agent) VALUES(?,?,?,?,?,?)
		ON CONFLICT(user_id, client) DO UPDATE SET last_seen=excluded.last_seen, ip=excluded.ip, user_agent=excluded.user_agent`, uid, client, now, now, ip, ua)
}
