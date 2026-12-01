package auth

import (
	"context"
	"path/filepath"
	"testing"

	"smplayer/internal/store"
)

func TestSubsonicLogin(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	a, err := New(st, filepath.Join(dir, "secret.key"), false)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	id, _ := a.CreateUser(ctx, "fam", "account-pw-1", false)
	for i := 0; i < 2; i++ { // second round hits the cache
		if u, err := a.SubsonicLogin(ctx, "fam", "account-pw-1"); err != nil || u.ID != id {
			t.Fatalf("round %d: %v", i, err)
		}
	}
	if _, err := a.SubsonicLogin(ctx, "fam", "wrong"); err == nil {
		t.Fatal("wrong password accepted")
	}
	a.SetPassword(ctx, id, "account-pw-2", "")
	if _, err := a.SubsonicLogin(ctx, "fam", "account-pw-1"); err == nil {
		t.Fatal("old password still accepted after change")
	}
	if _, err := a.SubsonicLogin(ctx, "fam", "account-pw-2"); err != nil {
		t.Fatal(err)
	}
	st.DB.Exec("UPDATE users SET disabled=1")
	if _, err := a.SubsonicLogin(ctx, "fam", "account-pw-2"); err == nil {
		t.Fatal("disabled user accepted")
	}
}
