package auth

import (
	"fmt"
	"testing"
)

// 审计 M1：大量不同的键不会让表无限增长
func TestLimiterBounded(t *testing.T) {
	var l Limiter
	for i := 0; i < limitKeys*2; i++ {
		l.Note(fmt.Sprintf("ip:10.0.%d.%d", i/256, i%256))
	}
	if n := len(l.fail); n > limitKeys {
		t.Fatalf("limiter grew to %d keys", n)
	}
}

// 审计 M2 / M3：同一用户名失败到上限后被锁；邀请码按地址计，别人不受影响
func TestLimiterKeys(t *testing.T) {
	var l Limiter
	keys := LoginKeys("Fam", "1.2.3.4")
	for i := 0; i < limitPerUser; i++ {
		l.NoteKeys(keys)
	}
	if !l.Blocked(LoginKeys("fam", "5.6.7.8")) {
		t.Fatal("username not blocked from another address")
	}
	for i := 0; i < 10; i++ {
		l.NoteKeys(InviteKeys("1.2.3.4"))
	}
	if !l.Blocked(InviteKeys("1.2.3.4")) || l.Blocked(InviteKeys("9.9.9.9")) {
		t.Fatal("invite limit should be per address")
	}
}
