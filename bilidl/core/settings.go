package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/NNNH-code/bili-dl/bilidl/settings"
	"github.com/spf13/cobra"
)

func effectiveConfigPath(f *GlobalFlags) string {
	if f != nil && strings.TrimSpace(f.ConfigPath) != "" {
		return f.ConfigPath
	}
	return defaultConfigPath()
}

func settingsPathFor(f *GlobalFlags) string {
	return settings.PathForConfig(effectiveConfigPath(f))
}

// loadSettings reads settings.json associated with the active config path.
func loadSettings(f *GlobalFlags) (settings.Settings, string, error) {
	p := settingsPathFor(f)
	st, err := settings.Load(p)
	return st, p, err
}

func newSettingsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "settings",
		Short: "查看和修改持久化设置（下载默认值、保存命名、网络、直播、高级等）",
		Long: `查看和修改 bilidl 的设置。设置保存在 config.json 同目录的 settings.json 中
（可用 --config 或 BILIDL_SETTINGS 改变位置）。

设置优先级：命令行参数 / 下载卡片当前任务修改 > settings.json 中的下载默认值 > 内置默认值。

示例：
  bilidl settings                              查看全部设置
  bilidl settings show --json                  以 JSON 查看
  bilidl settings path                         显示设置文件路径
  bilidl settings get download.quality         读取单项
  bilidl settings set download.quality=1080p download.jobs=2
  bilidl settings reset                        全部恢复默认
  bilidl settings reset --group naming         只恢复「保存与命名」分组
  bilidl settings reset naming.folder_mode     只恢复单项
  bilidl settings export my-settings.json      导出设置
  bilidl settings import my-settings.json      从文件导入并校验
  bilidl settings preset list                  查看下载预设
  bilidl settings preset save 收藏              把当前下载/命名/附加设置保存为预设
  bilidl settings preset apply 收藏             应用预设
  bilidl settings preset delete 收藏            删除预设`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			st, p, err := loadSettings(globalFlags)
			if err != nil {
				return err
			}
			_ = p
			printSettingsHuman(st)
			return nil
		},
	}
	cmd.AddCommand(newSettingsShowCmd(), newSettingsPathCmd(), newSettingsGetCmd(), newSettingsSetCmd(), newSettingsResetCmd(), newSettingsExportCmd(), newSettingsImportCmd(), newSettingsPresetCmd(), newSettingsDiagnosticsCmd())
	return cmd
}

func newSettingsShowCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "show",
		Short: "显示全部设置",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			st, _, err := loadSettings(globalFlags)
			if err != nil {
				return err
			}
			if asJSON {
				b, err := json.MarshalIndent(st, "", "  ")
				if err != nil {
					return err
				}
				fmt.Println(string(b))
				return nil
			}
			printSettingsHuman(st)
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "输出 JSON")
	return cmd
}

func newSettingsPathCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "path",
		Short: "显示设置文件路径",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Println(settingsPathFor(globalFlags))
		},
	}
}

func newSettingsGetCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "get <section.field>",
		Short: "读取一个设置项，如 download.quality",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			st, _, err := loadSettings(globalFlags)
			if err != nil {
				return err
			}
			v, err := st.GetKey(args[0])
			if err != nil {
				return err
			}
			fmt.Println(v)
			return nil
		},
	}
}

func newSettingsSetCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "set <section.field>=<value> [...]",
		Short: "修改一个或多个设置项并保存（自动校验）",
		Example: `  bilidl settings set download.quality=1080p download.codec=hevc
  bilidl settings set naming.folder_mode=uploader naming.conflict=rename
  bilidl settings set network.proxy=socks5://127.0.0.1:1080`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			st, p, err := loadSettings(globalFlags)
			if err != nil {
				return err
			}
			pairs := make([][2]string, 0, len(args))
			for i := 0; i < len(args); i++ {
				a := args[i]
				if eq := strings.IndexByte(a, '='); eq >= 0 {
					pairs = append(pairs, [2]string{strings.TrimSpace(a[:eq]), strings.TrimSpace(a[eq+1:])})
					continue
				}
				if i+1 >= len(args) {
					return fmt.Errorf("设置项 %q 缺少值（示例: %s=...）", a, a)
				}
				i++
				pairs = append(pairs, [2]string{strings.TrimSpace(a), strings.TrimSpace(args[i])})
			}
			// Work on a copy so a failed multi-key update never partially saves.
			next := st
			for _, kv := range pairs {
				if err := next.SetKey(kv[0], kv[1]); err != nil {
					return err
				}
			}
			if err := settings.Save(p, next); err != nil {
				return fmt.Errorf("保存设置失败: %w", err)
			}
			for _, kv := range pairs {
				v, _ := next.GetKey(kv[0])
				fmt.Printf("已设置 %s = %s\n", kv[0], v)
			}
			fmt.Printf("设置已保存: %s\n", p)
			return nil
		},
	}
}

