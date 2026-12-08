#!/usr/bin/env bash
# Build Relay from source
# Usage: ./build.sh [version] [output_dir]
# Example: ./build.sh v0.5.0 ./dist

set -euo pipefail

VERSION="${1:-$(git describe --tags --always --dirty 2>/dev/null || echo 'dev')}"
OUTPUT_DIR="${2:-./dist}"
REPO_URL="https://github.com/badlinuxuser/relay.git"

echo "Building Relay ${VERSION}..."

# Check for Go
if ! command -v go &> /dev/null; then
    echo "Error: Go is not installed. Please install Go 1.24+ from https://go.dev/dl/"
    exit 1
fi

GO_VERSION=$(go version | awk '{print $3}' | sed 's/go//')
REQUIRED_VERSION="1.24"
if ! printf '%s\n%s\n' "$REQUIRED_VERSION" "$GO_VERSION" | sort -V -C; then
    echo "Warning: Go version $GO_VERSION detected, recommended $REQUIRED_VERSION+"
fi

# Create temp directory for build
BUILD_DIR=$(mktemp -d)
trap 'rm -rf "$BUILD_DIR"' EXIT

echo "Cloning repository..."
git clone --depth 1 --branch "${VERSION#v}" "$REPO_URL" "$BUILD_DIR/relay" 2>/dev/null || {
    echo "Tag ${VERSION} not found, cloning main branch..."
    git clone --depth 1 "$REPO_URL" "$BUILD_DIR/relay"
}

cd "$BUILD_DIR/relay"

# Determine actual version from git if not provided
if [ "$VERSION" = "dev" ]; then
    VERSION=$(git describe --tags --always --dirty 2>/dev/null || echo "dev-$(git rev-parse --short HEAD)")
fi

echo "Building version: $VERSION"

# Build
mkdir -p "$OUTPUT_DIR"
go build -ldflags="-s -w -X relay/internal/proto.Version=${VERSION}" -o "$OUTPUT_DIR/relay" ./cmd/relay

echo "Build complete: $OUTPUT_DIR/relay"
echo "Version: $($OUTPUT_DIR/relay version 2>/dev/null || echo 'unknown')"

# Make executable
chmod +x "$OUTPUT_DIR/relay"

echo "Done! Run with: $OUTPUT_DIR/relay"