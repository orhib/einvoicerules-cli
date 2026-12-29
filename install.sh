#!/bin/sh
# Installs invo, the involayer.com command line tool, on Linux and macOS.
#   curl -fsSL https://involayer.com/install.sh | sh
# Options: INVO_VERSION=v1.0.0 (default: latest), INVO_INSTALL_DIR=/some/folder
# Source: https://github.com/orhib/involayer-cli
set -eu

main() {
  repo=https://github.com/orhib/involayer-cli/releases
  case "$(uname -s)" in
    Linux) os=linux ;;
    Darwin) os=darwin ;;
    *) fail "This installer is for Linux and macOS. For Windows see https://involayer.com/tools" ;;
  esac
  case "$(uname -m)" in
    x86_64 | amd64) arch=amd64 ;;
    aarch64 | arm64) arch=arm64 ;;
    *) fail "There is no download for this processor: $(uname -m)" ;;
  esac
  file="invo-$os-$arch"
  if [ -n "${INVO_VERSION:-}" ]; then url="$repo/download/$INVO_VERSION"; else url="$repo/latest/download"; fi

  if [ -n "${INVO_INSTALL_DIR:-}" ]; then dir=$INVO_INSTALL_DIR
  elif [ "$(id -u)" = 0 ]; then dir=/usr/local/bin
  else dir="$HOME/.local/bin"; fi

  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  get "$url/$file" "$tmp/$file"
  get "$url/checksums.txt" "$tmp/checksums.txt"

  want=$(awk -v f="$file" '$2 == f { print $1 }' "$tmp/checksums.txt")
  if command -v sha256sum >/dev/null 2>&1; then have=$(sha256sum "$tmp/$file" | cut -d ' ' -f 1)
  else have=$(shasum -a 256 "$tmp/$file" | cut -d ' ' -f 1); fi
  if [ -z "$want" ] || [ "$want" != "$have" ]; then fail "The download is damaged (wrong checksum). Nothing was installed."; fi

  mkdir -p "$dir"
  chmod 755 "$tmp/$file"
  mv "$tmp/$file" "$dir/invo"
  echo "Installed $("$dir/invo" version) in $dir"
  case ":$PATH:" in
    *":$dir:"*) echo 'Try it: invo validate invoice.xml' ;;
    *)
      echo "$dir is not in your PATH yet. Add this line to your shell profile (~/.bashrc or ~/.zshrc) and open a new terminal:"
      echo "  export PATH=\"$dir:\$PATH\"" ;;
  esac
}

get() {
  if command -v curl >/dev/null 2>&1; then curl -fsSL "$1" -o "$2" || fail "Download failed: $1"
  elif command -v wget >/dev/null 2>&1; then wget -qO "$2" "$1" || fail "Download failed: $1"
  else fail "curl or wget is needed."; fi
}

fail() {
  echo "$1" >&2
  exit 1
}

main
