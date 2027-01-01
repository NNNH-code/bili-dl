# bili-dl

> 项目：`bili-dl`

用 Go 实现的 B 站命令行下载器：支持 **普通投稿视频、UP 主投稿批量、收藏夹批量、番剧/影视、课程、直播**，支持 **全画质/编码/音轨**、**扫码登录、短信验证码登录与网页 Cookie 登录**、字幕、封面、弹幕、断点续传、并发批量、ffmpeg 混流与直播录制。

> 桌面界面：配套的 **`bilidl-gui`**（Go + 内嵌原生 Web UI + WebView2 窗口）；把它和 `bilidl.exe` 放在同一目录即可使用，详见 [`bilidl-gui/README.md`](../bilidl-gui/README.md)。GUI 的「停止」按钮依赖 CLI 的隐藏参数 `--stop-file <path>`（不会出现在 `--help` 中，脚本仍按公开参数使用）。

---

## 1. 已实现功能

| 模块 | 功能 |
| --- | --- |
| 内容类型 | 普通投稿视频（BV/av、多 P、b23.tv 短链）、UP 主投稿列表（`space.bilibili.com/<UID>`、`up:<UID>`）、收藏夹（`favlist?fid=...`、`fav:<ID>`）、番剧/影视/国创/综艺/纪录片（ep/ss）、课程（cheese）、直播间 |
| 画质 | 8K(127)、杜比视界(126)、HDR 真彩(125)、SDR 增强(122)、4K(120)、1080P60(116)、1080P+(112)、1080P(80)、720P60(74)、720P(64)、480P(32)、360P(16)、240P(6)；**默认 `best` 自动取对应视频实际最高可用画质** |
| 编码/音轨 | `--codec avc/hevc/av1/auto`；`--audio 192k/132k/64k/dolby/hires/none/auto`；`--audio-only` 仅导出音频 |
| 登录 | 扫码登录（终端二维码 + 链接兜底）；短信验证码登录（官方 Geetest 验证 + 手机验证码）；网页 Cookie 登录（Cookie 头 / JSON 数组 / JSON 对象 / Netscape cookies.txt）；多账号池（`accounts` 管理/切换）；Cookie 本地持久化；扫码登录后可 `refresh-cookie` 刷新；下载遇风控/登录失效自动切换下一账号并断点续传 |
| 字幕 | 自动拉取字幕列表并转 SRT；默认中文，可 `--sub-lang` 指定或 `all`；`--embed-subtitle` 可内嵌到 mp4/mkv |
| 附件 | `--cover` 封面、`--danmaku` 弹幕 XML、`--save-info` 元数据/所选流信息 JSON |
| 下载体验 | 实时进度（终端百分比/大小/速度，或 `--progress-json` 机器可读事件）、断点续传（`.part` + Range）、失败重试与备用 CDN、批量选集、`--jobs` 并发、已存在跳过、`--overwrite` 覆盖、输出文件名清洗（Windows 兼容） |
| 直播 | 按清晰度/编码选流、`--duration 30s` 定时录制、或录到 Ctrl+C 后自动封装 mp4；`--live-format ts/flv`；`--wait-live` 等待开播 |
| 依赖 | 下载/混流/录制必需 `ffmpeg`；启动下载前自动检测并给出各平台安装提示；`info`/`formats`/`status` 不依赖 ffmpeg |

---

## 2. 目录与文件

```
bilidl/
├── main.go          # Cobra 命令与参数
├── client.go        # HTTP 客户端、Cookie、WBI 签名、配置持久化
├── auth.go          # 扫码登录、Cookie 导入、状态、Cookie 刷新
├── sms_login.go     # 短信验证码登录（极验参数、发送短信、验证码登录）
├── models.go        # 接口与数据结构
├── resolve.go       # 链接解析与视频/番剧/课程/直播信息取回
├── media.go         # 清晰度/编码/音轨选择、格式列表、字幕 SRT
├── download.go      # 下载引擎、断点续传、重试、ffmpeg 混流、批量任务
├── live.go          # 直播选流、录制、封装
├── progress.go      # 终端/JSON 实时进度事件与文件进度映射
```

---

## 3. 安装与依赖

### 3.1 ffmpeg（必需）

`bilidl` 的下载、DASH 音视频混流、字幕内嵌、直播录制都调用 `ffmpeg`。启动下载命令时会自动检查，未找到会直接报错并提示安装方式：

```powershell
# Windows（任选其一）
winget install Gyan.FFmpeg
choco install ffmpeg
scoop install ffmpeg
```

```bash
# macOS
brew install ffmpeg
# Ubuntu / Debian
sudo apt install ffmpeg
```

验证：`ffmpeg -version`。如果 ffmpeg 不在 PATH，可用 `--ffmpeg "D:\ffmpeg\bin\ffmpeg.exe"` 指定。

## 4. 快速开始

