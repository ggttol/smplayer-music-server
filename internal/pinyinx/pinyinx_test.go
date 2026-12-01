package pinyinx

import "testing"

func TestPinyin(t *testing.T) {
	if Initial("周杰伦") != "Z" || Initial("Beyond") != "B" || Initial("1983") != "#" || Initial("《x》") != "X" {
		t.Fatal(Initial("周杰伦"), Initial("Beyond"))
	}
	if s := Search("周杰伦"); s != "zhoujielun zjl" {
		t.Fatal(s)
	}
	if Region("한동근") != "韩国" || Region("周杰伦") != "华语" || Region("Adele") != "欧美" || Region("あいみょん") != "日本" {
		t.Fatal("region")
	}
}

func TestNames(t *testing.T) {
	if s := Names("Céline Dion", []string{"席琳·迪翁"}); s != "Celine Dion CélineDion 席琳·迪翁 席琳迪翁" {
		t.Fatal(s)
	}
	if s := Names("周杰伦", nil); s != "" {
		t.Fatal(s)
	}
}
