# Changelog

All notable changes to SMPlayer Music Server are documented in this file.

## [v1.0.0]

Initial public open-source release under `AGPL-3.0-only`.

### Added
- **Local music library mode (`library: "local"`, default)**:
  - Read-only local directory scanner supporting MP3, FLAC, WAV, APE, DSF, DFF, DTS, M4A, AAC, OGG, OPUS, WMA, AIFF, WV, ALAC, folder/embedded covers, `.lrc` sidecar lyrics, `.cue` sheets, and local MV videos.
  - Incremental scanning by `(path, size, mtime)`, stable IDs across rescans, move/rename ID preservation via size + content fingerprinting, compilation/Various Artists handling, and mount-point missing/empty safety guards.
  - Startup scan, configurable periodic rescan (`scan_interval_hours`, default 6h), Admin UI manual rescan button, and `smplayer scan` CLI subcommand.
- **Storage abstraction (`internal/storage`)**: Cleanly isolates local read-only storage and legacy CloudDrive2 backend behind `storage.Source`.
- **Offline-first privacy (`online_metadata`)**:
  - Unified `online_metadata` switch controlling all proactive third-party metadata requests (lyrics, covers, artist photos, top songs/aliases, curated playlists).
  - Defaults to `false` in open-source/local mode (verified zero outbound third-party HTTP requests), while preserving backward-compatible default `true` for legacy CD2 configs.
  - Status visible in both the Web player and Admin console.
- **Security & first-run hardening**:
  - Safe initial admin creation via `smplayer useradd -admin` or one-time `SMPLAYER_ADMIN_USER` / `SMPLAYER_ADMIN_PASSWORD` (only when 0 users exist).
  - Spoof-resistant client IP resolution via configurable `trusted_proxies` (ignores `X-Forwarded-For` / `X-Real-IP` by default).
  - Automatic `Secure` cookie enforcement when built-in TLS is enabled.
  - AGPL-3.0 Section 13 configurable `source_url` link in both Web player and Admin console.
- **Generic deployment templates & documentation**:
  - Multi-stage `Dockerfile` (Node 24 -> Go 1.27 -> Debian 13 `trixie-slim` + `ffmpeg` + `fonts-noto-cjk`, `amd64`/`arm64`, non-root user, built-in `smplayer healthcheck`, daily backup entrypoint).
  - `docker-compose.yml`, `config.example.json`, `.env.example`, `systemd` service & backup timer units, Caddy & nginx reverse proxy examples, and bilingual documentation (`README.md`, `README.en.md`, `docs/deploy.zh-CN.md`, `docs/deploy.en.md`).
