#!/usr/bin/env bash
# Relay installer for Linux.
#
# Usage:
#   ./install.sh [version] [install_dir]
#   ./install.sh --version v0.4 --dir "$HOME/.local/bin"
#   curl -fsSL https://github.com/badlinuxuser/relay/releases/download/v0.4/relay-install.sh | bash
#
# Environment:
#   RELAY_VERSION   release tag to install (default: v0.4)
#   RELAY_DIR       install directory (default: $HOME/.local/bin)
#   RELAY_NO_PATH   set to 1 to skip adding the directory to PATH
#
# The script downloads the prebuilt Linux binary from GitHub, verifies it
# against checksums.txt when sha256sum is available, installs it and adds the
# install directory to your shell startup file (unless --no-path is given).

set -euo pipefail

REPO="badlinuxuser/relay"
VERSION="${RELAY_VERSION:-v0.4}"
INSTALL_DIR="${RELAY_DIR:-$HOME/.local/bin}"
ADD_PATH=1
POSITIONAL=0

usage() {
    cat <<'EOF'
Relay installer for Linux

Usage:
  ./install.sh [version] [install_dir]
  ./install.sh --version <tag> --dir <directory> [--no-path]

Options:
  -v, --version <tag>   release tag to install (default: v0.4, or "latest")
  -d, --dir <dir>       install directory (default: $HOME/.local/bin)
      --no-path         do not modify shell startup files
  -h, --help            show this help

Examples:
  ./install.sh
  ./install.sh --version v0.4 --dir "$HOME/.local/bin"
  curl -fsSL https://github.com/badlinuxuser/relay/releases/download/v0.4/relay-install.sh | bash
EOF
}

die() {
    printf 'relay installer: %s\n' "$*" >&2
    exit 1
}

while [ $# -gt 0 ]; do
    case "$1" in
        -v|--version)
            [ $# -ge 2 ] || die "$1 needs a value"
            VERSION="$2"
            shift 2
            ;;
        -d|--dir)
            [ $# -ge 2 ] || die "$1 needs a value"
            INSTALL_DIR="$2"
            shift 2
            ;;
        --no-path)
            ADD_PATH=0
            shift
            ;;
        -h|--help)
            usage
            exit 0
            ;;
        --*)
            die "unknown option: $1 (see --help)"
            ;;
        *)
            POSITIONAL=$((POSITIONAL + 1))
            if [ "$POSITIONAL" -eq 1 ]; then
                VERSION="$1"
            elif [ "$POSITIONAL" -eq 2 ]; then
                INSTALL_DIR="$1"
            else
                die "too many arguments (see --help)"
            fi
            shift
            ;;
    esac
done

case "$VERSION" in
    latest) ;;
    v*) ;;
    *) VERSION="v$VERSION" ;;
esac

[ "$(uname -s)" = "Linux" ] || die "this installer is for Linux; on Windows use install.ps1"

case "$(uname -m)" in
    x86_64|amd64) ARCH="amd64" ;;
    aarch64|arm64) ARCH="arm64" ;;
    *) die "unsupported CPU architecture: $(uname -m)" ;;
esac

if command -v curl >/dev/null 2>&1; then
    fetch() { curl -fsSL "$1"; }
    fetch_to() { curl -fsSL "$1" -o "$2"; }
elif command -v wget >/dev/null 2>&1; then
    fetch() { wget -qO- "$1"; }
    fetch_to() { wget -qO "$2" "$1"; }
else
    die "curl or wget is required"
fi

command -v tar >/dev/null 2>&1 || die "tar is required"

if [ "$VERSION" = "latest" ]; then
    API_URL="https://api.github.com/repos/${REPO}/releases/latest"
else
    API_URL="https://api.github.com/repos/${REPO}/releases/tags/${VERSION}"
fi

printf 'Fetching Relay release information (%s)...\n' "$VERSION"
RELEASE_JSON="$(fetch "$API_URL")" || die "could not fetch $API_URL"

if printf '%s' "$RELEASE_JSON" | grep -q '"message"[[:space:]]*:[[:space:]]*"Not Found"'; then
    die "release $VERSION was not found: https://github.com/${REPO}/releases"
fi

ASSET_URL="$(printf '%s\n' "$RELEASE_JSON" \
    | grep -o '"browser_download_url"[[:space:]]*:[[:space:]]*"[^"]*"' \
    | sed 's/.*"\(https[^"]*\)"/\1/' \
    | grep -E -- "-linux-${ARCH}\.tar\.gz$" \
    | head -n 1 || true)"

[ -n "$ASSET_URL" ] || die "no Linux/${ARCH} archive found in release ${VERSION}"

ASSET_NAME="$(basename "$ASSET_URL")"
CHECKSUMS_URL="$(printf '%s\n' "$RELEASE_JSON" \
    | grep -o '"browser_download_url"[[:space:]]*:[[:space:]]*"[^"]*"' \
    | sed 's/.*"\(https[^"]*\)"/\1/' \
    | grep -E '/checksums\.txt$' \
    | head -n 1 || true)"

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

printf 'Downloading %s...\n' "$ASSET_NAME"
fetch_to "$ASSET_URL" "$TMP_DIR/$ASSET_NAME"

if [ -n "$CHECKSUMS_URL" ] && command -v sha256sum >/dev/null 2>&1; then
    printf 'Verifying checksum...\n'
    fetch_to "$CHECKSUMS_URL" "$TMP_DIR/checksums.txt"
    (cd "$TMP_DIR" && grep -E "[[:space:]]${ASSET_NAME}\$" checksums.txt | sha256sum -c -) \
        || die "checksum verification failed for $ASSET_NAME"
fi

mkdir -p "$TMP_DIR/extract"
tar -xzf "$TMP_DIR/$ASSET_NAME" -C "$TMP_DIR/extract"
BINARY="$(find "$TMP_DIR/extract" -type f -name relay -perm -u+x | head -n 1 || true)"
[ -n "$BINARY" ] || BINARY="$(find "$TMP_DIR/extract" -type f -name relay | head -n 1 || true)"
[ -n "$BINARY" ] || die "the archive does not contain a relay binary"

mkdir -p "$INSTALL_DIR"
install -m 0755 "$BINARY" "$INSTALL_DIR/relay"
printf 'Installed: %s\n' "$INSTALL_DIR/relay"

if [ "$ADD_PATH" -eq 1 ]; then
    if ! "$INSTALL_DIR/relay" install --dir "$INSTALL_DIR" >/dev/null 2>&1; then
        printf 'Note: could not update PATH automatically.\n' >&2
        printf 'Add this line to your shell startup file:\n' >&2
        printf '  export PATH="%s:$PATH"\n' "$INSTALL_DIR" >&2
    fi
else
    printf 'Add this line to your shell startup file:\n'
    printf '  export PATH="%s:$PATH"\n' "$INSTALL_DIR"
fi

printf '\nRelay is ready. Open a new terminal and run: relay\n'
"$INSTALL_DIR/relay" version || true
