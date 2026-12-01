// Command smplayer is the SMPlayer music server and its admin CLI.
package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/term"

	"smplayer/admin"
	"smplayer/internal/api"
	"smplayer/internal/art"
	"smplayer/internal/artistimg"
	"smplayer/internal/auth"
	"smplayer/internal/catalog"
	"smplayer/internal/cd2"
	"smplayer/internal/config"
	"smplayer/internal/jobs"
	"smplayer/internal/library"
	"smplayer/internal/localscan"
	"smplayer/internal/lyrics"
	"smplayer/internal/podcast"
	"smplayer/internal/proxycfg"
	"smplayer/internal/recommend"
	"smplayer/internal/storage"
	"smplayer/internal/store"
	"smplayer/internal/stream"
	"smplayer/internal/subsonic"
	"smplayer/internal/tlsserve"
	"smplayer/web"
)

var version = "dev"

func usage() {
	fmt.Fprintf(os.Stderr, `SMPlayer %s

usage:
  smplayer serve       -config /etc/smplayer/config.json
  smplayer scan        -config ... [-allow-removals]  scan local music directories
  smplayer import      -config ...            import external catalog database (cd2 mode)
  smplayer useradd     -config ... [-admin] NAME   (password from stdin)
  smplayer invite      -config ... [-days 7]
  smplayer passwd      -config ... NAME       (password from stdin)
  smplayer backup      -config ... [-keep 14] snapshot the database into data_dir/backup
  smplayer healthcheck -config ...            check local /api/health endpoint
  smplayer version                            print server version
`, version)
	os.Exit(2)
}

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	cmd := os.Args[1]
	if cmd == "version" || cmd == "-version" || cmd == "--version" {
		fmt.Println(version)
		return
	}
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	cfgPath := fs.String("config", "/etc/smplayer/config.json", "config file")
	isAdmin := fs.Bool("admin", false, "create an administrator")
	allowRemovals := fs.Bool("allow-removals", false, "allow removing >50% of tracks in a directory")
	days := fs.Int("days", 7, "invite validity in days")
	keep := fs.Int("keep", 14, "backups to keep")
	fs.Parse(os.Args[2:])
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		die(err)
	}
	if cmd == "healthcheck" {
		if err := runHealthcheck(cfg); err != nil {
			die(err)
		}
		return
	}
	st, err := store.Open(cfg.DBPath())
	if err != nil {
		die(err)
	}
	defer st.Close()
	secureCookies := cfg.SecureCookies
	if cfg.Library == "local" && cfg.TLSCert != "" {
		secureCookies = true
	}
	a, err := auth.New(st, cfg.SecretPath(), secureCookies)
	if err != nil {
		die(err)
	}
	for _, raw := range cfg.TrustedProxies {
		p, err := config.ParseProxyPrefix(raw)
		if err != nil {
			die(err)
		}
		a.TrustedProxies = append(a.TrustedProxies, p)
	}
	ctx := context.Background()
	switch cmd {
	case "serve":
		go func() {
			for {
				a.Prune(ctx)
				time.Sleep(24 * time.Hour)
			}
		}()
		serve(cfg, st, a, log)
	case "scan":
		if cfg.Library != "local" {
			die(errors.New("scan is only available when library is \"local\""))
		}
		loc, err := storage.NewLocal(cfg.MusicDirs)
		if err != nil {
			die(err)
		}
		s, err := localscan.Scan(ctx, st, localscan.Options{
			Dirs:          cfg.MusicDirs,
			FFprobe:       cfg.FFprobe(),
			Workers:       cfg.ScanWorkers,
			AllowRemovals: *allowRemovals,
			Art:           art.New(loc, cfg.ArtDir()),
			Log:           log,
		})
		if err != nil {
			die(err)
		}
		fmt.Printf("scanned: artists=%d albums=%d files=%d tracks=%d probed=%d skipped=%d moved=%d preserved=%d errors=%d took=%s\n",
			s.Artists, s.Albums, s.Files, s.Tracks, s.Probed, s.Skipped, s.Moved, s.Preserved, s.Errors, s.Took.Round(time.Millisecond))
	case "import":
		if cfg.CatalogDB == "" {
			die(errors.New("config: catalog_db is required for import"))
		}
		if _, err := catalog.Import(ctx, st, cfg.CatalogDB, log); err != nil {
			die(err)
		}
	case "useradd", "passwd":
		if fs.NArg() != 1 {
			usage()
		}
		pw := readPassword()
		if cmd == "useradd" {
			id, err := a.CreateUser(ctx, fs.Arg(0), pw, *isAdmin)
			if err != nil {
				die(err)
			}
			_ = os.Remove(cfg.SetupCodePath())
			fmt.Println("created user", id)
		} else {
			var id int64
			if err := st.DB.QueryRow(`SELECT id FROM users WHERE username=?`, fs.Arg(0)).Scan(&id); err != nil {
				die(errors.New("no such user"))
			}
			// 命令行改密码也撤销这个用户所有已登录的会话
			if err := a.SetPassword(ctx, id, pw, ""); err != nil {
				die(err)
			}
			fmt.Println("password updated")
		}
	case "backup":
		out, err := st.Backup(ctx, filepath.Join(cfg.DataDir, "backup"), *keep)
		if err != nil {
			die(err)
		}
		fmt.Println(out)
	case "invite":
		code, err := a.CreateInvite(ctx, 0, *days)
		if err != nil {
			die(err)
		}
		fmt.Println(code)
	default:
		usage()
	}
}

