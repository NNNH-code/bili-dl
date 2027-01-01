# bili-dl 命令行版

bili-dl 的命令行程序，用文字命令下载 B 站视频、番剧、课程和直播，适合批量下载或放进脚本里使用。

支持普通视频、多 P 视频、UP 主投稿、收藏夹、番剧影视、课程和直播；支持扫码、短信和 Cookie 登录，多账号自动切换，字幕、封面、弹幕、音频导出、断点续传和直播录制。

桌面版说明见 [桌面版说明](../bilidl-gui/README.md)，项目总览见 [项目主页](../README.md)。

## 使用前准备

下载和合并视频需要 **ffmpeg**。先安装 ffmpeg，并确保命令行能运行 `ffmpeg -version`：

```bash
# Windows（任选其一）
winget install Gyan.FFmpeg
choco install ffmpeg
scoop install ffmpeg

# macOS
brew install ffmpeg

# Ubuntu / Debian
sudo apt install ffmpeg
```

如果 ffmpeg 不在系统路径中，可以在命令里用 `--ffmpeg "D:\ffmpeg\bin\ffmpeg.exe"` 指定位置。下面示例中的 `bilidl` 在 Windows 下对应 `bilidl.exe`。

## 快速开始

```bash
# 查看登录状态和 ffmpeg 是否可用
bilidl status

# 登录：扫码、短信或导入 Cookie
bilidl login --qr
bilidl login --sms --phone 13800138000
bilidl login --cookie-file cookies.txt

# 查看视频信息和当前可用的清晰度
bilidl info BV1GJ411x7h7
bilidl formats BV1GJ411x7h7

# 下载视频，-o 指定保存文件夹
bilidl download BV1GJ411x7h7 -o downloads/

# 指定 1080P，并保存字幕、封面和弹幕
bilidl download BV1GJ411x7h7 -q 1080p --subtitle --cover --danmaku

# 只保存音频
bilidl download BV1GJ411x7h7 --audio-only

# 下载多 P 视频的第 1 到第 3 P
bilidl download BV1GJ411x7h7 -p 1-3

# 批量下载某个 UP 主的投稿或收藏夹
bilidl download up:158597454 -q 1080p -j 2
bilidl download fav:3487600088 -q 1080p --cover --subtitle

# 录制直播 30 秒；不写 --duration 时录到按 Ctrl+C
bilidl download live:22102223 --duration 30s

# 检查新版本
bilidl update
```

## 登录与账号

### 扫码登录

```bash
bilidl login --qr
```

终端会显示二维码和二维码链接，用哔哩哔哩手机 App 扫码确认即可。扫码登录会同时保存刷新信息，之后可以用 `bilidl refresh-cookie` 自动续期。

### 短信登录

```bash
# 按提示输入手机号
bilidl login --sms

# 直接指定手机号（中国大陆默认区号 86）
bilidl login --sms --phone 13800138000

# 其他地区用 --cid 指定区号，例如香港 852、澳门 853、台湾 886
bilidl login --sms --phone 12345678 --cid 852
```

程序会打开一个本地网页，完成哔哩哔哩官方人机验证并发送短信验证码，再回到终端输入验证码。本工具不会绕过或破解人机验证。

### 导入网页 Cookie

从浏览器复制 Cookie 后可以通过 `--cookie` 或 `--cookie-file` 导入。支持浏览器插件导出的 JSON 数组、`SESSDATA=...` 这样的请求头文本，以及 Netscape `cookies.txt` 文件。

```bash
bilidl login --cookie-file cookies.txt
```

只使用一次、不保存时，可以这样写：

```bash
bilidl --cookie-file cookies.txt download BV1GJ411x7h7
```

### 多账号

再次登录另一个账号会自动把新账号加入账号池，不会覆盖旧账号：

```bash
bilidl accounts                    # 查看已保存的账号
bilidl accounts use <UID或序号>     # 切换当前账号
bilidl accounts remove <UID或序号>  # 删除账号
bilidl logout                      # 退出当前账号
bilidl logout --all                # 清空全部账号
```

下载时如果当前账号被限制或登录失效，程序会自动换下一个可用账号继续下载。扫码登录才能保存自动刷新信息；用 Cookie 导入的账号需要重新登录或手动更新 Cookie。

登录信息保存在 `config.json` 中，优先放在 `bilidl` 程序同目录；如果该目录不能写入，则保存到用户配置目录（Windows 为 `%APPDATA%\bili-dl`，Linux/macOS 为 `~/.config/bili-dl`）。也可以用 `--config <路径>` 或环境变量 `BILIDL_CONFIG` 指定其他位置。

## 支持的链接

| 类型 | 可以输入 |
| --- | --- |
| 普通视频 | BV 号、av 号、视频链接、b23.tv 短链 |
| 番剧 / 影视 / 国创 / 综艺 / 纪录片 | ep 号、ss 号或播放页链接 |
| 课程 | `cheese:ss61`、`cheese:ep790` 或课程页链接 |
| UP 主投稿 | `up:158597454`、`space:158597454` 或个人空间链接 |
| 收藏夹 | `fav:3487600088`、`favlist:3487600088` 或收藏夹链接 |
| 直播间 | 房间号、`live:22102223` 或直播间链接 |

