# SMPlayer Music Server

[English](README.en.md) | **简体中文**

> **重要声明**：本项目不提供任何音乐资源，只提供技术支持。音乐文件由使用者自行准备，并应确保拥有合法使用权。  
> **名称澄清**：本项目为自建音乐服务器，与 `smplayer.info` 的 SMPlayer 开源视频播放器无任何关联，并非其官方服务器。

SMPlayer Music Server 是一款开源、轻量的自建私有音乐服务器（Go 单二进制 + SQLite + 嵌入式 Web 播放器与管理后台），面向个人或家庭部署，将你自有硬盘或 NAS 中的本地音乐文件通过 Web 端、SMPlayer 客户端及兼容 Subsonic 的第三方应用随时播放。

---

## 核心特性

- **本地音乐库（默认、只读）**：直接扫描一个或多个本地音乐目录（Docker 中默认以 `:ro` 只读挂载），支持 MP3、FLAC、WAV、APE、DSF、DFF、DTS、M4A、AAC、OGG、OPUS、WMA、AIFF、WV、ALAC 等音频格式，以及同目录封面图、内嵌封面、`.lrc` 歌词、`.cue` 整轨分轨与本地 MV 视频。
- **稳定 ID 与多层防误删保护**：按文件大小与修改时间增量跳过未改动文件；文件移动或改名时通过大小与内容指纹保留原有曲目 ID，避免丢失收藏、歌单和播放记录；内置无权限子树保护、空根目录/嵌套挂载点丢失保护及大比例删除拦截（单次减少超 50% 且超 20 首时拒绝自动标删，需显式确认）。
- **按需实时转码与 Range 播放**：支持原生音频 Range 拖放，对 APE、DSD、DTS、WAV 及 CUE 分轨按需经 `ffmpeg` 转码并缓存；支持播放响度分析（ReplayGain 2.0）。
- **单二进制内嵌双前端**：内置完整的响应式 Web 音乐播放器（`/`）与管理后台（`/admin/`），支持多账号、邀请码注册、账号有效期、后台任务查看与在线数据库备份。
- **Subsonic 兼容 API**：提供 `/rest/*` Subsonic 接口，可接入 SMPlayer 原生客户端及主流第三方 Subsonic 客户端。
- **默认离线隐私优先**：开源本地模式下 `online_metadata` 默认为 `false`，不主动向第三方查询歌词、封面、艺人图片或公开歌单。

---

## 系统架构

```text
+-------------------------------------------------------------------+
|                      浏览器 / 原生客户端 / Subsonic App             |
+---------------------------------+---------------------------------+
                                  | HTTPS (强烈推荐，含 Subsonic 认证)
                                  v
+-------------------------------------------------------------------+
|                   反向代理 (Caddy / nginx, TLS 终结)                |
+---------------------------------+---------------------------------+
                                  | HTTP (127.0.0.1:18100)
                                  v
+-------------------------------------------------------------------+
|                 SMPlayer Music Server (Go 单二进制)                 |
|  - Web 播放器 (/)           - 管理后台 (/admin/)                    |
|  - JSON API (/api/*)        - Subsonic API (/rest/*)              |
|  - 本地增量扫描 / 标签解析   - ffmpeg 实时转码与响度计算            |
+---------------+-----------------------------------+---------------+
                | 只读 (:ro)                        | 读写
                v                                   v
   +-------------------------+         +---------------------------+
   |    本地音乐目录 (/music)  |         |   数据目录 (/data)         |
   |  (用户自备音频/封面/LRC)  |         |  smplayer.db / cache /    |
   +-------------------------+         |  art / backup             |
                                       +---------------------------+
```

---

## 5 分钟快速开始（Docker Compose）

> 详细部署方式（群晖 NAS 界面操作、Windows Docker Desktop、macOS、Debian/Ubuntu 二进制 + systemd、从源码构建、Caddy/nginx HTTPS、备份与迁移等）请阅读 [中文部署指南](docs/deploy.zh-CN.md)（[English Deployment Guide](docs/deploy.en.md)）。

### 方式一：一条命令安装（推荐，Linux / macOS）

已安装 Docker 与 Docker Compose v2 后，在终端执行：