func newSettingsResetCmd() *cobra.Command {
	var group string
	cmd := &cobra.Command{
		Use:   "reset [section | section.field]",
		Short: "恢复默认值（全部 / 整个分组 / 单个设置项）",
		Example: `  bilidl settings reset
  bilidl settings reset naming
  bilidl settings reset naming.folder_mode
  bilidl settings reset --group download`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			st, p, err := loadSettings(globalFlags)
			if err != nil {
				return err
			}
			target := strings.TrimSpace(group)
			if len(args) == 1 {
				if target != "" && target != args[0] {
					return errors.New("请只提供位置参数或 --group 之一")
				}
				target = args[0]
			}
			if strings.Contains(target, ".") {
				v, err := settings.Defaults().GetKey(target)
				if err != nil {
					return err
				}
				if err := st.SetKey(target, v); err != nil {
					return err
				}
			} else if err := st.ResetSection(target); err != nil {
				return err
			}
			if err := settings.Save(p, st); err != nil {
				return fmt.Errorf("保存设置失败: %w", err)
			}
			if target == "" {
				fmt.Println("已恢复全部设置为默认值")
			} else {
				fmt.Printf("已恢复默认值: %s\n", target)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&group, "group", "", "只重置指定分组: general/download/naming/extras/network/accounts/live/advanced")
	return cmd
}

func newSettingsExportCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "export <file>",
		Short: "导出设置到 JSON 文件",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			st, _, err := loadSettings(globalFlags)
			if err != nil {
				return err
			}
			b, err := json.MarshalIndent(st, "", "  ")
			if err != nil {
				return err
			}
			b = append(b, '\n')
			if err := os.WriteFile(args[0], b, 0o600); err != nil {
				return err
			}
			fmt.Printf("已导出设置到 %s\n", args[0])
			return nil
		},
	}
}

func newSettingsImportCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "import <file>",
		Short: "从 JSON 文件导入设置（校验后覆盖）",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			b, err := os.ReadFile(args[0])
			if err != nil {
				return err
			}
			st := settings.Defaults()
			if err := json.Unmarshal(b, &st); err != nil {
				return fmt.Errorf("导入文件格式错误: %w", err)
			}
			if err := st.Normalize(); err != nil {
				return fmt.Errorf("导入的设置无效: %w", err)
			}
			p := settingsPathFor(globalFlags)
			if err := settings.Save(p, st); err != nil {
				return fmt.Errorf("保存设置失败: %w", err)
			}
			fmt.Printf("已从 %s 导入设置并保存到 %s\n", args[0], p)
			return nil
		},
	}
}

