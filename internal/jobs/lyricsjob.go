package jobs

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"path"
	"strings"
	"sync"
	"time"

	"smplayer/internal/cue"
	"smplayer/internal/lyrics"
	"smplayer/internal/storage"
	"smplayer/internal/store"
)

// LyricsJob looks up the lyrics of the library ahead of time, so they show at
// once and all listeners share one copy: the sidecar .lrc, the file's embedded
// tag, then online providers when Online != nil (online_metadata enabled).
// Every candidate is cleaned and graded (lyrics.Check).
type LyricsJob struct {
	S          *store.Store
	Src        storage.Source
	Online     *lyrics.Online // nil when online_metadata is disabled
	tries      retries
	refusedRun int             // songs in a row with NetEase / QQ Music failures
	recheck    sync.Once       // stored lyrics go through lyrics.Fits once after start
	yueMemo    map[string]bool // lyrics.SongKey: QQ Music does not say Mandarin
}

// yueWanted: lyrics marked Cantonese that QQ Music has not been asked about.
// The mark comes from NetEase giving a romanization, which some users upload
// for Mandarin songs of Hong Kong singers too.
const yueWanted = `instr(c.lrc, '[la:yue]') > 0 AND c.yue_checked = 0`

// checkYue asks QQ Music about lyrics marked Cantonese (yueWanted) and drops
// the mark when it says the song is Mandarin. Versions of one song share the
// answer; a version tagged Cantonese, or lyrics in colloquial Cantonese,
// need no asking.
func (j *LyricsJob) checkYue(ctx context.Context, st *Status) (bool, error) {
	rows, err := j.S.DB.QueryContext(ctx, `SELECT c.track_id, t.title, t.artist, COALESCE(al.title,''), c.lrc
		FROM lyrics_cache c JOIN tracks t ON t.id=c.track_id LEFT JOIN albums al ON al.id=t.album_id
		WHERE `+yueWanted+` ORDER BY c.track_id LIMIT 20`)
	if err != nil {
		return false, err
	}
	type item struct {
		id                        int64
		title, artist, album, lrc string
	}
	var items []item
	for rows.Next() {
		var it item
		rows.Scan(&it.id, &it.title, &it.artist, &it.album, &it.lrc)
		items = append(items, it)
	}
	rows.Close()
	if j.yueMemo == nil {
		j.yueMemo = map[string]bool{}
	}
	for _, it := range items {
		st.setItem(it.artist + " - " + it.title + "（核对粤语）")
		yue := true
		if !lyrics.SurelyCantonese(it.title, it.album, it.lrc) {
			key := lyrics.SongKey(it.title, it.artist)
			v, seen := j.yueMemo[key]
			if !seen {
				// paced by Online: one every 5 s. QQ Music refuses some requests
				// at any pace (code 2001) and takes the same one a moment later.
				var l int
				var ok bool
				var err error
				for try := 0; try < 4; try++ {
					if l, ok, err = j.Online.Language(ctx, it.title, it.artist, it.album); err == nil || ctx.Err() != nil {
						break
					}
				}
				if err != nil {
					if ctx.Err() != nil {
						return false, ctx.Err()
					}
					return true, errors.New("QQ 音乐限流，稍后再核对粤语歌词：" + err.Error())
				}
				v = !ok || l != 0
				j.yueMemo[key] = v
			}
			yue = v
		}
		lrc := it.lrc
		if !yue {
			lrc = lyrics.Unmark(lrc)
			st.addDone()
		}
		if _, err := j.S.DB.ExecContext(ctx, `UPDATE lyrics_cache SET lrc=?, yue_checked=1 WHERE track_id=?`, lrc, it.id); err != nil {
			return false, err
		}
	}
	return len(items) > 0, nil
}

