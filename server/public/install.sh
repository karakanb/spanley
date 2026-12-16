#!/usr/bin/env sh
# Tracey CLI & Daemon one-line installer
# Usage:
#   curl -fsSL https://tracey.example.com/install.sh | sh -s -- --server https://tracey.example.com --enroll <TOKEN>
set -eu

SERVER_URL=""
ENROLL_TOKEN=""
INSTALL_DIR="${TRACEY_INSTALL_DIR:-/usr/local/bin}"
VERSION="${TRACEY_VERSION:-latest}"
REPO="${TRACEY_REPO:-tracey-hq/tracey}"

while [ $# -gt 0 ]; do
    case "$1" in
        --server) SERVER_URL="$2"; shift 2 ;;
        --enroll) ENROLL_TOKEN="$2"; shift 2 ;;
        --dir)    INSTALL_DIR="$2"; shift 2 ;;
        --version) VERSION="$2"; shift 2 ;;
        *) shift ;;
    esac
done

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"
case "$ARCH" in
    x86_64|amd64) ARCH="amd64" ;;
    arm64|aarch64) ARCH="arm64" ;;
    *) echo "Unsupported architecture: $ARCH" >&2; exit 1 ;;
esac

echo "Installing tracey (${OS}/${ARCH}) to ${INSTALL_DIR}..."

if [ "$VERSION" = "latest" ]; then
    DOWNLOAD_URL="https://github.com/${REPO}/releases/latest/download/tracey-${OS}-${ARCH}"
else
    DOWNLOAD_URL="https://github.com/${REPO}/releases/download/v${VERSION}/tracey-${VERSION}-${OS}-${ARCH}"
fi

TMP_BIN="$(mktemp)"
if curl -fsSL "$DOWNLOAD_URL" -o "$TMP_BIN" 2>/dev/null; then
    chmod +x "$TMP_BIN"
    if [ -w "$INSTALL_DIR" ]; then
        mv "$TMP_BIN" "${INSTALL_DIR}/tracey"
    else
        sudo mv "$TMP_BIN" "${INSTALL_DIR}/tracey"
    fi
else
    rm -f "$TMP_BIN"
    echo "Prebuilt binary not found at ${DOWNLOAD_URL}."
    echo "If installing from a private mirror or source checkout, build with: make client-build"
    exit 1
fi

if [ -n "$SERVER_URL" ] && [ -n "$ENROLL_TOKEN" ]; then
    "${INSTALL_DIR}/tracey" enroll --server "$SERVER_URL" --token "$ENROLL_TOKEN"
    "${INSTALL_DIR}/tracey" install-service
    echo "Tracey enrolled and running in the background!"
elif [ -n "$SERVER_URL" ]; then
    echo "Installed! Complete single-command login with:"
    echo "  tracey login --server ${SERVER_URL}"
else
    echo "Installed! Run 'tracey login --server <YOUR_TRACEY_URL>' to connect your workstation."
fi
