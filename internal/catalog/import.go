// Package catalog imports an external catalog SQLite database into the
// server's library tables and derives playable tracks (whole files or CUE segments).
package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"smplayer/internal/cue"
	"smplayer/internal/pinyinx"
	"smplayer/internal/store"
	"smplayer/internal/t2s"
)

type Stats struct {
	Artists, Albums, Files, Tracks int
	Took                           time.Duration
}

// Import reads catalogPath (external catalog SQLite database, opened read-only) and
// upserts it. IDs of artists (by name), albums (by folder cid), files (by
// fid) and tracks (by key) are stable across re-imports, so user favorites
// and playlists survive.
func Import(ctx context.Context, s *store.Store, catalogPath string, log *slog.Logger) (Stats, error) {
	start := time.Now()
	var st Stats
	src, err := sql.Open("sqlite", "file:"+catalogPath+"?mode=ro&_pragma=query_only(1)")
	if err != nil {
		return st, err
	}
	defer src.Close()

	type artist struct {
		name, cid string
	}
	artists := map[int64]artist{}
	rows, err := src.QueryContext(ctx, `SELECT id, name, COALESCE(folder_cid,'') FROM artists`)
	if err != nil {
		return st, fmt.Errorf("read catalog artists: %w", err)
	}
	for rows.Next() {
		var id int64
		var a artist
		if err := rows.Scan(&id, &a.name, &a.cid); err != nil {
			rows.Close()
			return st, err
		}
		artists[id] = a
	}
	rows.Close()

	type album struct {
		artistID                                     sql.NullInt64
		title, edition, format, cid, path, cover, kd string
		year                                         sql.NullInt64
		bytes                                        int64
	}
	albums := map[int64]album{}
	rows, err = src.QueryContext(ctx, `SELECT id, artist_id, title, year, COALESCE(edition,''), COALESCE(format,''),
		folder_cid, COALESCE(path,''), COALESCE(cover_fid,''), COALESCE(kind,'album'), COALESCE(total_bytes,0)
		FROM albums WHERE folder_cid IS NOT NULL`)
	if err != nil {
		return st, fmt.Errorf("read catalog albums: %w", err)
	}
	for rows.Next() {
		var id int64
		var a album
		if err := rows.Scan(&id, &a.artistID, &a.title, &a.year, &a.edition, &a.format, &a.cid, &a.path, &a.cover, &a.kd, &a.bytes); err != nil {
			rows.Close()
			return st, err
		}
		albums[id] = a
	}
	rows.Close()

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return st, err
	}
	defer tx.Rollback()
	now := store.Now()
	for _, t := range []string{"artists", "albums", "files"} {
		if _, err := tx.ExecContext(ctx, "UPDATE "+t+" SET present=0"); err != nil {
			return st, err
		}
	}

	artistID := map[int64]int64{} // catalog id -> our id
	upArtist, err := tx.PrepareContext(ctx, `INSERT INTO artists(name, sort, initial, folder_cid, present) VALUES(?,?,?,?,1)
		ON CONFLICT(name) DO UPDATE SET sort=excluded.sort, initial=excluded.initial, folder_cid=excluded.folder_cid, present=1
		RETURNING id`)
	if err != nil {
		return st, err
	}
	for cid, a := range artists {
		var id int64
		if err := upArtist.QueryRowContext(ctx, a.name, pinyinx.Sort(a.name), pinyinx.Initial(a.name), nullStr(a.cid)).Scan(&id); err != nil {
			return st, fmt.Errorf("artist %q: %w", a.name, err)
		}
		artistID[cid] = id
		st.Artists++
	}
	upArtist.Close()

	albumID := map[int64]int64{}
	upAlbum, err := tx.PrepareContext(ctx, `INSERT INTO albums(folder_cid, artist_id, title, year, edition, format, kind, path, cover_fid, total_bytes, added_at, present)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,1)
		ON CONFLICT(folder_cid) DO UPDATE SET artist_id=excluded.artist_id, title=excluded.title, year=excluded.year,
		  edition=excluded.edition, format=excluded.format, kind=excluded.kind, path=excluded.path,
		  cover_fid=excluded.cover_fid, total_bytes=excluded.total_bytes, present=1
		RETURNING id`)
	if err != nil {
		return st, err
	}
	for cid, a := range albums {
		var aid any
		// DJ mixes sit under a "DJ串烧" folder: like compilations they have
		// no album artist, so the folder never shows up as an artist
		if a.artistID.Valid && a.kd != "dj" {
			if v, ok := artistID[a.artistID.Int64]; ok {
				aid = v
			}
		}
		var year any
		if a.year.Valid && a.year.Int64 > 0 {
			year = a.year.Int64
		}
		var id int64
		if err := upAlbum.QueryRowContext(ctx, a.cid, aid, a.title, year, a.edition, a.format, a.kd, a.path, nullStr(a.cover), a.bytes, now).Scan(&id); err != nil {
			return st, fmt.Errorf("album %q: %w", a.title, err)
		}
		albumID[cid] = id
		st.Albums++
	}
	upAlbum.Close()

	upFile, err := tx.PrepareContext(ctx, `INSERT INTO files(fid, path, name, ext, size, kind, role, parent_cid, artist_id, album_id, sha1,
		  cat_title, cat_artists, cat_disc, confidence, tag_title, tag_artist, tag_album, present)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,1)
		ON CONFLICT(fid) DO UPDATE SET path=excluded.path, name=excluded.name, ext=excluded.ext, size=excluded.size,
		  kind=excluded.kind, role=excluded.role, parent_cid=excluded.parent_cid, artist_id=excluded.artist_id,
		  album_id=excluded.album_id, sha1=excluded.sha1, cat_title=excluded.cat_title, cat_artists=excluded.cat_artists,
		  cat_disc=excluded.cat_disc, confidence=excluded.confidence,
		  tag_title=COALESCE(files.tag_title, excluded.tag_title), tag_artist=COALESCE(files.tag_artist, excluded.tag_artist),
		  tag_album=COALESCE(files.tag_album, excluded.tag_album), present=1`)
	if err != nil {
		return st, err
	}
	frows, err := src.QueryContext(ctx, `SELECT fid, path, COALESCE(name,''), lower(COALESCE(ext,'')), COALESCE(size,0), kind,
		COALESCE(role,''), COALESCE(parent_cid,''), artist_id, album_id, sha1, title, all_artists, disc, confidence,
		tag_title, tag_artist, tag_album
		FROM files
		WHERE kind IN ('audio','video','image','sidecar') AND path NOT LIKE '\_待回收/%' ESCAPE '\'`)
	if err != nil {
		return st, fmt.Errorf("read catalog files: %w", err)
	}
	for frows.Next() {
		var fid, path, name, ext, kind, role, parent string
		var size int64
		var art, alb sql.NullInt64
		var sha1, title, allArtists, disc, conf, tt, ta, tal sql.NullString
		if err := frows.Scan(&fid, &path, &name, &ext, &size, &kind, &role, &parent, &art, &alb, &sha1, &title, &allArtists, &disc, &conf, &tt, &ta, &tal); err != nil {
			frows.Close()
			return st, err
		}
		if kind == "sidecar" && ext != "cue" && ext != "lrc" {
			continue
		}
		var a, b any
		if art.Valid && !(alb.Valid && albums[alb.Int64].kd == "dj") {
			if v, ok := artistID[art.Int64]; ok {
				a = v
			}
		}
		if alb.Valid {
			if v, ok := albumID[alb.Int64]; ok {
				b = v
			}
		}
		if _, err := upFile.ExecContext(ctx, fid, path, name, ext, size, kind, role, nullStr(parent), a, b, ns(sha1),
			ns(title), ns(allArtists), ns(disc), ns(conf), ns(tt), ns(ta), ns(tal)); err != nil {
			frows.Close()
			return st, fmt.Errorf("file %s: %w", path, err)
		}
		st.Files++
	}
	frows.Close()
	upFile.Close()
	if err := frows.Err(); err != nil {
		return st, err
	}

	n, err := RebuildTracks(ctx, tx)
	if err != nil {
		return st, err
	}
	st.Tracks = n
	if err := Refresh(ctx, tx); err != nil {
		return st, err
	}
	var gen string
	src.QueryRowContext(ctx, `SELECT v FROM meta WHERE k='generated_at'`).Scan(&gen)
	tx.ExecContext(ctx, `INSERT INTO meta(k,v) VALUES('catalog_generated_at',?),('imported_at',?)
		ON CONFLICT(k) DO UPDATE SET v=excluded.v`, gen, now)
	if err := tx.Commit(); err != nil {
		return st, err
	}
	st.Took = time.Since(start)
	if log != nil {
		log.Info("catalog imported", "artists", st.Artists, "albums", st.Albums, "files", st.Files, "tracks", st.Tracks, "took", st.Took)
	}
	return st, nil
}

