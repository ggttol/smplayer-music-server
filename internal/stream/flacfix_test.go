package stream

import (
	"bytes"
	"io"
	"testing"
	"testing/iotest"
)

func block(typ byte, last bool, n int) []byte {
	h := typ
	if last {
		h |= 0x80
	}
	return append([]byte{h, byte(n >> 16), byte(n >> 8), byte(n)}, make([]byte, n)...)
}

func TestFlacFixTurnsPicturesIntoPadding(t *testing.T) {
	var f []byte
	f = append(f, "fLaC"...)
	f = append(f, block(0, false, 34)...)
	picAt := len(f)
	f = append(f, block(6, false, 32)...)
	f = append(f, block(4, false, 208)...)
	pic2At := len(f)
	f = append(f, block(6, true, 5000)...)
	audio := len(f)
	f = append(f, 0xff, 0xf8, 0x06, 0x06) // frame sync; 0x06 must survive
	// one byte at a time: headers split across reads
	out, err := io.ReadAll(newFlacFix(iotest.OneByteReader(bytes.NewReader(f)), "k1", 0))
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != len(f) || out[picAt] != flacPadding || out[pic2At] != 0x80|flacPadding {
		t.Fatalf("pictures not patched: %x %x", out[picAt], out[pic2At])
	}
	if !bytes.Equal(out[audio:], f[audio:]) || !bytes.Equal(out[:picAt], f[:picAt]) {
		t.Fatal("bytes outside block headers changed")
	}
	// a later range starting inside the metadata gets the remembered patch
	start := int64(picAt - 10)
	out2, _ := io.ReadAll(newFlacFix(bytes.NewReader(f[start:]), "k1", start))
	if out2[picAt-int(start)] != flacPadding {
		t.Fatal("range response not patched")
	}
	// not FLAC (ID3 first): untouched
	id3 := append([]byte("ID3"), f...)
	out3, _ := io.ReadAll(newFlacFix(bytes.NewReader(id3), "k2", 0))
	if !bytes.Equal(out3, id3) {
		t.Fatal("non-FLAC stream modified")
	}
}