func readPassword() string {
	if term.IsTerminal(int(os.Stdin.Fd())) {
		fmt.Fprint(os.Stderr, "password: ")
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		if err != nil {
			die(err)
		}
		return strings.TrimRight(string(b), "\r\n")
	}
	sc := bufio.NewScanner(os.Stdin)
	if !sc.Scan() {
		die(errors.New("password expected on stdin"))
	}
	return strings.TrimRight(sc.Text(), "\r\n")
}

func die(err error) {
	fmt.Fprintln(os.Stderr, "smplayer:", err)
	os.Exit(1)
}

func runHealthcheck(cfg *config.Config) error {
	host, port, err := net.SplitHostPort(cfg.Listen)
	if err != nil {
		return fmt.Errorf("healthcheck listen %q: %w", cfg.Listen, err)
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	scheme := "http"
	tr := &http.Transport{}
	if cfg.TLSCert != "" {
		scheme = "https"
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} // loopback self-check only
	}
	client := &http.Client{Timeout: 3 * time.Second, Transport: tr}
	resp, err := client.Get(fmt.Sprintf("%s://%s/api/health", scheme, net.JoinHostPort(host, port)))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthcheck status %d", resp.StatusCode)
	}
	return nil
}

func logSetupCode(log *slog.Logger, code, filePath string) {
	if code == "" {
		return
	}
	log.Warn("首次设置管理员：打开网页 → 输入设置码 / First-time admin setup: open web UI -> enter setup code",
		"code", code, "file", filePath)
}

func bootstrapFirstAdmin(ctx context.Context, a *auth.Auth, log *slog.Logger) error {
	user := strings.TrimSpace(os.Getenv("SMPLAYER_ADMIN_USER"))
	pass := os.Getenv("SMPLAYER_ADMIN_PASSWORD")
	if user == "" && pass == "" {
		return nil
	}
	if user == "" || pass == "" {
		return errors.New("both SMPLAYER_ADMIN_USER and SMPLAYER_ADMIN_PASSWORD must be set together")
	}
	created, err := a.BootstrapAdmin(ctx, user, pass)
	if err != nil {
		return fmt.Errorf("bootstrap admin %q: %w", user, err)
	}
	if created {
		log.Info("bootstrap admin created; remove SMPLAYER_ADMIN_PASSWORD from environment after setup", "username", user)
	}
	return nil
}

