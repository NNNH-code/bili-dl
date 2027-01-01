# bili-dl 发布流程、配置与维护指南

本文档面向维护者，覆盖版本发布、签名与凭证配置、更新清单、公告、本地与自动构建、发布后验证、回滚、日常维护和故障排查。

> 本文档只定义流程与配置，不会自动执行推送、打标签、部署或上传 Release。任何 `git push`、`git tag` 推送、Release 上传都由维护者明确决定后手动执行。

## 1. 仓库与产物约定

- 仓库：`NNNH-code/bili-dl`，主分支 `main`。
- Git 对象格式为 **SHA-256**（`git rev-parse --show-object-format` 必须返回 `sha256`），不要迁移为 SHA-1 仓库。
- 版本号遵循 `X.Y.Z`；预发布版本使用 `X.Y.Z-<后缀>`（例如 `0.1.0-beta.1`），对应标签带 `v` 前缀（`v0.1.0-beta.1`）。
- GitHub Release 标准资产文件名必须保持稳定，不能随意改名（更新清单和客户端都按这些名字匹配）：

| 文件名 | 用途 | 是否列入自动更新清单 |
|---|---|---|
| `bilidl-windows-amd64.exe` | Windows x64 CLI | 是 |
| `bilidl-linux-amd64` | Linux x64 CLI | 是 |
| `bilidl-darwin-amd64` | macOS x64 CLI | 是 |
| `bilidl-darwin-arm64` | macOS arm64 CLI | 是 |
| `bilidl-gui-windows-amd64.exe` | Windows GUI 主程序 | 是 |
| `bilidl-gui-windows-amd64.zip` | Windows GUI 自动更新包（内含 `bilidl-gui.exe` 与 `bilidl.exe`） | 是 |
| `bilidl-android-arm64.apk` | Android arm64-v8a APK | 是 |
| `bilidl-android-x86_64.apk` | Android x86_64 APK | 是 |
| `update-manifest.json` | 已签名更新清单 | 不作为清单内资产 |
| `update-manifest.sig` | 更新清单 Ed25519 分离签名 | 不作为清单内资产 |
| `SHA256SUMS.txt` | 发布资产 SHA-256 列表 | 否 |
| `bili-dl-licenses.zip` | 许可证合集 | 否 |
| `bili-dl-ffmpeg-6.1.2-source.tar.xz` | APK 内置 FFmpeg 的 GPLv3 对应源码 | 否 |

另外可按需提供 `bili-dl-all-platforms.zip`（全平台整包）、`bili-dl-<版本>-source.zip`（源码快照）和 `bili-dl-<版本>.bundle`（Git bundle），这些都不参与自动更新清单。

## 2. 客户端更新与公告机制

发布前需要理解客户端实际如何读取发布信息，避免上传了文件但客户端无法更新。

### 2.1 更新检查地址与校验

- 更新清单和签名默认从镜像获取：
  - `https://v4.gh-proxy.org/https://github.com/NNNH-code/bili-dl/releases/latest/download/update-manifest.json`
  - `https://v4.gh-proxy.org/https://github.com/NNNH-code/bili-dl/releases/latest/download/update-manifest.sig`
- 客户端先验证 `update-manifest.sig` 对 `update-manifest.json` 原始字节的 Ed25519 签名，再信任其中的版本、标志、下载地址和 SHA-256；签名公钥内置在 `bilidl/core/update_manifest.go` 的 `UpdateManifestPublicKeyB64`。
- 清单校验还会检查：`schema == 1`、版本号与 tag 一致、预发布版本不会被稳定版客户端接受、资产文件名合法且不重复、资产 URL 必须是 `https://github.com/NNNH-code/bili-dl/releases/download/<tag>/<asset>` 形式、SHA-256 为 64 位十六进制、单资产不超过 512 MiB。
- 发布页地址 `html_url` 不套镜像，客户端「打开发布页」直接使用 `https://github.com/...`；资产下载直链默认套镜像。
- `BILIDL_GITHUB_DIRECT=1`（或 `true` / `yes`）只影响更新清单和更新资产请求，使其直连 GitHub；桌面端公告 URL 是独立常量，不读取该环境变量。
- GitHub Release 的 `latest` 指向最近的非草稿、非预发布正式 Release；预发布版本不要依赖 `latest` 推送给稳定用户。

### 2.2 更新标志（以签名清单字段为准）

生成清单时通过 `sign-update-manifest` 参数写入下列字段；字段都在签名保护范围内，不能靠发布说明或镜像临时伪造。

| 参数 | 清单字段 | 效果 |
|---|---|---|
| 无 | 无 | 普通更新。CLI 交互式启动检查可取消；非交互式只打印提示；Windows GUI / Android 可自动下载、校验、安装 |
| `-force` | `force_update: true` | 强制更新。CLI 不可取消；GUI / Android 弹窗不可关闭、不可取消，必须先更新 |
| `-manual` | `manual_update: true` | 手动更新。客户端不自动替换，打开镜像直链或提示手动下载安装/覆盖；仍支持 SHA-256 校验 |
| `-prerelease` | `prerelease: true` | 预发布标记。稳定版客户端跳过；标签本身含 `-` 时也会被视为预发布 |

注意：

- 不要同时使用 `-force` 与 `-manual`，除非明确接受「强制但只能手动安装」的组合行为；通常二选一。
- 现行客户端只读取签名清单中的 `force_update` / `manual_update` 字段。README 中提到的 HTML 注释标记不再作为发布开关，旧标记仅保留兼容清理逻辑；发布时请使用 `-force` / `-manual`。
- `-force` 只有在客户端检测到更高版本（`HasUpdate == true`）时才生效，单独把同版本清单标为强制更新不会触发更新。

### 2.3 三端更新行为

