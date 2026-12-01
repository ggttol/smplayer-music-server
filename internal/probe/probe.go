// Package probe extracts audio stream properties and metadata tags using
// ffprobe. It is shared by the background audio scanner (CD2 mode) and the
// local directory scanner.
package probe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Info holds the extracted stream properties and tags of one audio file.
type Info struct {
	DurationMs  int64
	SampleRate  int
	Bits        int
	Channels    int
	Bitrate     int
	Codec       string
	Title       string
	Artist      string
	AlbumArtist string
	Album       string
	Track       int
	Disc        int
	Year        int
	Compilation bool
	HasPic      bool
	// HasAudio reports whether at least one audio stream was found.
	HasAudio bool
	Lyrics   string
}

type rawProbe struct {
	Streams []struct {
		CodecType     string            `json:"codec_type"`
		CodecName     string            `json:"codec_name"`
		SampleRate    string            `json:"sample_rate"`
		Channels      int               `json:"channels"`
		BitsPerRaw    string            `json:"bits_per_raw_sample"`
		BitsPerSample int               `json:"bits_per_sample"`
		Duration      string            `json:"duration"`
		Disposition   map[string]int    `json:"disposition"`
		Tags          map[string]string `json:"tags"`
	} `json:"streams"`
	Format struct {
		Duration string            `json:"duration"`
		BitRate  string            `json:"bit_rate"`
		Tags     map[string]string `json:"tags"`
	} `json:"format"`
}

// Audio runs ffprobe on target (a local file path or HTTP URL) and parses its
// audio stream info and metadata tags. label is used in error messages instead
// of target (so URLs containing tokens are never leaked).
func Audio(ctx context.Context, ffprobeBin, target, ext, label string) (*Info, error) {
	if ffprobeBin == "" {
		ffprobeBin = "ffprobe"
	}
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	args := []string{"-v", "error"}
	if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
		args = append(args, "-rw_timeout", "30000000")
	}
	args = append(args, "-print_format", "json", "-show_format", "-show_streams",
		"-probesize", "1000000", "-analyzeduration", "1000000", target)
	out, err := exec.CommandContext(cctx, ffprobeBin, args...).Output()
	if err != nil {
		if cctx.Err() == context.DeadlineExceeded {
			return nil, fmt.Errorf("ffprobe: timed out reading %s", label)
		}
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			msg := strings.ReplaceAll(strings.TrimSpace(string(ee.Stderr)), target, label)
			return nil, fmt.Errorf("ffprobe: %s", trim(msg, 300))
		}
		return nil, err
	}
	var p rawProbe
	if err := json.Unmarshal(out, &p); err != nil {
		return nil, err
	}
	return parse(&p, ext)
}

func parse(p *rawProbe, ext string) (*Info, error) {
	var info Info
	var dur float64
	tags := map[string]string{}
	for k, v := range p.Format.Tags {
		tags[k] = v
	}
	hasAudio := false
	for _, s := range p.Streams {
		switch s.CodecType {
		case "audio":
			if hasAudio {
				continue
			}
			hasAudio = true
			info.Codec = s.CodecName
			info.SampleRate, _ = strconv.Atoi(s.SampleRate)
			info.Channels = s.Channels
			info.Bits, _ = strconv.Atoi(s.BitsPerRaw)
			if info.Bits == 0 {
				info.Bits = s.BitsPerSample
			}
			if d, err := strconv.ParseFloat(s.Duration, 64); err == nil {
				dur = d
			}
			for k, v := range s.Tags {
				if _, ok := tags[k]; !ok {
					tags[k] = v
				}
			}
		case "video":
			if s.Disposition["attached_pic"] == 1 {
				info.HasPic = true
			}
		}
	}
	info.HasAudio = hasAudio
	if d, err := strconv.ParseFloat(p.Format.Duration, 64); err == nil && d > 0 {
		dur = d
	}
	info.DurationMs = int64(dur * 1000)
	info.Bitrate, _ = strconv.Atoi(p.Format.BitRate)
	if strings.EqualFold(ext, "dsf") || strings.EqualFold(ext, "dff") {
		info.Bits = 1
	}
	info.Title = tag(tags, "title", "TIT2")
	info.Artist = tag(tags, "artist", "TPE1")
	info.AlbumArtist = tag(tags, "album_artist", "albumartist", "TPE2", "aART")
	info.Album = tag(tags, "album", "TALB")
	info.Track = leadingInt(tag(tags, "track", "tracknumber", "TRCK"))
	info.Disc = leadingInt(tag(tags, "disc", "discnumber", "TPOS"))
	info.Year = leadingInt(tag(tags, "date", "year", "TYER", "TDRC", "originaldate"))
	comp := strings.ToLower(tag(tags, "compilation", "TCMP", "cpil"))
	info.Compilation = comp == "1" || comp == "true" || comp == "yes"
	info.Lyrics = tag(tags, "LYRICS", "UNSYNCEDLYRICS", "lyrics-eng", "lyrics-chi", "lyrics-XXX", "USLT")
	return &info, nil
}

func tag(m map[string]string, keys ...string) string {
	for _, k := range keys {
		for mk, v := range m {
			if strings.EqualFold(mk, k) && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
	}
	return ""
}

func leadingInt(s string) int {
	s = strings.TrimSpace(s)
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	n, _ := strconv.Atoi(s[:end])
	return n
}

func trim(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