```bash
# 1) 扫码登录（或导入网页 Cookie，见下一节）
bilidl login --qr
# 已有有效登录态时默认不重复弹码，bilidl login 会直接显示当前登录信息
# 再次执行 login（扫码/短信/导入 Cookie）登录不同 UID 会自动追加账号并切换为当前账号
bilidl accounts                 # 查看账号池
bilidl accounts use <UID|序号>   # 手动切换当前账号
bilidl accounts remove <UID|序号> # 删除账号

# 2) 查看登录状态和 ffmpeg
bilidl status

# 3) 查看视频信息（不下载）
bilidl info BV1GJ411x7h7

# 4) 查看这个视频实际有哪些清晰度/编码/音轨
bilidl formats BV1GJ411x7h7

# 5) 默认 best 画质下载
bilidl download BV1GJ411x7h7

# 6) 指定 1080P + 封面 + 弹幕 + 中文字幕（内嵌）+ 元数据 JSON
bilidl download BV1GJ411x7h7 -q 1080p --cover --danmaku --subtitle --embed-subtitle --save-info -o downloads/never.mp4
```

> 输出默认在 `downloads/`。命名与目录由设置控制：默认按 UP 主共用同一个文件夹（包括单个视频），不按视频再建子文件夹；字幕 / 封面 / 弹幕 / 元数据等附加文件与视频放在同一 UP 主文件夹内；分 P 用标题 / BV 号 + P 序号区分文件名。

---

## 5. 持久化设置

运行配置保存在同目录 `settings.json`（与 GUI 共用），设置优先级为命令行参数 > 设置默认值 > 内置默认值。

```bash
bilidl settings show                    # 查看全部设置
bilidl settings set download.quality=1080p naming.folder_mode=uploader
bilidl settings get naming.template
bilidl settings reset naming            # 恢复分组；也可 reset naming.folder_mode
bilidl settings export backup.json      # 导入：bilidl settings import backup.json
bilidl settings preset save 收藏夹      # 预设 list / save / apply / delete
bilidl settings diagnostics             # 导出脱敏诊断信息（不含 Cookie）
bilidl download BV1GJ411x7h7 --preset 收藏夹   # 临时套用预设，显式参数优先
bilidl update                            # 检查 GitHub Releases 新版本与各平台下载摘要
bilidl update --install                  # 自动下载、校验并替换当前 CLI；无法自动替换时输出手动下载直链
bilidl update verify <文件> [--sha256 <期望值>]   # 校验发布文件 SHA-256（留空自动取最新 Release 同名摘要）
```

常用设置包括：默认画质 / 编码（AVC、HEVC、AV1）/ 音轨 / 容器（mp4、mkv）/ 仅音频格式、并发 / 重试 / 超时 / 分片 / 限速、命名模板（`{up}/{date}/{title} [{bv}]-P{p}` 等变量与子目录）、按 UP 主或来源文件夹、同名冲突（跳过 / 重命名 / 覆盖）、已下载去重、字幕 / 封面 / 弹幕（xml、ass）/ 元数据、代理 / UA / 请求间隔与重试退避、账号轮换策略（轮询 / 优先 / 最少使用）/ 遇 412 自动切换 / Cookie 自动续期、直播等待 / 轮询 / 分段 / 临时格式、ffmpeg 路径与日志保留。

## 6. 登录方式

### 6.1 扫码登录

```bash
bilidl login --qr
```

终端打印二维码（白底黑块 + 四周留白）和二维码链接；用哔哩哔哩手机客户端扫码确认即可。扫码成功后：

- Cookie 保存到本地配置文件（权限 0600）；
- 登录接口返回的 `refresh_token` 一并保存，之后可用 `bilidl refresh-cookie` 刷新 Cookie；
- 配置文件优先保存在 **bilidl 可执行文件同目录**：`<bilidl所在目录>/config.json`（Windows、Linux、macOS 一致，整个工具便携化）；若该目录不可写（例如安装在 Program Files），自动退回当前用户配置目录（`%APPDATA%\bili-dl\config.json` 或 `~/.config/bili-dl/config.json`）；
- 例如 Windows 下运行 `C:\Tools\bilidl\bilidl.exe`，配置即保存在 `C:\Tools\bilidl\config.json`；
- 不会读取或迁移用户配置目录里的旧配置；仍可用 `--config <path>` 或环境变量 `BILIDL_CONFIG` 指定其他路径。

### 6.2 短信验证码登录

使用 B 站 Web 端短信登录流程：申请极验参数 → 浏览器完成官方 Geetest 人机验证 → 发送短信验证码 → 输入验证码登录并保存 Cookie。

```bash
# 交互式：按提示输入手机号，程序会给出本地浏览器验证页面地址
bilidl login --sms

# 直接指定手机号（中国大陆不需要填写 +86 或区号）
bilidl login --sms --phone 13800138000

# 其他地区用 --cid 指定国际区号/国家代码（默认 86=中国大陆；香港 852、澳门 853、台湾 886、美国/加拿大 1）
bilidl login --sms --phone 12345678 --cid 852

# 无浏览器/脚本环境：外部完成极验后传入 validate / seccode，并可同时传入验证码
bilidl login --sms --phone 13800138000 --validate <validate> --seccode <validate|jordan> --code 123456
```

- 程序会调用 `/x/passport-login/captcha?source=main_web` 获取 `gt` / `challenge`，弹出一个仅监听 `127.0.0.1` 的本地页面，加载 B 站官方 Geetest 脚本；验证通过后自动调用 `/x/passport-login/web/sms/send` 发送短信。
- 短信验证码 5 分钟内有效，同一手机号 60 秒内只能发送一次；发送次数受 B 站每日上限限制。
- 验证成功后调用 `/x/passport-login/web/login/sms`，保存 `SESSDATA`、`bili_jct`、`DedeUserID` 等 Cookie 到可执行文件同目录的 `config.json`，并立即用 `nav` 校验登录状态，返回昵称、UID、等级、大会员信息。
- 极验人机验证由 B 站官方页面完成，本工具不提供绕过/破解能力；如浏览器无法打开本地页面，可使用 `--validate` / `--seccode` 传入外部正常验证得到的结果。
- 短信登录接口通常不返回 `refresh_token`；如果响应中包含则会保存，否则新账号没有自动刷新能力（旧账号的令牌不会被混用）。

