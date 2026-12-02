package remote

const ensureAdapterScript = `#!/bin/sh
set -eu
DATA="$HOME/.local/share/codex-remote"
STATE="$HOME/.local/state/codex-remote"
PID="$STATE/adapter.pid"
LOCK="$STATE/adapter.lock"
mkdir -p "$STATE"
pid=''
if [ -f "$PID" ]; then
  pid=$(cat "$PID" 2>/dev/null || true)
  case "$pid" in *[!0-9]*|'') pid='' ;; esac
fi
is_adapter() {
  [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null &&
    ps -p "$pid" -o args= 2>/dev/null | grep -F -- "$DATA/adapter.py" >/dev/null 2>&1
}
if [ "${CODEX_REMOTE_RESTART:-0}" = 1 ] && is_adapter; then
  kill "$pid" 2>/dev/null || true
  i=0
  while kill -0 "$pid" 2>/dev/null && [ "$i" -lt 20 ]; do i=$((i + 1)); sleep 0.1; done
  pid=''
  rm -f "$PID"
fi
is_adapter && exit 0
tries=0
until mkdir "$LOCK" 2>/dev/null; do
  tries=$((tries + 1))
  [ "$tries" -lt 40 ] || { echo "adapter lock timed out" >&2; exit 1; }
  sleep 0.1
done
trap 'rmdir "$LOCK" 2>/dev/null || true' EXIT
if [ -f "$PID" ]; then
  pid=$(cat "$PID" 2>/dev/null || true)
  case "$pid" in *[!0-9]*|'') pid='' ;; esac
fi
is_adapter && exit 0
command -v python3 >/dev/null 2>&1 || { echo "python3 is required for the proxy adapter" >&2; exit 1; }
nohup python3 "$DATA/adapter.py" --listen 127.0.0.1:{{HTTP_PORT}} --socks 127.0.0.1:{{SOCKS_PORT}} >>"$STATE/adapter.log" 2>&1 </dev/null &
pid=$!
echo "$pid" >"$PID"
i=0
while [ "$i" -lt 50 ]; do
  kill -0 "$pid" 2>/dev/null || { echo "proxy adapter exited; see $STATE/adapter.log" >&2; exit 1; }
  python3 -c 'import socket; s=socket.create_connection(("127.0.0.1", {{HTTP_PORT}}), .2); s.close()' >/dev/null 2>&1 && exit 0
  i=$((i + 1))
  sleep 0.1
done
echo "proxy adapter did not become ready" >&2
exit 1`

const installCodexScript = `
install_codex() {
  if [ "$UPGRADE" != 1 ] && command -v codex >/dev/null 2>&1 && codex --version >/dev/null 2>&1; then return 0; fi
  command -v python3 >/dev/null 2>&1 || { echo "python3 is required to install Codex" >&2; return 1; }
  case "$(uname -m)" in
    x86_64|amd64) platform=x86_64-unknown-linux-musl ;;
    aarch64|arm64) platform=aarch64-unknown-linux-musl ;;
    *) echo "unsupported Linux architecture: $(uname -m)" >&2; return 1 ;;
  esac
  url="https://github.com/openai/codex/releases/latest/download/codex-${platform}.tar.gz"
  if [ -f "$HOME/.local/bin/codex" ]; then
    cp -p "$HOME/.local/bin/codex" "$HOME/.local/bin/codex.bak.$(date +%Y%m%d%H%M%S).$$"
  fi
  CODEX_URL="$url" CODEX_DEST="$HOME/.local/bin/codex" python3 - <<'CODEX_REMOTE_INSTALL'
import os, pathlib, shutil, tarfile, tempfile, urllib.request
url, destination = os.environ["CODEX_URL"], pathlib.Path(os.environ["CODEX_DEST"])
with tempfile.TemporaryDirectory() as directory:
    archive_path = pathlib.Path(directory) / "codex.tar.gz"
    with urllib.request.urlopen(url, timeout=300) as response, archive_path.open("wb") as output:
        shutil.copyfileobj(response, output)
    with tarfile.open(archive_path, "r:gz") as archive:
        members = [m for m in archive.getmembers() if m.isfile() and pathlib.PurePosixPath(m.name).name.startswith("codex")]
        if not members:
            raise RuntimeError("Codex archive did not contain an executable")
        member = max(members, key=lambda item: item.size)
        temporary = destination.with_suffix(".tmp")
        with archive.extractfile(member) as source, temporary.open("wb") as output:
            shutil.copyfileobj(source, output)
        temporary.chmod(0o755)
        temporary.replace(destination)
CODEX_REMOTE_INSTALL
}
install_codex
codex --version
`

const installRipgrepScript = `
install_rg() {
  command -v rg >/dev/null 2>&1 && return 0
  if command -v apt-get >/dev/null 2>&1 && [ "$(id -u)" = 0 ]; then
    DEBIAN_FRONTEND=noninteractive apt-get update
    DEBIAN_FRONTEND=noninteractive apt-get install -y ripgrep
  fi
}
install_rg || echo "warning: ripgrep could not be installed automatically" >&2
`

const loginAndReportScript = `
auth=missing
if codex login status >/dev/null 2>&1; then
  auth=logged-in
else
  echo "Codex 尚未登录。请在浏览器中完成下面的设备代码登录。"
  codex login --device-auth
  codex login status >/dev/null 2>&1 && auth=logged-in
fi
[ "$auth" = logged-in ] || { echo "Codex login is still missing" >&2; exit 31; }
` + reportScript

const loginStatusAndReportScript = `
auth=missing
if codex login status >/dev/null 2>&1; then auth=logged-in; fi
[ "$auth" = logged-in ] || { echo "Codex login is missing; run setup interactively or repair --login" >&2; exit 31; }
` + reportScript

const reportScript = `
sandbox=unknown
if command -v unshare >/dev/null 2>&1; then
  if unshare -Ur true >/dev/null 2>&1; then sandbox=supported; else sandbox=blocked; fi
fi
echo CODEX_REMOTE_RESULT_BEGIN
printf 'CODEX_REMOTE_CODEX=%s\n' "$(codex --version 2>/dev/null | head -n 1)"
printf 'CODEX_REMOTE_RG=%s\n' "$(if command -v rg >/dev/null 2>&1; then rg --version | head -n 1; else echo missing; fi)"
printf 'CODEX_REMOTE_AUTH=%s\n' "$auth"
printf 'CODEX_REMOTE_SANDBOX=%s\n' "$sandbox"
echo CODEX_REMOTE_RESULT_END
`

const cleanupScript = `#!/bin/sh
set -eu
STATE="$HOME/.local/state/codex-remote"
DATA="$HOME/.local/share/codex-remote"
PID="$STATE/adapter.pid"
if [ -f "$PID" ]; then
  pid=$(cat "$PID" 2>/dev/null || true)
  case "$pid" in *[!0-9]*|'') pid='' ;; esac
  if [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null &&
    ps -p "$pid" -o args= 2>/dev/null | grep -F -- "$DATA/adapter.py" >/dev/null 2>&1; then
    kill "$pid" 2>/dev/null || true
  fi
fi
rm -rf -- "$HOME/.local/share/codex-remote" "$HOME/.local/state/codex-remote"
echo "Codex Remote helper state removed; Codex and login credentials were preserved."
`