```bash
curl -fsSL https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/install.sh | sh
```

如果习惯先看脚本再运行（推荐）：

```bash
curl -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/install.sh
less install.sh
sh install.sh
```

> **脚本行为说明**：
> - **会做什么**：检查 Docker 与 Docker Compose v2；交互询问安装目录（默认 `./smplayer-music-server`）、本地音乐目录（支持空格和中文，只读 `:ro` 挂载）、是否允许局域网设备访问（默认允许）、监听端口（默认 `18100`）与时区；校验后写入 `config/config.json`、`.env`、`docker-compose.yml` 并设置 `UID/GID` 与 `data` 权限；启动容器等待健康检查，并输出本机/局域网访问地址、首次设置码与常用命令。若目标目录已安装，将自动识别为**升级**，只更新镜像，不覆盖现有配置与数据。支持 `--yes` 及环境变量无人值守运行（`sh install.sh --help`）。
> - **不会做什么**：**不会自动安装 Docker、不会修改系统防火墙或路由器规则、不会修改/删除你的音乐文件、永不删除已有用户数据**。
> - Windows 用户请查看 [Windows（Docker Desktop）部署章节](docs/deploy.zh-CN.md#4-windows-部署docker-desktop)；群晖 NAS 用户请查看 [群晖 NAS 界面部署章节](docs/deploy.zh-CN.md#3-群晖-nas-部署)。

### 方式二：手动 Docker Compose 部署（备选）

#### 使用预构建镜像（`ghcr.io`）

```bash
mkdir -p smplayer-music-server/config smplayer-music-server/data smplayer-music-server/music
cd smplayer-music-server

curl -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/docker-compose.yml
curl -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/config.example.json
curl -fsSLO https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/.env.example

cp config.example.json config/config.json
cp .env.example .env
# 按需编辑 .env（例如 MUSIC_DIR、SMPLAYER_BIND、TZ）。
# Linux 让容器能写 ./data（跨平台写法，兼容 Linux 与 macOS；Docker Desktop/OrbStack 保留默认 1000:1000 即可）：
if [ "$(id -u)" -eq 0 ]; then
  chown -R 1000:1000 data
else
  sed "s/^SMPLAYER_UID=.*/SMPLAYER_UID=$(id -u)/; s/^SMPLAYER_GID=.*/SMPLAYER_GID=$(id -g)/" .env > .env.tmp && mv .env.tmp .env
fi

docker compose pull
docker compose up -d
```

#### 从源码本地构建镜像（或自行定制）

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

# 默认全部使用官方上游镜像源；如需使用可选构建参数，可在 .env 中设置
docker compose up -d --build
```

### 创建首个管理员（网页首次设置为主）与验证

1. **网页首次设置（推荐）**：服务首次启动且数据库尚无用户时，会自动生成一次性设置码并输出到容器日志与 `data/setup-code.txt`（一键安装脚本也会直接打印）。在浏览器打开访问地址（例如 `http://127.0.0.1:18100/` 或局域网地址），输入设置码即可创建首个管理员并自动登录，完成后设置码自动作废。
2. **命令行创建（备选）**：
   ```bash
   # 检查健康状态
   curl -fsS http://127.0.0.1:18100/api/health

   # 交互创建首个管理员账号（密码至少 8 位）
   docker compose exec smplayer smplayer useradd -config /config/config.json -admin admin
   ```

> **端口监听与反代重要提示**：
> - 一键安装脚本默认允许局域网访问（`SMPLAYER_BIND=0.0.0.0:18100`、`secure_cookies: false`）；手动模板 `.env.example` 默认仅绑定到宿主机回环地址 **`127.0.0.1:18100`**，如需局域网设备直连可改为 `SMPLAYER_BIND=0.0.0.0:18100` 并重新执行 `docker compose up -d`。
> - **公网访问与 Subsonic 客户端必须启用 HTTPS**。若 Docker 运行在宿主机 Caddy / nginx 反向代理之后，**必须在 `config/config.json` 中配置 `trusted_proxies`**（包含 Docker 网桥网段，如 `["127.0.0.1", "::1", "172.16.0.0/12"]`）并开启 `"secure_cookies": true`；否则所有访客在容器内都会显示为同一个网桥网关 IP，**导致所有用户共用同一个登录失败次数限速桶**。详见 [反向代理与 HTTPS](docs/deploy.zh-CN.md#8-反向代理与-httpscaddy--nginx)。

---

## 配置项说明（`config.json`）

完整示例见 [config.example.json](config.example.json)。所有配置键与代码保持一一对应：

| 配置键 | 类型 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `listen` | `string` | `"127.0.0.1:18100"` | HTTP/HTTPS 监听地址（容器示例配置为 `"0.0.0.0:18100"`） |
| `data_dir` | `string` | 必填 | 数据目录，存放 `smplayer.db`、`secret.key`、`cache/`、`art/`、`backup/` |
| `library` | `string` | `"local"`（省略且有 `cd2_url` 时为 `"cd2"`） | 曲库来源：`"local"`（本地目录，默认）或 `"cd2"`（CloudDrive2 高级模式） |
| `music_dirs` | `string[]` | `local` 模式必填 | 本地音乐根目录列表（只读使用，例如 `["/music"]`） |
| `scan_interval_hours` | `int` | `6` | 本地目录自动增量扫描周期（小时）；设为 `0` 关闭定时扫描 |
| `scan_workers` | `int` | `6`（范围 `1`–`9`） | 并发调用 `ffprobe` 解析音频标签的工作协程数 |
| `cache_max_gb` | `int` | `100` | 转码缓存容量上限（GB），超限时自动清理最久未播放文件 |
| `ffmpeg` | `string` | `"ffmpeg"` | `ffmpeg` 可执行文件路径（`ffprobe` 自动取同目录或 `PATH`） |
| `online_metadata` | `bool` | 开源/本地模式 `false`；旧式 CD2 配置省略时 `true` | 总开关：是否允许主动向第三方查询歌词、封面、艺人图、热歌与公开歌单 |
| `lyrics_proxy` | `string` | `""` | 可选 HTTP/SOCKS5 代理地址，用于播客或海外元数据请求 |
| `secure_cookies` | `bool` | `false` | 为会话 Cookie 附加 `Secure` 属性；启用 HTTPS（含反代）时应设为 `true`（配置 `tls_cert` 时自动启用） |
| `trusted_proxies` | `string[]` | `[]` | 受信反向代理的 IP 或 CIDR 列表（如 `["127.0.0.1", "::1"]`）；默认不信任 `X-Forwarded-For`，且始终忽略 `X-Real-IP` |
| `tls_cert` / `tls_key` | `string` | `""` | 可选内置 TLS 证书与私钥 PEM 路径（变更自动热加载，同端口 HTTP 自动跳 HTTPS） |
| `public_url` | `string` | `""` | 可选对外访问根地址 |
| `source_url` | `string` | `"https://github.com/ggttol/smplayer-music-server"` | 页面底部展示的源代码链接（AGPL-3.0 第 13 条；改版部署时可改为你公开的源码仓库地址） |
| `cd2_url` / `cd2_token` / `cd2_root` / `catalog_db` / `cd2_interval` / `cd2_clock_file` / `cd2_template` / `scan_ignore_playback` | — | — | 仅 `library: "cd2"` 高级模式使用；`cd2_token` 亦支持环境变量 `SMPLAYER_CD2_TOKEN` |

---

## 默认联网行为与 `online_metadata` 开关

为了保护隐私并减少不必要的外部依赖，**开源版默认 `online_metadata: false`**：

- **当 `online_metadata` 为 `false`（默认）时**：
  - 服务器**不会**主动向任何第三方元数据服务发出网络请求。
  - 封面仅使用同目录封面图片、音频内嵌封面及本地程序生成的默认封面；歌词仅读取同目录 `.lrc` 文件及音频内嵌歌词标签；不抓取艺人照片、歌手别名/热歌及公开歌单。
  - 用户在播放器中**主动添加**的播客 RSS 订阅与网络电台流地址属于用户显式请求，不受 `online_metadata` 限制。
- **当 `online_metadata` 设为 `true` 时**：
  - 服务器后台或按需访问以下第三方公开接口以补充元数据（不下载或分发第三方音频文件）：
    - 在线歌词：`lrclib.net`、`music.163.com`、`c.y.qq.com` / `u.y.qq.com`、`lyrics.kugou.com`
    - 艺人图片、别名/热歌、专辑/MV 封面及公开歌单匹配：`music.163.com`、`c.y.qq.com` / `y.gtimg.cn`、`api.deezer.com`、`zh.wikipedia.org`、`www.wikidata.org`（及 Wikimedia 图片地址）
  - **条款风险提示**：上述第三方服务的接口可用性、频率限制与服务条款均由各服务提供方决定。开启 `online_metadata: true` 产生的第三方条款风险与网络访问责任由部署者自行评估并承担。
- **向后兼容**：若现有旧配置包含 `cd2_url` 且未显式写 `library` 和 `online_metadata`，系统仍按旧式 CD2 模式并默认开启 `online_metadata: true`，确保历史配置升级后行为不变。
- 当前 `online_metadata` 状态可在 Web 播放器“设置 → 外观与歌词”与管理后台“概览 / 系统”页面直接查看。

---

## 客户端与开源范围说明

> **注意**：仅本仓库中的 **SMPlayer Music Server（服务器端）** 开源（AGPL-3.0-only）；Apple 端与 Android 端官方客户端均为闭源软件，本仓库不包含客户端源代码。

- **Web 播放器**：内置在服务器中，任意现代浏览器打开服务器地址即可使用。
- **iPhone / iPad / Mac / Apple TV（SMPlayer 官方客户端，闭源）**：均已上架 [App Store](https://apps.apple.com/cn/app/id6828838119)（当前版本 1.1.0）；**Apple Watch** 随 iPhone App 一同安装。
- **Android（SMPlayer 官方客户端，闭源）**：通过官网 [https://smplayer.gaotao.vip](https://smplayer.gaotao.vip) 下载安装（当前版本 1.0.8）。
- **第三方 Subsonic 客户端**：支持 Feishin、Symfonium、Amperfy、音流等兼容 Subsonic API 的客户端。

---

## 安全说明

1. **密码存储**：所有用户密码均以单向 `bcrypt` 哈希存储在 `users.pass_hash` 字段中，服务器**不存储明文密码，也不存在任何可逆加密的密码列**（早期数据库结构曾存在 `app_pass_enc` / `login_pass_enc` 字段，已在 schema v9 中清空且当前代码完全不再读写）。会话令牌在数据库中仅存储 SHA-256 哈希。
2. **Subsonic 认证必须使用 HTTPS**：由于不保存可逆明文密码，Subsonic 接口仅支持密码认证（`p=` 明文或 `enc:` 十六进制编码），不支持 `token + salt`（MD5）或 `apiKey`。因此**切勿在明文 HTTP 公网环境中使用 Subsonic 客户端**，请务必通过 Caddy/nginx 反向代理或内置 TLS 启用 HTTPS。
3. **首次建管理员**：无默认弱密码；无人注册时陌生人无法抢注管理员。数据库用户数为 0 时，启动仅在本地日志与 `data/setup-code.txt`（`0600`）中生成一次性高熵设置码供网页首次设置（含常量时间校验、全局错误次数作废、创建首个用户后立即失效并清理文件）；也保留命令行 `smplayer useradd -admin` 与一次性的 `SMPLAYER_ADMIN_USER` / `SMPLAYER_ADMIN_PASSWORD` 环境变量作为备选。
4. **防 IP 伪造限速**：登录、注册和 Subsonic 认证共用失败次数限速。默认完全忽略 `X-Forwarded-For`，且始终忽略可由客户端伪造的 `X-Real-IP`；仅当直接连接对端位于 `trusted_proxies` 中时才从右向左解析 `X-Forwarded-For` 中的真实客户端 IP。
5. **只读音乐目录与多层防误删**：音乐目录严格以只读方式打开，拒绝路径穿越（`..`）与指向 `music_dirs` 之外的符号链接；无权限子树/坏链接、空根目录（即使残留 `.DS_Store`/`lost+found`/`@eaDir` 等非音频文件）或变空的嵌套挂载点均会保留既有记录；若单次扫描将移除某根目录超 50% 且超 20 首既有音频，扫描器会自动拒绝标删，确属主动删除时可通过 `smplayer scan -allow-removals` 或管理后台确认执行。
6. 漏洞上报请见 [SECURITY.md](SECURITY.md)。

---

## 常见问题（FAQ）

**Q：音乐文件应该按什么目录结构存放？**  
A：如果音频文件已有完整的内嵌标签（ID3 / Vorbis Comments / MP4 tags），任意目录结构均可正确识别。若部分文件缺少标签，推荐按 `样例歌手甲/示例专辑/01 示例曲目.flac`（多碟可用 `CD1`、`Disc 2` 子目录）组织，扫描器会自动从目录和文件名推断歌手、专辑、碟号与曲号。不同目录下的同名合辑（无专辑艺人）会按目录隔离为各自独立的专辑，同一合辑下的 `CD1`/`CD2` 仍会自动合并。

**Q：重新扫描、移动文件或修改标签后，收藏和歌单会丢吗？**  
A：
- 未变更的文件按路径 + 大小 + 修改时间直接跳过。
- 移动或重命名音频文件时，只要文件内容未变，扫描器会通过大小与内容指纹保留原曲目 ID（同名合辑整目录移动时也会尽量保留原专辑 ID）；但若在移动的同时修改了音频文件字节，则会生成新的曲目/专辑 ID。
- 修改音频的**专辑名或专辑艺人标签**会导致该专辑派生出新的专辑 ID。

**Q：NAS 硬盘掉盘、目录权限异常或误删大量文件时，扫描会清空曲库吗？**  
A：不会。不可读根目录、无音频根目录（含仅剩 `.DS_Store` / `lost+found` / `@eaDir` 等杂文件）、变空的嵌套挂载点（如 `/music/diskA`）及权限拒绝的子目录都会保留既有记录；若一次扫描将删除某根目录超过 50% 且超过 20 首既有音频，也会拦截并提示。确属主动大批量删歌时，可执行 `smplayer scan -config <配置> -allow-removals`，或在管理后台点击“重新扫描曲库”后确认继续。

**Q：遇到问题如何反馈？**  
A：请在 GitHub Issues 提交问题报告（详见 [CONTRIBUTING.md](CONTRIBUTING.md)）。仅通过 GitHub Issues 提供技术支持，不受理寻找音乐资源、网盘分享链接或破解相关的请求。

---

## 免责声明

- 本项目仅作为开源自建音乐服务器软件提供技术支持，**不提供、不存储、不分发、不索引、不推荐任何音乐资源、音频文件或第三方下载渠道**。
- 使用者应自行准备音频文件，并确保对所使用的全部内容拥有合法权利，严格遵守所在国家与地区的著作权及相关法律法规。
- 本项目的 GitHub Issues 仅用于软件缺陷反馈与技术交流，**不受理任何索要音乐资源、网盘分享链接或破解工具的请求**，相关 Issue 将被直接关闭。
- 使用者在开启可选的 `online_metadata` 功能或自行配置播客、网络电台地址时，应自行承担相关网络访问与第三方服务条款合规责任。

---

## 参与贡献与变更记录

- 贡献指南：[CONTRIBUTING.md](CONTRIBUTING.md)
- 安全策略：[SECURITY.md](SECURITY.md)
- 变更记录：[CHANGELOG.md](CHANGELOG.md)
- 第三方组件与数据授权声明：[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)

---

## 许可证

Copyright (C) ggttol.

本项目基于 **GNU Affero General Public License v3.0 only**（SPDX：`AGPL-3.0-only`）许可协议开源，完整协议文本见 [LICENSE](LICENSE)。

根据 AGPL-3.0 第 13 条，若你修改了本程序并通过网络向用户提供服务，必须向网络交互用户提供修改版本的完整对应源代码；你可以在 `config.json` 中配置 `source_url`，使播放器与管理后台中的“源代码”链接指向你公开的源码地址。

内置第三方库与数据文件（含 OpenCC、rime-cantonese 等）的版权与许可证信息详见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。