- **CLI**：除 `version`、`update`、`help`、`completion`、`--help`、`--version`、`--progress-json`、`--stop-file`、`--no-update-check` 或无参数调用外，每次命令启动都会自动检查更新；设置 `BILIDL_NO_UPDATE_CHECK=1` 可跳过启动检查。普通更新在交互终端询问 `[y/N]`，在管道/脚本等非交互环境只输出提示；强制更新直接退出并返回非零状态码；发现手动更新/无法自动替换时打印镜像直链。独立命令：`bilidl update`、`bilidl update --install`、`bilidl update verify <文件> [--sha256 <值>]`。
- **Windows GUI**：检查更新后优先选择 `bilidl-gui-windows-amd64.zip` 自动下载、校验 SHA-256、解压到暂存目录；Windows x64 下通过 PowerShell 辅助脚本先写 `.pending` 再替换并重启，失败时保留 `.bak-update` 并写入 `update-apply-failed.txt`，下次启动提示失败原因。macOS/Linux GUI 没有自动替换，使用镜像直链手动下载替换。手动更新标记或缺少可用 zip 时同样回退镜像直链。
- **Android**：下载 APK 到缓存目录并校验 SHA-256，校验通过后通过 `FileProvider` 调起系统安装器；优先按设备主 ABI 选择 `bilidl-android-arm64.apk` 或 `bilidl-android-x86_64.apk`（`Build.SUPPORTED_ABIS` 含 `x86_64` 时选 x86_64，否则选 arm64；缺失时回退另一架构）。需要用户授予「安装未知应用」权限。APK 必须满足：`versionCode` 严格递增、签名证书与已安装版本一致、包名仍为 `com.bilidl.app`。手动更新、缺少有效摘要或无法自动下载时打开镜像直链由用户手动安装。系统安装器无法实现完全静默安装。

### 2.4 公告接口与行为

- 桌面端公告：仓库 `main` 分支的 `announcement.md`，客户端默认地址：
  `https://v4.gh-proxy.org/https://raw.githubusercontent.com/NNNH-code/bili-dl/refs/heads/main/announcement.md`
- Android 公告：仓库 `main` 分支的 `announcement-android.md`，客户端默认地址：
  `https://v4.gh-proxy.org/https://raw.githubusercontent.com/NNNH-code/bili-dl/refs/heads/main/announcement-android.md`
- 桌面 GUI 与 Android 每次启动都会拉取一次公告，支持 Markdown 渲染；内容为空或请求失败时忽略本次公告。
- 客户端记录公告原始响应字节的 SHA-256；用户点击「有新公告前不再提示」后保存 `dismissed_sha256`，后续启动内容摘要相同则不再弹出，摘要变化（哪怕只改一个空白字符）会再次弹出。
- 公告通过提交到 `main` 分支生效，不需要发新版；实际可见时间受 GitHub 与镜像缓存影响。
- 公告没有独立的加密签名，只依赖 HTTPS 与仓库写权限保护；不要通过公告发布密钥、用户隐私或机密信息。修改公告 URL 需要同步修改 `bilidl/core/announcement.go` 及对应测试。

## 3. 一次性环境与密钥配置

### 3.1 本地工具链

建议版本（与当前 CI 保持一致）：

| 组件 | 版本/要求 |
|---|---|
| Go | 1.23.12（必须；`build-aar.sh` 自动应用禁用 Android pidfd 探测的补丁） |
| Node.js | 20+（仅用于 `node --check` 检查前端脚本） |
| JDK | 17 |
| Android SDK | Platform 34、Build-Tools 34.0.0 |
| Android NDK | 26.2.11394342（r26b） |
| Gradle | 8.9（CI 使用，也可使用仓库 wrapper） |
| 系统依赖 | `ffmpeg`（运行/测试）、`patch`（Android AAR 构建）、`zip`、`xz`、`curl`、`git`（支持 SHA-256） |

本地 Android 构建前设置：

```bash
export JAVA_HOME=<JDK17 路径>
export ANDROID_HOME=<Android SDK 路径>
export ANDROID_NDK_HOME=$ANDROID_HOME/ndk/26.2.11394342
export PATH=/path/to/go/bin:$JAVA_HOME/bin:$ANDROID_HOME/build-tools/34.0.0:$PATH
```

检查仓库格式：

```bash
git rev-parse --show-object-format   # 应输出 sha256
```

### 3.2 GitHub Secrets（仅在决定使用 GitHub Actions 时配置）

在仓库 `Settings → Secrets and variables → Actions` 配置：

| Secret | 必需性 | 说明 |
|---|---|---|
| `ANDROID_KEYSTORE_BASE64` | 发布必需 | release keystore JKS 文件的 base64（单行） |
| `ANDROID_KEYSTORE_PASSWORD` | 发布必需 | keystore 密码 |
| `ANDROID_KEY_ALIAS` | 可选 | 密钥别名，缺省 `bilidl` |
| `ANDROID_KEY_PASSWORD` | 可选 | 密钥密码，缺省与 keystore 密码相同 |
| `UPDATE_SIGNING_KEY` | 发布必需 | Ed25519 私钥 seed 的 base64（32 字节），可带 `UPDATE_SIGNING_KEY=` 前缀 |

CI 行为：

- 普通 PR 且未配置 keystore secret 时使用 debug 签名，仅用于构建校验；非 PR 的 tag/main 发布缺少 `ANDROID_KEYSTORE_BASE64` 或 `ANDROID_KEYSTORE_PASSWORD` 会失败。
- 只有 `v*` tag 才执行更新清单签名；缺少 `UPDATE_SIGNING_KEY` 会失败，不会发布未签名清单。
- `GITHUB_TOKEN` 由 Actions 自动提供，仅在 `release` job 声明 `contents: write` 权限；其余 job 默认只读。

### 3.3 Android release keystore

生成并保存到 `android/keystore/bili-dl-release.jks`（目录已被 `.gitignore` 忽略）：

```bash
mkdir -p android/keystore
keytool -genkeypair -v \
  -keystore android/keystore/bili-dl-release.jks \
  -alias bilidl \
  -keyalg RSA -keysize 4096 -validity 10000 \
  -storepass '<STORE_PASSWORD>' \
  -keypass '<STORE_PASSWORD>' \
  -dname "CN=NNNH-code, OU=bili-dl, O=bili-dl, C=CN"
```

在 `android/keystore.properties`（同样被忽略，路径相对于 `android/`）写入：

