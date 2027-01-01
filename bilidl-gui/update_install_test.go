package main

import (
	"archive/zip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NNNH-code/bili-dl/bilidl/core"
)

func TestPlanGUIUpdateFor(t *testing.T) {
	base := &core.UpdateInfo{
		LatestVersion: "0.0.3",
		HTMLURL:       "https://example.com/release",
		Assets: []core.UpdateAsset{
			{Name: guiUpdateZipName, DownloadURL: "https://example.com/gui.zip", SHA256: strings.Repeat("a", 64)},
			{Name: guiUpdateExeName, DownloadURL: "https://example.com/gui.exe"},
		},
	}
	asset, auto, manualURL, reason := planGUIUpdateFor(base, "windows", "amd64")
	if !auto || asset == nil || asset.Name != guiUpdateZipName || reason != "" {
		t.Fatalf("auto plan: asset=%+v auto=%v reason=%q", asset, auto, reason)
	}
	if manualURL != "https://example.com/gui.zip" {
		t.Fatalf("manualURL = %q", manualURL)
	}

	manual := *base
	manual.ManualUpdate = true
	asset, auto, manualURL, reason = planGUIUpdateFor(&manual, "windows", "amd64")
	if auto || asset == nil || manualURL == "" || !strings.Contains(reason, "手动更新") {
		t.Fatalf("manual plan: asset=%+v auto=%v url=%q reason=%q", asset, auto, manualURL, reason)
	}

	noSHA := &core.UpdateInfo{Assets: []core.UpdateAsset{{Name: guiUpdateZipName, DownloadURL: "https://example.com/gui.zip"}}}
	asset, auto, manualURL, reason = planGUIUpdateFor(noSHA, "windows", "amd64")
	if auto || asset == nil || manualURL != "https://example.com/gui.zip" || !strings.Contains(reason, "SHA-256") {
		t.Fatalf("no-sha plan: asset=%+v auto=%v url=%q reason=%q", asset, auto, manualURL, reason)
	}

	_, auto, _, reason = planGUIUpdateFor(base, "linux", "amd64")
	if auto || reason == "" {
		t.Fatalf("linux should require manual: auto=%v reason=%q", auto, reason)
	}

	noGUI := &core.UpdateInfo{HTMLURL: "https://github.com/NNNH-code/bili-dl/releases/tag/v0.0.3", Assets: []core.UpdateAsset{{Name: "bilidl-linux-amd64", DownloadURL: "https://example.com/cli"}}}
	_, auto, manualURL, _ = planGUIUpdateFor(noGUI, "windows", "amd64")
	if auto || manualURL != "https://github.com/NNNH-code/bili-dl/releases/tag/v0.0.3" {
		t.Fatalf("fallback should be the original, unmirrored release page: auto=%v url=%q", auto, manualURL)
	}
}

func TestExtractUpdateZipRejectsTraversal(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "gui.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, _ := zw.Create("bilidl-gui.exe")
	_, _ = w.Write([]byte("gui-bin"))
	w, _ = zw.Create("bilidl.exe")
	_, _ = w.Write([]byte("cli-bin"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	out := filepath.Join(dir, "stage")
	if err := extractUpdateZip(zipPath, out); err != nil {
		t.Fatalf("extract: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(out, "bilidl-gui.exe")); string(got) != "gui-bin" {
		t.Fatalf("gui content = %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(out, "bilidl.exe")); string(got) != "cli-bin" {
		t.Fatalf("cli content = %q", got)
	}

	badZip := filepath.Join(dir, "bad.zip")
	f, _ = os.Create(badZip)
	zw = zip.NewWriter(f)
	w, _ = zw.Create("../escape.txt")
	_, _ = w.Write([]byte("bad"))
	_ = zw.Close()
	_ = f.Close()
	if err := extractUpdateZip(badZip, filepath.Join(dir, "bad-stage")); err == nil {
		t.Fatalf("path traversal must be rejected")
	}
}

func TestBuildApplyScript(t *testing.T) {
	script := buildApplyScript(4321, `C:\bili-dl\.bilidl-update\stage-0.0.3`, `C:\bili-dl`, `C:\bili-dl\bilidl-gui.exe`, []string{"bilidl-gui.exe", "bilidl.exe"})
	for _, want := range []string{"Wait-Process -Id 4321", ".pending", "$gui = 'C:\\bili-dl\\bilidl-gui.exe'", "Start-Process -FilePath $gui", "'bilidl-gui.exe'", "'bilidl.exe'"} {
		if !strings.Contains(script, want) {
			t.Fatalf("script missing %q:\n%s", want, script)
		}
	}
}

func TestUpdateStatusAndApplyRequireReady(t *testing.T) {
	srv := &Server{cliDir: t.TempDir(), version: "0.0.2"}
	req := httptest.NewRequest(http.MethodGet, "/api/update/status", nil)
	rec := httptest.NewRecorder()
	srv.handleUpdateStatus(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"running":false`) {
		t.Fatalf("status: code=%d body=%s", rec.Code, rec.Body.String())
	}
	apply := httptest.NewRequest(http.MethodPost, "/api/update/apply", nil)
	rec = httptest.NewRecorder()
	srv.handleUpdateApply(rec, apply)
	if rec.Code != http.StatusConflict {
		t.Fatalf("apply before ready: code=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestConsumeUpdateApplyFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "update-apply-failed.txt")
	if err := os.WriteFile(path, []byte("\ufeff拒绝访问：bilidl.exe 被占用\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := consumeUpdateApplyFailure(dir)
	if got != "拒绝访问：bilidl.exe 被占用" {
		t.Fatalf("failure message = %q", got)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("failure marker should be removed after reading, stat err=%v", err)
	}
	if again := consumeUpdateApplyFailure(dir); again != "" {
		t.Fatalf("second consume = %q, want empty", again)
	}
}
