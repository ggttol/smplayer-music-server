# SMPlayer Music Server Deployment Guide (English)

**English Deployment Guide** | [中文部署指南](deploy.zh-CN.md) | [Back to README](../README.en.md)

> **Important Notice**: This project does not provide any music content; it only provides technical support. Users supply their own music files and are responsible for having the legal right to use them.  
> **Disambiguation**: This project is an independent self-hosted music server and is not affiliated with the SMPlayer video player (`smplayer.info`).

---

## Table of Contents

1. [Prerequisites](#1-prerequisites)
2. [Docker Compose Deployment](#2-docker-compose-deployment)
3. [Synology NAS Deployment](#3-synology-nas-deployment)
4. [Debian / Ubuntu Binary + systemd Deployment](#4-debian--ubuntu-binary--systemd-deployment)
5. [Building from Source (macOS / Linux)](#5-building-from-source-macos--linux)
6. [Reverse Proxy & HTTPS (Caddy / nginx)](#6-reverse-proxy--https-caddy--nginx)
7. [Remote Access Recommendations](#7-remote-access-recommendations)
8. [Creating Admins & Inviting Users](#8-creating-admins--inviting-users)
9. [Connecting Clients](#9-connecting-clients)
10. [Upgrade, Backup & Restore](#10-upgrade-backup--restore)
11. [Migration](#11-migration)
12. [Advanced Mode: CloudDrive2 (Experimental)](#12-advanced-mode-clouddrive2-experimental)
13. [Troubleshooting](#13-troubleshooting)

---

## 1. Prerequisites

- **OS & Architecture**: Linux (`amd64` / `arm64`) or macOS (from source), with at least 512 MB available RAM and disk space for the transcode cache.
- **Runtime Dependencies**:
  - Docker images already bundle `ffmpeg`, `ffprobe`, and `fonts-noto-cjk` (used for rendering fallback album artwork). Only Docker Engine and Docker Compose v2 are required on the host.
  - For binary deployments, install `ffmpeg` and `fonts-noto-cjk` on the host.
- **Music Directory Preparation**:
  - SMPlayer Music Server accesses your music folders strictly **read-only** and never modifies, renames, or deletes audio files.
  - Embedded tags are preferred; for untagged files, the following layout is recommended (fictional example):

```text
/srv/music/
├── Sample Artist A/
│   └── Sample Album/
│       ├── cover.jpg
│       ├── 01 Sample Track One.flac
│       ├── 01 Sample Track One.lrc
│       └── 02 Sample Track Two.flac
└── Sample Artist B/
    └── Double Disc Example/
        ├── CD1/
        │   └── 01 Overture.mp3
        └── CD2/
            └── 01 Finale.mp3
```

---

## 2. Docker Compose Deployment

The commands below can be copied and run verbatim on Debian 13 (`amd64` / `arm64`) and other mainstream Linux distributions.

### 2.1 Option A: Pull Prebuilt Image (`ghcr.io`)

```bash
mkdir -p smplayer-deploy/config smplayer-deploy/data smplayer-deploy/music
cd smplayer-deploy

curl -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/docker-compose.yml
curl -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/config.example.json
curl -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/.env.example

cp config.example.json config/config.json
cp .env.example .env
```

Edit `.env` (for example, set `MUSIC_DIR` to your host music folder and set `TZ`), ensure `./data` permissions match the container user, and start:

```bash
# Let the container write to ./data: root hands it to 1000:1000, other users put their UID/GID into .env
if [ "$(id -u)" -eq 0 ]; then chown -R 1000:1000 data; else sed -i "s/^SMPLAYER_UID=.*/SMPLAYER_UID=$(id -u)/; s/^SMPLAYER_GID=.*/SMPLAYER_GID=$(id -g)/" .env; fi

docker compose pull
docker compose up -d
```

### 2.2 Option B: Build Locally from Source (Before First Release or Custom Builds)

If the prebuilt image has not been published to `ghcr.io` yet or you want to build locally from source:

```bash
git clone https://github.com/ggttol/smplayer-music-server.git
cd smplayer-music-server

mkdir -p config data music
cp config.example.json config/config.json
cp .env.example .env
if [ "$(id -u)" -eq 0 ]; then chown -R 1000:1000 data; else sed -i "s/^SMPLAYER_UID=.*/SMPLAYER_UID=$(id -u)/; s/^SMPLAYER_GID=.*/SMPLAYER_GID=$(id -g)/" .env; fi

# Uses official upstream sources by default (deb.debian.org / proxy.golang.org / registry.npmjs.org)
docker compose up -d --build
```

> **Optional Mirror Build Args**: Optional mirrors (`APT_MIRROR`, `GOPROXY`, `NPM_REGISTRY`) can be configured in `.env` before running `docker compose build --no-cache && docker compose up -d`. Leaving them unset uses official upstream registries.

### 2.3 Verify & Create Initial Administrator

```bash
# Check container health and logs
docker compose ps
docker compose logs --tail=50 smplayer

# Check health endpoint
curl -fsS http://127.0.0.1:18100/api/health

# Create the first admin interactively (password >= 8 characters)
docker compose exec smplayer smplayer useradd -config /config/config.json -admin admin
```

> **Networking & Reverse-Proxy Notes**:
> - By default, `docker-compose.yml` binds only to **`127.0.0.1:18100`** (localhost only).
> - To allow direct access from **other devices on a trusted LAN**, set `SMPLAYER_BIND=0.0.0.0:18100` in `.env` and re-run `docker compose up -d` (using a reverse proxy with HTTPS is strongly recommended).
> - When running Docker behind a host Caddy/nginx reverse proxy, you **must configure `trusted_proxies`** in `config/config.json` (including the Docker bridge subnet, e.g. `["127.0.0.1", "::1", "172.16.0.0/12"]`) and set `"secure_cookies": true`; otherwise all requests appear to originate from the bridge gateway IP and **all users share one login failure rate-limit bucket**.
> - **Automatic Daily Backups**: The container entrypoint (`deploy/docker/entrypoint.sh`) automatically runs `smplayer backup` daily at `04:17` (in the container's `TZ` timezone), retaining the newest `BACKUP_KEEP` (default 14) snapshots in `./data/backup/`.

---

## 3. Synology NAS Deployment

1. In File Station, create persistent folders such as `<volume>/docker/smplayer/config` and `<volume>/docker/smplayer/data` (adjust volume path to match your NAS).
2. Copy [config.example.json](../config.example.json) into `config/config.json` (keeping `"music_dirs": ["/music"]`).
3. Ensure your Synology user has read-write permissions on `data` and **read-only** permissions on your music shared folder. Find your UID/GID via SSH (`id <username>`, e.g., `1026:100`) and set `SMPLAYER_UID` and `SMPLAYER_GID` in `.env`.
4. Open **Container Manager -> Project -> Create**:
   - Place [docker-compose.yml](../docker-compose.yml) and `.env` in the project folder;
   - Point `MUSIC_DIR` in `.env` to your music shared folder (kept mounted `:ro`);
   - If exposing via Synology Reverse Proxy (Control Panel -> Login Portal -> Advanced -> Reverse Proxy), keep `SMPLAYER_BIND=127.0.0.1:18100` and set `"secure_cookies": true` in `config/config.json`;
   - Build and start the project.
5. Over SSH in the project directory, create the initial admin:
   ```bash
   sudo docker compose exec smplayer smplayer useradd -config /config/config.json -admin admin
   ```

---

## 4. Debian / Ubuntu Binary + systemd Deployment

Tested target structure for Debian 13 / Ubuntu 24.04:

### 4.1 Install Dependencies & Create System User

```bash
sudo apt-get update
sudo apt-get install -y --no-install-recommends ffmpeg fonts-noto-cjk ca-certificates

sudo useradd --system --home-dir /var/lib/smplayer --create-home --shell /usr/sbin/nologin smplayer
sudo mkdir -p /etc/smplayer /var/lib/smplayer
sudo chown -R smplayer:smplayer /var/lib/smplayer
```

### 4.2 Download Prebuilt Binary Release & Install Config

Download the matching architecture (`amd64` or `arm64`) tarball and `SHA256SUMS` from [GitHub Releases](https://github.com/ggttol/smplayer-music-server/releases) (each archive includes `smplayer`, `LICENSE`, `config.example.json`, and `deploy/systemd/*`; or compile from source per Section 5):

```bash
VERSION=v1.0.0          # Replace with the latest release tag
ARCH=amd64              # Use arm64 for ARM64 servers
PKG="smplayer-${VERSION}-linux-${ARCH}.tar.gz"

curl -fsSLO "https://github.com/ggttol/smplayer-music-server/releases/download/${VERSION}/${PKG}"
curl -fsSLO "https://github.com/ggttol/smplayer-music-server/releases/download/${VERSION}/SHA256SUMS"
sha256sum -c --ignore-missing SHA256SUMS

tar -xzf "${PKG}"
cd "smplayer-${VERSION}-linux-${ARCH}"

sudo install -m 0755 ./smplayer /usr/local/bin/smplayer
sudo install -m 0640 -o root -g smplayer ./config.example.json /etc/smplayer/config.json
```

Edit `/etc/smplayer/config.json` to match your environment (in particular `listen`, `data_dir`, `music_dirs`, plus `secure_cookies` and `trusted_proxies` behind HTTPS reverse proxies):

```json
{
  "listen": "127.0.0.1:18100",
  "data_dir": "/var/lib/smplayer",
  "library": "local",
  "music_dirs": ["/srv/music"],
  "online_metadata": false,
  "secure_cookies": true,
  "trusted_proxies": ["127.0.0.1", "::1"]
}
```

Ensure the `smplayer` system user has read-only access to `/srv/music`.

### 4.3 Create Admin, Initial Scan & Enable systemd Units

```bash
# Create the initial admin
sudo -u smplayer /usr/local/bin/smplayer useradd -config /etc/smplayer/config.json -admin admin

# Optional: perform an initial library scan before starting the daemon
sudo -u smplayer /usr/local/bin/smplayer scan -config /etc/smplayer/config.json

# Install service and daily backup timer
sudo install -m 0644 deploy/systemd/smplayer.service /etc/systemd/system/
sudo install -m 0644 deploy/systemd/smplayer-backup.service /etc/systemd/system/
sudo install -m 0644 deploy/systemd/smplayer-backup.timer /etc/systemd/system/

sudo systemctl daemon-reload
sudo systemctl enable --now smplayer.service smplayer-backup.timer
sudo systemctl status smplayer.service
```

---

## 5. Building from Source (macOS / Linux)

Build requirements: **Go 1.27+** and **Node.js 24.x** (with `npm`).

```bash
git clone https://github.com/ggttol/smplayer-music-server.git
cd smplayer-music-server

# 1. Build embedded Web player and Admin console
(cd web && npm ci && npm run build)
(cd admin && npm ci && npm run build)

# 2. Build static Go binary (no dependency on prior git history)
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=v1.0.0" -o smplayer ./cmd/smplayer

# Verify version
./smplayer version
```

Cross-compilation example (e.g., building Linux `amd64` on macOS):

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -ldflags "-s -w -X main.version=v1.0.0" -o smplayer-linux-amd64 ./cmd/smplayer
```

Quick local run:

```bash
mkdir -p ./local-data
cat > ./local-config.json <<'EOF'
{
  "listen": "127.0.0.1:18100",
  "data_dir": "./local-data",
  "library": "local",
  "music_dirs": ["/path/to/your/music"],
  "online_metadata": false,
  "secure_cookies": false
}
EOF
./smplayer useradd -config ./local-config.json -admin admin
./smplayer serve -config ./local-config.json
```

---

## 6. Reverse Proxy & HTTPS (Caddy / nginx)

Always serve SMPlayer over **HTTPS** when accessed beyond localhost (and mandatory for Subsonic clients).

### 6.1 Configure `secure_cookies` & `trusted_proxies`

In `config.json`:

- Set `"secure_cookies": true`;
- Configure `"trusted_proxies"` to match your reverse proxy:
  - **Binary / systemd behind local proxy**: `"trusted_proxies": ["127.0.0.1", "::1"]`;
  - **Docker bridge network behind host Caddy/nginx**: traffic arriving in the container originates from the Docker bridge gateway (e.g., `172.18.0.1`). Check `docker network inspect` and add your bridge subnet, such as `"trusted_proxies": ["127.0.0.1", "::1", "172.16.0.0/12"]`.
  - Never add public IP ranges to `trusted_proxies`, or attackers could spoof `X-Forwarded-For` to bypass rate limits. Client IP resolution reads `X-Forwarded-For` only and **always ignores `X-Real-IP`**.

### 6.2 Caddy Example

See [deploy/caddy/Caddyfile.example](../deploy/caddy/Caddyfile.example):

```caddyfile
music.example.com {
	encode zstd gzip
	reverse_proxy 127.0.0.1:18100 {
		flush_interval -1
	}
	header {
		Strict-Transport-Security "max-age=31536000"
		X-Content-Type-Options "nosniff"
		Referrer-Policy "strict-origin-when-cross-origin"
	}
}
```

### 6.3 nginx Example

See [deploy/nginx/smplayer.conf.example](../deploy/nginx/smplayer.conf.example). Essential directives:
- `proxy_http_version 1.1;`
- `proxy_set_header X-Forwarded-For $remote_addr;` (overwrite instead of appending untrusted client headers)
- `proxy_buffering off;` and `proxy_request_buffering off;` (ensures smooth streaming, Range seeks, and long transcodes)
- `proxy_read_timeout 600s;`

### 6.4 Built-In TLS (Without a Reverse Proxy)

You can terminate TLS directly in SMPlayer by setting `tls_cert` and `tls_key` in `config.json` (PEM files, hot-reloaded on update; plain HTTP on the same port redirects to HTTPS and `Secure` cookies are enabled automatically).

---

## 7. Remote Access Recommendations

- **Most Secure (Recommended)**: Keep the server private without exposing public ports, and connect through a private encrypted mesh/VPN such as WireGuard or Tailscale.
- **Public Domain + HTTPS**: Use a dedicated domain with Caddy or nginx automatic TLS, block direct external access to port `18100` at the firewall, and expose only `443` (plus `80` for ACME HTTP-01 challenges).
- **Accounts & Rate Limiting**: Keep invite-only registration enabled (default), assign strong 8+ character passwords per user, and verify `trusted_proxies` so rate limiting tracks real client IPs.

---

## 8. Creating Admins & Inviting Users

### 8.1 First Administrator (Two Options)

1. **Interactive CLI (Recommended)**:
   - Docker: `docker compose exec smplayer smplayer useradd -config /config/config.json -admin admin`
   - Binary: `sudo -u smplayer smplayer useradd -config /etc/smplayer/config.json -admin admin`
2. **One-Time Environment Variables (Effective Only When 0 Users Exist)**:
   - Temporarily set `SMPLAYER_ADMIN_USER` and `SMPLAYER_ADMIN_PASSWORD` (8+ characters) in `.env` and uncomment the `environment` lines in `docker-compose.yml`.
   - Once the initial admin is created, **immediately remove the password variables and recreate the container**. Once any user exists, these variables are ignored so strangers cannot claim admin access.

### 8.2 Inviting Family & Managing Users

- Sign in to `/admin/` -> **Users** to generate invite codes or batch-create standard accounts.
- CLI invite generation: `smplayer invite -config /config/config.json -days 7`.
- Reset any user's password and revoke existing sessions: `smplayer passwd -config /config/config.json <username>`.

---

## 9. Connecting Clients

> Note: Only the server is open source (`AGPL-3.0-only`). Official SMPlayer Apple and Android clients are closed-source.

- **Web Player**: Open `https://music.example.com/` and sign in with your account credentials.
- **SMPlayer for iPhone / iPad / Mac / Apple TV (App Store, v1.1.0) & Apple Watch**:
  1. Install SMPlayer from the [App Store](https://apps.apple.com/cn/app/id6828838119) (the Apple Watch companion installs with the iPhone app);
  2. Add your server URL (`https://music.example.com`), username, and password.
- **SMPlayer for Android (v1.0.8)**:
  1. Download from [https://smplayer.gaotao.vip](https://smplayer.gaotao.vip);
  2. Connect to your SMPlayer server using its URL, username, and password.
- **Third-Party Subsonic Clients (Feishin, Symfonium, Amperfy, etc.)**:
  - Server URL: `https://music.example.com`
  - Authentication mode: **Select Legacy / Plain Password authentication**.
  - **Important Security Notice**: Because the server stores only one-way `bcrypt` password hashes, the Subsonic endpoint **supports password auth (`p=` or `enc:`) only, and does NOT support `token + salt` (MD5) or `apiKey`**. Always connect over HTTPS.

---

## 10. Upgrade, Backup & Restore

### 10.1 Upgrading

- **Docker (Prebuilt Image)**:
  ```bash
  docker compose pull
  docker compose up -d
  ```
- **Docker (Local Source Build)**:
  ```bash
  git pull
  docker compose up -d --build
  ```
- **Binary + systemd**: Take a backup first, replace `/usr/local/bin/smplayer`, and run `sudo systemctl restart smplayer`. SQLite schema migrations run automatically on startup.

### 10.2 Backups

Snapshots include all accounts, favorites, playlists, play history, lyric caches, and library index (excluding audio files and transcode cache):

- **Automated Backups**: Both Docker and systemd deployments run `smplayer backup` daily at `04:17`, keeping the newest 14 snapshots in `<data_dir>/backup/smplayer-YYYYMMDD-HHMMSS.db`.
- **Manual CLI**: `smplayer backup -config /config/config.json -keep 14`
- **Admin Console**: Open `/admin/` -> **System** to trigger or download snapshots.

### 10.3 Restore

```bash
# 1. Stop the server first
docker compose stop smplayer   # or sudo systemctl stop smplayer

# 2. Replace the database and remove stale WAL/SHM files
cp data/backup/smplayer-YYYYMMDD-HHMMSS.db data/smplayer.db
rm -f data/smplayer.db-wal data/smplayer.db-shm
[ "$(id -u)" -eq 0 ] && chown 1000:1000 data/smplayer.db || true

# 3. Start the server again
docker compose start smplayer  # or sudo systemctl start smplayer
```

---

## 11. Migration

- **Server-to-Server Migration**: Stop the old server, copy `config/`, `data/smplayer.db`, `data/secret.key` (and optionally `data/art/`; `data/cache/` regenerates automatically), mount `music_dirs` in the same order on the new host, and start.
- **Moving or Renaming Music Files**: When file bytes remain unchanged, rescans match moved/renamed files by kind, size, and content fingerprint to preserve track IDs, favorites, playlists, and play history.
- **Compilation Moves & Tag Changes**:
  - Compilations without an album artist are scoped per directory (keeping `CD1`/`CD2` subdirs merged). Moving a compilation folder while file bytes stay unchanged preserves its album ID (modifying file bytes at the same time creates a new album ID).
  - Editing `album` or `album_artist` tags produces a new derived album ID.
- **Important**: When multiple directories are listed in `music_dirs`, stored relative paths include the root index (`0/...`, `1/...`). Keep the array order consistent during migrations.

---

## 12. Advanced Mode: CloudDrive2 (Experimental)

> **Experimental Notice**: The local directory mode (`library: "local"`) is the recommended default. `cd2` mode is retained for compatibility with legacy CloudDrive2 deployments; because external catalog database generators are not part of this repository, `cd2` mode is marked **experimental**.

See [deploy/cd2/config.cd2.example.json](../deploy/cd2/config.cd2.example.json). Key fields:
- `"library": "cd2"`
- `"cd2_url"`: local CloudDrive2 HTTP URL (e.g., `"http://127.0.0.1:19798"`)
- `"cd2_token"`: recommended to pass via the `SMPLAYER_CD2_TOKEN` environment variable
- `"cd2_root"`: remote music root path inside CloudDrive2
- `"catalog_db"`: read-only SQLite catalog database path imported via `smplayer import -config ...`

Expected minimum tables in `catalog_db`:

- `artists(id INTEGER, name TEXT, folder_cid TEXT)`
- `albums(id INTEGER, artist_id INTEGER, title TEXT, year INTEGER, edition TEXT, format TEXT, folder_cid TEXT, path TEXT, cover_fid TEXT, kind TEXT, total_bytes INTEGER)`
- `files(fid TEXT, path TEXT, name TEXT, ext TEXT, size INTEGER, kind TEXT, role TEXT, parent_cid TEXT, artist_id INTEGER, album_id INTEGER, sha1 TEXT, title TEXT, all_artists TEXT, disc INTEGER, confidence REAL, tag_title TEXT, tag_artist TEXT, tag_album TEXT)` (`kind` in `'audio'`, `'video'`, `'image'`, `'sidecar'`)

---

## 13. Troubleshooting

- **`permission denied` opening `/data/smplayer.db` in Docker**: The container runs as non-root `1000:1000`. Run `chown -R 1000:1000 data` or adjust `SMPLAYER_UID`/`SMPLAYER_GID` in `.env` to match your host directory owner.
- **Redirected back to login immediately after signing in**: Usually caused by `"secure_cookies": true` over plain `http://`. Access over HTTPS, or temporarily set `secure_cookies` to `false` for local LAN HTTP testing.
- **All clients show the proxy or Docker bridge IP (or hit shared rate limits)**: Add your reverse proxy IP or Docker bridge subnet to `trusted_proxies` in `config.json`, and confirm the proxy sends `X-Forwarded-For` (`X-Real-IP` is ignored).
- **Scan reports empty/unreadable directory or refuses a mass deletion**: Built-in safety guards protect unreadable subtrees, zero-audio roots (even with `.DS_Store`, `lost+found`, or `@eaDir`), emptied nested mount points (e.g. `/music/diskA`), and single-scan removals exceeding 50% and 20 existing tracks. If a mount detached, restore it and rescan; if you intentionally deleted a large batch of files, run `smplayer scan -config /config/config.json -allow-removals` or confirm in the Admin console **Rescan Library** prompt.
- **No online lyrics, artist photos, or curated playlists**: `online_metadata` defaults to `false`. Review the [network behavior & ToS notice in README.en.md](../README.en.md#default-network-behavior--online_metadata), then set `"online_metadata": true` in `config.json` and restart if desired.
- **Certain formats fail to play**: For binary installs, verify `ffmpeg -version` works for the service user or set `"ffmpeg"` to its absolute path.
- **Garbled text in CUE sheets**: UTF-8, GBK, Shift-JIS, and Big5 are auto-detected; convert badly encoded CUE files to UTF-8 locally and rescan.