func printSettingsHuman(st settings.Settings) {
	fmt.Println("常规")
	fmt.Printf("  general.theme               %s\n", st.General.Theme)
	fmt.Printf("  general.start_maximized     %t\n", st.General.StartMaximized)
	fmt.Printf("  general.minimize_to_tray    %t\n", st.General.MinimizeToTray)
	fmt.Printf("  general.single_instance     %t\n", st.General.SingleInstance)
	fmt.Printf("  general.completion_notify   %t\n", st.General.CompletionNotify)
	fmt.Printf("  general.completion_open_dir %t\n", st.General.CompletionOpenDir)
	fmt.Printf("  general.autostart           %t\n", st.General.AutoStart)
	fmt.Printf("  general.webhook_url         %s\n", displayEmpty(st.General.WebhookURL, "（未设置）"))
	fmt.Println("下载")
	fmt.Printf("  download.quality              %s\n", st.Download.Quality)
	fmt.Printf("  download.codec                %s\n", st.Download.Codec)
	fmt.Printf("  download.audio                %s\n", st.Download.Audio)
	fmt.Printf("  download.audio_only           %t\n", st.Download.AudioOnly)
	fmt.Printf("  download.all_pages            %t\n", st.Download.AllPages)
	fmt.Printf("  download.jobs                 %d\n", st.Download.Jobs)
	fmt.Printf("  download.retries              %d\n", st.Download.Retries)
	fmt.Printf("  download.timeout_sec          %d\n", st.Download.TimeoutSec)
	fmt.Printf("  download.segments             %d\n", st.Download.Segments)
	fmt.Printf("  download.speed_limit_kb       %d\n", st.Download.SpeedLimitKB)
	fmt.Printf("  download.disk_warn_gb         %d\n", st.Download.DiskWarnGB)
	fmt.Printf("  download.auto_quality_fallback %t\n", st.Download.AutoQualityFallback)
	fmt.Printf("  download.container            %s\n", st.Download.Container)
	fmt.Printf("  download.audio_format         %s\n", displayEmpty(st.Download.AudioFormat, "（自动）"))
	fmt.Printf("  download.stop_on_error        %t\n", st.Download.StopOnError)
	fmt.Println("保存与命名")
	fmt.Printf("  naming.default_dir    %s\n", displayEmpty(st.Naming.DefaultDir, "（默认 downloads）"))
	fmt.Printf("  naming.folder_mode    %s\n", st.Naming.FolderMode)
	fmt.Printf("  naming.template       %s\n", displayEmpty(st.Naming.Template, "（内置默认）"))
	fmt.Printf("  naming.conflict       %s\n", st.Naming.Conflict)
	fmt.Printf("  naming.dedupe         %t\n", st.Naming.Dedupe)
	fmt.Printf("  naming.temp_dir       %s\n", displayEmpty(st.Naming.TempDir, "（默认）"))
	fmt.Println("字幕与附加")
	fmt.Printf("  extras.subtitle       %t\n", st.Extras.Subtitle)
	fmt.Printf("  extras.sub_lang       %s\n", displayEmpty(st.Extras.SubLang, "（默认中文优先）"))
	fmt.Printf("  extras.embed_subtitle %t\n", st.Extras.EmbedSubtitle)
	fmt.Printf("  extras.cover          %t\n", st.Extras.Cover)
	fmt.Printf("  extras.danmaku        %t\n", st.Extras.Danmaku)
	fmt.Printf("  extras.danmaku_format %s\n", st.Extras.DanmakuFormat)
	fmt.Printf("  extras.save_info      %t\n", st.Extras.SaveInfo)
	fmt.Println("网络与账号")
	fmt.Printf("  network.proxy                    %s\n", displayEmpty(st.Network.Proxy, "（不使用）"))
	fmt.Printf("  network.user_agent               %s\n", displayEmpty(st.Network.UserAgent, "（内置 Chrome UA）"))
	fmt.Printf("  network.request_interval_min_ms  %d\n", st.Network.RequestIntervalMinMS)
	fmt.Printf("  network.request_interval_max_ms  %d\n", st.Network.RequestIntervalMaxMS)
	fmt.Printf("  network.retry_backoff            %s\n", st.Network.RetryBackoff)
	fmt.Printf("  network.retry_max_wait_sec       %d\n", st.Network.RetryMaxWaitSec)
	fmt.Printf("  network.connect_timeout_sec      %d\n", st.Network.ConnectTimeoutSec)
	fmt.Printf("  network.read_timeout_sec         %d\n", st.Network.ReadTimeoutSec)
	fmt.Printf("  accounts.rotation                %s\n", st.Accounts.Rotation)
	fmt.Printf("  accounts.auto_switch_412         %t\n", st.Accounts.AutoSwitch412)
	fmt.Printf("  accounts.auto_refresh_cookie     %t\n", st.Accounts.AutoRefreshCookie)
	fmt.Printf("  accounts.health_check_on_start   %t\n", st.Accounts.HealthCheckOnStart)
	fmt.Println("直播")
	fmt.Printf("  live.wait_live        %t\n", st.Live.WaitLive)
	fmt.Printf("  live.poll_interval_sec %d\n", st.Live.PollIntervalSec)
	fmt.Printf("  live.segment_minutes  %d\n", st.Live.SegmentMinutes)
	fmt.Printf("  live.format           %s\n", st.Live.Format)
	fmt.Println("高级与诊断")
	fmt.Printf("  advanced.ffmpeg              %s\n", displayEmpty(st.Advanced.FFmpeg, "（PATH 中的 ffmpeg）"))
	fmt.Printf("  advanced.log_level           %s\n", st.Advanced.LogLevel)
	fmt.Printf("  advanced.log_retention_days  %d\n", st.Advanced.LogRetentionDays)
	fmt.Println("下载预设")
	if len(st.Presets) == 0 {
		fmt.Println("  （无）")
	} else {
		for _, p := range st.Presets {
			fmt.Printf("  %s: quality=%s codec=%s audio=%s container=%s folder=%s\n", p.Name, p.Download.Quality, p.Download.Codec, p.Download.Audio, p.Download.Container, p.Naming.FolderMode)
		}
	}
}

