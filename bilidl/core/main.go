package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/spf13/cobra"
)

var (
	version     = "0.0.10"
	globalFlags = &GlobalFlags{}
)

// Main runs the bilidl command-line entry point.
func Main(appVersion string) {
	initKillOnCloseJob()
	if appVersion != "" {
		version = appVersion
	}
	if exe, err := os.Executable(); err == nil && exe != "" {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil && resolved != "" {
			exe = resolved
		}
		recoverExecutableUpdate(exe)
		reportPreviousUpdateFailure(exe)
	}
	root := newRootCmd()
	autoCheckUpdate(root)
	if err := root.Execute(); err != nil {
		if errors.Is(err, context.Canceled) {
			fmt.Fprintln(os.Stderr, "已取消（未完成的临时文件已保留，可重新运行断点续传）")
			os.Exit(130)
		}
		fmt.Fprintln(os.Stderr, "错误:", err)
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "bilidl",
		Short: "Bilibili 命令行视频下载工具（视频 / 番剧 / 课程 / 直播）",
		Long: `bilidl — Bilibili 全类型命令行下载工具

支持：
  • 普通投稿视频（含多 P）、UP 主投稿批量、收藏夹批量、番剧/影视（含花絮）、课程、直播间录制
  • 全画质（8K / 杜比视界 / HDR / SDR 增强 / 4K / 1080P60 / 1080P+ / 1080P / 720P / 480P / 360P / 240P）
  • 编码偏好（AVC / HEVC / AV1）、音轨选择（192K / 132K / 64K / 杜比全景声 / Hi-Res 无损）
  • 扫码登录、短信验证码登录与网页 Cookie 登录、Cookie 持久化与刷新
  • 字幕（转 SRT，可内嵌）、封面、弹幕 XML、元数据 JSON、断点续传、失败重试、批量并发
  • ffmpeg 混流与直播录制（ffmpeg 为必需依赖）

常用示例：
  bilidl login                                  扫码登录（bilidl login --sms 使用短信验证码登录）
  bilidl --cookie "SESSDATA=...; bili_jct=..." login  导入网页 Cookie 登录
  bilidl status                                 查看登录状态、Cookie 状态与 ffmpeg
  bilidl info BV1GJ411x7h7                      查看视频信息
  bilidl formats BV1GJ411x7h7                   查看该视频实际可用清晰度/编码/音轨
  bilidl download BV1GJ411x7h7 -q 1080p --cover --danmaku --save-info
  bilidl download https://www.bilibili.com/bangumi/play/ep341310 -q 1080p --all --subtitle
  bilidl download https://www.bilibili.com/cheese/play/ss61 -p 1-3 -q 720p
  bilidl download up:158597454 -q 1080p -p 1-5
  bilidl download https://space.bilibili.com/1725148588/favlist?fid=3487600088 -q 1080p
  bilidl download fav:3487600088 -q 1080p --cover --subtitle
  bilidl download live:22102223 --duration 30s
  bilidl download https://live.bilibili.com/22102223 -q best`,
		Version:       version,
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.PersistentFlags().StringVar(&globalFlags.ConfigPath, "config", "", "配置文件路径（默认: bilidl 可执行文件同目录下的 config.json，也可用 BILIDL_CONFIG）")
	root.PersistentFlags().StringVar(&globalFlags.Cookie, "cookie", "", "临时使用的 Cookie 字符串（如 \"SESSDATA=...; bili_jct=...\"）")
	root.PersistentFlags().StringVar(&globalFlags.CookieFile, "cookie-file", "", "Cookie 文件（支持 Cookie 头文本、JSON 数组/对象、Netscape cookies.txt）")
	root.PersistentFlags().StringVar(&globalFlags.Proxy, "proxy", "", "HTTP/SOCKS 代理，如 http://127.0.0.1:7890")
	root.PersistentFlags().StringVar(&globalFlags.FFmpeg, "ffmpeg", "", "ffmpeg 可执行文件路径（默认从 PATH 查找 ffmpeg）")
	root.PersistentFlags().StringVar(&globalFlags.UserAgent, "user-agent", "", "自定义 User-Agent（默认模拟桌面 Chrome）")
	root.PersistentFlags().StringVar(&globalFlags.StopFile, "stop-file", "", "外部控制：指定的文件出现时优雅停止当前任务（GUI 使用）")
	_ = root.PersistentFlags().MarkHidden("stop-file")
	root.PersistentFlags().BoolVar(&globalFlags.ProgressJSON, "progress-json", false, "以 JSON 行输出下载进度（GUI 使用）")
	_ = root.PersistentFlags().MarkHidden("progress-json")
	root.PersistentFlags().BoolVar(&globalFlags.NoUpdateCheck, "no-update-check", false, "跳过启动时的自动更新检查（GUI 子进程使用）")
	_ = root.PersistentFlags().MarkHidden("no-update-check")

	root.AddCommand(newLoginCmd())
	root.AddCommand(newAccountsCmd())
	root.AddCommand(newStatusCmd())
	root.AddCommand(newLogoutCmd())
	root.AddCommand(newRefreshCookieCmd())
	root.AddCommand(newInfoCmd())
	root.AddCommand(newFormatsCmd())
	root.AddCommand(newDownloadCmd())
	root.AddCommand(newSettingsCmd())
	root.AddCommand(newUpdateCmd())
	root.AddCommand(&cobra.Command{
		Use:   "version",
		Short: "显示版本号",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Printf("bilidl %s\n", version)
		},
	})
	return root
}

