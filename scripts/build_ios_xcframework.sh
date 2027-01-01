#!/bin/bash
set -euo pipefail

export PATH="$HOME/sdk/go1.27.3/go/bin:/usr/local/var/www/bingniao/go/bin:$HOME/go/bin:$PATH"
export TMPDIR="${TMPDIR:-/Volumes/MacSSD/tmp}"
mkdir -p "$TMPDIR"

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
OUT_DIR="$ROOT_DIR/apps/ios/Frameworks"
OUT_XCF="$OUT_DIR/Ferrycore.xcframework"
IOS_TARGET="${IOS_TARGET:-ios}"
IOS_VERSION="${IOS_VERSION:-16.0}"
TAGS="${TAGS:-with_gvisor}"

mkdir -p "$OUT_DIR"
rm -rf "$OUT_XCF"

cd "$ROOT_DIR"
echo "[$(date +%H:%M:%S)] Building Ferrycore.xcframework (target=$IOS_TARGET, iosversion=$IOS_VERSION, tags=$TAGS)..."
gomobile bind -v \
  -target="$IOS_TARGET" \
  -iosversion "$IOS_VERSION" \
  -tags "$TAGS" \
  -ldflags "-s -w" \
  -o "$OUT_XCF" \
  ./mobile/ferrycore

echo "[$(date +%H:%M:%S)] Built $OUT_XCF"
ls -la "$OUT_XCF"
