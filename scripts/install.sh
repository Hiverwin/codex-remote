#!/bin/sh
set -eu

repo=${CODEX_REMOTE_REPO:-Hiverwin/codex-remote}
version=${CODEX_REMOTE_VERSION:-latest}
install_dir=${CODEX_REMOTE_INSTALL_DIR:-"$HOME/.local/bin"}

case "$(uname -s)" in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  *) echo "Unsupported operating system: $(uname -s)" >&2; exit 1 ;;
esac
case "$(uname -m)" in
  x86_64|amd64) arch=amd64 ;;
  arm64|aarch64) arch=arm64 ;;
  *) echo "Unsupported architecture: $(uname -m)" >&2; exit 1 ;;
esac

if [ "$version" = latest ]; then
  base="https://github.com/$repo/releases/latest/download"
  resolved=$(curl -fsSL "https://api.github.com/repos/$repo/releases/latest" | sed -n 's/.*"tag_name":[[:space:]]*"v\{0,1\}\([^\"]*\)".*/\1/p' | head -n 1)
  [ -n "$resolved" ] || { echo "Could not resolve the latest release" >&2; exit 1; }
else
  tag=$version
  case "$tag" in v*) resolved=${tag#v} ;; *) resolved=$tag; tag=v$tag ;; esac
  base="https://github.com/$repo/releases/download/$tag"
fi

archive="codex-remote_${resolved}_${os}_${arch}.tar.gz"
temp_dir=$(mktemp -d "${TMPDIR:-/tmp}/codex-remote-install.XXXXXX")
trap 'rm -rf "$temp_dir"' EXIT HUP INT TERM
curl -fL "$base/$archive" -o "$temp_dir/$archive"
curl -fL "$base/checksums.txt" -o "$temp_dir/checksums.txt"

expected=$(awk -v file="$archive" '$2 == file {print $1}' "$temp_dir/checksums.txt")
[ -n "$expected" ] || { echo "Checksum for $archive is missing" >&2; exit 1; }
if command -v sha256sum >/dev/null 2>&1; then
  actual=$(sha256sum "$temp_dir/$archive" | awk '{print $1}')
else
  actual=$(shasum -a 256 "$temp_dir/$archive" | awk '{print $1}')
fi
[ "$actual" = "$expected" ] || { echo "Checksum verification failed" >&2; exit 1; }

tar -xzf "$temp_dir/$archive" -C "$temp_dir"
mkdir -p "$install_dir"
install -m 0755 "$temp_dir/codex-remote" "$install_dir/codex-remote"
echo "Installed codex-remote $resolved to $install_dir/codex-remote"
case ":$PATH:" in
  *":$install_dir:"*) ;;
  *) echo "Add this directory to PATH: export PATH=\"$install_dir:\$PATH\"" ;;
esac
