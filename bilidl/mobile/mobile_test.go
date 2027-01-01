package mobile

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestStatusAndProbe(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping network test in -short mode")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.json")
	st := Status(cfg, "ffmpeg")
	var sm map[string]any
	if err := json.Unmarshal([]byte(st), &sm); err != nil {
		t.Fatalf("status json: %v (%s)", err, st)
	}
	if sm["ok"] != true {
		t.Fatalf("status failed: %s", st)
	}
	pr := Probe(cfg, "ffmpeg", "BV1GJ411x7h7", -1)
	var pm map[string]any
	if err := json.Unmarshal([]byte(pr), &pm); err != nil {
		t.Fatalf("probe json: %v (%s)", err, pr)
	}
	if pm["ok"] != true {
		t.Fatalf("probe failed: %s", pr)
	}
	if qs, ok := pm["qualities"].([]any); !ok || len(qs) == 0 {
		t.Fatalf("expected qualities: %s", pr)
	}
	t.Logf("probe ok: title=%v qualities=%d", pm["title"], len(pm["qualities"].([]any)))
}

func TestStartDownloadSmall(t *testing.T) {
	if testing.Short() {
		t.Skip("short")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.json")
	out := filepath.Join(dir, "downloads")
	req := map[string]any{
		"input": "BV1GJ411x7h7", "task_index": 0, "all": false, "audio_only": true,
		"quality": "best", "codec": "auto", "audio": "auto", "output_dir": out,
	}
	b, _ := json.Marshal(req)
	start := StartDownload(cfg, "ffmpeg", string(b))
	var sm map[string]any
	if err := json.Unmarshal([]byte(start), &sm); err != nil || sm["ok"] != true {
		t.Fatalf("start failed: %s", start)
	}
	id := sm["job_id"].(string)
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		var poll map[string]any
		_ = json.Unmarshal([]byte(PollJob(id)), &poll)
		if poll["done"] == true {
			if poll["state"] != "done" {
				t.Fatalf("download failed: %v", PollJob(id))
			}
			t.Logf("download ok: %v (%.1fs)", poll["output"], time.Since(time.Now().Add(-90*time.Second)).Seconds())
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatalf("timeout: %s", PollJob(id))
}

func TestTaskPartSpec(t *testing.T) {
	cases := []struct {
		in   []int
		want string
	}{
		{nil, ""},
		{[]int{0}, "1"},
		{[]int{0, 2, 3, 4, 7}, "1,3-5,8"},
		{[]int{4, 0, 2, 2, 3, -1}, "1,3-5"},
		{[]int{1, 2}, "2-3"},
	}
	for _, tc := range cases {
		if got := taskPartSpec(tc.in); got != tc.want {
			t.Fatalf("taskPartSpec(%v)=%q want %q", tc.in, got, tc.want)
		}
	}
}