### 6.3 网页 Cookie 登录

从浏览器复制 Cookie（`SESSDATA`、`bili_jct`、`DedeUserID`、`DedeUserID__ckMd5` 必须有效），支持以下 4 种格式，任选其一：

1. **Cookie 请求头字符串**：
   ```bash
   bilidl login --cookie "SESSDATA=xxx; bili_jct=xxx; DedeUserID=xxx; DedeUserID__ckMd5=xxx"
   ```
2. **Cookie-Editor / 浏览器插件导出的 JSON 数组**（每项含 `name`/`value`）：
   ```bash
   bilidl login --cookie-file cookies.json
   ```
3. **JSON 对象**：`{"SESSDATA":"...","bili_jct":"..."}`
4. **Netscape cookies.txt**（`domain<TAB>flag<TAB>path<TAB>secure<TAB>expiry<TAB>name<TAB>value`，支持 Cookie-Editor / curl 导出的 `#HttpOnly_` 数据行和 CRLF 换行）

登录成功后写入配置文件，后续直接 `bilidl status` / `bilidl download ...` 即自动使用。也可以不保存、单次临时使用：

```bash
bilidl --cookie-file cookies.json download BV1GJ411x7h7
```

说明：

- 网页 Cookie 导入没有 `refresh_token`；需要自动刷新能力请用扫码登录。
- `--cookie-file` 传文件比 `--cookie` 传命令行更安全（不会留在 shell 历史/进程列表）。
- 工具不会把 Cookie 发送给非 B 站 CDN（媒体下载、封面、字幕、弹幕请求走无 Cookie 客户端），也不会写入元数据 JSON。
- `bilidl logout` 退出当前账号；如果账号池还有其他账号，会自动切换到下一个。`bilidl logout --all` 清空全部账号。
- 多账号池：再次用扫码 / 短信 / 导入 Cookie 登录不同 UID 时会自动追加账号，不覆盖旧账号；也可用 `bilidl accounts` 查看、`bilidl accounts use <UID|序号>` 切换、`bilidl accounts remove <UID|序号>` 删除。下载或解析遇到风控（HTTP 412/429、接口 -412/-509 等）或登录失效（-101/-111）时，会自动切换到下一个可用账号，重新获取播放地址并保留 `.part` 临时文件继续断点续传；所有账号都不可用时返回明确错误。每个账号各自保存自己的 `refresh_token`，`refresh-cookie` 刷新当前账号。
- `bilidl refresh-cookie`：检查需要时按官方 `cookie/info → correspond → cookie/refresh → confirm/refresh` 流程刷新（需扫码登录保存了 `refresh_token`）。

---

## 7. 支持的输入格式

| 类型 | 输入示例 |
| --- | --- |
| 普通投稿视频 | `BV1GJ411x7h7`、`av80433022`、`https://www.bilibili.com/video/BV1GJ411x7h7?p=2`、`https://b23.tv/...` |
| 番剧 / 影视 / 国创 / 综艺 / 纪录片 | `ep341310`、`ss34430`、`https://www.bilibili.com/bangumi/play/ep341310`、`https://www.bilibili.com/bangumi/play/ss34430` |
| 课程（芝士） | `cheese:ss61`、`cheese:ep790`、`https://www.bilibili.com/cheese/play/ss61`、`https://www.bilibili.com/cheese/play/ep790` |
| UP 主投稿列表 | `up:158597454`、`space:158597454`、`https://space.bilibili.com/158597454`、`https://space.bilibili.com/158597454/video`、`https://space.bilibili.com/158597454/upload/video` |
| 收藏夹 | `fav:3487600088`、`favlist:3487600088`、`https://space.bilibili.com/1725148588/favlist?fid=3487600088`、`https://www.bilibili.com/medialist/detail/ml3487600088`、`https://www.bilibili.com/list/ml3487600088` |
| 直播 | `22102223`（纯数字直播间号）、`live:22102223`、`https://live.bilibili.com/22102223` |

选集规则：

- 普通视频多 P：默认下载第 1P（链接 `?p=3` 则默认第 3P）；`-p 2`、`-p 1,3-5`、`-p 2-`、`--all` 可选多 P。
- 番剧/课程：`ep` 链接默认下载该集，`ss` 链接默认第 1 集；`-p 1,3-5` 按主剧集列表序号选择；`--all` 全选。
- 番剧加 `--all --include-extras` 可同时下载花絮/PV 等（标签为 `EXTRAxx`）。
- UP 主投稿 / 收藏夹：`download` 默认下载整个列表，`-p 1-5` / `-p 1,3-5` 可按列表序号选择条目，输出到 `downloads/<UP主名或收藏夹名>/`；每个列表视频下载默认 P1（第 1P）。`formats` 默认预览第一项，可用 `-p` 指定条目或 `--all` 查看全部条目。
- 收藏夹接口会携带当前账号 Cookie，可以读取自己的私密收藏夹；音频、专栏等非视频条目自动跳过。
- `-p` 与 `--all` 互斥。`-p`/`--all` 的序号以 `bilidl info <链接>` 输出为准。

