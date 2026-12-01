// Package localscan walks configured read-only music_dirs, probes new or
// modified audio files with ffprobe, infers missing metadata from directory
// and file names, detects compilations, matches local cover images and CUE
// sheets, and upserts the library tables while preserving stable IDs across
// rescans, moves, and renames.
package localscan

import (
	"context"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"smplayer/internal/art"
	"smplayer/internal/catalog"
	"smplayer/internal/cue"
	"smplayer/internal/pinyinx"
	"smplayer/internal/probe"
	"smplayer/internal/storage"
	"smplayer/internal/store"
)

// Options configures a local library scan.
type Options struct {
	Dirs          []string
	FFprobe       string
	Workers       int
	AllowRemovals bool
	Art           *art.Art // optional: invalidate cached art on in-place file replacement
	Log           *slog.Logger
}

// Stats summarizes one local scan run.
type Stats struct {
	Artists, Albums, Files, Tracks int
	Probed, Skipped, Moved, Errors int
	Preserved                      int
	SkippedRoots                   []string
	Warnings                       []string
	Took                           time.Duration
}

// MassRemovalError is returned when a scan would mark >50% (and >20) of
// existing audio files in a music root as deleted while AllowRemovals is false.
type MassRemovalError struct {
	RootIdx  int
	Dir      string
	Existing int
	Removing int
}

func (e *MassRemovalError) Error() string {
	return fmt.Sprintf("安全保护已阻止扫描：目录 %s 原有 %d 首音频，本次将减少 %d 首（超过 50%% 且超过 20 首）。若确为手动删除，请确认继续扫描或运行 smplayer scan -allow-removals",
		e.Dir, e.Existing, e.Removing)
}

const (
	maxPathBytes = 4096
	chunkBytes   = 64 << 10
)

var (
	audioExts = map[string]bool{
		"mp3": true, "flac": true, "wav": true, "ape": true,
		"dsf": true, "dff": true, "dts": true, "m4a": true,
		"aac": true, "ogg": true, "opus": true, "wma": true,
		"aiff": true, "aif": true, "alac": true, "wv": true,
		"tak": true,
	}
	videoExts = map[string]bool{
		"mp4": true, "m4v": true, "mkv": true, "webm": true,
		"mov": true, "avi": true, "mpg": true, "mpeg": true,
		"flv": true, "wmv": true, "ts": true,
	}
	imageExts = map[string]bool{
		"jpg": true, "jpeg": true, "png": true, "webp": true,
		"bmp": true, "gif": true,
	}
	sidecarExts = map[string]bool{
		"cue": true, "lrc": true,
	}
	skipDirNames = map[string]bool{
		"@eadir": true, "#recycle": true, "$recycle.bin": true,
		"system volume information": true, "__macosx": true,
		"lost+found": true,
	}
	vaNames = map[string]bool{
		"various artists": true, "various": true, "va": true, "v.a.": true,
		"群星": true, "合辑": true, "华语群星": true, "欧美群星": true,
		"日本群星": true, "韩国群星": true, "compilation": true,
	}
	coverNames = map[string]int{
		"cover": 100, "folder": 95, "front": 90, "album": 85,
		"albumart": 80, "albumartsmall": 70, "thumb": 65, "jacket": 60,
	}
	reDiscDir  = regexp.MustCompile(`(?i)^(?:cd|disc|disk|vol\.?|碟)\s*0*(\d{1,2})(?:\b.*)?$`)
	reYearDir  = regexp.MustCompile(`(?:^|[\s(\[【（\-_])((?:19|20)\d{2})(?:$|[\s)\]】）\-_])`)
	reTrackNo  = regexp.MustCompile(`^\s*(?:CD\s*\d+\s*[-_.]\s*)?(\d{1,3})(?:\s*[.\-_、．]\s*|\s+)(\S.*)$`)
	reJunkTag  = regexp.MustCompile(`(?i)www\.|\.com|\.net|淘宝|微信|收藏|原抓|\x{FFFD}`)
	reMultiSpc = regexp.MustCompile(`\s+`)
)

// ClassifyExt returns the file kind ("audio", "video", "image", "sidecar") and
// lowercase extension (without dot) for filename, or ("", "") if unsupported.
func ClassifyExt(name string) (kind, ext string) {
	e := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
	switch {
	case audioExts[e]:
		return "audio", e
	case videoExts[e]:
		return "video", e
	case imageExts[e]:
		return "image", e
	case sidecarExts[e]:
		return "sidecar", e
	default:
		return "", ""
	}
}

// SanitizeDisplay ensures a filename or folder component is valid UTF-8 for
// database display fields and FTS5 indexing without panicking on legacy bytes.
func SanitizeDisplay(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	if decoded, _ := cue.Decode([]byte(s)); decoded != "" && utf8.ValidString(decoded) {
		return decoded
	}
	return strings.ToValidUTF8(s, "\uFFFD")
}

type existingFile struct {
	fid            string
	path           string
	size           int64
	mtimeNs        int64
	kind           string
	sha1           string
	present        int
	albumID        int64
	scanState      int
	scanError      string
	durationMs     int64
	sampleRate     int
	bits           int
	channels       int
	bitrate        int
	codec          string
	tagTitle       string
	tagArtist      string
	tagAlbumArtist string
	tagAlbum       string
	tagTrack       int
	tagDisc        int
	tagYear        int
	hasPic         bool
	lyrics         string
	scannedAt      string
}

type existingAlbum struct {
	id        int64
	folderCID string
	title     string
	kind      string
}

type existingState struct {
	byPath            map[string]*existingFile
	byFID             map[string]*existingFile
	audioByRoot       map[int]int
	audioByDir        map[string]int
	directAudioByDir  map[string]int
	audioSubdirsByDir map[string]map[string]bool
	maxRelDepthByDir  map[string]int
	albumsByID        map[int64]existingAlbum
	albumCIDs         map[string]bool
}

type scannedFile struct {
	rootIdx   int
	relPath   string // "<rootIdx>/<slash-rel>"
	absPath   string // canonical real path on disk (for reading/probing)
	dirRel    string // "<rootIdx>/<dir>" or "<rootIdx>"
	parentCID string // deterministic dir id for matching CUE/LRC/cover in same folder
	name      string // sanitized display filename
	ext       string
	kind      string
	size      int64
	mtimeNs   int64
	sha1      string
	fid       string

	// probe/existing metadata
	unchanged      bool
	changedInPlace bool
	needProbe      bool
	probeErr       string
	scanState      int
	durationMs     int64
	sampleRate     int
	bits           int
	channels       int
	bitrate        int
	codec          string
	tagTitle       string
	tagArtist      string
	tagAlbArt      string
	tagAlbum       string
	tagTrack       int
	tagDisc        int
	tagYear        int
	compilation    bool
	hasPic         bool
	lyrics         string
	scannedAt      string

	// inferred from directory structure
	albumDirKey string // "<rootIdx>/<album-dir>" (with disc folder stripped), "" for root-level files
	dirArtist   string
	dirAlbum    string
	discLabel   string

	// final resolved assignment
	role          string
	trackArtist   string
	albumFolderID string // albums.folder_cid, "" for loose singles
	artistName    string // artist assigned to files.artist_id
}

type albumBuild struct {
	folderCID  string
	title      string
	artistName string // "" for compilation
	kind       string // "album" or "compilation"
	year       int
	format     string
	path       string
	coverFID   string
	totalBytes int64
	files      []*scannedFile
	dirKeys    map[string]bool
	parentCIDs map[string]bool
}

