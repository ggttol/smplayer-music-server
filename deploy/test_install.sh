#!/bin/sh
# Automated test suite for install.sh using stubbed docker/sudo commands in PATH.
# Uses temporary directories under /tmp/smv101-test-* (or TMPDIR) and cleans up on exit.

set -eu

SCRIPT_DIR=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd -P)
REPO_ROOT=$(CDPATH='' cd -- "$SCRIPT_DIR/.." && pwd -P)
INSTALL_SH="$REPO_ROOT/install.sh"

TMP_ROOT=$(mktemp -d "/tmp/smv101-install-test.XXXXXX")
OCCUPIED_PID=""
PASS_COUNT=0
FAIL_COUNT=0

cleanup() {
  if [ -n "$OCCUPIED_PID" ]; then
    kill "$OCCUPIED_PID" 2>/dev/null || true
    wait "$OCCUPIED_PID" 2>/dev/null || true
  fi
  rm -rf -- "$TMP_ROOT"
}
trap cleanup EXIT HUP INT TERM

pass() {
  PASS_COUNT=$((PASS_COUNT + 1))
  printf 'PASS: %s\n' "$1"
}

fail() {
  FAIL_COUNT=$((FAIL_COUNT + 1))
  printf 'FAIL: %s\n' "$1" >&2
}

assert_contains() {
  _hay="$1"
  _needle="$2"
  _label="$3"
  case "$_hay" in
    *"$_needle"*)
      return 0
      ;;
    *)
      fail "$_label (expected to contain: $_needle)"
      printf '  actual output:\n%s\n' "$_hay" >&2
      return 1
      ;;
  esac
}

assert_file_exists() {
  if [ ! -f "$1" ]; then
    fail "$2 (missing file: $1)"
    return 1
  fi
  return 0
}

# Pick an unused local TCP port via python3
pick_free_port() {
  python3 - <<'PY'
import socket
s = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
s.bind(("127.0.0.1", 0))
port = s.getsockname()[1]
s.close()
print(port)
PY
}

# Build a stub docker binary in $1/docker
make_stub_docker() {
  _bin="$1"
  mkdir -p "$_bin"
  cat > "$_bin/docker" <<'EOF'
#!/bin/sh
set -eu

LOG_FILE="${MOCK_DOCKER_LOG:-/dev/null}"
printf '%s\n' "docker $*" >> "$LOG_FILE"

if [ "${MOCK_REQUIRE_SUDO:-0}" = "1" ] && [ "${MOCK_VIA_SUDO:-0}" != "1" ]; then
  if [ "${1:-}" = "info" ]; then
    echo "permission denied while trying to connect to the Docker daemon socket at unix:///var/run/docker.sock" >&2
    exit 1
  fi
fi

if [ "${MOCK_DAEMON_DOWN:-0}" = "1" ] && [ "${1:-}" = "info" ]; then
  echo "Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?" >&2
  exit 1
fi

case "${1:-}" in
  info)
    echo "Server Version: 27.0.0"
    exit 0
    ;;
  inspect)
    printf '%s\n' "${MOCK_INSPECT_STATE:-running|healthy}"
    exit 0
    ;;
  compose)
    shift
    # Parse compose global flags like -f <file> --env-file <file>
    while [ $# -gt 0 ]; do
      case "$1" in
        -f|--file|--env-file)
          shift 2
          ;;
        *)
          break
          ;;
      esac
    done
    sub="${1:-}"
    case "$sub" in
      version)
        if [ "${MOCK_NO_COMPOSE_V2:-0}" = "1" ]; then
          echo "docker: 'compose' is not a docker command." >&2
          exit 1
        fi
        echo "Docker Compose version v2.29.0"
        exit 0
        ;;
      config)
        if [ "${MOCK_BAD_CONFIG:-0}" = "1" ]; then
          echo "invalid compose config" >&2
          exit 1
        fi
        exit 0
        ;;
      pull)
        if [ "${MOCK_PULL_FAIL:-0}" = "1" ]; then
          echo "Error response from daemon: pull access denied or timeout" >&2
          exit 1
        fi
        echo "Pulled ghcr.io/ggttol/smplayer-music-server:latest"
        exit 0
        ;;
      up)
        # Simulate container writing data/setup-code.txt if requested
        if [ -n "${MOCK_WRITE_SETUP_CODE:-}" ] && [ -d "./data" ]; then
          printf '%s\n' "$MOCK_WRITE_SETUP_CODE" > "./data/setup-code.txt"
          chmod 0600 "./data/setup-code.txt"
        fi
        echo "Container smplayer Started"
        exit 0
        ;;
      ps)
        echo "mockcontainerid123"
        exit 0
        ;;
      logs)
        if [ -n "${MOCK_LOGS_TEXT:-}" ]; then
          printf '%s\n' "$MOCK_LOGS_TEXT"
        else
          echo "smplayer: listening on 0.0.0.0:18100"
        fi
        exit 0
        ;;
      *)
        exit 0
        ;;
    esac
    ;;
  *)
    exit 0
    ;;
