package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func makeTestTS(t *testing.T, path string) {
	t.Helper()
	ff, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	cmd := exec.Command(ff, "-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=duration=0.3:size=64x64:rate=10",
		"-c:v", "mpeg2video", "-f", "mpegts", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate sample ts: %v %s", err, out)
	}
}

func TestScanAndConvertLiveResidue(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "downloads")
	name := "live_测试主播_1001_20261224-000000"
	tmp := filepath.Join(root, ".bilidl-tmp", name)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		t.Fatal(err)
	}
	makeTestTS(t, filepath.Join(tmp, "record.ts"))
	// Existing final file: recovery must not overwrite it.
	existing := filepath.Join(root, name+".mp4")
	if err := os.WriteFile(existing, []byte("existing"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Unrelated temp files must not be treated as live recordings.
	if err := os.WriteFile(filepath.Join(tmp, "video.m4s"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	srv := &Server{cliDir: dir}
	srv.scanLiveResidues()
	items := srv.liveResidueList()
	if len(items) != 1 {
		t.Fatalf("residues = %+v, want 1", items)
	}
	item := items[0]
	if item.Name != name || item.Segments != 1 || len(item.Files) != 1 || item.Files[0] != "record.ts" {
		t.Fatalf("unexpected residue: %+v", item)
	}
	if len(item.Outputs) != 1 || item.Outputs[0] != name+"_recovered.mp4" {
		t.Fatalf("outputs = %v, want recovered name", item.Outputs)
	}

	// GET endpoint returns the scanned item.
	req := httptest.NewRequest(http.MethodGet, "/api/live-residues", nil)
	w := httptest.NewRecorder()
	srv.handleLiveResidues(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), name) {
		t.Fatalf("GET residues = %d %s", w.Code, w.Body.String())
	}

	// POST convert writes the MP4 and clears the temp folder.
	body, _ := json.Marshal(map[string]any{"ids": []string{item.ID}})
	req = httptest.NewRequest(http.MethodPost, "/api/live-residues/convert", bytes.NewReader(body))
	w = httptest.NewRecorder()
	srv.handleLiveResiduesConvert(w, req)
	if w.Code != http.StatusAccepted {
		t.Fatalf("convert status = %d %s", w.Code, w.Body.String())
	}
	var got struct {
		OK      bool                `json:"ok"`
		Results []liveResidueResult `json:"results"`
		Items   []liveResidue       `json:"items"`
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		req = httptest.NewRequest(http.MethodGet, "/api/live-residues/status", nil)
		w = httptest.NewRecorder()
		srv.handleLiveResiduesStatus(w, req)
		got = struct {
			OK      bool                `json:"ok"`
			Results []liveResidueResult `json:"results"`
			Items   []liveResidue       `json:"items"`
		}{}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || !got.OK {
			t.Fatalf("bad status response: %v %s", err, w.Body.String())
		}
		srv.liveJobMu.Lock()
		busy := srv.liveJobRunning
		srv.liveJobMu.Unlock()
		if !busy {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("convert did not finish: %s", w.Body.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(got.Results) != 1 || !got.Results[0].OK || len(got.Results[0].Outputs) != 1 {
		t.Fatalf("convert failed: %s", w.Body.String())
	}
	out := got.Results[0].Outputs[0]
	if filepath.Base(out) != name+"_recovered.mp4" {
		t.Fatalf("output = %s", out)
	}
	if st, err := os.Stat(out); err != nil || st.Size() == 0 {
		t.Fatalf("converted file missing: %v", err)
	}
	if b, _ := os.ReadFile(existing); string(b) != "existing" {
		t.Fatalf("existing file was overwritten: %q", string(b))
	}
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Fatalf("temp dir should be removed, stat err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".bilidl-tmp")); !os.IsNotExist(err) {
		t.Fatalf("empty .bilidl-tmp should be removed, stat err=%v", err)
	}
	if len(got.Items) != 0 || len(srv.liveResidueList()) != 0 {
		t.Fatalf("remaining items = %+v", got.Items)
	}
}

func TestScanSegmentedResidueAndDelete(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "downloads")
	name := "live_seg_2002_20261224-010101"
	tmp := filepath.Join(root, ".bilidl-tmp", name)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"record001.ts", "record002.ts"} {
		if err := os.WriteFile(filepath.Join(tmp, f), []byte("fake-ts-data"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	srv := &Server{cliDir: dir}
	srv.scanLiveResidues()
	items := srv.liveResidueList()
	if len(items) != 1 {
		t.Fatalf("residues = %+v, want 1", items)
	}
	item := items[0]
	if item.Segments != 2 || len(item.Outputs) != 2 || item.Outputs[0] != name+"_part001.mp4" || item.Outputs[1] != name+"_part002.mp4" {
		t.Fatalf("segment outputs = %+v", item)
	}
	body, _ := json.Marshal(map[string]any{"ids": []string{item.ID}})
	req := httptest.NewRequest(http.MethodPost, "/api/live-residues/delete", bytes.NewReader(body))
	w := httptest.NewRecorder()
	srv.handleLiveResiduesDelete(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"ok":true`) {
		t.Fatalf("delete = %d %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Fatalf("temp dir not deleted: %v", err)
	}
	if len(srv.liveResidueList()) != 0 {
		t.Fatalf("residue still listed")
	}
}

func TestResidueScanUsesLogAndRememberedRoots(t *testing.T) {
	dir := t.TempDir()
	// Root discovered from a saved job log.
	logRoot := filepath.Join(dir, "custom-out")
	logTmp := filepath.Join(logRoot, ".bilidl-tmp", "live_fromlog_3003_20261224-020202")
	if err := os.MkdirAll(logTmp, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logTmp, "record.ts"), []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	logs := filepath.Join(dir, "logs")
	if err := os.MkdirAll(logs, 0o755); err != nil {
		t.Fatal(err)
	}
	logLine := "  录制: " + filepath.Join(logRoot, "live_fromlog_3003_20261224-020202.mp4") + "（按 Ctrl+C 结束录制）\n"
	if err := os.WriteFile(filepath.Join(logs, "old.log"), []byte(logLine), 0o644); err != nil {
		t.Fatal(err)
	}
	// Root remembered by a newer GUI live job.
	remRoot := filepath.Join(dir, "remembered-out")
	remTmp := filepath.Join(remRoot, ".bilidl-tmp", "live_remembered_4004_20261224-030303")
	if err := os.MkdirAll(remTmp, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(remTmp, "record001.ts"), []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}

	srv := &Server{cliDir: dir}
	srv.rememberLiveRoot(remRoot)
	srv.scanLiveResidues()
	items := srv.liveResidueList()
	if len(items) != 2 {
		t.Fatalf("residues = %+v, want 2", items)
	}
	found := map[string]bool{}
	for _, it := range items {
		found[it.Name] = true
	}
	if !found["live_fromlog_3003_20261224-020202"] || !found["live_remembered_4004_20261224-030303"] {
		t.Fatalf("missing roots in %+v", items)
	}
}

func TestCleanupStaleRemuxTemps(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "downloads")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(out, ".bilidl-remux-123-456.mp4")
	keep := filepath.Join(out, "normal.mp4")
	for _, p := range []string{stale, keep} {
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	srv := &Server{cliDir: dir}
	srv.cleanupStaleRemuxTemps()
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale remux temp should be removed, stat err=%v", err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("normal output must be kept: %v", err)
	}
}
