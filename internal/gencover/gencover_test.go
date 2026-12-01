package gencover

import (
	"os"
	"testing"
)

func TestRenderSamples(t *testing.T) {
	dir := os.Getenv("GENCOVER_OUT")
	samples := []Album{
		{Title: "最爱粤语精选", Artist: "张学友", Kind: "album", Year: 1996},
		{Title: "下集 - 二十年精选 - 永远的橄榄树 - 下", Artist: "齐豫", Kind: "album", Format: "DSD"},
		{Title: "滨崎步 A BEST -15th Anniversary Edition", Artist: "浜崎あゆみ", Kind: "album", Year: 2016, Format: "Hi-Res"},
		{Title: "德国高级音响会示范CD VOL.5", Kind: "compilation"},
		{Title: "DJKK 舞曲", Artist: "DJ串烧", Kind: "dj"},
		{Title: "TACET S114 World Premiere - Demo Disc, Moving Real Surround Sound 2002-2003", Kind: "compilation", Year: 2004},
	}
	for i, a := range samples {
		b, err := Render(a)
		if err != nil {
			t.Fatal(err)
		}
		if len(b) < 10000 {
			t.Fatalf("cover %d too small", i)
		}
		if dir != "" {
			os.WriteFile(dir+"/cover"+string(rune('1'+i))+".png", b, 0o644)
		}
	}
}
