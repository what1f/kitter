#!/bin/sh
set -eu

REPO="what1f/kitter"
INSTALL_DIR="${KITTER_INSTALL_DIR:-$HOME/.local/bin}"

need_cmd() {
  if ! command -v "$1" >/dev/null 2>&1; then
    echo "Error: '$1' is required to install Kitter CLI." >&2
    exit 1
  fi
}

need_cmd curl
need_cmd tar

os="$(uname -s)"
arch="$(uname -m)"

case "$os" in
  Darwin) os_part="macos" ;;
  Linux) os_part="linux" ;;
  *)
    echo "Error: unsupported OS '$os'. Download from https://github.com/$REPO/releases/latest" >&2
    exit 1
    ;;
esac

case "$arch" in
  arm64|aarch64) arch_part="arm64" ;;
  x86_64|amd64) arch_part="x86_64" ;;
  *)
    echo "Error: unsupported architecture '$arch'." >&2
    exit 1
    ;;
esac

target="${os_part}-${arch_part}"
case "$target" in
  macos-arm64|macos-x86_64|linux-x86_64) ;;
  *)
    echo "Error: no official CLI binary for '$target'. Download from https://github.com/$REPO/releases/latest" >&2
    exit 1
    ;;
esac

tag="${KITTER_VERSION:-}"
if [ -z "$tag" ]; then
  latest_url="$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/$REPO/releases/latest")"
  tag="${latest_url##*/}"
fi

case "$tag" in
  v*) version="${tag#v}" ;;
  *)
    version="$tag"
    tag="v$tag"
    ;;
esac

if [ -z "$version" ] || [ "$tag" = "vlatest" ]; then
  echo "Error: failed to resolve the latest Kitter release version." >&2
  exit 1
fi

asset="Kitter-${version}-cli-${target}.tar.gz"
url="https://github.com/$REPO/releases/download/${tag}/${asset}"

tmp_dir="$(mktemp -d)"
cleanup() {
  rm -rf "$tmp_dir"
}
trap cleanup EXIT INT TERM

echo "Installing Kitter CLI ${tag} (${target})..."
curl -fL --progress-bar "$url" -o "$tmp_dir/$asset"
tar -xzf "$tmp_dir/$asset" -C "$tmp_dir"

mkdir -p "$INSTALL_DIR"
install -m 755 "$tmp_dir/kitter" "$INSTALL_DIR/kitter"

echo "Installed: $INSTALL_DIR/kitter"
case ":${PATH}:" in
  *":$INSTALL_DIR:"*) ;;
  *)
    echo "Add it to your PATH:"
    echo "  export PATH=\"$INSTALL_DIR:\$PATH\""
    ;;
esac
