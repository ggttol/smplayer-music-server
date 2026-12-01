package stream

import (
	"fmt"
	"io"
	"sync"
	"time"
)

// Some FLAC rips carry a broken embedded-picture block (e.g. a 32-byte
// PICTURE with no image). Safari skips it, but Chrome's demuxer refuses the
// whole file ("FFmpegDemuxer: open context failed"). Pictures are useless to
// a player (covers come from the art endpoint), so the proxy turns every
// PICTURE block into a PADDING block of the same length: one byte per block
// changes, sizes and offsets stay put, Range requests stay consistent.

const (
	flacPicture = 6
	flacPadding = 1
)

// picOffsets remembers, per track, where the PICTURE block headers are, so a
// response that starts past offset 0 (a later Range) gets the same patch.
var picOffsets sync.Map // track key -> []int64

type flacFix struct {
	r     io.Reader
	key   string
	pos   int64 // absolute offset of the next byte read
	parse bool  // walking the metadata from offset 0
	known []int64

	next  int64 // absolute offset of the next block header
	hdr   [4]byte
	found []int64
	done  bool
}

// newFlacFix wraps body, which starts at absolute offset start of the file.
func newFlacFix(body io.Reader, key string, start int64) io.Reader {
	f := &flacFix{r: body, key: key, pos: start, next: 4}
	if start == 0 {
		f.parse = true
	} else if v, ok := picOffsets.Load(key); ok {
		f.known = v.([]int64)
	} else {
		return body
	}
	return f
}

func patchType(b byte) byte { return b&0x80 | flacPadding }

func (f *flacFix) Read(p []byte) (int, error) {
	n, err := f.r.Read(p)
	base := f.pos
	f.pos += int64(n)
	if f.parse && !f.done {
		f.walk(p[:n], base)
	}
	for _, off := range f.known {
		if off >= base && off < base+int64(n) && p[off-base]&0x7f == flacPicture {
			p[off-base] = patchType(p[off-base])
		}
	}
	return n, err
}

func (f *flacFix) walk(p []byte, base int64) {
	for i := 0; i < len(p) && !f.done; {
		a := base + int64(i)
		switch {
		case a < 4: // "fLaC"
			if p[i] != "fLaC"[a] {
				f.done = true // ID3 in front or not FLAC at all: leave it alone
				return
			}
			i++
		case a < f.next:
			i += int(min(f.next-a, int64(len(p)-i)))
		default: // inside a 4-byte block header
			k := a - f.next
			b := p[i]
			f.hdr[k] = b
			if k == 0 && b&0x7f == flacPicture {
				p[i] = patchType(b)
				f.found = append(f.found, a)
			}
			if k == 3 {
				ln := int64(f.hdr[1])<<16 | int64(f.hdr[2])<<8 | int64(f.hdr[3])
				f.next += 4 + ln
				if f.hdr[0]&0x80 != 0 {
					f.done = true
					if len(f.found) > 0 {
						picOffsets.Store(f.key, f.found)
					}
				}
			}
			i++
		}
	}
}

// flacFixSeeker wraps an io.ReadSeeker (local FLAC file) so http.ServeContent
// gets exact Range support while any embedded PICTURE metadata blocks are
// patched into PADDING blocks on the fly.
type flacFixSeeker struct {
	rs    io.ReadSeeker
	key   string
	pos   int64
	known []int64
}

func newFlacFixSeeker(rs io.ReadSeeker, key string, size int64, modTime time.Time) io.ReadSeeker {
	cacheKey := fmt.Sprintf("local:%s|%d|%d", key, size, modTime.UnixNano())
	var known []int64
	if v, ok := picOffsets.Load(cacheKey); ok {
		known = v.([]int64)
	} else {
		// Inspect the FLAC metadata headers once (usually a few KB at the start)
		// to find any PICTURE blocks, then rewind to 0.
		known = scanFlacPictures(rs)
		picOffsets.Store(cacheKey, known)
		rs.Seek(0, io.SeekStart)
	}
	if len(known) == 0 {
		return rs
	}
	return &flacFixSeeker{rs: rs, key: cacheKey, known: known}
}

func scanFlacPictures(rs io.ReadSeeker) []int64 {
	var magic [4]byte
	if _, err := io.ReadFull(rs, magic[:]); err != nil || string(magic[:]) != "fLaC" {
		return nil
	}
	var found []int64
	off := int64(4)
	var hdr [4]byte
	for i := 0; i < 128; i++ {
		if _, err := io.ReadFull(rs, hdr[:]); err != nil {
			break
		}
		if hdr[0]&0x7f == flacPicture {
			found = append(found, off)
		}
		ln := int64(hdr[1])<<16 | int64(hdr[2])<<8 | int64(hdr[3])
		if hdr[0]&0x80 != 0 {
			break
		}
		off += 4 + ln
		if _, err := rs.Seek(off, io.SeekStart); err != nil {
			break
		}
	}
	return found
}

func (f *flacFixSeeker) Read(p []byte) (int, error) {
	n, err := f.rs.Read(p)
	base := f.pos
	f.pos += int64(n)
	for _, off := range f.known {
		if off >= base && off < base+int64(n) && p[off-base]&0x7f == flacPicture {
			p[off-base] = patchType(p[off-base])
		}
	}
	return n, err
}

func (f *flacFixSeeker) Seek(offset int64, whence int) (int64, error) {
	pos, err := f.rs.Seek(offset, whence)
	if err == nil {
		f.pos = pos
	}
	return pos, err
}