func displayEmpty(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}

// applyDownloadSettings fills download options from settings.json for flags
// the user did not explicitly pass. Explicit command-line flags win.
func applyDownloadSettings(cmd *cobra.Command, opts *DownloadOptions, st settings.Settings) error {
	changed := func(name string) bool { return cmd.Flags().Changed(name) }
	if changed("preset") {
		name, _ := cmd.Flags().GetString("preset")
		if strings.TrimSpace(name) != "" {
			if err := st.ApplyPreset(name); err != nil {
				return err
			}
		}
	}
	if !changed("all") {
		opts.All = st.Download.AllPages
	}
	if !changed("quality") {
		opts.Quality = st.Download.Quality
	}
	if !changed("codec") {
		opts.Codec = st.Download.Codec
	}
	if !changed("audio") {
		opts.Audio = st.Download.Audio
	}
	if !changed("audio-only") {
		opts.AudioOnly = st.Download.AudioOnly
	}
	if !changed("output") && strings.TrimSpace(st.Naming.DefaultDir) != "" {
		opts.Output = st.Naming.DefaultDir
	}
	if !changed("subtitle") {
		opts.Subtitle = st.Extras.Subtitle
	}
	if !changed("embed-subtitle") {
		opts.EmbedSubtitle = st.Extras.EmbedSubtitle
	}
	if !changed("cover") {
		opts.Cover = st.Extras.Cover
	}
	if !changed("danmaku") {
		opts.Danmaku = st.Extras.Danmaku
	}
	if !changed("save-info") {
		opts.SaveInfo = st.Extras.SaveInfo
	}
	if !changed("sub-lang") && strings.TrimSpace(st.Extras.SubLang) != "" && (opts.Subtitle || opts.EmbedSubtitle) {
		opts.SubLang = st.Extras.SubLang
	}
	if !changed("danmaku-format") {
		opts.DanmakuFormat = st.Extras.DanmakuFormat
	}
	if !changed("jobs") {
		opts.Jobs = st.Download.Jobs
	}
	if !changed("retries") {
		opts.Retries = st.Download.Retries
	}
	if !changed("live-format") {
		opts.LiveFormat = st.Live.Format
	}
	if !changed("wait-live") {
		opts.WaitLive = st.Live.WaitLive
	}
	if !changed("live-segment-minutes") {
		opts.SegmentMinutes = st.Live.SegmentMinutes
	}
	if !changed("live-poll") {
		opts.PollIntervalSec = st.Live.PollIntervalSec
	}
	if !changed("template") {
		opts.Template = st.Naming.Template
	}
	if !changed("folder-mode") {
		opts.FolderMode = st.Naming.FolderMode
	}
	if !changed("conflict") && !changed("overwrite") {
		opts.Conflict = st.Naming.Conflict
		if opts.Conflict == "overwrite" {
			opts.Overwrite = true
		}
	}
	if !changed("dedupe") {
		opts.Dedupe = st.Naming.Dedupe
	}
	if !changed("temp-dir") {
		opts.TempDir = st.Naming.TempDir
	}
	if !changed("segments") {
		opts.Segments = st.Download.Segments
	}
	if !changed("speed-limit") {
		opts.SpeedLimitKB = st.Download.SpeedLimitKB
	}
	if !changed("disk-warn") {
		opts.DiskWarnGB = st.Download.DiskWarnGB
	}
	if !changed("request-timeout") {
		opts.TimeoutSec = st.Download.TimeoutSec
	}
	if !changed("no-quality-fallback") {
		opts.NoQualityFallback = !st.Download.AutoQualityFallback
	}
	if !changed("container") {
		opts.Container = st.Download.Container
	}
	if !changed("audio-format") {
		opts.AudioFormat = st.Download.AudioFormat
	}
	if !changed("stop-on-error") {
		opts.StopOnError = st.Download.StopOnError
	}
	return nil
}

func newSettingsPresetCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "preset",
		Short: "管理下载预设（保存/应用/删除当前下载、命名与附加设置）",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			st, _, err := loadSettings(globalFlags)
			if err != nil {
				return err
			}
			if len(st.Presets) == 0 {
				fmt.Println("暂无下载预设")
				return nil
			}
			for _, p := range st.Presets {
				fmt.Printf("%s  (画质=%s 编码=%s 格式=%s)\n", p.Name, p.Download.Quality, p.Download.Codec, p.Download.Container)
			}
			return nil
		},
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "列出下载预设",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			st, _, err := loadSettings(globalFlags)
			if err != nil {
				return err
			}
			if len(st.Presets) == 0 {
				fmt.Println("暂无下载预设")
				return nil
			}
			for _, p := range st.Presets {
				fmt.Printf("%s\t画质=%s\t编码=%s\t音轨=%s\t容器=%s\t文件夹=%s\n", p.Name, p.Download.Quality, p.Download.Codec, p.Download.Audio, p.Download.Container, p.Naming.FolderMode)
			}
			return nil
		},
	}, &cobra.Command{
		Use:   "save <名称>",
		Short: "把当前下载/命名/附加设置保存为预设",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			st, p, err := loadSettings(globalFlags)
			if err != nil {
				return err
			}
			if err := st.SavePreset(args[0]); err != nil {
				return err
			}
			if err := settings.Save(p, st); err != nil {
				return err
			}
			fmt.Printf("已保存下载预设: %s\n", strings.TrimSpace(args[0]))
			return nil
		},
	}, &cobra.Command{
		Use:   "apply <名称>",
		Short: "应用下载预设（覆盖下载/命名/附加分组）",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			st, p, err := loadSettings(globalFlags)
			if err != nil {
				return err
			}
			if err := st.ApplyPreset(args[0]); err != nil {
				return err
			}
			if err := settings.Save(p, st); err != nil {
				return err
			}
			fmt.Printf("已应用下载预设: %s\n", strings.TrimSpace(args[0]))
			return nil
		},
	}, &cobra.Command{
		Use:   "delete <名称>",
		Short: "删除下载预设",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			st, p, err := loadSettings(globalFlags)
			if err != nil {
				return err
			}
			if !st.DeletePreset(args[0]) {
				return fmt.Errorf("未找到下载预设 %q", args[0])
			}
			if err := settings.Save(p, st); err != nil {
				return err
			}
			fmt.Printf("已删除下载预设: %s\n", strings.TrimSpace(args[0]))
			return nil
		},
	})
	return cmd
}

func newSettingsDiagnosticsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "diagnostics [file]",
		Short: "导出诊断信息（脱敏设置、路径、版本、平台；不含 Cookie）",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			st, p, err := loadSettings(globalFlags)
			if err != nil {
				return err
			}
			cfg := effectiveConfigPath(globalFlags)
			dir := filepath.Dir(p)
			exe, _ := os.Executable()
			var sb strings.Builder
			sb.WriteString("bili-dl 诊断信息\n")
			sb.WriteString("生成时间: " + time.Now().Format(time.RFC3339) + "\n")
			sb.WriteString("CLI 版本: " + version + "\n")
			sb.WriteString("平台: " + runtime.GOOS + "/" + runtime.GOARCH + "\n")
			sb.WriteString("可执行文件: " + exe + "\n")
			sb.WriteString("配置目录: " + dir + "\n")
			sb.WriteString("配置文件: " + cfg + "\n")
			sb.WriteString("设置文件: " + p + "\n")
			sb.WriteString("已下载记录: " + filepath.Join(dir, "history.json") + "\n")
			sb.WriteString("日志目录: " + filepath.Join(dir, "logs") + "\n")
			sb.WriteString("ffmpeg 设置: " + nonEmpty(st.Advanced.FFmpeg, "（从 PATH 查找）") + "\n")
			sb.WriteString("\n--- 设置（代理凭据已脱敏，不含 Cookie） ---\n")
			b, _ := json.MarshalIndent(settings.Masked(st), "", "  ")
			sb.Write(b)
			sb.WriteString("\n")
			outPath := ""
			if len(args) == 1 {
				outPath = args[0]
			} else {
				outPath = filepath.Join(dir, "diagnostics", "bili-dl-diagnostics-"+time.Now().Format("20060102-150405")+".txt")
			}
			if outPath == "-" {
				fmt.Print(sb.String())
				return nil
			}
			if err := os.MkdirAll(filepath.Dir(outPath), 0o700); err != nil {
				return fmt.Errorf("创建诊断目录失败: %w", err)
			}
			if err := writeFileAtomic(outPath, []byte(sb.String()), 0o600); err != nil {
				return fmt.Errorf("写入诊断文件失败: %w", err)
			}
			fmt.Printf("诊断信息已导出: %s\n", outPath)
			return nil
		},
	}
}
