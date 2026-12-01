package stream

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"smplayer/internal/storage"
)

// Tags are written into a downloaded file.
type Tags struct {
	Title, Artist, Album, AlbumArtist string
	Year, Disc, Track                 int
}

// Filename is "Artist - Title.ext" with characters Windows rejects replaced.
func (t Tags) Filename(ext string) string {
	n := t.Title
	if t.Artist != "" {
		n = t.Artist + " - " + n
	}
	n = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`\/:*?"<>|`, r) || r < 32 {
			return '_'
		}
		return r
	}, n)
	return strings.TrimSpace(n) + "." + ext
}

func attachment(w http.ResponseWriter, name string) {
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
}

// Download sends src as a file to keep. A whole file the browser can play
// goes out untouched (it carries its own tags). Anything that has to be cut
// or converted is finished first (so the FLAC header holds the length), then
// copied once more with tags and cover; no re-encoding for that step.
func (s *Streamer) Download(w http.ResponseWriter, r *http.Request, src Source, t Tags, cover string) {
	p := choose(src, QOrig)
	if p.direct {
		f, err := s.Src.OpenLocal(src.Path)
		if err == nil {
			defer f.Close()
			attachment(w, t.Filename(strings.ToLower(src.Ext)))
			w.Header().Set("Cache-Control", "private, no-store")
			s.serveLocal(w, r, f, src, p.mime, false)
			return
		}
		if !errors.Is(err, storage.ErrRemote) {
			if errors.Is(err, os.ErrNotExist) || errors.Is(err, storage.ErrPathEscape) {
				http.Error(w, "not found", http.StatusNotFound)
			} else {
				http.Error(w, "storage error", http.StatusBadGateway)
			}
			return
		}
		attachment(w, t.Filename(strings.ToLower(src.Ext)))
		s.proxy(w, r, src, p.mime)
		return
	}
	final := s.cachePath(src.Key, QOrig, p.ext)
	if !fileExists(final) {
		j := s.start(src.Key, src, p, final)
		select {
		case <-j.done:
		case <-r.Context().Done():
			return
		case <-time.After(10 * time.Minute):
			http.Error(w, "transcode timeout", http.StatusGatewayTimeout)
			return
		}
		if j.err != nil {
			http.Error(w, "transcode failed", http.StatusBadGateway)
			return
		}
	}
	out, err := s.tagged(r, final, p.ext, t, cover)
	if err != nil {
		if s.Log != nil {
			s.Log.Warn("download tags", "key", src.Key, "err", err)
		}
		out = final // still worth sending without tags
	} else {
		defer os.Remove(out)
	}
	f, err := os.Open(out)
	if err != nil {
		http.Error(w, "download failed", 500)
		return
	}
	defer f.Close()
	fi, _ := f.Stat()
	attachment(w, t.Filename(p.ext))
	w.Header().Set("Content-Type", p.mime)
	w.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, "", fi.ModTime(), f)
}

// tagged writes a copy of in with tags (and the cover as attached picture).
func (s *Streamer) tagged(r *http.Request, in, ext string, t Tags, cover string) (string, error) {
	dir := filepath.Join(s.Dir, "dl")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	b := make([]byte, 8)
	rand.Read(b)
	out := filepath.Join(dir, hex.EncodeToString(b)+"."+ext)
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-i", in}
	if cover != "" {
		args = append(args, "-i", cover, "-map", "0:a", "-map", "1:v", "-c:v", "copy", "-disposition:v", "attached_pic",
			"-metadata:s:v", "title=Cover", "-metadata:s:v", "comment=Cover (front)")
	} else {
		args = append(args, "-map", "0:a")
	}
	args = append(args, "-c:a", "copy", "-map_metadata", "-1")
	meta := func(k, v string) {
		if v != "" && v != "0" {
			args = append(args, "-metadata", k+"="+v)
		}
	}
	meta("title", t.Title)
	meta("artist", t.Artist)
	meta("album", t.Album)
	meta("album_artist", t.AlbumArtist)
	meta("date", strconv.Itoa(t.Year))
	meta("track", strconv.Itoa(t.Track))
	meta("disc", strconv.Itoa(t.Disc))
	if ext == "mp3" {
		args = append(args, "-id3v2_version", "3")
	}
	args = append(args, "-y", out)
	cmd := exec.CommandContext(r.Context(), s.FFmpeg, args...)
	var stderr strings.Builder
	cmd.Stderr = &limitWriter{w: &stderr, n: 4096}
	if err := cmd.Run(); err != nil {
		os.Remove(out)
		return "", fmt.Errorf("ffmpeg: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}
