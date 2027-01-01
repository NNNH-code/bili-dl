package mobile

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/NNNH-code/bili-dl/bilidl/settings"
)

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }
func intPtr(i int) *int       { return &i }

func TestBuildDownloadOptionsVODIgnoresLiveDefaultsAndOldFields(t *testing.T) {
	st := settings.Defaults()
	st.Live.Format = "flv"
	st.Live.WaitLive = true
	// Simulates the request produced by older Android builds: every task
	// carried live_format="ts" and wait_live=false even for VOD.
	req := downloadRequest{
		Input:      "BV1xx411c7mD",
		TaskIndex:  0,
		OutputDir:  "/tmp/out",
		IsLive:     false,
		LiveFormat: strPtr("ts"),
		WaitLive:   boolPtr(false),
	}
	opts := buildDownloadOptions(st, req)
	if opts.LiveFormat != "ts" || opts.LiveFormatExplicit {
		t.Fatalf("VOD leaked live format: %q explicit=%v", opts.LiveFormat, opts.LiveFormatExplicit)
	}
	if opts.WaitLive || opts.WaitLiveExplicit {
		t.Fatalf("VOD leaked wait-live: %v explicit=%v", opts.WaitLive, opts.WaitLiveExplicit)
	}
	if opts.Duration != 0 {
		t.Fatalf("VOD duration = %v", opts.Duration)
	}
	if opts.PartSpec != "1" || opts.Output != "/tmp/out" || !opts.SuppressWebhook {
		t.Fatalf("unexpected normalized VOD options: %+v", opts)
	}
}

func TestBuildDownloadOptionsLivePreservesLiveFields(t *testing.T) {
	st := settings.Defaults()
	req := downloadRequest{
		Input:       "https://live.bilibili.com/1",
		OutputDir:   "/tmp/out",
		IsLive:      true,
		AudioOnly:   boolPtr(true),
		Subtitle:    boolPtr(true),
		Danmaku:     boolPtr(true),
		LiveFormat:  strPtr("flv"),
		WaitLive:    boolPtr(true),
		DurationSec: 30,
	}
	opts := buildDownloadOptions(st, req)
	if opts.LiveFormat != "flv" || !opts.LiveFormatExplicit {
		t.Fatalf("live format = %q explicit=%v", opts.LiveFormat, opts.LiveFormatExplicit)
	}
	if !opts.WaitLive || !opts.WaitLiveExplicit {
		t.Fatalf("wait live = %v explicit=%v", opts.WaitLive, opts.WaitLiveExplicit)
	}
	if opts.Duration != 30*time.Second {
		t.Fatalf("duration = %v", opts.Duration)
	}
	if opts.AudioOnly || opts.Subtitle || opts.Danmaku {
		t.Fatalf("live task kept VOD-only options: %+v", opts)
	}
}

func TestBuildDownloadOptionsLiveUsesSettingsWithoutExplicitFlag(t *testing.T) {
	st := settings.Defaults()
	st.Live.Format = "flv"
	req := downloadRequest{Input: "live:1", OutputDir: "/tmp/out", IsLive: true}
	opts := buildDownloadOptions(st, req)
	if opts.LiveFormat != "flv" || opts.LiveFormatExplicit {
		t.Fatalf("live settings format = %q explicit=%v", opts.LiveFormat, opts.LiveFormatExplicit)
	}
}

func TestBuildDownloadOptionsAudioOnlyNormalization(t *testing.T) {
	st := settings.Defaults()
	req := downloadRequest{
		Input:         "BV1xx411c7mD",
		OutputDir:     "/tmp/out",
		AudioOnly:     boolPtr(true),
		Audio:         strPtr("none"),
		EmbedSubtitle: boolPtr(true),
		Danmaku:       boolPtr(true),
		SubLang:       strPtr("zh-CN"),
	}
	opts := buildDownloadOptions(st, req)
	if !opts.AudioOnly || opts.Audio != "auto" || opts.EmbedSubtitle || opts.Danmaku || opts.SubLang != "" {
		t.Fatalf("audio-only not normalized: %+v", opts)
	}
}

func TestTaskPartSpecContract(t *testing.T) {
	cases := []struct {
		in   []int
		want string
	}{
		{nil, ""},
		{[]int{0}, "1"},
		{[]int{0, 2, 3, 4, 7}, "1,3-5,8"},
		{[]int{3, 1, 1, -1}, "2,4"},
	}
	for _, tc := range cases {
		if got := taskPartSpec(tc.in); got != tc.want {
			t.Errorf("taskPartSpec(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestExtractTargets(t *testing.T) {
	text := "【标题】 https://www.bilibili.com/video/BV1YHU5zNEcc/?share_source=copy BV1YHU5zNEcc av12345 https://b23.tv/abcDEF 收藏夹 fav:3487600088"
	out := ExtractTargets(text)
	var resp struct {
		OK      bool     `json:"ok"`
		Targets []string `json:"targets"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil || !resp.OK {
		t.Fatalf("invalid response %q: %v", out, err)
	}
	want := []string{
		"https://www.bilibili.com/video/BV1YHU5zNEcc/?share_source=copy",
		"av12345",
		"https://b23.tv/abcDEF",
		"fav:3487600088",
	}
	if !reflect.DeepEqual(resp.Targets, want) {
		t.Fatalf("targets = %v, want %v", resp.Targets, want)
	}
}

func TestSplitCookieRecords(t *testing.T) {
	// JSON array of standalone account objects -> multiple records.
	multi := `[{"cookies":"a=1"},{"cookies":"b=2"}]`
	if got := splitCookieRecords(multi); len(got) != 2 {
		t.Fatalf("multi JSON records = %d: %v", len(got), got)
	}
	// Cookie-Editor format (array of name/value pairs) stays a single record.
	editor := `[{"name":"SESSDATA","value":"x"},{"name":"bili_jct","value":"y"}]`
	if got := splitCookieRecords(editor); len(got) != 1 {
		t.Fatalf("Cookie-Editor should be one record, got %d", len(got))
	}
	// Multiple Cookie header lines separated by blank lines.
	lines := "SESSDATA=x; bili_jct=y\n\nSESSDATA=a2; bili_jct=b2\n\nSESSDATA=c3\n"
	got := splitCookieRecords(lines)
	if len(got) != 3 {
		t.Fatalf("line records = %d: %v", len(got), got)
	}
	if !strings.Contains(got[0], "SESSDATA=x") {
		t.Fatalf("first record = %q", got[0])
	}
}
