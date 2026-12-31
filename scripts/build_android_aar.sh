#!/bin/bash
set -euo pipefail
export PATH="$HOME/sdk/go1.27.3/go/bin:/usr/local/var/www/bingniao/go/bin:$HOME/go/bin:$PATH"
export ANDROID_HOME="/Volumes/MacSSD/Library/Android/sdk"
export ANDROID_NDK_HOME="$ANDROID_HOME/ndk/27.0.12077973"
export JAVA_HOME="/Volumes/MacSSD/Applications/Android Studio.app/Contents/jbr/Contents/Home"
export PATH="$JAVA_HOME/bin:$ANDROID_HOME/platform-tools:$PATH"
export TMPDIR="/Volumes/MacSSD/tmp"

cd /Volumes/MacSSD/data/tools/ferry
echo "[$(date +%H:%M:%S)] Starting gomobile bind android/arm64 (with_gvisor,cmfa)..."
gomobile bind -v -target=android/arm64 -androidapi 24 -tags "with_gvisor,cmfa" -ldflags "-s -w" \
  -o /Volumes/MacSSD/data/tools/ferry/apps/android/app/libs/ferrycore.aar \
  ./mobile/ferrycore
RC=$?
echo "[$(date +%H:%M:%S)] gomobile bind exited with RC=$RC"
echo "$RC" > /Volumes/MacSSD/tmp/ferry_aar.rc
