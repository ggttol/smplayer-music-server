package jobs

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"path"
	"strings"
	"sync"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"

	"smplayer/internal/catalog"
	"smplayer/internal/cue"
	"smplayer/internal/storage"
	"smplayer/internal/store"
)

// CueJob reads every CUE sheet (paced for remote storage), matches its FILE
// entries to audio files in the same folder and splits those into virtual tracks.
type CueJob struct {
	S   *store.Store
	Src storage.Source
	// Batch is how many sheets to parse before rebuilding tracks.
	Batch int
	// OnRebuilt is called after tracks change (e.g. to refresh caches).
	OnRebuilt func()
	tries     retries
	recheck   sync.Once
}

func (j *CueJob) Name() string  { return "cue" }
func (j *CueJob) Title() string { return "CUE 分轨" }

const cuePendingQ = `FROM files f WHERE f.present=1 AND f.ext='cue'
	AND NOT EXISTS(SELECT 1 FROM cues c WHERE c.cue_fid=f.fid)`

// cueRecheck is the version of the sheet rules: raising it reads again, once,
// the sheets an older version got wrong.
const cueRecheck = "4"

// redo drops what an older version stored wrongly, so those sheets are read
// again: sheets decoded in the wrong legacy encoding (cue.Decode took GBK
// with Cyrillic for Big5: garbled titles), and failures that were passing
// (a locked database, the network) but were recorded as final.
func (j *CueJob) redo(ctx context.Context) error {
	if j.S.Meta(ctx, "cue_recheck") == cueRecheck {
		return nil
	}
	rows, err := j.S.DB.QueryContext(ctx, `SELECT cue_fid, audio_fid, COALESCE(sheet,'') FROM cues WHERE state=1`)
	if err != nil {
		return err
	}
	type bad struct{ cue, audio string }
	var drop []bad
	for rows.Next() {
		var b bad
		var sheet string
		rows.Scan(&b.cue, &b.audio, &sheet)
		if misread(sheet) {
			drop = append(drop, b)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, b := range drop {
		// lyrics were looked up under the garbled titles: look again
		if _, err := j.S.DB.ExecContext(ctx, `DELETE FROM lyrics_cache WHERE grade=0 AND track_id IN (SELECT id FROM tracks WHERE fid=?)`, b.audio); err != nil {
			return err
		}
		if _, err := j.S.DB.ExecContext(ctx, `DELETE FROM cues WHERE cue_fid=?`, b.cue); err != nil {
			return err
		}
	}
	res, err := j.S.DB.ExecContext(ctx, `DELETE FROM cues WHERE state=2 AND error NOT IN (?, ?)`, noAudio, "cue: no audio tracks")
	if err != nil {
		return err
	}
	again, _ := res.RowsAffected()
	slog.Info("cue recheck", "misread", len(drop), "failed_again", again)
	return j.S.SetMeta(ctx, "cue_recheck", cueRecheck)
}

// misread: the stored sheet's text, put back into the bytes of a legacy
// encoding, is decoded as another one by today's cue.Decode.
func misread(sheet string) bool {
	var st catalog.Stored
	if json.Unmarshal([]byte(sheet), &st) != nil {
		return false
	}
	var sb strings.Builder
	sb.WriteString(st.Album + "\n" + st.Performer + "\n")
	for _, t := range st.Tracks {
		sb.WriteString(t.Title + "\n" + t.Performer + "\n")
	}
	text := sb.String()
	wide, kana, hangul := 0, false, false
	for _, r := range text {
		if r >= 0x80 {
			wide++
		}
		kana = kana || r >= 0x3040 && r <= 0x30FF
		hangul = hangul || r >= 0xAC00 && r <= 0xD7AF
	}
	if wide == 0 {
		return false
	}
	// Western text with accents, read as GBK ("M黱chner")
	if raw, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(text)); err == nil {
		if _, got := cue.Decode(raw); got == "windows-1252" {
			return true
		}
	}
	for name, enc := range map[string]encoding.Encoding{"big5": traditionalchinese.Big5, "shift_jis": japanese.ShiftJIS, "euc-kr": korean.EUCKR} {
		// any Chinese text also goes into the bytes of Shift JIS or EUC-KR:
		// only text with kana or hangul can have been read as those
		if name == "shift_jis" && !kana || name == "euc-kr" && !hangul {
			continue
		}
		// titles are stored simplified here and there, which the encoding may
		// lack (so may the kana Big5 gave for GBK bytes): those go in as blanks
		raw, err := encoding.ReplaceUnsupported(enc.NewEncoder()).Bytes([]byte(text))
		if err != nil || bytes.Count(raw, []byte{0x1A})*2 > wide {
			continue // not what the sheet was read as
		}
		raw = bytes.ReplaceAll(raw, []byte{0x1A}, []byte{' '})
		if name == "big5" && cue.LooksGB2312(raw) {
			return true
		}
		if _, got := cue.Decode(raw); got != name {
			return true
		}
	}
	return false
}

func (j *CueJob) Pending(ctx context.Context) int {
	j.recheck.Do(func() {
		if err := j.redo(ctx); err != nil {
			slog.Warn("cue recheck", "err", err)
		}
	})
	var n int
	j.S.DB.QueryRowContext(ctx, "SELECT count(*) "+cuePendingQ).Scan(&n)
	return n
}

func (j *CueJob) Step(ctx context.Context, st *Status) (bool, error) {
	batch := j.Batch
	if batch <= 0 {
		batch = 25
	}
	rows, err := j.S.DB.QueryContext(ctx, "SELECT f.fid, f.path, COALESCE(f.parent_cid,'') "+cuePendingQ+" ORDER BY f.album_id IS NULL, f.fid LIMIT ?", batch)
	if err != nil {
		return false, err
	}
	type item struct{ fid, path, parent string }
	var items []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.fid, &it.path, &it.parent); err != nil {
			rows.Close()
			return false, err
		}
		items = append(items, it)
	}
	rows.Close()
	if len(items) == 0 {
		return false, nil
	}
	changed := false
	for _, it := range items {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		st.setItem(it.path)
		n, err := j.one(ctx, it.fid, it.path, it.parent)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return false, err
			}
			st.addFailed(err)
			if !j.tries.fail(it.fid) {
				// maybe a passing failure: leave it pending and let the runner back off
				if changed {
					j.rebuild(ctx)
				}
				return false, err
			}
			j.S.DB.ExecContext(ctx, `INSERT OR REPLACE INTO cues(cue_fid, audio_fid, state, error, fetched_at) VALUES(?, '', 2, ?, ?)`,
				it.fid, err.Error(), store.Now())
			continue
		}
		j.tries.ok(it.fid)
		st.addDone()
		if n > 0 {
			changed = true
		}
	}
	if changed {
		if err := j.rebuild(ctx); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (j *CueJob) rebuild(ctx context.Context) error {
	tx, err := j.S.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if j.Src != nil && j.Src.Mode() == "local" {
		if _, err := catalog.RebuildLocalTracks(ctx, tx); err != nil {
			return err
		}
	} else {
		if _, err := catalog.RebuildTracks(ctx, tx); err != nil {
			return err
		}
	}
	if err := catalog.Refresh(ctx, tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if j.OnRebuilt != nil {
		j.OnRebuilt()
	}
	return nil
}

func (j *CueJob) one(ctx context.Context, fid, rel, parent string) (int, error) {
	raw, err := j.Src.Read(ctx, rel, 1<<20, true)
	if err != nil {
		return 0, err
	}
	sh, err := cue.Parse(raw)
	if err != nil {
		return 0, err
	}
	// audio files in the same folder
	rows, err := j.S.DB.QueryContext(ctx, `SELECT fid, name FROM files WHERE parent_cid=? AND kind='audio' AND present=1`, parent)
	if err != nil {
		return 0, err
	}
	type af struct{ fid, name string }
	var audios []af
	for rows.Next() {
		var a af
		rows.Scan(&a.fid, &a.name)
		audios = append(audios, a)
	}
	rows.Close()
	stemOf := func(s string) string { return strings.ToLower(strings.TrimSuffix(s, path.Ext(s))) }
	cueStem := stemOf(path.Base(rel))
	match := func(name string) string {
		base := path.Base(strings.ReplaceAll(name, `\`, "/"))
		for _, a := range audios {
			if strings.EqualFold(a.name, base) {
				return a.fid
			}
		}
		for _, a := range audios {
			if stemOf(a.name) == stemOf(base) {
				return a.fid
			}
		}
		if len(sh.Files) == 1 {
			for _, a := range audios {
				if stemOf(a.name) == cueStem {
					return a.fid
				}
			}
			if len(audios) == 1 {
				return audios[0].fid
			}
		}
		return ""
	}
	tx, err := j.S.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	matched := 0
	for _, f := range sh.Files {
		afid := match(f.Name)
		if afid == "" {
			continue
		}
		// a sheet with a single track per file is just a tag list: keep the file whole
		if len(f.Tracks) < 2 {
			continue
		}
		data, _ := json.Marshal(catalog.Stored{Album: sh.Title, Performer: sh.Performer, Tracks: f.Tracks})
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO cues(cue_fid, audio_fid, state, sheet, fetched_at) VALUES(?,?,1,?,?)`,
			fid, afid, string(data), store.Now()); err != nil {
			return 0, err
		}
		matched++
	}
	if matched == 0 {
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO cues(cue_fid, audio_fid, state, error, fetched_at) VALUES(?, '', 2, ?, ?)`,
			fid, noAudio, store.Now()); err != nil {
			return 0, err
		}
	}
	return matched, tx.Commit()
}

// noAudio: the sheet's audio is not in its folder (or is already single tracks).
const noAudio = "no matching multi-track audio file"

var _ = sql.ErrNoRows