---

## 8. 清晰度规则（按对应视频显示，默认 best）

**不会写死某个视频只有哪些画质**：`bilidl formats <链接>` 会实时请求该视频的 `playurl`，列出这个视频、当前登录账号实际可用的清晰度、编码组合、分辨率、帧率、码率、文件大小和音轨；`bilidl download` 默认 `-q best`，自动选择该视频实际可用的最高画质，并在下载日志中打印实际选中的 `qn`、画质名、分辨率、帧率、码率、编码。

标准 `qn` 映射（工具完整支持，但最终以视频实际返回为准）：

| qn | 画质 | 备注 |
| --- | --- | --- |
| 127 | 8K 超高清 | |
| 126 | 杜比视界 | 通常 HEVC |
| 125 | HDR 真彩 | 通常 HEVC |
| 122 | SDR 增强 | 番剧接口需 `fnval=143312` 才会返回（工具已使用） |
| 120 | 4K 超清 | |
| 116 | 1080P 60帧 | |
| 112 | 1080P+ 高码率 | |
| 100 | 智能修复 | |
| 80 | 1080P 高清 | |
| 74 | 720P 60帧 | |
| 64 | 720P 高清 | |
| 32 | 480P 清晰 | |
| 16 | 360P 流畅 | |
| 6 | 240P 极速 | |

- `-q` 可使用别名：`best`、`8k`、`dolby`、`hdr`、`sdr`、`4k`、`1080p60`、`1080p+`、`1080p`、`720p60`、`720p`、`480p`、`360p`、`240p`，或直接写 `qn` 数字。
- 请求的画质不在该视频可用列表时，工具会**回退到不超过该优先级的最高可用画质**并明确提示（例如请求 4K 但视频只有 1080P）。
- 编码：`codecid 7=AVC，12=HEVC，13=AV1`；`--codec auto` 默认在同画质下优先 AVC（兼容性最好），其次 HEVC、AV1；指定编码不可用时回退并提示。
- 音轨：`30280=192K`、`30232=132K`、`30216=64K`、`30250=杜比全景声`、`30251=Hi-Res 无损`；`--audio auto` 取码率最高的普通音轨，`dolby` / `hires` 显式选择（不可用时回退并提示）。
- 未登录账号实际可选画质通常更低（如 1080P 需要登录、更高画质可能需要大会员）；会员/购买/地区限制导致只返回试看片段时，工具会打印 `is_preview=1` 警告；`is_drm=true` 的加密 DRM 流会直接拒绝（不提供 DRM 破解）。

直播清晰度（`-q` 支持）：

| qn | 清晰度 | `-q` 别名 |
| --- | --- | --- |
| 30000 | 杜比 | `dolby` |
| 20000 | 4K | `4k` |
| 15000 | 2K | `2k` |
| 10000 | 原画（默认 best） | `best`、`原画` |
| 400 | 蓝光 | `bluray`、`蓝光` |
| 250 | 超清 | `ultra`、`超清` |
| 150 | 高清 | `hd`、`高清` |
| 80 | 流畅 | `smooth`、`流畅` |

---

## 9. 命令说明

### 全局参数（可放在子命令前后）

| 参数 | 说明 |
| --- | --- |
| `--config <path>` | 配置文件路径（默认：bilidl 可执行文件同目录的 `config.json`；也可用环境变量 `BILIDL_CONFIG`） |
| `--cookie "<Cookie>"` | 单次临时 Cookie（覆盖配置中的 Cookie） |
| `--cookie-file <path>` | 单次临时 Cookie 文件（支持 4 种格式；覆盖配置中的 Cookie） |
| `--proxy <url>` | 代理，如 `http://127.0.0.1:7890` |
| `--ffmpeg <path>` | 指定 ffmpeg 路径 |
| `--user-agent <ua>` | 自定义 UA |
| `--version` | 版本号 |

### `bilidl info <url|id>`

查看标题、类型、UP 主/主播、简介、分P/剧集列表；直播显示状态、开播时间、分区。非直播内容会额外请求一次第一个条目的 playurl，显示该视频当前账号可用清晰度和默认 `best` 将选择的画质/分辨率/编码（不下载文件，不需要 ffmpeg）。

### `bilidl formats <url|id>`

列出对应视频实际可用画质/编码/音轨，不下载。参数：`-p/--part`、`-a/--all`、`--include-extras`、`-q/--quality`（决定 `→` 推荐标记）、`--codec`、`--audio`、`--audio-only`、`--wait-live`。UP 主投稿 / 收藏夹可用 `-p` 选择条目或 `--all` 查看全部条目。直播列出协议/格式/编码/当前 qn/可选 qn/清晰度说明。

### `bilidl download <url|id> [url|id ...]`

可一次传多个链接，批量顺序处理；`-j` 控制并发。

