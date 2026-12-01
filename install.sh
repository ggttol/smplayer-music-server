#!/bin/sh
# SMPlayer Music Server interactive / unattended installer (POSIX sh)
#
# Usage:
#   curl -fsSL https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/install.sh | sh
#   sh install.sh [--yes] [--dir PATH] [--music-dir PATH] [--lan yes|no] [--port PORT] [--tz TIMEZONE]
#
# What this script does:
#   - Checks Docker and Docker Compose v2 availability (never installs Docker, never changes firewall)
#   - Creates config/config.json, .env, docker-compose.yml in the install directory (validated before writing)
#   - Detects existing installations and upgrades the image only, never overwriting config/env or deleting data
#   - Starts the container, waits for health check, and prints access URLs and the first-run setup code
#
# Project notice: This project does not provide any music content; it only provides technical support.

set -eu

REPO_URL="https://github.com/ggttol/smplayer-music-server"
IMAGE_REF="ghcr.io/ggttol/smplayer-music-server:latest"

# --- Language detection (LC_ALL / LC_MESSAGES / LANG) ---
IS_ZH=0
_locale="${LC_ALL:-${LC_MESSAGES:-${LANG:-}}}"
case "$_locale" in
  zh*|ZH*) IS_ZH=1 ;;
esac

# --- Runtime state ---
AUTO_YES=0
OPT_DIR="${SMPLAYER_INSTALL_DIR:-}"
OPT_MUSIC_DIR="${SMPLAYER_MUSIC_DIR:-}"
OPT_LAN="${SMPLAYER_LAN:-}"
OPT_PORT="${SMPLAYER_PORT:-}"
OPT_TZ="${SMPLAYER_TZ:-}"

USE_SUDO=0
INSTALL_DIR=""
MUSIC_DIR=""
ALLOW_LAN="yes"
PORT="18100"
BIND_HOST="0.0.0.0"
TZ_VAL=""
RUN_UID="1000"
RUN_GID="1000"
IS_UPGRADE=0

TMP_COMPOSE=""
TMP_ENV=""
TMP_CONFIG=""

cleanup_tmp() {
  [ -n "$TMP_COMPOSE" ] && [ -f "$TMP_COMPOSE" ] && rm -f -- "$TMP_COMPOSE" 2>/dev/null || true
  [ -n "$TMP_ENV" ] && [ -f "$TMP_ENV" ] && rm -f -- "$TMP_ENV" 2>/dev/null || true
  [ -n "$TMP_CONFIG" ] && [ -f "$TMP_CONFIG" ] && rm -f -- "$TMP_CONFIG" 2>/dev/null || true
}
trap cleanup_tmp EXIT HUP INT TERM

# --- Bilingual output helpers ---
t() {
  if [ "$IS_ZH" = "1" ]; then
    printf '%s' "$1"
  else
    printf '%s' "$2"
  fi
}

info() {
  printf '%s\n' "$(t "$1" "$2")"
}

warn() {
  printf '%s %s\n' "$(t '[提示]' '[WARN]')" "$(t "$1" "$2")" >&2
}

err() {
  printf '%s %s\n' "$(t '[错误]' '[ERROR]')" "$(t "$1" "$2")" >&2
}

die() {
  err "$1" "$2"
  exit 1
}

usage() {
  if [ "$IS_ZH" = "1" ]; then
    cat <<'EOF'
SMPlayer Music Server 一键安装 / 升级脚本

用法:
  sh install.sh [选项]
  curl -fsSL https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/install.sh | sh
  curl -fsSL https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/install.sh | sh -s -- [选项]

选项 (也可用对应环境变量预设):
  -y, --yes                无人值守模式，不交互提问
  --dir PATH               安装目录 (默认: ./smplayer-music-server，环境变量: SMPLAYER_INSTALL_DIR)
  --music-dir PATH         音乐目录，必须已存在且可读，支持空格和中文 (环境变量: SMPLAYER_MUSIC_DIR)
  --lan yes|no             是否允许局域网其他设备访问 (默认: yes，环境变量: SMPLAYER_LAN)
  --port PORT              监听端口 (默认: 18100，环境变量: SMPLAYER_PORT)
  --tz TIMEZONE            容器时区 (默认取系统时区，环境变量: SMPLAYER_TZ)
  -h, --help               显示此帮助信息

说明:
  - 本脚本不会自动安装 Docker，也不会修改系统防火墙规则。
  - 音乐目录始终以只读 (:ro) 方式挂载，不会修改或删除你的音频文件。
  - 若目标目录已安装，将自动进入升级模式，保留 config/config.json、.env 与 data/，仅更新镜像。
EOF
  else
    cat <<'EOF'
SMPlayer Music Server Installer / Upgrader

Usage:
  sh install.sh [options]
  curl -fsSL https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/install.sh | sh
  curl -fsSL https://raw.githubusercontent.com/ggttol/smplayer-music-server/main/install.sh | sh -s -- [options]

Options (also configurable via environment variables):
  -y, --yes                Non-interactive mode (accept defaults / preset values)
  --dir PATH               Install directory (default: ./smplayer-music-server, env: SMPLAYER_INSTALL_DIR)
  --music-dir PATH         Music directory; must exist and be readable (env: SMPLAYER_MUSIC_DIR)
  --lan yes|no             Allow access from other devices on your LAN (default: yes, env: SMPLAYER_LAN)
  --port PORT              Host port to listen on (default: 18100, env: SMPLAYER_PORT)
  --tz TIMEZONE            Container timezone (default: system timezone, env: SMPLAYER_TZ)
  -h, --help               Show this help message

Notes:
  - This script never installs Docker automatically and never modifies firewall rules.
  - Your music directory is always mounted read-only (:ro).
  - If the target directory is already installed, it upgrades the image only without touching config/config.json, .env, or data/.
EOF
  fi
}

