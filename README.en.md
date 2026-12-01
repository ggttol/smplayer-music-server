# SMPlayer Music Server

**English** | [简体中文](README.md)

> **Important Notice**: This project does not provide any music content; it only provides technical support. Users supply their own music files and are responsible for having the legal right to use them.  
> **Disambiguation**: This project is an independent self-hosted music server and is not affiliated with, nor an official server for, the SMPlayer video player (`smplayer.info`).

SMPlayer Music Server is an open-source, lightweight, self-hosted personal music server (single Go binary + SQLite + embedded Web player and admin console). It lets individuals and households stream their own local music files stored on a personal server or NAS via browsers, SMPlayer apps, and Subsonic-compatible clients.

---

## Key Features

- **Read-Only Local Music Library (Default)**: Scans one or more local music directories (mounted read-only `:ro` in Docker). Supports MP3, FLAC, WAV, APE, DSF, DFF, DTS, M4A, AAC, OGG, OPUS, WMA, AIFF, WV, and ALAC, plus folder/embedded artwork, `.lrc` sidecar lyrics, `.cue` sheet splitting, and local MV videos.
- **Stable IDs & Multi-Layer Safety Guards**: Skips unchanged files by size and modification time; preserves track IDs across moves/renames via size and content fingerprinting; protects unreadable subtrees, zero-audio roots, emptied nested mount points, and blocks mass deletions (>50% and >20 tracks in a single scan) until explicitly confirmed.
- **On-Demand Transcoding & Range Streaming**: Supports HTTP Range seeking for native formats and on-the-fly `ffmpeg` transcoding with disk caching for APE, DSD, DTS, WAV, and CUE tracks, plus ReplayGain 2.0 loudness analysis.
- **Single Binary with Embedded Web & Admin UIs**: Includes a responsive Web player (`/`) and an admin console (`/admin/`) for user management, invite codes, account expiration, background job status, and SQLite snapshots.
- **Subsonic-Compatible API**: Exposes `/rest/*` endpoints compatible with SMPlayer native apps and third-party Subsonic clients.
- **Offline-First by Default**: In open-source/local mode, `online_metadata` defaults to `false` so no proactive third-party metadata requests are sent unless explicitly enabled.

---

## Architecture

```text
+-------------------------------------------------------------------+
|               Web Browser / Native Clients / Subsonic Apps        |
+---------------------------------+---------------------------------+
                                  | HTTPS (strongly recommended, required for Subsonic)
                                  v
+-------------------------------------------------------------------+
|                 Reverse Proxy (Caddy / nginx, TLS)                |
+---------------------------------+---------------------------------+
                                  | HTTP (127.0.0.1:18100)
                                  v
+-------------------------------------------------------------------+
|                SMPlayer Music Server (Single Go Binary)             |
|  - Web Player (/)           - Admin Console (/admin/)             |
|  - JSON API (/api/*)        - Subsonic API (/rest/*)              |
|  - Local Incremental Scan   - ffmpeg Transcoding & Loudness       |
+---------------+-----------------------------------+---------------+
                | Read-only (:ro)                   | Read-write
                v                                   v
   +-------------------------+         +---------------------------+
   |   Local Music (/music)  |         |    Data Directory (/data) |
   |  (User-supplied files)  |         |  smplayer.db / cache /    |
   +-------------------------+         |  art / backup             |
                                       +---------------------------+
```

---

## 5-Minute Quick Start (Docker Compose)

> For detailed instructions (Synology NAS GUI setup, Windows Docker Desktop, macOS, Debian/Ubuntu binary + systemd, building from source, Caddy/nginx HTTPS, backup & restore, migration, and troubleshooting), see the [English Deployment Guide](docs/deploy.en.md) ([中文部署指南](docs/deploy.zh-CN.md)).

### Option A: One-Command Install (Recommended, Linux / macOS)

With Docker and Docker Compose v2 installed, run:

```bash
curl -fsSL https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/install.sh | sh
```

Prefer inspecting the script before running it (recommended):

```bash
curl -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/install.sh
less install.sh
sh install.sh
```

