package lyrics

import "smplayer/internal/t2s"

// Simplified shows Chinese lyrics in simplified characters, like the titles
// (catalog import). Japanese and Korean lyrics stay as they are.
func Simplified(lrc string) string {
	if !isChinese(lrc) {
		return lrc
	}
	return t2s.Convert(lrc)
}
