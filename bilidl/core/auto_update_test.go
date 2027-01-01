package core

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/NNNH-code/bili-dl/bilidl/updatesign"
	"github.com/spf13/cobra"
)

func TestReleaseForcesUpdate(t *testing.T) {
	cases := []struct {
		body string
		want bool
	}{
		{"普通更新说明", false},
		{"说明里提到 " + ForceUpdateMarker + " 但不在独立行", false},
		{"新版本说明\n" + ForceUpdateMarker + "\n", true},
		{"新版本说明\n  " + ForceUpdateMarker + "  \n", true},
		{"\n<!-- BILI-DL:FORCE-UPDATE -->\n", true},
	}
	for _, tc := range cases {
		if got := releaseForcesUpdate(tc.body); got != tc.want {
			t.Errorf("releaseForcesUpdate(%q)=%v want %v", tc.body, got, tc.want)
		}
	}
}

func TestReleaseRequiresManualUpdate(t *testing.T) {
	cases := []struct {
		body string
		want bool
	}{
		{"普通更新说明", false},
		{"说明里提到 " + ManualUpdateMarker + " 但不在独立行", false},
		{"新版本说明\n" + ManualUpdateMarker + "\n", true},
		{"新版本说明\n  " + ManualUpdateMarker + "  \n", true},
		{"\n<!-- BILI-DL:MANUAL-UPDATE -->\n", true},
	}
	for _, tc := range cases {
		if got := releaseRequiresManualUpdate(tc.body); got != tc.want {
			t.Errorf("releaseRequiresManualUpdate(%q)=%v want %v", tc.body, got, tc.want)
		}
	}
	notes := StripUpdateMarkers("修复 A\n" + ForceUpdateMarker + "\n" + ManualUpdateMarker + "\n修复 B\n")
	if strings.Contains(notes, "<!--") || !strings.Contains(notes, "修复 A") || !strings.Contains(notes, "修复 B") {
		t.Fatalf("unexpected stripped notes: %q", notes)
	}
}

func TestCheckForUpdateForceMarker(t *testing.T) {
	withSignedUpdateServer(t, updatesign.Manifest{
		Schema: updatesign.Schema, Version: "0.0.3", TagName: "v0.0.3", ReleaseName: "bili-dl 0.0.3",
		HTMLURL:      "https://github.com/NNNH-code/bili-dl/releases/tag/v0.0.3",
		Notes:        "重要修复\n" + ForceUpdateMarker + "\n" + ManualUpdateMarker + "\n",
		PublishedAt:  "2026-12-25T00:00:00Z",
		ForceUpdate:  true,
		ManualUpdate: true,
		Assets:       []updatesign.Asset{},
	}, nil)

	info, err := CheckForUpdate(context.Background(), "0.0.2")
	if err != nil {
		t.Fatalf("CheckForUpdate: %v", err)
	}
	if !info.HasUpdate || !info.ForceUpdate || !info.ManualUpdate {
		t.Fatalf("expected forced+manual update, got %+v", info)
	}
	if strings.Contains(info.Notes, "<!--") || info.Notes != "重要修复" {
		t.Fatalf("markers should be stripped from notes: %q", info.Notes)
	}
}

func TestShouldSkipAutoUpdateCheck(t *testing.T) {
	root := &cobra.Command{Use: "bilidl"}
	root.AddCommand(
		&cobra.Command{Use: "download"},
		&cobra.Command{Use: "update"},
		&cobra.Command{Use: "version"},
		&cobra.Command{Use: "help"},
	)
	cases := []struct {
		args []string
		skip bool
	}{
		{nil, true},
		{[]string{"download", "BV1xx"}, false},
		{[]string{"update"}, true},
		{[]string{"update", "verify", "a.zip"}, true},
		{[]string{"version"}, true},
		{[]string{"download", "--help"}, true},
		{[]string{"download", "--progress-json"}, true},
		{[]string{"download", "--stop-file", "/tmp/stop"}, true},
		{[]string{"download", "--stop-file=/tmp/stop"}, true},
		{[]string{"--config", "c.json", "download", "BV1xx"}, false},
	}
	for _, tc := range cases {
		if got := shouldSkipAutoUpdateCheck(root, tc.args); got != tc.skip {
			t.Errorf("shouldSkipAutoUpdateCheck(%v)=%v want %v", tc.args, got, tc.skip)
		}
	}
}

