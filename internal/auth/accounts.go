package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/crypto/bcrypt"
)

// MaxBatch is the most accounts one batch can create.
const MaxBatch = 500

var ErrBatchSize = fmt.Errorf("一次可以建 1–%d 个账号", MaxBatch)

// passwordChars leaves out characters that are easy to misread (0/O, 1/l/I, 5/S).
const passwordChars = "abcdefghjkmnpqrstuvwxyzACDEFGHJKLMNPQRTUVWXY2346789"

// RandomPassword returns a 10-character password that is easy to read aloud.
func RandomPassword() string {
	b := make([]byte, 10)
	n := big.NewInt(int64(len(passwordChars)))
	for i := range b {
		v, _ := rand.Int(rand.Reader, n)
		b[i] = passwordChars[v.Int64()]
	}
	return string(b)
}

// Rename changes the login name. Everything else hangs off the user id, so
// nothing else moves. The display name follows when it was still the old login name.
func (a *Auth) Rename(ctx context.Context, uid int64, name string) error {
	name = strings.TrimSpace(name)
	if !validUsername(name) {
		return ErrBadUsername
	}
	_, err := a.S.DB.ExecContext(ctx, `UPDATE users SET
		display_name=CASE WHEN display_name='' OR display_name=username THEN ? ELSE display_name END,
		username=? WHERE id=?`, name, name, uid)
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return ErrUsernameTaken
	}
	return err
}

// NewAccount is one account from CreateBatch, with its password in clear so
// the admin can hand it out. It is not stored anywhere.
type NewAccount struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// CreateBatch adds count normal accounts named prefix + number (sm501,
// sm502, …), numbering on from the highest existing account with that
// prefix, each with a random password. All or nothing.
func (a *Auth) CreateBatch(ctx context.Context, prefix string, count int) ([]NewAccount, error) {
	prefix = strings.TrimSpace(prefix)
	if count < 1 || count > MaxBatch {
		return nil, ErrBatchSize
	}
	if prefix == "" || !validUsername(prefix+"000") {
		return nil, ErrBadUsername
	}
	start, err := a.nextNumber(ctx, prefix)
	if err != nil {
		return nil, err
	}
	width := max(3, len(strconv.Itoa(start+count-1)))
	out := make([]NewAccount, count)
	hashes := make([]string, count)
	for i := range out {
		out[i] = NewAccount{Username: fmt.Sprintf("%s%0*d", prefix, width, start+i), Password: RandomPassword()}
		if !validUsername(out[i].Username) {
			return nil, ErrBadUsername
		}
	}
	// bcrypt is slow on purpose: hash on a few cores at once
	var wg sync.WaitGroup
	var hashErr error
	var mu sync.Mutex
	jobs := make(chan int)
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				h, err := bcrypt.GenerateFromPassword([]byte(out[i].Password), bcrypt.DefaultCost)
				if err != nil {
					mu.Lock()
					hashErr = err
					mu.Unlock()
					continue
				}
				hashes[i] = string(h)
			}
		}()
	}
	for i := range out {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	if hashErr != nil {
		return nil, hashErr
	}
	expires := a.newExpiry()
	tx, err := a.S.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	for i := range out {
		id, err := insertUser(ctx, tx, out[i].Username, hashes[i], false, expires)
		if err != nil {
			if errors.Is(err, ErrUsernameTaken) {
				return nil, fmt.Errorf("%s：%w", out[i].Username, err)
			}
			return nil, err
		}
		out[i].ID = id
	}
	return out, tx.Commit()
}

// nextNumber is one more than the highest number used after prefix (1 if none).
func (a *Auth) nextNumber(ctx context.Context, prefix string) (int, error) {
	n := len([]rune(prefix)) // SQLite substr counts characters, not bytes
	rows, err := a.S.DB.QueryContext(ctx, `SELECT username FROM users WHERE substr(lower(username), 1, ?) = lower(?)`, n, prefix)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	top := 0
	for rows.Next() {
		var name string
		rows.Scan(&name)
		r := []rune(name)
		if len(r) <= n {
			continue
		}
		if v, err := strconv.Atoi(string(r[n:])); err == nil && v > top {
			top = v
		}
	}
	return top + 1, rows.Err()
}
