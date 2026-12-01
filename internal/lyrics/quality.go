package lyrics

import (
	"regexp"
	"strconv"
	"strings"
)

// Grades Check gives lyrics.
const (
	Rejected = 0
	Plain    = 1 // text without timestamps
	Synced   = 2
)

// Lines that are not lyrics: lyric sites' watermarks, ads, contact numbers,
// copyright notices.
var reJunk = regexp.MustCompile(`(?i)qq音乐|酷狗|酷我|网易云|虾米|千千静听|歌词千寻|天天动听|lrc\s*(by|制作|编辑)|歌词(制作|编辑|整理|来自|提供|由)|翻译由.{0,10}提供|www\.|https?://|\.com\b|qq\s*[:：]?\s*\d{5,}|qq群|(微信|微博)\s*[:：]|本歌词|未经.{0,12}许可|仅供.{0,8}(学习|交流|试听)|lrc歌词网|歌词网`)

// Credit lines ("作词 : 小美", "编曲：杜自持"); NetEase often lists them twice.
var reCreditLine = regexp.MustCompile(`^\s*(作词|作曲|编曲|制作人|监制|词|曲|lyrics|composer|arranger|producer)\s*[:：]\s*(.+)$`)

var reTag = regexp.MustCompile(`^\[[a-zA-Z#]+:[^\]]*\]$`) // [ti:…], [la:yue], [offset:…]

// Check cleans lyrics and grades them for a track lasting duration seconds
// (0 unknown): junk lines and repeated credits removed, then Synced, Plain,
// or Rejected with the reason (garbled, too short, instrumental, timed for a
// longer or much shorter recording).
func Check(lrc string, duration float64) (string, int, string) {
	lrc = strings.TrimSpace(strings.ReplaceAll(lrc, "\r", ""))
	if lrc == "" {
		return "", Rejected, "空"
	}
	if strings.Count(lrc, "�") >= 3 || strings.Contains(lrc, "锟斤拷") {
		return "", Rejected, "乱码"
	}
	var out []string
	seen := map[string]bool{}
	prev := ""
	texts, last, stamped, nonzero := 0, 0.0, 0, false
	for _, line := range strings.Split(lrc, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if reTag.MatchString(line) {
			out = append(out, line)
			continue
		}
		stamps := reLRCStamp.FindAllStringSubmatch(line, -1)
		text := strings.TrimSpace(reLRCStamp.ReplaceAllString(line, ""))
		if text != "" && reJunk.MatchString(text) {
			continue
		}
		if m := reCreditLine.FindStringSubmatch(text); m != nil {
			k := normalize(m[1]) + "|" + normalize(m[2])
			if seen[k] {
				continue
			}
			seen[k] = true
		} else if text != "" {
			texts++
		}
		if line == prev {
			continue
		}
		prev = line
		for _, s := range stamps {
			mm, _ := strconv.Atoi(s[1])
			ss, _ := strconv.Atoi(s[2])
			t := float64(mm*60 + ss)
			if s[3] != "" {
				f, _ := strconv.ParseFloat("0."+s[3], 64)
				t += f
			}
			stamped++
			nonzero = nonzero || t > 0
			last = max(last, t)
		}
		out = append(out, line)
	}
	if texts <= 3 && strings.Contains(lrc, "纯音乐") {
		return "", Rejected, "纯音乐"
	}
	if texts < 3 {
		return "", Rejected, "太短"
	}
	clean := strings.Join(out, "\n")
	if stamped < 2 || !nonzero {
		// no timing, or every line at 00:00: keep the words
		return strings.TrimSpace(reLRCStamp.ReplaceAllString(clean, "")), Plain, ""
	}
	if duration > 0 {
		if last > duration+15 {
			return "", Rejected, "时间轴比歌长"
		}
		if duration > 120 && last < duration*0.3 {
			return "", Rejected, "时间轴只到开头"
		}
	}
	return clean, Synced, ""
}