esac
EOF
  chmod +x "$_bin/docker"
}

make_stub_sudo() {
  _bin="$1"
  mkdir -p "$_bin"
  cat > "$_bin/sudo" <<'EOF'
#!/bin/sh
set -eu
LOG_FILE="${MOCK_DOCKER_LOG:-/dev/null}"
printf '%s\n' "sudo $*" >> "$LOG_FILE"
MOCK_VIA_SUDO=1 exec "$@"
EOF
  chmod +x "$_bin/sudo"
}

# Build a PATH without real docker for the "no docker" test
make_nodocker_path() {
  _bin="$1"
  mkdir -p "$_bin"
  for _tool in sh dash awk sed grep tr cat cp mv rm mkdir chmod chown id pwd dirname basename head tail cut printf env readlink mktemp sleep python3 curl wget ss lsof netstat ip route hostname ifconfig sudo; do
    _found=$(command -v "$_tool" 2>/dev/null || true)
    if [ -n "$_found" ] && [ -x "$_found" ]; then
      ln -sf "$_found" "$_bin/$_tool"
    fi
  done
}

# =====================================================================
# 0. Static syntax checks
# =====================================================================
sh -n "$INSTALL_SH"
if command -v dash >/dev/null 2>&1; then
  dash -n "$INSTALL_SH"
fi
if command -v shellcheck >/dev/null 2>&1; then
  shellcheck -s sh "$INSTALL_SH"
fi
pass "syntax & shellcheck validation"

# =====================================================================
# 1. Fresh install (--yes, LAN enabled, setup-code.txt read)
# =====================================================================
T1="$TMP_ROOT/t1"
mkdir -p "$T1/music"
make_stub_docker "$T1/bin"
FREE_PORT=$(pick_free_port)
OUT=$(
  PATH="$T1/bin:$PATH" \
  LANG="zh_CN.UTF-8" \
  MOCK_DOCKER_LOG="$T1/docker.log" \
  MOCK_WRITE_SETUP_CODE="ABCD-EFGH-JKLM" \
  SMPLAYER_HEALTH_TIMEOUT=5 \
  sh "$INSTALL_SH" --yes --dir "$T1/app" --music-dir "$T1/music" --lan yes --port "$FREE_PORT" --tz "Asia/Shanghai" 2>&1
)
assert_file_exists "$T1/app/config/config.json" "t1 config.json"
assert_file_exists "$T1/app/.env" "t1 .env"
assert_file_exists "$T1/app/docker-compose.yml" "t1 docker-compose.yml"
assert_contains "$(cat "$T1/app/.env")" "SMPLAYER_BIND=0.0.0.0:$FREE_PORT" "t1 LAN bind"
assert_contains "$(cat "$T1/app/.env")" "TZ=Asia/Shanghai" "t1 timezone"
assert_contains "$(cat "$T1/app/config/config.json")" '"secure_cookies": false' "t1 secure_cookies false"
assert_contains "$OUT" "ABCD-EFGH-JKLM" "t1 prints setup code from file"
assert_contains "$OUT" "http://127.0.0.1:$FREE_PORT/" "t1 prints local URL"
assert_contains "$OUT" "HTTPS" "t1 warns about HTTPS for public access"
assert_contains "$OUT" "compose logs" "t1 prints common commands"
python3 -m json.tool "$T1/app/config/config.json" >/dev/null
pass "fresh install (--yes, LAN, setup-code.txt)"