func withClient(fn func(ctx context.Context, cl *Client) error) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if stopFile := globalFlags.StopFile; stopFile != "" {
		go func() {
			ticker := time.NewTicker(200 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if _, err := os.Stat(stopFile); err == nil {
						stop()
						return
					}
				}
			}
		}()
	}
	cl, err := newClient(ctx, globalFlags)
	if err != nil {
		return err
	}
	return fn(ctx, cl)
}

func newLoginCmd() *cobra.Command {
	var forceQR bool
	var timeout time.Duration
	var smsOpts smsLoginOptions
	cmd := &cobra.Command{
		Use:   "login",
		Short: "登录（扫码登录 / 短信验证码登录 / 网页 Cookie 登录）",
		Long: `登录 B 站账号。

方式 1：扫码登录（默认）
  bilidl login                 已有有效登录态则直接显示；否则展示二维码
  bilidl login --qr            强制重新扫码登录

方式 2：短信验证码登录
  bilidl login --sms                       发送短信验证码并登录（需在浏览器完成官方极验验证）
  bilidl login --sms --phone 13800138000   直接指定手机号（不需要填写 +86）
  bilidl login --sms --phone 13800138000 --cid 86 --code 123456
  （--cid 为国际区号/国家代码，默认 86=中国大陆；香港 852、澳门 853、台湾 886、美国/加拿大 1；
    验证码 5 分钟有效，同一手机号 60 秒内只能发送一次）

方式 3：网页 Cookie
  bilidl --cookie "SESSDATA=...; bili_jct=...; DedeUserID=..." login
  bilidl --cookie-file cookies.json login
  （也支持浏览器插件导出的 JSON 数组、Netscape cookies.txt；也可把 --cookie/--cookie-file 放在 login 后面）

登录后 Cookie 保存在 bilidl 可执行文件同目录下的 config.json，
后续命令自动使用（可用 --config 或环境变量 BILIDL_CONFIG 另行指定）。`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return withClient(func(ctx context.Context, cl *Client) error {
				if smsOpts.JSON || smsOpts.Phase != "" {
					return runSMSLoginJSON(ctx, cl, smsOpts)
				}
				if smsOpts.sms {
					return runSMSLogin(ctx, cl, smsOpts)
				}
				if globalFlags.Cookie != "" || globalFlags.CookieFile != "" {
					return importCookies(ctx, cl, cl.snapshotCookies(), true)
				}
				if forceQR {
					return runQRLogin(ctx, cl, timeout)
				}
				return cmdLogin(ctx, cl, false, timeout)
			})
		},
	}
	cmd.Flags().BoolVar(&forceQR, "qr", false, "强制使用扫码登录")
	cmd.Flags().DurationVar(&timeout, "timeout", 180*time.Second, "扫码/极验等待超时时间")
	cmd.Flags().BoolVar(&smsOpts.sms, "sms", false, "使用手机短信验证码登录")
	cmd.Flags().StringVar(&smsOpts.Phone, "phone", "", "短信登录手机号（不需要填写 +86，配合 --sms）")
	cmd.Flags().IntVar(&smsOpts.CID, "cid", 86, "短信登录国际区号/国家代码（86=中国大陆，852=香港，853=澳门，886=台湾，1=美国/加拿大）")
	cmd.Flags().StringVar(&smsOpts.Code, "code", "", "短信验证码（不填则在发送后交互输入）")
	cmd.Flags().StringVar(&smsOpts.Validate, "validate", "", "极验 validate（无浏览器环境时手动传入，跳过本地验证页）")
	cmd.Flags().StringVar(&smsOpts.Seccode, "seccode", "", "极验 seccode（与 --validate 配合使用）")
	cmd.Flags().BoolVar(&smsOpts.JSON, "sms-json", false, "以 JSON 输出短信登录步骤结果（GUI 使用）")
	cmd.Flags().StringVar(&smsOpts.Phase, "sms-phase", "", "短信登录步骤：captcha / send / verify（GUI 使用）")
	cmd.Flags().StringVar(&smsOpts.CaptchaToken, "captcha-token", "", "极验 token（GUI 使用）")
	cmd.Flags().StringVar(&smsOpts.CaptchaChallenge, "captcha-challenge", "", "极验 challenge（GUI 使用）")
	cmd.Flags().StringVar(&smsOpts.CaptchaKey, "captcha-key", "", "发送短信返回的 captcha_key（GUI 使用）")
	_ = cmd.Flags().MarkHidden("sms-json")
	_ = cmd.Flags().MarkHidden("sms-phase")
	_ = cmd.Flags().MarkHidden("captcha-token")
	_ = cmd.Flags().MarkHidden("captcha-challenge")
	_ = cmd.Flags().MarkHidden("captcha-key")
	return cmd
}

func newStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "查看登录状态、Cookie 状态与 ffmpeg",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return withClient(func(ctx context.Context, cl *Client) error {
				return cmdStatus(ctx, cl)
			})
		},
	}
}

func newLogoutCmd() *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:   "logout",
		Short: "退出当前账号（--all 清除全部已保存账号）",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return withClient(func(ctx context.Context, cl *Client) error {
				return cmdLogout(cl, all)
			})
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "退出并清除账号池中的全部账号")
	return cmd
}

func newRefreshCookieCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "refresh-cookie",
		Short: "使用 refresh_token 刷新网页 Cookie（需先扫码登录）",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return withClient(func(ctx context.Context, cl *Client) error {
				return cmdRefreshCookie(ctx, cl)
			})
		},
	}
}

func newInfoCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "info <url|id>",
		Short: "查看视频/UP主/收藏夹/番剧/课程/直播信息（不下载）",
		Example: `  bilidl info BV1GJ411x7h7
  bilidl info https://www.bilibili.com/bangumi/play/ep341310
  bilidl info https://www.bilibili.com/cheese/play/ss61
  bilidl info https://space.bilibili.com/158597454
  bilidl info fav:3487600088
  bilidl info 22102223`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return withClient(func(ctx context.Context, cl *Client) error {
				// info shows all pages/episodes so the user can choose with -p.
				var res *Resolved
				if err := RunWithAccountFailover(ctx, cl, func() error {
					var e error
					res, e = ResolveTarget(ctx, cl, args[0], ResolveOptions{All: true, IncludeExtra: true})
					return e
				}); err != nil {
					return err
				}
				printResolvedInfo(res)
				if res.Kind != "live" && len(res.Tasks) > 0 {
					var play *PlayData
					if err := RunWithAccountFailover(ctx, cl, func() error {
						var e error
						play, e = res.Tasks[0].Fetch(ctx)
						return e
					}); err == nil && play != nil {
						printQuickQualitySummary(play)
					}
				}
				if res.Kind != "live" {
					fmt.Println("\n提示: 使用 `bilidl formats <链接> [-p 序号]` 查看对应条目完整的清晰度/编码/音轨列表；")
					fmt.Println("      使用 `bilidl download <链接> [-p 序号] [-q 画质]` 下载（默认 best 最高可用画质）。")
				} else {
					fmt.Println("\n提示: 使用 `bilidl formats <直播间号>` 查看直播清晰度与协议；使用 `bilidl download <直播间号> --duration 30s` 录制。")
				}
				return nil
			})
		},
	}
}

