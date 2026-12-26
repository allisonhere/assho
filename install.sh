#!/bin/bash
set -eo pipefail

REPO="allisonhere/assho"
BINARY="assho"
INSTALL_DIR="/usr/local/bin"

# Detect OS and Arch
OS=$(uname -s | tr '[:upper:]' '[:lower:]')
ARCH=$(uname -m)
case "$OS" in
    linux|darwin) ;;
    *) echo "Unsupported operating system: $OS" >&2; exit 1 ;;
esac

if [[ "$ARCH" == "x86_64" ]]; then
    ARCH="amd64"
elif [[ "$ARCH" == "aarch64" ]] || [[ "$ARCH" == "arm64" ]]; then
    ARCH="arm64"
else
    echo "Unsupported architecture: $ARCH"
    exit 1
fi

# Construct asset name (matches what we built in release.yml)
# e.g., assho-linux-amd64
ASSET_NAME="${BINARY}-${OS}-${ARCH}"

echo "Detected: $OS $ARCH"
echo "Fetching latest version from GitHub..."

# Get latest release tag
LATEST_TAG=$(curl -fsSL "https://api.github.com/repos/$REPO/releases/latest" |
    sed -nE 's/.*"tag_name"[[:space:]]*:[[:space:]]*"([^"]+)".*/\1/p')

if [[ -z "$LATEST_TAG" ]]; then
    echo "Error: Could not find latest release."
    exit 1
fi

DOWNLOAD_URL="https://github.com/$REPO/releases/download/$LATEST_TAG/$ASSET_NAME"

echo "Downloading $ASSET_NAME ($LATEST_TAG)..."
tmpdir=$(mktemp -d)
trap 'rm -rf "$tmpdir"' EXIT
curl -fsSL "$DOWNLOAD_URL" -o "$tmpdir/$BINARY"
if [[ ! -s "$tmpdir/$BINARY" ]]; then
    echo "Download was empty. Leaving the existing installation unchanged." >&2
    exit 1
fi

echo "Installing to $INSTALL_DIR (requires sudo)..."
sudo install -m 0755 "$tmpdir/$BINARY" "$INSTALL_DIR/$BINARY"
echo "Success! Installed to $INSTALL_DIR/$BINARY"
