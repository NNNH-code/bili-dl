// Package settings stores persistent, user-editable application preferences in
// settings.json next to the bilidl config file. It is shared by the CLI and the
// Windows GUI; account cookies and tokens deliberately stay in config.json.
package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"unicode"
)

const CurrentVersion = 1

type Settings struct {
	Version  int              `json:"version"`
	General  GeneralSettings  `json:"general"`
	Download DownloadSettings `json:"download"`
	Naming   NamingSettings   `json:"naming"`
	Extras   ExtrasSettings   `json:"extras"`
	Network  NetworkSettings  `json:"network"`
	Accounts AccountSettings  `json:"accounts"`
	Live     LiveSettings     `json:"live"`
	Advanced AdvancedSettings `json:"advanced"`
	Presets  []Preset         `json:"presets,omitempty"`
}

// Preset is a named snapshot of the download / naming / extras groups.
type Preset struct {
	Name     string           `json:"name"`
	Download DownloadSettings `json:"download"`
	Naming   NamingSettings   `json:"naming"`
	Extras   ExtrasSettings   `json:"extras"`
}

type GeneralSettings struct {
	Theme             string `json:"theme"`               // light | dark | system
	StartMaximized    bool   `json:"start_maximized"`     // Windows GUI window starts maximized
	MinimizeToTray    bool   `json:"minimize_to_tray"`    // Close/minimize to system tray
	SingleInstance    bool   `json:"single_instance"`     // Only one GUI instance per user
	CompletionNotify  bool   `json:"completion_notify"`   // Notify when a task finishes
	CompletionOpenDir bool   `json:"completion_open_dir"` // Open output directory after success
	AutoStart         bool   `json:"autostart"`           // Start GUI at Windows login
	ClipboardWatch    bool   `json:"clipboard_watch"`     // Monitor clipboard for Bilibili links
	WebhookURL        string `json:"webhook_url"`         // Optional JSON webhook on task completion
}

type DownloadSettings struct {
	Quality             string `json:"quality"`               // best/1080p/...
	Codec               string `json:"codec"`                 // auto | avc | hevc | av1
	Audio               string `json:"audio"`                 // auto | 192k | ... | none
	AudioOnly           bool   `json:"audio_only"`            // Default to audio-only
	AllPages            bool   `json:"all_pages"`             // Default to all pages/episodes
	Jobs                int    `json:"jobs"`                  // Concurrent tasks
	Retries             int    `json:"retries"`               // Per-file retries
	TimeoutSec          int    `json:"timeout_sec"`           // Per-request timeout
	Segments            int    `json:"segments"`              // Parallel ranges per file (1 = off)
	SpeedLimitKB        int    `json:"speed_limit_kb"`        // Per-file speed limit; 0 = unlimited
	DiskWarnGB          int    `json:"disk_warn_gb"`          // Warn when free space below this; 0 = off
	AutoQualityFallback bool   `json:"auto_quality_fallback"` // Use nearest lower quality when exact is unavailable
	Container           string `json:"container"`             // mp4 | mkv (default for video output)
	AudioFormat         string `json:"audio_format"`          // "" = auto (m4a, Hi-Res flac), m4a | flac | mp3 | aac | wav
	StopOnError         bool   `json:"stop_on_error"`         // Stop batch after the first failed item
}

type NamingSettings struct {
	DefaultDir string `json:"default_dir"` // empty = downloads under the working directory
	FolderMode string `json:"folder_mode"` // uploader | source
	Template   string `json:"template"`    // empty = built-in default naming
	Conflict   string `json:"conflict"`    // skip | rename | overwrite
	Dedupe     bool   `json:"dedupe"`      // Skip videos already recorded in history
	TempDir    string `json:"temp_dir"`    // empty = .bilidl-tmp under output directory
}

type ExtrasSettings struct {
	Subtitle      bool   `json:"subtitle"`
	SubLang       string `json:"sub_lang"`
	EmbedSubtitle bool   `json:"embed_subtitle"`
	Cover         bool   `json:"cover"`
	Danmaku       bool   `json:"danmaku"`
	DanmakuFormat string `json:"danmaku_format"` // xml | ass
	SaveInfo      bool   `json:"save_info"`
}