parse_args() {
  while [ $# -gt 0 ]; do
    case "$1" in
      -y|--yes)
        AUTO_YES=1
        shift
        ;;
      --dir)
        [ $# -ge 2 ] || die "--dir 需要指定路径参数。" "--dir requires a path argument."
        OPT_DIR="$2"
        shift 2
        ;;
      --dir=*)
        OPT_DIR="${1#--dir=}"
        shift
        ;;
      --music-dir)
        [ $# -ge 2 ] || die "--music-dir 需要指定路径参数。" "--music-dir requires a path argument."
        OPT_MUSIC_DIR="$2"
        shift 2
        ;;
      --music-dir=*)
        OPT_MUSIC_DIR="${1#--music-dir=}"
        shift
        ;;
      --lan)
        [ $# -ge 2 ] || die "--lan 需要指定 yes 或 no。" "--lan requires yes or no."
        OPT_LAN="$2"
        shift 2
        ;;
      --lan=*)
        OPT_LAN="${1#--lan=}"
        shift
        ;;
      --port)
        [ $# -ge 2 ] || die "--port 需要指定端口号。" "--port requires a port number."
        OPT_PORT="$2"
        shift 2
        ;;
      --port=*)
        OPT_PORT="${1#--port=}"
        shift
        ;;
      --tz)
        [ $# -ge 2 ] || die "--tz 需要指定时区。" "--tz requires a timezone."
        OPT_TZ="$2"
        shift 2
        ;;
      --tz=*)
        OPT_TZ="${1#--tz=}"
        shift
        ;;
      -h|--help)
        usage
        exit 0
        ;;
      *)
        err "未知参数: $1（运行 --help 查看用法）" "Unknown option: $1 (run with --help for usage)"
        exit 2
        ;;
    esac
  done
}

# --- Terminal / input helpers ---
check_tty() {
  if [ "$AUTO_YES" = "1" ]; then
    return 0
  fi
  if [ -t 0 ]; then
    return 0
  fi
  if (exec </dev/tty) 2>/dev/null; then
    return 0
  fi
  die \
    "当前没有可用的交互终端（/dev/tty）。请直接连接终端运行，或使用 --yes 并通过参数/环境变量预设选项（例如 SMPLAYER_MUSIC_DIR=/path/to/music）。" \
    "No interactive terminal (/dev/tty) is available. Run in a terminal or pass --yes with preset options/env vars (e.g. SMPLAYER_MUSIC_DIR=/path/to/music)."
}

read_line() {
  # Reads one line from stdin (if tty) or /dev/tty into REPLY_LINE
  REPLY_LINE=""
  if [ -t 0 ]; then
    IFS= read -r REPLY_LINE || return 1
  else
    IFS= read -r REPLY_LINE </dev/tty || return 1
  fi
  # Strip trailing CR if any
  REPLY_LINE=$(printf '%s' "$REPLY_LINE" | tr -d '\r')
  return 0
}

prompt_text() {
  # $1: zh prompt, $2: en prompt, $3: default (may be empty)
  _pt_zh="$1"
  _pt_en="$2"
  _pt_def="$3"
  if [ -n "$_pt_def" ]; then
    printf '%s [%s]: ' "$(t "$_pt_zh" "$_pt_en")" "$_pt_def" >&2
  else
    printf '%s: ' "$(t "$_pt_zh" "$_pt_en")" >&2
  fi
  if ! read_line; then
    printf '\n' >&2
    die "输入中断，已取消安装。" "Input aborted; installation cancelled."
  fi
  if [ -z "$REPLY_LINE" ]; then
    REPLY_LINE="$_pt_def"
  fi
}

normalize_bool() {
  case "$1" in
    y|Y|yes|YES|Yes|true|TRUE|True|1)
      printf 'yes'
      return 0
      ;;
    n|N|no|NO|No|false|FALSE|False|0)
      printf 'no'
      return 0
      ;;
    *)
      return 1
      ;;
  esac
}

clean_path_input() {
  _cp="$1"
  # Trim leading/trailing spaces only if wrapped in quotes; first handle surrounding quotes
  case "$_cp" in
    \"*\")
      _cp="${_cp#\"}"
      _cp="${_cp%\"}"
      ;;
    \'*\')
      _cp="${_cp#\'}"
      _cp="${_cp%\'}"
      ;;
  esac
  # Expand leading ~
  _tilde='~'
  case "$_cp" in
    "${_tilde}")
      _cp="${HOME:-$_tilde}"
      ;;
    "${_tilde}/"*)
      _cp="${HOME:-$_tilde}/${_cp#"${_tilde}/"}"
      ;;
  esac
  printf '%s' "$_cp"
}

abs_existing_dir() {
  (cd -- "$1" 2>/dev/null && pwd -P)
}

# --- Docker & Compose checks ---
run_docker() {
  if [ "$USE_SUDO" = "1" ]; then
    sudo docker "$@"
  else
    docker "$@"
  fi
}

docker_display() {
  if [ "$USE_SUDO" = "1" ]; then
    printf 'sudo docker'
  else
    printf 'docker'
  fi
}

print_docker_install_links() {
  info "请先从 Docker 官方渠道安装 Docker（本脚本不会自动安装 Docker）：" \
       "Please install Docker from the official documentation first (this script does not install Docker automatically):"
  printf '  - Linux:   https://docs.docker.com/engine/install/\n'
  printf '  - macOS:   https://docs.docker.com/desktop/setup/install/mac-install/\n'
  printf '  - Windows: https://docs.docker.com/desktop/setup/install/windows-install/\n'
}