| 参数 | 默认 | 说明 |
| --- | --- | --- |
| `-a, --all` | false | 下载全部分P/全集；对 UP 主投稿 / 收藏夹为全部条目（默认已是全部） |
| `-p, --part <spec>` | 当前P/第1集 | 选集：`1`、`3-5`、`1,3-5`、`2-`；对 UP 主投稿 / 收藏夹为列表条目序号 |
| `--include-extras` | false | 配合 `--all` 下载番剧花絮/PV；单独使用会报错 |
| `-q, --quality` | `best` | 画质别名或 qn 数字 |
| `--codec` | `auto` | `auto/avc/hevc/av1` |
| `--audio` | `auto` | `auto/best/192k/132k/64k/dolby/hires/none` 或音轨 ID |
| `--audio-only` | false | 仅导出音频（默认普通 m4a、Hi-Res flac；`-o` 支持 `.m4a/.mp3/.flac/.wav/.aac`）；不能与 `--audio none`、`--embed-subtitle`、`--danmaku` 同用 |
| `-o, --output` | `downloads` | 输出目录；仅选中 1 项时可写具体文件路径如 `a.mp4` |
| `--subtitle` | false | 下载字幕并转 SRT |
| `--sub-lang` | 自动中文 | 字幕语言如 `zh-CN`/`en-US`/`all`；需配合 `--subtitle` 或 `--embed-subtitle` |
| `--embed-subtitle` | false | 内嵌首选字幕（自动获取字幕并保存 SRT）；仅音频模式不可用 |
| `--cover` | false | 下载封面 |
| `--danmaku` | false | 下载弹幕 XML |
| `--save-info` | false | 保存元数据与所选流 JSON |
| `--list-formats` | false | 同 `formats`，只看格式不下载 |
| `-j, --jobs` | 1 | 批量并发数 |
| `--retries` | 3 | 单文件失败重试次数（自动切换备用 URL 并续传） |
| `--overwrite` | false | 覆盖已有成品 |
| `--keep-temp` | false | 成功后保留临时文件 |
| `--duration` | 0 | 直播录制时长，如 `30s`/`10m`；0=录到 Ctrl+C；负数报错，仅直播可用 |
| `--live-format` | `ts` | 直播录制临时容器 `ts`/`flv`，最终封装为目标文件（默认 mp4）；仅直播可用 |
| `--wait-live` | false | 直播未开播时每 10 秒检查等待；仅直播可用 |

**选项联动与冲突校验**（下载前直接报错或给出提示，不再静默忽略）：

- `--all` 与 `--part` 互斥。
- `--include-extras` 必须同时加 `--all`。
- `--sub-lang` 必须同时启用 `--subtitle` 或 `--embed-subtitle`。
- `--audio-only` 不能与 `--audio none`、`--embed-subtitle`、`--danmaku` 同时使用；`--audio-only` 搭配显式 `-q` / `--codec` 时会提示已忽略画质/编码偏好。`--subtitle`、`--cover`、`--save-info` 可正常配合仅音频模式。
- `--duration`、`--live-format`、`--wait-live` 只作用于直播目标；纯点播任务使用会报错（同时包含直播与点播时，提示这些选项仅作用于直播任务）。
- 直播目标不支持 `--audio-only`、`--subtitle` / `--embed-subtitle`、`--danmaku`、`--all` / `--part` / `--include-extras`，使用会直接报错；`--cover`、`--duration`、`--live-format`、`--wait-live` 等直播选项正常生效。
- `--list-formats` / `formats` 只列格式，不做下载类的选项冲突拦截。

示例（真实报错输出）：

```text
$ bilidl download BV1GJ411x7h7 --audio-only --embed-subtitle
错误: --audio-only 不能与 --embed-subtitle 同时使用（仅音频没有视频可内嵌字幕，可改用 --subtitle 保存 SRT）

$ bilidl download BV1GJ411x7h7 --wait-live
错误: --wait-live 仅用于直播录制；下载普通视频/番剧/课程请去掉这些选项

$ bilidl download live:1 --subtitle
错误: 直播录制不支持字幕（--subtitle / --embed-subtitle）
```

### 实时进度输出（终端与机器可读）

下载、混流和直播录制都会输出实时进度：

- **交互终端**：单任务原地刷新百分比、已下载大小/总大小、速度，以及当前第几项/共几项；直播录制显示已录制大小与时长（指定 `--duration` 时显示时间进度）。
- **非终端或并发批量**：按阶段输出文本进度，不会刷乱日志。
- **机器可读事件（供 GUI / 脚本消费）**：在 `download` / 直播录制命令后追加隐藏参数 `--progress-json`（不会出现在 `--help` 中），stdout 会额外输出以 `@@BILIDL_PROGRESS@@` 开头、后接单行 JSON 的进度事件，普通日志保持不变。事件字段包括 `stage`（`resolving` / `preparing` / `extras` / `download` / `recording` / `merge` / `done`）、`label`、`item`、`total`、`completed`、`percent`（未知时为 `-1`）、`bytes`、`total_bytes`、`speed_bps`、`elapsed_ms`、`total_ms`。

```text
@@BILIDL_PROGRESS@@{"stage":"download","label":"视频 1080P 高清 AVC","item":1,"total":2,"percent":42,"bytes":5242880,"total_bytes":12582912,"speed_bps":3145728}
@@BILIDL_PROGRESS@@{"stage":"download","label":"音频 192K","item":2,"total":2,"completed":1,"percent":72,"bytes":1048576,"total_bytes":2359296,"speed_bps":1572864}
@@BILIDL_PROGRESS@@{"stage":"merge","label":"正在使用 ffmpeg 混流…","percent":-1}
@@BILIDL_PROGRESS@@{"stage":"done","label":"下载完成","item":2,"total":2,"completed":2,"percent":100}
```