> **What `install.sh` Does & Does Not Do**:
> - **Does**: Checks Docker and Docker Compose v2; asks for install directory (default `./smplayer-music-server`), local music directory (supports spaces and Unicode, mounted read-only `:ro`), LAN access (default enabled), port (default `18100`), and timezone; validates and writes `config/config.json`, `.env`, and `docker-compose.yml` with matching `UID/GID` and `data/` permissions; starts the container, waits for health check, and prints local/LAN URLs, the first-run setup code, and common commands. Re-running on an existing install automatically **upgrades** the image only without touching existing config or data. Supports `--yes` and env vars for unattended runs (`sh install.sh --help`).
> - **Does NOT**: **Never installs Docker automatically, never modifies firewall or router rules, never alters or deletes your music files, and never deletes existing user data**.
> - On Windows, see [Windows (Docker Desktop) Deployment](docs/deploy.en.md#4-windows-deployment-docker-desktop); on Synology NAS, see [Synology NAS GUI Deployment](docs/deploy.en.md#3-synology-nas-deployment).

### Option B: Manual Docker Compose Deployment (Alternative)

#### Pull Prebuilt Image (`ghcr.io`)

```bash
mkdir -p smplayer-music-server/config smplayer-music-server/data smplayer-music-server/music
cd smplayer-music-server

curl -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/docker-compose.yml
curl -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/config.example.json
curl -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/.env.example

cp config.example.json config/config.json
cp .env.example .env
# Edit .env as needed (MUSIC_DIR, SMPLAYER_BIND, TZ).
# On Linux, align ./data permissions (portable across Linux & macOS; Docker Desktop/OrbStack work with default 1000:1000):
if [ "$(id -u)" -eq 0 ]; then
  chown -R 1000:1000 data
else
  sed "s/^SMPLAYER_UID=.*/SMPLAYER_UID=$(id -u)/; s/^SMPLAYER_GID=.*/SMPLAYER_GID=$(id -g)/" .env > .env.tmp && mv .env.tmp .env
fi

docker compose pull
docker compose up -d
```

#### Build Locally from Source (or Custom Builds)

```bash
git clone https://github.com/ggttol/smplayer-music-server.git
cd smplayer-music-server

mkdir -p config data music
cp config.example.json config/config.json
cp .env.example .env
if [ "$(id -u)" -eq 0 ]; then
  chown -R 1000:1000 data
else
  sed "s/^SMPLAYER_UID=.*/SMPLAYER_UID=$(id -u)/; s/^SMPLAYER_GID=.*/SMPLAYER_GID=$(id -g)/" .env > .env.tmp && mv .env.tmp .env
fi

# Official upstream package sources are used by default; optional build args can be set in .env
docker compose up -d --build
```

### Create the First Administrator (Web Setup Primary) & Verify

1. **First-Run Web Setup (Recommended)**: On first boot with 0 users, the server generates a one-time setup code printed to container logs and saved to `data/setup-code.txt` (`install.sh` also displays it directly). Open the web URL (e.g. `http://127.0.0.1:18100/` or your LAN URL), enter the setup code to create the first admin and sign in automatically. The code is invalidated immediately afterward.
2. **CLI Creation (Alternative)**:
   ```bash
   # Verify health endpoint
   curl -fsS http://127.0.0.1:18100/api/health

   # Create the initial admin account interactively (password must be at least 8 characters)
   docker compose exec smplayer smplayer useradd -config /config/config.json -admin admin
   ```

> **Networking & Reverse-Proxy Notes**:
> - `install.sh` enables LAN access by default (`SMPLAYER_BIND=0.0.0.0:18100`, `secure_cookies: false`). The manual `.env.example` template defaults to **`127.0.0.1:18100`** (localhost only); set `SMPLAYER_BIND=0.0.0.0:18100` in `.env` and re-run `docker compose up -d` for direct LAN access.
> - **HTTPS is mandatory for public internet access and Subsonic clients**. When running Docker behind a host Caddy/nginx reverse proxy, you **must configure `trusted_proxies`** in `config/config.json` (including the Docker bridge subnet, e.g. `["127.0.0.1", "::1", "172.16.0.0/12"]`) and set `"secure_cookies": true`; otherwise every request appears to come from the bridge gateway IP and **all users share a single login failure rate-limit bucket**. See [Reverse Proxy & HTTPS](docs/deploy.en.md#8-reverse-proxy--https-caddy--nginx).

---

## Configuration Reference (`config.json`)

See [config.example.json](config.example.json) for a full template. Every key below matches `internal/config/config.go` directly:

| Key | Type | Default | Description |
| --- | --- | --- | --- |
| `listen` | `string` | `"127.0.0.1:18100"` | Bind address (`"0.0.0.0:18100"` inside the Docker example config) |
| `data_dir` | `string` | Required | Data directory for `smplayer.db`, `secret.key`, `cache/`, `art/`, `backup/` |
| `library` | `string` | `"local"` (`"cd2"` if omitted with `cd2_url` set) | Library backend: `"local"` (default) or `"cd2"` (advanced CloudDrive2 mode) |
| `music_dirs` | `string[]` | Required in `local` mode | Read-only local music root directories (e.g. `["/music"]`) |
| `scan_interval_hours` | `int` | `6` | Periodic local incremental rescan interval in hours (`0` disables) |
| `scan_workers` | `int` | `6` (range `1`–`9`) | Concurrent `ffprobe` metadata workers |
| `cache_max_gb` | `int` | `100` | Maximum transcode cache size in GB (LRU evicted when full) |
| `ffmpeg` | `string` | `"ffmpeg"` | Path to `ffmpeg` (`ffprobe` is resolved alongside it or from `PATH`) |
| `online_metadata` | `bool` | `false` in open-source/local mode; `true` for legacy CD2 configs when omitted | Master switch for all proactive third-party metadata lookups |
| `lyrics_proxy` | `string` | `""` | Optional HTTP/SOCKS5 proxy URL for podcasts or external metadata hosts |
| `secure_cookies` | `bool` | `false` | Adds the `Secure` attribute to session cookies; set `true` behind HTTPS (automatically enabled when `tls_cert` is set) |
| `trusted_proxies` | `string[]` | `[]` | Trusted reverse-proxy IPs or CIDRs (e.g. `["127.0.0.1", "::1"]`); `X-Forwarded-For` is ignored unless the peer matches, and `X-Real-IP` is always ignored |
| `tls_cert` / `tls_key` | `string` | `""` | Optional built-in TLS certificate and key PEM paths (hot-reloaded on change; plain HTTP on the same port redirects to HTTPS) |
| `public_url` | `string` | `""` | Optional external base URL |
| `source_url` | `string` | `"https://github.com/ggttol/smplayer-music-server"` | Source code link shown in the Web player and Admin UI (AGPL-3.0 Section 13) |
| `cd2_url` / `cd2_token` / `cd2_root` / `catalog_db` / `cd2_interval` / `cd2_clock_file` / `cd2_template` / `scan_ignore_playback` | — | — | Advanced `library: "cd2"` mode options; `cd2_token` can also be supplied via `SMPLAYER_CD2_TOKEN` |

---

## Default Network Behavior & `online_metadata`

To protect privacy and minimize third-party dependencies, **`online_metadata` defaults to `false`** in open-source/local deployments:

- **When `online_metadata` is `false` (default)**:
  - The server makes **zero** proactive requests to third-party metadata services.
  - Artwork uses folder cover images, embedded track pictures, and locally rendered fallback covers; lyrics use local `.lrc` sidecar files and embedded lyric tags only. Artist portraits, top-song/alias enrichment, and curated online playlist matching are skipped.
  - User-added Podcast RSS feeds and Internet Radio stream URLs are explicitly requested by the user and remain functional.
- **When `online_metadata` is set to `true`**:
  - The server queries the following third-party services for metadata enrichment only (never downloading or distributing audio files):
    - Online lyrics: `lrclib.net`, `music.163.com`, `c.y.qq.com` / `u.y.qq.com`, `lyrics.kugou.com`
    - Artist photos, aliases/top songs, album & MV covers, curated playlist matching: `music.163.com`, `c.y.qq.com` / `y.gtimg.cn`, `api.deezer.com`, `zh.wikipedia.org`, `www.wikidata.org` (and Wikimedia image hosts)
  - **Terms of Service Notice**: Availability, rate limits, and Terms of Service of third-party providers are controlled solely by those providers. Operators who opt into `online_metadata: true` assume full responsibility for compliance with applicable third-party terms.
- **Backward Compatibility**: Legacy `cd2` configs (where `cd2_url` is set and both `library` and `online_metadata` are omitted) default to `online_metadata: true` so existing deployments behave unchanged.
- The active `online_metadata` state is displayed in both the Web player (`Settings -> Appearance & Lyrics`) and the Admin console (`Overview` and `System`).

---

## Clients & Open-Source Scope

> **Note**: Only **SMPlayer Music Server** in this repository is open source (`AGPL-3.0-only`). The official Apple and Android SMPlayer client applications are closed-source and their source code is not included here.

- **Web Player**: Built directly into the server binary; open your server URL in any modern browser.
- **iPhone / iPad / Mac / Apple TV (SMPlayer official client, closed-source)**: Available on the [App Store](https://apps.apple.com/cn/app/id6828838119) (currently v1.1.0); **Apple Watch** installs alongside the iPhone app.
- **Android (SMPlayer official client, closed-source)**: Available via [https://smplayer.gaotao.vip](https://smplayer.gaotao.vip) (currently v1.0.8).
- **Third-Party Subsonic Clients**: Compatible with Feishin, Symfonium, Amperfy, and other Subsonic API clients.

---

## Security

1. **Password Storage**: User passwords are stored solely as one-way `bcrypt` hashes (`users.pass_hash`). There is **no plaintext or reversible password storage** (legacy `app_pass_enc` / `login_pass_enc` columns were cleared in schema migration v9 and are never read or written). Session tokens are stored as SHA-256 hashes.
2. **HTTPS Required for Subsonic**: Because reversible passwords are not stored, the Subsonic endpoint accepts password authentication only (`p=` plain or `enc:` hex), not `token + salt` (MD5) or `apiKey`. Always deploy behind HTTPS (Caddy/nginx reverse proxy or built-in TLS).
3. **Safe Initial Setup**: No default password exists and strangers cannot self-register as administrators. When 0 users exist, startup generates a one-time high-entropy setup code logged locally and written to `data/setup-code.txt` (`0600`) for web first-run setup (constant-time comparison, global failed-attempt invalidation, immediately deleted once the first user is created). Interactive CLI `smplayer useradd -admin` and one-time `SMPLAYER_ADMIN_USER` / `SMPLAYER_ADMIN_PASSWORD` environment variables remain available as alternatives.
4. **Spoof-Resistant Client IP Rate Limiting**: Login, registration, and Subsonic auth share rate limits. By default `X-Forwarded-For` is ignored and client-spoofable `X-Real-IP` is **always** ignored; configure `trusted_proxies` to match your reverse proxy so real client IPs are parsed right-to-left from `X-Forwarded-For` securely.
5. **Read-Only Music Access & Multi-Layer Safety Guards**: Music directories are opened strictly read-only with path-traversal and symlink-escape rejection. Unreadable subtrees, zero-audio roots (even when `.DS_Store` / `lost+found` / `@eaDir` remain), and emptied nested mount points preserve existing DB rows. If a scan would remove >50% and >20 existing audio files from a root, deletion is refused until confirmed via `smplayer scan -allow-removals` or the Admin console prompt.
6. Vulnerability reporting: see [SECURITY.md](SECURITY.md).

---

## FAQ

**Q: How should I organize my local music folders?**  
A: Files with proper embedded tags (ID3 / Vorbis Comments / MP4 tags) work in any directory structure. For untagged files, `Sample Artist A/Sample Album/01 Sample Track.flac` (with optional `CD1` / `Disc 2` folders for multi-disc releases) enables automatic artist, album, disc, and track-number inference. Same-titled compilations without an album artist in different directories stay separate albums, while `CD1`/`CD2` under the same compilation remain merged.

**Q: Do favorites and playlists survive rescans, moves, or tag edits?**  
A:
- Unchanged files are skipped by `(path, size, mtime)`.
- Moved or renamed files with unchanged bytes are matched by kind, size, and content fingerprint to preserve track IDs (and moved compilation folders reuse their previous album ID when track bytes stay unchanged). If bytes also change during a move, a new ID is created.
- Changing an album's `album` or `album_artist` tag produces a new album ID.

**Q: Will disconnecting a drive, permission errors, or accidental deletions wipe my library?**  
A: No. Missing/unreadable roots, zero-audio roots (even with non-audio junk such as `.DS_Store`, `lost+found`, or `@eaDir`), emptied nested mount points (e.g. `/music/diskA`), and permission-denied subtrees preserve existing database rows. Removing >50% and >20 tracks from a root in one scan is also blocked until you explicitly confirm with `smplayer scan -config <path> -allow-removals` or via the Admin console **Rescan Library** confirmation dialog.

**Q: Where can I get technical support?**  
A: Please open a GitHub Issue (see [CONTRIBUTING.md](CONTRIBUTING.md)). Technical support is provided exclusively through GitHub Issues; requests for music files, cloud share links, or cracks are not accepted.

---

## Disclaimer

- This project provides open-source self-hosted server software for technical purposes only. It **does not host, store, distribute, index, or recommend any music content, audio files, or download websites**.
- Users are solely responsible for supplying their own music files and ensuring they hold the legal right to use them under applicable copyright laws.
- GitHub Issues are strictly for software bug reports and technical discussion. **Requests for music resources, cloud drive share links, or software cracks are not accepted** and will be closed immediately.
- Operators who enable optional `online_metadata` lookups or subscribe to third-party podcast/radio URLs bear sole responsibility for complying with third-party Terms of Service.

---

## Contributing & Release Notes

- Contributing Guide: [CONTRIBUTING.md](CONTRIBUTING.md)
- Security Policy: [SECURITY.md](SECURITY.md)
- Changelog: [CHANGELOG.md](CHANGELOG.md)
- Third-Party Notices: [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)

---

## License

Copyright (C) ggttol.

This project is licensed under the **GNU Affero General Public License v3.0 only** (`AGPL-3.0-only`). See [LICENSE](LICENSE) for the full license text.

Per AGPL-3.0 Section 13, if you modify this program and run it for users over a network, you must offer those users access to the Corresponding Source of your modified version. You can configure `source_url` in `config.json` to update the Source link displayed in the Web player and Admin console.

See [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) for licenses and attributions of third-party libraries and embedded data files (including OpenCC and rime-cantonese).