check_docker() {
  if ! command -v docker >/dev/null 2>&1; then
    err "未检测到 docker 命令。" "docker command not found."
    print_docker_install_links
    exit 1
  fi

  _d_rc=0
  _d_out=$(docker info 2>&1) || _d_rc=$?

  if [ "$_d_rc" -ne 0 ]; then
    _d_lower=$(printf '%s' "$_d_out" | tr '[:upper:]' '[:lower:]')
    _need_perm=0
    case "$_d_lower" in
      *"permission denied"*)
        _need_perm=1
        ;;
    esac

    if [ "$_need_perm" = "1" ] && [ "$(id -u)" -ne 0 ] && command -v sudo >/dev/null 2>&1; then
      warn "当前用户无权直接访问 Docker 守护进程，尝试使用 sudo docker（安装后也可将当前用户加入 docker 用户组）。" \
           "Current user lacks permission to access the Docker daemon; trying sudo docker (you may later add your user to the docker group)."
      _s_rc=0
      _s_out=$(sudo docker info 2>&1) || _s_rc=$?
      if [ "$_s_rc" -eq 0 ]; then
        USE_SUDO=1
      else
        err "即使使用 sudo，仍无法连接到 Docker 守护进程。" "Unable to connect to the Docker daemon even with sudo."
        printf '  %s\n' "$_s_out" >&2
        info "请确认 Docker 服务已启动（Linux: sudo systemctl start docker；macOS/Windows: 启动 Docker Desktop 或 OrbStack）。" \
             "Ensure the Docker daemon is running (Linux: sudo systemctl start docker; macOS/Windows: launch Docker Desktop or OrbStack)."
        print_docker_install_links
        exit 1
      fi
    elif [ "$_need_perm" = "1" ]; then
      err "当前用户无权访问 Docker 守护进程，且系统未提供 sudo。" \
          "Permission denied accessing the Docker daemon and sudo is not available."
      info "请使用 root 运行，或将当前用户加入 docker 用户组后重新登录。" \
           "Run as root or add your user to the docker group and log in again."
      exit 1
    else
      err "Docker 守护进程似乎未运行，无法连接到 Docker。" \
          "Cannot connect to the Docker daemon (it may not be running)."
      info "请先启动 Docker 后重新运行本脚本：" \
           "Please start Docker and re-run this script:"
      printf '  - Linux (systemd): sudo systemctl enable --now docker\n'
      printf '  - macOS / Windows: %s\n' "$(t '启动 Docker Desktop 或 OrbStack' 'Start Docker Desktop or OrbStack')"
      print_docker_install_links
      exit 1
    fi
  fi

  if ! run_docker compose version >/dev/null 2>&1; then
    if command -v docker-compose >/dev/null 2>&1; then
      err "检测到旧版 docker-compose (v1)，但未检测到 Docker Compose v2 插件（docker compose）。" \
          "Legacy docker-compose (v1) was found, but Docker Compose v2 plugin (docker compose) is missing."
      info "docker-compose v1 已停止维护，请安装 Docker Compose v2 后重试：" \
           "docker-compose v1 is deprecated. Please install Docker Compose v2 and re-run:"
    else
      err "未检测到 Docker Compose v2（docker compose）。" \
          "Docker Compose v2 (docker compose) was not found."
      info "请按官方文档安装 Docker Compose v2 插件后重试：" \
           "Please install the Docker Compose v2 plugin from the official documentation:"
    fi
    printf '  - https://docs.docker.com/compose/install/\n'
    exit 1
  fi
}