```properties
storeFile=keystore/bili-dl-release.jks
storePassword=<STORE_PASSWORD>
keyAlias=bilidl
keyPassword=<KEY_PASSWORD>
```

生成 `ANDROID_KEYSTORE_BASE64`：

```bash
# Linux
base64 -w0 android/keystore/bili-dl-release.jks
# macOS
base64 -i android/keystore/bili-dl-release.jks | tr -d '\n'
```

```powershell
# Windows PowerShell
[Convert]::ToBase64String([IO.File]::ReadAllBytes('android\keystore\bili-dl-release.jks'))
```

核对证书：

```bash
keytool -list -v -keystore android/keystore/bili-dl-release.jks -alias bilidl | grep -A2 'SHA256'
apksigner verify --print-certs android/app/build/outputs/apk/release/app-release.apk
apksigner verify --print-certs dist/bilidl-android-arm64.apk
apksigner verify --print-certs dist/bilidl-android-x86_64.apk
```

当前正式证书主体为 `CN=NNNH-code, OU=bili-dl, O=bili-dl, C=CN`，SHA-256 指纹为 `e0847a9282f5c42439d23cae34b7f67187c517417767b3fd86c809fff8f8a8ad`。签名私钥和密码必须离线备份；丢失后无法让已安装旧版的用户直接覆盖升级，只能换包名或让用户卸载后重装。不要提交 `android/keystore/`、`android/keystore.properties` 或任何包含它们的压缩包。

### 3.4 更新清单 Ed25519 密钥

- `UPDATE_SIGNING_KEY` 是 **32 字节 Ed25519 seed 的 base64**；密钥文件推荐格式为单独一行 `UPDATE_SIGNING_KEY=<base64>`，权限设为 600。
- 当前内置公钥：`WIhU3HsUXIyT3C2C2CuHqgJr9GIujKiZpocfCWN6jMs=`（位于 `bilidl/core/update_manifest.go` 的 `UpdateManifestPublicKeyB64`）。
- 私钥只保存在 GitHub Secrets 与仓库外离线备份中，**严禁**提交到仓库、源码 zip、bundle、日志或 Release 资产。
- 需要生成新密钥对时可使用临时 Go 程序（生成结果只打印到终端，注意清理终端记录/临时文件）：

```go
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
)

func main() {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	fmt.Println("UPDATE_SIGNING_KEY=" + base64.StdEncoding.EncodeToString(priv.Seed()))
	fmt.Println("UpdateManifestPublicKeyB64=" + base64.StdEncoding.EncodeToString(pub))
}
```

- **轮换密钥**：旧客户端内置旧公钥，直接换公钥会导致旧客户端拒绝所有新清单。正确顺序是先保留旧私钥发布一个桥接版本，把新公钥嵌入客户端并内置新私钥签名的清单；确认目标版本覆盖后再停止使用旧私钥。当前版本（0.0.10）仍使用 `WIhU3HsU...` 对应密钥，不要直接替换。

### 3.5 仓库地址与镜像配置

当前常量位于：

- `bilidl/core/update.go`：`updateRepo = "NNNH-code/bili-dl"`、`GitHubMirror = "https://v4.gh-proxy.org/"`
- `bilidl/core/update_manifest.go`：清单/sig URL 与公钥
- `bilidl/core/announcement.go`：`AnnouncementURL`、`AnnouncementAndroidURL`
- `android/app/src/main/java/com/bilidl/app/UpdateSupport.kt`：Android 更新 URL/重定向 HTTPS 白名单与仓库路径检查
- 相关测试：`bilidl/core/mirror_test.go`、`bilidl/core/announcement_test.go`、`bilidl/core/update_test.go`

如果要更换仓库 owner/name、镜像域名或改用自建发布地址，需要同时修改以上常量、签名校验路径规则、Android 白名单、测试与文档；否则客户端会拒绝清单/资产 URL 或无法连接。更新清单默认只接受 `https://github.com/NNNH-code/bili-dl/releases/download/<tag>/<asset>` 形式，`sign-update-manifest -base-url` 不能绕开客户端这项校验。

## 4. 版本号修改清单

每次发版前统一修改以下位置（`0.0.10` 替换为新版本号，`versionCode` 每次发版至少 +1）：

| 文件 | 位置/字段 |
|---|---|
| `Makefile` | `VERSION ?= 0.0.10` |
| `bilidl/Makefile` | `VERSION ?= 0.0.10` |
| `bilidl-gui/Makefile` | `VERSION ?= 0.0.10` |
| `bilidl/main.go` | `var version = "0.0.10"` |
| `bilidl/core/main.go` | `version = "0.0.10"` |
| `bilidl/mobile/mobile.go` | `const mobileVersion = "0.0.10"` |
| `bilidl-gui/main.go` | `var version = "0.0.10"` |
| `android/app/build.gradle.kts` | `versionCode`（整数递增）与 `versionName = "0.0.10"` |
| `android/app/src/main/java/com/bilidl/app/BilidlApi.kt` | fallback `version = text("version").ifBlank { "0.0.10" }` |
| `.github/workflows/ci.yml` | 非 tag 构建的两个 `value=0.0.10-dev`（`build-cli`、`build-gui`） |
| 文档/示例 | `.github/RELEASE.md` 等示例中的旧版本号 |

检查是否有遗漏：

```bash
grep -R "0\.0\.8" -n --exclude-dir=.git --exclude-dir=build --exclude-dir=dist --exclude-dir=.gradle .
```

约定：

- 稳定版版本与 tag 必须一致：`0.0.10` ↔ `v0.0.10`；预发布 `1.0.0-beta.1` ↔ `v1.0.0-beta.1`。
- 已发布的 tag 不复用、不强制移动；需要修复时发布更高版本。
- Android `versionCode` 必须严格递增，否则系统安装器可能拒绝升级。

## 5. 本地发布前验证与构建（不推送）

以下命令均在仓库根目录执行，只产生本地文件。

### 5.1 代码质量与测试

