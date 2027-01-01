<p align="center">
  <img src="assets/icon.svg" alt="bili-dl 图标" width="96" height="96">
</p>

# bili-dl

哔哩哔哩全类型下载工具，包含命令行程序 **`bilidl`**、桌面客户端 **`bilidl-gui`** 和安卓客户端 **`bilidl-android`**。

- CLI：Go 编写的单文件命令行工具，支持普通投稿、UP 主投稿批量、收藏夹批量、番剧/影视、课程和直播。
- 桌面 GUI：Go + 内嵌原生 Web UI + WebView2 窗口，复用同目录的 `bilidl` 内核。
- 安卓 GUI：Kotlin + Jetpack Compose，内置完整 FFmpeg（含 HTTPS，支持直播录制）。
- 项目名：`bili-dl`

## 功能特性

- **内容类型**：BV / av、多 P 投稿、b23.tv 短链、**UP 主投稿批量**、**收藏夹批量**（使用当前登录 Cookie 访问自己的收藏夹）、番剧 / 影视 / 国创 / 综艺 / 纪录片（ep / ss）、课程（cheese）、直播间。
- **画质与编码**：`best` 默认自动选择对应视频当前账号实际可用的最高画质；也可指定 8K、杜比视界、HDR、4K、1080P60、1080P+、1080P、720P、480P、360P、240P 等画质及编码/音轨。
- **登录**：终端扫码登录、**手机短信验证码登录**（Web 端 `/x/passport-login/web/sms/send` + `/web/login/sms`，官方 Geetest 人机验证）、网页 Cookie（Cookie 请求头、JSON 数组 / 对象、Netscape cookies.txt）、Cookie 刷新；桌面版与安卓版支持**批量登录**（二维码 / 短信按设定数量与延时连续添加账号，Cookie 支持粘贴多个账号一次导入，桌面版还可选择多个文件）；支持**多账号池**，一个账号被风控（HTTP 412/429、接口 -412 等）或登录失效时自动切换下一个已保存账号继续下载/断点续传；配置保存在可执行文件同目录的 `config.json`。
- **附件与后处理**：字幕列表转 SRT、内嵌字幕、封面、弹幕 XML、元数据 JSON、仅音频导出。
- **下载体验**：断点续传、失败重试、批量选集、并发下载、已存在跳过 / 覆盖、ffmpeg 混流、直播定时录制；下载优先探测并使用 B 站公共 CDN 镜像（阿里云 / 腾讯云 / 华为云 / Akamai 等 20 个节点），全部不可用时再回退 B 站接口返回的原始地址（PCDN 等）。
- **实时进度**：CLI 交互终端显示百分比、大小、速度；GUI 显示完整下载列表、真实百分比进度、字节数与速度。
- **GUI 下载队列**：支持连续添加多个任务按 FIFO 自动执行，可取消排队、停止、移除、清理已结束、打开输出目录、按任务查看日志；重启后恢复未完成队列。
- **剪贴板监听与链接识别**：桌面版与安卓版定时读取剪贴板，识别到 B 站链接、短链、BV/av/ep/ss、UP 主 / 收藏夹 / 合集链接或整段分享文案时提示并可一键填入；可在「设置 → 常规」关闭。安卓版还支持从其他应用通过系统分享把 B 站文本直接导入输入框。
- **定时订阅（Windows GUI / Android）**：添加 UP 主空间、收藏夹或合集后先记录现有视频，按设定间隔自动检查新投稿 / 新收藏 / 合集更新，发现新视频按当前默认设置自动加入下载队列并触发 Webhook；安卓版由系统后台定时任务调度，应用在前台时也会每 30 秒复查到期订阅。
- **完整设置系统（CLI + Windows GUI + Android）**：常规、下载、保存与命名、字幕与附加、网络与账号、直播、高级与诊断七组设置实时生效，支持下载预设、命名模板实时预览、任务级「已修改 / 恢复默认值」、主题（浅色 / 深色 / 跟随系统）、完成通知 / 打开目录 / Webhook、托盘与单实例、队列恢复、日志保留与诊断导出（脱敏、不含 Cookie）。
- **富 Webhook 通知**：任务完成或失败时 POST JSON，包含每个条目的标题、分P、UP 主、BV/链接、输出路径与状态；直播录制结束（含手动结束录制）同样发送，并附带房间号、主播、直播标题与录制时长。
- **直播录制收尾与残留恢复**：停止录制时通过 ffmpeg 控制指令正常收尾并封装为 MP4；应用异常退出不会自动续录，下次启动自动检测残留 `.ts` / `.flv` 分段并弹窗提示，可批量封装为 MP4 或清理。
- **安卓独立页面与任务日志**：底部导航拆分为「下载 / 下载列表 / 订阅 / 账号 / 设置」，下载列表展示实时进度、保存位置，并可查看每个任务的持久化日志（日志级别设置实际生效）；重启后自动恢复未完成的普通下载队列。
- **更新与校验**：桌面 GUI、安卓与 CLI 支持检查 GitHub Releases，自动下载更新包、校验 SHA-256 并替换文件；安卓端下载 APK 后调用系统安装器。发布说明中单独一行写 `<!-- bili-dl:manual-update -->` 可标记为手动更新（客户端打开镜像下载直链，由用户手动安装/替换），写 `<!-- bili-dl:force-update -->` 标记为强制更新。仍支持打开发布页与本地文件 SHA-256 校验；CLI 提供 `bilidl update`、`bilidl update --install` 与 `bilidl update verify <文件>`。Android 后台订阅与前台共享同一 `queue.json` 队列，任务可在下载列表查看、取消、重试，并提示开启通知与忽略电池优化。
- **其他**：B 站真实头像、浅色 / 深色主题、ffmpeg 状态检测、GUI 账号状态展示。

