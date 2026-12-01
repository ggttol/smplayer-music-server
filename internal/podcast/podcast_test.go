package podcast

import "testing"

const feed = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:itunes="http://www.itunes.com/dtds/podcast-1.0.dtd">
<channel>
  <title>声东击西</title>
  <itunes:title>声东击西</itunes:title>
  <description><![CDATA[<p>一档<b>聊天</b>节目</p>]]></description>
  <itunes:image href="https://img.example/c.jpg"/>
  <item>
    <title>第 2 期</title>
    <guid>ep-2</guid>
    <pubDate>Tue, 28 Oct 2026 08:00:00 +0800</pubDate>
    <itunes:duration>1:02:03</itunes:duration>
    <enclosure url="https://cdn.example/2.m4a" type="audio/x-m4a" length="123"/>
  </item>
  <item>
    <title>第 1 期</title>
    <pubDate>Mon, 6 Oct 2026 08:00:00 GMT</pubDate>
    <itunes:duration>754</itunes:duration>
    <enclosure url="https://cdn.example/1.mp3" type="audio/mpeg" length="456"/>
  </item>
  <item><title>只有文字</title></item>
</channel></rss>`

func TestParse(t *testing.T) {
	f, err := Parse([]byte(feed))
	if err != nil {
		t.Fatal(err)
	}
	if f.Title != "声东击西" || f.Image != "https://img.example/c.jpg" || f.Description != "一档聊天节目" {
		t.Fatalf("channel: %+v", f)
	}
	if len(f.Episodes) != 2 {
		t.Fatalf("episodes: %d", len(f.Episodes))
	}
	e := f.Episodes[0]
	if e.GUID != "ep-2" || e.Duration != 3723 || e.Published != "2026-10-28T00:00:00Z" || e.Size != 123 {
		t.Fatalf("ep2: %+v", e)
	}
	if e := f.Episodes[1]; e.GUID != "https://cdn.example/1.mp3" || e.Duration != 754 {
		t.Fatalf("ep1: %+v", e)
	}
	if _, err := Parse([]byte("<html><body>hi</body></html>")); err == nil {
		t.Fatal("html accepted as feed")
	}
}

func TestCheckURL(t *testing.T) {
	for _, u := range []string{"ftp://x.example/a", "http://127.0.0.1/a", "http://192.168.1.10:8100/", "http://[::1]/", "file:///etc/passwd"} {
		if CheckURL(u) == nil {
			t.Errorf("%s accepted", u)
		}
	}
}

// 审计 H2：IPv4 映射的 IPv6、CGNAT、解析不了的域名都不放行；真正连接时也检查对方地址
func TestCheckURLAudit(t *testing.T) {
	for _, u := range []string{"http://[::ffff:127.0.0.1]/", "http://100.64.1.1/", "http://0.0.0.0/", "http://no-such-host.invalid/a.mp3"} {
		if CheckURL(u) == nil {
			t.Errorf("%s accepted", u)
		}
	}
	for _, addr := range []string{"127.0.0.1:80", "192.168.1.10:8100", "[::1]:443", "169.254.1.1:80"} {
		if dialControl("tcp", addr, nil) == nil {
			t.Errorf("dial to %s allowed", addr)
		}
	}
	if dialControl("tcp", "93.184.216.34:443", nil) != nil {
		t.Error("public address refused")
	}
}

// 审计 H1：转发只放行音频 / 视频 / HLS，网页、脚本、SVG、JSON 一律拒绝
func TestRelayType(t *testing.T) {
	for _, ct := range []string{"text/html", "text/html; charset=utf-8", "application/javascript", "image/svg+xml", "application/json", "text/xml", "application/xhtml+xml"} {
		if _, ok := RelayType(ct, "http://x/a.mp3"); ok {
			t.Errorf("%s allowed", ct)
		}
	}
	for ct, want := range map[string]string{"audio/mpeg": "audio/mpeg", "audio/aac; charset=x": "audio/aac", "": "audio/mpeg",
		"application/octet-stream": "audio/mpeg", "application/vnd.apple.mpegurl": "application/vnd.apple.mpegurl", "video/mp4": "video/mp4"} {
		if got, ok := RelayType(ct, "http://x/a.mp3"); !ok || got != want {
			t.Errorf("%q -> %q %v, want %q", ct, got, ok, want)
		}
	}
}