```bash
export PATH=/path/to/go/bin:$PATH

# 格式与静态检查
files="$(gofmt -l bilidl bilidl-gui)"
test -z "$files" || { echo "$files"; exit 1; }
(cd bilidl && go vet ./...)
(cd bilidl/mobile && go vet ./...)
(cd bilidl-gui && go vet ./...)

# 单元测试
(cd bilidl && go test -count=1 ./...)
(cd bilidl/mobile && go test -short -count=1 ./...)
(cd bilidl-gui && go test -count=1 ./...)
node --check bilidl-gui/web/app.js
git diff --check
```

可选：`make check`（会运行部分核心测试和前端语法检查）。

### 5.2 本地构建 CLI 与 GUI

将 `<VERSION>` 替换为不带 `v` 的版本号：

```bash
VERSION=0.0.10
REL=release
mkdir -p "$REL"

# CLI：四个平台
(cd bilidl && \
  CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o "../$REL/bilidl-windows-amd64.exe" . && \
  CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o "../$REL/bilidl-linux-amd64" . && \
  CGO_ENABLED=0 GOOS=darwin  GOARCH=amd64 go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o "../$REL/bilidl-darwin-amd64" . && \
  CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o "../$REL/bilidl-darwin-arm64" .)

# GUI：Windows 使用 -H=windowsgui；Linux/macOS 为浏览器界面版本
(cd bilidl-gui && \
  CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H=windowsgui -X main.version=$VERSION" -o "../$REL/bilidl-gui-windows-amd64.exe" . && \
  CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o "../$REL/bilidl-gui-linux-amd64" . && \
  CGO_ENABLED=0 GOOS=darwin  GOARCH=amd64 go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o "../$REL/bilidl-gui-darwin-amd64" . && \
  CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o "../$REL/bilidl-gui-darwin-arm64" .)
```

打包 Windows GUI 自动更新 zip（**根目录必须直接是这些文件**，供自动更新解压使用）：

```bash
GUIWIN=$(mktemp -d)
mkdir -p "$GUIWIN/licenses"
cp "$REL/bilidl-gui-windows-amd64.exe" "$GUIWIN/bilidl-gui.exe"
cp "$REL/bilidl-windows-amd64.exe" "$GUIWIN/bilidl.exe"
cp README.md "$GUIWIN/README.md"
cp bilidl/README.md "$GUIWIN/README-CLI.md"
cp bilidl-gui/README.md "$GUIWIN/README-GUI.md"
cp LICENSE THIRD_PARTY_NOTICES.md "$GUIWIN/"
cp licenses/* "$GUIWIN/licenses/"
(cd "$GUIWIN" && zip -q -r -X "$OLDPWD/$REL/bilidl-gui-windows-amd64.zip" .)
rm -rf "$GUIWIN"
```

### 5.3 Android 本地构建

首次构建 FFmpeg 会通过镜像下载 OpenSSL 3.0.15 与 FFmpeg n6.1.2 源码并校验固定 SHA-256，产物缓存在 `android/.native-build`（已忽略）。脚本与校验值在 `android/scripts/build-ffmpeg-android.sh`。

```bash
export JAVA_HOME=<JDK17 路径>
export ANDROID_HOME=<Android SDK 路径>
export ANDROID_NDK_HOME=$ANDROID_HOME/ndk/26.2.11394342
export PATH=/path/to/go/bin:$JAVA_HOME/bin:$PATH

# 1) 完整 FFmpeg（含 HTTPS）+ 2) Go mobile AAR
bash android/scripts/build-ffmpeg-android.sh
bash android/scripts/build-aar.sh
```

`build-aar.sh` 会先调用 `android/scripts/apply-go-pidfd-patch.sh`：校验当前 `go` 为 1.23.12，并把 `android/scripts/patches/go1.23.12-android-disable-pidfd.patch` 应用到 Go 标准库 `os/pidfd_linux.go`，让 Android 上的 `os/exec` 不探测 `pidfd_open` 而直接回退到普通 PID 路径。官方 Go 1.23.12 的 `ignoreSIGSYS` 方案在 Android 10 模拟器实测仍会触发 SIGSYS 闪退，因此该补丁是构建可发布 Android APK 的必要条件。需要 `patch` 命令；若系统 Go 目录不可写，请用有写权限的 Go 1.23.12 或手动将补丁应用到 `$(go env GOROOT)`。`build-aar.sh` 默认同时打包 arm64-v8a 与 x86_64 的 `libgojni.so`，`build-ffmpeg-android.sh` 默认同时生成两者的 `libffmpeg.so`。

```bash

# 3) 确保 android/keystore.properties 已配置 release keystore
cd android
gradle --no-daemon :app:testReleaseUnitTest :app:assembleRelease -PtargetAbi=arm64-v8a
cd ..
aapt dump badging android/app/build/outputs/apk/release/app-release.apk | grep -E 'package:|MANAGE_EXTERNAL_STORAGE'
apksigner verify --print-certs android/app/build/outputs/apk/release/app-release.apk
cp android/app/build/outputs/apk/release/app-release.apk "$REL/bilidl-android-arm64.apk"

cd android
gradle --no-daemon clean :app:assembleRelease -PtargetAbi=x86_64
cd ..
apksigner verify --print-certs android/app/build/outputs/apk/release/app-release.apk
cp android/app/build/outputs/apk/release/app-release.apk "$REL/bilidl-android-x86_64.apk"
```

注意：`android/app/build.gradle.kts` 在缺少 `android/keystore.properties` 时会回退 debug 签名，本地调试可以，**发布 APK 绝不能是 debug 签名**。发布前用 `apksigner verify --print-certs` 分别确认两份 APK 主体为 `CN=NNNH-code`；两份 APK 的 `versionCode` 相同，但原生库只包含各自的 ABI（arm64-v8a / x86_64）。

### 5.4 发布目录与附带材料

典型 `release/` 目录应包含第 1 节列出的 8 个标准资产、`bili-dl-licenses.zip`、`bili-dl-ffmpeg-6.1.2-source.tar.xz`、`SHA256SUMS.txt`、`update-manifest.json`、`update-manifest.sig`。

