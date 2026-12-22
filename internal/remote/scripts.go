package remote

const pythonRuntimeScript = `
resolve_python3() {
  candidate="$1"
  [ -n "$candidate" ] || return 1
  if [ -x "$candidate" ]; then
    resolved="$candidate"
  else
    resolved=$(command -v "$candidate" 2>/dev/null) || return 1
  fi
  "$resolved" -c 'import sys; raise SystemExit(0 if sys.version_info[0] == 3 else 1)' >/dev/null 2>&1 || return 1
  printf '%s\n' "$resolved"
}
select_python3() {
  if [ -n "${CODEX_REMOTE_PYTHON:-}" ]; then
    resolve_python3 "$CODEX_REMOTE_PYTHON" && return 0
  fi
  for candidate in python3 python \
    "$HOME/miniconda3/bin/python" "$HOME/anaconda3/bin/python" \
    /opt/conda/bin/python /root/miniconda3/bin/python /root/anaconda3/bin/python; do
    resolve_python3 "$candidate" && return 0
  done
  return 1
}
`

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
` + pythonRuntimeScript + `
PYTHON_BIN=$(select_python3) || {
  echo "Python 3 is required for the proxy adapter; checked python3, python, and common Conda paths" >&2
  exit 1
}
nohup "$PYTHON_BIN" "$DATA/adapter.py" --listen 127.0.0.1:{{HTTP_PORT}} --socks 127.0.0.1:{{SOCKS_PORT}} >>"$STATE/adapter.log" 2>&1 </dev/null &
pid=$!
echo "$pid" >"$PID"
i=0
while [ "$i" -lt 50 ]; do
  kill -0 "$pid" 2>/dev/null || { echo "proxy adapter exited; see $STATE/adapter.log" >&2; exit 1; }
  "$PYTHON_BIN" -c 'import socket; s=socket.create_connection(("127.0.0.1", {{HTTP_PORT}}), .2); s.close()' >/dev/null 2>&1 && exit 0
  i=$((i + 1))
  sleep 0.1
