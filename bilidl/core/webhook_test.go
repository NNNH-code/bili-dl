package core

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/NNNH-code/bili-dl/bilidl/settings"
)

func captureWebhook(t *testing.T, send func(cl *Client)) webhookPayload {
	t.Helper()
	var got webhookPayload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &got); err != nil {
			t.Errorf("decode webhook: %v body=%s", err, body)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	cl := &Client{http: srv.Client()}
	cl.settings = settings.Defaults()
	cl.settings.General.WebhookURL = srv.URL
	send(cl)
	return got
}

func TestWebhookIncludesVideoDetailsAndPath(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "UP主", "视频标题 P02 [BV1test].mp4")
	task := &Task{
		Kind:       "video",
		GroupTitle: "视频标题",
		Label:      "P02",
		PartTitle:  "第二部分",
		Owner:      "测试UP",
		PageURL:    "https://www.bilibili.com/video/BV1test?p=2",
		Meta:       map[string]any{"bvid": "BV1test"},
	}
	it := runItem{index: 1, task: task, outcome: &itemOutcome{
		Paths: []string{out}, Finished: true, Succeeded: true,
	}}
	items := []runItem{it}
	got := captureWebhook(t, func(cl *Client) {
		sendDownloadWebhook(cl, true, buildWebhookItems(items, nil), 1, 0, "")
	})
	if got.Event != "download_complete" || !got.Success || got.Total != 1 || got.Failed != 0 || got.Kind != "video" {
		t.Fatalf("unexpected payload summary: %+v", got)
	}
	if got.Title != "视频标题" || len(got.Items) != 1 {
		t.Fatalf("missing title/items: %+v", got)
	}
	item := got.Items[0]
	if item.Title != "视频标题" || item.Part != "P02" || item.PartTitle != "第二部分" ||
		item.Owner != "测试UP" || item.BVID != "BV1test" || item.Status != "success" ||
		item.Path != out || len(item.Paths) != 1 || item.Paths[0] != out ||
		item.URL != task.PageURL || item.Kind != "video" {
		t.Fatalf("unexpected item details: %+v", item)
	}
}

func TestWebhookIncludesLiveDetailsAndFailure(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "live_主播_123_20261224-010101.mp4")
	task := &Task{
		Kind:       "live",
		GroupTitle: "直播标题",
		Label:      "LIVE",
		Owner:      "主播",
		PageURL:    "https://live.bilibili.com/123",
		Live:       &LiveTask{RoomID: 123, Anchor: "主播", Title: "直播标题"},
	}
	ok := runItem{index: 1, task: task, outcome: &itemOutcome{
		Paths: []string{out}, Finished: true, Succeeded: true, LiveDurationSec: 95,
	}}
	got := captureWebhook(t, func(cl *Client) {
		sendDownloadWebhook(cl, true, buildWebhookItems([]runItem{ok}, nil), 1, 0, "")
	})
	if got.Kind != "live" || len(got.Items) != 1 {
		t.Fatalf("unexpected live payload: %+v", got)
	}
	item := got.Items[0]
	if item.Kind != "live" || item.Title != "直播标题" || item.Part != "" || item.Path != out || item.Live == nil {
		t.Fatalf("unexpected live item: %+v", item)
	}
	if item.Live.RoomID != 123 || item.Live.Anchor != "主播" || item.Live.Title != "直播标题" || item.Live.DurationSec != 95 {
		t.Fatalf("unexpected live metadata: %+v", item.Live)
	}

	// Failed live recording (or any item) keeps its identifying metadata.
	bad := runItem{index: 1, task: task, outcome: &itemOutcome{Finished: true}}
	got = captureWebhook(t, func(cl *Client) {
		sendDownloadWebhook(cl, false, buildWebhookItems([]runItem{bad}, map[int]string{1: "录制失败: 示例"}), 1, 1, "录制失败: 示例")
	})
	if got.Event != "download_failed" || got.Success || got.Failed != 1 || len(got.Items) != 1 {
		t.Fatalf("unexpected failed payload: %+v", got)
	}
	if got.Items[0].Status != "failed" || got.Items[0].Error != "录制失败: 示例" || got.Items[0].Title != "直播标题" {
		t.Fatalf("unexpected failed item: %+v", got.Items[0])
	}
}

func TestWebhookSkippedAndBatchItems(t *testing.T) {
	dir := t.TempDir()
	tasks := []*Task{
		{Kind: "video", GroupTitle: "视频A", Label: "BV1aaa", Owner: "UP", Meta: map[string]any{"bvid": "BV1aaa"}},
		{Kind: "video", GroupTitle: "视频B", Label: "BV1bbb", Owner: "UP", Meta: map[string]any{"bvid": "BV1bbb"}},
	}
	items := []runItem{
		{index: 1, task: tasks[0], outcome: &itemOutcome{Paths: []string{filepath.Join(dir, "A.mp4")}, Skipped: true, Finished: true, Succeeded: true}},
		{index: 2, task: tasks[1], outcome: &itemOutcome{Paths: []string{filepath.Join(dir, "B.mp4")}, Finished: true, Succeeded: true}},
	}
	got := captureWebhook(t, func(cl *Client) {
		sendDownloadWebhook(cl, true, buildWebhookItems(items, nil), 2, 0, "")
	})
	if got.Title != "" || len(got.Items) != 2 {
		t.Fatalf("batch payload = %+v", got)
	}
	if got.Items[0].Status != "skipped" || got.Items[0].Path != filepath.Join(dir, "A.mp4") {
		t.Fatalf("skipped item = %+v", got.Items[0])
	}
	if got.Items[1].Status != "success" || got.Items[1].BVID != "BV1bbb" {
		t.Fatalf("success item = %+v", got.Items[1])
	}
	// Items not reached (e.g. stopped batch) are explicitly marked instead of "success".
	notRun := runItem{index: 3, task: tasks[1], outcome: &itemOutcome{}}
	got = captureWebhook(t, func(cl *Client) {
		sendDownloadWebhook(cl, false, []webhookItem{makeWebhookItem(notRun, "")}, 3, 1, "err")
	})
	if got.Items[0].Status != "not_run" {
		t.Fatalf("not-run status = %+v", got.Items[0])
	}
}