// Stored is the per-audio-file CUE data kept in cues.sheet.
type Stored struct {
	Album     string      `json:"album,omitempty"`
	Performer string      `json:"performer,omitempty"`
	Tracks    []cue.Track `json:"tracks"`
}

type fileRow struct {
	fid, name, ext, role, catTitle, catArtists, catDisc string
	tagTitle, tagArtist                                 string
	artistID, albumID                                   sql.NullInt64
	duration                                            int64
	tagTrack, tagDisc                                   int
	artistName, albumKind, region                       string
}

// simplified shows a title in simplified Chinese, except Japanese and
// Korean ones (kana, hangul, or a Japanese / Korean artist).
func simplified(title, region string, more ...string) string {
	if region == "日本" || region == "韩国" || t2s.Foreign(title) {
		return title
	}
	for _, m := range more {
		if t2s.Foreign(m) {
			return title
		}
	}
	return t2s.Convert(title)
}

// RebuildTracks regenerates tracks from present audio files plus parsed CUE
// sheets. Track rows are upserted by key so their ids never change.
func RebuildTracks(ctx context.Context, tx *sql.Tx) (int, error) {
	return rebuildTracks(ctx, tx, false)
}

// RebuildLocalTracks is RebuildTracks for the local directory library mode:
// when a local file has no external catalog title (cat_title == "") and has an
// embedded tag_title, tag_title is preserved verbatim instead of falling back
// to filename heuristics. CD2 mode keeps RebuildTracks unchanged.
func RebuildLocalTracks(ctx context.Context, tx *sql.Tx) (int, error) {
	return rebuildTracks(ctx, tx, true)
}