- `bili-dl-licenses.zip`：由 `licenses/` 打包，必须与当前依赖许可证同步。
- `bili-dl-ffmpeg-6.1.2-source.tar.xz`：GPLv3 对应源码，包含 FFmpeg 6.1.2 源码、静态链接的 OpenSSL 3.0.15 源码，以及 `android/scripts/build-ffmpeg-android.sh`、`android/ffmpeg/BUILD.md`、`LICENSE`、`THIRD_PARTY_NOTICES.md`。
- 可选整包/源码包：`bili-dl-all-platforms.zip`、`bili-dl-<版本>-source.zip`、`bili-dl-<版本>.bundle`，不进入更新清单。

生成发布资产校验：

```bash
(cd "$REL" && sha256sum \
  bilidl-windows-amd64.exe \
  bilidl-linux-amd64 \
  bilidl-darwin-amd64 \
  bilidl-darwin-arm64 \
  bilidl-gui-windows-amd64.exe \
  bilidl-gui-windows-amd64.zip \
  bilidl-android-arm64.apk \
  bilidl-android-x86_64.apk \
  bili-dl-licenses.zip \
  bili-dl-ffmpeg-6.1.2-source.tar.xz > SHA256SUMS.txt && sha256sum -c SHA256SUMS.txt)
```

### 5.5 生成并签署更新清单

写好发布说明 `release-notes.md`（Markdown；可带 `force_update` / `manual_update` / `prerelease` 对应说明，但实际开关由参数决定）。在确认 `release/` 内所有文件**不再改动**后执行：

```bash
# 推荐直接读取仓库外私钥文件；不要把密钥写进 shell 历史
# 私钥文件内容形如：UPDATE_SIGNING_KEY=<base64 Ed25519 seed>
cd bilidl
go run ./cmd/sign-update-manifest \
  -dir ../release \
  -version 0.0.10 \
  -tag v0.0.10 \
  -release-name "bili-dl v0.0.10" \
  -notes-file ../release-notes.md \
  -key-file ../path/to/update-signing-key.txt

# 或通过环境变量：
# export UPDATE_SIGNING_KEY='<base64 Ed25519 seed>'
# go run ./cmd/sign-update-manifest -dir ../release -version 0.0.10 -notes-file ../release-notes.md
```

常用可选参数：

- `-force`：写入 `force_update: true`。
- `-manual`：写入 `manual_update: true`。
- `-prerelease`：写入 `prerelease: true`（tag 含 `-` 时也应加；CI 会自动加）。
- `-tag` / `-release-name` / `-html-url` / `-base-url` / `-published-at`：覆盖默认值。
- `-assets a,b,...`：自定义清单资产列表；默认只接受第 1 节 8 个标准文件，缺任一个会报错。

清单生成规则与注意事项：

- 工具会重新计算每个文件的 size 与 SHA-256；**签名后再改动任何发布文件都必须重新生成并重新签名**。
- 默认资产列表必须齐全；`bili-dl-all-platforms.zip`、源码包、许可证 zip、FFmpeg 源码不要塞进自动更新清单。
- 签名产物为 `release/update-manifest.json` 与 `release/update-manifest.sig`；二者总是成对更新，不可只替换一个。
- 清单中的 `html_url` 保持原始 GitHub Release 页面（不套镜像）；资产 URL 使用 `https://github.com/.../releases/download/<tag>/<file>`，客户端会自动套镜像。

离线验签（使用客户端内置公钥，防止签错密钥）：

```bash
cat > /tmp/verify-update-manifest.go <<'EOF'
package main

import (
	"encoding/base64"
	"fmt"
	"os"

	"github.com/NNNH-code/bili-dl/bilidl/updatesign"
)

func main() {
	pub, err := base64.StdEncoding.DecodeString("WIhU3HsUXIyT3C2C2CuHqgJr9GIujKiZpocfCWN6jMs=")
	if err != nil {
		panic(err)
	}
	manifest, err := os.ReadFile(os.Args[1] + "/update-manifest.json")
	if err != nil {
		panic(err)
	}
	sig, err := os.ReadFile(os.Args[1] + "/update-manifest.sig")
	if err != nil {
		panic(err)
	}
	if err := updatesign.Verify(pub, manifest, string(sig)); err != nil {
		panic(err)
	}
	fmt.Println("update manifest signature OK")
}
EOF
(cd bilidl && go run /tmp/verify-update-manifest.go ../release)
```

## 6. 发布方式 A：GitHub Actions 自动发布

> 以下步骤会触发公开构建/Release，**只有在维护者明确决定推送后才执行**。仅本地开发或离线分发时不要执行 `git push` / `git push origin <tag>`。

### 6.1 触发条件

`.github/workflows/ci.yml` 监听：

- `push` 到 `main` 或 `v*` 标签
- `pull_request`
- `workflow_dispatch`

流程：

1. `test`：校验 Git SHA-256 对象格式、gofmt、go vet、CLI/mobile/GUI 测试、前端 JS 语法检查。
2. `build-cli`：矩阵构建 `windows/amd64`、`linux/amd64`、`darwin/amd64`、`darwin/arm64`；tag 构建取 tag 去掉 `v` 作为版本，非 tag 使用 `ci.yml` 中写死的 `X.Y.Z-dev`。
3. `build-gui`：构建 Windows GUI（`-H=windowsgui`）。
4. `build-android`：安装 SDK 34 / Build-Tools 34.0.0 / NDK 26.2.11394342 → 构建 arm64-v8a + x86_64 完整 FFmpeg（带缓存）→ 构建包含双 ABI 的 Go mobile AAR → 导入 keystore Secrets → 依次以 `-PtargetAbi=arm64-v8a`、`-PtargetAbi=x86_64` 执行 `:app:testReleaseUnitTest :app:assembleRelease` / `clean :app:assembleRelease` → 校验两份 APK 的 ABI 与 release 证书 `CN=NNNH-code` → 收集 APK。
5. `package`：组装 Windows GUI zip、发布目录、许可证 zip、FFmpeg 6.1.2 + OpenSSL 3.0.15 对应源码、`SHA256SUMS.txt`；tag 构建时调用 `sign-update-manifest` 签名生成 `update-manifest.json` / `.sig`（tag 含 `-` 自动追加 `-prerelease`）。
6. `release`（仅 `v*` tag）：用 `gh release create` / `gh release upload` 创建并上传 `release/*` 全部资产。