func newFormatsCmd() *cobra.Command {
	opts := defaultDownloadOptions()
	opts.Output = "downloads"
	opts.ListFormats = true
	cmd := &cobra.Command{
		Use:   "formats <url|id>",
		Short: "列出对应视频实际可用的清晰度、编码、音轨（不下载）",
		Example: `  bilidl formats BV1GJ411x7h7
  bilidl formats BV1GJ411x7h7 -p 2
  bilidl formats up:158597454 -p 1
  bilidl formats fav:3487600088 -p 1
  bilidl formats https://www.bilibili.com/bangumi/play/ep341310 -q 4k
  bilidl formats live:22102223`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if st, _, err := loadSettings(globalFlags); err == nil {
				if err := applyDownloadSettings(cmd, &opts, st); err != nil {
					return err
				}
			}
			if opts.All && opts.PartSpec != "" {
				return errors.New("--all 与 --part 不能同时使用")
			}
			opts.ListFormats = true
			return withClient(func(ctx context.Context, cl *Client) error {
				return runDownload(ctx, cl, []string{args[0]}, opts)
			})
		},
	}
	cmd.Flags().BoolVarP(&opts.All, "all", "a", false, "列出全部分P/全集（番剧/课程）")
	cmd.Flags().StringVarP(&opts.PartSpec, "part", "p", "", "选择分P/剧集序号，如 1,3-5")
	cmd.Flags().BoolVar(&opts.IncludeExtras, "include-extras", false, "配合 --all 包含番剧花絮/PV 等")
	cmd.Flags().StringVarP(&opts.Quality, "quality", "q", "best", "按所选清晰度计算推荐预览：best/8k/dolby/hdr/sdr/4k/1080p60/1080p+/1080p/720p60/720p/480p/360p/240p 或 qn 数字（默认 best）")
	cmd.Flags().StringVar(&opts.Codec, "codec", "auto", "编码偏好: auto/avc/hevc/av1（默认 auto，优先 AVC 兼容性）")
	cmd.Flags().StringVar(&opts.Audio, "audio", "auto", "音轨偏好: auto/best/192k/132k/64k/dolby/hires/none")
	cmd.Flags().BoolVar(&opts.AudioOnly, "audio-only", false, "音频模式预览")
	cmd.Flags().BoolVar(&opts.WaitLive, "wait-live", false, "直播未开播时等待开播后再列格式")
	return cmd
}

