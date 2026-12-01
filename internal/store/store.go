// Package store owns the Music SQLite database: schema, migrations and
// small shared helpers. Library tables are rebuilt by catalog import while
// user tables (users, favorites, playlists, plays) are never touched by it.
package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct {
	DB *sql.DB
}

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	dsn := "file:" + path + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(120000)" +
		"&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(8)
	s := &Store{DB: db}
	if err := s.migrate(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.DB.Close() }

// migrations are append-only; index = schema version.
var migrations = []string{
	// 1: library + users
	`
CREATE TABLE meta (k TEXT PRIMARY KEY, v TEXT);

CREATE TABLE artists (
  id INTEGER PRIMARY KEY,
  name TEXT UNIQUE NOT NULL,
  sort TEXT NOT NULL DEFAULT '',
  initial TEXT NOT NULL DEFAULT '#',
  region TEXT NOT NULL DEFAULT '',
  folder_cid TEXT,
  n_albums INTEGER NOT NULL DEFAULT 0,
  n_tracks INTEGER NOT NULL DEFAULT 0,
  n_videos INTEGER NOT NULL DEFAULT 0,
  cover_album_id INTEGER,
  present INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX artists_initial ON artists(initial, sort);

CREATE TABLE albums (
  id INTEGER PRIMARY KEY,
  folder_cid TEXT UNIQUE NOT NULL,
  artist_id INTEGER,
  title TEXT NOT NULL,
  year INTEGER,
  edition TEXT NOT NULL DEFAULT '',
  format TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL DEFAULT 'album',
  path TEXT NOT NULL DEFAULT '',
  cover_fid TEXT,
  n_tracks INTEGER NOT NULL DEFAULT 0,
  duration_ms INTEGER NOT NULL DEFAULT 0,
  total_bytes INTEGER NOT NULL DEFAULT 0,
  lossless INTEGER NOT NULL DEFAULT 0,
  hires INTEGER NOT NULL DEFAULT 0,
  added_at TEXT NOT NULL,
  present INTEGER NOT NULL DEFAULT 1
);
CREATE INDEX albums_artist ON albums(artist_id);
CREATE INDEX albums_added ON albums(added_at);

CREATE TABLE files (
  fid TEXT PRIMARY KEY,
  path TEXT NOT NULL,
  name TEXT NOT NULL,
  ext TEXT NOT NULL DEFAULT '',
  size INTEGER NOT NULL DEFAULT 0,
  kind TEXT NOT NULL,
  role TEXT NOT NULL DEFAULT '',
  parent_cid TEXT,
  artist_id INTEGER,
  album_id INTEGER,
  sha1 TEXT,
  cat_title TEXT,
  cat_artists TEXT,
  cat_disc TEXT,
  confidence TEXT,
  present INTEGER NOT NULL DEFAULT 1,
  scan_state INTEGER NOT NULL DEFAULT 0, -- 0 pending, 1 ok, 2 failed
  scan_error TEXT,
  duration_ms INTEGER,
  sample_rate INTEGER,
  bits INTEGER,
  channels INTEGER,
  bitrate INTEGER,
  codec TEXT,
  tag_title TEXT,
  tag_artist TEXT,
  tag_album TEXT,
  tag_track INTEGER,
  tag_disc INTEGER,
  tag_year INTEGER,
  has_pic INTEGER NOT NULL DEFAULT 0,
  lyrics TEXT,
  scanned_at TEXT
);
CREATE INDEX files_parent ON files(parent_cid);
CREATE INDEX files_album ON files(album_id);
CREATE INDEX files_artist_kind ON files(artist_id, kind);
CREATE INDEX files_scan ON files(kind, scan_state);

-- Parsed CUE sheets: one row per (cue file, referenced audio file).
CREATE TABLE cues (
  cue_fid TEXT NOT NULL,
  audio_fid TEXT NOT NULL,
  state INTEGER NOT NULL DEFAULT 0, -- 0 pending, 1 ok, 2 failed/unmatched
  error TEXT,
  sheet TEXT, -- JSON
  fetched_at TEXT,
  PRIMARY KEY (cue_fid, audio_fid)
);
CREATE INDEX cues_audio ON cues(audio_fid);

-- Playable tracks: a whole file (key=fid) or a CUE segment (key=fid#n).
CREATE TABLE tracks (
  id INTEGER PRIMARY KEY,
  key TEXT UNIQUE NOT NULL,
  fid TEXT NOT NULL,
  cue_index INTEGER,
  start_ms INTEGER NOT NULL DEFAULT 0,
  end_ms INTEGER NOT NULL DEFAULT 0, -- 0 = end of file
  title TEXT NOT NULL,
  artist TEXT NOT NULL DEFAULT '',
  artists TEXT NOT NULL DEFAULT '[]',
  artist_id INTEGER,
  album_id INTEGER,
  disc INTEGER NOT NULL DEFAULT 0,
  track_no INTEGER NOT NULL DEFAULT 0,
  duration_ms INTEGER NOT NULL DEFAULT 0,
  role TEXT NOT NULL DEFAULT '',
  present INTEGER NOT NULL DEFAULT 1,
  added_at TEXT NOT NULL
);
CREATE INDEX tracks_album ON tracks(album_id, disc, track_no);
CREATE INDEX tracks_artist ON tracks(artist_id);
CREATE INDEX tracks_fid ON tracks(fid);
CREATE INDEX tracks_added ON tracks(added_at);

CREATE VIRTUAL TABLE search USING fts5(kind UNINDEXED, ref UNINDEXED, name, sub, py, tokenize='trigram');

CREATE TABLE users (
  id INTEGER PRIMARY KEY,
  username TEXT UNIQUE NOT NULL COLLATE NOCASE,
  display_name TEXT NOT NULL DEFAULT '',
  pass_hash TEXT NOT NULL,
  app_pass_enc TEXT,
  is_admin INTEGER NOT NULL DEFAULT 0,
  disabled INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  settings TEXT NOT NULL DEFAULT '{}'
);
CREATE TABLE sessions (
  token_hash TEXT PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at TEXT NOT NULL,
  expires_at TEXT NOT NULL,
  user_agent TEXT
);
CREATE TABLE invites (
  code TEXT PRIMARY KEY,
  created_by INTEGER REFERENCES users(id) ON DELETE SET NULL,
  used_by INTEGER REFERENCES users(id) ON DELETE SET NULL,
  created_at TEXT NOT NULL,
  expires_at TEXT NOT NULL,
  used_at TEXT
);
CREATE TABLE favorites (
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  kind TEXT NOT NULL, -- track | album | artist
  ref_id INTEGER NOT NULL,
  created_at TEXT NOT NULL,
  PRIMARY KEY (user_id, kind, ref_id)
);
CREATE INDEX favorites_recent ON favorites(user_id, kind, created_at);
CREATE TABLE playlists (
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  comment TEXT NOT NULL DEFAULT '',
  public INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TABLE playlist_tracks (
  playlist_id INTEGER NOT NULL REFERENCES playlists(id) ON DELETE CASCADE,
  pos INTEGER NOT NULL,
  track_id INTEGER NOT NULL,
  added_at TEXT NOT NULL,
  PRIMARY KEY (playlist_id, pos)
);
CREATE TABLE plays (
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  track_id INTEGER NOT NULL,
  played_at TEXT NOT NULL,
  ms_played INTEGER NOT NULL DEFAULT 0,
  client TEXT NOT NULL DEFAULT 'web'
);
CREATE INDEX plays_user_time ON plays(user_id, played_at);
CREATE INDEX plays_user_track ON plays(user_id, track_id);
CREATE TABLE player_state (
  user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  state TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TABLE lyrics_cache (
  track_id INTEGER PRIMARY KEY,
  source TEXT NOT NULL,
  lrc TEXT NOT NULL,
  fetched_at TEXT NOT NULL
);
`,
	// 2: artist photos from online providers
	`
ALTER TABLE artists ADD COLUMN image_state INTEGER NOT NULL DEFAULT 0; -- 0 pending, 1 found, 2 none
ALTER TABLE artists ADD COLUMN image_source TEXT;
ALTER TABLE artists ADD COLUMN image_at TEXT;
`,
	// 3: NetEase-style artist categories (region x 男/女/组合); class_src
	// records who set region/kind ('' = guessed from the name, 'netease',
	// 'qq', 'wikidata', 'manual') so guesses never overwrite real data
	`
ALTER TABLE artists ADD COLUMN kind TEXT NOT NULL DEFAULT '';
ALTER TABLE artists ADD COLUMN class_src TEXT NOT NULL DEFAULT '';
ALTER TABLE artists ADD COLUMN netease_id INTEGER;
CREATE INDEX artists_class ON artists(region, kind, initial);
`,
	// 4: album covers found online or embedded in the audio, for albums
	// without a picture file (0 pending, 1 found, 2 none)
	`
ALTER TABLE albums ADD COLUMN cover_state INTEGER NOT NULL DEFAULT 0;
`,
	// 5: MV thumbnails (0 pending, 1 done)
	`
ALTER TABLE files ADD COLUMN thumb_state INTEGER NOT NULL DEFAULT 0;
`,
	// 6: probe attempts, so failed scans are retried a few times
	`
ALTER TABLE files ADD COLUMN scan_tries INTEGER NOT NULL DEFAULT 0;
`,
	// 7: each artist's NetEase top songs (rank 1..50), used to pull hits out
	// of albums into the artist's song list; hits_at marks the fetch
	`
CREATE TABLE artist_hits (
  artist_id INTEGER NOT NULL,
  rank INTEGER NOT NULL,
  title TEXT NOT NULL,
  PRIMARY KEY (artist_id, rank)
);
ALTER TABLE artists ADD COLUMN hits_at TEXT;
`,
	// 8: the account password, sealed like the app password, so Subsonic
	// clients can sign in with it (token auth needs the plain text)
	`
ALTER TABLE users ADD COLUMN login_pass_enc TEXT;
`,
	// 9: Subsonic signs in with the account password only (plain p=, checked
	// against the hash): drop the app passwords and the sealed copies
	`
UPDATE users SET app_pass_enc=NULL, login_pass_enc=NULL;
`,
	// 10: what the apps had only on the device, now kept per account so the
	// web, phone and Mac share it: star ratings, internet radio stations,
	// podcast subscriptions, and small per-user blobs (smart playlists)
	`
CREATE TABLE ratings (
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  kind TEXT NOT NULL, -- track | album | artist
  ref_id INTEGER NOT NULL,
  rating INTEGER NOT NULL,
  updated_at TEXT NOT NULL,
  PRIMARY KEY (user_id, kind, ref_id)
);
CREATE TABLE radio_stations (
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  stream_url TEXT NOT NULL,
  home_url TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);
CREATE TABLE podcast_channels (
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  url TEXT NOT NULL,
  title TEXT NOT NULL DEFAULT '',
  description TEXT NOT NULL DEFAULT '',
  image_url TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'new', -- new | completed | error
  error TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  refreshed_at TEXT
);
CREATE UNIQUE INDEX podcast_channels_url ON podcast_channels(user_id, url);
CREATE TABLE podcast_episodes (
  id INTEGER PRIMARY KEY,
  channel_id INTEGER NOT NULL REFERENCES podcast_channels(id) ON DELETE CASCADE,
  guid TEXT NOT NULL,
  title TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  published TEXT NOT NULL DEFAULT '',
  duration INTEGER NOT NULL DEFAULT 0,
  audio_url TEXT NOT NULL,
  mime TEXT NOT NULL DEFAULT '',
  size INTEGER NOT NULL DEFAULT 0,
  image_url TEXT NOT NULL DEFAULT '',
  UNIQUE (channel_id, guid)
);
CREATE INDEX podcast_episodes_new ON podcast_episodes(channel_id, published);
CREATE TABLE user_data (
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  k TEXT NOT NULL,
  v TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  PRIMARY KEY (user_id, k)
);
`,
	// 11: loudness of each track (EBU R128), measured in the background once
	// someone plays, stars or lists it: ReplayGain 2.0 gain and sample peak
	`
ALTER TABLE tracks ADD COLUMN gain_db REAL;
ALTER TABLE tracks ADD COLUMN peak REAL;
ALTER TABLE tracks ADD COLUMN gain_state INTEGER NOT NULL DEFAULT 0; -- 0 pending, 1 measured, 2 failed
`,
	// 12: an artist's other names from NetEase (translations such as
	// 席琳·迪翁 for Céline Dion, aliases), one per line, for search
	`
ALTER TABLE artists ADD COLUMN aliases TEXT NOT NULL DEFAULT '';
ALTER TABLE artists ADD COLUMN aliases_at TEXT;
`,
	// 13: lyrics now come with NetEase translations and a Cantonese mark;
	// look them up again when next played
	`
DELETE FROM lyrics_cache WHERE source <> 'none';
`,
	// 14: Cantonese is now also told by the album name and QQ Music's
	// language; look up again the lyrics not marked as Cantonese
	`
DELETE FROM lyrics_cache WHERE source <> 'none' AND instr(lrc, '[la:yue]') = 0;
`,
	// 15: lyrics are looked up for the whole library in the background and
	// graded (lyrics.Check): grade 0 none, 1 plain text, 2 synced; note says
	// why none; ver is the lookup rules' version (jobs.LyricsVer)
	`
ALTER TABLE lyrics_cache ADD COLUMN grade INTEGER NOT NULL DEFAULT 0;
ALTER TABLE lyrics_cache ADD COLUMN note TEXT NOT NULL DEFAULT '';
ALTER TABLE lyrics_cache ADD COLUMN ver INTEGER NOT NULL DEFAULT 0;
`,
	// 16: running mode: tempo measured on the phones (subsonic reportBpm),
	// bpm_state 0 unknown, 1 steady beat, 3 none; and the curated playlists
	`
ALTER TABLE tracks ADD COLUMN bpm REAL;
ALTER TABLE tracks ADD COLUMN bpm_state INTEGER NOT NULL DEFAULT 0;
CREATE INDEX tracks_bpm ON tracks(bpm_state) WHERE bpm_state=1;
-- curated playlists gathered from public NetEase playlists (jobs.MixJob)
CREATE TABLE mixes (
  id TEXT PRIMARY KEY,
  updated_at TEXT NOT NULL,
  playlists INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE mix_tracks (
  mix TEXT NOT NULL,
  track_id INTEGER NOT NULL,
  score REAL NOT NULL,
  PRIMARY KEY (mix, track_id)
);
CREATE TABLE mix_sources (
  mix TEXT NOT NULL,
  playlist_id INTEGER NOT NULL,
  name TEXT NOT NULL,
  plays INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (mix, playlist_id)
);
`,
	// 17: songs tagged "(国语)" / "(粤语)" (title or album) got the other
	// language's lyrics, or the wrong Cantonese mark: look them up again
	`
DELETE FROM lyrics_cache WHERE track_id IN (SELECT t.id FROM tracks t LEFT JOIN albums al ON al.id=t.album_id
  WHERE t.title || ' ' || COALESCE(al.title, '') GLOB '*[国國粤粵][语語]*'
     OR t.title || ' ' || COALESCE(al.title, '') LIKE '%普通话%'
     OR t.title || ' ' || COALESCE(al.title, '') LIKE '%广东话%'
     OR t.title || ' ' || COALESCE(al.title, '') LIKE '%廣東話%');
`,
	// 18: the first Cantonese-original check also turned down right Mandarin
	// lyrics (the original had them too, wrongly marked Cantonese)
	`
DELETE FROM lyrics_cache WHERE note LIKE '%和粤语原版的歌词一样';
`,
	// 19: lyrics marked Cantonese get confirmed with QQ Music's language
	// (jobs.LyricsJob.checkYue)
	`
ALTER TABLE lyrics_cache ADD COLUMN yue_checked INTEGER NOT NULL DEFAULT 0;
`,
	// 20: accounts can expire (expires_at NULL = never; the instant after
	// which the account cannot sign in or play); when a web session was last
	// used and from where; the apps each account has connected with over the
	// Subsonic API (they send the password with every request: no session)
	`
ALTER TABLE users ADD COLUMN expires_at TEXT;
ALTER TABLE sessions ADD COLUMN last_seen TEXT;
ALTER TABLE sessions ADD COLUMN ip TEXT NOT NULL DEFAULT '';
CREATE TABLE devices (
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  client TEXT NOT NULL,
  first_seen TEXT NOT NULL,
  last_seen TEXT NOT NULL,
  ip TEXT NOT NULL DEFAULT '',
  user_agent TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (user_id, client)
);
`,
	// 21: the picture file in an album's folder can be unusable (a ripper's
	// watermark across it): cover_bad=1 passes it over for a cover found
	// online or in the audio (jobs.AlbumCoverJob)
	`
ALTER TABLE albums ADD COLUMN cover_bad INTEGER NOT NULL DEFAULT 0;
`,
	// 22: where a found cover came from ('netease', 'embedded', 'drawn'), so
	// the drawn ones can be looked up again when the search gets better. It
	// just did (titles are searched without edition notes; "series - singer -
	// album" compilations by singer): every found cover is looked up once more
	`
ALTER TABLE albums ADD COLUMN cover_src TEXT NOT NULL DEFAULT '';
UPDATE albums SET cover_state=0 WHERE cover_state IN (1,2) AND (cover_fid IS NULL OR cover_bad=1);
`,
	// 23: the search asks with the plain title first, and finds the singer
	// named in a compilation folder's title: the drawn covers once more
	`
UPDATE albums SET cover_state=0 WHERE cover_src='drawn';
`,
	// 24: titles and singers are compared in simplified characters (NetEase
	// lists Hong Kong and Taiwan albums in traditional): the drawn ones again
	`
UPDATE albums SET cover_state=0 WHERE cover_src='drawn';
`,
	// 25: recommendations (package recommend). track_pop: the songs known to
	// be listened to (an artist's NetEase top songs, songs in the curated
	// playlists, songs played here), one row per song with the version to
	// play; artist_pop: how well known an artist is and from when;
	// daily_picks: each listener's list of the day, kept a week
	`
CREATE TABLE track_pop (
  track_id INTEGER PRIMARY KEY,
  artist_id INTEGER NOT NULL,
  song TEXT NOT NULL,
  pop REAL NOT NULL,
  hit INTEGER NOT NULL DEFAULT 0,
  mixes INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX track_pop_artist ON track_pop(artist_id, pop DESC);
CREATE INDEX track_pop_pop ON track_pop(pop DESC);
CREATE TABLE artist_pop (
  artist_id INTEGER PRIMARY KEY,
  pop REAL NOT NULL,
  era INTEGER NOT NULL DEFAULT 0,
  songs INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE daily_picks (
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  day TEXT NOT NULL,
  pos INTEGER NOT NULL,
  track_id INTEGER NOT NULL,
  why TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (user_id, day, pos)
);
`,
	// 26: the curated playlists are gathered from more public playlists (36,
	// and by keyword where a NetEase category alone gave thin lists): build
	// them all again; the lists stay as they are till each is rebuilt
	`
UPDATE mixes SET updated_at='2000-01-01T00:00:00Z';
`,
	// 27: an artist's NetEase top songs with NetEase's popularity (0 … 100)
	// and year: how well known the artist is, and from when (package
	// recommend). Fetched again for everyone; the old rows serve meanwhile
	`
ALTER TABLE artist_hits ADD COLUMN pop REAL;
ALTER TABLE artist_hits ADD COLUMN year INTEGER;
UPDATE artists SET hits_at=NULL;
`,
	// 28: local library scanner support: mtime_ns for incremental skip,
	// tag_album_artist for compilation detection, and path/size+sha1 indexes
	// for fast rescans and move/rename ID preservation.
	`
ALTER TABLE files ADD COLUMN mtime_ns INTEGER NOT NULL DEFAULT 0;
ALTER TABLE files ADD COLUMN tag_album_artist TEXT;
CREATE INDEX files_path ON files(path);
CREATE INDEX files_size_sha1 ON files(size, sha1);
`,
}