## 依赖

- **ffmpeg**（必需）：下载混流、字幕内嵌、直播封装/录制都依赖 ffmpeg，需要能在 `PATH` 中找到；也可在 CLI 使用 `--ffmpeg` 指定路径。
  - Windows：`winget install Gyan.FFmpeg`
  - macOS：`brew install ffmpeg`
  - Ubuntu / Debian：`sudo apt install ffmpeg`
- Windows WebView2 窗口模式需要系统自带的 **WebView2 Runtime**（Windows 10/11 一般已内置；缺失时会自动回退到默认浏览器）。

## 快速开始

### 安卓版说明

- 底部导航分为「下载 / 下载列表 / 订阅 / 账号 / 设置」五个独立页面；下载与下载列表分开，下载列表支持实时进度、日志查看与清理、打开保存的文件。
- 下载完成后通过 MediaStore 导出到系统公共 **`Download/bilidl/`** 文件夹（Android 7–9 使用存储权限直接写入），支持在设置中追加相对子目录；不在 `Android/data` 中保存成品。按 UP 主共用文件夹、分P 用标题/BV号 + P 序号区分等命名规则与桌面版一致。
- Android 11+ 可在设置页或下载列表授予“所有文件访问权限”：去重前核对已保存文件是否仍存在，在下载列表标记被删除的文件并支持一键重新下载；设置页保留“清除下载历史”入口（只清去重记录，不删除已保存的视频）。未授权不影响正常下载与跳过逻辑。
- 内置完整 FFmpeg 含 HTTPS，可解析并录制 B 站直播间；支持选择当前账号实际可用的直播清晰度、限时录制/不限时录制；取消或停止时自动封装并保存已录制片段。启动时检测残留直播分段，弹窗支持勾选后封装为 MP4 或清理。
- 支持视频/番剧/课程、UP 主投稿/收藏夹/合集订阅、分P批量、字幕/弹幕/封面/元数据、仅音频、清晰度与选项联动；下载卡片提供任务级高级选项（容器、音频格式、弹幕格式、字幕语言、并发/重试/分片/限速/磁盘提醒/超时、命名模板、文件夹模式、临时目录、去重、冲突处理、直播分段与开播等待等），修改项标记并支持一键恢复默认值。
- 分P / UP 主投稿 / 收藏夹条目支持可点击多选列表与“全选 / 清空”；默认是否下载全部由「设置 → 下载 → 默认全部 P / 全集」决定。
- 账号页支持扫码、短信、Cookie 登录与批量登录（二维码 / 短信 / 多账号 Cookie），支持多账号池切换、移除、Cookie 刷新与 412 风控自动切换。
- 设置页与桌面版同步七组设置，支持每组/单项/全部恢复默认、下载预设保存/应用/删除、模板实时预览、脱敏诊断导出与复制配置 JSON；主题、Webhook、通知、日志级别与保留天数、剪贴板监听均实际生效。
- 订阅页支持添加 UP 主空间 / 收藏夹 / 合集、启停、修改间隔、立即检查与删除；发现新视频后自动加入队列并发送 Webhook；后台由系统定时调度（需允许通知以展示后台任务进度）。
- 下载完成或失败可发送系统通知，开启「完成后打开目录」时在应用内自动打开保存的文件；任务队列与任务日志持久化保存。

### 运行