配套 GUI 的下载列表和实时进度条即通过该隐藏协议驱动；手动在终端运行普通命令不需要加这个参数。

### 其他命令

- `bilidl login [--qr|--sms] [--phone ...] [--cid 86] [--code ...] [--validate ...] [--seccode ...] [--timeout 180s]`：扫码、短信验证码或 `--cookie` / `--cookie-file` 登录
- `bilidl status`：登录状态、头像地址（B 站 nav 接口返回的 `face`）、大会员状态、Cookie 状态、ffmpeg 版本
- `bilidl accounts [use <UID|序号>|remove <UID|序号>] [--json]`：查看 / 切换 / 删除账号池
- `bilidl logout [--all]`：退出当前账号（还有账号则自动切换下一个）；`--all` 清空全部账号
- `bilidl refresh-cookie`：刷新当前账号 Cookie（需该账号保存了 refresh_token）
- `bilidl completion bash|zsh|fish|powershell`：生成 shell 补全脚本

---

## 10. 使用示例与实例输出

以下示例均来自本机真实执行（Cookie 与账号信息已脱敏/省略）。

### 10.1 查看对应视频实际可用清晰度（`formats`）

```bash
$ bilidl formats ep341310
标题: 咒术回战 [EP02] 为了自己
可用清晰度:
  → qn=125 HDR 真彩
    qn=122 SDR增强
    qn=120 4K 超高清
    qn=112 1080P 高码率
    qn=80  1080P 高清
    qn=64  720P 准高清
    qn=32  480P 标清
    qn=16  360P 流畅
视频轨 (22 种组合):
  → qn=125 HDR 真彩 | HEVC | 3840x2160 | 23.976 fps | 2.86 Mbps · 489.3 MB
    qn=122 SDR增强 | AVC | 3840x2160 | 23.974 fps | 8.25 Mbps · 1.38 GB
    qn=122 SDR增强 | HEVC | 3840x2160 | 23.974 fps | 6.13 Mbps · 1.02 GB
    qn=122 SDR增强 | AV1 | 3840x2160 | 23.974 fps | 2.73 Mbps · 466.4 MB
    ...
音频轨:
  → id=30280 192K | AAC | 164 kbps | audio/mp4
    id=30232 132K | AAC | 96 kbps | audio/mp4
    id=30216 64K | AAC | 67 kbps | audio/mp4
```

`→` 表示当前 `-q/--codec/--audio` 参数下会选择的流；默认 `-q best` 自动选该视频实际最高画质（上例为 qn=125 HDR 真彩 HEVC）。不同视频的可用列表不同，例如未登录的普通视频可能只有 480P/360P，大会员番剧则可能出现 HDR/SDR 增强/4K/1080P60 等。

### 10.2 普通视频 + 字幕 + 封面 + 弹幕 + 元数据

```bash
$ bilidl download BV1GJ411x7h7 -q 360p --codec avc --audio 64k \
    --cover --danmaku --save-info --subtitle -o downloads/video.mp4
[1/1] 【官方 MV】Never Gonna Give You Up - Rick Astley — P01 Never Gonna Give You Up - Rick Astley
  字幕已保存: downloads/video.srt（zh-CN / 中文（中国））
  封面已保存: downloads/video.jpg
  弹幕已保存: downloads/video.xml（126 KB）
  画质: qn=16 360P 流畅 | 640x360 | 25 fps | 350 kbps | 编码=AVC
  音频: 64K（id=30216, AAC, 43 kbps）
  正在使用 ffmpeg 混流…
完成: downloads/video.mp4 (10.0 MB)
```

真实产物经 `ffprobe` 验证：h264 640x360 + aac，时长 212.4s；`video.srt` 为合法 SRT 中文翻译字幕；弹幕 XML 约 126 KB；`video.json` 记录所选流信息（无 Cookie）。

内嵌字幕示例（mp4 内嵌 `mov_text`，mkv 内嵌 `subrip`）：

```bash
$ bilidl download BV1GJ411x7h7 -q 360p --embed-subtitle -o downloads/video_embed.mp4
...
完成: downloads/video_embed.mp4 (14.1 MB)
$ ffprobe -v error -show_entries stream=codec_type,codec_name -of csv=p=0 downloads/video_embed.mp4
video,h264
audio,aac
subtitle,mov_text
```

### 10.3 多 P 批量 + 并发

```bash
$ bilidl download BV1LpD3YsETa --all -q 360p --audio 64k -j 2 -o downloads/multi
[1/2] 【教学】b站视频 手机怎么分集分p ? — P01 ...
[2/2] 【教学】b站视频 手机怎么分集分p ? — P02 ...
  画质: qn=16 360P 流畅 | 288x640 | 30.000 fps | 133 kbps | 编码=AVC
  音频: 64K（id=30216, AAC, 16 kbps）
  画质: qn=16 360P 流畅 | 480x360 | 30 fps | 159 kbps | 编码=AVC
  音频: 64K（id=30216, AAC, 34 kbps）
  正在使用 ffmpeg 混流…
完成: downloads/multi/【教学】.../【教学】... - P01 ....mp4 (1.9 MB)
  正在使用 ffmpeg 混流…
完成: downloads/multi/【教学】.../【教学】... - P02 ....mp4 (740 KB)
全部完成：共 2 项
```