# =====================================================================
# 1b. Fresh install (--lan no, setup code from logs, English LANG)
# =====================================================================
T1B="$TMP_ROOT/t1b"
mkdir -p "$T1B/music"
make_stub_docker "$T1B/bin"
FREE_PORT=$(pick_free_port)
OUT=$(
  PATH="$T1B/bin:$PATH" \
  LANG="en_US.UTF-8" \
  LC_ALL="en_US.UTF-8" \
  MOCK_DOCKER_LOG="$T1B/docker.log" \
  MOCK_LOGS_TEXT='time=2026-12-01 level=INFO msg="First-run setup code / 首次设置码: 打开网页 -> 输入设置码" setup_code=QWER-TYUI-OPAS' \
  SMPLAYER_HEALTH_TIMEOUT=5 \
  sh "$INSTALL_SH" --yes --dir "$T1B/app" --music-dir "$T1B/music" --lan no --port "$FREE_PORT" --tz "UTC" 2>&1
)
assert_contains "$(cat "$T1B/app/.env")" "SMPLAYER_BIND=127.0.0.1:$FREE_PORT" "t1b localhost bind"
assert_contains "$OUT" "QWER-TYUI-OPAS" "t1b extracts setup code from logs"
assert_contains "$OUT" "First-Run Admin Setup Code" "t1b English output"
pass "fresh install (--lan no, setup code from logs, English)"

# =====================================================================
# 1c. Fresh install fallback to useradd hint (older image without setup code)
# =====================================================================
T1C="$TMP_ROOT/t1c"
mkdir -p "$T1C/music"
make_stub_docker "$T1C/bin"
FREE_PORT=$(pick_free_port)
OUT=$(
  PATH="$T1C/bin:$PATH" \
  LANG="zh_CN.UTF-8" \
  MOCK_DOCKER_LOG="$T1C/docker.log" \
  MOCK_LOGS_TEXT='smplayer: listening on 0.0.0.0:18100' \
  SMPLAYER_HEALTH_TIMEOUT=5 \
  sh "$INSTALL_SH" --yes --dir "$T1C/app" --music-dir "$T1C/music" --port "$FREE_PORT" 2>&1
)
assert_contains "$OUT" "smplayer useradd -config /config/config.json -admin admin" "t1c useradd fallback"
pass "fallback to useradd hint when setup code absent"

# =====================================================================
# 2. Upgrade does NOT overwrite config.json, .env, docker-compose.yml, or data
# =====================================================================
printf '%s\n' '{"custom_marker":"keep_me","listen":"0.0.0.0:18100","data_dir":"/data","library":"local","music_dirs":["/music"]}' > "$T1/app/config/config.json"
printf '%s\n' '# custom env marker' >> "$T1/app/.env"
printf '%s\n' '# custom compose marker' >> "$T1/app/docker-compose.yml"
printf '%s\n' 'fake-sqlite-user-data' > "$T1/app/data/smplayer.db"
rm -f "$T1/app/data/setup-code.txt"

BEFORE_CFG=$(cat "$T1/app/config/config.json")
BEFORE_ENV=$(cat "$T1/app/.env")
BEFORE_CMP=$(cat "$T1/app/docker-compose.yml")
BEFORE_DB=$(cat "$T1/app/data/smplayer.db")
: > "$T1/docker.log"

