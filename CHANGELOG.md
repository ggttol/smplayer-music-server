# Changelog

All notable changes to SMPlayer Music Server are documented in this file.

## [v1.0.1]

### Added
- **Web first-time administrator setup (`POST /api/setup`)**:
  - When `smplayer serve` starts with 0 users, generates a one-time human-readable setup code (`crypto/rand`, 16 unambiguous characters / ~77.7 bits of entropy, grouped as `XXXX-XXXX-XXXX-XXXX`), logs a single bilingual prompt at startup, and writes `data_dir/setup-code.txt` (`0600`). Rotates on restart if still 0 users; skips generation and removes any stale file when users already exist.
  - Added `POST /api/setup` with constant-time code comparison, CSRF header enforcement, existing username/password rules and per-IP failure limiting, a process-wide 20-failure cap (cannot be bypassed by rotating IPs), atomic `0-user -> create admin` transaction for concurrency safety, immediate code/file invalidation, and automatic login via the existing session flow.
  - Added `setup_needed` to `GET /api/auth/mode` (checked live against the database so CLI `smplayer useradd` immediately invalidates web setup).
  - Updated the Web player and Admin console login pages to show the first-time admin setup form when `setup_needed` is true (with light/dark mode and mobile viewport support, no new routes).
- **One-command POSIX installer (`install.sh`)**:
  - Supports both piped (`curl -fsSL ... | sh`, reading from `/dev/tty`) and local execution, plus unattended `--yes` / environment-variable presets and bilingual (ZH/EN) prompts.
  - Detects Docker, `sudo` fallback, stopped daemon, and legacy `docker-compose` v1 without installing Docker or altering firewall rules.
  - Validates generated `config/config.json`, `.env`, and `docker-compose.yml` before writing; supports spaces and Chinese paths; automatically switches to non-destructive image-only upgrade on existing installs; waits for health checks and displays local/LAN URLs, first-run setup code, and common management commands.
  - Automated mock-Docker test suite (`deploy/test_install.sh`) wired into `.github/workflows/ci.yml`.
- **Platform deployment guides (`README*.md`, `docs/deploy*.md`)**:
  - Rewrote Quick Start with one-command installation and web first-run admin setup as primary paths (manual Docker Compose and CLI `useradd` as alternatives).
  - Rewrote the Synology NAS guide for a GUI-first Container Manager workflow (paste-ready `docker-compose.yml`, non-SSH UID/GID lookup, reading `data/setup-code.txt` via File Station, and DSM Reverse Proxy + HTTPS certificate).
  - Added dedicated Windows (Docker Desktop + PowerShell) and macOS (Docker Desktop / OrbStack) deployment sections, plus troubleshooting for LAN access, setup codes, and slow registry pulls.

### Fixed
- **Cross-platform Docker Compose & manual steps**:
  - Replaced GNU-only `sed -i` in manual deployment snippets with portable `sed ... > .env.tmp && mv .env.tmp .env` compatible with macOS BSD `sed`.
  - Quoted `MUSIC_DIR` bind mount in `docker-compose.yml`, added `COMPOSE_PROJECT_NAME=smplayer` to prevent empty project names in Chinese-only install directories, and clarified `UID/GID` and Windows path usage in `docker-compose.yml` and `.env.example`.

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