// Scan incrementally scans opts.Dirs and updates s.
// If a configured directory is missing, unreadable, or completely empty while
// the database already has present files under that root, that root is skipped
// so a lost mount point never clears the library.
func Scan(ctx context.Context, s *store.Store, opts Options) (Stats, error) {
	start := time.Now()
	var st Stats
	if len(opts.Dirs) == 0 {
		return st, errors.New("localscan: no music_dirs configured")
	}
	log := opts.Log
	if log == nil {
		log = slog.Default()
	}
	workers := opts.Workers
	if workers <= 0 {
		workers = 4
	}
	if workers > 16 {
		workers = 16
	}

	// 1. Load existing files and albums from DB for incremental comparison,
	// mount-loss protection, move/rename ID preservation, and compilation CID reuse.
	exState, err := loadExisting(ctx, s)
	if err != nil {
		return st, fmt.Errorf("localscan load existing: %w", err)
	}
	byPath := exState.byPath
	byFID := exState.byFID

	// 2. Check each root's health, walk healthy roots, and compute protected
	// subtrees (unreadable dirs, broken symlinks, stat errors, emptied dirs).
	var allFiles []*scannedFile
	healthyRoots := map[int]bool{}
	protectedByRoot := map[int][]string{}
	var rootErrs []string

	for idx, rawDir := range opts.Dirs {
		if ctx.Err() != nil {
			return st, ctx.Err()
		}
		dir := filepath.Clean(rawDir)
		fi, err := os.Stat(dir)
		if err != nil {
			msg := fmt.Sprintf("root %d (%s): %v", idx, dir, err)
			log.Warn("localscan root unavailable, preserving existing library", "root", idx, "dir", dir, "err", err)
			st.SkippedRoots = append(st.SkippedRoots, dir)
			st.Warnings = append(st.Warnings, msg)
			rootErrs = append(rootErrs, msg)
			continue
		}
		if !fi.IsDir() {
			msg := fmt.Sprintf("root %d (%s): not a directory", idx, dir)
			log.Warn("localscan root is not a directory, preserving existing library", "root", idx, "dir", dir)
			st.SkippedRoots = append(st.SkippedRoots, dir)
			st.Warnings = append(st.Warnings, msg)
			rootErrs = append(rootErrs, msg)
			continue
		}
		if _, err := os.ReadDir(dir); err != nil {
			msg := fmt.Sprintf("root %d (%s): unreadable: %v", idx, dir, err)
			log.Warn("localscan root unreadable, preserving existing library", "root", idx, "dir", dir, "err", err)
			st.SkippedRoots = append(st.SkippedRoots, dir)
			st.Warnings = append(st.Warnings, msg)
			rootErrs = append(rootErrs, msg)
			continue
		}
		realRoot, err := filepath.EvalSymlinks(dir)
		if err != nil {
			msg := fmt.Sprintf("root %d (%s): resolve symlinks: %v", idx, dir, err)
			log.Warn("localscan cannot resolve root symlinks", "root", idx, "dir", dir, "err", err)
			st.SkippedRoots = append(st.SkippedRoots, dir)
			st.Warnings = append(st.Warnings, msg)
			rootErrs = append(rootErrs, msg)
			continue
		}
		realRoot = filepath.Clean(realRoot)

		wres := walkRoot(ctx, idx, dir, realRoot, log)
		st.Errors += wres.errs
		if ctx.Err() != nil {
			return st, ctx.Err()
		}

		rootKey := strconv.Itoa(idx)
		// Mount-point loss protection: if zero audio files were scanned under this
		// root while the library already has present audio files under it (even if
		// .DS_Store, lost+found, @eaDir, or other non-audio files remain), treat it
		// as a lost mount and preserve the entire root.
		if wres.dirAudioCount[rootKey] == 0 && exState.audioByRoot[idx] > 0 {
			msg := fmt.Sprintf("root %d (%s): 0 audio files found while %d audio files exist in library (possible unmounted drive)",
				idx, dir, exState.audioByRoot[idx])
			log.Warn("localscan zero-audio root guard triggered, preserving existing library",
				"root", idx, "dir", dir, "existing_audio", exState.audioByRoot[idx])
			st.SkippedRoots = append(st.SkippedRoots, dir)
			st.Warnings = append(st.Warnings, msg)
			rootErrs = append(rootErrs, msg)
			continue
		}

		// Protect any failed subtrees / broken entries AND any still-existing nested
		// directory that previously contained audio and is now devoid of audio
		// (e.g. a nested mount point such as /music/diskA that became empty).
		protected := append([]string(nil), wres.failedPaths...)
		sort.Slice(wres.visitedDirs, func(i, j int) bool {
			if len(wres.visitedDirs[i]) != len(wres.visitedDirs[j]) {
				return len(wres.visitedDirs[i]) < len(wres.visitedDirs[j])
			}
			return wres.visitedDirs[i] < wres.visitedDirs[j]
		})
		for _, d := range wres.visitedDirs {
			if opts.AllowRemovals || isProtectedPath(d, protected) {
				continue // the user confirmed: emptied folders may go (failed subtrees stay protected)
			}
			if wres.dirAudioCount[d] == 0 && exState.audioByDir[d] > 0 && !hasFailedChild(d, wres.failedPaths) {
				// Distinguish a nested mount point / populated directory going empty
				// (multiple subdirs, multi-level tree like diskA/Artist/Album, multiple
				// direct files wiped while folder stays behind, or >=20 tracks) from
				// normal small deletions (removing a single-track file or deleting an
				// artist's only small album folder).
				isMountLikeEmpty := len(exState.audioSubdirsByDir[d]) >= 2 ||
					exState.maxRelDepthByDir[d] >= 2 ||
					exState.directAudioByDir[d] >= 2 ||
					exState.audioByDir[d] >= 20
				if !isMountLikeEmpty {
					continue
				}
				msg := fmt.Sprintf("directory %s became empty (0 audio files while %d exist in library); preserving existing entries", d, exState.audioByDir[d])
				log.Warn("localscan empty nested directory guard triggered", "dir", d, "existing_audio", exState.audioByDir[d])
				st.Warnings = append(st.Warnings, msg)
				protected = append(protected, d)
			}
		}

		healthyRoots[idx] = true
		protectedByRoot[idx] = protected
		allFiles = append(allFiles, wres.files...)
	}

	if len(healthyRoots) == 0 {
		return st, fmt.Errorf("localscan: no music directories available: %s", strings.Join(rootErrs, "; "))
	}

	// 3. Match scanned files to existing DB records:
	//    - exact path match -> reuse fid (skip probe if size+mtime unchanged)
	//    - new path -> compute fast fingerprint, then match against disappeared
	//      unprotected files from healthy roots with same (kind, size, sha1) to preserve fid!
	seenFID := map[string]bool{}
	var newFiles []*scannedFile

	for _, f := range allFiles {
		if ex, ok := byPath[f.relPath]; ok {
			f.fid = ex.fid
			seenFID[ex.fid] = true
			if ex.size == f.size && ex.mtimeNs == f.mtimeNs && ex.kind == f.kind {
				f.unchanged = true
				f.sha1 = ex.sha1
				copyProbed(f, ex)
				if f.kind == "audio" && ex.scanState == 0 {
					f.needProbe = true
				} else {
					st.Skipped++
				}
			} else {
				// File changed in place: keep same fid, recompute fingerprint & re-probe
				f.changedInPlace = true
				if fp, err := fingerprint(f.absPath, f.size); err == nil {
					f.sha1 = fp
				}
				if f.kind == "audio" {
					f.needProbe = true
				}
			}
			continue
		}
		// New path: compute fingerprint so we can detect moves/renames
		if fp, err := fingerprint(f.absPath, f.size); err == nil {
			f.sha1 = fp
		}
		newFiles = append(newFiles, f)
	}

	// Build lookup of disappeared old files (from healthy, unprotected paths only) keyed by (kind, size, sha1)
	type fpKey struct {
		kind string
		size int64
		sha1 string
	}
	missingByFP := map[fpKey][]*existingFile{}
	for _, ex := range byFID {
		if seenFID[ex.fid] {
			continue
		}
		rIdx, ok := rootIndexOf(ex.path)
		if !ok || !healthyRoots[rIdx] {
			continue
		}
		if isProtectedPath(ex.path, protectedByRoot[rIdx]) {
			continue
		}
		if ex.sha1 == "" {
			continue
		}
		k := fpKey{kind: ex.kind, size: ex.size, sha1: ex.sha1}
		missingByFP[k] = append(missingByFP[k], ex)
	}
	// Deterministic ordering when multiple identical copies disappeared
	for k := range missingByFP {
		sort.Slice(missingByFP[k], func(i, j int) bool { return missingByFP[k][i].fid < missingByFP[k][j].fid })
	}

	usedFID := map[string]bool{}
	for fid := range byFID {
		usedFID[fid] = true
	}
	for _, f := range newFiles {
		if f.sha1 != "" {
			k := fpKey{kind: f.kind, size: f.size, sha1: f.sha1}
			if list := missingByFP[k]; len(list) > 0 {
				ex := list[0]
				missingByFP[k] = list[1:]
				f.fid = ex.fid
				seenFID[ex.fid] = true
				copyProbed(f, ex)
				if f.kind == "audio" && ex.scanState != 1 {
					f.needProbe = true
				}
				st.Moved++
				continue
			}
		}
		f.fid = allocFID(f.relPath, usedFID)
		usedFID[f.fid] = true
		if f.kind == "audio" {
			f.needProbe = true
		}
	}

	// Compute the exact list of existing present files to mark absent (present=0),
	// preserving all files in skipped roots, failed subtrees, and emptied nested dirs.
	var toMarkAbsent []string
	removingAudioByRoot := map[int]int{}
	for _, ex := range byFID {
		if ex.present != 1 || seenFID[ex.fid] {
			continue
		}
		rIdx, ok := rootIndexOf(ex.path)
		if !ok || !healthyRoots[rIdx] {
			st.Preserved++
			continue
		}
		if isProtectedPath(ex.path, protectedByRoot[rIdx]) {
			st.Preserved++
			continue
		}
		toMarkAbsent = append(toMarkAbsent, ex.fid)
		if ex.kind == "audio" {
			removingAudioByRoot[rIdx]++
		}
	}

	// Mass-removal safety guard: refuse to mark deletions when a root would lose
	// >50% AND >20 of its existing audio files, unless AllowRemovals is explicitly set.
	if !opts.AllowRemovals {
		for idx, rawDir := range opts.Dirs {
			if !healthyRoots[idx] {
				continue
			}
			existing := exState.audioByRoot[idx]
			removing := removingAudioByRoot[idx]
			if existing > 0 && removing > 20 && removing*2 > existing {
				return st, &MassRemovalError{
					RootIdx:  idx,
					Dir:      filepath.Clean(rawDir),
					Existing: existing,
					Removing: removing,
				}
			}
		}
	}

	// 4. Probe new/modified audio files in parallel with ffprobe.
	var toProbe []*scannedFile
	for _, f := range allFiles {
		if f.needProbe {
			toProbe = append(toProbe, f)
		}
	}
	if len(toProbe) > 0 {
		ch := make(chan *scannedFile)
		var wg sync.WaitGroup
		var mu sync.Mutex
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for f := range ch {
					info, err := probe.Audio(ctx, opts.FFprobe, f.absPath, f.ext, f.relPath)
					if err == nil && !info.HasAudio && info.DurationMs == 0 {
						err = errors.New("ffprobe: no audio stream found")
					}
					now := store.Now()
					if err != nil {
						f.scanState = 2
						f.probeErr = trimErr(err.Error(), 500)
						f.scannedAt = now
						mu.Lock()
						st.Errors++
						mu.Unlock()
						log.Warn("localscan probe failed", "file", f.relPath, "err", err)
						continue
					}
					f.scanState = 1
					f.probeErr = ""
					f.scannedAt = now
					f.durationMs = info.DurationMs
					f.sampleRate = info.SampleRate
					f.bits = info.Bits
					f.channels = info.Channels
					f.bitrate = info.Bitrate
					f.codec = info.Codec
					f.tagTitle = cleanTag(info.Title)
					f.tagArtist = cleanTag(info.Artist)
					f.tagAlbArt = cleanTag(info.AlbumArtist)
					f.tagAlbum = cleanTag(info.Album)
					f.tagTrack = info.Track
					f.tagDisc = info.Disc
					if info.Year >= 1000 && info.Year <= 2999 {
						f.tagYear = info.Year
					} else {
						f.tagYear = 0
					}
					f.compilation = info.Compilation
					f.hasPic = info.HasPic
					f.lyrics = info.Lyrics
					mu.Lock()
					st.Probed++
					mu.Unlock()
				}
			}()
		}
		for _, f := range toProbe {
			if ctx.Err() != nil {
				break
			}
			ch <- f
		}
		close(ch)
		wg.Wait()
		if ctx.Err() != nil {
			return st, ctx.Err()
		}
	}

	// 5. Parse directory metadata, CUE sheets (for fallback album/performer),
	//    group into albums & artists, and pick cover images.
	imagesByDir := map[string][]*scannedFile{}
	imagesByParent := map[string][]*scannedFile{}
	cueFiles := []*scannedFile{}
	audioByParent := map[string][]*scannedFile{}

	for _, f := range allFiles {
		inferDirMeta(f)
		switch f.kind {
		case "image":
			if f.albumDirKey != "" {
				imagesByDir[f.albumDirKey] = append(imagesByDir[f.albumDirKey], f)
			}
			imagesByParent[f.parentCID] = append(imagesByParent[f.parentCID], f)
		case "sidecar":
			if f.ext == "cue" {
				cueFiles = append(cueFiles, f)
			}
		case "audio":
			audioByParent[f.parentCID] = append(audioByParent[f.parentCID], f)
		}
	}

	// Pre-parse CUE files so we can both store them in `cues` immediately and
	// borrow album/performer metadata if the whole-disc audio file lacks tags.
	type parsedCue struct {
		cueFile *scannedFile
		sheet   *cue.Sheet
		err     error
	}
	parsedCues := make([]parsedCue, 0, len(cueFiles))
	cueMetaByAudio := map[string]*cue.Sheet{}
	for _, cf := range cueFiles {
		raw, err := readSmallFile(cf.absPath, 1<<20)
		if err != nil {
			parsedCues = append(parsedCues, parsedCue{cueFile: cf, err: err})
			continue
		}
		sh, err := cue.Parse(raw)
		parsedCues = append(parsedCues, parsedCue{cueFile: cf, sheet: sh, err: err})
		if err == nil {
			audios := audioByParent[cf.parentCID]
			for _, ref := range sh.Files {
				if af := matchCueAudio(ref.Name, cf.name, len(sh.Files) == 1, audios); af != nil {
					cueMetaByAudio[af.fid] = sh
				}
			}
		}
	}

	// Group audio files into albums (or loose singles)
	type groupKey struct {
		dirKey string
		album  string
	}
	rawGroups := map[groupKey][]*scannedFile{}
	var groupOrder []groupKey
	var singles []*scannedFile

	for _, f := range allFiles {
		if f.kind != "audio" {
			continue
		}
		// Fill missing tag_album / tag_artist from CUE sheet if present
		if sh := cueMetaByAudio[f.fid]; sh != nil {
			if f.tagAlbum == "" && strings.TrimSpace(sh.Title) != "" {
				f.tagAlbum = strings.TrimSpace(sh.Title)
			}
			if f.tagArtist == "" && strings.TrimSpace(sh.Performer) != "" {
				f.tagArtist = strings.TrimSpace(sh.Performer)
			}
		}
		albTitle := f.tagAlbum
		if albTitle == "" {
			albTitle = f.dirAlbum
		}
		if albTitle == "" {
			singles = append(singles, f)
			continue
		}
		gk := groupKey{dirKey: f.albumDirKey, album: albTitle}
		if _, ok := rawGroups[gk]; !ok {
			groupOrder = append(groupOrder, gk)
		}
		rawGroups[gk] = append(rawGroups[gk], f)
	}

	type resolvedGroup struct {
		gk         groupKey
		files      []*scannedFile
		comp       bool
		albArtist  string
		kind       string
		defaultCID string
		cid        string
	}
	groups := make([]resolvedGroup, 0, len(groupOrder))
	claimedCID := map[string]bool{}
	for _, gk := range groupOrder {
		files := rawGroups[gk]
		comp, albArtist := resolveAlbumArtist(files, gk.dirKey)
		kind := "album"
		if comp {
			kind = "compilation"
			albArtist = ""
		}
		dcid := localAlbumCID(kind, albArtist, gk.album, gk.dirKey)
		rg := resolvedGroup{
			gk:         gk,
			files:      files,
			comp:       comp,
			albArtist:  albArtist,
			kind:       kind,
			defaultCID: dcid,
			cid:        dcid,
		}
		if exState.albumCIDs[dcid] {
			claimedCID[dcid] = true
		}
		groups = append(groups, rg)
	}
	// Pass B: for compilations (or albums without an album artist) whose directory-scoped
	// defaultCID is new (e.g. the compilation folder was moved), try to reuse the existing
	// album's folder_cid from its matched tracks so albums.id stays stable across directory moves.
	for i := range groups {
		rg := &groups[i]
		if (!rg.comp && rg.albArtist != "") || exState.albumCIDs[rg.defaultCID] {
			continue
		}
		prevCounts := map[int64]int{}
		for _, f := range rg.files {
			if ex := byFID[f.fid]; ex != nil && ex.albumID > 0 {
				prevCounts[ex.albumID]++
			}
		}
		var bestID int64
		bestN := 0
		for aid, n := range prevCounts {
			pa, ok := exState.albumsByID[aid]
			if !ok || pa.kind != rg.kind || !strings.EqualFold(pa.title, rg.gk.album) || claimedCID[pa.folderCID] {
				continue
			}
			if n > bestN || (n == bestN && aid < bestID) {
				bestID, bestN = aid, n
			}
		}
		if bestID > 0 {
			pa := exState.albumsByID[bestID]
			rg.cid = pa.folderCID
			claimedCID[pa.folderCID] = true
		}
	}

	albumsByCID := map[string]*albumBuild{}
	artistNames := map[string]bool{}

	for _, rg := range groups {
		gk, files, comp, albArtist, kind, cid := rg.gk, rg.files, rg.comp, rg.albArtist, rg.kind, rg.cid
		ab := albumsByCID[cid]
		if ab == nil {
			ab = &albumBuild{
				folderCID:  cid,
				title:      gk.album,
				artistName: albArtist,
				kind:       kind,
				path:       gk.dirKey,
				dirKeys:    map[string]bool{},
				parentCIDs: map[string]bool{},
			}
			albumsByCID[cid] = ab
		}
		if gk.dirKey != "" {
			ab.dirKeys[gk.dirKey] = true
		}
		if albArtist != "" {
			artistNames[albArtist] = true
		}
		for _, f := range files {
			ab.files = append(ab.files, f)
			ab.parentCIDs[f.parentCID] = true
			ab.totalBytes += f.size
			f.albumFolderID = cid
			if comp {
				f.role = "compilation_track"
			} else {
				f.role = "album_track"
			}
			trArtist := resolveTrackArtist(f, albArtist, comp)
			f.trackArtist = trArtist
			if trArtist != "" {
				f.artistName = trArtist
				artistNames[trArtist] = true
			} else if albArtist != "" {
				f.artistName = albArtist
			}
		}
	}

	// Finalize album metadata (year, format, cover)
	for _, ab := range albumsByCID {
		ab.year = resolveAlbumYear(ab.files, ab.path)
		ab.format = resolveAlbumFormat(ab.files)
		ab.coverFID = pickCover(ab, imagesByDir, imagesByParent)
	}

	// Resolve loose singles
	for _, f := range singles {
		f.role = "single"
		trArtist := resolveTrackArtist(f, "", false)
		f.trackArtist = trArtist
		f.artistName = trArtist
		if trArtist != "" {
			artistNames[trArtist] = true
		}
	}

	// Resolve video artists from folder structure if available
	for _, f := range allFiles {
		if f.kind != "video" {
			continue
		}
		f.role = "video"
		if f.dirArtist != "" && !isVA(f.dirArtist) {
			f.artistName = f.dirArtist
			artistNames[f.dirArtist] = true
		} else if a, _, ok := splitArtistTitle(stem(f.name)); ok && !isVA(a) {
			f.artistName = a
			artistNames[a] = true
		}
	}

	// 6. Write everything to SQLite in one transaction.
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return st, err
	}
	defer tx.Rollback()
	now := store.Now()

	// Mark ONLY genuinely absent files (excluding skipped roots, failed subtrees,
	// and emptied nested directories) as present=0.
	if len(toMarkAbsent) > 0 {
		markAbsent, err := tx.PrepareContext(ctx, `UPDATE files SET present=0 WHERE fid=?`)
		if err != nil {
			return st, err
		}
		for _, fid := range toMarkAbsent {
			if _, err := markAbsent.ExecContext(ctx, fid); err != nil {
				markAbsent.Close()
				return st, err
			}
		}
		markAbsent.Close()
	}

	// Upsert artists
	artistID := map[string]int64{}
	upArtist, err := tx.PrepareContext(ctx, `INSERT INTO artists(name, sort, initial, present) VALUES(?,?,?,1)
		ON CONFLICT(name) DO UPDATE SET sort=excluded.sort, initial=excluded.initial, present=1
		RETURNING id`)
	if err != nil {
		return st, err
	}
	sortedArtists := make([]string, 0, len(artistNames))
	for name := range artistNames {
		sortedArtists = append(sortedArtists, name)
	}
	sort.Strings(sortedArtists)
	for _, name := range sortedArtists {
		var id int64
		if err := upArtist.QueryRowContext(ctx, name, pinyinx.Sort(name), pinyinx.Initial(name)).Scan(&id); err != nil {
			upArtist.Close()
			return st, fmt.Errorf("upsert artist %q: %w", name, err)
		}
		artistID[name] = id
	}
	upArtist.Close()

	// Upsert albums (preserve existing cover_state if cover_fid didn't change)
	albumID := map[string]int64{}
	upAlbum, err := tx.PrepareContext(ctx, `INSERT INTO albums(folder_cid, artist_id, title, year, edition, format, kind, path, cover_fid, total_bytes, added_at, present)
		VALUES(?,?,?,?, '', ?,?,?,?,?,?,1)
		ON CONFLICT(folder_cid) DO UPDATE SET
		  artist_id=excluded.artist_id,
		  title=excluded.title,
		  year=COALESCE(excluded.year, albums.year),
		  format=excluded.format,
		  kind=excluded.kind,
		  path=excluded.path,
		  cover_fid=excluded.cover_fid,
		  cover_state=CASE WHEN COALESCE(albums.cover_fid,'')=COALESCE(excluded.cover_fid,'') THEN albums.cover_state ELSE 0 END,
		  total_bytes=excluded.total_bytes,
		  present=1
		RETURNING id`)
	if err != nil {
		return st, err
	}
	sortedAlbums := make([]string, 0, len(albumsByCID))
	for cid := range albumsByCID {
		sortedAlbums = append(sortedAlbums, cid)
	}
	sort.Strings(sortedAlbums)
	for _, cid := range sortedAlbums {
		ab := albumsByCID[cid]
		var aid any
		if ab.artistName != "" {
			if id, ok := artistID[ab.artistName]; ok {
				aid = id
			}
		}
		var yr any
		if ab.year > 0 {
			yr = ab.year
		}
		var id int64
		if err := upAlbum.QueryRowContext(ctx, ab.folderCID, aid, ab.title, yr, ab.format, ab.kind, ab.path, nullStr(ab.coverFID), ab.totalBytes, now).Scan(&id); err != nil {
			upAlbum.Close()
			return st, fmt.Errorf("upsert album %q: %w", ab.title, err)
		}
		albumID[cid] = id
	}
	upAlbum.Close()

	// Upsert files
	upFile, err := tx.PrepareContext(ctx, `INSERT INTO files(
		fid, path, name, ext, size, mtime_ns, kind, role, parent_cid, artist_id, album_id, sha1,
		cat_title, cat_artists, cat_disc, present,
		scan_state, scan_error, duration_ms, sample_rate, bits, channels, bitrate, codec,
		tag_title, tag_artist, tag_album_artist, tag_album, tag_track, tag_disc, tag_year,
		has_pic, lyrics, scanned_at)
	VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,1, ?,?,?,?,?,?,?,?, ?,?,?,?,?,?,?, ?,?,?)
	ON CONFLICT(fid) DO UPDATE SET
		path=excluded.path, name=excluded.name, ext=excluded.ext, size=excluded.size, mtime_ns=excluded.mtime_ns,
		kind=excluded.kind, role=excluded.role, parent_cid=excluded.parent_cid,
		artist_id=excluded.artist_id, album_id=excluded.album_id, sha1=excluded.sha1,
		cat_title=excluded.cat_title, cat_artists=excluded.cat_artists, cat_disc=excluded.cat_disc,
		present=1,
		scan_state=excluded.scan_state, scan_error=excluded.scan_error,
		duration_ms=excluded.duration_ms, sample_rate=excluded.sample_rate, bits=excluded.bits,
		channels=excluded.channels, bitrate=excluded.bitrate, codec=excluded.codec,
		tag_title=excluded.tag_title, tag_artist=excluded.tag_artist, tag_album_artist=excluded.tag_album_artist,
		tag_album=excluded.tag_album, tag_track=excluded.tag_track, tag_disc=excluded.tag_disc,
		tag_year=excluded.tag_year, has_pic=excluded.has_pic, lyrics=excluded.lyrics, scanned_at=excluded.scanned_at`)
	if err != nil {
		return st, err
	}
	var invalidateArtKeys []string
	changedAudioAlbums := map[string]bool{}
	for _, f := range allFiles {
		var aid, bid any
		if f.artistName != "" {
			if id, ok := artistID[f.artistName]; ok {
				aid = id
			}
		}
		if f.albumFolderID != "" {
			if id, ok := albumID[f.albumFolderID]; ok {
				bid = id
			}
		}
		var catArtists any
		if f.trackArtist != "" {
			b, _ := json.Marshal([]string{f.trackArtist})
			catArtists = string(b)
		}
		var catTitle any
		if f.kind == "video" {
			catTitle = stem(f.name)
		}
		if _, err := upFile.ExecContext(ctx,
			f.fid, f.relPath, f.name, f.ext, f.size, f.mtimeNs, f.kind, f.role, nullStr(f.parentCID), aid, bid, nullStr(f.sha1),
			catTitle, catArtists, nullStr(f.discLabel),
			f.scanState, nullStr(f.probeErr), f.durationMs, f.sampleRate, f.bits, f.channels, f.bitrate, nullStr(f.codec),
			nullStr(f.tagTitle), nullStr(f.tagArtist), nullStr(f.tagAlbArt), nullStr(f.tagAlbum), f.tagTrack, f.tagDisc, f.tagYear,
			f.hasPic, nullStr(f.lyrics), nullStr(f.scannedAt),
		); err != nil {
			upFile.Close()
			return st, fmt.Errorf("upsert file %s: %w", f.relPath, err)
		}
		if f.changedInPlace {
			switch f.kind {
			case "image":
				invalidateArtKeys = append(invalidateArtKeys, f.fid)
			case "audio":
				invalidateArtKeys = append(invalidateArtKeys, "e"+f.fid)
				if f.albumFolderID != "" {
					changedAudioAlbums[f.albumFolderID] = true
				}
			case "video":
				invalidateArtKeys = append(invalidateArtKeys, "mv"+f.fid)
				tx.ExecContext(ctx, `UPDATE files SET thumb_state=0 WHERE fid=?`, f.fid)
			}
		}
		st.Files++
	}
	upFile.Close()
	for cid := range changedAudioAlbums {
		if bid, ok := albumID[cid]; ok {
			tx.ExecContext(ctx, `UPDATE albums SET cover_state=0 WHERE id=? AND cover_fid IS NULL`, bid)
			invalidateArtKeys = append(invalidateArtKeys, fmt.Sprintf("al%d", bid))
		}
	}

	// Upsert parsed CUE sheets inline so tracks are split right away
	for _, pc := range parsedCues {
		if _, err := tx.ExecContext(ctx, `DELETE FROM cues WHERE cue_fid=?`, pc.cueFile.fid); err != nil {
			return st, err
		}
		if pc.err != nil {
			if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO cues(cue_fid, audio_fid, state, error, fetched_at) VALUES(?, '', 2, ?, ?)`,
				pc.cueFile.fid, trimErr(pc.err.Error(), 300), now); err != nil {
				return st, err
			}
			continue
		}
		audios := audioByParent[pc.cueFile.parentCID]
		matched := 0
		for _, ref := range pc.sheet.Files {
			af := matchCueAudio(ref.Name, pc.cueFile.name, len(pc.sheet.Files) == 1, audios)
			if af == nil || len(ref.Tracks) < 2 {
				continue
			}
			data, _ := json.Marshal(catalog.Stored{Album: pc.sheet.Title, Performer: pc.sheet.Performer, Tracks: ref.Tracks})
			if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO cues(cue_fid, audio_fid, state, sheet, fetched_at) VALUES(?,?,1,?,?)`,
				pc.cueFile.fid, af.fid, string(data), now); err != nil {
				return st, err
			}
			matched++
		}
		if matched == 0 {
			if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO cues(cue_fid, audio_fid, state, error, fetched_at) VALUES(?, '', 2, ?, ?)`,
				pc.cueFile.fid, "no matching multi-track audio file", now); err != nil {
				return st, err
			}
		}
	}

	// A new or edited .lrc (or an audio file replaced in place) makes the stored
	// lookup result stale: forget it so the lyrics job reads the file again.
	staleLRC := map[string]bool{}
	for _, f := range allFiles {
		if f.ext == "lrc" && !f.unchanged {
			staleLRC[f.parentCID+"\x00"+strings.ToLower(stem(f.name))] = true
		}
	}
	for _, f := range allFiles {
		if f.kind != "audio" || !(f.changedInPlace || staleLRC[f.parentCID+"\x00"+strings.ToLower(stem(f.name))]) {
			continue
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM lyrics_cache WHERE source IN ('none','file','tag') AND track_id IN (SELECT id FROM tracks WHERE fid=?)`, f.fid); err != nil {
			return st, err
		}
	}

	// Ensure any album/artist still referenced by present files (e.g. from skipped/unmounted roots) stays present=1
	if _, err := tx.ExecContext(ctx, `UPDATE albums SET present=1 WHERE EXISTS(SELECT 1 FROM files f WHERE f.album_id=albums.id AND f.present=1 AND f.kind IN ('audio','video'))`); err != nil {
		return st, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE artists SET present=1 WHERE EXISTS(SELECT 1 FROM files f WHERE f.artist_id=artists.id AND f.present=1 AND f.kind='audio')`); err != nil {
		return st, err
	}

	// Rebuild tracks (local mode preserves embedded tag_title) and refresh aggregates + FTS5 search index
	tracks, err := catalog.RebuildLocalTracks(ctx, tx)
	if err != nil {
		return st, fmt.Errorf("rebuild tracks: %w", err)
	}
	st.Tracks = tracks
	if err := catalog.Refresh(ctx, tx); err != nil {
		return st, fmt.Errorf("refresh catalog: %w", err)
	}

	tx.QueryRowContext(ctx, `SELECT count(*) FROM artists WHERE present=1`).Scan(&st.Artists)
	tx.QueryRowContext(ctx, `SELECT count(*) FROM albums WHERE present=1`).Scan(&st.Albums)
	tx.QueryRowContext(ctx, `SELECT count(*) FROM tracks WHERE present=1`).Scan(&st.Tracks)

	st.Took = time.Since(start)
	msg := fmt.Sprintf("艺人 %d，专辑 %d，曲目 %d（新分析 %d，跳过 %d，移动 %d），用时 %s",
		st.Artists, st.Albums, st.Tracks, st.Probed, st.Skipped, st.Moved, st.Took.Round(time.Millisecond))
	if st.Preserved > 0 {
		msg += fmt.Sprintf("；已保留 %d 个异常或空目录下的既有文件", st.Preserved)
	}
	if len(st.SkippedRoots) > 0 {
		msg += fmt.Sprintf("；已跳过 %d 个不可用目录", len(st.SkippedRoots))
	}
	tx.ExecContext(ctx, `INSERT INTO meta(k,v) VALUES('last_scan_at',?),('last_scan_msg',?)
		ON CONFLICT(k) DO UPDATE SET v=excluded.v`, now, msg)

	if err := tx.Commit(); err != nil {
		return st, err
	}
	if opts.Art != nil {
		for _, k := range invalidateArtKeys {
			opts.Art.Invalidate(k)
		}
	}
	log.Info("local library scanned", "artists", st.Artists, "albums", st.Albums, "files", st.Files, "tracks", st.Tracks,
		"probed", st.Probed, "skipped", st.Skipped, "moved", st.Moved, "preserved", st.Preserved, "errors", st.Errors, "took", st.Took)
	return st, nil
}

type walkResult struct {
	files         []*scannedFile
	failedPaths   []string       // exact DB path or directory prefix where walking/stat failed
	visitedDirs   []string       // successfully ReadDir'd non-root subdirectories ("<idx>/<rel>")
	dirAudioCount map[string]int // total audio files inside each directory subtree (including root "<idx>")
	errs          int
}

func walkRoot(ctx context.Context, rootIdx int, absRoot, realRoot string, log *slog.Logger) walkResult {
	res := walkResult{dirAudioCount: map[string]int{}}
	rootPrefix := strconv.Itoa(rootIdx)
	visitedDirs := map[string]bool{realRoot: true}

	addAudioAncestors := func(dirDB string) {
		cur := dirDB
		for {
			res.dirAudioCount[cur]++
			i := strings.LastIndexByte(cur, '/')
			if i < 0 {
				break
			}
			cur = cur[:i]
		}
	}

	var walk func(curAbs, curRel string)
	walk = func(curAbs, curRel string) {
		if ctx.Err() != nil {
			return
		}
		curDB := rootPrefix
		if curRel != "" {
			curDB = rootPrefix + "/" + curRel
		}
		entries, err := os.ReadDir(curAbs)
		if err != nil {
			res.errs++
			res.failedPaths = append(res.failedPaths, curDB)
			log.Warn("localscan read dir failed, preserving subtree", "dir", curAbs, "err", err)
			return
		}
		if curRel != "" {
			res.visitedDirs = append(res.visitedDirs, curDB)
		}
		for _, ent := range entries {
			if ctx.Err() != nil {
				return
			}
			rawName := ent.Name()
			if rawName == "" || strings.HasPrefix(rawName, ".") {
				continue
			}
			if skipDirNames[strings.ToLower(rawName)] {
				continue
			}
			childAbs := filepath.Join(curAbs, rawName)
			childRel := rawName
			if curRel != "" {
				childRel = curRel + "/" + rawName
			}
			childDB := rootPrefix + "/" + childRel
			if len(childRel) > maxPathBytes {
				res.errs++
				res.failedPaths = append(res.failedPaths, childDB)
				log.Warn("localscan skipping overlong path", "len", len(childRel))
				continue
			}

			// Check symlinks strictly against realRoot to prevent symlink escape & loops
			isSymlink := ent.Type()&os.ModeSymlink != 0
			var fi os.FileInfo
			var resolved string
			if isSymlink {
				rp, err := filepath.EvalSymlinks(childAbs)
				if err != nil {
					res.errs++
					res.failedPaths = append(res.failedPaths, childDB)
					log.Warn("localscan broken symlink, preserving entry", "path", childAbs, "err", err)
					continue
				}
				rp = filepath.Clean(rp)
				if !storage.WithinDir(realRoot, rp) {
					log.Warn("localscan skipping symlink escaping music_dir", "path", childAbs, "target", rp)
					continue
				}
				fi, err = os.Stat(rp)
				if err != nil {
					res.errs++
					res.failedPaths = append(res.failedPaths, childDB)
					log.Warn("localscan stat symlink target failed, preserving entry", "path", childAbs, "err", err)
					continue
				}
				resolved = rp
			} else {
				var err error
				fi, err = ent.Info()
				if err != nil {
					res.errs++
					res.failedPaths = append(res.failedPaths, childDB)
					log.Warn("localscan stat failed, preserving entry", "path", childAbs, "err", err)
					continue
				}
				resolved = filepath.Join(realRoot, filepath.FromSlash(childRel))
			}

			if fi.IsDir() {
				if visitedDirs[resolved] {
					continue // prevent symlink directory cycle
				}
				visitedDirs[resolved] = true
				walk(childAbs, childRel)
				continue
			}
			if !fi.Mode().IsRegular() {
				continue
			}
			kind, ext := ClassifyExt(rawName)
			if kind == "" {
				continue
			}
			// Guard against unescaped slashes or NULs in raw path
			if strings.ContainsRune(childRel, 0) || strings.ContainsRune(childRel, '\\') {
				res.errs++
				res.failedPaths = append(res.failedPaths, childDB)
				continue
			}
			res.files = append(res.files, &scannedFile{
				rootIdx:   rootIdx,
				relPath:   childDB,
				absPath:   resolved,
				dirRel:    curDB,
				parentCID: localDirCID(curDB),
				name:      SanitizeDisplay(rawName),
				ext:       ext,
				kind:      kind,
				size:      fi.Size(),
				mtimeNs:   fi.ModTime().UnixNano(),
			})
			if kind == "audio" {
				addAudioAncestors(curDB)
			}
		}
	}

	walk(absRoot, "")
	return res
}

func isProtectedPath(dbPath string, prefixes []string) bool {
	for _, p := range prefixes {
		if dbPath == p || strings.HasPrefix(dbPath, p+"/") {
			return true
		}
	}
	return false
}

func hasFailedChild(dirDB string, failed []string) bool {
	prefix := dirDB + "/"
	for _, f := range failed {
		if f == dirDB || strings.HasPrefix(f, prefix) {
			return true
		}
	}
	return false
}

func loadExisting(ctx context.Context, s *store.Store) (*existingState, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT fid, path, size, mtime_ns, kind, COALESCE(sha1,''), present,
		COALESCE(album_id,0),
		scan_state, COALESCE(scan_error,''), COALESCE(duration_ms,0), COALESCE(sample_rate,0), COALESCE(bits,0),
		COALESCE(channels,0), COALESCE(bitrate,0), COALESCE(codec,''),
		COALESCE(tag_title,''), COALESCE(tag_artist,''), COALESCE(tag_album_artist,''), COALESCE(tag_album,''),
		COALESCE(tag_track,0), COALESCE(tag_disc,0), COALESCE(tag_year,0), has_pic, COALESCE(lyrics,''), COALESCE(scanned_at,'')
		FROM files`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	st := &existingState{
		byPath:            map[string]*existingFile{},
		byFID:             map[string]*existingFile{},
		audioByRoot:       map[int]int{},
		audioByDir:        map[string]int{},
		directAudioByDir:  map[string]int{},
		audioSubdirsByDir: map[string]map[string]bool{},
		maxRelDepthByDir:  map[string]int{},
		albumsByID:        map[int64]existingAlbum{},
		albumCIDs:         map[string]bool{},
	}
	for rows.Next() {
		ex := &existingFile{}
		if err := rows.Scan(&ex.fid, &ex.path, &ex.size, &ex.mtimeNs, &ex.kind, &ex.sha1, &ex.present,
			&ex.albumID,
			&ex.scanState, &ex.scanError, &ex.durationMs, &ex.sampleRate, &ex.bits,
			&ex.channels, &ex.bitrate, &ex.codec,
			&ex.tagTitle, &ex.tagArtist, &ex.tagAlbumArtist, &ex.tagAlbum,
			&ex.tagTrack, &ex.tagDisc, &ex.tagYear, &ex.hasPic, &ex.lyrics, &ex.scannedAt); err != nil {
			return nil, err
		}
		st.byPath[ex.path] = ex
		st.byFID[ex.fid] = ex
		if ex.present == 1 && ex.kind == "audio" {
			if idx, ok := rootIndexOf(ex.path); ok {
				st.audioByRoot[idx]++
			}
			// Record audio counts, immediate child dirs, and relative depth for every ancestor directory.
			child := ""
			dir := ex.path
			depth := 0
			for {
				i := strings.LastIndexByte(dir, '/')
				if i < 0 {
					break
				}
				dir = dir[:i]
				st.audioByDir[dir]++
				if depth == 0 {
					st.directAudioByDir[dir]++
				} else {
					subs := st.audioSubdirsByDir[dir]
					if subs == nil {
						subs = map[string]bool{}
						st.audioSubdirsByDir[dir] = subs
					}
					subs[child] = true
				}
				if depth > st.maxRelDepthByDir[dir] {
					st.maxRelDepthByDir[dir] = depth
				}
				child = dir
				depth++
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	arows, err := s.DB.QueryContext(ctx, `SELECT id, folder_cid, title, COALESCE(kind,'album') FROM albums WHERE folder_cid IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	defer arows.Close()
	for arows.Next() {
		var a existingAlbum
		if err := arows.Scan(&a.id, &a.folderCID, &a.title, &a.kind); err != nil {
			return nil, err
		}
		st.albumsByID[a.id] = a
		st.albumCIDs[a.folderCID] = true
	}
	return st, arows.Err()
}

func copyProbed(f *scannedFile, ex *existingFile) {
	f.scanState = ex.scanState
	f.probeErr = ex.scanError
	f.durationMs = ex.durationMs
	f.sampleRate = ex.sampleRate
	f.bits = ex.bits
	f.channels = ex.channels
	f.bitrate = ex.bitrate
	f.codec = ex.codec
	f.tagTitle = ex.tagTitle
	f.tagArtist = ex.tagArtist
	f.tagAlbArt = ex.tagAlbumArtist
	f.tagAlbum = ex.tagAlbum
	f.tagTrack = ex.tagTrack
	f.tagDisc = ex.tagDisc
	f.tagYear = ex.tagYear
	f.hasPic = ex.hasPic
	f.lyrics = ex.lyrics
	f.scannedAt = ex.scannedAt
}

// fingerprint computes a fast content hash for move/rename detection:
// full SHA-1 for files <= 256 KiB; otherwise SHA-1 of head 64 KiB + middle 64 KiB + tail 64 KiB + size.
func fingerprint(p string, size int64) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha1.New()
	var sb [8]byte
	binary.BigEndian.PutUint64(sb[:], uint64(size))
	h.Write(sb[:])
	if size <= 4*chunkBytes {
		if _, err := io.Copy(h, f); err != nil {
			return "", err
		}
		return hex.EncodeToString(h.Sum(nil)), nil
	}
	buf := make([]byte, chunkBytes)
	offsets := []int64{0, (size - chunkBytes) / 2, size - chunkBytes}
	for _, off := range offsets {
		n, err := f.ReadAt(buf, off)
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		h.Write(buf[:n])
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// allocFID generates a deterministic positive decimal integer string (<= 2^53-1)
// so it stays compatible with numeric ID expectations (e.g. MV cover & Subsonic vi-<fid>).
func allocFID(rel string, used map[string]bool) string {
	for nonce := 0; ; nonce++ {
		input := rel
		if nonce > 0 {
			input = fmt.Sprintf("%s#%d", rel, nonce)
		}
		sum := sha1.Sum([]byte("local:fid:" + input))
		v := binary.BigEndian.Uint64(sum[:8]) & ((1 << 52) - 1)
		v += 1_000_000_000_000 // guarantee >= 13 digits and > 0
		id := strconv.FormatUint(v, 10)
		if !used[id] {
			return id
		}
	}
}

func localDirCID(dirRel string) string {
	sum := sha1.Sum([]byte("local:dir:" + dirRel))
	return "ld:" + hex.EncodeToString(sum[:12])
}

func localAlbumCID(kind, artist, title, dirKey string) string {
	var k string
	if kind == "compilation" || strings.TrimSpace(artist) == "" {
		k = kind + "\x00dir:" + strings.ToLower(strings.TrimSpace(dirKey)) + "\x00" + strings.ToLower(strings.TrimSpace(title))
	} else {
		k = kind + "\x00" + strings.ToLower(strings.TrimSpace(artist)) + "\x00" + strings.ToLower(strings.TrimSpace(title))
	}
	sum := sha1.Sum([]byte("local:alb:" + k))
	return "la:" + hex.EncodeToString(sum[:12])
}

func rootIndexOf(rel string) (int, bool) {
	s, _, ok := strings.Cut(rel, "/")
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	return n, err == nil && n >= 0
}

// inferDirMeta extracts albumDirKey, dirArtist, dirAlbum and discLabel from f.dirRel.
func inferDirMeta(f *scannedFile) {
	_, subDir, ok := strings.Cut(f.dirRel, "/")
	if !ok || subDir == "" {
		return // root-level file
	}
	rawSegs := strings.Split(subDir, "/")
	segs := make([]string, len(rawSegs))
	for i, s := range rawSegs {
		segs[i] = SanitizeDisplay(s)
	}
	// Strip trailing disc directory (CD1, Disc 2, Vol.1, 碟1) when nested inside an album dir.
	if len(segs) >= 2 && reDiscDir.MatchString(segs[len(segs)-1]) {
		f.discLabel = segs[len(segs)-1]
		segs = segs[:len(segs)-1]
	}
	f.albumDirKey = strconv.Itoa(f.rootIdx) + "/" + strings.Join(segs, "/")
	if len(segs) >= 2 {
		f.dirArtist = strings.TrimSpace(segs[len(segs)-2])
		f.dirAlbum = strings.TrimSpace(segs[len(segs)-1])
	} else if len(segs) == 1 {
		if a, b, ok := splitArtistTitle(segs[0]); ok {
			f.dirArtist, f.dirAlbum = a, b
		} else {
			f.dirAlbum = strings.TrimSpace(segs[0])
		}
	}
}

func resolveAlbumArtist(files []*scannedFile, dirKey string) (compilation bool, albumArtist string) {
	albArtists := map[string]int{}
	albArtistCanon := map[string]string{}
	trackArtists := map[string]int{}
	trackArtistCanon := map[string]string{}
	dirArtist := ""
	for _, f := range files {
		if f.compilation {
			compilation = true
		}
		if dirArtist == "" && f.dirArtist != "" {
			dirArtist = f.dirArtist
		}
		if f.tagAlbArt != "" {
			if isVA(f.tagAlbArt) {
				compilation = true
			} else {
				k := strings.ToLower(f.tagAlbArt)
				albArtists[k]++
				if albArtistCanon[k] == "" {
					albArtistCanon[k] = f.tagAlbArt
				}
			}
		}
		ta := f.tagArtist
		if ta == "" {
			if a, _, ok := splitArtistTitle(stripLeadingTrack(stem(f.name))); ok {
				ta = a
			}
		}
		if ta != "" && !isVA(ta) {
			k := strings.ToLower(ta)
			trackArtists[k]++
			if trackArtistCanon[k] == "" {
				trackArtistCanon[k] = ta
			}
		}
	}
	// Explicit non-VA album_artist tag wins unless compilation flag is explicitly set.
	if !compilation && len(albArtists) > 0 {
		best := topKey(albArtists)
		return false, albArtistCanon[best]
	}
	if compilation {
		return true, ""
	}
	if dirArtist != "" && isVA(dirArtist) {
		return true, ""
	}
	// If >= 3 distinct track artists with no single artist owning >= 80%, treat as compilation.
	if len(trackArtists) >= 3 {
		best := topKey(trackArtists)
		if trackArtists[best]*5 < len(files)*4 {
			return true, ""
		}
	}
	if len(trackArtists) > 0 {
		best := topKey(trackArtists)
		return false, trackArtistCanon[best]
	}
	if dirArtist != "" && !isVA(dirArtist) {
		return false, dirArtist
	}
	_ = dirKey
	return false, ""
}

func resolveTrackArtist(f *scannedFile, albumArtist string, comp bool) string {
	if f.tagArtist != "" && !isVA(f.tagArtist) {
		return f.tagArtist
	}
	if a, _, ok := splitArtistTitle(stripLeadingTrack(stem(f.name))); ok && !isVA(a) {
		return a
	}
	if !comp {
		if albumArtist != "" {
			return albumArtist
		}
		if f.tagAlbArt != "" && !isVA(f.tagAlbArt) {
			return f.tagAlbArt
		}
		if f.dirArtist != "" && !isVA(f.dirArtist) {
			return f.dirArtist
		}
	}
	return ""
}

func resolveAlbumYear(files []*scannedFile, dirPath string) int {
	counts := map[int]int{}
	for _, f := range files {
		if f.tagYear >= 1900 && f.tagYear <= 2100 {
			counts[f.tagYear]++
		}
	}
	if len(counts) > 0 {
		bestY, bestN := 0, 0
		for y, n := range counts {
			if n > bestN || (n == bestN && y < bestY) {
				bestY, bestN = y, n
			}
		}
		return bestY
	}
	if m := reYearDir.FindStringSubmatch(path.Base(dirPath)); m != nil {
		if y, err := strconv.Atoi(m[1]); err == nil && y >= 1900 && y <= 2100 {
			return y
		}
	}
	return 0
}

func resolveAlbumFormat(files []*scannedFile) string {
	counts := map[string]int{}
	for _, f := range files {
		ext := strings.ToUpper(f.ext)
		if ext == "DSF" || ext == "DFF" {
			ext = "DSD"
		}
		counts[ext]++
	}
	return topKey(counts)
}

func pickCover(ab *albumBuild, imagesByDir, imagesByParent map[string][]*scannedFile) string {
	seen := map[string]bool{}
	var cands []*scannedFile
	for dk := range ab.dirKeys {
		for _, img := range imagesByDir[dk] {
			if !seen[img.fid] {
				seen[img.fid] = true
				cands = append(cands, img)
			}
		}
	}
	for pc := range ab.parentCIDs {
		for _, img := range imagesByParent[pc] {
			if !seen[img.fid] {
				seen[img.fid] = true
				cands = append(cands, img)
			}
		}
	}
	if len(cands) == 0 {
		return ""
	}
	score := func(f *scannedFile) int {
		st := strings.ToLower(strings.TrimSpace(stem(f.name)))
		if sc, ok := coverNames[st]; ok {
			return sc
		}
		if strings.Contains(st, "cover") || strings.Contains(st, "front") || strings.Contains(st, "folder") {
			return 50
		}
		return 10
	}
	sort.Slice(cands, func(i, j int) bool {
		si, sj := score(cands[i]), score(cands[j])
		if si != sj {
			return si > sj
		}
		if cands[i].size != cands[j].size {
			return cands[i].size > cands[j].size
		}
		return cands[i].relPath < cands[j].relPath
	})
	return cands[0].fid
}

func matchCueAudio(refName, cueName string, singleFile bool, audios []*scannedFile) *scannedFile {
	stemOf := func(s string) string { return strings.ToLower(strings.TrimSuffix(s, path.Ext(s))) }
	base := path.Base(strings.ReplaceAll(refName, `\`, "/"))
	for _, a := range audios {
		if strings.EqualFold(a.name, base) {
			return a
		}
	}
	for _, a := range audios {
		if stemOf(a.name) == stemOf(base) {
			return a
		}
	}
	if singleFile {
		cueStem := stemOf(cueName)
		for _, a := range audios {
			if stemOf(a.name) == cueStem {
				return a
			}
		}
		if len(audios) == 1 {
			return audios[0]
		}
	}
	return nil
}

func readSmallFile(p string, limit int64) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit))
}

func isVA(s string) bool {
	return vaNames[strings.ToLower(strings.TrimSpace(s))]
}

func cleanTag(s string) string {
	s = strings.TrimSpace(SanitizeDisplay(s))
	if s == "" || reJunkTag.MatchString(s) {
		return ""
	}
	return reMultiSpc.ReplaceAllString(s, " ")
}

func stem(name string) string {
	return strings.TrimSuffix(name, path.Ext(name))
}

func stripLeadingTrack(s string) string {
	if m := reTrackNo.FindStringSubmatch(s); m != nil {
		if n, _ := strconv.Atoi(m[1]); n > 0 && n <= 199 {
			return strings.TrimSpace(m[2])
		}
	}
	return strings.TrimSpace(s)
}

func splitArtistTitle(s string) (artist, title string, ok bool) {
	for _, sep := range []string{" - ", " – ", " — "} {
		a, b, found := strings.Cut(s, sep)
		if found {
			a, b = strings.TrimSpace(a), strings.TrimSpace(b)
			if a != "" && b != "" {
				return a, b, true
			}
		}
	}
	return "", "", false
}

func topKey(m map[string]int) string {
	bestK, bestV := "", 0
	for k, v := range m {
		if v > bestV || (v == bestV && k < bestK) {
			bestK, bestV = k, v
		}
	}
	return bestK
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func trimErr(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