OUT=$(
  PATH="$T1/bin:$PATH" \
  LANG="zh_CN.UTF-8" \
  MOCK_DOCKER_LOG="$T1/docker.log" \
  SMPLAYER_HEALTH_TIMEOUT=5 \
  sh "$INSTALL_SH" --yes --dir "$T1/app" 2>&1
)
[ "$(cat "$T1/app/config/config.json")" = "$BEFORE_CFG" ] || fail "t2 config.json was modified!"
[ "$(cat "$T1/app/.env")" = "$BEFORE_ENV" ] || fail "t2 .env was modified!"
[ "$(cat "$T1/app/docker-compose.yml")" = "$BEFORE_CMP" ] || fail "t2 docker-compose.yml was modified!"
[ "$(cat "$T1/app/data/smplayer.db")" = "$BEFORE_DB" ] || fail "t2 data/smplayer.db was modified!"
assert_contains "$(cat "$T1/docker.log")" "docker compose pull" "t2 pulls image"
assert_contains "$(cat "$T1/docker.log")" "docker compose up -d" "t2 restarts container"
assert_contains "$OUT" "升级完成" "t2 upgrade message"
pass "upgrade preserves config.json, .env, compose, and data"

# =====================================================================
# 3. Music directory does not exist
# =====================================================================
T3="$TMP_ROOT/t3"
make_stub_docker "$T3/bin"
FREE_PORT=$(pick_free_port)
RC=0
OUT=$(
  PATH="$T3/bin:$PATH" \
  LANG="zh_CN.UTF-8" \
  sh "$INSTALL_SH" --yes --dir "$T3/app" --music-dir "$T3/does-not-exist" --port "$FREE_PORT" 2>&1
) || RC=$?
[ "$RC" -ne 0 ] || fail "t3 expected non-zero exit when music dir missing"
assert_contains "$OUT" "音乐目录不存在" "t3 error message"
[ ! -f "$T3/app/docker-compose.yml" ] || fail "t3 should not write compose file on failure"
pass "rejects non-existent music directory"

# =====================================================================
# 4. Port already occupied
# =====================================================================
T4="$TMP_ROOT/t4"
mkdir -p "$T4/music"
make_stub_docker "$T4/bin"
OCCUPIED_PORT=$(pick_free_port)
python3 - "$OCCUPIED_PORT" <<'PY' &
import socket, sys, time
s = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
s.bind(("127.0.0.1", int(sys.argv[1])))
s.listen(1)
time.sleep(30)
PY
OCCUPIED_PID=$!
# Give the listener a brief moment to bind
python3 - "$OCCUPIED_PORT" <<'PY'
import socket, sys, time
port = int(sys.argv[1])
for _ in range(50):
    s = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
    if s.connect_ex(("127.0.0.1", port)) == 0:
        s.close()
        break
    s.close()
    time.sleep(0.05)
PY

RC=0
OUT=$(
  PATH="$T4/bin:$PATH" \
  LANG="zh_CN.UTF-8" \
  sh "$INSTALL_SH" --yes --dir "$T4/app" --music-dir "$T4/music" --port "$OCCUPIED_PORT" 2>&1
) || RC=$?
[ "$RC" -ne 0 ] || fail "t4 expected non-zero exit when port is occupied"
assert_contains "$OUT" "已被占用" "t4 port occupied error"
pass "detects occupied port and exits cleanly"

# =====================================================================
# 5. No docker / daemon down / docker-compose v1
# =====================================================================
T5="$TMP_ROOT/t5"
make_nodocker_path "$T5/nodocker"
RC=0
OUT=$(
  PATH="$T5/nodocker" \
  LANG="zh_CN.UTF-8" \
  sh "$INSTALL_SH" --yes 2>&1
) || RC=$?
[ "$RC" -ne 0 ] || fail "t5a expected non-zero exit without docker"
assert_contains "$OUT" "https://docs.docker.com/engine/install/" "t5a official install link"
pass "no docker -> official install links and exit"