- 普通视频默认下载第 1 P；链接里带 `?p=3` 时下载第 3 P，也可以用 `-p` 选择多 P。
- 番剧和课程用 `-p` 选择集数，用 `--all` 下载全部；加 `--include-extras` 可以同时下载花絮和 PV。
- UP 主投稿和收藏夹默认下载整个列表，可以用 `-p 1-5` 只下载其中几项。收藏夹会使用当前账号的登录信息，所以可以读取自己的私密收藏夹。
- 可以先用 `bilidl info <链接>` 查看列表和序号，再用 `-p` 选择。

## 常用选项

| 选项 | 说明 |
| --- | --- |
| `-a, --all` | 下载全部分 P、全集或列表全部条目 |
| `-p, --part` | 选择第几 P 或哪几项，例如 `2`、`1-3`、`1,3-5` |
| `-q, --quality` | 画质，默认 `best` 自动选最高可用；也可以写 `8k`、`4k`、`1080p60`、`1080p`、`720p`、`480p`、`360p` 等 |
| `--codec` | 视频编码：`auto`（默认，优先 AVC）、`avc`、`hevc` 或 `av1` |
| `--audio` | 音轨：`auto`、`best`、`192k`、`132k`、`64k`、`dolby`、`hires` 或 `none` |
| `--audio-only` | 只导出音频，不下载视频 |
| `-o, --output` | 保存文件夹；只选中一个文件时也可以写具体文件名 |
| `--subtitle` | 下载字幕并保存为 SRT 文件 |
| `--embed-subtitle` | 把字幕内嵌到视频里，同时保存 SRT |
| `--sub-lang` | 字幕语言，例如 `zh-CN`、`en-US` 或 `all` |
| `--cover` | 保存视频封面 |
| `--danmaku` | 保存弹幕 XML 文件 |
| `--save-info` | 保存视频信息和所选格式的 JSON 文件 |
| `-j, --jobs` | 同时下载几个任务，默认 1 |
| `--retries` | 单个文件下载失败后重试几次，默认 3 |
| `--overwrite` | 覆盖已经存在的文件；默认会跳过 |
| `--keep-temp` | 下载成功后也保留临时文件 |
| `--duration` | 直播录制时长，例如 `30s`、`10m`；不写或写 `0` 表示录到按 Ctrl+C |
| `--wait-live` | 直播还没开播时等待开播 |

画质和音轨以视频实际提供的为准。如果指定的清晰度不可用，程序会选择不高于该清晰度的最高可用画质并给出提示。登录、大会员、购买状态和地区都会影响可用清晰度，可以先用 `bilidl formats <链接>` 查看。

## 设置、预设与备份

命令行版和桌面版共用程序目录下的 `settings.json`。设置优先级是：命令行参数 > 设置文件 > 内置默认值。

```bash
bilidl settings show                    # 查看全部设置
bilidl settings set download.quality=1080p
bilidl settings get naming.template
bilidl settings reset naming            # 恢复某组默认值
bilidl settings export backup.json      # 导出设置
bilidl settings import backup.json      # 导入设置
bilidl settings preset save 收藏夹       # 保存下载预设
bilidl settings preset apply 收藏夹
bilidl download BV1GJ411x7h7 --preset 收藏夹
bilidl settings diagnostics             # 导出诊断信息（不含 Cookie）
```

可以设置的选项包括默认画质、编码、音轨、保存位置、文件命名、同时下载数量、失败重试、代理、多账号切换方式、字幕和附加文件、直播录制以及日志保留等。默认会按 UP 主共用同一个文件夹，不在每个视频下再建子文件夹；分 P 用标题或 BV 号加 P 序号区分。

## 文件与续传

- `settings.json`：设置文件，和桌面版共用。
- `config.json`：登录信息，包含 Cookie，请不要发给别人。
- `history.json`：下载记录，开启跳过已下载后用于避免重复下载。
- 下载文件默认保存到 `downloads/` 文件夹，可以用 `-o` 修改。
- 下载中断或失败时，临时文件会保存在输出目录下的 `.bilidl-tmp/` 中；重新运行同一条命令会继续断点续传，成功后再自动清理。

## 检查更新

```bash
bilidl update                         # 检查新版本
bilidl update --install               # 下载、校验并替换当前程序
bilidl update verify <文件>            # 校验文件的 SHA-256
```

如果程序无法自动替换，会提示手动下载地址。也可以随时查看 GitHub Releases 页面下载最新文件。

## 常见问题与注意事项

- 本工具只下载当前账号实际能获取的内容，不支持破解 DRM、付费内容或绕过地区限制。
- 没有字幕或接口没有返回字幕时，会跳过字幕而不会影响视频下载。
- 直播录制依赖 ffmpeg；停止录制后会自动保存为 MP4。如果强制结束程序，可能会留下未处理的临时文件。
- 哔哩哔哩接口或风控规则变化时，可能会提示登录失效或接口错误；可以重新登录、刷新 Cookie 或等待程序更新。
- 旧终端里二维码可能显示不完整，可以使用终端同时打印出的二维码链接在手机或浏览器中打开。
- 仅用于学习交流和保存你有权下载的内容，请遵守哔哩哔哩用户协议和相关版权规定。
