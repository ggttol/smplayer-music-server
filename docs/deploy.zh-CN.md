# SMPlayer Music Server 部署指南（中文）

[English Deployment Guide](deploy.en.md) | **中文部署指南** | [返回 README](../README.md)

> **重要声明**：本项目不提供任何音乐资源，只提供技术支持。音乐文件由使用者自行准备，并应确保拥有合法使用权。  
> **名称澄清**：本项目为自建音乐服务器，与 `smplayer.info` 的 SMPlayer 视频播放器无任何关联。

---

## 目录

1. [准备工作](#1-准备工作)
2. [Docker Compose 部署](#2-docker-compose-部署)
3. [群晖 NAS 部署](#3-群晖-nas-部署)
4. [Debian / Ubuntu 二进制 + systemd 部署](#4-debian--ubuntu-二进制--systemd-部署)
5. [从源码构建（macOS / Linux）](#5-从源码构建macos--linux)
6. [反向代理与 HTTPS（Caddy / nginx）](#6-反向代理与-httpscaddy--nginx)
7. [外网访问建议](#7-外网访问建议)
8. [创建管理员与邀请用户](#8-创建管理员与邀请用户)
9. [客户端连接指南](#9-客户端连接指南)
10. [升级、备份与恢复](#10-升级备份与恢复)
11. [迁移指南](#11-迁移指南)
12. [高级模式：CloudDrive2（实验性）](#12-高级模式clouddrive2实验性)
13. [常见问题排错](#13-常见问题排错)

---

## 1. 准备工作

- **系统与架构**：Linux（`amd64` / `arm64`）或 macOS（从源码运行），建议 512 MB 以上可用内存及足够存放转码缓存的磁盘空间。
- **运行依赖**：
  - 使用 Docker 镜像时，镜像内已包含 `ffmpeg`、`ffprobe` 及中文字体 `fonts-noto-cjk`（用于无封面专辑生成默认封面），宿主机只需安装 Docker Engine 与 Docker Compose v2。
  - 二进制部署时，需在宿主机安装 `ffmpeg` 和 `fonts-noto-cjk`。
- **本地音乐目录准备**：
  - SMPlayer Music Server 仅以**只读**方式读取你的音乐目录，不会修改、重命名或删除任何音频文件。
  - 优先读取音频内嵌标签；对缺少标签的文件，推荐目录结构如下（以下均为虚构示例）：

```text
/srv/music/
├── 样例歌手甲/
│   └── 示例专辑/
│       ├── cover.jpg
│       ├── 01 示例曲目一.flac
│       ├── 01 示例曲目一.lrc
│       └── 02 示例曲目二.flac
└── 样例歌手乙/
    └── 双碟示例专辑/
        ├── CD1/
        │   └── 01 序曲.mp3
        └── CD2/
            └── 01 终章.mp3
```

---

## 2. Docker Compose 部署

以下命令可直接复制到 Debian 13（`amd64` / `arm64`）及其他主流 Linux 发行版执行。

### 2.1 方式一：使用 `ghcr.io` 预构建镜像

```bash
mkdir -p smplayer-deploy/config smplayer-deploy/data smplayer-deploy/music
cd smplayer-deploy

curl -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/docker-compose.yml
curl -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/config.example.json
curl -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/.env.example

cp config.example.json config/config.json
cp .env.example .env
```

编辑 `.env`（按需修改 `MUSIC_DIR` 为宿主机音乐目录、`TZ=Asia/Shanghai` 等），再修正 `./data` 权限并启动：

```bash
# 让容器能写 ./data：root 用户把目录交给 1000:1000，普通用户把自己的 UID/GID 写进 .env
if [ "$(id -u)" -eq 0 ]; then chown -R 1000:1000 data; else sed -i "s/^SMPLAYER_UID=.*/SMPLAYER_UID=$(id -u)/; s/^SMPLAYER_GID=.*/SMPLAYER_GID=$(id -g)/" .env; fi

docker compose pull
docker compose up -d
```

### 2.2 方式二：从源码本地构建镜像（首次发布前或自行定制）

当镜像尚未发布到 `ghcr.io` 或你需要本地编译验证时，直接克隆仓库并本地构建：

```bash
git clone https://github.com/ggttol/smplayer-music-server.git
cd smplayer-music-server

mkdir -p config data music
cp config.example.json config/config.json
cp .env.example .env
if [ "$(id -u)" -eq 0 ]; then chown -R 1000:1000 data; else sed -i "s/^SMPLAYER_UID=.*/SMPLAYER_UID=$(id -u)/; s/^SMPLAYER_GID=.*/SMPLAYER_GID=$(id -g)/" .env; fi

# 默认使用官方上游镜像源（deb.debian.org / proxy.golang.org / registry.npmjs.org）
docker compose up -d --build
```

> **可选构建加速参数**：如需在国内网络环境加速构建，可在 `.env` 中取消注释 `APT_MIRROR`、`GOPROXY`、`NPM_REGISTRY` 后执行 `docker compose build --no-cache && docker compose up -d`。默认留空即全部使用官方源。

### 2.3 验证启动与创建管理员

```bash
# 查看容器健康状态与日志
docker compose ps
docker compose logs --tail=50 smplayer

# 验证健康检查接口
curl -fsS http://127.0.0.1:18100/api/health

# 交互式创建首个管理员（密码至少 8 位）
docker compose exec smplayer smplayer useradd -config /config/config.json -admin admin
```

> **端口监听与反代重要提示**：
> - 默认仅绑定宿主机回环地址 **`127.0.0.1:18100`**，仅本机可访问。
> - 如需在**受信任局域网内由手机/电视/平板直接访问**，请在 `.env` 中设置 `SMPLAYER_BIND=0.0.0.0:18100` 后重新执行 `docker compose up -d`（更建议始终配合反代启用 HTTPS）。
> - 若 Docker 运行在宿主机 Caddy / nginx 反向代理后面，**务必在 `config/config.json` 中配置 `trusted_proxies`**（包含 Docker 网桥网段，如 `["127.0.0.1", "::1", "172.16.0.0/12"]`）并开启 `"secure_cookies": true`；否则所有访客在容器内都表现为同一个网桥网关 IP，**导致所有人共用一个登录失败限速计数**。
> - **每日自动备份**：容器入口脚本（`deploy/docker/entrypoint.sh`）默认每天 `04:17`（按 `TZ` 时区）自动执行 `smplayer backup`，并在 `./data/backup/` 中保留最近 `BACKUP_KEEP`（默认 14）份数据库快照。

---

## 3. 群晖 NAS 部署

1. 在 File Station 中创建目录，例如 `<存储空间>/docker/smplayer/config` 与 `<存储空间>/docker/smplayer/data`（路径按你的存储空间调整）。
2. 将 [config.example.json](../config.example.json) 放入 `config/config.json`；默认 `music_dirs` 为 `["/music"]`。
3. 确认群晖账号对 `data` 目录可读写、对音乐共享文件夹有**只读**权限；可在 SSH 中用 `id <你的用户名>` 查出 UID/GID（例如 `1026:100`），写入 `.env` 的 `SMPLAYER_UID` 与 `SMPLAYER_GID`。
4. 打开 **Container Manager（容器管理器）→ 项目 → 新增**：
   - 将仓库中的 [docker-compose.yml](../docker-compose.yml) 与 `.env` 放入项目目录；
   - 在 `.env` 中将 `MUSIC_DIR` 指向你的音乐共享文件夹（容器内保持 `:ro` 只读挂载）；
   - 如需通过群晖自带反向代理（控制面板 → 登录门户 → 高级 → 反向代理服务器）提供 HTTPS，可将 `SMPLAYER_BIND=127.0.0.1:18100`，并在 `config/config.json` 设置 `"secure_cookies": true`；
   - 点击构建/启动项目。
5. 通过 SSH 进入项目目录创建管理员：
   ```bash
   sudo docker compose exec smplayer smplayer useradd -config /config/config.json -admin admin
   ```

---

## 4. Debian / Ubuntu 二进制 + systemd 部署

以下步骤以 Debian 13 / Ubuntu 24.04 为例：

### 4.1 安装依赖与创建专用系统用户

```bash
sudo apt-get update
sudo apt-get install -y --no-install-recommends ffmpeg fonts-noto-cjk ca-certificates

sudo useradd --system --home-dir /var/lib/smplayer --create-home --shell /usr/sbin/nologin smplayer
sudo mkdir -p /etc/smplayer /var/lib/smplayer
sudo chown -R smplayer:smplayer /var/lib/smplayer
```

### 4.2 下载预编译二进制包并安装配置

推荐直接从 [GitHub Releases](https://github.com/ggttol/smplayer-music-server/releases) 下载对应架构（`amd64` 或 `arm64`）的发行压缩包并校验 SHA256（内含 `smplayer` 二进制、`LICENSE`、`config.example.json` 与 `deploy/systemd/*` 样例；也可按第 5 节自行从源码编译）：

```bash
VERSION=v1.0.0          # 替换为 Releases 页面最新版本号
ARCH=amd64              # ARM64 设备改为 arm64
PKG="smplayer-${VERSION}-linux-${ARCH}.tar.gz"

curl -fsSLO "https://github.com/ggttol/smplayer-music-server/releases/download/${VERSION}/${PKG}"
curl -fsSLO "https://github.com/ggttol/smplayer-music-server/releases/download/${VERSION}/SHA256SUMS"
sha256sum -c --ignore-missing SHA256SUMS

tar -xzf "${PKG}"
cd "smplayer-${VERSION}-linux-${ARCH}"

sudo install -m 0755 ./smplayer /usr/local/bin/smplayer
sudo install -m 0640 -o root -g smplayer ./config.example.json /etc/smplayer/config.json
```

编辑 `/etc/smplayer/config.json`，按实际环境确认以下核心配置项（主要是监听地址 `listen`、数据目录 `data_dir`、音乐目录 `music_dirs`，反代 HTTPS 场景同时开启 `secure_cookies` 并配置 `trusted_proxies`）：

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

确保 `smplayer` 用户对 `/srv/music` 拥有只读权限（例如将其加入音乐目录所属组，或给目录配置只读权限）。

### 4.3 创建管理员、首次扫描并启用 systemd 与定时备份

```bash
# 创建首个管理员
sudo -u smplayer /usr/local/bin/smplayer useradd -config /etc/smplayer/config.json -admin admin

# 可选：启动前先手动执行一次曲库扫描
sudo -u smplayer /usr/local/bin/smplayer scan -config /etc/smplayer/config.json

# 安装服务与每日备份定时器
sudo install -m 0644 deploy/systemd/smplayer.service /etc/systemd/system/
sudo install -m 0644 deploy/systemd/smplayer-backup.service /etc/systemd/system/
sudo install -m 0644 deploy/systemd/smplayer-backup.timer /etc/systemd/system/

sudo systemctl daemon-reload
sudo systemctl enable --now smplayer.service smplayer-backup.timer
sudo systemctl status smplayer.service
```

---

## 5. 从源码构建（macOS / Linux）

构建环境要求：**Go 1.27+**、**Node.js 24.x**（及对应 `npm`）。

```bash
git clone https://github.com/ggttol/smplayer-music-server.git
cd smplayer-music-server

# 1. 构建嵌入式 Web 播放器与管理后台
(cd web && npm ci && npm run build)
(cd admin && npm ci && npm run build)

# 2. 构建静态单二进制（版本号不依赖旧 git 历史）
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=v1.0.0" -o smplayer ./cmd/smplayer

# 验证版本
./smplayer version
```

跨平台交叉编译示例（例如在 macOS 上编译 Linux `amd64`）：

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -ldflags "-s -w -X main.version=v1.0.0" -o smplayer-linux-amd64 ./cmd/smplayer
```

本地试运行（假设音乐放在 `~/sample-music`）：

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

## 6. 反向代理与 HTTPS（Caddy / nginx）

**强烈建议**始终通过 HTTPS 对外提供服务（尤其是使用 Subsonic 客户端时必须启用 HTTPS）。

### 6.1 配置 `secure_cookies` 与 `trusted_proxies`

在 `config.json` 中：

- 将 `"secure_cookies": true` 打开；
- 将反代服务器地址填入 `"trusted_proxies"`：
  - **二进制 / systemd（本机反代）**：`"trusted_proxies": ["127.0.0.1", "::1"]`；
  - **Docker 默认 bridge 网络 + 宿主机 Caddy/nginx**：容器看到的对端地址通常是 Docker 网桥网关（如 `172.18.0.1`），可填入实际网桥网段（通过 `docker network inspect` 查询），例如 `"trusted_proxies": ["127.0.0.1", "::1", "172.16.0.0/12"]`。
  - 切勿在直接暴露端口的情况下将公网段加入 `trusted_proxies`，否则攻击者可伪造 `X-Forwarded-For` 绕过登录限速。服务端仅从 `X-Forwarded-For` 解析客户端 IP，**始终忽略 `X-Real-IP`**。

### 6.2 Caddy 示例

参考 [deploy/caddy/Caddyfile.example](../deploy/caddy/Caddyfile.example)：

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

### 6.3 nginx 示例

参考 [deploy/nginx/smplayer.conf.example](../deploy/nginx/smplayer.conf.example)，关键配置项包括：
- `proxy_http_version 1.1;`
- `proxy_set_header X-Forwarded-For $remote_addr;`（直接覆写而不是拼接外部不可信头）
- `proxy_buffering off;` 与 `proxy_request_buffering off;`（确保音频 Range 流式播放与长耗时转码不卡顿）
- `proxy_read_timeout 600s;`

### 6.4 内置 TLS（不使用反代）

如果希望 SMPlayer 直接终结 TLS，可在 `config.json` 中配置 `tls_cert` 与 `tls_key`（PEM 格式；证书续期替换后会自动热加载，同端口 HTTP 请求会自动 308 跳转至 HTTPS，且会自动启用 `Secure` Cookie）。

---

## 7. 外网访问建议

- **最安全方案（推荐）**：不开放公网端口，仅通过 WireGuard / Tailscale / Headscale 等私有加密组网访问家中的 SMPlayer 服务。
- **域名 + HTTPS 方案**：使用独立域名配 Caddy 或 nginx 提供有效 TLS 证书，关闭宿主机直连端口 `18100` 的外网防火墙入站规则，仅开放 `443`（及用于 ACME 签发的 `80`）。
- **账号与限速**：保持“只能用邀请码注册”开启（默认开启）；为每个家庭成员分配独立账号和 8 位以上强密码；确认 `trusted_proxies` 配置准确，使登录失败限速按真实客户端 IP 生效。

---

## 8. 创建管理员与邀请用户

### 8.1 创建首个管理员（两种方式）

1. **命令行交互创建（推荐）**：
   - Docker：`docker compose exec smplayer smplayer useradd -config /config/config.json -admin admin`
   - 二进制：`sudo -u smplayer smplayer useradd -config /etc/smplayer/config.json -admin admin`
2. **一次性环境变量（仅无任何用户时生效）**：
   - 在 `.env` 中临时设置 `SMPLAYER_ADMIN_USER` 与 `SMPLAYER_ADMIN_PASSWORD`（至少 8 位）并在 `docker-compose.yml` 取消对应 `environment` 注释。
   - 首次启动创建完成后，**务必立即从 `.env` 与 compose 配置中删除密码并重建容器**。若数据库已有任意用户，该环境变量会被忽略，陌生人无法通过环境变量或注册接口抢注管理员。

### 8.2 邀请家人与管理账号

- 登录管理后台 `/admin/` → **用户** → 生成邀请码（可设有效天数），或批量创建普通账号；
- 命令行也可生成邀请码：`smplayer invite -config /config/config.json -days 7`；
- 重置任意用户密码并强制踢出其旧会话：`smplayer passwd -config /config/config.json <用户名>`。

---

## 9. 客户端连接指南

> 提示：仅服务器端开源（AGPL-3.0-only），SMPlayer 官方 Apple / Android 客户端均为闭源软件。

- **Web 播放器**：直接访问 `https://music.example.com/`，使用你的用户名和密码登录。
- **SMPlayer iPhone / iPad / Mac / Apple TV（App Store，当前 1.1.0）及 Apple Watch**：
  1. 在 [App Store](https://apps.apple.com/cn/app/id6828838119) 下载安装 SMPlayer（Apple Watch 端随 iPhone App 一同安装）；
  2. 添加服务器，填写服务器地址（`https://music.example.com`）、用户名与密码即可连接。
- **SMPlayer Android（当前 1.0.8）**：
  1. 在官网 [https://smplayer.gaotao.vip](https://smplayer.gaotao.vip) 下载安装 Android 版；
  2. 选择连接 SMPlayer 服务器，填写服务器地址、用户名与密码。
- **第三方 Subsonic 客户端（Feishin、Symfonium、Amperfy、音流等）**：
  - 服务器地址：`https://music.example.com`
  - 认证方式：**请选择“明文/旧版密码认证（Legacy / Plain Password）”**。
  - **重要安全提示**：因服务器仅保存单向 `bcrypt` 哈希，Subsonic 接口**只支持密码认证（`p=` 或 `enc:`），不支持 `token + salt`（MD5）或 `apiKey`**。请务必通过 HTTPS 连接，切勿在明文 HTTP 网络下使用 Subsonic 客户端。

---

## 10. 升级、备份与恢复

### 10.1 升级

- **Docker（镜像）**：
  ```bash
  docker compose pull
  docker compose up -d
  ```
- **Docker（源码构建）**：
  ```bash
  git pull
  docker compose up -d --build
  ```
- **二进制 + systemd**：先执行一次备份，替换 `/usr/local/bin/smplayer` 后执行 `sudo systemctl restart smplayer`。数据库 schema 迁移会在启动时自动向后兼容执行。

### 10.2 备份

备份快照包含全部账号、收藏、歌单、播放记录、歌词缓存与曲库索引（不含音频文件与转码缓存）：

- **自动备份**：Docker 容器内与 `systemd` 方案均默认每天 `04:17` 自动备份至 `<data_dir>/backup/smplayer-YYYYMMDD-HHMMSS.db`，保留最近 14 份。
- **手动命令**：`smplayer backup -config /config/config.json -keep 14`
- **管理后台**：登录 `/admin/` → **系统** → 点击“现在备份”或下载历史快照。

### 10.3 恢复

```bash
# 1. 先停止服务
docker compose stop smplayer   # 或 sudo systemctl stop smplayer

# 2. 替换主库文件并清理旧的 WAL/SHM 文件
cp data/backup/smplayer-YYYYMMDD-HHMMSS.db data/smplayer.db
rm -f data/smplayer.db-wal data/smplayer.db-shm
[ "$(id -u)" -eq 0 ] && chown 1000:1000 data/smplayer.db || true

# 3. 重新启动服务
docker compose start smplayer  # 或 sudo systemctl start smplayer
```

---

## 11. 迁移指南

- **整机迁移**：停止旧服务器，打包复制 `config/`、`data/smplayer.db`、`data/secret.key`（以及可选的 `data/art/`；`data/cache/` 可不搬迁，播放时会自动重建），在新机器按相同顺序挂载 `music_dirs` 后启动即可。
- **移动或重命名音乐文件**：只要文件内容（大小与内容指纹）未改变，再次扫描时会自动匹配原曲目记录并保留曲目 ID、收藏、歌单与播放历史。
- **合辑目录移动与修改标签说明**：
  - 无专辑艺人的同名合辑按各自目录隔离（同合辑下的 `CD1`/`CD2` 仍合并）；整目录移动且曲目文件字节未变时，扫描器会尽量沿用原合辑专辑 ID（若移动同时修改了文件字节则会生成新 ID）。
  - 修改音频的 `album`（专辑名）或 `album_artist`（专辑艺人）标签，会导致该专辑生成新的专辑 ID。
- **注意事项**：多目录配置 `music_dirs` 时，数据库中的相对路径包含根目录索引（`0/...`、`1/...`），迁移时请保持 `music_dirs` 数组顺序与原先一致。

---

## 12. 高级模式：CloudDrive2（实验性）

> **实验性说明**：开源版默认推荐使用上述本地目录模式（`library: "local"`）。`cd2` 模式保留用于兼容历史 CloudDrive2 部署；由于外部目录库生成工具未包含在本开源仓库中，开源环境下的 `cd2` 模式标记为**实验性**。

配置示例见 [deploy/cd2/config.cd2.example.json](../deploy/cd2/config.cd2.example.json)。核心字段：
- `"library": "cd2"`
- `"cd2_url"`：本地 CloudDrive2 HTTP 地址（如 `"http://127.0.0.1:19798"`）
- `"cd2_token"`：建议通过环境变量 `SMPLAYER_CD2_TOKEN` 传入，避免明文写入配置文件
- `"cd2_root"`：CloudDrive2 内的远端音乐根路径
- `"catalog_db"`：只读外部 SQLite 目录库路径，执行 `smplayer import -config ...` 导入

外部 `catalog_db` 需包含以下三张表（精简最小字段集）：

- `artists(id INTEGER, name TEXT, folder_cid TEXT)`
- `albums(id INTEGER, artist_id INTEGER, title TEXT, year INTEGER, edition TEXT, format TEXT, folder_cid TEXT, path TEXT, cover_fid TEXT, kind TEXT, total_bytes INTEGER)`
- `files(fid TEXT, path TEXT, name TEXT, ext TEXT, size INTEGER, kind TEXT, role TEXT, parent_cid TEXT, artist_id INTEGER, album_id INTEGER, sha1 TEXT, title TEXT, all_artists TEXT, disc INTEGER, confidence REAL, tag_title TEXT, tag_artist TEXT, tag_album TEXT)`（`kind` 取值 `audio`、`video`、`image`、`sidecar`）

---

## 13. 常见问题排错

- **容器启动报 `permission denied` 打开 `/data/smplayer.db`**：容器默认以 UID/GID `1000:1000` 运行，请检查宿主机 `./data` 目录属主（执行 `chown -R 1000:1000 data` 或在 `.env` 中将 `SMPLAYER_UID`/`SMPLAYER_GID` 改为目录属主）。
- **登录后立刻退回登录页**：通常是 `config.json` 中 `"secure_cookies": true` 但你正通过明文 `http://` 访问。请改用 HTTPS 访问，或在仅限局域网 HTTP 测试时临时设为 `false`。
- **日志或后台里所有用户 IP 都显示为反代/网桥 IP（或触发了误限速）**：请在 `config.json` 的 `trusted_proxies` 中加入反代 IP 或 Docker 网桥网段，并确认反代正确设置了 `X-Forwarded-For`（服务端不使用 `X-Real-IP`）。
- **曲库扫描提示目录为空、不可读，或拦截大比例删除**：这是内置的防误删与挂载点保护机制（覆盖无权限子目录、仅剩 `.DS_Store`/`lost+found`/`@eaDir` 的空根目录、变空的嵌套挂载点如 `/music/diskA`，以及单次减少超 50% 且超 20 首音频的大批量删除）。如为掉盘或权限异常，恢复挂载/权限后重新扫描即可；若确属主动大批量删歌，请运行 `smplayer scan -config /config/config.json -allow-removals`，或在管理后台点击“重新扫描曲库”并在确认弹窗中继续。
- **没有在线歌词、艺人照片或公开歌单**：开源版默认 `"online_metadata": false`。如确需开启，请先阅读 [README 中的默认联网行为说明](../README.md#默认联网行为与-online_metadata-开关) 了解第三方条款风险，再在 `config.json` 中设为 `true` 并重启服务。
- **部分格式无法播放或无转码声音**：二进制部署请确认已安装 `ffmpeg` 且可在 `PATH` 或 `config.json` 的 `ffmpeg` 路径中执行（`ffmpeg -version`）。
- **CUE 中文乱码**：支持常见 UTF-8 / GBK / Shift-JIS / Big5 编码自动识别；极少数损坏编码文件可在本地转为 UTF-8 保存后重新扫描。
