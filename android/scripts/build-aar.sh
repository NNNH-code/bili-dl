#!/usr/bin/env bash
# Builds the gomobile AAR used by the Android app.
# Requirements: Go 1.23.12 (with Android pidfd patch, applied automatically by
# apply-go-pidfd-patch.sh), Android NDK r26+, Java 17.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
XMOBILE_VERSION="v0.0.0-20250218173827-cd096645fcd3"
BUILD_DIR="${BUILD_DIR:-$ROOT/android/.native-build}"
GOBIN="${GOBIN:-$BUILD_DIR/gobin}"

bash "$ROOT/android/scripts/apply-go-pidfd-patch.sh"

ANDROID_TARGETS="${ANDROID_TARGETS:-android/arm64,android/amd64}"
export PATH="$GOBIN:$PATH"
if ! command -v gomobile >/dev/null 2>&1 || ! command -v gobind >/dev/null 2>&1; then
  mkdir -p "$GOBIN"
  echo "[android-aar] installing gomobile/gobind ($XMOBILE_VERSION)"
  (cd "$ROOT" && GOBIN="$GOBIN" GOWORK=off go install "golang.org/x/mobile/cmd/gomobile@${XMOBILE_VERSION}")
  (cd "$ROOT" && GOBIN="$GOBIN" GOWORK=off go install "golang.org/x/mobile/cmd/gobind@${XMOBILE_VERSION}")
fi

if [ -z "${ANDROID_HOME:-}" ]; then
  echo "ANDROID_HOME is not set" >&2
  exit 1
fi
if [ -z "${ANDROID_NDK_HOME:-}" ]; then
  if [ -d "$ANDROID_HOME/ndk" ]; then
    export ANDROID_NDK_HOME="$(find "$ANDROID_HOME/ndk" -mindepth 1 -maxdepth 1 -type d | sort -V | tail -1)"
  else
    echo "ANDROID_NDK_HOME is not set" >&2
    exit 1
  fi
fi

OUT_DIR="$ROOT/android/app/libs"
mkdir -p "$OUT_DIR" "$ROOT/android/libs"
cd "$ROOT/bilidl/mobile"
echo "[android-aar] gomobile bind ($ANDROID_TARGETS)"
GOWORK=off gomobile bind -target="$ANDROID_TARGETS" -javapkg=com.bilidl -androidapi 24 \
  -o "$OUT_DIR/bilidl.aar" .
cp "$OUT_DIR/bilidl.aar" "$ROOT/android/libs/bilidl.aar"
echo "[android-aar] built $OUT_DIR/bilidl.aar ($(du -h "$OUT_DIR/bilidl.aar" | cut -f1))"
unzip -l "$OUT_DIR/bilidl.aar" | grep -E 'jni/.*/libgojni\.so'