func rebuildTracks(ctx context.Context, tx *sql.Tx, preserveLocalTagTitle bool) (int, error) {
	now := store.Now()
	if _, err := tx.ExecContext(ctx, "UPDATE tracks SET present=0"); err != nil {
		return 0, err
	}
	cues := map[string]Stored{}
	// only sheets whose .cue file is still there: a deleted or replaced sheet stops splitting the audio
	crows, err := tx.QueryContext(ctx, `SELECT c.audio_fid, c.sheet FROM cues c JOIN files cf ON cf.fid=c.cue_fid AND cf.present=1
		WHERE c.state=1 AND c.sheet IS NOT NULL`)
	if err != nil {
		return 0, err
	}
	for crows.Next() {
		var fid, sheet string
		if err := crows.Scan(&fid, &sheet); err != nil {
			crows.Close()
			return 0, err
		}
		var sd Stored
		if json.Unmarshal([]byte(sheet), &sd) == nil && len(sd.Tracks) > 0 {
			if prev, ok := cues[fid]; !ok || len(sd.Tracks) > len(prev.Tracks) {
				cues[fid] = sd
			}
		}
	}
	crows.Close()

	rows, err := tx.QueryContext(ctx, `SELECT f.fid, f.name, f.ext, f.role, COALESCE(f.cat_title,''), COALESCE(f.cat_artists,''),
		COALESCE(f.cat_disc,''), COALESCE(f.tag_title,''), COALESCE(f.tag_artist,''), f.artist_id, f.album_id,
		COALESCE(f.duration_ms,0), COALESCE(f.tag_track,0), COALESCE(f.tag_disc,0),
		COALESCE(ar.name,''), COALESCE(al.kind,''), COALESCE(ar.region,'')
		FROM files f LEFT JOIN artists ar ON ar.id=f.artist_id LEFT JOIN albums al ON al.id=f.album_id
		WHERE f.present=1 AND f.kind='audio' ORDER BY f.album_id, f.name`)
	if err != nil {
		return 0, err
	}
	var files []fileRow
	discLabels := map[int64][]string{}
	for rows.Next() {
		var r fileRow
		if err := rows.Scan(&r.fid, &r.name, &r.ext, &r.role, &r.catTitle, &r.catArtists, &r.catDisc, &r.tagTitle, &r.tagArtist,
			&r.artistID, &r.albumID, &r.duration, &r.tagTrack, &r.tagDisc, &r.artistName, &r.albumKind, &r.region); err != nil {
			rows.Close()
			return 0, err
		}
		files = append(files, r)
		if r.albumID.Valid {
			discLabels[r.albumID.Int64] = append(discLabels[r.albumID.Int64], r.catDisc)
		}
	}
	rows.Close()
	discs := map[int64]map[string]int{}
	for id, labels := range discLabels {
		discs[id] = discNumbers(labels)
	}

	up, err := tx.PrepareContext(ctx, `INSERT INTO tracks(key, fid, cue_index, start_ms, end_ms, title, artist, artists,
		  artist_id, album_id, disc, track_no, duration_ms, role, present, added_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,1,?)
		ON CONFLICT(key) DO UPDATE SET
		  gain_state=CASE WHEN tracks.fid=excluded.fid AND tracks.start_ms=excluded.start_ms AND tracks.end_ms=excluded.end_ms THEN tracks.gain_state ELSE 0 END,
		  gain_db=CASE WHEN tracks.fid=excluded.fid AND tracks.start_ms=excluded.start_ms AND tracks.end_ms=excluded.end_ms THEN tracks.gain_db END,
		  peak=CASE WHEN tracks.fid=excluded.fid AND tracks.start_ms=excluded.start_ms AND tracks.end_ms=excluded.end_ms THEN tracks.peak END,
		  fid=excluded.fid, cue_index=excluded.cue_index, start_ms=excluded.start_ms,
		  end_ms=excluded.end_ms, title=excluded.title, artist=excluded.artist, artists=excluded.artists,
		  artist_id=excluded.artist_id, album_id=excluded.album_id, disc=excluded.disc, track_no=excluded.track_no,
		  duration_ms=excluded.duration_ms, role=excluded.role, present=1`)
	if err != nil {
		return 0, err
	}
	defer up.Close()
	n := 0
	for _, r := range files {
		names := parseArtists(r.catArtists)
		if junkTag(r.tagArtist) {
			r.tagArtist = ""
		}
		if junkTag(r.tagTitle) {
			r.tagTitle = ""
		}
		if r.tagArtist != "" && len(names) == 0 {
			names = []string{r.tagArtist}
		}
		if len(names) == 0 && r.artistName != "" {
			names = []string{r.artistName}
		}
		disc := 0
		if r.albumID.Valid {
			disc = discs[r.albumID.Int64][r.catDisc]
		}
		if r.tagDisc > 0 && disc == 0 {
			disc = r.tagDisc
		}
		var albumID any
		if r.albumID.Valid {
			albumID = r.albumID.Int64
		}
		var artistID any
		if r.artistID.Valid {
			artistID = r.artistID.Int64
		}
		if sd, ok := cues[r.fid]; ok {
			for i, t := range sd.Tracks {
				end := int64(0)
				if i+1 < len(sd.Tracks) {
					end = sd.Tracks[i+1].StartMs
				}
				dur := int64(0)
				if end > 0 {
					dur = end - t.StartMs
				} else if r.duration > t.StartMs {
					dur = r.duration - t.StartMs
				}
				title := strings.TrimSpace(t.Title)
				if title == "" {
					title = fmt.Sprintf("Track %02d", t.Number)
				}
				perf := strings.TrimSpace(t.Performer)
				if perf == "" {
					perf = strings.TrimSpace(sd.Performer)
				}
				tn := names
				if perf != "" && (len(names) == 0 || r.albumKind == "compilation") {
					tn = []string{perf}
				}
				aj, _ := json.Marshal(nonNil(tn))
				if _, err := up.ExecContext(ctx, fmt.Sprintf("c:%s#%d", r.fid, i+1), r.fid, i+1, t.StartMs, end,
					simplified(title, r.region, perf, r.artistName), strings.Join(tn, " / "), string(aj), artistID, albumID, disc, t.Number, dur, r.role, now); err != nil {
					return n, err
				}
				n++
			}
			continue
		}
		var title string
		var no int
		if preserveLocalTagTitle && r.catTitle == "" && r.tagTitle != "" {
			title = strings.TrimSpace(r.tagTitle)
			no, _ = splitTrackNo(stem(r.name))
		} else {
			title, no = cleanTitle(r.catTitle, r.name, firstOr(names, r.artistName))
			if r.tagTitle != "" && (((r.role == "album_track" || r.role == "compilation_track") && looksLikeImage(title)) || genericTitle(title)) {
				title = r.tagTitle
			}
		}
		if r.tagTrack > 0 {
			no = r.tagTrack
		}
		aj, _ := json.Marshal(nonNil(names))
		if _, err := up.ExecContext(ctx, "f:"+r.fid, r.fid, nil, 0, 0, simplified(title, r.region, r.artistName), strings.Join(names, " / "), string(aj),
			artistID, albumID, disc, no, r.duration, r.role, now); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

var (
	reGenericTitle = regexp.MustCompile(`(?i)^\s*(?:cd\s*)?(?:track|音轨|轨道|title|未知|unknown|未命名)[\s_\-.]*\d*\s*$|^\s*\(?\d+\)?\s*$`)
	reJunkTag      = regexp.MustCompile(`(?i)www\.|\.com|\.net|淘宝|微信|收藏|原抓|\x{FFFD}`)
)

// genericTitle spots placeholder names such as "Track11", "音轨01" or "未知".
func genericTitle(t string) bool { return reGenericTitle.MatchString(t) }

// junkTag spots tag values that are site names or broken encodings.
func junkTag(t string) bool { return t != "" && reJunkTag.MatchString(t) }

// looksLikeImage spots whole-disc image names ("歌手.-.[专辑](1995)[WAV]").
func looksLikeImage(t string) bool {
	return strings.Contains(t, ".-.[") || strings.Contains(t, "[WAV]") || strings.Contains(t, "[FLAC]") || strings.Contains(t, "[APE]")
}

// BrokenCueSQL hides CUE tracks that cannot play: zero length, or starting
// past the end of their audio file (a sheet that lists another disc too).
const BrokenCueSQL = `UPDATE tracks SET present=0 WHERE cue_index IS NOT NULL AND present=1
	AND ((end_ms>0 AND end_ms<=start_ms)
	  OR EXISTS(SELECT 1 FROM files f WHERE f.fid=tracks.fid AND f.duration_ms>0 AND f.duration_ms<=tracks.start_ms))`

// Refresh hides duplicate singles and broken CUE tracks, then recomputes
// aggregates, regions and the search index.
func Refresh(ctx context.Context, tx *sql.Tx) error {
	if _, err := dedupeSingles(ctx, tx); err != nil {
		return fmt.Errorf("dedupe: %w", err)
	}
	if _, err := tx.ExecContext(ctx, BrokenCueSQL); err != nil {
		return fmt.Errorf("broken cue: %w", err)
	}
	stmts := []string{
		`UPDATE albums SET
		   n_tracks = (SELECT count(*) FROM tracks t WHERE t.album_id=albums.id AND t.present=1),
		   duration_ms = COALESCE((SELECT sum(duration_ms) FROM tracks t WHERE t.album_id=albums.id AND t.present=1),0),
		   lossless = EXISTS(SELECT 1 FROM files f WHERE f.album_id=albums.id AND f.present=1 AND f.kind='audio'
		                     AND f.ext IN ('flac','wav','ape','dsf','dff','wv','aiff')),
		   hires = (format LIKE '%DSD%' OR format LIKE '%DSF%' OR edition LIKE '%24bit%' OR edition LIKE '%24BIT%' OR edition LIKE '%Hi-Res%'
		            OR edition LIKE '%SACD%' OR edition LIKE '%DSD%'
		            OR EXISTS(SELECT 1 FROM files f WHERE f.album_id=albums.id AND f.present=1 AND f.kind='audio'
		                      AND (COALESCE(f.bits,0) > 16 OR COALESCE(f.sample_rate,0) > 48000 OR f.ext IN ('dsf','dff'))))`,
		`UPDATE albums SET present=0 WHERE present=1 AND n_tracks=0
		   AND NOT EXISTS(SELECT 1 FROM files f WHERE f.album_id=albums.id AND f.present=1 AND f.kind='video')`,
		`UPDATE artists SET
		   n_albums = (SELECT count(*) FROM albums a WHERE a.artist_id=artists.id AND a.present=1),
		   n_tracks = (SELECT count(*) FROM tracks t WHERE t.artist_id=artists.id AND t.present=1),
		   n_videos = (SELECT count(*) FROM files f WHERE f.artist_id=artists.id AND f.present=1 AND f.kind='video'),
		   cover_album_id = (SELECT a.id FROM albums a WHERE a.artist_id=artists.id AND a.present=1 AND (a.cover_fid IS NOT NULL OR a.cover_state=1)
		                     ORDER BY COALESCE(a.year,0) DESC, a.id DESC LIMIT 1)`,
		// an artist without songs (even one with MVs) is not listed
		`UPDATE artists SET present=0 WHERE n_tracks=0`,
	}
	for _, q := range stmts {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("refresh: %w", err)
		}
	}
	if err := fillRegions(ctx, tx); err != nil {
		return err
	}
	return rebuildSearch(ctx, tx)
}

// fillRegions guesses regions for artists that have none. Latin-named
// artists (S.H.E, Beyond) are judged by their track titles instead.
func fillRegions(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT a.id, a.name,
		COALESCE((SELECT group_concat(title, ' ') FROM (SELECT title FROM tracks t WHERE t.artist_id=a.id AND t.present=1 LIMIT 30)),'')
		FROM artists a WHERE a.region=''`)
	if err != nil {
		return err
	}
	type rg struct {
		id     int64
		region string
	}
	var out []rg
	for rows.Next() {
		var id int64
		var name, titles string
		if err := rows.Scan(&id, &name, &titles); err != nil {
			rows.Close()
			return err
		}
		r := pinyinx.Region(name)
		if r == "欧美" || r == "其他" {
			if t := pinyinx.Region(titles); t == "华语" || t == "韩国" || t == "日本" {
				r = t
			}
		}
		out = append(out, rg{id, r})
	}
	rows.Close()
	for _, r := range out {
		if _, err := tx.ExecContext(ctx, `UPDATE artists SET region=? WHERE id=?`, r.region, r.id); err != nil {
			return err
		}
	}
	return nil
}

func rebuildSearch(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM search`); err != nil {
		return err
	}
	ins, err := tx.PrepareContext(ctx, `INSERT INTO search(kind, ref, name, sub, py) VALUES(?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer ins.Close()
	type row struct {
		id              int64
		name, sub, pyOf string
	}
	// artists: other names (席琳·迪翁 for Céline Dion) and accent-free forms;
	// their albums and songs match the same names
	names := map[int64]string{}
	rows, err := tx.QueryContext(ctx, `SELECT id, name, aliases FROM artists WHERE present=1`)
	if err != nil {
		return err
	}
	var rs []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.name, &r.sub); err != nil {
			rows.Close()
			return err
		}
		rs = append(rs, r)
	}
	rows.Close()
	for _, r := range rs {
		al := splitAliases(r.sub)
		names[r.id] = pinyinx.Names(r.name, al)
		if _, err := ins.ExecContext(ctx, "artist", r.id, r.name, names[r.id], ArtistPinyin(r.name, al)); err != nil {
			return err
		}
	}
	withNames := func(kind, q string) error {
		rows, err := tx.QueryContext(ctx, q)
		if err != nil {
			return err
		}
		var rs []row
		var aids []int64
		for rows.Next() {
			var r row
			var aid sql.NullInt64
			if err := rows.Scan(&r.id, &r.name, &r.sub, &r.pyOf, &aid); err != nil {
				rows.Close()
				return err
			}
			rs = append(rs, r)
			aids = append(aids, aid.Int64)
		}
		rows.Close()
		for i, r := range rs {
			sub := r.sub
			if n := names[aids[i]]; n != "" {
				sub += " " + n
			}
			if _, err := ins.ExecContext(ctx, kind, r.id, r.name, sub, pinyinx.Search(r.pyOf)); err != nil {
				return err
			}
		}
		return nil
	}
	if err := withNames("album", `SELECT a.id, a.title, COALESCE(ar.name,'群星'), a.title, a.artist_id FROM albums a
		LEFT JOIN artists ar ON ar.id=a.artist_id WHERE a.present=1`); err != nil {
		return err
	}
	return withNames("track", `SELECT t.id, t.title, t.artist || ' ' || COALESCE(al.title,''), t.title || ' ' || t.artist, t.artist_id FROM tracks t
		LEFT JOIN albums al ON al.id=t.album_id WHERE t.present=1`)
}

func splitAliases(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// UpdateArtistSearch rewrites one artist's search row from its names.
func UpdateArtistSearch(ctx context.Context, tx *sql.Tx, id int64, name string, aliases []string) error {
	_, err := tx.ExecContext(ctx, `UPDATE search SET sub=?, py=? WHERE kind='artist' AND ref=?`,
		pinyinx.Names(name, aliases), ArtistPinyin(name, aliases), id)
	return err
}

// ArtistPinyin is the pinyin search text of an artist name and its aliases.
func ArtistPinyin(name string, aliases []string) string {
	py := pinyinx.Search(name)
	for _, a := range aliases {
		if p := pinyinx.Search(a); p != "" {
			py += " " + p
		}
	}
	return strings.TrimSpace(py)
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func ns(v sql.NullString) any {
	if v.Valid && v.String != "" {
		return v.String
	}
	return nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func firstOr(s []string, d string) string {
	if len(s) > 0 {
		return s[0]
	}
	return d
}