# --- System detection helpers ---
detect_timezone() {
  _tz=""
  if [ -L /etc/localtime ]; then
    _link=$(readlink /etc/localtime 2>/dev/null || true)
    case "$_link" in
      *zoneinfo/*)
        _tz="${_link#*zoneinfo/}"
        ;;
    esac
  fi
  if [ -z "$_tz" ] && [ -f /etc/timezone ]; then
    _tz=$(tr -d '[:space:]' < /etc/timezone 2>/dev/null || true)
  fi
  if [ -z "$_tz" ] && command -v timedatectl >/dev/null 2>&1; then
    _tz=$(timedatectl show -p Timezone --value 2>/dev/null || true)
  fi
  if [ -z "$_tz" ] && [ -n "${TZ:-}" ]; then
    _tz="$TZ"
  fi
  if [ -z "$_tz" ]; then
    _tz="UTC"
  fi
  printf '%s' "$_tz"
}

validate_port() {
  case "$1" in
    ""|*[!0-9]*)
      return 1
      ;;
  esac
  # Reject leading zeros like 080
  case "$1" in
    0*) return 1 ;;
  esac
  if [ "$1" -lt 1 ] || [ "$1" -gt 65535 ]; then
    return 1
  fi
  return 0
}

is_port_in_use() {
  _p="$1"
  if command -v ss >/dev/null 2>&1; then
    if ss -ltn 2>/dev/null | awk -v p=":$_p" '
      NR > 1 {
        addr = $4
        n = length(p)
        if (length(addr) >= n && substr(addr, length(addr) - n + 1) == p) {
          found = 1
          exit 0
        }
      }
      END { exit !found }
    '; then
      return 0
    fi
  fi
  if command -v lsof >/dev/null 2>&1; then
    if lsof -nP -iTCP:"$_p" -sTCP:LISTEN >/dev/null 2>&1; then
      return 0
    fi
  fi
  if command -v netstat >/dev/null 2>&1; then
    if netstat -an 2>/dev/null | awk -v p="$_p" '
      /LISTEN/ {
        if ($4 ~ ("[:.]" p "$")) {
          found = 1
          exit 0
        }
      }
      END { exit !found }
    '; then
      return 0
    fi
  fi
  if command -v python3 >/dev/null 2>&1; then
    if python3 - "$_p" <<'PY' 2>/dev/null
import socket, sys
port = int(sys.argv[1])
for family, host in ((socket.AF_INET, "127.0.0.1"), (socket.AF_INET6, "::1")):
    try:
        s = socket.socket(family, socket.SOCK_STREAM)
        s.settimeout(0.2)
        rc = s.connect_ex((host, port))
        s.close()
        if rc == 0:
            sys.exit(0)
    except OSError:
        pass
sys.exit(1)
PY
    then
      return 0
    fi
  fi
  return 1
}

detect_lan_ip() {
  _ip=""
  if command -v ip >/dev/null 2>&1; then
    _ip=$(ip -4 route get 1.1.1.1 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i=="src") {print $(i+1); exit}}' || true)
  fi
  if [ -z "$_ip" ] && command -v route >/dev/null 2>&1 && command -v ipconfig >/dev/null 2>&1; then
    _iface=$(route -n get default 2>/dev/null | awk '/interface:/ {print $2; exit}' || true)
    if [ -n "$_iface" ]; then
      _ip=$(ipconfig getifaddr "$_iface" 2>/dev/null || true)
    fi
  fi
  if [ -z "$_ip" ] && command -v hostname >/dev/null 2>&1; then
    _ip=$(hostname -I 2>/dev/null | awk '
      {
        first = ""
        for (i = 1; i <= NF; i++) {
          if ($i ~ /^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$/ && $i !~ /^127\./) {
            if (first == "") first = $i
            if ($i !~ /^172\.(1[6-9]|2[0-9]|3[0-1])\./) {
              print $i
              exit
            }
          }
        }
        if (first != "") print first
      }
    ' || true)
  fi
  if [ -z "$_ip" ] && command -v ifconfig >/dev/null 2>&1; then
    _ip=$(ifconfig 2>/dev/null | awk '
      /inet / {
        ip = $2
        sub(/^addr:/, "", ip)
        if (ip ~ /^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$/ && ip !~ /^127\./) {
          print ip
          exit
        }
      }
    ' || true)
  fi
  printf '%s' "$_ip"
}

read_env_value() {
  _rev_file="$1"
  _rev_key="$2"
  [ -f "$_rev_file" ] || return 0
  awk -v k="$_rev_key" '
    /^[[:space:]]*#/ || /^[[:space:]]*$/ { next }
    {
      line = $0
      sub(/\r$/, "", line)
      sub(/^[[:space:]]*export[[:space:]]+/, "", line)
      idx = index(line, "=")
      if (idx == 0) next
      name = substr(line, 1, idx - 1)
      gsub(/^[[:space:]]+|[[:space:]]+$/, "", name)
      if (name == k) {
        val = substr(line, idx + 1)
        gsub(/^[[:space:]]+|[[:space:]]+$/, "", val)
        if (length(val) >= 2) {
          c1 = substr(val, 1, 1)
          c2 = substr(val, length(val), 1)
          if ((c1 == "\"" && c2 == "\"") || (c1 == "'"'"'" && c2 == "'"'"'")) {
            val = substr(val, 2, length(val) - 2)
          }
        }
        found = val
      }
    }
    END { printf "%s", found }
  ' "$_rev_file"
}

quote_env_value() {
  # Safely quotes a value for Docker Compose .env files
  _qev="$1"
  case "$_qev" in
    *"'"*)
      # Contains single quote: use double quotes and escape \, ", $
      _escaped=$(printf '%s' "$_qev" | awk '{
        gsub(/\\/, "\\\\")
        gsub(/"/, "\\\"")
        gsub(/\$/, "\\$")
        printf "%s", $0
      }')
      printf '"%s"' "$_escaped"
      ;;
    *)
      printf "'%s'" "$_qev"
      ;;
  esac
}

# --- Configuration gathering ---
choose_install_dir() {
  _default_dir="${OPT_DIR:-./smplayer-music-server}"
  if [ "$AUTO_YES" = "1" ]; then
    _raw_dir=$(clean_path_input "$_default_dir")
    [ -n "$_raw_dir" ] || die "安装目录不能为空。" "Install directory cannot be empty."
    if [ -e "$_raw_dir" ] && [ ! -d "$_raw_dir" ]; then
      die "安装路径已存在且不是目录: $_raw_dir" "Install path exists and is not a directory: $_raw_dir"
    fi
    INSTALL_DIR="$_raw_dir"
    return 0
  fi

  while :; do
    prompt_text "请输入安装目录" "Install directory" "$_default_dir"
    _raw_dir=$(clean_path_input "$REPLY_LINE")
    if [ -z "$_raw_dir" ]; then
      warn "安装目录不能为空，请重新输入。" "Install directory cannot be empty."
      continue
    fi
    if [ -e "$_raw_dir" ] && [ ! -d "$_raw_dir" ]; then
      warn "路径已存在且不是目录: $_raw_dir" "Path exists and is not a directory: $_raw_dir"
      continue
    fi
    INSTALL_DIR="$_raw_dir"
    break
  done
}

detect_existing_install() {
  if [ -f "$INSTALL_DIR/docker-compose.yml" ] && { [ -f "$INSTALL_DIR/config/config.json" ] || [ -f "$INSTALL_DIR/.env" ] || [ -f "$INSTALL_DIR/data/smplayer.db" ]; }; then
    IS_UPGRADE=1
  else
    IS_UPGRADE=0
  fi
}

choose_music_dir() {
  if [ "$AUTO_YES" = "1" ]; then
    [ -n "$OPT_MUSIC_DIR" ] || die \
      "无人值守新装必须通过 --music-dir 或 SMPLAYER_MUSIC_DIR 指定已存在的音乐目录。" \
      "Unattended fresh install requires --music-dir or SMPLAYER_MUSIC_DIR pointing to an existing music folder."
    _raw_music=$(clean_path_input "$OPT_MUSIC_DIR")
    if [ ! -d "$_raw_music" ]; then
      die "音乐目录不存在: $_raw_music" "Music directory does not exist: $_raw_music"
    fi
    if [ ! -r "$_raw_music" ] || [ ! -x "$_raw_music" ]; then
      die "音乐目录不可读: $_raw_music" "Music directory is not readable: $_raw_music"
    fi
    MUSIC_DIR=$(abs_existing_dir "$_raw_music") || die "无法解析音乐目录路径: $_raw_music" "Failed to resolve music directory path: $_raw_music"
    return 0
  fi

  while :; do
    prompt_text "请输入本地音乐目录（必须已存在且可读，将只读挂载）" "Local music directory (must exist and be readable; mounted read-only)" "$OPT_MUSIC_DIR"
    _raw_music=$(clean_path_input "$REPLY_LINE")
    if [ -z "$_raw_music" ]; then
      warn "请输入已存在的音乐目录路径。" "Please enter an existing music directory path."
      continue
    fi
    if [ ! -d "$_raw_music" ]; then
      warn "目录不存在，请检查路径后重试: $_raw_music" "Directory does not exist, please check the path: $_raw_music"
      OPT_MUSIC_DIR=""
      continue
    fi
    if [ ! -r "$_raw_music" ] || [ ! -x "$_raw_music" ]; then
      warn "当前用户对该目录无读取权限: $_raw_music" "Directory is not readable by the current user: $_raw_music"
      OPT_MUSIC_DIR=""
      continue
    fi
    MUSIC_DIR=$(abs_existing_dir "$_raw_music") || {
      warn "无法进入该目录: $_raw_music" "Cannot access directory: $_raw_music"
      OPT_MUSIC_DIR=""
      continue
    }
    break
  done
}

choose_lan_access() {
  _default_lan="yes"
  if [ -n "$OPT_LAN" ]; then
    _default_lan=$(normalize_bool "$OPT_LAN") || die "无效的 --lan / SMPLAYER_LAN 值: $OPT_LAN（应为 yes 或 no）" "Invalid --lan / SMPLAYER_LAN value: $OPT_LAN (expected yes or no)"
  fi

  if [ "$AUTO_YES" = "1" ]; then
    ALLOW_LAN="$_default_lan"
  else
    _hint="Y/n"
    [ "$_default_lan" = "no" ] && _hint="y/N"
    while :; do
      prompt_text "是否允许局域网内其他设备（手机/平板/电视等）访问？" "Allow access from other devices on your LAN (phone/tablet/TV)?" "$_hint"
      if [ "$REPLY_LINE" = "$_hint" ]; then
        ALLOW_LAN="$_default_lan"
        break
      fi
      if _norm=$(normalize_bool "$REPLY_LINE"); then
        ALLOW_LAN="$_norm"
        break
      fi
      warn "请输入 y（允许）或 n（仅本机）。" "Please enter y (yes) or n (localhost only)."
    done
  fi

  if [ "$ALLOW_LAN" = "yes" ]; then
    BIND_HOST="0.0.0.0"
  else
    BIND_HOST="127.0.0.1"
  fi
}

choose_port() {
  _default_port="${OPT_PORT:-18100}"
  if [ "$AUTO_YES" = "1" ]; then
    validate_port "$_default_port" || die "端口号无效（需为 1-65535 整数）: $_default_port" "Invalid port number (must be 1-65535): $_default_port"
    if is_port_in_use "$_default_port"; then
      die "端口 $_default_port 已被占用，请通过 --port 或 SMPLAYER_PORT 指定其他端口。" \
          "Port $_default_port is already in use. Specify another port with --port or SMPLAYER_PORT."
    fi
    PORT="$_default_port"
    return 0
  fi

  while :; do
    prompt_text "请输入服务监听端口" "Service port" "$_default_port"
    if ! validate_port "$REPLY_LINE"; then
      warn "端口号无效，请输入 1 到 65535 之间的整数。" "Invalid port; please enter an integer between 1 and 65535."
      continue
    fi
    if is_port_in_use "$REPLY_LINE"; then
      warn "端口 $REPLY_LINE 已被占用，请更换其他端口（例如 18101）。" "Port $REPLY_LINE is already in use. Please choose another port (e.g. 18101)."
      _default_port=""
      continue
    fi
    PORT="$REPLY_LINE"
    break
  done
}

choose_timezone() {
  _sys_tz=$(detect_timezone)
  _default_tz="${OPT_TZ:-$_sys_tz}"
  if [ "$AUTO_YES" = "1" ]; then
    TZ_VAL="$_default_tz"
    return 0
  fi
  prompt_text "请输入容器时区（影响日志与每日 04:17 自动备份时间）" "Container timezone (used for logs and daily 04:17 backups)" "$_default_tz"
  TZ_VAL="${REPLY_LINE:-$_default_tz}"
}

detect_uid_gid() {
  _cur_uid=$(id -u)
  _cur_gid=$(id -g)
  if [ "$_cur_uid" -eq 0 ]; then
    if [ -n "${SUDO_UID:-}" ] && [ -n "${SUDO_GID:-}" ] && [ "${SUDO_UID}" != "0" ]; then
      RUN_UID="$SUDO_UID"
      RUN_GID="$SUDO_GID"
    else
      RUN_UID="1000"
      RUN_GID="1000"
    fi
  else
    RUN_UID="$_cur_uid"
    RUN_GID="$_cur_gid"
  fi
}

# --- Write and validate files ---
write_and_validate_files() {
  mkdir -p "$INSTALL_DIR/config" "$INSTALL_DIR/data"
  INSTALL_DIR=$(abs_existing_dir "$INSTALL_DIR")

  # Ensure data directory is writable and config directory is readable by container UID/GID
  if [ "$(id -u)" -eq 0 ]; then
    chmod 0755 "$INSTALL_DIR/config" 2>/dev/null || true
    chown -R "${RUN_UID}:${RUN_GID}" "$INSTALL_DIR/data"
  fi

  _pid="$$"
  TMP_CONFIG="$INSTALL_DIR/config/.config.json.tmp.${_pid}"
  TMP_ENV="$INSTALL_DIR/.env.tmp.${_pid}"
  TMP_COMPOSE="$INSTALL_DIR/.docker-compose.yml.tmp.${_pid}"

  _need_config=1
  _need_env=1
  _need_compose=1
  [ -f "$INSTALL_DIR/config/config.json" ] && _need_config=0
  [ -f "$INSTALL_DIR/.env" ] && _need_env=0
  [ -f "$INSTALL_DIR/docker-compose.yml" ] && _need_compose=0

  if [ "$_need_config" = "1" ]; then
    cat > "$TMP_CONFIG" <<'EOF'
{
  "listen": "0.0.0.0:18100",
  "data_dir": "/data",
  "library": "local",
  "music_dirs": [
    "/music"
  ],
  "scan_interval_hours": 6,
  "scan_workers": 4,
  "cache_max_gb": 50,
  "online_metadata": false,
  "secure_cookies": false,
  "trusted_proxies": [
    "127.0.0.1",
    "::1"
  ],
  "source_url": "https://github.com/ggttol/smplayer-music-server"
}
EOF
    if command -v python3 >/dev/null 2>&1; then
      python3 -m json.tool "$TMP_CONFIG" >/dev/null 2>&1 || die "生成的 config.json 校验失败。" "Generated config.json failed JSON validation."
    fi
  fi

  if [ "$_need_env" = "1" ]; then
    _quoted_music=$(quote_env_value "$MUSIC_DIR")
    {
      printf '# SMPlayer Music Server environment configuration\n'
      printf 'COMPOSE_PROJECT_NAME=smplayer\n'
      printf '# Local music directory (mounted read-only at /music)\n'
      printf 'MUSIC_DIR=%s\n' "$_quoted_music"
      printf 'SMPLAYER_BIND=%s:%s\n' "$BIND_HOST" "$PORT"
      printf 'TZ=%s\n' "$TZ_VAL"
      printf 'BACKUP_KEEP=14\n'
      printf 'SMPLAYER_UID=%s\n' "$RUN_UID"
      printf 'SMPLAYER_GID=%s\n' "$RUN_GID"
    } > "$TMP_ENV"
  fi

  if [ "$_need_compose" = "1" ]; then
    cat > "$TMP_COMPOSE" <<EOF
services:
  smplayer:
    image: ${IMAGE_REF}
    container_name: smplayer
    user: "\${SMPLAYER_UID:-1000}:\${SMPLAYER_GID:-1000}"
    init: true
    restart: unless-stopped
    ports:
      - "\${SMPLAYER_BIND:-127.0.0.1:18100}:18100"
    environment:
      TZ: \${TZ:-UTC}
      BACKUP_KEEP: \${BACKUP_KEEP:-14}
    volumes:
      - ./config:/config:ro
      - ./data:/data
      - "\${MUSIC_DIR:-./music}:/music:ro"
    logging:
      driver: json-file
      options:
        max-size: "10m"
        max-file: "3"
EOF
  fi

  # Validate compose configuration before committing any generated files
  _val_compose="$INSTALL_DIR/docker-compose.yml"
  [ "$_need_compose" = "1" ] && _val_compose="$TMP_COMPOSE"
  _val_env="$INSTALL_DIR/.env"
  [ "$_need_env" = "1" ] && _val_env="$TMP_ENV"

  if ! run_docker compose -f "$_val_compose" --env-file "$_val_env" config -q >/dev/null 2>&1; then
    die "docker compose 配置校验失败，未覆盖任何现有文件，请检查输入路径与配置。" \
        "docker compose configuration validation failed; no existing files were overwritten."
  fi

  # Commit validated files atomically
  if [ "$_need_config" = "1" ]; then
    chmod 0644 "$TMP_CONFIG"
    mv -f "$TMP_CONFIG" "$INSTALL_DIR/config/config.json"
    TMP_CONFIG=""
  else
    warn "已保留现有 config/config.json（未覆盖）。" "Kept existing config/config.json (not overwritten)."
  fi

  if [ "$_need_env" = "1" ]; then
    chmod 0600 "$TMP_ENV" 2>/dev/null || true
    mv -f "$TMP_ENV" "$INSTALL_DIR/.env"
    TMP_ENV=""
  else
    warn "已保留现有 .env（未覆盖）。" "Kept existing .env (not overwritten)."
  fi

  if [ "$_need_compose" = "1" ]; then
    chmod 0644 "$TMP_COMPOSE"
    mv -f "$TMP_COMPOSE" "$INSTALL_DIR/docker-compose.yml"
    TMP_COMPOSE=""
  fi
}

# --- Start / upgrade container & wait for health ---
start_service() {
  info "正在拉取镜像 ${IMAGE_REF} ..." "Pulling image ${IMAGE_REF} ..."
  if ! (cd "$INSTALL_DIR" && run_docker compose pull); then
    err "镜像拉取失败。若所在网络访问 ghcr.io 较慢或中断，可自行配置 Docker 代理/镜像加速，或改用源码构建/二进制包。" \
        "Failed to pull image. If ghcr.io is slow or unreachable on your network, configure a Docker proxy/mirror or build from source / use release binaries."
    info "你的配置文件与数据均已保留，解决网络问题后可直接重新运行本脚本继续。" \
         "Your configuration and data are intact; you can safely re-run this script once the network issue is resolved."
    exit 1
  fi

  info "正在启动 SMPlayer Music Server 容器..." "Starting SMPlayer Music Server container..."
  if ! (cd "$INSTALL_DIR" && run_docker compose up -d); then
    err "容器启动失败，请检查上方报错信息（常见原因：端口冲突、目录权限不足或容器名 smplayer 已被其他项目占用）。" \
        "Failed to start container. Check the error above (common causes: port conflict, folder permissions, or container name 'smplayer' already in use)."
    info "修复后可直接重新运行本脚本，不会丢失配置或数据。" \
         "Once resolved, re-run this script safely without losing configuration or data."
    exit 1
  fi
}

http_health_ok() {
  _probe_host="$1"
  _probe_port="$2"
  _url="http://${_probe_host}:${_probe_port}/api/health"
  if command -v curl >/dev/null 2>&1; then
    curl -fsS --max-time 2 "$_url" >/dev/null 2>&1
    return $?
  elif command -v wget >/dev/null 2>&1; then
    wget -q -T 2 -O /dev/null "$_url" >/dev/null 2>&1
    return $?
  fi
  return 1
}

wait_for_health() {
  _probe_host="127.0.0.1"
  if [ "$BIND_HOST" != "0.0.0.0" ] && [ "$BIND_HOST" != "::" ] && [ -n "$BIND_HOST" ]; then
    _probe_host="$BIND_HOST"
  fi
  _timeout="${SMPLAYER_HEALTH_TIMEOUT:-60}"
  _elapsed=0
  _restarting=0

  info "正在等待服务健康检查就绪..." "Waiting for health check..."
  while [ "$_elapsed" -lt "$_timeout" ]; do
    _cid=$( (cd "$INSTALL_DIR" && run_docker compose ps -q smplayer 2>/dev/null) | head -n 1 || true )
    if [ -n "$_cid" ]; then
      _state=$(run_docker inspect -f '{{.State.Status}}|{{if .State.Health}}{{.State.Health.Status}}{{end}}' "$_cid" 2>/dev/null || true)
      _cstatus="${_state%%|*}"
      _chealth="${_state#*|}"
      case "$_cstatus" in
        exited|dead)
          err "容器异常退出（状态: $_cstatus）。最近日志：" "Container exited unexpectedly (status: $_cstatus). Recent logs:"
          (cd "$INSTALL_DIR" && run_docker compose logs --tail=30 smplayer) >&2 || true
          exit 1
          ;;
        restarting)
          _restarting=$((_restarting + 1))
          if [ "$_restarting" -ge 5 ]; then
            err "容器持续重启，启动失败。最近日志：" "Container is crash-looping (restarting). Recent logs:"
            (cd "$INSTALL_DIR" && run_docker compose logs --tail=30 smplayer) >&2 || true
            exit 1
          fi
          ;;
        *)
          _restarting=0
          ;;
      esac
      if [ "$_chealth" = "healthy" ]; then
        info "服务健康检查通过！" "Health check passed!"
        return 0
      fi
    fi

    if http_health_ok "$_probe_host" "$PORT"; then
      info "服务健康检查通过！" "Health check passed!"
      return 0
    fi

    _elapsed=$((_elapsed + 1))
    sleep 1
  done

  err "等待健康检查超时（${_timeout} 秒）。最近日志：" "Timed out waiting for health check (${_timeout}s). Recent logs:"
  (cd "$INSTALL_DIR" && run_docker compose logs --tail=30 smplayer) >&2 || true
  info "排查完成后可重新运行本脚本。" "After troubleshooting, you can safely re-run this script."
  exit 1
}

# --- Read first-run setup code ---
extract_setup_code() {
  SETUP_CODE=""
  _setup_file="$INSTALL_DIR/data/setup-code.txt"

  # An administrator already exists: any code left in the logs is void.
  _mode_host="127.0.0.1"
  if [ "$BIND_HOST" != "0.0.0.0" ] && [ "$BIND_HOST" != "::" ] && [ -n "$BIND_HOST" ]; then
    _mode_host="$BIND_HOST"
  fi
  _mode=""
  if command -v curl >/dev/null 2>&1; then
    _mode=$(curl -fsS --max-time 3 "http://${_mode_host}:${PORT}/api/auth/mode" 2>/dev/null || true)
  elif command -v wget >/dev/null 2>&1; then
    _mode=$(wget -q -T 3 -O - "http://${_mode_host}:${PORT}/api/auth/mode" 2>/dev/null || true)
  fi
  case "$_mode" in
    *'"setup_needed":false'*) return 0 ;;
  esac


  _raw_file=""
  if [ -f "$_setup_file" ]; then
    if [ -r "$_setup_file" ]; then
      _raw_file=$(tr -d '\r' < "$_setup_file" 2>/dev/null | awk 'NF {print; exit}' || true)
    elif [ "$USE_SUDO" = "1" ]; then
      _raw_file=$(sudo cat "$_setup_file" 2>/dev/null | tr -d '\r' | awk 'NF {print; exit}' || true)
    fi
  fi

  if [ -n "$_raw_file" ]; then
    SETUP_CODE="$_raw_file"
    return 0
  fi

  # Fallback: inspect container logs for setup code line (BSD awk / mawk / gawk compatible)
  _logs=$( (cd "$INSTALL_DIR" && run_docker compose logs --tail=100 smplayer 2>&1) || true )
  _matched_line=""
  if [ -n "$_logs" ]; then
    _matched_line=$(printf '%s\n' "$_logs" | awk '
      {
        low = tolower($0)
        if (index(low, "setup_code") > 0 || index(low, "setup-code") > 0 || index(low, "setup code") > 0 || index($0, "设置码") > 0) {
          line = $0
        }
      }
      END { print line }
    ' 2>/dev/null || true)
  fi

  if [ -n "$_matched_line" ]; then
    # Extract setup code from matched log line (mawk / gawk / BSD awk compatible):
    # 1) explicit setup_code=... / code=... field
    # 2) uppercase alphanumeric grouped token (e.g. ABCD-EFGH-JKLM), avoiding English words like First-run
    _token=$(printf '%s\n' "$_matched_line" | awk '{
      best = ""
      for (i = 1; i <= NF; i++) {
        raw = $i
        low = tolower(raw)
        if (low ~ /^setup_code=/ || low ~ /^code=/) {
          v = raw
          sub(/^[^=]*=/, "", v)
          sub(/^[^A-Za-z0-9]+/, "", v)
          sub(/[^A-Za-z0-9]+$/, "", v)
          if (length(v) >= 6) {
            print v
            exit
          }
        }
        w = raw
        sub(/^[^=]*=/, "", w)
        sub(/^[^A-Za-z0-9]+/, "", w)
        sub(/[^A-Za-z0-9]+$/, "", w)
        if (w ~ /^[A-Z0-9][A-Z0-9][A-Z0-9]+(-[A-Z0-9][A-Z0-9][A-Z0-9]+)+$/ && length(w) >= 10) {
          best = w
        }
      }
      if (best != "") print best
    }' 2>/dev/null || true)
    if [ -n "$_token" ]; then
      SETUP_CODE="$_token"
    else
      SETUP_CODE="$_matched_line"
    fi
  fi
}

print_summary() {
  _dcmd=$(docker_display)
  _lan_ip=""
  if [ "$BIND_HOST" = "0.0.0.0" ] || [ "$BIND_HOST" = "::" ]; then
    _lan_ip=$(detect_lan_ip)
  fi

  printf '\n'
  printf '============================================================\n'
  if [ "$IS_UPGRADE" = "1" ]; then
    info "SMPlayer Music Server 升级完成！" "SMPlayer Music Server upgrade complete!"
  else
    info "SMPlayer Music Server 安装完成！" "SMPlayer Music Server installation complete!"
  fi
  printf '============================================================\n'
  printf '\n'

  info "安装目录: $INSTALL_DIR" "Install directory: $INSTALL_DIR"
  printf '\n'
  info "访问地址:" "Access URLs:"
  if [ "$BIND_HOST" = "0.0.0.0" ] || [ "$BIND_HOST" = "::" ]; then
    printf '  - %s: http://127.0.0.1:%s/\n' "$(t '本机访问' 'Local')" "$PORT"
    if [ -n "$_lan_ip" ]; then
      printf '  - %s: http://%s:%s/\n' "$(t '局域网访问' 'LAN')" "$_lan_ip" "$PORT"
    else
      printf '  - %s: http://<%s>:%s/\n' "$(t '局域网访问' 'LAN')" "$(t '本机局域网IP' 'YOUR_LAN_IP')" "$PORT"
    fi
    printf '\n'
    warn "已启用局域网 HTTP 访问（config/config.json 中 secure_cookies=false）。若要暴露到公网或使用 Subsonic 客户端，必须配合反向代理启用 HTTPS，并将 secure_cookies 设为 true 且配置 trusted_proxies。" \
         "LAN HTTP access is enabled (secure_cookies=false in config/config.json). Before exposing to the public internet or using Subsonic clients, you MUST put it behind HTTPS, set secure_cookies=true, and configure trusted_proxies."
  else
    printf '  - %s: http://%s:%s/\n' "$(t '本机访问' 'Local')" "$BIND_HOST" "$PORT"
    printf '\n'
    info "提示: 当前仅监听本机地址；如需局域网其他设备访问，可在 .env 中修改 SMPLAYER_BIND=0.0.0.0:${PORT} 并执行 ${_dcmd} compose up -d。配置 HTTPS 反代时请在 config/config.json 中开启 secure_cookies 并设置 trusted_proxies。" \
         "Note: Currently bound to localhost only. To allow LAN access, set SMPLAYER_BIND=0.0.0.0:${PORT} in .env and run '${_dcmd} compose up -d'. Behind an HTTPS reverse proxy, set secure_cookies=true and configure trusted_proxies in config/config.json."
  fi

  printf '\n'
  extract_setup_code
  if [ -n "$SETUP_CODE" ]; then
    info "首次设置管理员（设置码）:" "First-Run Admin Setup Code:"
    printf '  >>> %s <<<\n' "$SETUP_CODE"
    info "请打开上方网页地址，输入此设置码并创建首个管理员账号（完成后设置码会自动失效）。" \
         "Open the web URL above, enter this setup code, and create your first administrator account (the code expires automatically once used)."
  elif [ "$IS_UPGRADE" = "1" ]; then
    info "账号与数据状态: 升级过程保留了所有既有账号、收藏、歌单和配置，直接登录网页即可。" \
         "Accounts & data: Existing accounts, favorites, playlists, and configuration were preserved. Sign in directly."
    info "若你尚未创建管理员（或使用的是不支持网页设置码的旧镜像），可运行：" \
         "If you have not created an admin yet (or are on an older image without web setup codes), run:"
    printf '  cd "%s" && %s compose exec smplayer smplayer useradd -config /config/config.json -admin admin\n' "$INSTALL_DIR" "$_dcmd"
  else
    info "未在 data/setup-code.txt 或启动日志中检测到网页设置码（可能是已存在管理员或使用了旧版镜像）。" \
         "No web setup code was found in data/setup-code.txt or logs (an admin may already exist, or this image predates web first-run setup)."
    info "如需通过命令行创建首个管理员，请运行：" \
         "To create the first administrator via CLI, run:"
    printf '  cd "%s" && %s compose exec smplayer smplayer useradd -config /config/config.json -admin admin\n' "$INSTALL_DIR" "$_dcmd"
  fi

  printf '\n'
  info "常用管理命令:" "Common Commands:"
  printf '  - %s: cd "%s" && %s compose logs -f smplayer\n' "$(t '查看日志' 'Logs')" "$INSTALL_DIR" "$_dcmd"
  printf '  - %s: cd "%s" && %s compose pull && %s compose up -d\n' "$(t '升级更新' 'Upgrade')" "$INSTALL_DIR" "$_dcmd" "$_dcmd"
  printf '  - %s: cd "%s" && %s compose down\n' "$(t '停止服务' 'Stop')" "$INSTALL_DIR" "$_dcmd"
  printf '  - %s: cd "%s" && %s compose exec smplayer smplayer backup -config /config/config.json -keep 14\n' "$(t '手动备份' 'Backup')" "$INSTALL_DIR" "$_dcmd"
  printf '\n'
  info "文档与技术支持（仅 GitHub Issues，不提供音乐资源）: ${REPO_URL}" \
       "Docs & technical support (GitHub Issues only; no music content provided): ${REPO_URL}"
}

main() {
  parse_args "$@"

  printf '\n'
  info "=== SMPlayer Music Server 安装 / 升级程序 ===" \
       "=== SMPlayer Music Server Installer / Upgrader ==="
  info "声明: 本项目不提供任何音乐资源，只提供技术支持。本脚本不自动安装 Docker，不修改防火墙，音乐目录始终只读挂载。" \
       "Notice: This project does not provide any music content; it only provides technical support. This script never installs Docker or modifies firewall rules, and mounts your music folder read-only."
  printf '\n'

  check_docker
  check_tty
  choose_install_dir
  detect_existing_install

  if [ "$IS_UPGRADE" = "1" ]; then
    INSTALL_DIR=$(abs_existing_dir "$INSTALL_DIR")
    info "检测到已安装的实例: $INSTALL_DIR" "Detected existing installation: $INSTALL_DIR"
    info "将进入升级模式：保留 config/config.json、.env 与 data/ 数据，仅拉取最新镜像并重启。" \
         "Switching to upgrade mode: config/config.json, .env, and data/ will NOT be overwritten; only the container image will be updated."
    if [ "$AUTO_YES" != "1" ]; then
      prompt_text "是否继续升级？" "Proceed with upgrade?" "Y/n"
      if [ "$REPLY_LINE" != "Y/n" ]; then
        _confirm=$(normalize_bool "$REPLY_LINE" 2>/dev/null || printf 'no')
        if [ "$_confirm" != "yes" ]; then
          info "已取消升级。" "Upgrade cancelled."
          exit 0
        fi
      fi
    fi

    _existing_bind=$(read_env_value "$INSTALL_DIR/.env" "SMPLAYER_BIND")
    if [ -n "$_existing_bind" ]; then
      BIND_HOST="${_existing_bind%:*}"
      PORT="${_existing_bind##*:}"
    else
      BIND_HOST="127.0.0.1"
      PORT="18100"
    fi
    validate_port "$PORT" || PORT="18100"

    start_service
    wait_for_health
    print_summary
    return 0
  fi

  # Fresh install flow
  choose_music_dir
  choose_lan_access
  choose_port
  choose_timezone
  detect_uid_gid

  printf '\n'
  info "即将按以下配置安装:" "Installation summary:"
  printf '  - %s: %s\n' "$(t '安装目录' 'Install dir')" "$INSTALL_DIR"
  printf '  - %s: %s (%s)\n' "$(t '音乐目录' 'Music dir')" "$MUSIC_DIR" "$(t '只读 :ro' 'read-only :ro')"
  printf '  - %s: %s:%s\n' "$(t '监听绑定' 'Listen bind')" "$BIND_HOST" "$PORT"
  printf '  - %s: %s\n' "$(t '容器时区' 'Timezone')" "$TZ_VAL"
  printf '  - %s: %s:%s\n' "$(t '运行 UID:GID' 'Run UID:GID')" "$RUN_UID" "$RUN_GID"
  printf '\n'

  if [ "$AUTO_YES" != "1" ]; then
    prompt_text "确认开始安装？" "Proceed with installation?" "Y/n"
    if [ "$REPLY_LINE" != "Y/n" ]; then
      _confirm=$(normalize_bool "$REPLY_LINE" 2>/dev/null || printf 'no')
      if [ "$_confirm" != "yes" ]; then
        info "已取消安装。" "Installation cancelled."
        exit 0
      fi
    fi
  fi

  write_and_validate_files
  start_service
  wait_for_health
  print_summary
}

main "$@"