done
echo "proxy adapter did not become ready" >&2
exit 1`

const installCodexScript = pythonRuntimeScript + `
codex_helper_ready() {
  [ -f "$1" ] && [ -s "$1" ] && [ -x "$1" ]
}
install_codex() {
  release=latest/download
  if [ "$UPGRADE" != 1 ] && cli=$(command -v codex) && version=$("$cli" --version 2>/dev/null); then
    # The runtime resolves its helpers next to the real binary, not anywhere on PATH.
    cli=$(readlink -f "$cli" 2>/dev/null || printf '%s' "$cli")
    cli_dir=${cli%/*}
    if codex_helper_ready "$cli_dir/codex-code-mode-host" &&
       codex_helper_ready "$cli_dir/codex-exec-server"; then
      return 0
    fi
    version=${version#codex-cli }
    if printf '%s\n' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+(-[a-zA-Z0-9.]+)?$'; then
      release="download/rust-v$version"
    fi
    echo "Codex helper missing or not executable. Repairing the runtime..." >&2
  fi
  PYTHON_BIN=$(select_python3) || {
    echo "Python 3 is required to install Codex; checked python3, python, and common Conda paths" >&2
    return 1
  }
  case "$(uname -m)" in
    x86_64|amd64) platform=x86_64-unknown-linux-musl ;;
    aarch64|arm64) platform=aarch64-unknown-linux-musl ;;
    *) echo "unsupported Linux architecture: $(uname -m)" >&2; return 1 ;;
  esac
  url="https://github.com/openai/codex/releases/$release/codex-package-${platform}.tar.gz"
  CODEX_URL="$url" CODEX_BIN_DIR="$HOME/.local/bin" "$PYTHON_BIN" - <<'CODEX_REMOTE_INSTALL'
import hashlib, os, pathlib, shutil, subprocess, sys, tarfile, tempfile, time, urllib.request
url = os.environ["CODEX_URL"]
bin_dir = pathlib.Path(os.environ["CODEX_BIN_DIR"])
required = ("codex-code-mode-host", "codex-exec-server", "codex")
base, asset = url.rsplit("/", 1)
print("  Codex CLI  …", file=sys.stderr, flush=True)
with urllib.request.urlopen(base + "/codex-package_SHA256SUMS", timeout=30) as response:
    checksums = [line.split() for line in response.read().decode().splitlines()]
expected = next((parts[0] for parts in checksums if len(parts) == 2 and parts[1] == asset), None)
if not expected:
    raise RuntimeError("No SHA-256 checksum for " + asset)
with tempfile.TemporaryDirectory(dir=bin_dir) as directory:
    stage = pathlib.Path(directory)
    archive_path = stage / asset
    digest = hashlib.sha256()
    with urllib.request.urlopen(url, timeout=90) as response, archive_path.open("wb") as output:
        length = response.headers.get("Content-Length", "")
        total = int(length) if length.isdigit() else 0
        received = 0
        last = time.monotonic()
        while True:
            chunk = response.read(256 * 1024)
            if chunk:
                digest.update(chunk)
                output.write(chunk)
                received += len(chunk)
            now = time.monotonic()
            if not chunk or now - last >= 15:
                progress = "%.1f MiB" % (received / 1048576)
                if total:
                    progress += " / %.1f MiB  %d%%" % (total / 1048576, 100 * received // total)
                print("  Codex CLI  " + progress, file=sys.stderr, flush=True)
                last = now
            if not chunk:
                break
    if digest.hexdigest() != expected.lower():
        raise RuntimeError("SHA-256 mismatch for " + asset)
    with tarfile.open(archive_path, "r:gz") as archive:
        members = {str(pathlib.PurePosixPath(m.name)): m for m in archive if m.isfile()}
        for name in required:
            member = members.get("bin/" + name)
            if not member or member.size == 0:
                raise RuntimeError("Codex package is missing bin/" + name)
            temporary = stage / name
            with archive.extractfile(member) as source, temporary.open("xb") as output:
                shutil.copyfileobj(source, output)
            temporary.chmod(0o755)
    subprocess.run([str(stage / "codex"), "--version"], check=True, stdout=subprocess.DEVNULL)
    # Back up each old entry, including symlinks, before publishing the CLI last.
    backups = {}
    for name in required:
        dest = bin_dir / name
        if dest.exists() or dest.is_symlink():
            backup = bin_dir / (name + ".bak." + stage.name)
            shutil.copy2(dest, backup, follow_symlinks=False)
            backups[name] = backup
    installed = []
    try:
        for name in required:
            (stage / name).replace(bin_dir / name)
            installed.append(name)
    except OSError:
        for name in reversed(installed):
            if name in backups:
                backups[name].replace(bin_dir / name)
            else:
                (bin_dir / name).unlink()
        raise
CODEX_REMOTE_INSTALL
}
install_codex
hash -r
codex --version >/dev/null
`

const installRipgrepScript = `
install_rg() {
  command -v rg >/dev/null 2>&1 && return 0
  if command -v apt-get >/dev/null 2>&1 && [ "$(id -u)" = 0 ]; then
    echo "  ripgrep  …" >&2
    DEBIAN_FRONTEND=noninteractive apt-get update -o Acquire::Retries=2 -o Acquire::https::Timeout=45 -o Acquire::http::Timeout=45 >/dev/null
    DEBIAN_FRONTEND=noninteractive apt-get install -y ripgrep -o Acquire::Retries=2 -o Acquire::https::Timeout=45 -o Acquire::http::Timeout=45 >/dev/null
    command -v rg >/dev/null 2>&1
  else
    return 1
  fi
}
install_rg || echo "warning: ripgrep could not be installed automatically" >&2
`

const loginScript = `
auth=missing
if codex login status >/dev/null 2>&1; then
  auth=logged-in
else
  echo "Codex 尚未登录，请在浏览器中完成设备代码登录。 / Codex is not logged in; complete device-code login in your browser."
  codex login --device-auth
  codex login status >/dev/null 2>&1 && auth=logged-in
fi
[ "$auth" = logged-in ] || { echo "Codex login is still missing" >&2; exit 31; }
`

const loginStatusScript = `
auth=missing
if codex login status >/dev/null 2>&1; then auth=logged-in; fi
[ "$auth" = logged-in ] || { echo "Codex login is missing; run setup interactively or repair --login" >&2; exit 31; }
`

// This local smoke test checks the SSH user's environment without a model
// request. The optional VerifyTools probe exercises Codex's actual tools.
const filesystemCheckScript = `
if ! reply=$(sh -c 'printf ok' </dev/null 2>/dev/null) || [ "$reply" != ok ]; then
  echo "Shell check failed: cannot execute sh" >&2
  exit 33
fi
if ! (cd -- "$PROJECT_DIR" && ls -A .) >/dev/null 2>&1; then
  echo "Project directory check failed: cannot enter or list directory" >&2
  exit 32
fi
(
  umask 077
  probe=$(mktemp /tmp/codex-remote-check.XXXXXXXXXX 2>/dev/null) || {
    echo "Temporary file check failed: cannot create file in /tmp" >&2
    exit 34
  }
  trap 'rm -f -- "$probe" 2>/dev/null' EXIT
  trap 'exit 34' HUP INT TERM
  if ! printf '%s' "probe-$$" 2>/dev/null >"$probe" ||
     ! reply=$(cat "$probe" 2>/dev/null) || [ "$reply" != "probe-$$" ]; then
    echo "Temporary file check failed: cannot write and read back data" >&2
    exit 34
  fi
  if ! rm -f -- "$probe" 2>/dev/null; then
    echo "Temporary file check failed: cannot remove test file" >&2
    exit 34
  fi
  trap - EXIT
)
`

const reportScript = `
sandbox=unknown
if command -v unshare >/dev/null 2>&1; then
  if unshare -Ur true >/dev/null 2>&1; then sandbox=supported; else sandbox=blocked; fi
fi
printf '\nCODEX_REMOTE_RESULT_BEGIN\n'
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
