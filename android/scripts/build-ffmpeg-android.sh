#!/usr/bin/env bash
# Builds full FFmpeg for Android (arm64-v8a and x86_64) with network + HTTPS
# via OpenSSL and installs them as:
#   app/src/main/jniLibs/arm64-v8a/libffmpeg.so
#   app/src/main/jniLibs/x86_64/libffmpeg.so
#
# Requirements: curl, tar, make, perl, same host C toolchain; Android NDK r26+.
# Env:
#   ANDROID_NDK_HOME / ANDROID_NDK_ROOT  path to NDK (falls back to $ANDROID_HOME/ndk/*)
#   BUILD_DIR                            build/cache directory (default android/.native-build)
#   JOBS                                 parallel make jobs (default nproc)
#   FORCE_REBUILD=1                      ignore cached marker and rebuild
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
BUILD_DIR="${BUILD_DIR:-$ROOT/android/.native-build}"
JOBS="${JOBS:-$(nproc)}"
MIRROR="https://v4.gh-proxy.org/"
OPENSSL_VERSION="3.0.15"
OPENSSL_SHA256="23c666d0edf20f14249b3d8f0368acaee9ab585b09e1de82107c66e1f3ec9533"
OPENSSL_URL="${MIRROR}https://github.com/openssl/openssl/releases/download/openssl-${OPENSSL_VERSION}/openssl-${OPENSSL_VERSION}.tar.gz"
FFMPEG_TAG="n6.1.2"
FFMPEG_SHA256="9cbefd67b7e4fffde3846699ec03324b7ef789a81c2e9b1059e93719b5b8d189"
FFMPEG_URL="${MIRROR}https://github.com/FFmpeg/FFmpeg/archive/refs/tags/${FFMPEG_TAG}.tar.gz"
ANDROID_API=24

NDK="${ANDROID_NDK_HOME:-${ANDROID_NDK_ROOT:-}}"
if [ -z "$NDK" ] && [ -n "${ANDROID_HOME:-}" ] && [ -d "$ANDROID_HOME/ndk" ]; then
  NDK="$(find "$ANDROID_HOME/ndk" -mindepth 1 -maxdepth 1 -type d | sort -V | tail -1)"
fi
if [ -z "$NDK" ] || [ ! -d "$NDK" ]; then
  echo "Android NDK not found. Set ANDROID_NDK_HOME or install an NDK under ANDROID_HOME/ndk." >&2
  exit 1
fi

TOOLCHAIN="$NDK/toolchains/llvm/prebuilt/linux-x86_64"
CROSS="$TOOLCHAIN/bin"
DL="$BUILD_DIR/dl"
SRC="$BUILD_DIR/src"
mkdir -p "$DL" "$SRC"

download() {
  local url="$1" dest="$2" sha="$3"
  if [ -f "$dest" ] && echo "$sha  $dest" | sha256sum -c --status; then
    return 0
  fi
  echo "[android-ffmpeg] downloading $url"
  curl -fL --retry 3 --retry-delay 2 -o "$dest.part" "$url"
  echo "$sha  $dest.part" | sha256sum -c -
  mv "$dest.part" "$dest"
}

OPENSSL_TAR="$DL/openssl-${OPENSSL_VERSION}.tar.gz"
FFMPEG_TAR="$DL/ffmpeg-${FFMPEG_TAG}.tar.gz"
download "$OPENSSL_URL" "$OPENSSL_TAR" "$OPENSSL_SHA256"
download "$FFMPEG_URL" "$FFMPEG_TAR" "$FFMPEG_SHA256"

FFMPEG_SRC="$SRC/FFmpeg-${FFMPEG_TAG}"
if [ ! -d "$FFMPEG_SRC" ]; then
  tar -xzf "$FFMPEG_TAR" -C "$SRC"
fi