### 6.2 推送前检查

```bash
# 本地确认提交、分支、工作区
git status --short            # 应为空
git log -1 --oneline
git diff --check

# 确认版本号、tag、release notes 一致
grep -R "0\.0\.8" -n --exclude-dir=.git --exclude-dir=build --exclude-dir=dist --exclude-dir=.gradle .
```

### 6.3 打标签与推送（维护者手动执行）

```bash
# 建议先推送提交到 main（如尚未推送）
git push origin main

# 创建并推送 tag：push tag 会触发 Release 发布
git tag -a v0.0.10 -m "bili-dl v0.0.10"
git push origin v0.0.10
```

说明：

- 不要用 `git push --force` 覆盖已有 tag；如上传失败，修复后发布新的 patch 版本。
- 如果只想先跑 CI 测构建、不发 Release，可先推送 `main` 或使用 `workflow_dispatch`；不会执行 `release` job。
- 预发布示例：`v0.0.10-beta.1` 会自动在签名清单写入 `prerelease: true`，稳定版客户端会跳过。
- 需要强制更新/手动更新时，CI 自动路径未暴露开关参数；可下载 CI 产物后在本地重签清单并手动替换 Release 资产，或使用第 7 节完全手动流程（替换清单后需同时上传 `.json` 与 `.sig`）。

## 7. 发布方式 B：完全手动打包与上传

适合离线构建、私有分发或需要自定义 `force`/`manual` 标志时。

1. 按第 4、5 节完成版本号修改、测试、全平台构建与 `release/` 组装。
2. 确认 `release/` 内容不再变化后，按第 5.5 节签名生成 `update-manifest.json` / `update-manifest.sig` 并离线验签。
3. 若使用 GitHub Release：创建标签并创建 Release（正常发布不要勾选 pre-release；预发布才勾选），上传以下**全部**标准文件，文件名必须与清单 `assets[].name` 完全一致：
   - `bilidl-windows-amd64.exe`
   - `bilidl-linux-amd64`
   - `bilidl-darwin-amd64`
   - `bilidl-darwin-arm64`
   - `bilidl-gui-windows-amd64.exe`
   - `bilidl-gui-windows-amd64.zip`
   - `bilidl-android-arm64.apk`
   - `bilidl-android-x86_64.apk`
   - `update-manifest.json`
   - `update-manifest.sig`
   - `SHA256SUMS.txt`
   - `bili-dl-licenses.zip`
   - `bili-dl-ffmpeg-6.1.2-source.tar.xz`
4. 可选上传 `bili-dl-all-platforms.zip`、源码 zip、git bundle。
5. Release 必须是 published 状态且不是 draft；稳定版 Release 不要勾选 "Set as a pre-release"，否则 `releases/latest` 不会指向它。
6. 依次检查（以真实公开仓库和镜像可用为前提）：
   - `https://v4.gh-proxy.org/https://github.com/NNNH-code/bili-dl/releases/latest/download/update-manifest.json`
   - `https://v4.gh-proxy.org/https://github.com/NNNH-code/bili-dl/releases/latest/download/update-manifest.sig`
   - 每个资产 URL 可下载且 `sha256` 与 `SHA256SUMS.txt` / 清单一致。

**不公开部署时**：只保留本地 `release/` 和压缩包即可。客户端访问不到公开 Release/公告时会忽略失败或提示无法检查；本地程序、配置与手动分发不受影响。只有将来把 Release 和 `main` 分支放到约定公开地址后，自动更新与公告才会生效。

## 8. 发布后验证与回滚

### 8.1 发布后验证清单

- 资产数量/文件名与清单一致，`sha256sum -c SHA256SUMS.txt` 通过。
- `update-manifest.json` 版本号与 Release tag 一致；离线验签通过；`force_update` / `manual_update` / `prerelease` 与本次发布意图一致。
- Android：`aapt dump badging` 确认 `versionCode` 递增、`versionName`、`MANAGE_EXTERNAL_STORAGE`；`apksigner verify --print-certs` 确认 `CN=NNNH-code` 证书。
- CLI：`bilidl version` 输出新版本；`bilidl update` 能看到新版本（注意本地工具会访问公开清单地址，离线时失败属正常）。
- Windows GUI：检查更新弹窗、自动下载/替换重启（若为本机可测）；非 Windows GUI 检查手动直链。
- Android：检查更新可下载并调起系统安装器；覆盖安装版本成功且旧数据/权限行为正常。
- 公告：修改 `announcement.md` / `announcement-android.md` 后启动可见；点击不再提示后重启同内容不弹；再改内容后重新弹出。
- 校验日志/源码包无密钥、keystore、cookie、config.json、history.json 等敏感文件。

### 8.2 回滚与止损

- **已发布版本有 bug**：发布更高 patch 版本（如 `v0.0.10`）并上传新资产与重新签名的清单，不移动旧 tag、不覆盖旧资产；客户端通过版本比较拉回正轨。
- **更新清单签名错误或内容错误**：若尚未被广泛拉取，立刻用正确文件重新生成并替换清单 + sig；若已经影响用户，发布更高版本并重新签名，避免同一版本内容不一致。
- **需要停止某个 Release 作为 latest 分发**：在 GitHub 将 Release 标记为 pre-release 或删除 Release（注意：这不会降级已经升级的用户，他们仍停留在新版本；后续需发更高版本修复）。
- **Windows GUI 自动替换失败**：检查程序目录的 `update-apply-failed.txt` 与 `.bak-update`；引导用户手动下载 `bilidl-gui-windows-amd64.zip` 解压覆盖，或重新安装。
- **Android 更新安装失败**：常见原因为 `versionCode` 未增长、签名证书不一致、未授予安装未知应用权限；签名证书错误无法通过普通覆盖解决，只能卸载重装或换包名。
- **Android 签名密钥丢失/泄露**：老用户无法平滑升级到新证书签名包，需要新的 applicationId 或通知用户卸载重装；泄露后应尽快发布新证书签名版本并评估风险。
- **更新签名密钥泄露/轮换**：按第 3.4 节先发旧密钥签名的过渡版本，再切换新公钥；在新客户端普及前不能直接用新私钥替换。
- **发布公告错误**：直接修正 `main` 分支文件并提交；内容 SHA 变化后客户端下次启动会重新展示。不要用空文件“隐藏”，客户端会把空内容当拉取失败并忽略。

