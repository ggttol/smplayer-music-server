# SMPlayer Music Server 部署指南（中文）

[English Deployment Guide](deploy.en.md) | **中文部署指南** | [返回 README](../README.md)

> **重要声明**：本项目不提供任何音乐资源，只提供技术支持。音乐文件由使用者自行准备，并应确保拥有合法使用权。  
> **名称澄清**：本项目为自建音乐服务器，与 `smplayer.info` 的 SMPlayer 视频播放器无任何关联。

---

## 目录

1. [准备工作](#1-准备工作)
2. [快速开始：一条命令安装与 Docker Compose](#2-快速开始一条命令安装与-docker-compose)
3. [群晖 NAS 部署](#3-群晖-nas-部署)
4. [Windows 部署（Docker Desktop）](#4-windows-部署docker-desktop)
5. [macOS 部署（Docker Desktop / OrbStack）](#5-macos-部署docker-desktop--orbstack)
6. [Debian / Ubuntu 二进制 + systemd 部署](#6-debian--ubuntu-二进制--systemd-部署)
7. [从源码构建（macOS / Linux）](#7-从源码构建macos--linux)
8. [反向代理与 HTTPS（Caddy / nginx）](#8-反向代理与-httpscaddy--nginx)
9. [外网访问建议](#9-外网访问建议)
10. [创建管理员与邀请用户](#10-创建管理员与邀请用户)
11. [客户端连接指南](#11-客户端连接指南)
12. [升级、备份与恢复](#12-升级备份与恢复)
13. [迁移指南](#13-迁移指南)
14. [高级模式：CloudDrive2（实验性）](#14-高级模式clouddrive2实验性)
15. [常见问题排错](#15-常见问题排错)

---

## 1. 准备工作

- **系统与架构**：Linux（`amd64` / `arm64`）、群晖 NAS、Windows 10/11（Docker Desktop）或 macOS（Docker Desktop / OrbStack / 从源码运行），建议 512 MB 以上可用内存及足够存放转码缓存的磁盘空间。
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

## 2. 快速开始：一条命令安装与 Docker Compose

### 2.1 一条命令安装（推荐，Linux / macOS）

在已安装 Docker 与 Docker Compose v2 的 Linux 或 macOS 终端中运行：

```bash
curl -fsSL https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/install.sh | sh
```

**建议先查看脚本内容再运行**：

```bash
curl -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/install.sh
less install.sh
sh install.sh
```

脚本也支持 `--yes` 与参数/环境变量无人值守运行（运行 `sh install.sh --help` 查看全部选项）：

```bash
SMPLAYER_MUSIC_DIR="/srv/music" sh install.sh --yes --dir ./smplayer-music-server --lan yes --port 18100 --tz Asia/Shanghai
```

**脚本会做什么**：
- 检查 `docker` 与 `docker compose`（v2）是否可用（包含需要 `sudo`、守护进程未启动、旧版 `docker-compose` v1 的识别与提示）；
- 依次询问：安装目录（默认 `./smplayer-music-server`）、本地音乐目录（必须存在且可读，支持空格和中文路径）、局域网其他设备能否访问（默认允许，写入 `SMPLAYER_BIND=0.0.0.0:<端口>`；选否则为 `127.0.0.1:<端口>`）、监听端口（默认 `18100`，被占用时提示更换）与时区（默认读取系统时区）；
- 自动填入宿主机 `UID/GID` 并处理 `./data` 权限，校验通过后再写入 `config/config.json`、`.env` 与 `docker-compose.yml`（选局域网访问时 `secure_cookies` 为 `false`，并提醒公网必须配 HTTPS）；
- 若目录已安装过，自动进入**升级模式**：保留 `config/config.json`、`.env` 与 `data/`，只更新镜像；
- 启动容器、等待健康检查就绪，输出本机与局域网访问地址、首次设置码及常用命令。

**脚本不会做什么**：
- **不会自动安装 Docker**（缺少时仅给出官方安装文档链接并退出）；
- **不会修改系统防火墙或路由器规则**；
- **不会写入、移动或删除你的音乐文件**（始终以 `:ro` 只读挂载）；
- **绝不删除用户数据**，中途失败会给出原因，修复后可安全重复运行。

### 2.2 手动 Docker Compose 部署（备选）

以下命令适用于 Debian 13（`amd64` / `arm64`）、其他主流 Linux 发行版及 macOS。

#### 方式一：使用 `ghcr.io` 预构建镜像

```bash
mkdir -p smplayer-music-server/config smplayer-music-server/data smplayer-music-server/music
cd smplayer-music-server

curl -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/docker-compose.yml
curl -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/config.example.json
curl -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/.env.example

cp config.example.json config/config.json
cp .env.example .env
```

编辑 `.env`（按需修改 `MUSIC_DIR` 为宿主机音乐目录、`SMPLAYER_BIND=0.0.0.0:18100`、`TZ=Asia/Shanghai` 等），再修正 `./data` 权限并启动（以下写法同时兼容 GNU 与 BSD/macOS）：

```bash
# 让容器能写 ./data：root 用户把目录交给 1000:1000，普通用户把自己的 UID/GID 写进 .env
# （Windows / macOS Docker Desktop 与 OrbStack 可跳过这一步，保留默认 1000:1000 即可）
if [ "$(id -u)" -eq 0 ]; then
  chown -R 1000:1000 data
else
  sed "s/^SMPLAYER_UID=.*/SMPLAYER_UID=$(id -u)/; s/^SMPLAYER_GID=.*/SMPLAYER_GID=$(id -g)/" .env > .env.tmp && mv .env.tmp .env
fi

docker compose pull
docker compose up -d
```

#### 方式二：从源码本地构建镜像（或自行定制）

当你需要本地编译镜像或自定义构建时，直接克隆仓库构建：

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

# 默认使用官方上游源（deb.debian.org / proxy.golang.org / registry.npmjs.org）
docker compose up -d --build
```

> **可选构建参数**：如需调整构建时包源，可在 `.env` 中按需取消注释 `APT_MIRROR`、`GOPROXY`、`NPM_REGISTRY` 后执行 `docker compose build --no-cache && docker compose up -d`。默认留空即全部使用官方源。

### 2.3 验证启动与创建首个管理员

1. **网页首次设置（推荐）**：
   - 运行 `install.sh` 后，终端会直接打印访问地址和一次性设置码；
   - 若为手动启动，可通过 `docker compose logs --tail=50 smplayer` 或查看 `./data/setup-code.txt` 获取设置码；
   - 在浏览器打开 `http://127.0.0.1:18100/`（或局域网地址），输入设置码并设置管理员用户名与密码（至少 8 位），提交后自动登录且设置码立即作废。
2. **命令行验证与备选创建方式**：

```bash
# 查看容器健康状态与日志
docker compose ps
docker compose logs --tail=50 smplayer

# 验证健康检查接口
curl -fsS http://127.0.0.1:18100/api/health

# 备选：命令行交互创建首个管理员（密码至少 8 位）
docker compose exec smplayer smplayer useradd -config /config/config.json -admin admin
```

> **端口监听与反代重要提示**：
> - `install.sh` 默认允许局域网访问（`SMPLAYER_BIND=0.0.0.0:18100`、`secure_cookies: false`）；手动模板 `.env.example` 默认仅绑定宿主机回环地址 **`127.0.0.1:18100`**，如需局域网内由手机/电视/平板直接访问，在 `.env` 中设为 `SMPLAYER_BIND=0.0.0.0:18100` 并重新执行 `docker compose up -d`。
> - **公网访问与 Subsonic 客户端必须启用 HTTPS**。若 Docker 运行在宿主机 Caddy / nginx 反向代理后面，**务必在 `config/config.json` 中配置 `trusted_proxies`**（包含 Docker 网桥网段，如 `["127.0.0.1", "::1", "172.16.0.0/12"]`）并开启 `"secure_cookies": true`；否则所有访客在容器内都表现为同一个网桥网关 IP，**导致所有人共用一个登录失败限速计数**。
> - **每日自动备份**：容器入口脚本（`deploy/docker/entrypoint.sh`）默认每天 `04:17`（按 `TZ` 时区）自动执行 `smplayer backup`，并在 `./data/backup/` 中保留最近 `BACKUP_KEEP`（默认 14）份数据库快照。

---

## 3. 群晖 NAS 部署

以下主线流程适用于 DSM 7.2+ 的 **Container Manager（容器管理器）**，全程在 DSM 网页界面完成，**不需要开启 SSH**。

### 3.1 准备目录与配置文件（File Station）

1. 打开 **File Station**，在 `docker` 共享文件夹下新建目录 `/docker/smplayer`，并在其中新建两个子目录：`config` 与 `data`（实际物理路径通常为 `/volume1/docker/smplayer/config` 与 `/volume1/docker/smplayer/data`，请按你的存储空间编号调整）。
2. 从仓库下载 [config.example.json](../config.example.json)，上传到 `/docker/smplayer/config/` 并重命名为 `config.json`（保留 `"music_dirs": ["/music"]`；局域网 HTTP 直连保持 `"secure_cookies": false`）。
3. 确认你打算使用的群晖账号对 `/docker/smplayer/data` 拥有**读写**权限、对音乐共享文件夹（例如 `/volume1/music`）拥有**只读**权限。

### 3.2 查询账号 UID / GID（无需 SSH）

1. 打开 DSM **控制面板 → 任务计划 → 新增 → 计划的任务 → 用户定义的脚本**。
2. 常规标签页：任务名称填 `get-uid`，用户选择上述拥有音乐目录读权限的群晖账号，**取消勾选“已启用”**（只需手动运行一次）。
3. 任务设置标签页：在“运行命令”中只填一行 `id`，点击确定保存。
4. 选中刚创建的 `get-uid` 任务 → 点击上方 **运行** → 再点击 **操作 → 查看结果**，即可在标准输出中看到类似 `uid=1026(yourname) gid=100(users)` 的结果，记下这两个数字（例如 `1026:100`）；查完可删除该临时任务。

### 3.3 在 Container Manager 创建项目并启动

1. 打开 **Container Manager → 项目 → 新增**。
2. 填写项目名称 `smplayer`，路径选择 `/docker/smplayer`。
3. 来源选择 **创建 `docker-compose.yml`**，将下方完整配置直接粘贴进去，并按实际修改 `user`（你的 `UID:GID`）与音乐共享文件夹路径（如 `/volume1/music`）：

```yaml
services:
  smplayer:
    image: ghcr.io/ggttol/smplayer-music-server:latest
    container_name: smplayer
    # 替换为上一步查到的群晖账号 UID:GID（常见为 1026:100）
    user: "1026:100"
    init: true
    restart: unless-stopped
    ports:
      # 局域网直连写法；若稍后改用本机群晖反向代理提供 HTTPS，可收紧为 "127.0.0.1:18100:18100"
      - "0.0.0.0:18100:18100"
    environment:
      TZ: Asia/Shanghai
      BACKUP_KEEP: 14
    volumes:
      - /volume1/docker/smplayer/config:/config:ro
      - /volume1/docker/smplayer/data:/data
      # 将左侧替换为你的群晖音乐共享文件夹路径（保留 :ro 只读挂载）
      - /volume1/music:/music:ro
    logging:
      driver: json-file
      options:
        max-size: "10m"
        max-file: "3"
```

4. 点击 **下一步**，按向导完成创建并等待镜像拉取与项目启动。

### 3.4 查看首次设置码并创建管理员（无需 SSH）

1. 项目运行后，打开 **File Station** 进入 `/docker/smplayer/data/`，找到 `setup-code.txt`，右键使用文本编辑器打开（或下载查看），复制其中的一次性设置码；也可以在 **Container Manager → 容器 → `smplayer` → 日志** 中查看启动日志里的设置码。
2. 在浏览器打开 `http://<群晖局域网IP>:18100/`，输入设置码创建首个管理员账号。创建成功后 `setup-code.txt` 会自动清除并直接登录。

> 上面的 compose、目录权限、设置码和局域网访问已在 DSM 7.4.1（x86_64）实测；界面菜单名称可能随 DSM 版本略有不同。任务计划里看不到输出时，先在「任务计划 → 设置」里打开保存输出结果。

### 3.5 配置群晖反向代理与 HTTPS 证书（公网或 Subsonic 必选）

1. **准备证书**：打开 **控制面板 → 安全性 → 证书 → 新增**，申请 Let's Encrypt 证书或导入已有域名证书。
2. **添加反向代理**：打开 **控制面板 → 登录门户 → 高级 → 反向代理服务器 → 新增**：
   - 反向代理名称：`smplayer`
   - 来源：协议 `HTTPS`、主机名填你的域名（如 `music.example.com`）、端口 `443`（建议勾选 HSTS）
   - 目的地：协议 `HTTP`、主机名 `127.0.0.1`、端口 `18100`
3. **绑定证书**：回到 **控制面板 → 安全性 → 证书 → 设置**，把刚配置的反向代理域名绑定到对应的 HTTPS 证书。
4. **更新安全配置**：在 File Station 编辑 `/docker/smplayer/config/config.json`，将 `"secure_cookies"` 改为 `true`，并在 `"trusted_proxies"` 中包含本机与 Docker 网桥网段（如 `["127.0.0.1", "::1", "172.16.0.0/12"]`）；回到 Container Manager 编辑项目 YAML，将端口收紧为 `"127.0.0.1:18100:18100"` 后重启项目。

### 3.6 备选：SSH 命令行方式

习惯使用 SSH 的用户，也可在开启 SSH 后直接通过终端操作：

```bash
# 查看群晖用户 UID / GID
id <你的用户名>

# 在项目目录拉取更新或用命令行创建管理员（网页首次设置之外的备选方式）
cd /volume1/docker/smplayer
sudo docker compose pull && sudo docker compose up -d
sudo docker compose exec smplayer smplayer useradd -config /config/config.json -admin admin
```

---

## 4. Windows 部署（Docker Desktop）

适用于 Windows 10 / 11，需先从 [Docker 官方文档](https://docs.docker.com/desktop/setup/install/windows-install/) 安装 **Docker Desktop**（启用 WSL 2 后端）并确保其处于运行状态。

### 4.1 准备目录并下载配置（PowerShell）

打开 **PowerShell**（Windows 终端），执行：

```powershell
New-Item -ItemType Directory -Force -Path "$HOME\smplayer-music-server\config", "$HOME\smplayer-music-server\data" | Out-Null
Set-Location "$HOME\smplayer-music-server"

curl.exe -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/docker-compose.yml
curl.exe -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/config.example.json
curl.exe -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/.env.example

Copy-Item config.example.json config\config.json
Copy-Item .env.example .env
```

### 4.2 编辑 `.env`（Windows 路径与 UID/GID 说明）

运行 `notepad .env` 修改配置：

- **音乐目录路径（`MUSIC_DIR`）**：Windows Docker Desktop 推荐使用**正斜杠 `/`** 并加双引号，避免反斜杠被转义；支持空格与中文目录名：
  ```dotenv
  MUSIC_DIR="D:/Music"
  # 含空格或中文路径示例（虚构路径）：
  # MUSIC_DIR="D:/我的 音乐/收藏"
  ```
- **局域网访问**：仅本机访问保留 `SMPLAYER_BIND=127.0.0.1:18100`；需让同局域网手机/平板访问改为 `SMPLAYER_BIND=0.0.0.0:18100`（首次访问时按需在 Windows Defender 防火墙仅对专用/局域网放行端口 `18100`）。
- **时区**：例如 `TZ=Asia/Shanghai`。
- **UID / GID**：Windows Docker Desktop 下保留默认的 `SMPLAYER_UID=1000` 和 `SMPLAYER_GID=1000` 即可，**无需修改**，也无需 `chown`。

### 4.3 启动与网页首次设置

```powershell
docker compose pull
docker compose up -d
docker compose ps

# 查看首次设置码（或直接用记事本打开 .\data\setup-code.txt）
Get-Content .\data\setup-code.txt
# 也可查看启动日志中的设置码：
docker compose logs --tail=50 smplayer
```

在浏览器打开 `http://127.0.0.1:18100/`（若启用了局域网访问，同局域网设备访问 `http://<Windows局域网IP>:18100/`），输入设置码创建首个管理员账号即可。备选命令行创建：

```powershell
docker compose exec smplayer smplayer useradd -config /config/config.json -admin admin
```

---

## 5. macOS 部署（Docker Desktop / OrbStack）

预构建镜像同时包含 `linux/arm64`（Apple Silicon）与 `linux/amd64`（Intel Mac），以下步骤对 **Docker Desktop for Mac** 与 **OrbStack** 通用。

### 5.1 方式一：一条命令安装（推荐）

确认 Docker Desktop 或 OrbStack 已启动后，在“终端（Terminal）”执行：

```bash
curl -fsSL https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/install.sh | sh
```

脚本会自动检测系统时区、支持带空格和中文的音乐目录（如 `/Users/你的用户名/Music` 或外置硬盘 `/Volumes/外置硬盘/音乐`），完成后直接输出本机与局域网地址及首次设置码。

### 5.2 方式二：手动 Docker Compose 部署

```bash
mkdir -p ~/smplayer-music-server/config ~/smplayer-music-server/data
cd ~/smplayer-music-server

curl -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/docker-compose.yml
curl -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/config.example.json
curl -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/.env.example

cp config.example.json config/config.json
cp .env.example .env
```

编辑 `.env`（可用 `open -e .env` 或 `nano .env`）：
- 将 `MUSIC_DIR` 设为你的音乐目录（含空格或中文请加单引号，例如 `MUSIC_DIR='/Users/你的用户名/Music'`）；
- 如需局域网其他设备访问，设置 `SMPLAYER_BIND=0.0.0.0:18100`；
- 按需设置 `TZ=Asia/Shanghai`；
- `SMPLAYER_UID=1000` / `SMPLAYER_GID=1000` 在 Docker Desktop 与 OrbStack 下均可直接读写 `./data`，**无需修改 UID/GID，也无需执行 `sed`**。

启动并查看首次设置码：

```bash
docker compose pull
docker compose up -d

# 查看首次设置码（或在浏览器打开 http://127.0.0.1:18100/）
cat data/setup-code.txt
```

> **macOS 目录权限提示**：
> - 首次挂载外置硬盘（`/Volumes/...`）或受保护目录时，macOS 会弹出文件访问权限提示，请允许 Docker Desktop / OrbStack 访问；
> - 若使用 **Docker Desktop** 且挂载了 `/Volumes/...` 等非默认共享路径，请在 **Docker Desktop → Settings → Resources → File Sharing** 中添加该目录（OrbStack 默认自动共享 `/Users` 与 `/Volumes`）。

---

## 6. Debian / Ubuntu 二进制 + systemd 部署

以下步骤以 Debian 13 / Ubuntu 24.04 为例：

### 6.1 安装依赖与创建专用系统用户

```bash
sudo apt-get update
sudo apt-get install -y --no-install-recommends ffmpeg fonts-noto-cjk ca-certificates

sudo useradd --system --home-dir /var/lib/smplayer --create-home --shell /usr/sbin/nologin smplayer
sudo mkdir -p /etc/smplayer /var/lib/smplayer
sudo chown -R smplayer:smplayer /var/lib/smplayer
```

### 6.2 下载预编译二进制包并安装配置

推荐直接从 [GitHub Releases](https://github.com/ggttol/smplayer-music-server/releases) 下载对应架构（`amd64` 或 `arm64`）的发行压缩包并校验 SHA256（内含 `smplayer` 二进制、`LICENSE`、`config.example.json` 与 `deploy/systemd/*` 样例；也可按第 7 节自行从源码编译）：

```bash
VERSION=v1.0.1          # 替换为 Releases 页面最新版本号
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

### 6.3 启用 systemd、定时备份并创建管理员

```bash
# 安装服务与每日备份定时器
sudo install -m 0644 deploy/systemd/smplayer.service /etc/systemd/system/
sudo install -m 0644 deploy/systemd/smplayer-backup.service /etc/systemd/system/
sudo install -m 0644 deploy/systemd/smplayer-backup.timer /etc/systemd/system/

sudo systemctl daemon-reload
sudo systemctl enable --now smplayer.service smplayer-backup.timer
sudo systemctl status smplayer.service

# 方式一（推荐）：查看首次设置码并在网页创建管理员
sudo cat /var/lib/smplayer/setup-code.txt
# （或 sudo journalctl -u smplayer -n 50 --no-pager）

# 方式二（备选）：命令行直接创建管理员与手动扫描
sudo -u smplayer /usr/local/bin/smplayer useradd -config /etc/smplayer/config.json -admin admin
sudo -u smplayer /usr/local/bin/smplayer scan -config /etc/smplayer/config.json
```

---

## 7. 从源码构建（macOS / Linux）

构建环境要求：**Go 1.27+**、**Node.js 24.x**（及对应 `npm`）。

```bash
git clone https://github.com/ggttol/smplayer-music-server.git
cd smplayer-music-server

# 1. 构建嵌入式 Web 播放器与管理后台
(cd web && npm ci && npm run build)
(cd admin && npm ci && npm run build)

# 2. 构建静态单二进制（版本号不依赖旧 git 历史）
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=v1.0.1" -o smplayer ./cmd/smplayer

# 验证版本
./smplayer version
```

跨平台交叉编译示例（例如在 macOS 上编译 Linux `amd64`）：

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -ldflags "-s -w -X main.version=v1.0.1" -o smplayer-linux-amd64 ./cmd/smplayer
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
# 启动后按终端打印的首次设置码打开 http://127.0.0.1:18100/ 创建管理员（也可先执行 ./smplayer useradd）
./smplayer serve -config ./local-config.json
```

---

## 8. 反向代理与 HTTPS（Caddy / nginx）

**强烈建议**始终通过 HTTPS 对外提供服务（尤其是使用 Subsonic 客户端时必须启用 HTTPS）。

### 8.1 配置 `secure_cookies` 与 `trusted_proxies`

在 `config.json` 中：

- 将 `"secure_cookies": true` 打开；
- 将反代服务器地址填入 `"trusted_proxies"`：
  - **二进制 / systemd（本机反代）**：`"trusted_proxies": ["127.0.0.1", "::1"]`；
  - **Docker 默认 bridge 网络 + 宿主机 Caddy/nginx**：容器看到的对端地址通常是 Docker 网桥网关（如 `172.18.0.1`），可填入实际网桥网段（通过 `docker network inspect` 查询），例如 `"trusted_proxies": ["127.0.0.1", "::1", "172.16.0.0/12"]`。
  - 切勿在直接暴露端口的情况下将公网段加入 `trusted_proxies`，否则攻击者可伪造 `X-Forwarded-For` 绕过登录限速。服务端仅从 `X-Forwarded-For` 解析客户端 IP，**始终忽略 `X-Real-IP`**。

### 8.2 Caddy 示例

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

### 8.3 nginx 示例

参考 [deploy/nginx/smplayer.conf.example](../deploy/nginx/smplayer.conf.example)，关键配置项包括：
- `proxy_http_version 1.1;`
- `proxy_set_header X-Forwarded-For $remote_addr;`（直接覆写而不是拼接外部不可信头）
- `proxy_buffering off;` 与 `proxy_request_buffering off;`（确保音频 Range 流式播放与长耗时转码不卡顿）
- `proxy_read_timeout 600s;`

### 8.4 内置 TLS（不使用反代）

如果希望 SMPlayer 直接终结 TLS，可在 `config.json` 中配置 `tls_cert` 与 `tls_key`（PEM 格式；证书续期替换后会自动热加载，同端口 HTTP 请求会自动 308 跳转至 HTTPS，且会自动启用 `Secure` Cookie）。

---

## 9. 外网访问建议

- **最安全方案（推荐）**：不开放公网端口，仅通过 WireGuard / Tailscale / Headscale 等私有加密组网访问家中的 SMPlayer 服务。
- **域名 + HTTPS 方案**：使用独立域名配 Caddy 或 nginx 提供有效 TLS 证书，关闭宿主机直连端口 `18100` 的外网防火墙入站规则，仅开放 `443`（及用于 ACME 签发的 `80`）。
- **账号与限速**：保持“只能用邀请码注册”开启（默认开启）；为每个家庭成员分配独立账号和 8 位以上强密码；确认 `trusted_proxies` 配置准确，使登录失败限速按真实客户端 IP 生效。

---

## 10. 创建管理员与邀请用户

### 10.1 创建首个管理员（网页首次设置为主，命令行为备选）

1. **网页首次设置（推荐，默认）**：
   - 数据库尚无任何用户时，启动服务会自动生成一次性高熵设置码，打印到启动日志并写入 `<data_dir>/setup-code.txt`（权限 `0600`）。
   - 打开 Web 播放器首页（`/`）或管理后台（`/admin/`），输入设置码与管理员账号密码（至少 8 位）即可完成创建并自动登录。
   - 首个用户创建后设置码立即作废、`setup-code.txt` 自动删除；若输错次数达到全局上限导致作废，重启服务即可生成新码。
2. **命令行交互创建（备选）**：
   - Docker：`docker compose exec smplayer smplayer useradd -config /config/config.json -admin admin`
   - 二进制：`sudo -u smplayer smplayer useradd -config /etc/smplayer/config.json -admin admin`
   - 通过 `useradd` 创建首个用户后，网页设置码也会立即失效。
3. **一次性环境变量（备选，仅无任何用户时生效）**：
   - 在 `.env` 中临时设置 `SMPLAYER_ADMIN_USER` 与 `SMPLAYER_ADMIN_PASSWORD`（至少 8 位）并在 `docker-compose.yml` 取消对应 `environment` 注释。
   - 首次启动创建完成后，**务必立即从 `.env` 与 compose 配置中删除密码并重建容器**。若数据库已有任意用户，该环境变量会被忽略，陌生人无法抢注管理员。

### 10.2 邀请家人与管理账号

- 登录管理后台 `/admin/` → **用户** → 生成邀请码（可设有效天数），或批量创建普通账号；
- 命令行也可生成邀请码：`smplayer invite -config /config/config.json -days 7`；
- 重置任意用户密码并强制踢出其旧会话：`smplayer passwd -config /config/config.json <用户名>`。

---

## 11. 客户端连接指南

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

## 12. 升级、备份与恢复

### 12.1 升级

- **一条命令脚本升级（推荐）**：直接再次运行 `install.sh` 并选择同一安装目录，脚本会自动识别为升级模式，不覆盖 `config/config.json`、`.env` 与 `data/`，仅拉取最新镜像并重启。
- **Docker（镜像手动升级）**：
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

### 12.2 备份

备份快照包含全部账号、收藏、歌单、播放记录、歌词缓存与曲库索引（不含音频文件与转码缓存）：

- **自动备份**：Docker 容器内与 `systemd` 方案均默认每天 `04:17` 自动备份至 `<data_dir>/backup/smplayer-YYYYMMDD-HHMMSS.db`，保留最近 14 份。
- **手动命令**：`smplayer backup -config /config/config.json -keep 14`
- **管理后台**：登录 `/admin/` → **系统** → 点击“现在备份”或下载历史快照。

### 12.3 恢复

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

## 13. 迁移指南

- **整机迁移**：停止旧服务器，打包复制 `config/`、`data/smplayer.db`、`data/secret.key`（以及可选的 `data/art/`；`data/cache/` 可不搬迁，播放时会自动重建），在新机器按相同顺序挂载 `music_dirs` 后启动即可。
- **移动或重命名音乐文件**：只要文件内容（大小与内容指纹）未改变，再次扫描时会自动匹配原曲目记录并保留曲目 ID、收藏、歌单与播放历史。
- **合辑目录移动与修改标签说明**：
  - 无专辑艺人的同名合辑按各自目录隔离（同合辑下的 `CD1`/`CD2` 仍合并）；整目录移动且曲目文件字节未变时，扫描器会尽量沿用原合辑专辑 ID（若移动同时修改了文件字节则会生成新 ID）。
  - 修改音频的 `album`（专辑名）或 `album_artist`（专辑艺人）标签，会导致该专辑生成新的专辑 ID。
- **注意事项**：多目录配置 `music_dirs` 时，数据库中的相对路径包含根目录索引（`0/...`、`1/...`），迁移时请保持 `music_dirs` 数组顺序与原先一致。

---

## 14. 高级模式：CloudDrive2（实验性）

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

## 15. 常见问题排错

- **局域网内其他设备打不开（本机可打开，手机/平板连不上）**：
  1. 检查 `.env` 中的 `SMPLAYER_BIND` 是否为 `0.0.0.0:18100`（手动模板默认 `127.0.0.1:18100` 仅本机可访问；修改后需执行 `docker compose up -d` 生效）；
  2. 检查宿主机防火墙（Linux `ufw`/`firewalld`、Windows Defender 防火墙、macOS 防火墙或群晖防火墙）是否允许局域网访问该端口（仅在受信任局域网放行，勿向公网直接暴露明文端口）；
  3. 确认手机与服务器在同一局域网且路由器未开启 AP 隔离 / 访客网络隔离；
  4. 确认地址栏填写的是 `http://<服务器局域网IP>:<端口>/`（未配 HTTPS 证书前请用 `http://`，不要用 `127.0.0.1`）。
- **首次设置码在哪里看 / 设置码失效了怎么办**：
  - 数据库尚无任何用户时，启动服务会在**启动日志**（`docker compose logs --tail=50 smplayer` 或群晖 Container Manager 日志）与数据目录的 **`data/setup-code.txt`** 同时输出一次性设置码；
  - 创建第一个账号后（无论通过网页还是 `useradd`），设置码会立即作废并自动删除 `data/setup-code.txt`；若输错次数达到上限作废，重启服务（`docker compose restart smplayer`）即可生成新码；
  - 若使用的是尚未支持网页首次设置码的旧版镜像，可直接使用备选命令 `docker compose exec smplayer smplayer useradd -config /config/config.json -admin admin`。
- **国内网络拉取 `ghcr.io` 镜像慢或超时**：
  - 可在宿主机 Docker 设置（Linux `/etc/docker/daemon.json` 或 Docker Desktop / OrbStack 设置）中自行配置可用的 Docker 代理或镜像加速；
  - 也可克隆仓库本地从源码构建镜像（`docker compose up -d --build`，见第 2.2 节与第 7 节），或在 Linux 服务器上直接使用 GitHub Releases 预编译二进制包配合 systemd 运行（见第 6 节）。
- **容器启动报 `permission denied` 打开 `/data/smplayer.db`**：容器默认以 UID/GID `1000:1000` 运行，请检查宿主机 `./data` 目录属主（root 用户执行 `chown -R 1000:1000 data`，Linux 普通用户在 `.env` 中将 `SMPLAYER_UID`/`SMPLAYER_GID` 改为 `id -u`/`id -g`；Windows/macOS Docker Desktop 保留 `1000:1000` 即可）。
- **登录后立刻退回登录页**：通常是 `config.json` 中 `"secure_cookies": true` 但你正通过明文 `http://` 访问。请改用 HTTPS 访问，或在仅限局域网 HTTP 测试时临时设为 `false`。
- **日志或后台里所有用户 IP 都显示为反代/网桥 IP（或触发了误限速）**：请在 `config.json` 的 `trusted_proxies` 中加入反代 IP 或 Docker 网桥网段，并确认反代正确设置了 `X-Forwarded-For`（服务端不使用 `X-Real-IP`）。
- **曲库扫描提示目录为空、不可读，或拦截大比例删除**：这是内置的防误删与挂载点保护机制（覆盖无权限子目录、仅剩 `.DS_Store`/`lost+found`/`@eaDir` 的空根目录、变空的嵌套挂载点如 `/music/diskA`，以及单次减少超 50% 且超 20 首音频的大批量删除）。如为掉盘或权限异常，恢复挂载/权限后重新扫描即可；若确属主动大批量删歌，请运行 `smplayer scan -config /config/config.json -allow-removals`，或在管理后台点击“重新扫描曲库”并在确认弹窗中继续。
- **没有在线歌词、艺人照片或公开歌单**：开源版默认 `"online_metadata": false`。如确需开启，请先阅读 [README 中的默认联网行为说明](../README.md#默认联网行为与-online_metadata-开关) 了解第三方条款风险，再在 `config.json` 中设为 `true` 并重启服务。
- **部分格式无法播放或无转码声音**：二进制部署请确认已安装 `ffmpeg` 且可在 `PATH` 或 `config.json` 的 `ffmpeg` 路径中执行（`ffmpeg -version`）。
- **CUE 中文乱码**：支持常见 UTF-8 / GBK / Shift-JIS / Big5 编码自动识别；极少数损坏编码文件可在本地转为 UTF-8 保存后重新扫描。
