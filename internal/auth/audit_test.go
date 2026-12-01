package auth

import (
	"context"
	"path/filepath"
	"testing"

	"smplayer/internal/store"
)

func newTestAuth(t *testing.T) *Auth {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	a, err := New(st, filepath.Join(dir, "secret.key"), false)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// 审计 H3：邀请码更新失败时整个注册回滚，不留下能登录的账号，邀请码仍可用；也不 panic
func TestRegisterIsAtomic(t *testing.T) {
	a := newTestAuth(t)
	ctx := context.Background()
	code, err := a.CreateInvite(ctx, 0, 7)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.S.DB.ExecContext(ctx, `CREATE TRIGGER fail_invite BEFORE UPDATE ON invites BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Register(ctx, code, "orphan", "password-123"); err == nil {
		t.Fatal("register succeeded despite failing invite update")
	}
	if _, _, err := a.Login(ctx, "orphan", "password-123", "t"); err == nil {
		t.Fatal("orphan account can log in")
	}
	a.S.DB.ExecContext(ctx, `DROP TRIGGER fail_invite`)
	if _, err := a.Register(ctx, code, "family", "password-123"); err != nil {
		t.Fatalf("invite not reusable after rollback: %v", err)
	}
	if _, err := a.Register(ctx, code, "second", "password-123"); err != ErrInvite {
		t.Fatalf("invite used twice: %v", err)
	}
}

// 审计 H4：校验旧密码之后、写入会话之前改了密码，旧登录不能再拿到会话
func TestLoginAfterPasswordChangeRace(t *testing.T) {
	a := newTestAuth(t)
	ctx := context.Background()
	id, _ := a.CreateUser(ctx, "fam", "old-password-1", false)
	var oldHash string
	a.S.DB.QueryRowContext(ctx, `SELECT pass_hash FROM users WHERE id=?`, id).Scan(&oldHash)
	// 旧密码已校验通过（拿到了 oldHash），这时管理员改了密码
	if err := a.SetPassword(ctx, id, "new-password-1", ""); err != nil {
		t.Fatal(err)
	}
	if tok, err := a.insertSession(ctx, id, oldHash, "late"); err == nil {
		t.Fatalf("stale login stored a session %q", tok)
	}
	if _, _, err := a.Login(ctx, "fam", "new-password-1", "t"); err != nil {
		t.Fatalf("new password rejected: %v", err)
	}
}

// 审计 M5：改密码撤销会话（keep 指定的除外）；M4：命令行建邀请码（没有创建者）能成功
func TestSetPasswordRevokesSessions(t *testing.T) {
	a := newTestAuth(t)
	ctx := context.Background()
	id, _ := a.CreateUser(ctx, "fam", "old-password-1", false)
	t1, _, _ := a.Login(ctx, "fam", "old-password-1", "phone")
	t2, _, _ := a.Login(ctx, "fam", "old-password-1", "web")
	if err := a.SetPassword(ctx, id, "new-password-1", t2); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Session(ctx, t1); err == nil {
		t.Fatal("other session survived password change")
	}
	if _, err := a.Session(ctx, t2); err != nil {
		t.Fatal("kept session revoked")
	}
	a.SetPassword(ctx, id, "newer-password-1", "")
	if _, err := a.Session(ctx, t2); err == nil {
		t.Fatal("session survived CLI-style password change")
	}
	if _, err := a.CreateInvite(ctx, 0, 7); err != nil {
		t.Fatalf("CLI invite failed: %v", err)
	}
}
