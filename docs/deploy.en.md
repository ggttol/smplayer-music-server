# SMPlayer Music Server Deployment Guide (English)

**English Deployment Guide** | [中文部署指南](deploy.zh-CN.md) | [Back to README](../README.en.md)

> **Important Notice**: This project does not provide any music content; it only provides technical support. Users supply their own music files and are responsible for having the legal right to use them.  
> **Disambiguation**: This project is an independent self-hosted music server and is not affiliated with the SMPlayer video player (`smplayer.info`).

---

## Table of Contents

1. [Prerequisites](#1-prerequisites)
2. [Quick Start: One-Command Install & Docker Compose](#2-quick-start-one-command-install--docker-compose)
3. [Synology NAS Deployment](#3-synology-nas-deployment)
4. [Windows Deployment (Docker Desktop)](#4-windows-deployment-docker-desktop)
5. [macOS Deployment (Docker Desktop / OrbStack)](#5-macos-deployment-docker-desktop--orbstack)
6. [Debian / Ubuntu Binary + systemd Deployment](#6-debian--ubuntu-binary--systemd-deployment)
7. [Building from Source (macOS / Linux)](#7-building-from-source-macos--linux)
8. [Reverse Proxy & HTTPS (Caddy / nginx)](#8-reverse-proxy--https-caddy--nginx)
9. [Remote Access Recommendations](#9-remote-access-recommendations)
10. [Creating Admins & Inviting Users](#10-creating-admins--inviting-users)
11. [Connecting Clients](#11-connecting-clients)
12. [Upgrade, Backup & Restore](#12-upgrade-backup--restore)
13. [Migration](#13-migration)
14. [Advanced Mode: CloudDrive2 (Experimental)](#14-advanced-mode-clouddrive2-experimental)
15. [Troubleshooting](#15-troubleshooting)

---

## 1. Prerequisites

- **OS & Architecture**: Linux (`amd64` / `arm64`), Synology NAS, Windows 10/11 (Docker Desktop), or macOS (Docker Desktop / OrbStack / from source), with at least 512 MB available RAM and disk space for the transcode cache.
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

## 2. Quick Start: One-Command Install & Docker Compose

### 2.1 One-Command Install (Recommended, Linux / macOS)

With Docker and Docker Compose v2 installed on Linux or macOS, run:

```bash
curl -fsSL https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/install.sh | sh
```

**Inspect the script before running (recommended)**:

```bash
curl -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/install.sh
less install.sh
sh install.sh
```

The script also supports unattended runs via `--yes` and options/environment variables (run `sh install.sh --help` for all options):

```bash
SMPLAYER_MUSIC_DIR="/srv/music" sh install.sh --yes --dir ./smplayer-music-server --lan yes --port 18100 --tz UTC
```

**What `install.sh` does**:
- Checks `docker` and `docker compose` (v2) availability (detects `sudo` requirement, stopped daemon, and legacy `docker-compose` v1);
- Prompts for install directory (default `./smplayer-music-server`), local music directory (must exist and be readable; supports spaces and Unicode), LAN access from other devices (default enabled -> `SMPLAYER_BIND=0.0.0.0:<port>`; choosing no binds `127.0.0.1:<port>`), port (default `18100`; warns and re-prompts if occupied), and timezone (defaults to system timezone);
- Automatically fills `UID/GID` and sets `./data` permissions, validates generated files before writing `config/config.json`, `.env`, and `docker-compose.yml` (`secure_cookies: false` for LAN HTTP, with a reminder that HTTPS is required for public access);
- Detects existing installations as **upgrades**: keeps `config/config.json`, `.env`, and `data/` untouched and updates only the container image;
- Starts the container, waits for health check, and prints local/LAN URLs, the first-run setup code, and common management commands.

**What `install.sh` does NOT do**:
- **Never installs Docker automatically** (prints official install links and exits if missing);
- **Never modifies host firewall or router rules**;
- **Never writes, renames, or deletes your music files** (always mounted `:ro`);
- **Never deletes user data**; any mid-way failure prints clear diagnostics and can be safely re-run.

### 2.2 Manual Docker Compose Deployment (Alternative)

The commands below work on Debian 13 (`amd64` / `arm64`), other mainstream Linux distributions, and macOS.

#### Option A: Pull Prebuilt Image (`ghcr.io`)

```bash
mkdir -p smplayer-music-server/config smplayer-music-server/data smplayer-music-server/music
cd smplayer-music-server

curl -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/docker-compose.yml
curl -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/config.example.json
curl -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/.env.example

cp config.example.json config/config.json
cp .env.example .env
```

Edit `.env` (for example, set `MUSIC_DIR`, `SMPLAYER_BIND=0.0.0.0:18100`, `TZ`), ensure `./data` permissions match the container user, and start (portable across both GNU and BSD/macOS `sed`):

```bash
# Let the container write to ./data: root hands it to 1000:1000, non-root Linux users write their UID/GID to .env
# (On Windows / macOS Docker Desktop & OrbStack, skip this step — default 1000:1000 works out of the box)
if [ "$(id -u)" -eq 0 ]; then
  chown -R 1000:1000 data
else
  sed "s/^SMPLAYER_UID=.*/SMPLAYER_UID=$(id -u)/; s/^SMPLAYER_GID=.*/SMPLAYER_GID=$(id -g)/" .env > .env.tmp && mv .env.tmp .env
fi

docker compose pull
docker compose up -d
```

#### Option B: Build Locally from Source (or Custom Builds)

If you want to build the image locally from source:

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

# Uses official upstream sources by default (deb.debian.org / proxy.golang.org / registry.npmjs.org)
docker compose up -d --build
```

> **Optional Build Args**: Optional build arguments (`APT_MIRROR`, `GOPROXY`, `NPM_REGISTRY`) can be configured in `.env` before running `docker compose build --no-cache && docker compose up -d`. Leaving them unset uses official upstream registries.

### 2.3 Verify & Create Initial Administrator

1. **First-Run Web Setup (Recommended)**:
   - When using `install.sh`, the terminal prints both the access URL and the one-time setup code directly;
   - For manual deployments, read the setup code from `docker compose logs --tail=50 smplayer` or `./data/setup-code.txt`;
   - Open `http://127.0.0.1:18100/` (or your LAN URL) in a browser, enter the setup code, and create your first administrator account (password >= 8 characters). You are signed in automatically and the setup code is invalidated immediately.
2. **CLI Verification & Alternative Admin Creation**:

```bash
# Check container health and logs
docker compose ps
docker compose logs --tail=50 smplayer

# Check health endpoint
curl -fsS http://127.0.0.1:18100/api/health

# Alternative: create the first admin interactively via CLI (password >= 8 characters)
docker compose exec smplayer smplayer useradd -config /config/config.json -admin admin
```

> **Networking & Reverse-Proxy Notes**:
> - `install.sh` enables LAN access by default (`SMPLAYER_BIND=0.0.0.0:18100`, `secure_cookies: false`). The manual `.env.example` template defaults to **`127.0.0.1:18100`** (localhost only); set `SMPLAYER_BIND=0.0.0.0:18100` in `.env` and re-run `docker compose up -d` for direct LAN access.
> - **HTTPS is mandatory for public internet access and Subsonic clients**. When running Docker behind a host Caddy/nginx reverse proxy, you **must configure `trusted_proxies`** in `config/config.json` (including the Docker bridge subnet, e.g. `["127.0.0.1", "::1", "172.16.0.0/12"]`) and set `"secure_cookies": true`; otherwise all requests appear to originate from the bridge gateway IP and **all users share one login failure rate-limit bucket**.
> - **Automatic Daily Backups**: The container entrypoint (`deploy/docker/entrypoint.sh`) automatically runs `smplayer backup` daily at `04:17` (in the container's `TZ` timezone), retaining the newest `BACKUP_KEEP` (default 14) snapshots in `./data/backup/`.

---

## 3. Synology NAS Deployment

The main workflow below uses DSM 7.2+ **Container Manager** entirely through the web UI — **no SSH required**.

### 3.1 Prepare Folders & Config (File Station)

1. In **File Station**, create `/docker/smplayer/config` and `/docker/smplayer/data` (typically `/volume1/docker/smplayer/config` and `/volume1/docker/smplayer/data`; adjust the volume number to match your NAS).
2. Download [config.example.json](../config.example.json) from the repository, upload it into `/docker/smplayer/config/`, and rename it to `config.json` (keep `"music_dirs": ["/music"]`; keep `"secure_cookies": false` for plain LAN HTTP).
3. Verify that your Synology user account has **read-write** permissions on `/docker/smplayer/data` and **read-only** permissions on your music shared folder (e.g., `/volume1/music`).

### 3.2 Look Up Your Account UID / GID (Without SSH)

1. Open DSM **Control Panel → Task Scheduler → Create → Scheduled Task → User-defined script**.
2. On the General tab: name it `get-uid`, select the Synology user that can read your music folder, and **uncheck "Enabled"** (it only needs to run once manually).
3. On the Task Settings tab: enter `id` as the user-defined script and click OK.
4. Select `get-uid` → click **Run** → then click **Action → View Result**. Standard output will display something like `uid=1026(yourname) gid=100(users)`. Note those two numbers (e.g., `1026:100`), then feel free to delete the temporary task.

### 3.3 Create & Start the Project in Container Manager

1. Open **Container Manager → Project → Create**.
2. Set Project Name to `smplayer` and Path to `/docker/smplayer`.
3. Choose **Create `docker-compose.yml`**, paste the full YAML below directly, and adjust `user` (your `UID:GID`) and your music shared folder path (e.g., `/volume1/music`):

```yaml
services:
  smplayer:
    image: ghcr.io/ggttol/smplayer-music-server:latest
    container_name: smplayer
    # Replace with your Synology account UID:GID (commonly 1026:100)
    user: "1026:100"
    init: true
    restart: unless-stopped
    ports:
      # Direct LAN access; tighten to "127.0.0.1:18100:18100" when using Synology Reverse Proxy with HTTPS
      - "0.0.0.0:18100:18100"
    environment:
      TZ: UTC
      BACKUP_KEEP: 14
    volumes:
      - /volume1/docker/smplayer/config:/config:ro
      - /volume1/docker/smplayer/data:/data
      # Replace left side with your Synology music shared folder (keep :ro read-only)
      - /volume1/music:/music:ro
    logging:
      driver: json-file
      options:
        max-size: "10m"
        max-file: "3"
```

4. Click **Next** and finish creating the project to pull the image and start the container.

### 3.4 Retrieve the Setup Code & Create Admin (Without SSH)

1. Once running, open **File Station**, go to `/docker/smplayer/data/`, and open `setup-code.txt` with Text Editor (or download it) to copy the one-time setup code. Alternatively, open **Container Manager → Container → `smplayer` → Log** to read the setup code from startup logs.
2. Open `http://<NAS-LAN-IP>:18100/` in your browser and enter the setup code to create the first administrator. Once completed, `setup-code.txt` is automatically deleted and you are signed in.

> The compose file, folder permissions, setup code and LAN access above were verified on DSM 7.4.1 (x86_64); menu names may differ slightly between DSM versions. If Task Scheduler shows no output, enable saving output results under Task Scheduler → Settings first.

### 3.5 Synology Reverse Proxy & HTTPS Certificate (Required for Public Access / Subsonic)

1. **Certificate**: Open **Control Panel → Security → Certificate → Add** to request a Let's Encrypt certificate or import your own certificate.
2. **Reverse Proxy**: Open **Control Panel → Login Portal → Advanced → Reverse Proxy → Create**:
   - Description: `smplayer`
   - Source: Protocol `HTTPS`, Hostname `music.example.com`, Port `443` (HSTS recommended)
   - Destination: Protocol `HTTP`, Hostname `127.0.0.1`, Port `18100`
3. **Bind Certificate**: Return to **Control Panel → Security → Certificate → Settings** and assign your certificate to the reverse proxy hostname.
4. **Harden Config**: In File Station, edit `/docker/smplayer/config/config.json` to set `"secure_cookies": true` and include localhost plus the Docker bridge subnet in `"trusted_proxies"` (e.g., `["127.0.0.1", "::1", "172.16.0.0/12"]`). In Container Manager, tighten `ports` to `"127.0.0.1:18100:18100"` and restart the project.

### 3.6 Alternative: SSH CLI Workflow

If you prefer SSH, you can inspect UID/GID, update containers, or create an admin over SSH instead:

```bash
# Inspect Synology user UID / GID
id <username>

# Pull updates or create an admin via CLI (alternative to web first-run setup)
cd /volume1/docker/smplayer
sudo docker compose pull && sudo docker compose up -d
sudo docker compose exec smplayer smplayer useradd -config /config/config.json -admin admin
```

---

## 4. Windows Deployment (Docker Desktop)

For Windows 10 / 11 with [Docker Desktop](https://docs.docker.com/desktop/setup/install/windows-install/) (WSL 2 backend enabled and running).

### 4.1 Prepare Folders & Download Templates (PowerShell)

Open **PowerShell** (Windows Terminal) and run:

```powershell
New-Item -ItemType Directory -Force -Path "$HOME\smplayer-music-server\config", "$HOME\smplayer-music-server\data" | Out-Null
Set-Location "$HOME\smplayer-music-server"

curl.exe -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/docker-compose.yml
curl.exe -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/config.example.json
curl.exe -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/.env.example

Copy-Item config.example.json config\config.json
Copy-Item .env.example .env
```

### 4.2 Edit `.env` (Windows Paths & UID/GID Notes)

Run `notepad .env` and update:

- **Music Directory (`MUSIC_DIR`)**: Use **forward slashes `/`** wrapped in double quotes so backslashes are never treated as escape characters; spaces and Unicode characters are supported:
  ```dotenv
  MUSIC_DIR="D:/Music"
  # Example with spaces (fictional path):
  # MUSIC_DIR="D:/My Music/Library"
  ```
- **LAN Access**: Keep `SMPLAYER_BIND=127.0.0.1:18100` for localhost only, or change to `SMPLAYER_BIND=0.0.0.0:18100` to allow phones/tablets on your trusted LAN (allow port `18100` on Private networks in Windows Defender Firewall if prompted).
- **Timezone**: Set `TZ` to your IANA timezone (e.g., `TZ=America/Los_Angeles` or `TZ=Asia/Shanghai`).
- **UID / GID**: Keep the defaults `SMPLAYER_UID=1000` and `SMPLAYER_GID=1000` on Windows Docker Desktop — **no modification or `chown` is needed**.

### 4.3 Start & Complete Web Setup

```powershell
docker compose pull
docker compose up -d
docker compose ps

# Read the first-run setup code (or open .\data\setup-code.txt in Notepad)
Get-Content .\data\setup-code.txt
# Or inspect startup logs:
docker compose logs --tail=50 smplayer
```

Open `http://127.0.0.1:18100/` (or `http://<Windows-LAN-IP>:18100/` from other LAN devices) and enter the setup code to create the first administrator. Alternative CLI method:

```powershell
docker compose exec smplayer smplayer useradd -config /config/config.json -admin admin
```

---

## 5. macOS Deployment (Docker Desktop / OrbStack)

The prebuilt image ships both `linux/arm64` (Apple Silicon) and `linux/amd64` (Intel Mac). The instructions below work identically with **Docker Desktop for Mac** and **OrbStack**.

### 5.1 Option A: One-Command Install (Recommended)

With Docker Desktop or OrbStack running, open Terminal and run:

```bash
curl -fsSL https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/install.sh | sh
```

The installer detects your macOS timezone, supports spaces and Unicode in music paths (such as `/Users/you/Music` or `/Volumes/ExternalDrive/Music`), and prints local/LAN URLs along with the first-run setup code.

### 5.2 Option B: Manual Docker Compose Deployment

```bash
mkdir -p ~/smplayer-music-server/config ~/smplayer-music-server/data
cd ~/smplayer-music-server

curl -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/docker-compose.yml
curl -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/config.example.json
curl -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/.env.example

cp config.example.json config/config.json
cp .env.example .env
```

Edit `.env` (`open -e .env` or `nano .env`):
- Point `MUSIC_DIR` to your music folder (wrap paths with spaces in single quotes, e.g., `MUSIC_DIR='/Users/you/Music'`);
- Set `SMPLAYER_BIND=0.0.0.0:18100` if you want other LAN devices to connect;
- Set `TZ` to your timezone;
- Default `SMPLAYER_UID=1000` / `SMPLAYER_GID=1000` works out of the box on both Docker Desktop and OrbStack — **no UID/GID edits, `sed`, or `chown` required**.

Start and read the setup code:

```bash
docker compose pull
docker compose up -d

# Read the first-run setup code, then open http://127.0.0.1:18100/
cat data/setup-code.txt
```

> **macOS File Access Notes**:
> - Approve macOS file-access prompts for Docker Desktop / OrbStack when mounting external drives (`/Volumes/...`) or protected folders;
> - With **Docker Desktop**, add external drives under **Docker Desktop → Settings → Resources → File Sharing** (OrbStack automatically shares `/Users` and `/Volumes`).

---

## 6. Debian / Ubuntu Binary + systemd Deployment

Tested target structure for Debian 13 / Ubuntu 24.04:

### 6.1 Install Dependencies & Create System User

```bash
sudo apt-get update
sudo apt-get install -y --no-install-recommends ffmpeg fonts-noto-cjk ca-certificates

sudo useradd --system --home-dir /var/lib/smplayer --create-home --shell /usr/sbin/nologin smplayer
sudo mkdir -p /etc/smplayer /var/lib/smplayer
sudo chown -R smplayer:smplayer /var/lib/smplayer
```

### 6.2 Download Prebuilt Binary Release & Install Config

Download the matching architecture (`amd64` or `arm64`) tarball and `SHA256SUMS` from [GitHub Releases](https://github.com/ggttol/smplayer-music-server/releases) (each archive includes `smplayer`, `LICENSE`, `config.example.json`, and `deploy/systemd/*`; or compile from source per Section 7):

```bash
VERSION=v1.0.1          # Replace with the latest release tag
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

### 6.3 Enable systemd Units & Create Initial Admin

```bash
# Install service and daily backup timer
sudo install -m 0644 deploy/systemd/smplayer.service /etc/systemd/system/
sudo install -m 0644 deploy/systemd/smplayer-backup.service /etc/systemd/system/
sudo install -m 0644 deploy/systemd/smplayer-backup.timer /etc/systemd/system/

sudo systemctl daemon-reload
sudo systemctl enable --now smplayer.service smplayer-backup.timer
sudo systemctl status smplayer.service

# Option 1 (Recommended): read the setup code and create admin via web UI
sudo cat /var/lib/smplayer/setup-code.txt
# (or: sudo journalctl -u smplayer -n 50 --no-pager)

# Option 2 (Alternative): create admin & trigger initial scan via CLI
sudo -u smplayer /usr/local/bin/smplayer useradd -config /etc/smplayer/config.json -admin admin
sudo -u smplayer /usr/local/bin/smplayer scan -config /etc/smplayer/config.json
```

---

## 7. Building from Source (macOS / Linux)

Build requirements: **Go 1.27+** and **Node.js 24.x** (with `npm`).

```bash
git clone https://github.com/ggttol/smplayer-music-server.git
cd smplayer-music-server

# 1. Build embedded Web player and Admin console
(cd web && npm ci && npm run build)
(cd admin && npm ci && npm run build)

# 2. Build static Go binary (no dependency on prior git history)
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=v1.0.1" -o smplayer ./cmd/smplayer

# Verify version
./smplayer version
```

Cross-compilation example (e.g., building Linux `amd64` on macOS):

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -ldflags "-s -w -X main.version=v1.0.1" -o smplayer-linux-amd64 ./cmd/smplayer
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
# Start and use the printed setup code at http://127.0.0.1:18100/ (or run ./smplayer useradd first)
./smplayer serve -config ./local-config.json
```

---

## 8. Reverse Proxy & HTTPS (Caddy / nginx)

Always serve SMPlayer over **HTTPS** when accessed beyond localhost (and mandatory for Subsonic clients).

### 8.1 Configure `secure_cookies` & `trusted_proxies`

In `config.json`:

- Set `"secure_cookies": true`;
- Configure `"trusted_proxies"` to match your reverse proxy:
  - **Binary / systemd behind local proxy**: `"trusted_proxies": ["127.0.0.1", "::1"]`;
  - **Docker bridge network behind host Caddy/nginx**: traffic arriving in the container originates from the Docker bridge gateway (e.g., `172.18.0.1`). Check `docker network inspect` and add your bridge subnet, such as `"trusted_proxies": ["127.0.0.1", "::1", "172.16.0.0/12"]`.
  - Never add public IP ranges to `trusted_proxies`, or attackers could spoof `X-Forwarded-For` to bypass rate limits. Client IP resolution reads `X-Forwarded-For` only and **always ignores `X-Real-IP`**.

### 8.2 Caddy Example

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

### 8.3 nginx Example

See [deploy/nginx/smplayer.conf.example](../deploy/nginx/smplayer.conf.example). Essential directives:
- `proxy_http_version 1.1;`
- `proxy_set_header X-Forwarded-For $remote_addr;` (overwrite instead of appending untrusted client headers)
- `proxy_buffering off;` and `proxy_request_buffering off;` (ensures smooth streaming, Range seeks, and long transcodes)
- `proxy_read_timeout 600s;`

### 8.4 Built-In TLS (Without a Reverse Proxy)

You can terminate TLS directly in SMPlayer by setting `tls_cert` and `tls_key` in `config.json` (PEM files, hot-reloaded on update; plain HTTP on the same port redirects to HTTPS and `Secure` cookies are enabled automatically).

---

## 9. Remote Access Recommendations

- **Most Secure (Recommended)**: Keep the server private without exposing public ports, and connect through a private encrypted mesh/VPN such as WireGuard or Tailscale.
- **Public Domain + HTTPS**: Use a dedicated domain with Caddy or nginx automatic TLS, block direct external access to port `18100` at the firewall, and expose only `443` (plus `80` for ACME HTTP-01 challenges).
- **Accounts & Rate Limiting**: Keep invite-only registration enabled (default), assign strong 8+ character passwords per user, and verify `trusted_proxies` so rate limiting tracks real client IPs.

---

## 10. Creating Admins & Inviting Users

### 10.1 First Administrator (Web Setup Primary, CLI Alternative)

1. **First-Run Web Setup (Recommended, Default)**:
   - When 0 users exist in the database, starting the server generates a one-time high-entropy setup code logged at startup and written to `<data_dir>/setup-code.txt` (`0600`).
   - Open the Web player (`/`) or Admin console (`/admin/`), enter the setup code, and choose your administrator username and password (8+ characters) to sign in immediately.
   - Once the first user is created, the setup code is invalidated and `setup-code.txt` is deleted automatically. If repeated wrong guesses trigger global invalidation, restart the server to generate a fresh code.
2. **Interactive CLI (Alternative)**:
   - Docker: `docker compose exec smplayer smplayer useradd -config /config/config.json -admin admin`
   - Binary: `sudo -u smplayer smplayer useradd -config /etc/smplayer/config.json -admin admin`
   - Creating the first user via `useradd` also invalidates any active web setup code immediately.
3. **One-Time Environment Variables (Alternative, Effective Only When 0 Users Exist)**:
   - Temporarily set `SMPLAYER_ADMIN_USER` and `SMPLAYER_ADMIN_PASSWORD` (8+ characters) in `.env` and uncomment the `environment` lines in `docker-compose.yml`.
   - Once the initial admin is created, **immediately remove the password variables and recreate the container**. Once any user exists, these variables are ignored so strangers cannot claim admin access.

### 10.2 Inviting Family & Managing Users

- Sign in to `/admin/` → **Users** to generate invite codes or batch-create standard accounts.
- CLI invite generation: `smplayer invite -config /config/config.json -days 7`.
- Reset any user's password and revoke existing sessions: `smplayer passwd -config /config/config.json <username>`.

---

## 11. Connecting Clients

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

## 12. Upgrade, Backup & Restore

### 12.1 Upgrading

- **One-Command Installer Upgrade (Recommended)**: Re-run `install.sh` and select the same install directory. It automatically detects the existing deployment, leaves `config/config.json`, `.env`, and `data/` untouched, and updates only the container image.
- **Docker (Prebuilt Image, Manual)**:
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

### 12.2 Backups

Snapshots include all accounts, favorites, playlists, play history, lyric caches, and library index (excluding audio files and transcode cache):

- **Automated Backups**: Both Docker and systemd deployments run `smplayer backup` daily at `04:17`, keeping the newest 14 snapshots in `<data_dir>/backup/smplayer-YYYYMMDD-HHMMSS.db`.
- **Manual CLI**: `smplayer backup -config /config/config.json -keep 14`
- **Admin Console**: Open `/admin/` → **System** to trigger or download snapshots.

### 12.3 Restore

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

## 13. Migration

- **Server-to-Server Migration**: Stop the old server, copy `config/`, `data/smplayer.db`, `data/secret.key` (and optionally `data/art/`; `data/cache/` regenerates automatically), mount `music_dirs` in the same order on the new host, and start.
- **Moving or Renaming Music Files**: When file bytes remain unchanged, rescans match moved/renamed files by kind, size, and content fingerprint to preserve track IDs, favorites, playlists, and play history.
- **Compilation Moves & Tag Changes**:
  - Compilations without an album artist are scoped per directory (keeping `CD1`/`CD2` subdirs merged). Moving a compilation folder while file bytes stay unchanged preserves its album ID (modifying file bytes at the same time creates a new album ID).
  - Editing `album` or `album_artist` tags produces a new derived album ID.
- **Important**: When multiple directories are listed in `music_dirs`, stored relative paths include the root index (`0/...`, `1/...`). Keep the array order consistent during migrations.

---

## 14. Advanced Mode: CloudDrive2 (Experimental)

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

## 15. Troubleshooting

- **Cannot open from other devices on your LAN (works on localhost, fails on phone/tablet)**:
  1. Check `SMPLAYER_BIND` in `.env`: it must be `0.0.0.0:18100` (the manual template defaults to `127.0.0.1:18100`; after editing, re-run `docker compose up -d`);
  2. Check your host firewall (Linux `ufw`/`firewalld`, Windows Defender Firewall, macOS Firewall, or Synology Firewall) and allow the port on your trusted LAN only (never expose plain HTTP publicly);
  3. Make sure your phone and server are on the same LAN without router AP/client isolation enabled;
  4. Open `http://<server-LAN-IP>:<port>/` rather than `127.0.0.1` or `https://` (unless TLS is configured).
- **Where is the first-run setup code / what if it stopped working**:
  - When 0 users exist, startup outputs the one-time setup code to both the **startup logs** (`docker compose logs --tail=50 smplayer` or Synology Container Manager logs) and **`data/setup-code.txt`**;
  - Once the first account is created (via web or `useradd`), the code is immediately invalidated and `data/setup-code.txt` is deleted. If repeated wrong guesses invalidate the current code, restart the container (`docker compose restart smplayer`) to generate a fresh code;
  - If you are running an older image that predates web setup codes, create the first admin via CLI: `docker compose exec smplayer smplayer useradd -config /config/config.json -admin admin`.
- **Slow or timed-out image pulls from `ghcr.io` (e.g., restricted networks / Mainland China)**:
  - Configure your own Docker HTTP/HTTPS proxy or registry mirror in Docker settings (Linux `/etc/docker/daemon.json` or Docker Desktop / OrbStack settings);
  - Alternatively, build the Docker image locally from source (`docker compose up -d --build`, see Sections 2.2 and 7), or run the prebuilt Linux release binary with systemd (see Section 6).
- **`permission denied` opening `/data/smplayer.db` in Docker**: The container runs as non-root `1000:1000` by default. As root on Linux, run `chown -R 1000:1000 data`; as a non-root Linux user, set `SMPLAYER_UID`/`SMPLAYER_GID` in `.env` to your `id -u`/`id -g`. On Windows/macOS Docker Desktop and OrbStack, keep `1000:1000`.
- **Redirected back to login immediately after signing in**: Usually caused by `"secure_cookies": true` over plain `http://`. Access over HTTPS, or temporarily set `secure_cookies` to `false` for local LAN HTTP testing.
- **All clients show the proxy or Docker bridge IP (or hit shared rate limits)**: Add your reverse proxy IP or Docker bridge subnet to `trusted_proxies` in `config.json`, and confirm the proxy sends `X-Forwarded-For` (`X-Real-IP` is ignored).
- **Scan reports empty/unreadable directory or refuses a mass deletion**: Built-in safety guards protect unreadable subtrees, zero-audio roots (even with `.DS_Store`, `lost+found`, or `@eaDir`), emptied nested mount points (e.g. `/music/diskA`), and single-scan removals exceeding 50% and 20 existing tracks. If a mount detached, restore it and rescan; if you intentionally deleted a large batch of files, run `smplayer scan -config /config/config.json -allow-removals` or confirm in the Admin console **Rescan Library** prompt.
- **No online lyrics, artist photos, or curated playlists**: `online_metadata` defaults to `false`. Review the [network behavior & ToS notice in README.en.md](../README.en.md#default-network-behavior--online_metadata), then set `"online_metadata": true` in `config.json` and restart if desired.
- **Certain formats fail to play**: For binary installs, verify `ffmpeg -version` works for the service user or set `"ffmpeg"` to its absolute path.
- **Garbled text in CUE sheets**: UTF-8, GBK, Shift-JIS, and Big5 are auto-detected; convert badly encoded CUE files to UTF-8 locally and rescan.