type NetworkSettings struct {
	Proxy                string `json:"proxy"`
	UserAgent            string `json:"user_agent"`
	RequestIntervalMinMS int    `json:"request_interval_min_ms"`
	RequestIntervalMaxMS int    `json:"request_interval_max_ms"`
	RetryBackoff         string `json:"retry_backoff"` // exponential | fixed
	RetryMaxWaitSec      int    `json:"retry_max_wait_sec"`
	ConnectTimeoutSec    int    `json:"connect_timeout_sec"`
	ReadTimeoutSec       int    `json:"read_timeout_sec"`
}

type AccountSettings struct {
	Rotation           string `json:"rotation"` // priority | round_robin | least_used
	AutoSwitch412      bool   `json:"auto_switch_412"`
	AutoRefreshCookie  bool   `json:"auto_refresh_cookie"`
	HealthCheckOnStart bool   `json:"health_check_on_start"`
}

type LiveSettings struct {
	WaitLive        bool   `json:"wait_live"` // Wait when offline, then record automatically
	PollIntervalSec int    `json:"poll_interval_sec"`
	SegmentMinutes  int    `json:"segment_minutes"` // 0 = single file
	Format          string `json:"format"`          // ts | flv
}

type AdvancedSettings struct {
	FFmpeg           string `json:"ffmpeg"`
	LogLevel         string `json:"log_level"` // debug | info | warn | error
	LogRetentionDays int    `json:"log_retention_days"`
}

// Defaults returns a fresh Settings value with built-in defaults.
func Defaults() Settings {
	return Settings{
		Version: CurrentVersion,
		General: GeneralSettings{
			Theme:             "light",
			StartMaximized:    true,
			MinimizeToTray:    false,
			SingleInstance:    true,
			CompletionNotify:  true,
			CompletionOpenDir: false,
			AutoStart:         false,
			ClipboardWatch:    true,
		},
		Download: DownloadSettings{
			Quality:             "best",
			Codec:               "auto",
			Audio:               "auto",
			AudioOnly:           false,
			AllPages:            false,
			Jobs:                1,
			Retries:             3,
			TimeoutSec:          45,
			Segments:            1,
			SpeedLimitKB:        0,
			DiskWarnGB:          2,
			AutoQualityFallback: true,
			Container:           "mp4",
			AudioFormat:         "",
			StopOnError:         false,
		},
		Naming: NamingSettings{
			FolderMode: "uploader",
			Template:   "",
			Conflict:   "skip",
			Dedupe:     false,
			TempDir:    "",
		},
		Extras: ExtrasSettings{
			DanmakuFormat: "xml",
		},
		Network: NetworkSettings{
			RetryBackoff:         "exponential",
			RetryMaxWaitSec:      10,
			ConnectTimeoutSec:    15,
			ReadTimeoutSec:       45,
			RequestIntervalMinMS: 0,
			RequestIntervalMaxMS: 0,
		},
		Accounts: AccountSettings{
			Rotation:          "round_robin",
			AutoSwitch412:     true,
			AutoRefreshCookie: true,
		},
		Live: LiveSettings{
			WaitLive:        false,
			PollIntervalSec: 10,
			SegmentMinutes:  0,
			Format:          "ts",
		},
		Advanced: AdvancedSettings{
			LogLevel:         "info",
			LogRetentionDays: 7,
		},
	}
}

// PathForConfig returns the settings.json path that sits beside config.json.
// BILIDL_SETTINGS overrides the derived path.
func PathForConfig(configPath string) string {
	if p := strings.TrimSpace(os.Getenv("BILIDL_SETTINGS")); p != "" {
		return p
	}
	dir := filepath.Dir(configPath)
	if dir == "" || dir == "." {
		return "settings.json"
	}
	return filepath.Join(dir, "settings.json")
}

// Load reads settings from path. Missing files return Defaults(); a partial
// file is merged onto defaults so newly added options keep working.
func Load(path string) (Settings, error) {
	s := Defaults()
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return s, fmt.Errorf("读取设置失败: %w", err)
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return s, nil
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return s, fmt.Errorf("设置文件格式错误 %s: %w", path, err)
	}
	if err := s.Normalize(); err != nil {
		return s, fmt.Errorf("设置文件无效 %s: %w", path, err)
	}
	return s, nil
}

