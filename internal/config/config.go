// Package config loads the SMPlayer server configuration file.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const DefaultSourceURL = "https://github.com/ggttol/smplayer-music-server"

type Config struct {
	Listen  string `json:"listen"`   // e.g. 0.0.0.0:18100 or 127.0.0.1:18100
	DataDir string `json:"data_dir"` // smplayer.db, cache/, art/

	// Library selects the music source: "local" (default for open-source) or "cd2".
	// When omitted: if cd2_url is set, defaults to "cd2" so existing production
	// configs work unchanged; otherwise defaults to "local".
	Library string `json:"library"`
	// MusicDirs lists one or more read-only local music directories (library="local").
	MusicDirs []string `json:"music_dirs"`
	// ScanIntervalHours sets how often local music_dirs are rescanned automatically.
	// Omitted defaults to 6 hours; 0 disables periodic rescans.
	ScanIntervalHours *int `json:"scan_interval_hours,omitempty"`

	// CloudDrive2 mode (advanced)
	CatalogDB    string  `json:"catalog_db"`     // external catalog SQLite database, read-only
	CD2URL       string  `json:"cd2_url"`        // http://127.0.0.1:19798
	CD2Token     string  `json:"cd2_token"`      // CloudDrive2 API token
	CD2Root      string  `json:"cd2_root"`       // remote root directory in CloudDrive2
	CD2ClockFile string  `json:"cd2_clock_file"` // optional shared pacing clock file
	CD2Interval  float64 `json:"cd2_interval"`   // seconds between paced (background) CD2 requests
	// ScanIgnorePlayback lets the scan run at full speed while someone listens
	// (by default in CD2 mode it waits; parallel probes can make playback stutter).
	ScanIgnorePlayback bool `json:"scan_ignore_playback"`
	ScanWorkers        int  `json:"scan_workers"` // files probed at once

	// CD2Template optionally fixes the download URL ("...false/{path}?token=..."),
	// skipping the startup probe (offline development).
	CD2Template string `json:"cd2_template"`

	FFmpeg string `json:"ffmpeg"`
	// LyricsProxy is an optional HTTP/SOCKS5 proxy for overseas metadata/podcast hosts.
	LyricsProxy string `json:"lyrics_proxy"`
	CacheMaxGB  int    `json:"cache_max_gb"`

	// OnlineMetadata controls all proactive third-party metadata requests
	// (online lyrics, covers, artist photos, top songs, curated playlists).
	// Default: false in open-source / local mode; true for legacy CD2 configs
	// (cd2_url set and library omitted) for backward compatibility.
	OnlineMetadata *bool `json:"online_metadata,omitempty"`

	// SecureCookies marks session cookies Secure (set true when served over HTTPS,
	// including behind an HTTPS reverse proxy).
	SecureCookies bool `json:"secure_cookies"`
	// TrustedProxies lists proxy IPs or CIDRs whose X-Forwarded-For / X-Real-IP
	// headers are trusted for client IP detection (e.g. ["127.0.0.1", "::1"]).
	// Empty (default) never trusts proxy headers and uses RemoteAddr directly.
	TrustedProxies []string `json:"trusted_proxies"`

	// TLSCert/TLSKey make the server speak HTTPS itself (no reverse proxy):
	// PEM files, reloaded when they change; TLSKey may be empty when the key
	// is in the TLSCert file. Plain http on the same port is redirected.
	TLSCert string `json:"tls_cert"`
	TLSKey  string `json:"tls_key"`
	// PublicURL is used for absolute links (optional).
	PublicURL string `json:"public_url"`

	// SourceURL is the AGPL-3.0 Section 13 source code link shown in the web
	// player and admin console. Defaults to DefaultSourceURL.
	SourceURL string `json:"source_url"`

	legacyCD2 bool
}

func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(raw)
}

// Parse decodes raw JSON configuration, applies environment overrides and
// defaults, and validates all fields.
func Parse(raw []byte) (*Config, error) {
	c := &Config{}
	if err := json.Unmarshal(raw, c); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	if tok := os.Getenv("SMPLAYER_CD2_TOKEN"); tok != "" {
		c.CD2Token = tok
	} else if tok := os.Getenv("MUSIC_CD2_TOKEN"); tok != "" {
		c.CD2Token = tok
	}
	c.defaults()
	return c, c.validate()
}

