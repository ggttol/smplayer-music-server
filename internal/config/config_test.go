package config

import (
	"testing"
	"time"
)

func TestLegacyCD2ConfigPreserved(t *testing.T) {
	raw := []byte(`{
		"listen": ":8100",
		"data_dir": "/data",
		"cd2_url": "http://127.0.0.1:19798",
		"cd2_token": "tok-123"
	}`)
	cfg, err := Parse(raw)
	if err != nil {
		t.Fatalf("legacy cd2 config failed: %v", err)
	}
	if cfg.Library != "cd2" {
		t.Fatalf("Library = %q, want cd2", cfg.Library)
	}
	if !cfg.OnlineMetadataEnabled() {
		t.Fatalf("OnlineMetadataEnabled = false, want true for legacy cd2 config without library/online_metadata")
	}
}

func TestOpenSourceLocalDefaults(t *testing.T) {
	raw := []byte(`{
		"data_dir": "/data",
		"music_dirs": ["/music"]
	}`)
	cfg, err := Parse(raw)
	if err != nil {
		t.Fatalf("local config failed: %v", err)
	}
	if cfg.Library != "local" {
		t.Fatalf("Library = %q, want local", cfg.Library)
	}
	if cfg.OnlineMetadataEnabled() {
		t.Fatalf("OnlineMetadataEnabled = true, want false by default in open-source local mode")
	}
	if cfg.ScanInterval() != 6*time.Hour {
		t.Fatalf("ScanInterval = %v, want 6h", cfg.ScanInterval())
	}
	if cfg.SourceURL != DefaultSourceURL {
		t.Fatalf("SourceURL = %q, want %q", cfg.SourceURL, DefaultSourceURL)
	}
}

func TestExplicitOnlineMetadataAndScanInterval(t *testing.T) {
	// Explicit library=cd2 without online_metadata -> defaults to false
	raw := []byte(`{
		"library": "cd2",
		"data_dir": "/data",
		"cd2_url": "http://127.0.0.1:19798",
		"cd2_token": "tok"
	}`)
	cfg, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OnlineMetadataEnabled() {
		t.Fatalf("explicit library=cd2 without online_metadata should default to false")
	}

	// Legacy cd2 with explicit online_metadata: false -> false
	raw = []byte(`{
		"data_dir": "/data",
		"cd2_url": "http://127.0.0.1:19798",
		"cd2_token": "tok",
		"online_metadata": false
	}`)
	cfg, err = Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OnlineMetadataEnabled() {
		t.Fatalf("explicit online_metadata=false must override legacy default")
	}

	// Local with explicit online_metadata: true and scan_interval_hours: 0
	raw = []byte(`{
		"library": "local",
		"data_dir": "/data",
		"music_dirs": ["/music"],
		"online_metadata": true,
		"scan_interval_hours": 0,
		"trusted_proxies": ["127.0.0.1", "172.16.0.0/12", "::1"],
		"source_url": "https://example.org/fork"
	}`)
	cfg, err = Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.OnlineMetadataEnabled() {
		t.Fatalf("explicit online_metadata=true not honoured")
	}
	if cfg.ScanInterval() != 0 {
		t.Fatalf("scan_interval_hours=0 got %v, want 0", cfg.ScanInterval())
	}
	if cfg.SourceURL != "https://example.org/fork" {
		t.Fatalf("source_url = %q", cfg.SourceURL)
	}
}

func TestConfigValidation(t *testing.T) {
	bad := []string{
		`{"data_dir":"/data"}`, // local requires music_dirs
		`{"data_dir":"/data","music_dirs":["/music"],"trusted_proxies":["not-an-ip"]}`,
		`{"data_dir":"/data","music_dirs":["/music"],"source_url":"javascript:alert(1)"}`,
		`{"data_dir":"/data","library":"unknown","music_dirs":["/music"]}`,
	}
	for _, s := range bad {
		if _, err := Parse([]byte(s)); err == nil {
			t.Errorf("expected error for invalid config %s", s)
		}
	}
}