// Save validates settings and writes them atomically with 0600 permissions.
func Save(path string, s Settings) error {
	if err := s.Normalize(); err != nil {
		return err
	}
	if path == "" {
		return errors.New("设置文件路径为空")
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".settings-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(tmp)
	}
	if err := f.Chmod(0o600); err != nil {
		cleanup()
		return err
	}
	if _, err := f.Write(b); err != nil {
		cleanup()
		return err
	}
	if err := f.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// Normalize fills missing version/empty defaults and validates every field.
func (s *Settings) Normalize() error {
	d := Defaults()
	if s.Version == 0 {
		s.Version = CurrentVersion
	}
	if s.Version > CurrentVersion {
		return fmt.Errorf("不支持的设置版本 %d（当前支持版本 %d）", s.Version, CurrentVersion)
	}
	// Fill empty string fields that have a meaningful default, while keeping
	// intentionally empty values (template, proxy, user_agent, etc.).
	if strings.TrimSpace(s.General.Theme) == "" {
		s.General.Theme = d.General.Theme
	}
	if strings.TrimSpace(s.Download.Quality) == "" {
		s.Download.Quality = d.Download.Quality
	}
	if strings.TrimSpace(s.Download.Codec) == "" {
		s.Download.Codec = d.Download.Codec
	}
	if strings.TrimSpace(s.Download.Audio) == "" {
		s.Download.Audio = d.Download.Audio
	}
	if strings.TrimSpace(s.Download.Container) == "" {
		s.Download.Container = d.Download.Container
	}
	s.Download.Container = strings.ToLower(strings.TrimSpace(s.Download.Container))
	s.Download.AudioFormat = strings.ToLower(strings.TrimSpace(s.Download.AudioFormat))
	if strings.TrimSpace(s.Naming.FolderMode) == "" {
		s.Naming.FolderMode = d.Naming.FolderMode
	}
	if strings.TrimSpace(s.Naming.Conflict) == "" {
		s.Naming.Conflict = d.Naming.Conflict
	}
	if strings.TrimSpace(s.Extras.DanmakuFormat) == "" {
		s.Extras.DanmakuFormat = d.Extras.DanmakuFormat
	}
	if strings.TrimSpace(s.Network.RetryBackoff) == "" {
		s.Network.RetryBackoff = d.Network.RetryBackoff
	}
	if strings.TrimSpace(s.Accounts.Rotation) == "" {
		s.Accounts.Rotation = d.Accounts.Rotation
	}
	if strings.TrimSpace(s.Live.Format) == "" {
		s.Live.Format = d.Live.Format
	}
	if strings.TrimSpace(s.Advanced.LogLevel) == "" {
		s.Advanced.LogLevel = d.Advanced.LogLevel
	}
	// Fill zero numeric values that would be unusable; explicit 0 remains valid
	// only for fields documented as optional (speed limit, segment, retention).
	if s.Download.Jobs <= 0 {
		s.Download.Jobs = d.Download.Jobs
	}
	if s.Download.Retries < 0 {
		s.Download.Retries = d.Download.Retries
	}
	if s.Download.TimeoutSec <= 0 {
		s.Download.TimeoutSec = d.Download.TimeoutSec
	}
	if s.Download.Segments <= 0 {
		s.Download.Segments = d.Download.Segments
	}
	if s.Network.RetryMaxWaitSec <= 0 {
		s.Network.RetryMaxWaitSec = d.Network.RetryMaxWaitSec
	}
	if s.Network.ConnectTimeoutSec <= 0 {
		s.Network.ConnectTimeoutSec = d.Network.ConnectTimeoutSec
	}
	if s.Network.ReadTimeoutSec <= 0 {
		s.Network.ReadTimeoutSec = d.Network.ReadTimeoutSec
	}
	if s.Network.RequestIntervalMaxMS < s.Network.RequestIntervalMinMS {
		s.Network.RequestIntervalMaxMS = s.Network.RequestIntervalMinMS
	}
	if s.Live.PollIntervalSec <= 0 {
		s.Live.PollIntervalSec = d.Live.PollIntervalSec
	}
	if s.Advanced.LogRetentionDays <= 0 {
		s.Advanced.LogRetentionDays = d.Advanced.LogRetentionDays
	}
	seenPreset := map[string]bool{}
	for i := range s.Presets {
		p := &s.Presets[i]
		p.Name = strings.TrimSpace(p.Name)
		if err := ValidatePresetName(p.Name); err != nil {
			return fmt.Errorf("预设 #%d 无效: %w", i+1, err)
		}
		key := strings.ToLower(p.Name)
		if seenPreset[key] {
			return fmt.Errorf("预设名称重复: %q", p.Name)
		}
		seenPreset[key] = true
		tmp := Defaults()
		tmp.Download, tmp.Naming, tmp.Extras = p.Download, p.Naming, p.Extras
		tmp.Presets = nil
		if err := tmp.Normalize(); err != nil {
			return fmt.Errorf("预设 %q 无效: %w", p.Name, err)
		}
		p.Download, p.Naming, p.Extras = tmp.Download, tmp.Naming, tmp.Extras
	}
	return s.Validate()
}

// Validate checks enum values and numeric bounds without mutating settings.
func (s Settings) Validate() error {
	var errs []string
	add := func(format string, args ...any) { errs = append(errs, fmt.Sprintf(format, args...)) }

	switch s.General.Theme {
	case "light", "dark", "system":
	default:
		add("general.theme 必须是 light、dark 或 system")
	}

	switch strings.ToLower(strings.TrimSpace(s.Download.Codec)) {
	case "auto", "avc", "hevc", "av1":
	default:
		add("download.codec 必须是 auto、avc、hevc 或 av1")
	}
	switch strings.ToLower(strings.TrimSpace(s.Download.Container)) {
	case "mp4", "mkv":
	default:
		add("download.container 必须是 mp4 或 mkv")
	}
	switch strings.ToLower(strings.TrimSpace(s.Download.AudioFormat)) {
	case "", "m4a", "flac", "mp3", "aac", "wav":
	default:
		add("download.audio_format 必须是 auto（空）、m4a、flac、mp3、aac 或 wav")
	}
	if wu := strings.TrimSpace(s.General.WebhookURL); wu != "" {
		if len(wu) > 500 {
			add("general.webhook_url 过长")
		} else if u, err := url.Parse(wu); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			add("general.webhook_url 格式无效（需 http:// 或 https:// 开头）")
		}
	}
	if s.Download.AudioOnly && s.Download.Audio == "none" {
		return errors.New("download.audio_only=true 与 download.audio=none 冲突，请修改其中一项")
	}
	if s.Download.Jobs < 1 || s.Download.Jobs > 8 {
		add("download.jobs 必须在 1–8 之间")
	}
	if s.Download.Retries < 0 || s.Download.Retries > 10 {
		add("download.retries 必须在 0–10 之间")
	}
	if s.Download.TimeoutSec < 5 || s.Download.TimeoutSec > 300 {
		add("download.timeout_sec 必须在 5–300 之间")
	}
	if s.Download.Segments < 1 || s.Download.Segments > 16 {
		add("download.segments 必须在 1–16 之间")
	}
	if s.Download.SpeedLimitKB < 0 || s.Download.SpeedLimitKB > 1024*1024 {
		add("download.speed_limit_kb 超出范围")
	}
	if s.Download.DiskWarnGB < 0 || s.Download.DiskWarnGB > 10240 {
		add("download.disk_warn_gb 超出范围")
	}

	switch s.Naming.FolderMode {
	case "uploader", "source":
	default:
		add("naming.folder_mode 必须是 uploader 或 source")
	}
	switch s.Naming.Conflict {
	case "skip", "rename", "overwrite":
	default:
		add("naming.conflict 必须是 skip、rename 或 overwrite")
	}
	if len([]rune(s.Naming.DefaultDir)) > 500 || strings.ContainsRune(s.Naming.DefaultDir, 0) {
		add("naming.default_dir 无效或过长")
	}
	if len([]rune(s.Naming.Template)) > 180 {
		add("naming.template 过长（最多 180 个字符）")
	}
	if err := ValidateTemplate(s.Naming.Template); err != nil {
		add("naming.template " + err.Error())
	}

	switch s.Extras.DanmakuFormat {
	case "xml", "ass":
	default:
		add("extras.danmaku_format 必须是 xml 或 ass")
	}

	if p := strings.TrimSpace(s.Network.Proxy); p != "" {
		u, err := url.Parse(p)
		if err != nil || u.Scheme == "" || u.Host == "" {
			add("network.proxy 格式无效（示例: http://127.0.0.1:7890 或 socks5://127.0.0.1:1080）")
		}
	}
	if s.Network.RequestIntervalMinMS < 0 || s.Network.RequestIntervalMinMS > 60000 ||
		s.Network.RequestIntervalMaxMS < 0 || s.Network.RequestIntervalMaxMS > 60000 {
		add("network.request_interval_* 必须在 0–60000 毫秒之间")
	}
	if s.Network.RequestIntervalMinMS > s.Network.RequestIntervalMaxMS {
		add("network.request_interval_min_ms 不能大于 max_ms")
	}
	switch s.Network.RetryBackoff {
	case "exponential", "fixed":
	default:
		add("network.retry_backoff 必须是 exponential 或 fixed")
	}
	if s.Network.RetryMaxWaitSec < 1 || s.Network.RetryMaxWaitSec > 120 {
		add("network.retry_max_wait_sec 必须在 1–120 之间")
	}
	if s.Network.ConnectTimeoutSec < 3 || s.Network.ConnectTimeoutSec > 120 {
		add("network.connect_timeout_sec 必须在 3–120 之间")
	}
	if s.Network.ReadTimeoutSec < 5 || s.Network.ReadTimeoutSec > 600 {
		add("network.read_timeout_sec 必须在 5–600 之间")
	}

	switch s.Accounts.Rotation {
	case "priority", "round_robin", "least_used":
	default:
		add("accounts.rotation 必须是 priority、round_robin 或 least_used")
	}

	if s.Live.PollIntervalSec < 3 || s.Live.PollIntervalSec > 300 {
		add("live.poll_interval_sec 必须在 3–300 之间")
	}
	if s.Live.SegmentMinutes < 0 || s.Live.SegmentMinutes > 1440 {
		add("live.segment_minutes 必须在 0–1440 之间")
	}
	switch s.Live.Format {
	case "ts", "flv":
	default:
		add("live.format 必须是 ts 或 flv")
	}

	switch s.Advanced.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		add("advanced.log_level 必须是 debug、info、warn 或 error")
	}
	if s.Advanced.LogRetentionDays < 1 || s.Advanced.LogRetentionDays > 365 {
		add("advanced.log_retention_days 必须在 1–365 之间")
	}

	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "；"))
	}
	return nil
}

