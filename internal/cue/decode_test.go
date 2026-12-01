package cue

import (
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

// GBK Cyrillic reads as Chinese characters in Big5: the sheet must still be GBK.
func TestDecodeGBKWithCyrillic(t *testing.T) {
	src := "PERFORMER \"朴树\"\nTITLE \"猎户星座 [首版]\"\nTITLE \"清白之年\"\nTITLE \"在木星\"\nTITLE \"好好地\"\nTITLE \"Baby，До свидания\"\nTITLE \"平凡之路\"\n"
	raw, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if got, enc := Decode(raw); enc != "gb18030" || got != src {
		t.Fatalf("%s: %q", enc, got)
	}
}

func TestDecodeBig5(t *testing.T) {
	src := "PERFORMER \"鄧麗君\"\nTITLE \"淡淡幽情\"\nTITLE \"獨上西樓\"\nTITLE \"但願人長久\"\nTITLE \"幾多愁\"\nTITLE \"芳草無情\"\nTITLE \"清夜悠悠\"\nTITLE \"有誰知我此時情\"\nTITLE \"胭脂淚\"\nTITLE \"萬葉千聲\"\nTITLE \"人約黃昏後\"\nTITLE \"相看淚眼\"\nTITLE \"欲說還休\"\nTITLE \"思君\"\n"
	raw, err := traditionalchinese.Big5.NewEncoder().Bytes([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if got, enc := Decode(raw); enc != "big5" || got != src {
		t.Fatalf("%s: %q", enc, got)
	}
}

func TestDecodeLatin1(t *testing.T) {
	raw := []byte("PERFORMER \"Sergiu Celibidache & M\xfcnchner Philharmoniker\"\nTITLE \"Andr\xe9\"\n")
	if got, enc := Decode(raw); enc != "windows-1252" || got != "PERFORMER \"Sergiu Celibidache & Münchner Philharmoniker\"\nTITLE \"André\"\n" {
		t.Fatalf("%s: %q", enc, got)
	}
}

// short, and every second byte happens to be high: still Big5
func TestDecodeShortBig5(t *testing.T) {
	src := "TITLE \"輪迴\"\nPERFORMER \"雨果\"\n"
	raw, _ := traditionalchinese.Big5.NewEncoder().Bytes([]byte(src))
	if got, enc := Decode(raw); enc != "big5" || got != src {
		t.Fatalf("%s: %q", enc, got)
	}
}