Windows 下把 `bilidl-gui.exe` 和 `bilidl.exe` 放在同一目录，双击 `bilidl-gui.exe` 即可；也可用 `--cli <path>` 指定内核路径。

```bash
# 查看登录状态和 ffmpeg
./bilidl status

# 扫码登录 / 短信验证码登录 / 导入网页 Cookie
./bilidl login --qr
./bilidl login --sms --phone 13800138000   # 默认 --cid 86（中国大陆）
./bilidl login --cookie-file cookies.txt

# 再次登录不同账号会自动加入账号池；查看 / 切换 / 删除账号
./bilidl accounts
./bilidl accounts use <UID|序号>
./bilidl accounts remove <UID|序号>
./bilidl logout            # 退出当前账号，还有账号时自动切换到下一个
./bilidl logout --all      # 清空全部账号

# 查看视频信息及该视频实际可用的清晰度
./bilidl info BV1GJ411x7h7
./bilidl formats BV1GJ411x7h7

# UP 主投稿批量 / 收藏夹批量（默认整个列表，-p 可选条目）
./bilidl info https://space.bilibili.com/158597454
./bilidl download up:158597454 -p 1-5 -q 1080p -j 2
./bilidl download fav:3487600088 -q 1080p --cover --subtitle
./bilidl download "https://space.bilibili.com/1725148588/favlist?fid=3487600088" -q 1080p

# 默认 best 画质下载
./bilidl download BV1GJ411x7h7 -o downloads/

# 仅音频
./bilidl download BV1GJ411x7h7 --audio-only
```

```bash
# 检查新版本 / 校验发布文件 SHA-256
./bilidl update
./bilidl update verify bilidl-android-v0.0.4-arm64.apk
```

更多命令行参数、输出示例和平台说明见 [`bilidl/README.md`](bilidl/README.md)；GUI 界面说明与选项联动规则见 [`bilidl-gui/README.md`](bilidl-gui/README.md)。

## 设置

CLI 与 Windows GUI 共用 `bilidl` 同目录的 `settings.json`；Android 在「设置」页管理同一套七组配置并保存到应用私有目录。桌面 GUI 左下角「设置」或 Android 底部「设置」打开设置面板，开关类即时保存；CLI 可直接在终端管理：

```bash
./bilidl settings                              # 查看全部设置
./bilidl settings set download.quality=1080p naming.folder_mode=uploader
./bilidl settings reset naming                  # 恢复某个分组
./bilidl settings preset save 收藏夹            # 保存当前下载/命名/附加设置为预设
./bilidl settings preset apply 收藏夹
./bilidl settings export settings-backup.json
./bilidl settings import settings-backup.json
./bilidl settings diagnostics                   # 导出脱敏诊断信息
```

下载时的优先级为：命令行参数 / 界面下载卡片中的单次修改 > `settings.json` 默认值 > 内置默认值。

## 配置与运行数据

- `settings.json`：CLI 与 GUI 共用的持久化设置（下载默认值、命名、网络、账号策略、直播、高级等）。
- `history.json`：开启「已下载去重」后记录已完成视频，用于再次遇到时自动跳过。
- `subscriptions.json`：Windows GUI / Android 定时订阅列表、已见视频记录与最近检查状态。
- `queue.json` / `logs/`：Windows GUI 与 Android 的未完成任务队列和任务日志（Android 另存 `diagnostics/` 诊断导出文件）。
- `config.json`：CLI 与 GUI 共用的登录配置，固定保存在 `bilidl` 可执行文件所在目录。多账号保存在 `accounts` 数组中，`active_account` 为当前账号，同时保留顶层 `cookies` / `refresh_token` 镜像兼容旧版本。
- `downloads/`：默认下载目录（可用 `-o` 或界面修改）。
- `gui-webview2-data/`：仅 Windows WebView2 窗口模式自动生成的浏览器用户数据/缓存目录，不含 B 站 Cookie 或 bilidl 配置，退出程序后可删除并在下次启动时重建；使用 `--browser` 或 CLI 时不会生成。

## 许可证

bili-dl 自身代码采用 [MIT License](LICENSE) 许可。Windows、macOS、Linux 的 CLI 与 GUI 以及 Android 安装包均包含第三方开源组件；Android 安装包另内置以 GPLv3 构建的 FFmpeg 6.1.2 与 OpenSSL。完整许可证与分发说明见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) 和 `licenses/` 目录，Android 也可在「设置 → 关于与更新 → 开源许可与第三方声明」中逐项查看本地全文。

## 说明

- 仅用于学习交流与保存你有权下载的内容，请遵守哔哩哔哩用户协议及相关版权规定。
- 本项目与哔哩哔哩官方无关。