// ValidateTemplate checks a naming template's syntax. Empty is valid and means
// "use the built-in default naming". "/" separates subdirectories; backslash,
// absolute paths and ".." are rejected.
func ValidateTemplate(tpl string) error {
	if strings.TrimSpace(tpl) == "" {
		return nil
	}
	if strings.Contains(tpl, "\\") {
		return errors.New("命名模板不能包含反斜杠")
	}
	if strings.HasPrefix(tpl, "/") || strings.HasSuffix(tpl, "/") || strings.Contains(tpl, "//") {
		return errors.New("命名模板的 / 不能位于开头、结尾或连续出现")
	}
	for _, seg := range strings.Split(tpl, "/") {
		if strings.Contains(seg, "..") {
			return errors.New("命名模板不能包含 ..")
		}
		for _, r := range seg {
			if r < 32 || r == 127 {
				return errors.New("命名模板含控制字符")
			}
		}
	}
	known := map[string]bool{
		"title": true, "part": true, "p": true, "bv": true, "bvid": true,
		"up": true, "owner": true, "date": true, "quality": true, "type": true,
		"label": true, "cid": true, "aid": true, "ep": true, "season": true,
	}
	for i := 0; i < len(tpl); i++ {
		switch tpl[i] {
		case '}':
			return errors.New("命名模板存在单独的 }")
		case '{':
			end := strings.IndexByte(tpl[i+1:], '}')
			if end < 0 {
				return errors.New("命名模板存在未闭合的 {")
			}
			name := strings.TrimSpace(tpl[i+1 : i+1+end])
			if name == "" {
				return errors.New("命名模板存在空的 {}")
			}
			base := name
			if k := strings.IndexByte(base, ':'); k >= 0 {
				base = base[:k]
			}
			if !known[base] {
				return fmt.Errorf("未知模板变量 {%s}", base)
			}
			i += end + 1
		}
	}
	return nil
}