make_stub_docker "$T5/bin"
RC=0
OUT=$(
  PATH="$T5/bin:$PATH" \
  LANG="zh_CN.UTF-8" \
  MOCK_DAEMON_DOWN=1 \
  sh "$INSTALL_SH" --yes 2>&1
) || RC=$?
[ "$RC" -ne 0 ] || fail "t5b expected non-zero exit when daemon down"
assert_contains "$OUT" "守护进程" "t5b daemon down hint"
pass "docker daemon not running -> clear hint and exit"

# docker-compose v1 present, compose v2 missing
printf '#!/bin/sh\necho "docker-compose version 1.29.2"\n' > "$T5/bin/docker-compose"
chmod +x "$T5/bin/docker-compose"
RC=0
OUT=$(
  PATH="$T5/bin:$PATH" \
  LANG="zh_CN.UTF-8" \
  MOCK_NO_COMPOSE_V2=1 \
  sh "$INSTALL_SH" --yes 2>&1
) || RC=$?
[ "$RC" -ne 0 ] || fail "t5c expected non-zero exit on compose v1 only"
assert_contains "$OUT" "docker-compose (v1)" "t5c v1 warning"
assert_contains "$OUT" "https://docs.docker.com/compose/install/" "t5c compose v2 install link"
pass "docker-compose v1 -> explicit v2 upgrade hint and exit"

# =====================================================================
# 6. Docker requires sudo
# =====================================================================
T6="$TMP_ROOT/t6"
mkdir -p "$T6/music"
make_stub_docker "$T6/bin"
make_stub_sudo "$T6/bin"
FREE_PORT=$(pick_free_port)
OUT=$(
  PATH="$T6/bin:$PATH" \
  LANG="zh_CN.UTF-8" \
  MOCK_REQUIRE_SUDO=1 \
  MOCK_DOCKER_LOG="$T6/docker.log" \
  MOCK_WRITE_SETUP_CODE="SUDO-TEST-CODE" \
  SMPLAYER_HEALTH_TIMEOUT=5 \
  sh "$INSTALL_SH" --yes --dir "$T6/app" --music-dir "$T6/music" --port "$FREE_PORT" 2>&1
)
assert_contains "$(cat "$T6/docker.log")" "sudo docker info" "t6 invokes sudo docker info"
assert_contains "$(cat "$T6/docker.log")" "sudo docker compose pull" "t6 invokes sudo docker compose pull"
assert_contains "$OUT" "sudo docker compose logs -f smplayer" "t6 prints sudo commands in summary"
assert_contains "$OUT" "SUDO-TEST-CODE" "t6 prints setup code"
pass "sudo docker fallback works end-to-end"

# =====================================================================
# 7. Chinese paths with spaces (both install dir and music dir)
# =====================================================================
T7="$TMP_ROOT/t7"
CHINESE_MUSIC="$T7/我的 音乐 目录/样例歌手甲"
CHINESE_INSTALL="$T7/安装 目录 测试"
mkdir -p "$CHINESE_MUSIC"
make_stub_docker "$T7/bin"
FREE_PORT=$(pick_free_port)
OUT=$(
  PATH="$T7/bin:$PATH" \
  LANG="zh_CN.UTF-8" \
  MOCK_DOCKER_LOG="$T7/docker.log" \
  MOCK_WRITE_SETUP_CODE="CNSP-ACE1-TEST" \
  SMPLAYER_HEALTH_TIMEOUT=5 \
  sh "$INSTALL_SH" --yes --dir "$CHINESE_INSTALL" --music-dir "$CHINESE_MUSIC" --port "$FREE_PORT" 2>&1
)
assert_file_exists "$CHINESE_INSTALL/config/config.json" "t7 config.json"
assert_file_exists "$CHINESE_INSTALL/.env" "t7 .env"
assert_file_exists "$CHINESE_INSTALL/docker-compose.yml" "t7 docker-compose.yml"
EXPECTED_ABS_MUSIC=$(CDPATH='' cd -- "$CHINESE_MUSIC" && pwd -P)
assert_contains "$(cat "$CHINESE_INSTALL/.env")" "MUSIC_DIR='$EXPECTED_ABS_MUSIC'" "t7 .env exact Chinese path with spaces"
assert_contains "$OUT" "CNSP-ACE1-TEST" "t7 prints setup code"
if command -v docker >/dev/null 2>&1 && docker compose version >/dev/null 2>&1; then
  REAL_CFG=$(docker compose -f "$CHINESE_INSTALL/docker-compose.yml" --env-file "$CHINESE_INSTALL/.env" config 2>&1)
  assert_contains "$REAL_CFG" "$EXPECTED_ABS_MUSIC" "t7 real docker compose config resolves Chinese path with spaces"
