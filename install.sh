#!/usr/bin/env bash
# Install Relay from GitHub release or build from source
# Usage: ./install.sh [version] [install_dir]
# Example: ./install.sh v0.5.0 ~/.local/bin

set -euo pipefail

VERSION="${1:-latest}"
INSTALL_DIR="${2:-${HOME}/.local/bin}"
REPO="badlinuxuser/relay"

echo "Installing Relay ${VERSION}..."

# Check for required tools
for cmd in curl tar; do
    if ! command -v "$cmd" &> /dev/null; then
        echo "Error: $cmd is required but not installed"
        exit 1
    fi
done

mkdir -p "$INSTALL_DIR"

# Determine download URL
if [ "$VERSION" = "latest" ]; then
    API_URL="https://api.github.com/repos/${REPO}/releases/latest"
else
    API_URL="https://api.github.com/repos/${REPO}/releases/tags/${VERSION}"
fi

echo "Fetching release info from GitHub..."
RELEASE_INFO=$(curl -sL "$API_URL")

if echo "$RELEASE_INFO" | grep -q '"message": "Not Found"'; then
    echo "Release not found. Building from source instead..."
    exec ./build.sh "$VERSION" "$INSTALL_DIR"
fi

# Detect platform
OS=$(uname -s | tr '[:upper:]' '[:lower:]')
ARCH=$(uname -m)

case "$ARCH" in
    x86_64) ARCH="amd64" ;;
    aarch64|arm64) ARCH="arm64" ;;
    *) echo "Unsupported architecture: $ARCH"; exit 1 ;;
esac

# Find matching asset
if [ "$OS" = "linux" ]; then
    ASSET_NAME="relay-linux-${ARCH}.tar.gz"
elif [ "$OS" = "darwin" ]; then
    ASSET_NAME="relay-darwin-${ARCH}.tar.gz"
else
    echo "Unsupported OS: $OS. Building from source..."
    exec ./build.sh "$VERSION" "$INSTALL_DIR"
fi

DOWNLOAD_URL=$(echo "$RELEASE_INFO" | grep -o "\"browser_download_url\": \"[^\"]*${ASSET_NAME}\"" | head -1 | cut -d'"' -f4)

if [ -z "$DOWNLOAD_URL" ]; then
    echo "No prebuilt binary for $OS/$ARCH. Building from source..."
    exec ./build.sh "$VERSION" "$INSTALL_DIR"
fi

echo "Downloading $ASSET_NAME..."
curl -sL "$DOWNLOAD_URL" | tar -xz -C "$INSTALL_DIR" relay

# The binary is extracted as relay-linux-amd64 or similar, rename to relay
mv "$INSTALL_DIR/relay-"* "$INSTALL_DIR/relay" 2>/dev/null || true
chmod +x "$INSTALL_DIR/relay"

echo "Installed to $INSTALL_DIR/relay"
echo "Version: $($INSTALL_DIR/relay version)"

# Check if install dir is in PATH
if [[ ":$PATH:" != *":$INSTALL_DIR:"* ]]; then
    echo ""
    echo "Note: $INSTALL_DIR is not in your PATH."
    echo "Add it to your shell config (~/.bashrc, ~/.zshrc, etc.):"
    echo "  export PATH=\"\$PATH:$INSTALL_DIR\""
    echo "Then restart your terminal or run: source ~/.bashrc"
fi