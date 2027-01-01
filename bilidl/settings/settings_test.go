package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultsValidateAndRoundTrip(t *testing.T) {
	st := Defaults()
	if err := st.Normalize(); err != nil {
		t.Fatalf("defaults should validate: %v", err)
	}
	if st.Download.Quality != "best" || st.Naming.FolderMode != "uploader" || st.Download.TimeoutSec != 45 {
		t.Fatalf("unexpected defaults: %+v", st)
	}
	if !st.General.StartMaximized || !st.Accounts.AutoSwitch412 || !st.Accounts.AutoRefreshCookie || !st.Download.AutoQualityFallback {
		t.Fatalf("expected important defaults enabled: %+v", st)
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	st.General.Theme = "dark"
	st.Download.Quality = "1080p"
	st.Naming.Template = "{up}/{date}/{title} [{bv}]-P{p}"
	st.Extras.DanmakuFormat = "ass"
	st.Accounts.Rotation = "least_used"
	if err := st.SavePreset("收藏夹"); err != nil {
		t.Fatalf("save preset: %v", err)
	}
	if err := Save(path, st); err != nil {
		t.Fatalf("save: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("settings file should be private, mode=%v", info.Mode().Perm())
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if loaded.General.Theme != "dark" || loaded.Download.Quality != "1080p" || loaded.Extras.DanmakuFormat != "ass" || len(loaded.Presets) != 1 {
		t.Fatalf("roundtrip mismatch: %+v", loaded)
	}
	if loaded.Presets[0].Download.Quality != "1080p" {
		t.Fatalf("preset snapshot wrong: %+v", loaded.Presets[0])
	}
}

func TestValidationRejectsBadValues(t *testing.T) {
	cases := []struct {
		name string
		edit func(*Settings)
		want string
	}{
		{"jobs high", func(s *Settings) { s.Download.Jobs = 99 }, "jobs"},
		{"audio conflict", func(s *Settings) { s.Download.AudioOnly = true; s.Download.Audio = "none" }, "audio"},
		{"interval high", func(s *Settings) { s.Network.RequestIntervalMinMS = 70000; s.Network.RequestIntervalMaxMS = 70000 }, "interval"},
		{"template traversal", func(s *Settings) { s.Naming.Template = "../{title}" }, "template"},
		{"template absolute", func(s *Settings) { s.Naming.Template = "/{title}" }, "template"},
		{"template double slash", func(s *Settings) { s.Naming.Template = "{up}//{title}" }, "template"},
		{"template unknown var", func(s *Settings) { s.Naming.Template = "{nope}" }, "template"},
		{"conflict", func(s *Settings) { s.Naming.Conflict = "ask" }, "conflict"},
		{"container", func(s *Settings) { s.Download.Container = "avi" }, "container"},
		{"audio_format", func(s *Settings) { s.Download.AudioFormat = "ogg" }, "audio_format"},
		{"theme", func(s *Settings) { s.General.Theme = "neon" }, "theme"},
		{"rotation", func(s *Settings) { s.Accounts.Rotation = "random" }, "rotation"},
		{"backoff", func(s *Settings) { s.Network.RetryBackoff = "linear" }, "backoff"},
		{"log level", func(s *Settings) { s.Advanced.LogLevel = "trace" }, "log_level"},
		{"webhook", func(s *Settings) { s.General.WebhookURL = "not a url" }, "webhook"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			st := Defaults()
			tc.edit(&st)
			err := st.Normalize()
			if err == nil {
				t.Fatalf("expected error containing %q", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not mention %q", err.Error(), tc.want)
			}
		})
	}
}

func TestTemplateSampleAndValidation(t *testing.T) {
	tpl := "{up}/{date}/{title} [{bv}]-P{p}"
	if err := ValidateTemplate(tpl); err != nil {
		t.Fatalf("valid template rejected: %v", err)
	}
	got := TemplateSample(tpl)
	if !strings.Contains(got, "某UP主/20261223/视频标题 [BV1GJ411x7h7]-P1") {
		t.Fatalf("unexpected sample: %s", got)
	}
	for _, bad := range []string{"{title", "a/{bogus}", "a\\b", "a/../b", "a/{title}/"} {
		if err := ValidateTemplate(bad); err == nil {
			t.Fatalf("template %q should be invalid", bad)
		}
	}
}

func TestKeysResetMaskPresets(t *testing.T) {
	st := Defaults()
	if err := st.SetKey("download.quality", "720p"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetKey("naming.dedupe", "true"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetKey("download.jobs", "2"); err != nil {
		t.Fatal(err)
	}
	v, err := st.GetKey("download.quality")
	if err != nil || v != "720p" {
		t.Fatalf("GetKey = %q, %v", v, err)
	}
	if err := st.SetKey("download.jobs", "100"); err == nil {
		t.Fatal("out-of-range set should fail")
	}
	if err := st.ResetSection("naming"); err != nil {
		t.Fatal(err)
	}
	if st.Naming.Dedupe {
		t.Fatal("ResetSection did not restore naming default")
	}
	st.Network.Proxy = "http://user:secret@127.0.0.1:7890"
	if masked := Masked(st); strings.Contains(masked.Network.Proxy, "secret") || !strings.Contains(masked.Network.Proxy, "***") {
		t.Fatalf("proxy not masked: %s", masked.Network.Proxy)
	}

	if err := st.SavePreset("收藏"); err != nil {
		t.Fatal(err)
	}
	if err := st.SavePreset("   "); err == nil {
		t.Fatal("empty preset name should fail")
	}
	if err := st.SavePreset(strings.Repeat("长", 50)); err == nil {
		t.Fatal("overlong preset name should fail")
	}
	st.Download.Quality = "4k"
	if err := st.SavePreset("收藏"); err != nil {
		t.Fatal(err)
	}
	if len(st.Presets) != 1 || st.Presets[0].Download.Quality != "4k" {
		t.Fatalf("preset overwrite failed: %+v", st.Presets)
	}
	st.Download.Quality = "best"
	if err := st.ApplyPreset("收藏"); err != nil || st.Download.Quality != "4k" {
		t.Fatalf("apply preset: %v %+v", err, st.Download)
	}
	if err := st.ApplyPreset("不存在"); err == nil {
		t.Fatal("missing preset should error")
	}
	if !st.DeletePreset("收藏") || st.DeletePreset("收藏") {
		t.Fatal("delete preset count mismatch")
	}
}

func TestMaskedWebhookAndHomePath(t *testing.T) {
	st := Defaults()
	st.General.WebhookURL = "https://hooks.example.com/notify?token=supersecret#frag"
	st.Network.Proxy = "socks5://user:pass@127.0.0.1:1080"
	home, _ := os.UserHomeDir()
	st.Naming.DefaultDir = filepath.Join(home, "Videos", "bili")
	m := Masked(st)
	if strings.Contains(m.General.WebhookURL, "supersecret") || strings.Contains(m.General.WebhookURL, "token=") || strings.Contains(m.General.WebhookURL, "frag") {
		t.Fatalf("webhook secret leaked: %q", m.General.WebhookURL)
	}
	if !strings.Contains(m.General.WebhookURL, "hooks.example.com/notify") {
		t.Fatalf("webhook host should remain visible: %q", m.General.WebhookURL)
	}
	if strings.Contains(m.Network.Proxy, "pass") {
		t.Fatalf("proxy password leaked: %q", m.Network.Proxy)
	}
	if strings.Contains(m.Naming.DefaultDir, home) || !strings.HasPrefix(m.Naming.DefaultDir, "~") {
		t.Fatalf("home path should be shortened: %q", m.Naming.DefaultDir)
	}
}
