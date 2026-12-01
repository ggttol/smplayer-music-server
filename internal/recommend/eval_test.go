package recommend

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"smplayer/internal/store"
)

// run by hand against a copy of the live database:
//
//	EVAL_DB=/tmp/smtest/data/eval.db EVAL_USERS=alice,bob go test ./internal/recommend -run Eval -v
func TestEval(t *testing.T) {
	path := os.Getenv("EVAL_DB")
	if path == "" {
		t.Skip()
	}
	ctx := context.Background()
	s, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if os.Getenv("EVAL_KEEP") == "" || Stale(ctx, s) {
		at := time.Now()
		n, err := Rebuild(ctx, s)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Printf("rebuilt %d songs in %v\n", n, time.Since(at))
	}
	e := New(s)
	show := func(id int64, why string) {
		var title, artist, album string
		var pop float64
		var hit int
		s.DB.QueryRow(`SELECT t.title, t.artist, COALESCE(al.title,''), COALESCE(p.pop,0), COALESCE(p.hit,0) FROM tracks t
			LEFT JOIN albums al ON al.id=t.album_id LEFT JOIN track_pop p ON p.track_id=t.id WHERE t.id=?`, id).Scan(&title, &artist, &album, &pop, &hit)
		fmt.Printf("  %-22s %s - %s  [%s] pop %.1f hit %d\n", why, artist, title, album, pop, hit)
	}
	for _, name := range strings.Split(os.Getenv("EVAL_USERS"), ",") {
		var uid int64
		s.DB.QueryRow(`SELECT id FROM users WHERE username=?`, name).Scan(&uid)
		fmt.Printf("\n===== %s (%d) daily\n", name, uid)
		s.DB.Exec(`DELETE FROM daily_picks WHERE user_id=?`, uid)
		at := time.Now()
		picks, err := e.Daily(ctx, uid, 0)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Println("  took", time.Since(at))
		for _, p := range picks {
			show(p.ID, p.Why)
		}
		for i := 0; i < 2; i++ {
			fmt.Printf("----- %s radio %d\n", name, i+1)
			ids, _ := e.Radio(ctx, uid, 0, 0, 10)
			for _, id := range ids {
				show(id, "")
			}
		}
		if seed := os.Getenv("EVAL_SEED"); seed != "" {
			var aid int64
			s.DB.QueryRow(`SELECT id FROM artists WHERE name=?`, seed).Scan(&aid)
			fmt.Printf("----- %s radio seeded %s\n", name, seed)
			ids, _ := e.Radio(ctx, uid, aid, 0, 20)
			for _, id := range ids {
				show(id, "")
			}
			fmt.Printf("----- top %s\n", seed)
			for _, id := range e.Top(ctx, aid, 12) {
				show(id, "")
			}
		}
		fmt.Printf("----- %s popular\n", name)
		ids, _ := e.Popular(ctx, uid, 15)
		for _, id := range ids {
			show(id, "")
		}
	}
}