## 9. 维护指南

### 9.1 客户端配置与运行数据（支持/排障用）

| 文件/目录 | 用途 | 位置/说明 |
|---|---|---|
| `config.json` | 登录态与多账号池、活跃账号 | 默认 CLI 目录；可用 `BILIDL_CONFIG` 指定；不可写目录回退到用户配置目录 |
| `settings.json` | 七组设置、预设 | 与 `config.json` 同目录 |
| `history.json` | 已下载去重历史；Android 授权后含公共路径用于文件存在性校验 | 桌面端在数据目录；Android 应用私有目录，可 UI 清除历史（不删文件） |
| `subscriptions.json` | 定时订阅与已见视频记录 | GUI / Android |
| `queue.json` | 未完成任务队列（含直播根记录等） | GUI / Android |
| `logs/` | 任务日志（按保留天数清理） | GUI / Android |
| `announcement.json` | 公告摘要 `last_sha256` / `dismissed_sha256` | 桌面 GUI 数据目录 |
| `update-apply-failed.txt` | 上次 Windows GUI 自动替换失败原因 | GUI/CLI 同目录，读取后清理 |
| `gui-webview2-data/` | WebView2 缓存 | Windows GUI 自动生成，可删除重建 |
| `Download/bilidl/` | Android 公共下载输出 | 系统 Download 下，MediaStore 发布 |
| `diagnostics/` | Android 诊断导出 | 应用私有目录，可 UI 导出脱敏信息 |

如果安装目录只读（如 Program Files、`/opt`），GUI 的 `settings.json`、`queue.json`、`logs/`、订阅、公告状态等会自动回退到用户配置目录（`<UserConfigDir>/bili-dl`，再回退缓存目录）；CLI 使用 `BILIDL_CONFIG` 或同类用户目录规则。

常用支持命令：

```bash
./bilidl settings                       # 查看设置
./bilidl settings export settings-backup.json
./bilidl settings import settings-backup.json
./bilidl settings diagnostics           # 导出脱敏诊断（不含 Cookie）
./bilidl update verify <文件>           # 校验发布文件 SHA-256
```

相关环境变量：

| 变量 | 作用 |
|---|---|
| `BILIDL_CONFIG` | CLI/GUI 指定 `config.json` 路径（`settings.json` 跟随同目录） |
| `BILIDL_GITHUB_DIRECT=1` | 更新清单/更新资产直连 GitHub，绕过镜像（不影响公告常量） |
| `BILIDL_NO_UPDATE_CHECK=1` | CLI 跳过启动自动更新检查 |
| `BILIDL_CLI` | Windows GUI 指定要调用的 `bilidl` CLI 路径（等价 `--cli`） |
| `UPDATE_SIGNING_KEY` | 仅发布签名工具使用；不要写入用户环境或提交仓库 |

### 9.2 公告维护

- 桌面公告文件：`announcement.md`；安卓公告文件：`announcement-android.md`。
- 每次只改与本次内容相关的文件，提交前检查 Markdown 渲染与链接可访问；不要放敏感信息。
- 相同字节摘要不会重复弹窗；改标题、标点或换行都会改变 SHA-256 并重新提示，属正常行为。
- 公告更新不需要发版，也不需要重新签名清单。

### 9.3 依赖与工具链维护

- Go 版本、GitHub Actions 版本、`go.mod` / `go.sum`、Android 依赖升级后，必须完整跑第 5.1 节测试并重新构建 APK 验证。
- Android 构建锁定 Go 1.23.12，并通过 `android/scripts/patches/go1.23.12-android-disable-pidfd.patch` 禁用 Android 的 pidfd 探测；升级 Go 版本时不能直接删除该补丁，必须先验证新版本在 Android 10 真机/模拟器上不再触发 `SIGSYS`，或同步维护等价补丁与 `apply-go-pidfd-patch.sh`。
- Android FFmpeg 构建脚本固定 OpenSSL `3.0.15` 与 FFmpeg `n6.1.2` 的 SHA-256；升级 FFmpeg/OpenSSL 时同步更新 `android/scripts/build-ffmpeg-android.sh`、`android/ffmpeg/BUILD.md`、`THIRD_PARTY_NOTICES.md`、`licenses/` 与发布用的对应源码压缩包（当前为 `bili-dl-ffmpeg-6.1.2-source.tar.xz`，须包含 FFmpeg 6.1.2 与 OpenSSL 3.0.15 源码及构建脚本）。
- 新增或升级第三方 Go/Kotlin/Android 组件时，必须同步更新 `licenses/`、`THIRD_PARTY_NOTICES.md`、`android/app/src/main/assets/licenses/` 与 Android 许可弹窗条目，确保发布包包含许可证全文：MIT/BSD/ISC 保留版权与许可声明，Apache-2.0 附许可全文并保留 NOTICE，GPLv3 提供对应源码与构建脚本；PC GUI/CLI 不捆绑 FFmpeg，但需随附 Go 运行时与全部 Go 依赖声明（含 GUI 的 x/sys、go-webview2、go-winloader 及 Microsoft WebView2Loader SDK）。
- 本项目面向公开页面的 `README.md` 保持简洁：项目名只写 `bili-dl`，不写构建/测试/Actions 说明、更新日志、版本变更或内部仓库元信息；维护细节统一放在本文件。
- Windows/macOS 桌面包当前没有系统级 Authenticode/Apple 公证签名；SmartScreen 或 Gatekeeper 提示属预期，不要把系统代码签名与更新清单 Ed25519 签名混淆。

### 9.4 密钥、权限与源码包安全

