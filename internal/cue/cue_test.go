package cue

import (
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

const sheet = `REM GENRE Pop
PERFORMER "周华健"
TITLE "爱相随"
FILE "周华健.-.[爱相随](1995)[WAV].wav" WAVE
  TRACK 01 AUDIO
    TITLE "爱相随"
    PERFORMER "周华健"
    INDEX 01 00:00:00
  TRACK 02 AUDIO
    TITLE "让我欢喜让我忧"
    INDEX 00 04:10:50
    INDEX 01 04:12:00
  TRACK 03 AUDIO
    TITLE "花心"
    INDEX 01 08:30:37
`

func TestParseGBK(t *testing.T) {
	raw, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(sheet))
	if err != nil {
		t.Fatal(err)
	}
	sh, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if sh.Encoding != "gb18030" || sh.Title != "爱相随" || sh.Performer != "周华健" {
		t.Fatalf("header: %+v", sh)
	}
	if len(sh.Files) != 1 || sh.Files[0].Name != "周华健.-.[爱相随](1995)[WAV].wav" {
		t.Fatalf("files: %+v", sh.Files)
	}
	tr := sh.Files[0].Tracks
	if len(tr) != 3 || tr[1].Title != "让我欢喜让我忧" || tr[1].StartMs != 4*60000+12000 {
		t.Fatalf("tracks: %+v", tr)
	}
	if tr[2].StartMs != 8*60000+30000+37*1000/75 {
		t.Fatalf("msf: %d", tr[2].StartMs)
	}
}

func TestParseUTF8BOMAndUnquotedFile(t *testing.T) {
	raw := append([]byte{0xEF, 0xBB, 0xBF}, []byte("FILE CDImage.ape WAVE\nTRACK 01 AUDIO\nTITLE A\nINDEX 01 00:00:00\nTRACK 02 AUDIO\nINDEX 01 01:00:00\n")...)
	sh, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if sh.Files[0].Name != "CDImage.ape" || len(sh.Files[0].Tracks) != 2 {
		t.Fatalf("%+v", sh)
	}
}

func TestParseMultiFile(t *testing.T) {
	src := "FILE \"01.flac\" WAVE\nTRACK 01 AUDIO\nINDEX 01 00:00:00\nFILE \"02.flac\" WAVE\nTRACK 02 AUDIO\nINDEX 01 00:00:00\n"
	sh, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if len(sh.Files) != 2 || len(sh.Files[1].Tracks) != 1 {
		t.Fatalf("%+v", sh)
	}
}

func TestParseEmpty(t *testing.T) {
	if _, err := Parse([]byte("REM nothing\n")); err == nil {
		t.Fatal("expected error")
	}
}