func (c *Config) defaults() {
	c.Library = strings.ToLower(strings.TrimSpace(c.Library))
	if c.Library == "" {
		if strings.TrimSpace(c.CD2URL) != "" {
			c.Library = "cd2"
			c.legacyCD2 = true
		} else {
			c.Library = "local"
		}
	}
	if c.Listen == "" {
		c.Listen = "127.0.0.1:18100"
	}
	if c.CD2Root == "" {
		c.CD2Root = "/115open/音乐"
	}
	switch {
	case c.CD2Interval <= 0:
		c.CD2Interval = 3
	case c.CD2Interval < 0.5:
		c.CD2Interval = 0.5 // hard floor for batch traffic to upstream
	}
	if c.ScanWorkers <= 0 {
		c.ScanWorkers = 6
	} else if c.ScanWorkers > 9 {
		c.ScanWorkers = 9
	}
	if c.FFmpeg == "" {
		c.FFmpeg = "ffmpeg"
	}
	if c.CacheMaxGB <= 0 {
		c.CacheMaxGB = 100
	}
	c.SourceURL = strings.TrimSpace(c.SourceURL)
	if c.SourceURL == "" {
		c.SourceURL = DefaultSourceURL
	}
}

func (c *Config) validate() error {
	if c.DataDir == "" {
		return errors.New("config: data_dir is required")
	}
	switch c.Library {
	case "local":
		if len(c.MusicDirs) == 0 {
			return errors.New("config: music_dirs is required when library is \"local\"")
		}
		for _, d := range c.MusicDirs {
			if strings.TrimSpace(d) == "" {
				return errors.New("config: music_dirs contains an empty path")
			}
		}
	case "cd2":
		if c.CD2URL == "" || c.CD2Token == "" {
			return errors.New("config: cd2_url and cd2_token are required when library is \"cd2\"")
		}
	default:
		return fmt.Errorf("config: unsupported library mode %q (expected \"local\" or \"cd2\")", c.Library)
	}
	for _, raw := range c.TrustedProxies {
		if _, err := ParseProxyPrefix(raw); err != nil {
			return fmt.Errorf("config: trusted_proxies entry %q: %w", raw, err)
		}
	}
	if !strings.HasPrefix(c.SourceURL, "https://") && !strings.HasPrefix(c.SourceURL, "http://") {
		return errors.New("config: source_url must start with http:// or https://")
	}
	return nil
}

// ParseProxyPrefix parses a single IP address or CIDR entry for trusted_proxies.
func ParseProxyPrefix(raw string) (netip.Prefix, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return netip.Prefix{}, errors.New("empty proxy address")
	}
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return netip.Prefix{}, err
		}
		if p.Addr().Is4In6() {
			return netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96), nil
		}
		return p, nil
	}
	ip, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, err
	}
	ip = ip.Unmap()
	return netip.PrefixFrom(ip, ip.BitLen()), nil
}

// OnlineMetadataEnabled reports whether proactive third-party metadata
// fetching (lyrics, covers, artist photos, top songs, curated playlists) is enabled.
func (c *Config) OnlineMetadataEnabled() bool {
	if c.OnlineMetadata != nil {
		return *c.OnlineMetadata
	}
	return c.legacyCD2
}

// ScanInterval returns the periodic local scan interval (default 6 hours; 0 disables).
func (c *Config) ScanInterval() time.Duration {
	if c.ScanIntervalHours == nil {
		return 6 * time.Hour
	}
	if *c.ScanIntervalHours <= 0 {
		return 0
	}
	return time.Duration(*c.ScanIntervalHours) * time.Hour
}

func (c *Config) FFprobe() string {
	if strings.HasSuffix(c.FFmpeg, "ffmpeg") {
		return strings.TrimSuffix(c.FFmpeg, "ffmpeg") + "ffprobe"
	}
	return "ffprobe"
}

// DBPath is data_dir/smplayer.db. A database from before the rename
// (music.db, with its -wal and -shm files) is moved over the first time.
func (c *Config) DBPath() string {
	p := filepath.Join(c.DataDir, "smplayer.db")
	old := filepath.Join(c.DataDir, "music.db")
	if _, err := os.Stat(p); os.IsNotExist(err) {
		if _, err := os.Stat(old); err == nil {
			// -wal / -shm first, the main file last: if anything fails, move back
			// what was moved and keep using music.db (never open an empty smplayer.db
			// next to a stranded WAL)
			var moved []string
			for _, ext := range []string{"-wal", "-shm", ""} {
				if _, err := os.Stat(old + ext); err != nil {
					continue
				}
				if err := os.Rename(old+ext, p+ext); err != nil {
					for _, m := range moved {
						os.Rename(p+m, old+m)
					}
					return old
				}
				moved = append(moved, ext)
			}
		}
	}
	return p
}
func (c *Config) CacheDir() string      { return filepath.Join(c.DataDir, "cache") }
func (c *Config) ArtDir() string        { return filepath.Join(c.DataDir, "art") }
func (c *Config) SecretPath() string    { return filepath.Join(c.DataDir, "secret.key") }
func (c *Config) SetupCodePath() string { return filepath.Join(c.DataDir, "setup-code.txt") }
