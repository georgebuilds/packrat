#!/bin/bash
set -euo pipefail

# Packrat installer
# Usage: curl -sSfL https://raw.githubusercontent.com/georgebuilds/packrat/main/install.sh | bash

REPO="georgebuilds/packrat"
INSTALL_DIR="${INSTALL_DIR:-/usr/local/bin}"

# Detect OS and architecture
OS=$(uname -s | tr '[:upper:]' '[:lower:]')
ARCH=$(uname -m)

case "$ARCH" in
    x86_64)  ARCH="amd64" ;;
    aarch64) ARCH="arm64" ;;
    arm64)   ARCH="arm64" ;;
    *)       echo "Unsupported architecture: $ARCH"; exit 1 ;;
esac

case "$OS" in
    linux)  OS="linux" ;;
    darwin) OS="darwin" ;;
    *)      echo "Unsupported OS: $OS"; exit 1 ;;
esac

# Get latest release version
LATEST=$(curl -sSf "https://api.github.com/repos/${REPO}/releases/latest" | grep '"tag_name"' | cut -d'"' -f4)
VERSION="${LATEST#v}"

echo "Installing packrat ${VERSION} for ${OS}/${ARCH}..."

# Download
FILENAME="packrat_${VERSION}_${OS}_${ARCH}.tar.gz"
URL="https://github.com/${REPO}/releases/download/${LATEST}/${FILENAME}"

TMPDIR=$(mktemp -d)
trap "rm -rf ${TMPDIR}" EXIT

curl -sSfL "${URL}" -o "${TMPDIR}/${FILENAME}"

# Extract
tar -xzf "${TMPDIR}/${FILENAME}" -C "${TMPDIR}"

# Install binary
if [ -w "${INSTALL_DIR}" ]; then
    cp "${TMPDIR}/packrat" "${INSTALL_DIR}/packrat"
else
    echo "Need sudo to install to ${INSTALL_DIR}"
    sudo cp "${TMPDIR}/packrat" "${INSTALL_DIR}/packrat"
fi

chmod +x "${INSTALL_DIR}/packrat"

# Install plugins
PLUGIN_DIR="${HOME}/.packrat/plugins"
mkdir -p "${PLUGIN_DIR}"
if ls "${TMPDIR}"/plugins/*.sh 1>/dev/null 2>&1; then
    cp "${TMPDIR}"/plugins/*.sh "${PLUGIN_DIR}/"
    chmod +x "${PLUGIN_DIR}"/*.sh
fi

echo ""
echo "✓ packrat ${VERSION} installed to ${INSTALL_DIR}/packrat"
echo ""
echo "Get started:"
echo "  packrat"
echo ""