build_abi() {
  local abi="$1"
  local ffmpeg_arch="$2"
  local ffmpeg_cpu="$3"
  local clang_prefix="$4"
  local openssl_target="$5"
  local ldflags_extra="$6"

  local out_dir="$ROOT/android/app/src/main/jniLibs/$abi"
  local out_lib="$out_dir/libffmpeg.so"
  local marker="$BUILD_DIR/full-ffmpeg-$abi.done"

  if [ -f "$marker" ] && [ -f "$out_lib" ] && [ "${FORCE_REBUILD:-0}" != "1" ]; then
    echo "[android-ffmpeg] cached full FFmpeg found: $out_lib"
    return 0
  fi

  local cc="$CROSS/${clang_prefix}${ANDROID_API}-clang"
  if [ ! -x "$cc" ]; then
    echo "NDK clang not found: $cc" >&2
    exit 1
  fi

  mkdir -p "$out_dir" "$BUILD_DIR"

  # ---------- OpenSSL (static, HTTPS/TLS for FFmpeg) ----------
  # OpenSSL builds in-tree, so each ABI gets its own extracted source tree.
  local openssl_src="$SRC/openssl-${OPENSSL_VERSION}-${abi}"
  local openssl_prefix="$BUILD_DIR/openssl-out/$abi"
  if [ ! -d "$openssl_src" ] || [ -z "$(ls -A "$openssl_src" 2>/dev/null)" ]; then
    mkdir -p "$openssl_src"
    tar -xzf "$OPENSSL_TAR" --strip-components=1 -C "$openssl_src"
  fi
  if [ ! -f "$openssl_prefix/lib/libssl.a" ] || [ ! -f "$openssl_prefix/lib/libcrypto.a" ]; then
    echo "[android-ffmpeg] building OpenSSL ${OPENSSL_VERSION} for $abi"
    (
      cd "$openssl_src"
      export ANDROID_NDK_ROOT="$NDK"
      export PATH="$CROSS:$PATH"
      ./Configure "$openssl_target" -D__ANDROID_API__="$ANDROID_API" no-shared no-tests \
        --prefix="$openssl_prefix" --openssldir=/system/etc/ssl > "$BUILD_DIR/openssl-configure-$abi.log" 2>&1
      make -j"$JOBS" > "$BUILD_DIR/openssl-make-$abi.log" 2>&1
      make install_sw > "$BUILD_DIR/openssl-install-$abi.log" 2>&1
    )
  fi

  # ---------- FFmpeg (full default components + OpenSSL + network) ----------
  local ffmpeg_build="$BUILD_DIR/ffmpeg-build-$abi"
  mkdir -p "$ffmpeg_build"
  if [ ! -f "$ffmpeg_build/config.h" ]; then
    local configure_extra=()
    if [ "$ffmpeg_arch" = "x86_64" ]; then
      configure_extra+=(--disable-x86asm)
    fi
    echo "[android-ffmpeg] configuring FFmpeg ${FFMPEG_TAG} for $abi (full, network, openssl)"
    (
      cd "$ffmpeg_build"
      "$FFMPEG_SRC/configure" \
        --prefix="$BUILD_DIR/ffmpeg-out/$abi" \
        --target-os=android --arch="$ffmpeg_arch" --cpu="$ffmpeg_cpu" --enable-cross-compile \
        --cc="$cc" --cxx="${cc}++" \
        --ar="$CROSS/llvm-ar" --ranlib="$CROSS/llvm-ranlib" \
        --nm="$CROSS/llvm-nm" --strip="$CROSS/llvm-strip" \
        --sysroot="$TOOLCHAIN/sysroot" \
        --disable-shared --enable-static \
        --disable-debug --disable-doc --disable-symver \
        --disable-ffplay --disable-ffprobe \
        "${configure_extra[@]}" \
        --enable-gpl --enable-version3 --enable-network --enable-openssl --enable-zlib \
        --extra-cflags="-O2 -fPIC -I$openssl_prefix/include" \
        --extra-ldflags="-Wl,--gc-sections -L$openssl_prefix/lib $ldflags_extra" \
        --extra-libs="-lssl -lcrypto -ldl" \
        > "$BUILD_DIR/ffmpeg-configure-$abi.log" 2>&1
    )
  fi
  echo "[android-ffmpeg] building FFmpeg for $abi (jobs=$JOBS)"
  make -C "$ffmpeg_build" -j"$JOBS" > "$BUILD_DIR/ffmpeg-make-$abi.log" 2>&1
  install -m 755 "$ffmpeg_build/ffmpeg" "$out_lib"
  if [ -x "$CROSS/llvm-strip" ]; then
    "$CROSS/llvm-strip" --strip-unneeded "$out_lib" || true
  fi
  touch "$marker"
  echo "[android-ffmpeg] installed full FFmpeg: $out_lib ($(du -h "$out_lib" | cut -f1))"
  "$out_lib" -version 2>/dev/null | head -2 || true
}

build_abi arm64-v8a aarch64 armv8-a aarch64-linux-android android-arm64 "-Wl,-z,max-page-size=16384"
build_abi x86_64 x86_64 x86-64 x86_64-linux-android android-x86_64 ""