func serve(cfg *config.Config, st *store.Store, a *auth.Auth, log *slog.Logger) {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	for _, d := range []string{cfg.CacheDir(), cfg.ArtDir()} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			die(err)
		}
	}
	if err := bootstrapFirstAdmin(ctx, a, log); err != nil {
		die(err)
	}
	setupState, setupCode, err := auth.InitSetup(ctx, a, cfg.SetupCodePath())
	if err != nil {
		die(err)
	}

	var src storage.Source
	var cd2Client *cd2.Client
	if cfg.Library == "cd2" {
		cd2Client = cd2.New(cfg.CD2URL, cfg.CD2Token, cfg.CD2Root, cfg.CD2ClockFile, cfg.CD2Interval)
		if cfg.CD2Template != "" {
			pre, q, _ := strings.Cut(cfg.CD2Template, "{path}")
			cd2Client.SetTemplate(pre, q)
		}
		src = storage.NewCD2(cd2Client)
	} else {
		loc, err := storage.NewLocal(cfg.MusicDirs)
		if err != nil {
			die(err)
		}
		src = loc
	}

	lib := &library.Lib{S: st}
	go lib.WarmSearch(context.Background())
	go lib.Counts(context.Background())

	if cd2Client != nil {
		// learn the CD2 download URL template (retry until CD2 is up)
		go func() {
			for try := 1; !cd2Client.Ready() && ctx.Err() == nil; try++ {
				var probe string
				st.DB.QueryRowContext(ctx, `SELECT path FROM files WHERE kind='audio' AND present=1 ORDER BY random() LIMIT 1`).Scan(&probe)
				if probe == "" {
					time.Sleep(30 * time.Second)
					continue
				}
				if err := cd2Client.Learn(ctx, probe); err != nil {
					log.Warn("cd2 template", "probe", probe, "err", err)
					time.Sleep(min(time.Duration(try)*5*time.Second, time.Minute))
					continue
				}
				log.Info("cd2 ready")
			}
		}()
	}

	onlineMeta := cfg.OnlineMetadataEnabled()
	streamer := stream.New(src, cfg.FFmpeg, cfg.CacheDir(), cfg.CacheMaxGB, log)
	artwork := art.New(src, cfg.ArtDir())
	runner := jobs.NewRunner(st, log)
	scan := &jobs.ScanJob{S: st, Src: src, FFprobe: cfg.FFprobe(), Workers: cfg.ScanWorkers, IgnorePlayback: cfg.ScanIgnorePlayback}
	cueJob := &jobs.CueJob{S: st, Src: src}
	if cfg.Library == "local" {
		cueJob.OnRebuilt = lib.ResetSearch
	}
	runner.Add(cueJob)
	runner.Add(&jobs.ArtJob{S: st, Art: artwork})
	runner.AddSolo(scan)

	var finder *artistimg.Finder
	var onlineLyr *lyrics.Online
	if onlineMeta {
		finder = artistimg.New(cfg.LyricsProxy)
		onlineLyr = lyrics.NewOnline(cfg.LyricsProxy)
		runner.AddSolo(&jobs.ArtistImageJob{S: st, Art: artwork, Finder: finder})
		runner.AddSolo(&jobs.HitsJob{S: st, Finder: finder})
		runner.AddSolo(&jobs.MixJob{S: st, Finder: finder})
	}
	runner.AddSolo(&jobs.PopJob{S: st})
	runner.AddSolo(&jobs.VideoCoverJob{S: st, Art: artwork, Finder: finder, Src: src, FFmpeg: cfg.FFmpeg})
	runner.AddSolo(&jobs.AlbumCoverJob{S: st, Art: artwork, Finder: finder, Src: src, FFmpeg: cfg.FFmpeg})
	runner.AddSolo(&jobs.LoudnessJob{S: st, Src: src, FFmpeg: cfg.FFmpeg})
	lyr := &jobs.LyricsJob{S: st, Src: src, Online: onlineLyr}
	if cfg.Library == "local" {
		if err := jobs.OnlineLyricsChanged(ctx, st, onlineMeta); err != nil {
			log.Warn("lyrics cache", "err", err)
		}
	}
	runner.AddSolo(lyr)

	go func() {
		for !src.Ready() && ctx.Err() == nil {
			time.Sleep(2 * time.Second)
		}
		if ctx.Err() == nil {
			runner.Start(ctx)
		}
	}()

	srv := &api.Server{
		S: st, Lib: lib, Auth: a, Setup: setupState, Stream: streamer, Art: artwork, Src: src, Jobs: runner,
		Lyr: lyr, Net: podcast.New(cfg.LyricsProxy), Log: log, Web: web.FS(),
		OnlineMetadata: onlineMeta, SourceURL: cfg.SourceURL,
	}
	srv.Version = version
	srv.Rec = recommend.New(st)
	srv.Admin = admin.FS()
	srv.BackupDir = filepath.Join(cfg.DataDir, "backup")
	// what the admin console can change while running; the config file gives the starting values
	srv.Defaults = api.Settings{
		ScanWorkers: cfg.ScanWorkers, ScanYield: !cfg.ScanIgnorePlayback, CD2Interval: cfg.CD2Interval,
		CacheMaxGB: cfg.CacheMaxGB, LyricsProxy: cfg.LyricsProxy, ExpiryDays: 365,
	}
	srv.ApplySettings = func(v api.Settings) {
		scan.Configure(v.ScanWorkers, !v.ScanYield)
		if cd2Client != nil {
			cd2Client.SetInterval(v.CD2Interval)
		}
		streamer.SetMaxGB(v.CacheMaxGB)
		proxycfg.Set(v.LyricsProxy)
		a.OpenSignup.Store(v.OpenSignup)
		a.DefaultDays.Store(int64(v.ExpiryDays))
	}
	onlineLabel := "已关闭（仅本地元数据）"
	if onlineMeta {
		onlineLabel = "已开启"
	}
	if cfg.Library == "local" {
		scanEvery := "已关闭"
		if iv := cfg.ScanInterval(); iv > 0 {
			scanEvery = fmt.Sprintf("每 %d 小时", int(iv.Hours()))
		}
		srv.Fixed = [][2]string{
			{"端口", cfg.Listen},
			{"曲库模式", "本地目录"},
			{"音乐目录", strings.Join(cfg.MusicDirs, ", ")},
			{"定时扫描", scanEvery},
			{"在线元数据", onlineLabel},
			{"证书", cfg.TLSCert},
			{"数据目录", cfg.DataDir},
		}
	} else {
		srv.Fixed = [][2]string{
			{"端口", cfg.Listen},
			{"115 网盘目录", cfg.CD2Root},
			{"CloudDrive2", cfg.CD2URL},
			{"在线元数据", onlineLabel},
			{"证书", cfg.TLSCert},
			{"数据目录", cfg.DataDir},
		}
	}
	srv.LoadSettings(ctx)
	go srv.PodcastLoop(ctx)
	srv.Probe = scan.ProbeNow
	srv.AndroidDir = filepath.Join(cfg.DataDir, "android")

	if cfg.Library == "local" {
		var scanMu sync.Mutex
		var scanning atomic.Bool
		runLocalScan := func(sctx context.Context, allowRemovals bool) (string, error) {
			if !scanMu.TryLock() {
				return "", errors.New("曲库扫描正在进行中，请稍候")
			}
			scanning.Store(true)
			defer func() {
				scanning.Store(false)
				scanMu.Unlock()
			}()
			s, err := localscan.Scan(sctx, st, localscan.Options{
				Dirs:          cfg.MusicDirs,
				FFprobe:       cfg.FFprobe(),
				Workers:       cfg.ScanWorkers,
				AllowRemovals: allowRemovals,
				Art:           artwork,
				Log:           log,
			})
			if err != nil {
				return "", err
			}
			lib.ResetSearch()
			for _, name := range []string{"cue", "art", "cover", "mvcover", "lyrics", "pop", "artist", "hits", "mixes"} {
				runner.Kick(name)
			}
			msg := fmt.Sprintf("艺人 %d，专辑 %d，曲目 %d（新分析 %d，跳过 %d，移动 %d），用时 %s",
				s.Artists, s.Albums, s.Tracks, s.Probed, s.Skipped, s.Moved, s.Took.Round(time.Millisecond))
			if s.Preserved > 0 {
				msg += fmt.Sprintf("；已保留 %d 个异常或空目录下的既有文件", s.Preserved)
			}
			if len(s.SkippedRoots) > 0 {
				msg += fmt.Sprintf("；已跳过 %d 个不可用目录", len(s.SkippedRoots))
			}
			return msg, nil
		}
		srv.Scan = runLocalScan
		srv.Scanning = scanning.Load
		// Startup scan + periodic rescan
		go func() {
			if _, err := runLocalScan(ctx, false); err != nil && ctx.Err() == nil {
				log.Warn("startup local scan failed", "err", err)
			}
			iv := cfg.ScanInterval()
			if iv <= 0 {
				return
			}
			t := time.NewTicker(iv)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					if _, err := runLocalScan(ctx, false); err != nil && ctx.Err() == nil {
						log.Warn("periodic local scan failed", "err", err)
					}
				}
			}
		}()
	} else if cfg.CatalogDB != "" {
		srv.Import = func(ctx context.Context) (string, error) {
			s, err := catalog.Import(ctx, st, cfg.CatalogDB, log)
			lib.ResetSearch()
			if err != nil {
				return "", err
			}
			for _, name := range []string{"cue", "scan", "art", "artist"} {
				runner.Kick(name)
			}
			return fmt.Sprintf("艺人 %d，专辑 %d，文件 %d，曲目 %d，用时 %s", s.Artists, s.Albums, s.Files, s.Tracks, s.Took.Round(time.Millisecond)), nil
		}
	}

	srv.Subsonic = subsonic.New(st, lib, a, streamer, srv)

	hs := &http.Server{Addr: cfg.Listen, Handler: srv.Handler(), ReadHeaderTimeout: 15 * time.Second, IdleTimeout: 120 * time.Second}
	go func() {
		<-ctx.Done()
		sh, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		hs.Shutdown(sh)
	}()
	log.Info("listening", "addr", cfg.Listen, "library", cfg.Library, "online_metadata", onlineMeta, "tls", cfg.TLSCert != "", "version", version)
	logSetupCode(log, setupCode, cfg.SetupCodePath())
	if cfg.TLSCert != "" {
		err = tlsserve.Serve(hs, cfg.Listen, cfg.TLSCert, cfg.TLSKey)
	} else {
		err = hs.ListenAndServe()
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		die(err)
	}
}