多 P/多集下载默认放在 `输出目录/UP主名/` 共用文件夹（无 UP 主时用来源标题），文件名包含 `P01/P02/EPxx` 或 BV 号区分，不再按每个视频建子目录；可用设置 `naming.template` 自定义。

### 10.4 番剧下载

```bash
$ bilidl download ep341310 -q 360p --audio 64k --cover --danmaku --save-info -o downloads/bangumi.mp4
[1/1] 咒术回战 — EP02 为了自己
  封面已保存: downloads/bangumi.jpg
  弹幕已保存: downloads/bangumi.xml（361 KB）
  画质: qn=16 360P 流畅 | 640x360 | 23.975 fps | 188 kbps | 编码=AVC
  音频: 64K（id=30216, AAC, 67 kbps）
  正在使用 ffmpeg 混流…
完成: downloads/bangumi.mp4 (44.2 MB)
```

`ffprobe`：h264 640x360 + aac，时长 1434.9s（23:55）。全集下载用 `--all`，含花絮用 `--all --include-extras`。

### 10.5 课程下载

```bash
$ bilidl download https://www.bilibili.com/cheese/play/ss61 -p 1 -q 360p --codec hevc --audio 64k --cover --save-info -o downloads/cheese.mp4
[1/1] 【初级精讲】唐盾：0-N4日语精讲 — EP01 唐盾：一起从0基础学日语吧（含50音 词汇试听）
  封面已保存: downloads/cheese.jpg
  画质: qn=16 360P 流畅 | 640x360 | 30.303 fps | 73 kbps | 编码=HEVC
  音频: 64K（id=30216, AAC, 35 kbps）
  正在使用 ffmpeg 混流…
完成: downloads/cheese.mp4 (29.9 MB)
```

`ffprobe`：hevc 640x360 + aac，时长 2222.7s。

### 10.6 直播：定时录制与 Ctrl+C 录制

```bash
$ bilidl download live:22102223 -q best --duration 5s --cover --save-info -o downloads/live.mp4
[1/1] 老片回放《武林外传》 — LIVE
  清晰度: qn=10000 原画 | 流: http_stream/flv/AVC
  录制: downloads/live.mp4（时长 5s）
  封面已保存: downloads/live.jpg
  frame=  151 fps=0.0 q=-1.0 Lsize= 1713kB time=00:00:04.99 bitrate=2810.1kbits/s ...
  正在封装录制文件…
完成: downloads/live.mp4 (1.6 MB)
```

`ffprobe`：h264 1920x1080 + aac，时长 5.09s。不带 `--duration` 时持续录制，按 `Ctrl+C` 后会自动结束 ffmpeg 并封装成 mp4（已实测中断后生成可用 mp4）。

直播格式查看：

```bash
$ bilidl formats live:22102223
标题: 老片回放《武林外传》
类型: 直播
主播: 新华网
直播间: 22102223 | 状态: 直播中
清晰度说明:
  qn=30000 杜比
  qn=20000 4K
  qn=15000 2K
  qn=10000 原画
  qn=400   蓝光
  qn=250   超清
  qn=150   高清
  qn=80    流畅
直播流:
  http_stream / flv / AVC | current_qn=10000 (原画) | accept_qn=[10000 400 250] | 可用地址=2
  http_stream / flv / HEVC | current_qn=400 (蓝光) | accept_qn=[400 250] | 可用地址=2
  http_hls / ts / AVC | current_qn=10000 (原画) | accept_qn=[10000 400 250] | 可用地址=2
  ...
选择预览: http_stream / flv / AVC | qn=10000 原画
```

### 10.7 仅下载音频

```bash
$ bilidl download BV1GJ411x7h7 --audio-only --audio 192k -o downloads/audio.m4a
...
  音频: 192K（id=30280, AAC, 203 kbps）
完成: downloads/audio.m4a (5.2 MB)
```

`--audio hires` 可导出 `flac`（视频没有 Hi-Res 音轨时会提示并回退普通音轨）。显式指定 `-o song.mp3` 会以 libmp3lame 320k 转码，`-o song.wav` 输出 PCM，`-o song.flac` 无损转封装/编码，`-o song.aac` 输出 AAC。

### 10.8 断点续传

下载中断后（Ctrl+C、网络断开、取消），临时目录会保留 `.part` 和已下载音视频文件；**重新运行同一条命令**会通过 HTTP Range 从已有字节继续：

```bash
# 第一次运行 1.2 秒后中断：.bilidl-tmp/resume/video.m4s.part 保留 785505 字节
# 第二次运行同一命令：
[1/1] 【官方 MV】Never Gonna Give You Up - Rick Astley — P01 ...
  画质: qn=80 1080P 高清 | 1920x1080 | 25 fps | 2.63 Mbps | 编码=AVC
  ...
完成: downloads/resume.mp4 (67.7 MB)
```

1080P 文件从 785 KB 断点续传后完整合并，`ffprobe` 验证时长 212.4s、分辨率 1920x1080。

---

### 10.9 UP 主投稿 / 收藏夹批量