// TemplateSample renders a human-readable example path for the template using
// placeholder data, used by the settings UI's live preview.
func TemplateSample(tpl string) string {
	tpl = strings.TrimSpace(tpl)
	if tpl == "" {
		return ""
	}
	repl := strings.NewReplacer(
		"{up}", "某UP主", "{owner}", "某UP主",
		"{date}", "20261223", "{title}", "视频标题",
		"{bv}", "BV1GJ411x7h7", "{bvid}", "BV1GJ411x7h7",
		"{p}", "1", "{part}", "分P标题", "{label}", "P1",
		"{quality}", "1080p", "{type}", "video", "{cid}", "123456789",
		"{aid}", "12345678", "{ep}", "1", "{season}", "1",
	)
	return repl.Replace(tpl)
}

// FindPreset returns the index of a preset by name (case-insensitive trim) or -1.
func (s Settings) FindPreset(name string) int {
	name = strings.TrimSpace(name)
	for i, p := range s.Presets {
		if strings.EqualFold(strings.TrimSpace(p.Name), name) {
			return i
		}
	}
	return -1
}

// ValidatePresetName checks a preset display name.
func ValidatePresetName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("预设名称不能为空")
	}
	if len([]rune(name)) > 40 {
		return errors.New("预设名称过长（最多 40 个字符）")
	}
	for _, r := range name {
		if r < 32 || r == 127 {
			return errors.New("预设名称含控制字符")
		}
	}
	return nil
}