// recheck drops stored lyrics that lyrics.Fits now turns down (found before
// that rule), so they are looked up again.
func (j *LyricsJob) refit(ctx context.Context) error {
	rows, err := j.S.DB.QueryContext(ctx, `SELECT c.track_id, c.lrc, t.title, t.artist, COALESCE(ar.region,''), COALESCE(al.title,'')
		FROM lyrics_cache c JOIN tracks t ON t.id=c.track_id LEFT JOIN artists ar ON ar.id=t.artist_id
		LEFT JOIN albums al ON al.id=t.album_id WHERE c.grade>0`)
	if err != nil {
		return err
	}
	type song struct {
		id                int64
		lrc, title, album string
	}
	var drop []int64
	var mandarin []song
	for rows.Next() {
		var s song
		var artist, region string
		rows.Scan(&s.id, &s.lrc, &s.title, &artist, &region, &s.album)
		if ok, _ := lyrics.Fits(s.lrc, s.title, artist, region); !ok {
			drop = append(drop, s.id)
		} else if lyrics.Mandarin(s.title, s.album) {
			mandarin = append(mandarin, s)
		}
	}
	rows.Close()
	for _, s := range mandarin {
		if j.cantoTwin(ctx, s.id, s.title, s.album, s.lrc) {
			drop = append(drop, s.id)
		}
	}
	for _, id := range drop {
		if _, err := j.S.DB.ExecContext(ctx, `DELETE FROM lyrics_cache WHERE track_id=?`, id); err != nil {
			return err
		}
	}
	if len(drop) > 0 {
		slog.Info("lyrics recheck", "dropped", len(drop))
	}
	return rows.Err()
}

// cantoTwin: lyrics found for a "(国语)" song are those its Cantonese
// original in the library has (the Mandarin version shares title and singer;
// the original counts only when surely Cantonese: its own lyrics may be wrong).
func (j *LyricsJob) cantoTwin(ctx context.Context, id int64, title, album, lrc string) bool {
	if !lyrics.Mandarin(title, album) {
		return false
	}
	rows, err := j.S.DB.QueryContext(ctx, `SELECT t2.title, COALESCE(al.title,''), c.lrc FROM tracks t
		JOIN tracks t2 ON t2.artist_id=t.artist_id AND t2.id<>t.id JOIN lyrics_cache c ON c.track_id=t2.id
		LEFT JOIN albums al ON al.id=t2.album_id WHERE t.id=? AND c.grade>0`, id)
	if err != nil {
		return false
	}
	type other struct{ title, album, lrc string }
	var twins []other
	for rows.Next() {
		var o other
		rows.Scan(&o.title, &o.album, &o.lrc)
		if lyrics.SameSong(title, o.title) && !lyrics.Mandarin(o.title, o.album) {
			twins = append(twins, o)
		}
	}
	rows.Close()
	for _, o := range twins {
		if lyrics.SurelyCantonese(o.title, o.album, o.lrc) && lyrics.SameLyrics(lrc, o.lrc) {
			return true
		}
	}
	return false
}

// LyricsVer is the version of the lookup rules: lyrics found by an older
// version are looked up again.
const LyricsVer = 2

const lyricsRetry = 90 * 24 * time.Hour

// qqLater notes songs QQ Music was not asked about (it refused): they are
// tried again sooner.
const (
	qqLater      = "QQ 音乐限流没查，过几天再查"
	qqLaterRetry = 3 * 24 * time.Hour
)

func (j *LyricsJob) Name() string  { return "lyrics" }
func (j *LyricsJob) Title() string { return "歌词" }

const lyricsWanted = `t.present=1 AND NOT EXISTS(SELECT 1 FROM lyrics_cache c WHERE c.track_id=t.id AND
	(c.note=? OR (c.ver>=? AND (c.grade>0 OR c.fetched_at > CASE WHEN c.note=? THEN ? ELSE ? END))))`

func lyricsArgs() []any {
	ago := func(d time.Duration) string { return time.Now().Add(-d).UTC().Format(time.RFC3339) }
	return []any{NoteRemoved, LyricsVer, qqLater, ago(qqLaterRetry), ago(lyricsRetry)}
}

func (j *LyricsJob) Pending(ctx context.Context) int {
	j.recheck.Do(func() {
		if err := j.refit(ctx); err != nil {
			slog.Warn("lyrics recheck", "err", err)
		}
	})
	var n, y int
	j.S.DB.QueryRowContext(ctx, `SELECT count(*) FROM tracks t WHERE `+lyricsWanted, lyricsArgs()...).Scan(&n)
	if j.Online != nil {
		j.S.DB.QueryRowContext(ctx, `SELECT count(*) FROM lyrics_cache c WHERE `+yueWanted).Scan(&y)
	}
	return n + y
}

