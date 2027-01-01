package core

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"
)

type webhookLive struct {
	RoomID      int64  `json:"room_id,omitempty"`
	Anchor      string `json:"anchor,omitempty"`
	Title       string `json:"title,omitempty"`
	DurationSec int64  `json:"duration_sec,omitempty"`
}

type webhookItem struct {
	Index     int          `json:"index,omitempty"`
	Kind      string       `json:"kind,omitempty"`
	Title     string       `json:"title,omitempty"`
	Part      string       `json:"part,omitempty"`
	PartTitle string       `json:"part_title,omitempty"`
	Owner     string       `json:"owner,omitempty"`
	BVID      string       `json:"bvid,omitempty"`
	URL       string       `json:"url,omitempty"`
	Path      string       `json:"path,omitempty"`
	Paths     []string     `json:"paths,omitempty"`
	Status    string       `json:"status"`
	Error     string       `json:"error,omitempty"`
	Live      *webhookLive `json:"live,omitempty"`
}

type webhookPayload struct {
	Event     string        `json:"event"`
	Tool      string        `json:"tool"`
	Success   bool          `json:"success"`
	Kind      string        `json:"kind,omitempty"`
	Total     int           `json:"total"`
	Failed    int           `json:"failed"`
	Title     string        `json:"title,omitempty"`
	Items     []webhookItem `json:"items,omitempty"`
	Error     string        `json:"error,omitempty"`
	Timestamp string        `json:"timestamp"`
}

func webhookAbsPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	if len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') {
		return p
	}
	if abs, err := filepath.Abs(p); err == nil {
		return filepath.Clean(abs)
	}
	return p
}

func makeWebhookItem(it runItem, errMsg string) webhookItem {
	wi := webhookItem{Index: it.index}
	t := it.task
	if t == nil {
		wi.Status = "not_run"
		if errMsg != "" {
			wi.Status = "failed"
			wi.Error = errMsg
		}
		return wi
	}
	wi.Kind = t.Kind
	wi.Title = strings.TrimSpace(t.GroupTitle)
	if wi.Title == "" {
		wi.Title = strings.TrimSpace(t.PartTitle)
		if wi.Title == "" && it.res != nil {
			wi.Title = strings.TrimSpace(it.res.Title)
		}
	}
	wi.Owner = strings.TrimSpace(t.Owner)
	if wi.Owner == "" && it.res != nil {
		wi.Owner = strings.TrimSpace(it.res.Owner)
	}
	wi.URL = t.PageURL
	if t.Meta != nil {
		if bv, ok := t.Meta["bvid"].(string); ok {
			wi.BVID = strings.TrimSpace(bv)
		}
	}
	part := strings.TrimSpace(t.Label)
	if part == "LIVE" || (wi.BVID != "" && strings.EqualFold(part, wi.BVID)) {
		part = ""
	}
	wi.Part = part
	if pt := strings.TrimSpace(t.PartTitle); pt != "" && pt != wi.Title {
		wi.PartTitle = pt
	}
	if t.Kind == "live" && t.Live != nil {
		wi.Live = &webhookLive{
			RoomID: t.Live.RoomID,
			Anchor: strings.TrimSpace(t.Live.Anchor),
			Title:  strings.TrimSpace(t.Live.Title),
		}
	}
	wi.Status = "not_run"
	if it.outcome != nil {
		if it.outcome.Finished {
			if it.outcome.Skipped {
				wi.Status = "skipped"
			} else {
				wi.Status = "success"
			}
		}
		for _, p := range it.outcome.Paths {
			if abs := webhookAbsPath(p); abs != "" {
				wi.Paths = append(wi.Paths, abs)
			}
		}
		if len(wi.Paths) > 0 {
			wi.Path = wi.Paths[0]
		}
		if wi.Live != nil && it.outcome.LiveDurationSec > 0 {
			wi.Live.DurationSec = it.outcome.LiveDurationSec
		}
	}
	if errMsg != "" {
		wi.Status = "failed"
		wi.Error = errMsg
	}
	return wi
}

func buildWebhookItems(items []runItem, errs map[int]string) []webhookItem {
	out := make([]webhookItem, 0, len(items))
	for _, it := range items {
		errMsg := ""
		if errs != nil {
			errMsg = errs[it.index]
		}
		out = append(out, makeWebhookItem(it, errMsg))
	}
	return out
}

// sendDownloadWebhook posts a JSON summary with per-item details (title, part,
// owner, output path, live metadata and status) to general.webhook_url when
// configured. Failures are reported as a warning and never fail the download.
func sendDownloadWebhook(cl *Client, success bool, items []webhookItem, total, failed int, errMsg string) {
	if cl == nil {
		return
	}
	url := strings.TrimSpace(cl.settings.General.WebhookURL)
	if url == "" {
		return
	}
	payload := webhookPayload{
		Event:     "download_complete",
		Tool:      "bili-dl",
		Success:   success,
		Total:     total,
		Failed:    failed,
		Items:     items,
		Error:     errMsg,
		Timestamp: time.Now().Format(time.RFC3339),
	}
	if !success {
		payload.Event = "download_failed"
	}
	kind := ""
	uniform := true
	for _, it := range items {
		if it.Kind == "" {
			continue
		}
		if kind == "" {
			kind = it.Kind
		} else if kind != it.Kind {
			uniform = false
		}
	}
	if kind != "" {
		if uniform {
			payload.Kind = kind
		} else {
			payload.Kind = "mixed"
		}
	}
	if total == 1 && len(items) == 1 {
		payload.Title = items[0].Title
	}
	b, _ := json.Marshal(payload)
	logDebugf("Webhook 请求: %s", string(b))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		logInfof("  Webhook: 请求创建失败: %v\n", err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "bili-dl")
	client := cl.http
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		logInfof("  Webhook: 发送失败: %v\n", err)
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	logDebugf("Webhook 响应: HTTP %d", resp.StatusCode)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		logInfof("  Webhook: 服务器返回 HTTP %d\n", resp.StatusCode)
		return
	}
	logInfoln("  Webhook: 已发送完成通知")
}