// SavePreset stores the current Download/Naming/Extras groups under name,
// replacing an existing preset with the same name.
func (s *Settings) SavePreset(name string) error {
	if err := ValidatePresetName(name); err != nil {
		return err
	}
	name = strings.TrimSpace(name)
	p := Preset{Name: name, Download: s.Download, Naming: s.Naming, Extras: s.Extras}
	if idx := s.FindPreset(name); idx >= 0 {
		s.Presets[idx] = p
	} else {
		s.Presets = append(s.Presets, p)
	}
	return s.Normalize()
}

// ApplyPreset copies a preset's groups into the current settings and validates.
func (s *Settings) ApplyPreset(name string) error {
	idx := s.FindPreset(name)
	if idx < 0 {
		return fmt.Errorf("未找到下载预设 %q", name)
	}
	p := s.Presets[idx]
	s.Download = p.Download
	s.Naming = p.Naming
	s.Extras = p.Extras
	return s.Normalize()
}

// DeletePreset removes a preset; reports whether it existed.
func (s *Settings) DeletePreset(name string) bool {
	idx := s.FindPreset(name)
	if idx < 0 {
		return false
	}
	s.Presets = append(s.Presets[:idx], s.Presets[idx+1:]...)
	return true
}

// SetKey sets one dotted key such as "download.quality" or "naming.dedupe".
func (s *Settings) SetKey(key, value string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("设置键不能为空")
	}
	parts := strings.Split(key, ".")
	if len(parts) != 2 {
		return fmt.Errorf("设置键必须为 section.field 格式: %q", key)
	}
	section := settingSection(s, parts[0])
	if !section.IsValid() {
		return fmt.Errorf("未知设置分组 %q", parts[0])
	}
	field := settingField(section, parts[1])
	if !field.IsValid() {
		return fmt.Errorf("未知设置项 %q", key)
	}
	if !field.CanSet() {
		return fmt.Errorf("设置项不可写: %q", key)
	}
	orig := *s
	switch field.Kind() {
	case reflect.String:
		field.SetString(strings.TrimSpace(value))
	case reflect.Bool:
		b, err := parseBool(value)
		if err != nil {
			return fmt.Errorf("%s 需要 true/false 或 on/off: %w", key, err)
		}
		field.SetBool(b)
	case reflect.Int:
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil {
			return fmt.Errorf("%s 需要整数: %w", key, err)
		}
		field.SetInt(int64(n))
	default:
		return fmt.Errorf("不支持的设置类型: %q", key)
	}
	if err := s.Normalize(); err != nil {
		*s = orig
		return err
	}
	return nil
}

