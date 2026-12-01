package auth

import (
	"context"
	"errors"
	"testing"
)

func TestCreateBatchNumbersOn(t *testing.T) {
	a := newTestAuth(t)
	ctx := context.Background()
	if _, err := a.CreateUser(ctx, "sm007", "password1", false); err != nil {
		t.Fatal(err)
	}
	if _, err := a.CreateUser(ctx, "smile", "password1", false); err != nil { // same prefix, no number: ignored
		t.Fatal(err)
	}
	list, err := a.CreateBatch(ctx, "sm", 3)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"sm008", "sm009", "sm010"}
	for i, acc := range list {
		if acc.Username != want[i] || len(acc.Password) != 10 || acc.ID == 0 {
			t.Fatalf("account %d = %+v, want %s", i, acc, want[i])
		}
		if _, err := a.SubsonicLogin(ctx, acc.Username, acc.Password); err != nil {
			t.Fatalf("%s cannot log in: %v", acc.Username, err)
		}
	}
	if _, err := a.CreateBatch(ctx, "sm", 0); !errors.Is(err, ErrBatchSize) {
		t.Fatalf("count 0: %v", err)
	}
	if _, err := a.CreateBatch(ctx, "a b", 1); !errors.Is(err, ErrBadUsername) {
		t.Fatalf("bad prefix: %v", err)
	}
}

func TestRename(t *testing.T) {
	a := newTestAuth(t)
	ctx := context.Background()
	id, _ := a.CreateUser(ctx, "sm001", "password1", false)
	a.CreateUser(ctx, "taken", "password1", false)
	if err := a.Rename(ctx, id, "Taken"); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("rename to an existing name (any case): %v", err)
	}
	if err := a.Rename(ctx, id, "小明"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SubsonicLogin(ctx, "小明", "password1"); err != nil {
		t.Fatalf("new name cannot log in: %v", err)
	}
	if _, err := a.SubsonicLogin(ctx, "sm001", "password1"); err == nil {
		t.Fatal("old name still logs in")
	}
	var display string
	a.S.DB.QueryRow(`SELECT display_name FROM users WHERE id=?`, id).Scan(&display)
	if display != "小明" {
		t.Fatalf("display name = %q", display)
	}
}
