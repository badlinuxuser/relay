#!/usr/bin/env bash
# Build Relay for all supported platforms (Linux/macOS)
# Usage: ./build-all.sh [version] [output_dir]

set -euo pipefail

VERSION="${1:-$(git describe --tags --always --dirty 2>/dev/null || echo 'dev')}"
OUTPUT_DIR="${2:-./dist-all}"

echo "Building Relay ${VERSION} for all platforms..."

if ! command -v go &> /dev/null; then
    echo "Error: Go is not installed. Please install Go 1.24+ from https://go.dev/dl/"
    exit 1
fi

mkdir -p "$OUTPUT_DIR"

# Linux amd64
echo "Building linux/amd64..."
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w -X relay/internal/proto.Version=${VERSION}" -o "$OUTPUT_DIR/relay-linux-amd64" ./cmd/relay

# Linux arm64
echo "Building linux/arm64..."
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -ldflags="-s -w -X relay/internal/proto.Version=${VERSION}" -o "$OUTPUT_DIR/relay-linux-arm64" ./cmd/relay

# macOS amd64 (if on macOS or cross-compiling)
echo "Building darwin/amd64..."
GOOS=darwin GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w -X relay/internal/proto.Version=${VERSION}" -o "$OUTPUT_DIR/relay-darwin-amd64" ./cmd/relay

# macOS arm64
echo "Building darwin/arm64..."
GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -ldflags="-s -w -X relay/internal/proto.Version=${VERSION}" -o "$OUTPUT_DIR/relay-darwin-arm64" ./cmd/relay

# Windows amd64 (cross-compile from Linux/macOS)
echo "Building windows/amd64..."
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w -X relay/internal/proto.Version=${VERSION}" -o "$OUTPUT_DIR/relay-windows-amd64.exe" ./cmd/relay

# Create archives
cd "$OUTPUT_DIR"
for file in relay-*; do
    if [[ "$file" == *.exe ]]; then
        zip "${file}.zip" "$file"
        rm "$file"
    else
        tar -czf "${file}.tar.gz" "$file"
        rm "$file"
    fi
done

sha256sum * > checksums.txt

echo "Done! Archives in $OUTPUT_DIR:"
ls -la "$OUTPUT_DIR"