func (s *Store) migrate(ctx context.Context) error {
	var v int
	if err := s.DB.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return err
	}
	for i := v; i < len(migrations); i++ {
		tx, err := s.DB.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// Now returns the canonical timestamp format used in the database.
func Now() string { return time.Now().UTC().Format(time.RFC3339) }

func (s *Store) Meta(ctx context.Context, k string) string {
	var v string
	s.DB.QueryRowContext(ctx, "SELECT v FROM meta WHERE k=?", k).Scan(&v)
	return v
}

func (s *Store) SetMeta(ctx context.Context, k, v string) error {
	_, err := s.DB.ExecContext(ctx, "INSERT INTO meta(k,v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v", k, v)
	return err
}

// Backup snapshots the database into dir (smplayer-YYYYMMDD-HHMMSS.db) and
// keeps the newest keep snapshots; backups from before the rename
// (music-*.db) rotate with them. It returns the new file.
func (s *Store) Backup(ctx context.Context, dir string, keep int) (string, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	out := filepath.Join(dir, "smplayer-"+time.Now().Format("20060102-150405")+".db")
	if err := s.backupInto(ctx, dir, out); err != nil {
		return "", err
	}
	olds, _ := filepath.Glob(filepath.Join(dir, "smplayer-*.db"))
	if legacy, _ := filepath.Glob(filepath.Join(dir, "music-*.db")); len(legacy) > 0 {
		olds = append(legacy, olds...)
	}
	sort.Strings(olds)
	for keep > 0 && len(olds) > keep {
		os.Remove(olds[0])
		olds = olds[1:]
	}
	return out, nil
}

func (s *Store) backupInto(ctx context.Context, dir, out string) error {
	if _, err := os.Stat(out); err == nil {
		return os.ErrExist
	} else if !os.IsNotExist(err) {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".backup-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Close(); err != nil {
		return err
	}
	if _, err := s.DB.ExecContext(ctx, `VACUUM INTO ?`, tmp.Name()); err != nil {
		return err
	}
	return os.Link(tmp.Name(), out)
}