func (j *LyricsJob) Step(ctx context.Context, st *Status) (bool, error) {
	rows, err := j.S.DB.QueryContext(ctx, `SELECT t.id, t.artist || ' - ' || t.title FROM tracks t LEFT JOIN artists ar ON ar.id=t.artist_id
		WHERE `+lyricsWanted+`
		ORDER BY t.id IN (SELECT track_id FROM plays UNION SELECT ref_id FROM favorites WHERE kind='track' UNION SELECT track_id FROM playlist_tracks) DESC,
		COALESCE(ar.n_tracks,0) DESC, t.album_id, t.id LIMIT 20`, lyricsArgs()...)
	if err != nil {
		return false, err
	}
	type item struct {
		id   int64
		name string
	}
	var items []item
	for rows.Next() {
		var it item
		rows.Scan(&it.id, &it.name)
		items = append(items, it)
	}
	rows.Close()
	if len(items) == 0 {
		if j.Online == nil {
			return false, nil
		}
		return j.checkYue(ctx, st)
	}
	var fetch func(context.Context, string) ([]byte, error)
	if j.Src != nil {
		fetch = func(ctx context.Context, rel string) ([]byte, error) { return j.Src.Read(ctx, rel, 1<<20, true) }
	}
	useOnline := j.Online != nil
	for i, it := range items {
		if i > 0 && useOnline {
			select {
			case <-ctx.Done():
				return false, ctx.Err()
			case <-time.After(time.Second): // the providers are asked in parallel: about one request a second each
			}
		}
		st.setItem(it.name)
		var reqs, errs, refused, missed int64
		if useOnline {
			reqs, errs, refused = j.Online.Counts()
			missed = j.Online.QQMissed()
		}
		l, err := j.Lookup(ctx, it.id, useOnline, fetch)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return false, err
			}
			st.addFailed(err)
			if !j.tries.fail(it.name) {
				return true, err // the sidecar could not be read: retry after the backoff
			}
			l, err = j.Lookup(ctx, it.id, useOnline, nil) // give up on the sidecar
			if err != nil {
				return false, err
			}
		}
		if useOnline {
			r, e, f := j.Online.Counts()
			if f > refused {
				if j.refusedRun++; j.refusedRun >= 3 {
					j.refusedRun = 0
					return true, errors.New("网易云或 QQ 音乐连续访问失败（可能被限流），稍后再试：" + j.Online.LastRefusal())
				}
				continue
			}
			j.refusedRun = 0
			if r -= reqs; r > 0 && 2*(e-errs) > r {
				// most requests failed: the network, not "no lyrics"
				return true, errors.New("歌词网站连不上")
			}
			if l.Grade == 0 && j.Online.QQMissed() > missed {
				l.Note = qqLater
			}
		} else if l.Grade == 0 && l.Note == "" {
			l.Note = "未启用在线歌词"
		}
		j.tries.ok(it.name)
		if err := j.Save(ctx, it.id, l); err != nil {
			return false, err
		}
		if l.Grade > 0 {
			st.addDone()
		}
	}
	return len(items) > 0, nil
}

// Lyrics is what Lookup found: Source is file, tag, a provider, or none
// (Note then says why).
type Lyrics struct {
	Source, LRC, Note string
	Grade             int
}