fi
pass "Chinese paths with spaces (music dir & install dir)"

# =====================================================================
# 8a. Piped execution with --yes (simulating curl -fsSL ... | sh -s -- --yes)
# =====================================================================
T8="$TMP_ROOT/t8"
mkdir -p "$T8/music"
make_stub_docker "$T8/bin"
FREE_PORT=$(pick_free_port)
OUT=$(
  PATH="$T8/bin:$PATH" \
  LANG="zh_CN.UTF-8" \
  MOCK_DOCKER_LOG="$T8/docker.log" \
  MOCK_WRITE_SETUP_CODE="PIPE-YES1-CODE" \
  SMPLAYER_INSTALL_DIR="$T8/app" \
  SMPLAYER_MUSIC_DIR="$T8/music" \
  SMPLAYER_PORT="$FREE_PORT" \
  SMPLAYER_HEALTH_TIMEOUT=5 \
  sh -s -- --yes < "$INSTALL_SH" 2>&1
)
assert_file_exists "$T8/app/docker-compose.yml" "t8a piped compose file"
assert_contains "$OUT" "PIPE-YES1-CODE" "t8a piped setup code"
pass "piped execution with --yes and env vars"

# =====================================================================
# 8b. Piped interactive execution via real PTY (/dev/tty reading + retries)
# =====================================================================
T8B="$TMP_ROOT/t8b"
PTY_MUSIC="$T8B/中文 音乐"
mkdir -p "$PTY_MUSIC"
make_stub_docker "$T8B/bin"
FREE_PORT=$(pick_free_port)