func newDownloadCmd() *cobra.Command {
	opts := defaultDownloadOptions()
	var presetName string

	cmd := &cobra.Command{
		Use:   "download <url|id> [url|id ...]",
		Short: "下载视频/UP主投稿/收藏夹/番剧/课程，或录制直播",
		Long: `下载 B 站视频、UP 主投稿列表、收藏夹、番剧/影视、课程，或录制直播间。

画质说明：
  默认 -q best 会自动选择该视频实际可用的最高画质（8K > 杜比视界 > HDR > SDR增强 > 4K > 1080P60 > 1080P+ > 1080P > ...）。
  可用 ` + "`bilidl formats <链接>`" + ` 查看对应视频实际提供的清晰度/编码/音轨，再用 -q 指定。

输出说明：
  默认输出到 downloads/；多 P/多集下载时按标题建立子目录。
  -o 可以是目录，也可以是单个文件（仅选中一项时可指定为 .mp4/.mkv/.m4a 等文件路径）。
  已存在同名文件默认跳过，加 --overwrite 覆盖。失败时 .part 与临时文件会保留，重新运行可断点续传。

选项联动：
  --include-extras 需要配合 --all；--sub-lang 需要配合 --subtitle 或 --embed-subtitle。
  --audio-only 不能与 --audio none / --embed-subtitle / --danmaku 同时使用。
  --duration / --live-format / --wait-live 仅用于直播；直播不支持 --audio-only、字幕、弹幕或选集/全集。`,
		Example: `  # 普通视频（默认最高画质）
  bilidl download BV1GJ411x7h7

  # 指定画质/编码/音轨 + 封面 + 弹幕 + 元数据 + 中文字幕（并内嵌）
  bilidl download BV1GJ411x7h7 -q 1080p --codec avc --audio 192k --cover --danmaku --save-info --subtitle --embed-subtitle

  # 下载全部分P（并发 2）
  bilidl download BV1GJ411x7h7 --all -j 2 -o downloads/myvideos

  # 音轨提取（Hi-Res 无损 / 普通 192K）
  bilidl download BV1GJ411x7h7 --audio-only --audio hires -o song.flac

  # 番剧：单集 / 全集 / 带花絮；指定单集链接
  bilidl download https://www.bilibili.com/bangumi/play/ep341310 -q 1080p
  bilidl download https://www.bilibili.com/bangumi/play/ss34430 --all --include-extras --subtitle
  bilidl download ep341310 -p 1-3

  # 课程
  bilidl download https://www.bilibili.com/cheese/play/ss61 -p 1-3

  # UP 主投稿批量（默认全部；-p 可选条目范围）
  bilidl download https://space.bilibili.com/158597454 -q 1080p -j 2
  bilidl download up:158597454 -p 1-5

  # 收藏夹批量（默认全部；Cookie 登录后可访问自己的收藏夹）
  bilidl download https://space.bilibili.com/1725148588/favlist?fid=3487600088 -q 1080p
  bilidl download fav:3487600088 --cover --subtitle

  # 直播录制（时长 30 秒；不带 --duration 则录到 Ctrl+C 后自动封装 mp4）
  bilidl download live:22102223 --duration 30s -o live.mp4
  bilidl download https://live.bilibili.com/22102223 -q best --live-format ts

  # 只查看某视频实际可用清晰度
  bilidl download BV1GJ411x7h7 --list-formats`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			st, _, err := loadSettings(globalFlags)
			if err != nil {
				return err
			}
			if err := applyDownloadSettings(cmd, &opts, st); err != nil {
				return err
			}
			if opts.All && opts.PartSpec != "" {
				return errors.New("--all 与 --part 不能同时使用")
			}
			if opts.LiveFormat == "" {
				opts.LiveFormat = "ts"
			}
			opts.LiveFormatExplicit = cmd.Flags().Changed("live-format")
			opts.WaitLiveExplicit = cmd.Flags().Changed("wait-live") && opts.WaitLive
			opts.QualityExplicit = cmd.Flags().Changed("quality")
			opts.CodecExplicit = cmd.Flags().Changed("codec")
			return withClient(func(ctx context.Context, cl *Client) error {
				if opts.TimeoutSec > 0 {
					cl.settings.Network.ReadTimeoutSec = opts.TimeoutSec
				}
				cl.speedLimitKB = opts.SpeedLimitKB
				cl.segments = opts.Segments
				return runDownload(ctx, cl, args, opts)
			})
		},
	}

	cmd.Flags().BoolVarP(&opts.All, "all", "a", false, "下载全部分P / 全集（番剧、课程）；对 UP 主 / 收藏夹为全部条目")
	cmd.Flags().StringVarP(&opts.PartSpec, "part", "p", "", "选择分P/剧集序号，或 UP 主/收藏夹条目序号，如 1、3-5、1,3-5（默认当前P/第1集）")
	cmd.Flags().BoolVar(&opts.IncludeExtras, "include-extras", false, "配合 --all 同时下载番剧花絮/PV 等额外内容")
	cmd.Flags().StringVarP(&opts.Quality, "quality", "q", "best", "画质（默认 best=该视频最高可用）：best/8k/dolby/hdr/sdr/4k/1080p60/1080p+/1080p/720p60/720p/480p/360p/240p 或 qn 数字")
	cmd.Flags().StringVar(&opts.Codec, "codec", "auto", "编码偏好: auto/avc/hevc/av1（默认 auto，优先 AVC 兼容性）")
	cmd.Flags().StringVar(&opts.Audio, "audio", "auto", "音轨偏好: auto/best/192k/132k/64k/dolby/hires/none（默认 auto=最高码率普通音轨，必要时可加 dolby/hires）")
	cmd.Flags().BoolVar(&opts.AudioOnly, "audio-only", false, "仅下载音频（普通音轨输出 m4a，Hi-Res 无损输出 flac）")
	cmd.Flags().StringVarP(&opts.Output, "output", "o", "downloads", "输出目录；仅单个条目时也可指定文件路径，如 video.mp4")
	cmd.Flags().BoolVar(&opts.Subtitle, "subtitle", false, "下载字幕并转为 SRT（默认选择中文字幕，可用 --sub-lang 指定）")
	cmd.Flags().StringVar(&opts.SubLang, "sub-lang", "", "字幕语言（如 zh-CN、zh-Hans、en-US、ai-zh；all 表示全部）")
	cmd.Flags().BoolVar(&opts.EmbedSubtitle, "embed-subtitle", false, "将首选字幕内嵌到输出视频（自动获取字幕并同时保存 SRT）")
	cmd.Flags().BoolVar(&opts.Cover, "cover", false, "下载封面")
	cmd.Flags().BoolVar(&opts.Danmaku, "danmaku", false, "下载弹幕 XML（普通视频/番剧/课程支持）")
	cmd.Flags().BoolVar(&opts.SaveInfo, "save-info", false, "保存视频元数据与所选流信息 JSON")
	cmd.Flags().BoolVar(&opts.ListFormats, "list-formats", false, "只列出该视频实际可用清晰度/编码/音轨，不下载（等同 formats 命令）")
	cmd.Flags().IntVarP(&opts.Jobs, "jobs", "j", 1, "批量下载并发数（默认 1）")
	cmd.Flags().IntVar(&opts.Retries, "retries", 3, "单个文件失败重试次数（默认 3）")
	cmd.Flags().BoolVar(&opts.Overwrite, "overwrite", false, "覆盖已存在的输出文件")
	cmd.Flags().BoolVar(&opts.KeepTemp, "keep-temp", false, "保留临时文件（默认成功后清理）")
	cmd.Flags().DurationVar(&opts.Duration, "duration", 0, "直播录制时长，如 30s、10m（默认 0=录制到 Ctrl+C）")
	cmd.Flags().StringVar(&opts.LiveFormat, "live-format", "ts", "直播录制临时格式: ts / flv（结束后均自动封装为 -o 指定的容器，默认 mp4）")
	cmd.Flags().BoolVar(&opts.WaitLive, "wait-live", false, "直播未开播时持续等待开播（间隔由 live.poll_interval_sec 决定，默认 10 秒）")
	cmd.Flags().StringVar(&opts.Template, "template", "", "命名模板（覆盖 settings.json；支持 {title} {part} {p} {label} {bv} {up} {date} {quality} {type}，/ 可分目录）")
	cmd.Flags().StringVar(&opts.FolderMode, "folder-mode", "uploader", "文件夹模式: uploader=按 UP 主共用文件夹（默认）/ source=按合集/来源标题")
	cmd.Flags().StringVar(&opts.Conflict, "conflict", "skip", "同名文件冲突处理: skip（跳过）/ rename（自动重命名）/ overwrite（覆盖）；--overwrite 等同 overwrite")
	cmd.Flags().BoolVar(&opts.Dedupe, "dedupe", false, "自动跳过已下载记录中且文件仍存在的视频")
	cmd.Flags().StringVar(&opts.TempDir, "temp-dir", "", "临时文件目录（默认使用输出目录下的 .bilidl-tmp）")
	cmd.Flags().StringVar(&opts.DanmakuFormat, "danmaku-format", "xml", "弹幕保存格式: xml（默认）/ ass")
	cmd.Flags().IntVar(&opts.Segments, "segments", 1, "单文件分片下载数（1=关闭，2–16 并行 Range 分片）")
	cmd.Flags().IntVar(&opts.SpeedLimitKB, "speed-limit", 0, "单文件限速（KB/s，0=不限速）")
	cmd.Flags().IntVar(&opts.DiskWarnGB, "disk-warn", 2, "磁盘剩余空间低于该值时提醒（GB，0=关闭）")
	cmd.Flags().IntVar(&opts.TimeoutSec, "request-timeout", 45, "单次 API 请求超时（秒）")
	cmd.Flags().BoolVar(&opts.NoQualityFallback, "no-quality-fallback", false, "请求的清晰度不可用时直接报错，不自动回退到较低清晰度")
	cmd.Flags().IntVar(&opts.SegmentMinutes, "live-segment-minutes", 0, "直播录制分段时长（分钟，0=不分段）")
	cmd.Flags().IntVar(&opts.PollIntervalSec, "live-poll", 10, "等待直播开播时的轮询间隔（秒）")
	cmd.Flags().StringVar(&opts.Container, "container", "mp4", "视频输出容器: mp4（默认）/ mkv")
	cmd.Flags().StringVar(&opts.AudioFormat, "audio-format", "", "仅音频输出格式: 自动（默认，普通 m4a / Hi-Res flac）/ m4a / flac / mp3 / aac / wav")
	cmd.Flags().BoolVar(&opts.StopOnError, "stop-on-error", false, "批量下载遇到第一个失败后停止后续条目")
	cmd.Flags().StringVar(&presetName, "preset", "", "使用指定下载预设（覆盖 settings.json 中下载/命名/附加分组，显式命令行参数仍优先）")
	return cmd
}
