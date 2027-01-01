<p align="center">
  <img src="assets/icon.svg" alt="bili-dl 图标" width="96" height="96">
</p>

# bili-dl

bili-dl 是一个 B 站视频下载工具，支持普通视频、多 P 视频、番剧影视、课程、直播录制，以及 UP 主投稿和收藏夹批量下载等。提供三种使用方式：

- **命令行版**：适合熟悉终端的用户，方便批量下载。
- **桌面版（Windows）**：双击打开，有下载列表、队列和设置界面。
- **安卓版**：手机上使用，支持后台订阅和直播录制。

## 主要功能

- 支持视频、番剧、影视、纪录片、课程、直播、UP 主投稿、收藏夹和合集。
- 默认自动选择当前账号能看的最高画质，也可以手动选择清晰度。
- 支持扫码、短信验证码和导入网页登录信息（Cookie）登录；可保存多个账号，账号受限或登录失效时自动切换。
- 支持断点续传、下载失败重试、批量下载和直播定时录制。
- 可以保存字幕、封面、弹幕和音频，也可以只下载音频。
- 桌面版和安卓版有下载队列、剪贴板识别 B 站链接、订阅 UP 主/收藏夹更新、下载完成通知等功能。
- 支持检查新版本；桌面版和安卓版可以直接下载更新，安卓版会调用系统安装器安装。

## 使用前准备

下载和合并视频需要 **ffmpeg**，请先安装并确保系统能直接运行 `ffmpeg`：

- Windows：`winget install Gyan.FFmpeg`
- macOS：`brew install ffmpeg`
- Ubuntu / Debian：`sudo apt install ffmpeg`

Windows 桌面版使用系统窗口显示界面，一般 Windows 10/11 已自带所需组件；如果系统没有，会自动改用默认浏览器打开界面。

## 快速开始

### Windows 桌面版

把 `bilidl-gui.exe` 和 `bilidl.exe` 放在同一个文件夹，双击 `bilidl-gui.exe` 即可使用。如需指定内核程序的位置，可以在启动时加 `--cli <路径>`。

### 安卓版

1. 安装 APK 后打开应用。
2. 在「账号」页登录（扫码、短信或 Cookie 均可）。
3. 在「下载」页粘贴 B 站链接，选择清晰度和保存设置后开始下载。
4. 下载完成后，文件默认保存在手机的 `Download/bilidl/` 文件夹，可在「下载列表」中查看进度、日志或打开文件。

安卓版还支持：

- 在「订阅」页关注 UP 主、收藏夹或合集，有更新时自动下载。
- 录制直播间；停止录制后自动保存为 MP4，异常退出的残留文件可在下次启动时处理。
- 在设置中修改保存位置、命名规则、清晰度、字幕、主题和通知等选项。

### 命令行版

```bash
# 查看登录状态和 ffmpeg 是否可用
./bilidl status

# 登录：扫码、短信或导入 Cookie 文件
./bilidl login --qr
./bilidl login --sms --phone 13800138000
./bilidl login --cookie-file cookies.txt

# 下载普通视频，-o 指定保存文件夹
./bilidl download BV1GJ411x7h7 -o downloads/

# 只下载音频
./bilidl download BV1GJ411x7h7 --audio-only

# 批量下载某个 UP 主的投稿或收藏夹
./bilidl download up:158597454 -q 1080p -j 2
./bilidl download fav:3487600088 -q 1080p --cover --subtitle

# 检查新版本
./bilidl update
```

更多命令和参数见 [命令行版说明](bilidl/README.md)，桌面版界面和设置说明见 [桌面版说明](bilidl-gui/README.md)。

## 设置与数据

- 桌面版和命令行版共用程序目录下的 `settings.json` 保存设置；安卓版在「设置」页中管理。
- 下载记录、订阅列表、未完成任务和日志也保存在程序目录中；默认下载目录是 `downloads/`，可在下载时修改。
- 登录信息保存在程序目录下的 `config.json`，其中包含账号 Cookie，请不要把该文件发给别人。
- 命令行版可以用 `./bilidl settings` 查看或修改设置。

## 许可证

bili-dl 自身代码采用 [MIT License](LICENSE)。随软件分发的第三方组件（包括安卓版内置的 FFmpeg 与 OpenSSL）的许可和分发说明见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) 以及 `licenses/` 目录；安卓版也可以在「设置 → 关于与更新 → 开源许可与第三方声明」中查看本地全文。

## 说明

- 仅用于学习交流，以及保存你有权下载的内容，请遵守哔哩哔哩用户协议和相关版权规定。
- 本项目与哔哩哔哩官方无关。
