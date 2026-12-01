package auth

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestExpiryDates(t *testing.T) {
	until, err := ExpiryFromDate("2027-02-07")
	if err != nil || until != "2027-02-07T16:00:00Z" { // the end of that day in China
		t.Fatalf("ExpiryFromDate = %q, %v", until, err)
	}
	if d := ExpiryDate(until); d != "2027-02-07" {
		t.Fatalf("ExpiryDate = %q", d)
	}
	if v, err := ExpiryFromDate(""); v != "" || err != nil {
		t.Fatalf("empty date = %q, %v", v, err)
	}
	if _, err := ExpiryFromDate("2027/02/07"); !errors.Is(err, ErrBadDate) {
		t.Fatalf("bad date: %v", err)
	}
	if ExtendExpiry("", 30) != "" {
		t.Fatal("an account that never expires must stay that way")
	}
	if got := ExpiryDate(ExtendExpiry(until, 30)); got != "2027-03-09" {
		t.Fatalf("extended to %q", got)
	}
	// already run out: counted from today, not from the old date
	old := time.Now().Add(-90 * 24 * time.Hour).UTC().Format(time.RFC3339)
	want := time.Now().In(cst).AddDate(0, 0, 30).Format("2006-01-02")
	if got := ExpiryDate(ExtendExpiry(old, 30)); got != want {
		t.Fatalf("extending an expired account gives %q, want %q", got, want)
	}
}

func TestExpiredAccountIsShutOut(t *testing.T) {
	a := newTestAuth(t)
	ctx := context.Background()
	id, err := a.CreateUser(ctx, "guest", "password1", false)
	if err != nil {
		t.Fatal(err)
	}
	tok, _, err := a.Login(ctx, "guest", "password1", "test")
	if err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	if _, err := a.S.DB.Exec(`UPDATE users SET expires_at=? WHERE id=?`, past, id); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.Login(ctx, "guest", "password1", "test"); !errors.Is(err, ErrExpired) {
		t.Fatalf("login after expiry: %v", err)
	}
	if _, _, err := a.Login(ctx, "guest", "wrong-password", "test"); !errors.Is(err, ErrBadLogin) {
		t.Fatalf("a wrong password must not reveal the account ran out: %v", err)
	}
	if _, err := a.Session(ctx, tok); !errors.Is(err, ErrExpired) {
		t.Fatalf("session after expiry: %v", err)
	}
	if _, err := a.SubsonicLogin(ctx, "guest", "password1"); !errors.Is(err, ErrExpired) {
		t.Fatalf("subsonic after expiry: %v", err)
	}
	// renewed: the same session and password work again
	future := time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	a.S.DB.Exec(`UPDATE users SET expires_at=? WHERE id=?`, future, id)
	if _, err := a.Session(ctx, tok); err != nil {
		t.Fatalf("session after renewal: %v", err)
	}
	if _, err := a.SubsonicLogin(ctx, "guest", "password1"); err != nil {
		t.Fatalf("subsonic after renewal: %v", err)
	}
	// administrators never run out
	a.S.DB.Exec(`UPDATE users SET expires_at=?, is_admin=1 WHERE id=?`, past, id)
	if _, _, err := a.Login(ctx, "guest", "password1", "test"); err != nil {
		t.Fatalf("admin with a past expiry: %v", err)
	}
}

func TestNewAccountsGetTheDefaultExpiry(t *testing.T) {
	a := newTestAuth(t)
	ctx := context.Background()
	a.DefaultDays.Store(365)
	list, err := a.CreateBatch(ctx, "sm", 1)
	if err != nil {
		t.Fatal(err)
	}
	var exp string
	a.S.DB.QueryRow(`SELECT COALESCE(expires_at,'') FROM users WHERE id=?`, list[0].ID).Scan(&exp)
	if want := time.Now().In(cst).AddDate(0, 0, 365).Format("2006-01-02"); ExpiryDate(exp) != want {
		t.Fatalf("batch account expires %q, want %q", ExpiryDate(exp), want)
	}
	// open signup is off unless switched on
	if _, err := a.Register(ctx, "", "walkin", "password1"); !errors.Is(err, ErrInvite) {
		t.Fatalf("register without a code: %v", err)
	}
	a.OpenSignup.Store(true)
	if _, err := a.Register(ctx, "", "walkin", "password1"); err != nil {
		t.Fatalf("open signup: %v", err)
	}
}
