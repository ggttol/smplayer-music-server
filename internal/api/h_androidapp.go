package api

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"os"
	"path/filepath"
)

// --- Optional self-hosted Android APK download & update endpoint ---
//
// When AndroidDir contains version.json ({"versionCode", "versionName", "notes", "size"})
// and smplayer.apk, /android serves a simple download page and update metadata.

type androidVersion struct {
	VersionCode int    `json:"versionCode"`
	VersionName string `json:"versionName"`
	Notes       string `json:"notes"`
	Size        int64  `json:"size"`
}

func (s *Server) androidVersion() (*androidVersion, error) {
	raw, err := os.ReadFile(filepath.Join(s.AndroidDir, "version.json"))
	if err != nil {
		return nil, err
	}
	v := &androidVersion{}
	return v, json.Unmarshal(raw, v)
}

func (s *Server) androidPage(w http.ResponseWriter, r *http.Request) {
	v, err := s.androidVersion()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, androidHTML("还没有安卓版", "", ""))
		return
	}
	info := fmt.Sprintf("版本 %s · %.1f MB", html.EscapeString(v.VersionName), float64(v.Size)/1e6)
	fmt.Fprint(w, androidHTML(info, html.EscapeString(v.Notes), `<a class="btn" href="/android/smplayer.apk">下载安装</a>`))
}

func androidHTML(info, notes, button string) string {
	return `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>SMPlayer 安卓版</title><link rel="icon" href="/icon-192.png">
<style>
:root{--bg:#fff;--fg:#111;--muted:#6e6e76;--card:#f6f6f8;--accent:#e8344a}
@media (prefers-color-scheme:dark){:root{--bg:#0e0e10;--fg:#f2f2f4;--muted:#a0a0a8;--card:#17171a;--accent:#ff4d5e}}
body{margin:0;background:var(--bg);color:var(--fg);font:16px/1.6 -apple-system,system-ui,"PingFang SC","Microsoft YaHei",sans-serif}
main{max-width:520px;margin:0 auto;padding:48px 20px}
img{width:96px;height:96px;border-radius:22px}
h1{font-size:28px;margin:16px 0 4px}
.muted{color:var(--muted)}
.btn{display:inline-block;margin:24px 0;padding:14px 28px;border-radius:28px;background:linear-gradient(90deg,var(--accent),#f2773c);color:#fff;text-decoration:none;font-weight:600}
.card{background:var(--card);border-radius:14px;padding:16px 18px;margin-top:8px;white-space:pre-line}
ol{padding-left:20px}
</style></head><body><main>
<img src="/icon-192.png" alt="">
<h1>SMPlayer 安卓版</h1>
<div class="muted">` + info + `</div>
` + button + `
` + func() string {
		if notes == "" {
			return ""
		}
		return `<div class="card">` + notes + `</div>`
	}() + `
<h3>怎么装</h3>
<ol class="muted">
<li>用手机浏览器打开这一页，点“下载安装”。</li>
<li>提示“是否允许安装未知应用”时，点允许（只第一次）。</li>
<li>打开 SMPlayer，点“SMPlayer 服务器”，用网页版的账号登录；有邀请码的点“有邀请码？注册”。</li>
<li>以后有新版，App 打开时会提示更新。</li>
</ol>
</main></body></html>`
}

func (s *Server) androidFile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	switch name {
	case "version.json":
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-cache")
	case "smplayer.apk":
		w.Header().Set("Content-Type", "application/vnd.android.package-archive")
		w.Header().Set("Content-Disposition", `attachment; filename="SMPlayer.apk"`)
	default:
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, filepath.Join(s.AndroidDir, name))
}