```bash
# 查看 UP 主投稿列表
bilidl info up:158597454
bilidl info https://space.bilibili.com/158597454

# 下载 UP 主全部投稿（先试 360p，指定并发）
bilidl download up:158597454 -q 360p -j 2
bilidl download https://space.bilibili.com/158597454 -p 1-5 -q 1080p

# 查看并下载收藏夹（Cookie 登录可访问自己的私密收藏夹）
bilidl info fav:3487600088
bilidl formats fav:3487600088 -p 1
bilidl download "https://space.bilibili.com/1725148588/favlist?fid=3487600088" -q 1080p --cover --subtitle
```

输出目录：`downloads/<UP主名>/<视频标题>.mp4`、`downloads/<收藏夹名>/<视频标题>.mp4`。

## 11. 输出文件与临时目录

- 默认按 UP 主共用同一个文件夹（`folder_mode=uploader`）：UP 主投稿 / 收藏夹 / 多 P 以及单个视频都放在 `<output>/<UP主名>/` 下，不按视频建子文件夹；分 P 用标题 / BV 号 + P 序号区分文件名。
- 单个视频同样进入 `<output>/<UP主名>/`，字幕 / 封面 / 弹幕 / 元数据等附加文件与视频放在一起；没有 UP 主信息时按合集 / 收藏夹 / 来源标题分组。
- 番剧/课程：没有 UP 主信息时按来源标题 `<output>/<标题>/`；仅选中 1 集且无附加文件时直接放输出目录。
- 以上均可由 `settings.json` 的 `naming.folder_mode`、`naming.template`（如 `{up}/{date}/{title} [{bv}]-P{p}`）和 `naming.conflict` 覆盖。
- 直播：`<output>/live_<主播>_<房间号>_<YYYYMMDD-HHMMSS>.mp4`（`-o` 指定文件名时按指定路径）。
- 字幕：与视频同名的 `.srt`（多语言为 `.lan.srt`）。
- 封面：同名 `.jpg`/`.png`/`.webp`；弹幕：同名 `.xml`；元数据：同名 `.json`。
- 临时目录：`<输出目录>/.bilidl-tmp/<任务名>/`，成功后自动清理；失败/中断保留用于续传，`--keep-temp` 可强制保留。
- 文件名会替换 Windows 非法字符 `<>:"/\|?*`，规避 `CON/PRN/AUX/NUL/COM1..` 等保留名，去掉尾部空格/点并限制长度。

---

## 12. 主要使用的 B 站接口

- WBI 签名：`/x/web-interface/nav` 取 `wbi_img`；`/x/frontend/finger/spi` 取匿名 `buvid3/buvid4`
- 普通视频：`/x/web-interface/wbi/view`、`/x/player/wbi/playurl`（`fnval=4048&fourk=1&qn=127`）、`/x/player/wbi/v2`（字幕）
- UP 主：`/x/space/wbi/acc/info`、`/x/space/wbi/arc/search`（WBI 签名）
- 收藏夹：`/x/v3/fav/resource/list`
- 番剧/影视：`/pgc/view/web/season`、`/pgc/player/web/v2/playurl`（`fnval=143312&fourk=1&qn=127`，支持 qn=122 SDR 增强）
- 课程：`/pugv/view/web/season`、`/pugv/player/web/playurl`
- 直播：`/room/v1/Room/get_info`、`/xlive/web-room/v1/index/getInfoByRoom`、`/xlive/web-room/v2/index/getRoomPlayInfo`
- 弹幕：`https://comment.bilibili.com/<cid>.xml`（含 raw-deflate 解码）
- 登录：`/x/passport-login/web/qrcode/generate`、`/x/passport-login/web/qrcode/poll`
- Cookie 刷新：`/x/passport-login/web/cookie/info`、`https://www.bilibili.com/correspond/1/<correspondPath>`、`/x/passport-login/web/cookie/refresh`、`/x/passport-login/web/confirm/refresh`

接口字段与行为参考 `bilibili-api-collect` 文档仓库（`docs/video/`、`docs/bangumi/`、`docs/cheese/`、`docs/live/`、`docs/login/`、`docs/misc/sign/wbi.md` 等）。

---

## 13. 已知限制

1. **不破解 DRM**：`is_drm=true` 的加密内容直接拒绝下载；不提供任何绕过版权/付费/DRM 的手段。
2. **权限与地区限制**：未登录、非大会员、未购买课程、港澳台/地区受限内容，只能获取接口返回的可用流；试看片段会提示 `is_preview=1`。账号实际可用画质以 `formats` 输出为准。
3. **字幕**：依赖播放器 `player/v2` 返回的字幕列表；没有字幕或接口不返回字幕时只会提示跳过，不会失败；直播不提供字幕/弹幕下载。
4. **Cookie 自动刷新**：`refresh-cookie` 按官方公开流程实现，依赖扫码登录保存的 `refresh_token`；网页 Cookie 导入不包含该字段。
5. **直播录制**：依赖 ffmpeg 对 HTTP-FLV/HLS 的拉流与断线重连；主播结束/断流时 ffmpeg 会退出并尝试封装已录制部分；录到一半强制杀进程可能留下未封装 `.ts/.flv`，位于 `.bilidl-tmp`。
6. **接口变更**：B 站接口和风控可能调整；如遇 `code=-400/-403/-412` 等，请重新登录或刷新 Cookie，或等待接口适配。
7. **扫码登录**：二维码在部分不支持 ANSI 背景色的旧终端中可能显示异常，可复制打印出的二维码链接到手机/浏览器打开扫码。