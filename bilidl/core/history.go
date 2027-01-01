package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type downloadHistory struct {
	Version int                      `json:"version"`
	Items   map[string]historyRecord `json:"items"`
}

type historyRecord struct {
	Path      string `json:"path"`
	Title     string `json:"title"`
	Time      string `json:"time"`
	Published bool   `json:"published,omitempty"`
}

var historyMu sync.Mutex

func (c *Client) historyPath() string {
	if c == nil || strings.TrimSpace(c.settingsPath) == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(c.settingsPath), "history.json")
}

func historyKey(task *Task) string {
	if task == nil {
		return ""
	}
	base := strings.TrimSpace(task.PageURL)
	if base == "" {
		base = strings.TrimSpace(task.GroupTitle)
	}
	return task.Kind + "|" + base + "|" + strings.TrimSpace(task.Label)
}

func (c *Client) loadHistoryLocked(p string) downloadHistory {
	h := downloadHistory{Version: 1, Items: map[string]historyRecord{}}
	b, err := os.ReadFile(p)
	if err != nil {
		return h
	}
	_ = json.Unmarshal(b, &h)
	if h.Items == nil {
		h.Items = map[string]historyRecord{}
	}
	return h
}

// isDownloaded reports whether the task was already completed. For records
// published by an embedding host (Android MediaStore / public Download), Path
// is the host-confirmed public file path when available:
//   - existing file => downloaded
//   - Path definitely missing => deleted by the user, allow re-download
//   - legacy published record without Path, or path cannot be inspected
//     (for example Android storage permission was later revoked) => keep the
//     conservative skip behavior
func (c *Client) isDownloaded(task *Task) bool {
	p := c.historyPath()
	if p == "" || task == nil {
		return false
	}
	key := historyKey(task)
	if key == "" {
		return false
	}
	historyMu.Lock()
	defer historyMu.Unlock()
	h := c.loadHistoryLocked(p)
	rec, ok := h.Items[key]
	if !ok {
		return false
	}
	outPath := strings.TrimSpace(rec.Path)
	if rec.Published {
		if outPath == "" {
			return true
		}
		if _, err := os.Stat(outPath); err == nil {
			return true
		} else if !os.IsNotExist(err) {
			// Permission denied / I/O error: we cannot prove deletion.
			return true
		}
		return false
	}
	if outPath == "" {
		return false
	}
	if _, err := os.Stat(outPath); err != nil {
		return false
	}
	return true
}

// markDownloaded stores a completed task in history.json (used by dedupe).
func (c *Client) markDownloaded(task *Task, outPath string) {
	c.markDownloadedRecord(task, outPath, false)
}

// markPublished records a deferred task whose files were confirmed saved by
// the host app (for example Android's public Download folder). When outPath is
// non-empty, later dedupe checks verify that the published file still exists.
func (c *Client) markPublished(task *Task, outPath string) {
	c.markDownloadedRecord(task, strings.TrimSpace(outPath), true)
}

// ClearHistory removes all downloaded-history records used for dedupe. Files
// already saved to disk are not touched. It returns the number of records
// removed.
func (c *Client) ClearHistory() (int, error) {
	p := c.historyPath()
	if p == "" {
		return 0, nil
	}
	historyMu.Lock()
	defer historyMu.Unlock()
	h := c.loadHistoryLocked(p)
	n := len(h.Items)
	h.Version = 1
	h.Items = map[string]historyRecord{}
	b, err := json.MarshalIndent(h, "", "  ")
	if err != nil {
		return 0, err
	}
	if err := writeFileAtomic(p, append(b, '\n'), 0o600); err != nil {
		return 0, err
	}
	return n, nil
}

func (c *Client) markDownloadedRecord(task *Task, outPath string, published bool) {
	p := c.historyPath()
	if p == "" || task == nil {
		return
	}
	key := historyKey(task)
	if key == "" {
		return
	}
	historyMu.Lock()
	defer historyMu.Unlock()
	h := c.loadHistoryLocked(p)
	h.Version = 1
	h.Items[key] = historyRecord{
		Path:      outPath,
		Title:     nonEmpty(task.GroupTitle, task.PartTitle),
		Time:      time.Now().Format(time.RFC3339),
		Published: published,
	}
	b, err := json.MarshalIndent(h, "", "  ")
	if err != nil {
		return
	}
	_ = writeFileAtomic(p, append(b, '\n'), 0o600)
}
