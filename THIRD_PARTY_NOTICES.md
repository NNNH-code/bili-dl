# 第三方组件与开源许可声明

bili-dl 自身代码采用 MIT License（见 `LICENSE`，Android 内置 `licenses/bili-dl-LICENSE.txt`）。本项目还包含、链接或随安装包分发下列第三方组件；各组件仍适用其自身许可证，MIT License 不替代这些许可证。

## 内置 FFmpeg（Android APK）

- 组件：FFmpeg 6.1.2（`libavcodec` / `libavformat` / `libavutil` / `libavfilter` / `libswresample` / `libswscale` 等）
- 构建选项：`--enable-gpl --enable-version3 --enable-openssl --enable-zlib`（Android arm64-v8a 与 x86_64 静态库，分别打包为 `lib/arm64-v8a/libffmpeg.so` 与 `lib/x86_64/libffmpeg.so`）
- 许可证：**GNU General Public License v3.0 or later（GPL-3.0-or-later）**
- 许可证全文：`licenses/FFmpeg-COPYING.GPLv3.txt`、`licenses/GPL-3.0.txt`
- 对应源码：<https://ffmpeg.org/releases/ffmpeg-6.1.2.tar.xz>
- 完整构建参数与可复现说明：`android/ffmpeg/BUILD.md`
- 分发说明：Android APK 因包含以 GPLv3 构建的 FFmpeg，再分发 APK 时必须遵守 GPLv3（提供对应源码、保留许可证与声明、不得附加额外限制）。本项目仓库公开包含 Android 端 FFmpeg 构建说明；对外发布 APK 时应同时提供 FFmpeg 6.1.2 与 OpenSSL 3.0.15 对应源码及构建脚本（`android/scripts/build-ffmpeg-android.sh` 可复现 arm64-v8a 与 x86_64 两套库），或有效的书面源码获取要约。

FFmpeg 构建同时链接：

- **OpenSSL 3.0.15** — Apache License 2.0，静态链接进 `libffmpeg.so`，见 `licenses/OpenSSL-LICENSE.txt`、`licenses/Apache-2.0.txt`；源码 <https://www.openssl.org/source/openssl-3.0.15.tar.gz>
- **zlib** — zlib License，动态链接 Android 系统 `libz.so`，见 `licenses/zlib-LICENSE.txt`；源码 <https://zlib.net/>

## Go 运行时与依赖（CLI / GUI / Android 桥接）

| 组件 | 版本 | 许可证 | 许可证文件 | 使用端 |
| --- | --- | --- | --- | --- |
| Go 运行时 | 1.23.12（Android 构建应用禁用 pidfd 探测补丁） | BSD-3-Clause | `licenses/go-LICENSE.txt` | CLI / GUI / Android |
| github.com/spf13/cobra | v1.8.1 | Apache-2.0 | `licenses/cobra-LICENSE.txt` | CLI / GUI / Android |
| github.com/spf13/pflag | v1.0.5 | BSD-3-Clause | `licenses/pflag-LICENSE.txt` | CLI / GUI / Android |
| github.com/inconshreveable/mousetrap | v1.1.0 | Apache-2.0 | `licenses/mousetrap-LICENSE.txt` | CLI / GUI / Android |
| github.com/skip2/go-qrcode | da1b6568686e | MIT | `licenses/go-qrcode-LICENSE.txt` | CLI / GUI / Android |
| golang.org/x/sys | v0.0.0-20210218145245-beda7e5e158e | BSD-3-Clause | `licenses/x-sys-LICENSE.txt` | GUI |
| golang.org/x/mobile | cd096645fcd3 | BSD-3-Clause | `licenses/x-mobile-LICENSE.txt` | Android |
| github.com/jchv/go-webview2 | v0.0.0-20260205173254-56598839c808 | MIT | `licenses/go-webview2-LICENSE.txt` | Windows GUI |
| github.com/jchv/go-winloader | v0.0.0-20250406163304-c1995be93bd1 | ISC | `licenses/go-winloader-LICENSE.txt` | Windows GUI |
| Microsoft WebView2Loader SDK（由 go-webview2 内嵌） | 随 go-webview2 提供 | BSD-3-Clause | `licenses/WebView2Loader-LICENSE.txt` | Windows GUI |

## Android 依赖

Android 客户端基于 Kotlin 2.0.21、Jetpack Compose（BOM 2024.06.00）、AndroidX（Core 1.13.1 / Activity Compose 1.9.0 / Lifecycle Runtime KTX 2.8.2 / WorkManager 2.9.1 / Material3）与 ZXing Core 3.5.3，均按其各自许可证分发：AndroidX、Jetpack Compose、Material Components、WorkManager 与 ZXing Core 使用 Apache License 2.0；Kotlin 及 Kotlin Coroutines 使用 Apache License 2.0。许可证全文见 `licenses/Apache-2.0.txt`。

- AndroidX：<https://github.com/androidx/androidx>
- Jetpack Compose：<https://developer.android.com/jetpack/compose>
- WorkManager：<https://developer.android.com/jetpack/androidx/releases/work>
- ZXing Core：<https://github.com/zxing/zxing>
- Kotlin：<https://github.com/JetBrains/kotlin>

## 桌面端外部依赖

Windows、macOS、Linux 桌面端不随程序捆绑 FFmpeg，运行时调用用户自行安装的 `ffmpeg`。用户安装的 FFmpeg 版本及其许可证由该发行版决定。

Windows GUI 使用用户系统已安装的 Microsoft Edge WebView2 Runtime；该运行时不属于本项目分发内容，其许可由 Microsoft 规定。程序内嵌的 WebView2Loader SDK 许可证见 `licenses/WebView2Loader-LICENSE.txt`。

## 许可证全文位置

- `licenses/bili-dl-LICENSE.txt`（项目 MIT License）
- `licenses/go-LICENSE.txt`（Go 运行时 BSD-3-Clause）
- `licenses/GPL-3.0.txt`、`licenses/FFmpeg-COPYING.GPLv3.txt`（FFmpeg GPLv3）
- `licenses/Apache-2.0.txt`、`licenses/OpenSSL-LICENSE.txt`（OpenSSL 与 AndroidX/Kotlin 等 Apache-2.0 组件）
- `licenses/zlib-LICENSE.txt`
- `licenses/go-qrcode-LICENSE.txt`、`licenses/cobra-LICENSE.txt`、`licenses/pflag-LICENSE.txt`、`licenses/mousetrap-LICENSE.txt`
- `licenses/x-mobile-LICENSE.txt`、`licenses/x-sys-LICENSE.txt`
- `licenses/go-webview2-LICENSE.txt`、`licenses/go-winloader-LICENSE.txt`、`licenses/WebView2Loader-LICENSE.txt`

Android 安装包内同时以 `assets/licenses/THIRD_PARTY_NOTICES.md` 与同名许可证文件提供；在「设置 → 关于与更新 → 开源许可与第三方声明」中，点击任一许可证可查看本地保存的完整文本。Windows GUI 自动更新 zip 与全平台整包同样随附 `LICENSE`、`THIRD_PARTY_NOTICES.md` 与 `licenses/` 目录。