package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode"
)

const (
	// setupCodeChars omits visually ambiguous characters (0/O, 1/I/L, 5/S).
	// 16 characters from a 29-character alphabet provide ~77.7 bits of entropy.
	setupCodeChars    = "ABCDEFGHJKMNPQRTUVWXYZ2346789"
	setupCodeGroups   = 4
	setupCodeGroupLen = 4

	// MaxSetupFailures is the process-wide failure cap for POST /api/setup.
	// Once reached (even across different client IPs), the setup code for this
	// process is permanently invalidated until the server restarts.
	MaxSetupFailures = 20
)

var (
	ErrSetupUnavailable = errors.New("当前未启用初始化设置")
	ErrAlreadySetup     = errors.New("已完成初始化设置，请直接登录")
	ErrBadSetupCode     = errors.New("设置码无效")
	ErrSetupExhausted   = errors.New("设置码错误次数过多，本次设置码已作废，请重启服务获取新设置码")
)

// SetupState tracks the in-memory one-time first-run setup code.
// Only the SHA-256 digest of the canonical code is retained in memory.
type SetupState struct {
	mu          sync.Mutex
	filePath    string
	maxFailures int
	active      bool
	exhausted   bool
	failures    int
	codeHash    [32]byte
}

// GenerateSetupCode returns a grouped, human-readable one-time setup code
// generated from crypto/rand (XXXX-XXXX-XXXX-XXXX, ~77.7 bits of entropy).
func GenerateSetupCode() (string, error) {
	limit := big.NewInt(int64(len(setupCodeChars)))
	var b strings.Builder
	b.Grow(setupCodeGroups*setupCodeGroupLen + setupCodeGroups - 1)
	for g := 0; g < setupCodeGroups; g++ {
		if g > 0 {
			b.WriteByte('-')
		}
		for i := 0; i < setupCodeGroupLen; i++ {
			v, err := rand.Int(rand.Reader, limit)
			if err != nil {
				return "", err
			}
			b.WriteByte(setupCodeChars[v.Int64()])
		}
	}
	return b.String(), nil
}

func normalizeSetupCode(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		if unicode.IsSpace(r) || r == '-' {
			continue
		}
		b.WriteRune(unicode.ToUpper(r))
	}
	return b.String()
}

// InitSetup prepares first-run setup state at server startup.
// When no users exist, it generates a fresh setup code and writes filePath
// (mode 0600), returning the plaintext code once for startup logging.
// When any user already exists, it removes any stale filePath and returns an
// inactive state with an empty code string.
func InitSetup(ctx context.Context, a *Auth, filePath string) (*SetupState, string, error) {
	n, err := a.UserCount(ctx)
	if err != nil {
		return nil, "", err
	}
	st := &SetupState{
		filePath:    filePath,
		maxFailures: MaxSetupFailures,
	}
	if n > 0 {
		if filePath != "" {
			if err := os.Remove(filePath); err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, "", err
			}
		}
		return st, "", nil
	}
	code, err := GenerateSetupCode()
	if err != nil {
		return nil, "", err
	}
	if filePath != "" {
		if err := writeSetupCodeFile(filePath, code); err != nil {
			return nil, "", err
		}
	}
	st.active = true
	st.codeHash = sha256.Sum256([]byte(normalizeSetupCode(code)))
	return st, code, nil
}

func writeSetupCodeFile(path, code string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".setup-code-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.WriteString(code + "\n"); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return os.Chmod(path, 0o600)
}

func removeSetupCodeFile(path string) {
	if path != "" {
		_ = os.Remove(path)
	}
}

// Exhausted reports whether the process-wide failure limit has been reached.
func (s *SetupState) Exhausted() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.exhausted
}

// Verify checks input against the active setup code in constant time.
// Wrong guesses increment the global failure counter and permanently invalidate
// the code (and delete setup-code.txt) once MaxSetupFailures is reached.
func (s *SetupState) Verify(input string) error {
	if s == nil {
		return ErrSetupUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exhausted {
		return ErrSetupExhausted
	}
	if !s.active {
		return ErrSetupUnavailable
	}
	got := sha256.Sum256([]byte(normalizeSetupCode(input)))
	if subtle.ConstantTimeCompare(got[:], s.codeHash[:]) == 1 {
		return nil
	}
	s.failures++
	limit := s.maxFailures
	if limit <= 0 {
		limit = MaxSetupFailures
	}
	if s.failures >= limit {
		s.exhausted = true
		s.active = false
		s.codeHash = [32]byte{}
		removeSetupCodeFile(s.filePath)
		return ErrSetupExhausted
	}
	return ErrBadSetupCode
}

// Invalidate clears the in-memory setup code and removes setup-code.txt.
func (s *SetupState) Invalidate() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.active = false
	s.codeHash = [32]byte{}
	removeSetupCodeFile(s.filePath)
}

// SetupAdmin creates the initial administrator account and signs them in if and
// only if no users exist yet. Checking the user count and inserting the account
// happen inside one immediate transaction so concurrent callers can only
// succeed once.
func (a *Auth) SetupAdmin(ctx context.Context, username, password, ua string) (string, *User, error) {
	n, err := a.UserCount(ctx)
	if err != nil {
		return "", nil, err
	}
	if n > 0 {
		return "", nil, ErrAlreadySetup
	}
	name, hash, err := newUser(username, password)
	if err != nil {
		return "", nil, err
	}
	tx, err := a.S.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", nil, err
	}
	defer tx.Rollback()
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&n); err != nil {
		return "", nil, err
	}
	if n > 0 {
		return "", nil, ErrAlreadySetup
	}
	id, err := insertUser(ctx, tx, name, hash, true, sql.NullString{})
	if err != nil {
		return "", nil, err
	}
	if err := tx.Commit(); err != nil {
		return "", nil, err
	}
	tok, err := a.insertSession(ctx, id, hash, ua)
	if err != nil {
		return "", nil, err
	}
	return tok, &User{ID: id, Username: name, DisplayName: name, IsAdmin: true, Settings: "{}"}, nil
}