PTY_OUT=$(python3 - "$INSTALL_SH" "$T8B/bin" "$T8B/app" "$PTY_MUSIC" "$OCCUPIED_PORT" "$FREE_PORT" "$T8B/docker.log" <<'PY'
import os, pty, select, subprocess, sys, time

install_sh, mock_bin, app_dir, music_dir, busy_port, free_port, log_file = sys.argv[1:8]
master_fd, slave_fd = pty.openpty()

env = os.environ.copy()
env["PATH"] = mock_bin + ":" + env.get("PATH", "")
env["LANG"] = "zh_CN.UTF-8"
env["MOCK_DOCKER_LOG"] = log_file
env["MOCK_WRITE_SETUP_CODE"] = "PTY1-TTY2-CODE"
env["SMPLAYER_HEALTH_TIMEOUT"] = "5"

# Run `cat install.sh | sh` in a new session attached to slave_fd as controlling tty (/dev/tty)
cmd = f'cat "{install_sh}" | sh'
import fcntl, termios
def own_terminal():
    # Linux: /dev/tty only opens once the session owns a controlling terminal
    os.setsid()
    fcntl.ioctl(0, termios.TIOCSCTTY, 0)

proc = subprocess.Popen(
    ["sh", "-c", cmd],
    stdin=slave_fd,
    stdout=slave_fd,
    stderr=slave_fd,
    env=env,
    preexec_fn=own_terminal,
    close_fds=True,
)
os.close(slave_fd)

# Sequence of prompt triggers and responses (tests missing dir retry + busy port retry!)
steps = [
    ("请输入安装目录", app_dir + "\n"),
    ("请输入本地音乐目录", "/no/such/music/dir\n"),
    ("请输入本地音乐目录", music_dir + "\n"),
    ("是否允许局域网", "\n"),
    ("请输入服务监听端口", busy_port + "\n"),
    ("请输入服务监听端口", free_port + "\n"),
    ("请输入容器时区", "Asia/Shanghai\n"),
    ("确认开始安装", "y\n"),
]

buf = ""
step_idx = 0
deadline = time.time() + 20
search_from = 0

while time.time() < deadline:
    r, _, _ = select.select([master_fd], [], [], 0.2)
    if r:
        try:
            chunk = os.read(master_fd, 4096).decode("utf-8", errors="replace")
        except OSError:
            break
        if not chunk:
            break
        buf += chunk
        while step_idx < len(steps):
            needle, reply = steps[step_idx]
            pos = buf.find(needle, search_from)
            if pos != -1:
                search_from = pos + len(needle)
                os.write(master_fd, reply.encode("utf-8"))
                step_idx += 1
            else:
                break
    if proc.poll() is not None:
        # Drain remaining output
        while True:
            r, _, _ = select.select([master_fd], [], [], 0.1)
            if not r:
                break
            try:
                chunk = os.read(master_fd, 4096).decode("utf-8", errors="replace")
            except OSError:
                break
            if not chunk:
                break
            buf += chunk
        break

os.close(master_fd)
rc = proc.wait(timeout=5)
sys.stdout.write(buf)
if rc != 0:
    sys.exit(rc)
if step_idx != len(steps):
    sys.stderr.write(f"Only matched {step_idx}/{len(steps)} interactive prompts\n")
    sys.exit(1)
PY
)
assert_file_exists "$T8B/app/docker-compose.yml" "t8b pty compose file"
assert_contains "$PTY_OUT" "目录不存在" "t8b interactive retry on missing music dir"
assert_contains "$PTY_OUT" "已被占用" "t8b interactive retry on busy port"
assert_contains "$PTY_OUT" "PTY1-TTY2-CODE" "t8b pty setup code"
pass "piped interactive execution reads /dev/tty with retries"

# =====================================================================
# 9. Mid-way failure (pull fails) & safe re-run recovery
# =====================================================================
T9="$TMP_ROOT/t9"
mkdir -p "$T9/music"
make_stub_docker "$T9/bin"
FREE_PORT=$(pick_free_port)
RC=0
OUT=$(
  PATH="$T9/bin:$PATH" \
  LANG="zh_CN.UTF-8" \
  MOCK_PULL_FAIL=1 \
  SMPLAYER_HEALTH_TIMEOUT=5 \
  sh "$INSTALL_SH" --yes --dir "$T9/app" --music-dir "$T9/music" --port "$FREE_PORT" 2>&1
) || RC=$?
[ "$RC" -ne 0 ] || fail "t9 expected non-zero exit when pull fails"
assert_contains "$OUT" "重新运行本脚本" "t9 failure retry guidance"
# Re-run now that pull succeeds -> enters upgrade/resume cleanly without overwriting config
OUT2=$(
  PATH="$T9/bin:$PATH" \
  LANG="zh_CN.UTF-8" \
  MOCK_WRITE_SETUP_CODE="RECU-VERY-CODE" \
  SMPLAYER_HEALTH_TIMEOUT=5 \
  sh "$INSTALL_SH" --yes --dir "$T9/app" 2>&1
)
assert_contains "$OUT2" "RECU-VERY-CODE" "t9 recovery succeeds"
pass "mid-way pull failure gives clear hint and re-run recovers cleanly"

# =====================================================================
# Summary
# =====================================================================
printf '\nAll install.sh tests completed: %d passed, %d failed.\n' "$PASS_COUNT" "$FAIL_COUNT"
[ "$FAIL_COUNT" -eq 0 ]