// Lookup finds the lyrics of one track: its sidecar .lrc (read by fetch, nil
// to skip it), its tag, then online when allowed. Every candidate is cleaned
// and graded by lyrics.Check; synced beats plain text, files beat online.
func (j *LyricsJob) Lookup(ctx context.Context, id int64, online bool, fetch func(context.Context, string) ([]byte, error)) (Lyrics, error) {
	var name, parent, embedded, title, artist, album, region string
	var cueIdx sql.NullInt64
	var dur int64
	if err := j.S.DB.QueryRowContext(ctx, `SELECT f.name, COALESCE(f.parent_cid,''), COALESCE(f.lyrics,''), t.title, t.artist,
		COALESCE(al.title,''), t.cue_index, t.duration_ms, COALESCE(ar.region,'')
		FROM tracks t JOIN files f ON f.fid=t.fid LEFT JOIN albums al ON al.id=t.album_id LEFT JOIN artists ar ON ar.id=t.artist_id WHERE t.id=?`, id).
		Scan(&name, &parent, &embedded, &title, &artist, &album, &cueIdx, &dur, &region); err != nil {
		return Lyrics{}, err
	}
	secs := float64(dur) / 1000
	best := Lyrics{Source: "none"}
	try := func(text, src string) {
		clean, g, why := lyrics.Check(text, secs)
		if g > lyrics.Rejected {
			if ok, w := lyrics.Fits(clean, title, artist, region); !ok {
				g, why = lyrics.Rejected, w
			} else if j.cantoTwin(ctx, id, title, album, clean) {
				g, why = lyrics.Rejected, "和粤语原版的歌词一样"
			}
		}
		if g > best.Grade {
			best = Lyrics{Source: src, LRC: clean, Grade: g}
		} else if best.Grade == 0 {
			best.Note = src + "：" + why
		}
	}
	if !cueIdx.Valid {
		// a CUE track shares its file with the whole disc: no sidecar or tag of its own
		stem := strings.TrimSuffix(name, path.Ext(name))
		var lpath string
		if fetch != nil && j.S.DB.QueryRowContext(ctx, `SELECT path FROM files WHERE parent_cid=? AND ext='lrc' AND present=1 AND lower(name)=lower(?)`,
			parent, stem+".lrc").Scan(&lpath) == nil {
			raw, err := fetch(ctx, lpath)
			if err != nil {
				return Lyrics{}, err
			}
			if text, _ := cue.Decode(raw); text != "" {
				try(text, "file")
			}
		}
		if best.Grade < lyrics.Synced && strings.TrimSpace(embedded) != "" {
			try(embedded, "tag")
		}
	}
	if online && j.Online != nil {
		cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		if best.Grade < lyrics.Synced {
			if lrc, src := j.Online.Find(cctx, title, artist, album, region, secs); lrc != "" {
				try(lrc, src)
			} else if best.Grade == 0 && best.Note == "" {
				best.Note = "网上没找到"
			}
		} else {
			best.LRC = j.Online.MarkCantonese(cctx, title, artist, album, best.LRC)
		}
		cancel()
	}
	if best.Grade > 0 {
		best.Note = ""
	}
	return best, nil
}

// Save stores a lookup result for everyone.
func (j *LyricsJob) Save(ctx context.Context, id int64, l Lyrics) error {
	return j.save(ctx, id, l, false)
}

func (j *LyricsJob) SaveFromAdmin(ctx context.Context, id int64, l Lyrics) error {
	return j.save(ctx, id, l, true)
}

func (j *LyricsJob) save(ctx context.Context, id int64, l Lyrics, replaceRemoved bool) error {
	_, err := j.S.DB.ExecContext(ctx, `INSERT INTO lyrics_cache(track_id, source, lrc, fetched_at, grade, note, ver) VALUES(?,?,?,?,?,?,?)
		ON CONFLICT(track_id) DO UPDATE SET source=excluded.source, lrc=excluded.lrc, fetched_at=excluded.fetched_at,
		grade=excluded.grade, note=excluded.note, ver=excluded.ver, yue_checked=0 WHERE ? OR lyrics_cache.note<>?`,
		id, l.Source, l.LRC, store.Now(), l.Grade, l.Note, LyricsVer, replaceRemoved, NoteRemoved)
	return err
}

// Notes of "none" rows the admin console tells apart.
const (
	NoteQQLater = qqLater
	NoteRemoved = "管理员去掉了这份歌词"
)

// Remove drops a track's lyrics for good: the row says none and is dated so
// far ahead that neither the job nor a listener looks it up again. Looking it
// up from the admin console (Lookup + Save) brings it back.
func (j *LyricsJob) Remove(ctx context.Context, id int64) error {
	_, err := j.S.DB.ExecContext(ctx, `INSERT INTO lyrics_cache(track_id, source, lrc, fetched_at, grade, note, ver) VALUES(?,'none','','9999-12-31T00:00:00Z',0,?,?)
		ON CONFLICT(track_id) DO UPDATE SET source='none', lrc='', fetched_at=excluded.fetched_at, grade=0, note=excluded.note, ver=excluded.ver, yue_checked=0`,
		id, NoteRemoved, LyricsVer)
	return err
}