- 离线保存：Android keystore、keystore 密码、更新清单私钥（离线文件权限 600）、恢复步骤；至少两份离线备份。
- 绝不提交或打包：`android/keystore/`、`android/keystore.properties`、`UPDATE_SIGNING_KEY` 私钥、`config.json`、cookies、`history.json`、`settings.json`、`update-manifest` 签名私钥。
- 源码包使用 `git archive` 生成只包含已跟踪文件；打包前 `git status --short` 与 `git ls-files` 自查，避免把忽略文件或本机构建产物带出。
- GitHub 仓库开启 2FA，限制 Actions secrets 可见范围；日志中不要打印 secrets。`UPDATE_SIGNING_KEY` 只出现在发布签名步骤的 env 中。
- CI 权限遵循最小权限：只有 `release` job 有 `contents: write`；不要把 `pull_request_target` 或未信任脚本引入带 secrets 的流程。
- 源码/诊断对外反馈前检查脱敏；客户端诊断导出不包含 Cookie，但提交 issue 前仍建议复查。

### 9.5 故障排查

| 现象 | 可能原因与处理 |
|---|---|
| CI 报 `Missing ANDROID_KEYSTORE_BASE64` / `Missing secret ANDROID_KEYSTORE_PASSWORD` | 未配置或 Secrets 名写错；在仓库 Actions secrets 中补齐四项 |
| CI 报 `Missing UPDATE_SIGNING_KEY` | 未配置更新私钥 Secret；补配后重新推送 tag（不要复用失败且已删资产的 tag 时注意版本号） |
| CI 报 `APK is not signed with the NNNH-code release certificate` | keystore base64 不是正式证书、别名错或密码错；用 `keytool -list -v` 核对 |
| 签名工具报 `missing standard release assets` | `release/` 缺少 8 个标准文件中的某个，或文件名不一致；补齐后重新签名 |
| 客户端提示更新清单签名校验失败 | 用了错误私钥、资产替换后未重新签名、只上传了 json 未上传 sig、镜像缓存旧文件；重新生成配对文件并确认两个 URL 一致更新 |
| 稳定版客户端不提示更新 | 新版本是 pre-release/标签带 `-`、版本没有高于当前版本、GitHub Release 未发布为 latest、镜像未刷新；核对清单 `version` / `prerelease` 与 Release 状态 |
| 客户端打开的是发布页而不是资产直链 | 清单里没有对应平台资产或手动更新回退策略；检查标准资产文件名及 `assets` URL |
| Android 自动下载后无法安装 | 未授予「安装未知应用」权限、`versionCode` 未增加、签名不一致或 APK 损坏（核对 SHA-256） |
| Windows GUI 自动更新失败 | 看程序目录 `update-apply-failed.txt`；确认目录可写、杀毒软件未拦截、zip 结构为根目录直接的 exe/文件；必要时手动解压覆盖 |
| 公告不弹出或每次启动都弹 | 返回为空/网络/镜像异常时忽略；每次弹说明内容字节每次都变或未成功保存 `dismissed_sha256`；检查 `announcement.json` 与公告文件摘要 |
| 镜像不可用 | 更新可尝试设置 `BILIDL_GITHUB_DIRECT=1` 直连 GitHub；公告仍走代码内镜像常量，需要发布新版本修改地址或切换网络环境 |
| macOS/Linux GUI 无法自动替换 | 设计如此：仅 Windows x64 自动替换 zip；其他平台用镜像直链手动下载替换 |
| Linux CLI 提示无执行权限 | `chmod +x bilidl`；macOS 首次运行可能需在「隐私与安全性」允许或移除隔离属性 |

### 9.6 发布前检查清单

- [ ] 变更完成、代码合并到发布分支，工作区干净，`git diff --check` 通过。
- [ ] 版本号在所有位置同步（含 CI 的 `-dev` 占位与 Android `versionCode` 递增）。
- [ ] `gofmt`、`go vet`、CLI/mobile/GUI 测试、`node --check` 全部通过。
- [ ] 如需公告变更，`announcement.md` / `announcement-android.md` 已提交到 `main`。
- [ ] 本地构建出全部标准资产；Android 为正式证书签名且版本/权限正确。
- [ ] `release/` 不再改动后生成并验签 `update-manifest.json` / `update-manifest.sig`。
- [ ] 发布说明、许可证、FFmpeg + OpenSSL 对应源码、`SHA256SUMS.txt` 齐全。
- [ ] `licenses/` 与 Android `assets/licenses/` 同步；Android 每个许可证条目均能打开本地全文；PC GUI/CLI 随附声明覆盖 Go 运行时与全部 Go 依赖。
- [ ] 核对默认只更新 8 个标准资产，未把整包/源码/私钥放入清单或公开包。
- [ ] 维护者明确决定是否推送 tag；未决定前不执行任何对外发布命令。

### 9.7 发布后检查清单

- [ ] GitHub Release 为已发布、非 draft、稳定版非 prerelease（按发布类型确认）。
- [ ] 所有标准资产和 `update-manifest.json` / `.sig` 均已上传且可访问。
- [ ] 校验和与签名验证通过；镜像地址实际返回正确内容。
- [ ] CLI / Windows GUI / Android 冒烟检查通过；强制/手动/预发布标志符合预期。
- [ ] 公告展示与「不再提示」行为符合预期。
- [ ] 记录本次版本、tag、commit、证书与密钥版本，确认离线备份完好。

## 10. 常用命令速查

```bash
# 检查版本位置
grep -R "0\.0\.8" -n --exclude-dir=.git --exclude-dir=build --exclude-dir=dist --exclude-dir=.gradle .

# 核心测试
(cd bilidl && go test -count=1 ./...)
(cd bilidl/mobile && go test -short -count=1 ./...)
(cd bilidl-gui && go test -count=1 ./...)
node --check bilidl-gui/web/app.js

# 签名更新清单（发布文件冻结后）
(cd bilidl && go run ./cmd/sign-update-manifest \
  -dir ../release -version 0.0.10 -notes-file ../release-notes.md \
  -key-file ../path/to/update-signing-key.txt)

# 校验发布资产
(cd release && sha256sum -c SHA256SUMS.txt)

# 本地查看源码包包含的文件（不推送到任何远程）
git archive --format=zip --prefix=bili-dl-v0.0.10/ -o ../bili-dl-v0.0.10-source.zip HEAD
git bundle create ../bili-dl-v0.0.10.bundle --all
```