func settingSection(s *Settings, name string) reflect.Value {
	v := reflect.ValueOf(s).Elem()
	for i := 0; i < v.NumField(); i++ {
		tag := v.Type().Field(i).Tag.Get("json")
		if tag == name {
			return v.Field(i)
		}
	}
	return reflect.Value{}
}

func settingField(section reflect.Value, name string) reflect.Value {
	t := section.Type()
	for i := 0; i < t.NumField(); i++ {
		tag := strings.Split(t.Field(i).Tag.Get("json"), ",")[0]
		if tag == name {
			return section.Field(i)
		}
	}
	return reflect.Value{}
}

func parseBool(v string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on", "开", "开启":
		return true, nil
	case "0", "false", "no", "off", "关", "关闭":
		return false, nil
	}
	return false, fmt.Errorf("无法解析布尔值 %q", v)
}

// GetKey returns one dotted key's value as a string.
func (s Settings) GetKey(key string) (string, error) {
	parts := strings.Split(strings.TrimSpace(key), ".")
	if len(parts) != 2 {
		return "", fmt.Errorf("设置键必须为 section.field 格式: %q", key)
	}
	section := settingSection(&s, parts[0])
	if !section.IsValid() {
		return "", fmt.Errorf("未知设置分组 %q", parts[0])
	}
	field := settingField(section, parts[1])
	if !field.IsValid() {
		return "", fmt.Errorf("未知设置项 %q", key)
	}
	switch field.Kind() {
	case reflect.String:
		return field.String(), nil
	case reflect.Bool:
		return strconv.FormatBool(field.Bool()), nil
	case reflect.Int:
		return strconv.FormatInt(field.Int(), 10), nil
	}
	return "", fmt.Errorf("不支持的设置类型: %q", key)
}

// ResetSection resets one section by JSON name (general/download/naming/extras/
// network/accounts/live/advanced). Empty resets everything.
func (s *Settings) ResetSection(section string) error {
	d := Defaults()
	section = strings.TrimSpace(section)
	if section == "" {
		*s = d
		return nil
	}
	dst := reflect.ValueOf(s).Elem()
	src := reflect.ValueOf(d)
	for i := 0; i < dst.NumField(); i++ {
		tag := strings.Split(dst.Type().Field(i).Tag.Get("json"), ",")[0]
		if tag == section {
			dst.Field(i).Set(src.Field(i))
			return nil
		}
	}
	return fmt.Errorf("未知设置分组 %q", section)
}

// Masked returns a diagnostics-safe copy: URL credentials, query strings and
// fragments are masked (webhook URLs often carry secret tokens), and paths under
// the current user's home directory are shortened to ~/....
func Masked(s Settings) Settings {
	s.Network.Proxy = maskURLSecrets(s.Network.Proxy)
	s.General.WebhookURL = maskURLSecrets(s.General.WebhookURL)
	s.Advanced.FFmpeg = maskHomePath(s.Advanced.FFmpeg)
	s.Naming.DefaultDir = maskHomePath(s.Naming.DefaultDir)
	s.Naming.TempDir = maskHomePath(s.Naming.TempDir)
	return s
}

func maskURLSecrets(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "***"
	}
	if u.User != nil {
		u.User = url.UserPassword("***", "***")
	}
	u.RawQuery = ""
	u.Fragment = ""
	u.ForceQuery = false
	return strings.ReplaceAll(u.String(), "%2A", "*")
}

func maskHomePath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return p
	}
	cleanHome := filepath.Clean(home)
	cleanPath := filepath.Clean(p)
	if cleanPath == cleanHome {
		return "~"
	}
	if strings.HasPrefix(cleanPath, cleanHome+string(filepath.Separator)) {
		return "~" + string(filepath.Separator) + strings.TrimPrefix(cleanPath, cleanHome+string(filepath.Separator))
	}
	return p
}

// IsValidToken reports whether a key contains only simple identifier chars.
func IsValidToken(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' || r == '.') {
			return false
		}
	}
	return true
}
