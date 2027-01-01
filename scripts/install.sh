#!/usr/bin/env bash
# Ferry macOS one-line installer (zero macOS Gatekeeper quarantine prompt!)
# Usage: curl -fsSL https://raw.githubusercontent.com/plinth-lab/ferry/main/scripts/install.sh | sh
set -euo pipefail

REPO="${FERRY_REPO:-plinth-lab/ferry}"
TAG="${FERRY_VERSION:-latest}"
OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH_RAW="$(uname -m)"

case "$ARCH_RAW" in
  arm64|aarch64) ARCH="arm64" ;;
  x86_64|amd64)  ARCH="amd64" ;;
  *) echo "[ERR] Unsupported arch: $ARCH_RAW" >&2; exit 1 ;;
esac

if [ "$OS" != "darwin" ]; then
  echo "[ERR] This installer currently targets macOS (detected: $OS)." >&2
  exit 1
fi

if [ "$TAG" = "latest" ]; then
  BASE="https://github.com/${REPO}/releases/latest/download"
else
  BASE="https://github.com/${REPO}/releases/download/${TAG}"
fi

TMP_DIR="$(mktemp -d /tmp/ferry-install.XXXXXX)"
trap 'rm -rf "$TMP_DIR"' EXIT

DAEMON_PKG="ferry-daemon-darwin-${ARCH}.tar.gz"
DESKTOP_PKG="Ferry-desktop-darwin-${ARCH}.tar.gz"

echo "[1/4] Downloading Ferry daemon & desktop app from GitHub Releases (${REPO})..."
curl -fsSL "${BASE}/${DAEMON_PKG}"  -o "${TMP_DIR}/${DAEMON_PKG}"
curl -fsSL "${BASE}/${DESKTOP_PKG}" -o "${TMP_DIR}/${DESKTOP_PKG}"
if curl -fsSL "${BASE}/SHA256SUMS.txt" -o "${TMP_DIR}/SHA256SUMS.txt" 2>/dev/null; then
  echo "[2/4] Verifying SHA256 checksums..."
  (cd "$TMP_DIR" && grep -E "(${DAEMON_PKG}|${DESKTOP_PKG})" SHA256SUMS.txt | shasum -a 256 -c -)
else
  echo "[2/4] SHA256SUMS.txt not found; skipping checksum verification."
fi

echo "[3/4] Installing ferry daemon -> ~/.local/ferry/bin/ferry ..."
mkdir -p "$HOME/.local/ferry/bin" "$HOME/.config/ferry"
tar -xzf "${TMP_DIR}/${DAEMON_PKG}" -C "$TMP_DIR"
install -m 0755 "${TMP_DIR}/ferry" "$HOME/.local/ferry/bin/ferry.new"
mv "$HOME/.local/ferry/bin/ferry.new" "$HOME/.local/ferry/bin/ferry"
xattr -dr com.apple.quarantine "$HOME/.local/ferry/bin/ferry" 2>/dev/null || true

if [ -f "/Library/LaunchDaemons/com.ferry.daemon.plist" ]; then
  if curl -fsS -X POST "http://127.0.0.1:19090/api/restart" >/dev/null 2>&1; then
    echo "      Triggered zero-sudo restart on existing LaunchDaemon."
  else
    echo "      Existing LaunchDaemon detected; run: sudo launchctl kickstart -k system/com.ferry.daemon"
  fi
else
  "$HOME/.local/ferry/bin/ferry" autostart on --data-dir "$HOME/.config/ferry"
  UID_NUM="$(id -u)"
  if launchctl print "gui/${UID_NUM}/com.ferry.daemon" >/dev/null 2>&1; then
    launchctl kickstart -k "gui/${UID_NUM}/com.ferry.daemon"
  else
    launchctl bootstrap "gui/${UID_NUM}" "$HOME/Library/LaunchAgents/com.ferry.daemon.plist"
    launchctl kickstart -k "gui/${UID_NUM}/com.ferry.daemon"
  fi
fi

echo "[4/4] Installing Ferry.app -> /Applications/Ferry.app ..."
tar -xzf "${TMP_DIR}/${DESKTOP_PKG}" -C "$TMP_DIR"
xattr -dr com.apple.quarantine "${TMP_DIR}/Ferry.app" 2>/dev/null || true
APP_DST="/Applications/Ferry.app"
if [ ! -w "/Applications" ]; then
  APP_DST="$HOME/Applications/Ferry.app"
  mkdir -p "$HOME/Applications"
fi
pkill -f "Ferry.app/Contents/MacOS/Ferry" 2>/dev/null || true
rm -rf "$APP_DST"
ditto "${TMP_DIR}/Ferry.app" "$APP_DST"
xattr -dr com.apple.quarantine "$APP_DST" 2>/dev/null || true

"$HOME/.local/ferry/bin/ferry" autostart on --data-dir "$HOME/.config/ferry" >/dev/null 2>&1 || true
UID_NUM="$(id -u)"
if [ -f "$HOME/Library/LaunchAgents/com.ferry.app.plist" ]; then
  launchctl bootout "gui/${UID_NUM}/com.ferry.app" >/dev/null 2>&1 || true
  launchctl bootstrap "gui/${UID_NUM}" "$HOME/Library/LaunchAgents/com.ferry.app.plist" >/dev/null 2>&1 || true
fi

open "$APP_DST"
echo "[OK] Ferry installed cleanly with silent login autostart & zero Gatekeeper prompt!"
