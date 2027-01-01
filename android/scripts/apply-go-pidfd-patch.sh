#!/usr/bin/env bash
# Applies the Android pidfd disable patch to the Go 1.23.12 standard library.
#
# Android 10 seccomp terminates processes with SIGSYS when pidfd_open (syscall 434)
# is probed from os/exec. Go 1.23.12's ignoreSIGSYS workaround is not sufficient in
# this environment, so checkPidfd() returns an error on Android and os/exec falls
# back to the classic PID path.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
PATCH_FILE="$ROOT/android/scripts/patches/go1.23.12-android-disable-pidfd.patch"
GO_BIN="${GO_BIN:-go}"

if ! command -v "$GO_BIN" >/dev/null 2>&1; then
  echo "[go-pidfd-patch] Go not found: $GO_BIN" >&2
  exit 1
fi

GO_VERSION="$("$GO_BIN" version)"
case "$GO_VERSION" in
  "go version go1.23.12 "*)
    ;;
  *)
    echo "[go-pidfd-patch] This patch targets Go 1.23.12, but found: $GO_VERSION" >&2
    echo "[go-pidfd-patch] Install Go 1.23.12 and ensure it is first in PATH." >&2
    exit 1
    ;;
esac

GOROOT="$("$GO_BIN" env GOROOT)"
TARGET="$GOROOT/src/os/pidfd_linux.go"

if [ ! -f "$TARGET" ]; then
  echo "[go-pidfd-patch] missing Go standard library file: $TARGET" >&2
  exit 1
fi

if grep -q 'pidfd disabled on android' "$TARGET"; then
  echo "[go-pidfd-patch] Go stdlib already patched (Android pidfd disabled)"
  exit 0
fi

if ! command -v patch >/dev/null 2>&1; then
  echo "[go-pidfd-patch] 'patch' command is required to apply $PATCH_FILE" >&2
  exit 1
fi

echo "[go-pidfd-patch] applying Android pidfd patch to $GOROOT"
patch -p1 --batch --forward -d "$GOROOT" < "$PATCH_FILE"

if ! grep -q 'pidfd disabled on android' "$TARGET"; then
  echo "[go-pidfd-patch] patch verification failed for $TARGET" >&2
  exit 1
fi

echo "[go-pidfd-patch] patched $TARGET"