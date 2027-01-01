# Android FFmpeg 6.1.2 构建说明

Android APK 使用 FFmpeg 6.1.2 的 GPLv3 构建（`--enable-gpl --enable-version3`），静态链接 OpenSSL 3.0.15，并动态链接 Android 系统 `libz.so`。

对应源码：

- FFmpeg 6.1.2：<https://ffmpeg.org/releases/ffmpeg-6.1.2.tar.xz>
- OpenSSL 3.0.15：<https://www.openssl.org/source/openssl-3.0.15.tar.gz>

仓库 `android/scripts/build-ffmpeg-android.sh` 固定了上述源码及 SHA-256，并给出完整可复现构建步骤；发布时应同时提供包含 FFmpeg 6.1.2、OpenSSL 3.0.15、构建脚本与许可声明的对应源码包 `bili-dl-ffmpeg-6.1.2-source.tar.xz`。

使用 Android NDK r26b（API 24，arm64-v8a）配置示例：

```sh
./configure \
  --target-os=android --arch=aarch64 --cpu=armv8-a --enable-cross-compile \
  --disable-shared --enable-static --disable-debug --disable-doc --disable-symver \
  --disable-ffplay --disable-ffprobe \
  --enable-gpl --enable-version3 --enable-network --enable-openssl --enable-zlib \
  --extra-cflags="-O2 -fPIC -I<openssl-arm64>/include" \
  --extra-ldflags="-Wl,--gc-sections -L<openssl-arm64>/lib -Wl,-z,max-page-size=16384" \
  --extra-libs="-lssl -lcrypto -ldl"
```

编译产物 `ffmpeg` 可执行文件改名为 `libffmpeg.so` 后放入 `android/app/src/main/jniLibs/arm64-v8a/`。FFmpeg 源码与许可证全文分别见对应源码包及仓库 `licenses/` 目录。