func TestConfirmUpdatePrompt(t *testing.T) {
	for _, in := range []string{"y\n", "Y\n", "yes\n", "是\n", " 更新 \n"} {
		if !confirmUpdatePrompt(strings.NewReader(in)) {
			t.Errorf("confirmUpdatePrompt(%q)=false want true", in)
		}
	}
	for _, in := range []string{"\n", "n\n", "no\n", "later\n"} {
		if confirmUpdatePrompt(strings.NewReader(in)) {
			t.Errorf("confirmUpdatePrompt(%q)=true want false", in)
		}
	}
}

func TestHandleAvailableUpdate(t *testing.T) {
	oldInstall := installCLIUpdateFn
	installCLIUpdateFn = func(ctx context.Context, info *UpdateInfo, progress io.Writer) (string, error) {
		return "/tmp/bilidl", nil
	}
	defer func() { installCLIUpdateFn = oldInstall }()

	base := &UpdateInfo{
		CurrentVersion: "0.0.2",
		LatestVersion:  "0.0.3",
		HasUpdate:      true,
		TagName:        "v0.0.3",
		HTMLURL:        "https://example.com/release",
		Notes:          "修复若干问题",
		Assets:         []UpdateAsset{{Name: "bili-dl.zip", DownloadURL: "https://example.com/bili-dl.zip"}},
	}

	t.Run("forced exits without cancel", func(t *testing.T) {
		info := *base
		info.ForceUpdate = true
		var stdout, stderr bytes.Buffer
		exit, code := handleAvailableUpdate(&info, true, strings.NewReader("n\n"), &stdout, &stderr)
		if !exit || code != 1 {
			t.Fatalf("exit=%v code=%d", exit, code)
		}
		if !strings.Contains(stderr.String(), "强制更新") || strings.Contains(stdout.String(), "[y/N]") {
			t.Fatalf("unexpected output stdout=%q stderr=%q", stdout.String(), stderr.String())
		}
	})

	t.Run("non-forced interactive cancel continues", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		exit, _ := handleAvailableUpdate(base, true, strings.NewReader("n\n"), &stdout, &stderr)
		if exit {
			t.Fatalf("cancel should continue command")
		}
		if !strings.Contains(stdout.String(), "已取消更新") {
			t.Fatalf("unexpected stdout: %q", stdout.String())
		}
	})

	t.Run("non-forced interactive accept exits", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		exit, code := handleAvailableUpdate(base, true, strings.NewReader("y\n"), &stdout, &stderr)
		if !exit || code != 0 {
			t.Fatalf("exit=%v code=%d", exit, code)
		}
		if !strings.Contains(stdout.String(), "发现新版本: 0.0.3") || !strings.Contains(stdout.String(), "bili-dl.zip") {
			t.Fatalf("unexpected stdout: %q", stdout.String())
		}
	})

	t.Run("manual fallback prints mirrored direct link", func(t *testing.T) {
		oldFn := installCLIUpdateFn
		installCLIUpdateFn = func(ctx context.Context, info *UpdateInfo, progress io.Writer) (string, error) {
			return "", &ManualUpdateRequiredError{URL: "https://v4.gh-proxy.org/https://example.com/bili-dl.zip", Reason: "该版本标记为手动更新"}
		}
		defer func() { installCLIUpdateFn = oldFn }()
		info := *base
		info.ManualUpdate = true
		var stdout, stderr bytes.Buffer
		exit, code := handleAvailableUpdate(&info, true, strings.NewReader("y\n"), &stdout, &stderr)
		if !exit || code != 0 {
			t.Fatalf("exit=%v code=%d", exit, code)
		}
		if !strings.Contains(stdout.String(), "手动下载并替换") || !strings.Contains(stdout.String(), "https://v4.gh-proxy.org/https://example.com/bili-dl.zip") {
			t.Fatalf("unexpected manual output: %q", stdout.String())
		}
	})

	t.Run("non-forced non-interactive notice continues", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		exit, _ := handleAvailableUpdate(base, false, strings.NewReader(""), &stdout, &stderr)
		if exit {
			t.Fatalf("non-interactive update should continue command")
		}
		if !strings.Contains(stderr.String(), "发现新版本 v0.0.3") {
			t.Fatalf("unexpected stderr: %q", stderr.String())
		}
	})
}
