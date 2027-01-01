package core

import (
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestLongTitleKeepsTaskIdentity(t *testing.T) {
	root := t.TempDir()
	opts := defaultDownloadOptions()
	opts.Output = root
	title := strings.Repeat("非常长的视频标题", 24)
	const bv = "BV1AbCdEfGhI"
	task := &Task{
		Kind:       "video",
		GroupTitle: title,
		PartTitle:  title,
		Label:      bv,
		Owner:      "农民日报",
		Meta:       map[string]any{"bvid": bv},
	}
	res := &Resolved{Kind: "video", Title: title}
	p, _, tmp := computeTaskPaths(runItem{res: res, task: task}, opts, false)
	base := filepath.Base(p)
	if !strings.HasSuffix(base, " ["+bv+"].mp4") {
		t.Fatalf("long title must keep identity before extension: %s", base)
	}
	stem := strings.TrimSuffix(base, ".mp4")
	if len(stem) > maxFilenameBytes {
		t.Fatalf("stem exceeds byte limit: %d bytes", len(stem))
	}
	if !utf8.ValidString(stem) {
		t.Fatalf("stem is not valid UTF-8: %q", stem)
	}
	if !strings.Contains(filepath.Base(tmp), "["+bv+"]-") {
		t.Fatalf("temp dir must keep identity: %s", filepath.Base(tmp))
	}
}

func TestLongMultipartNameKeepsLabelAndIdentity(t *testing.T) {
	root := t.TempDir()
	opts := defaultDownloadOptions()
	opts.Output = root
	title := strings.Repeat("超长分P合集标题", 30)
	part := strings.Repeat("这是第一部分很长很长的标题", 16)
	const bv = "BV1AbCdEfGhI"
	task := &Task{
		Kind:       "video",
		GroupTitle: title,
		PartTitle:  part,
		Label:      "P02",
		Owner:      "UP主",
		TotalInSet: 3,
		Meta:       map[string]any{"bvid": bv},
	}
	res := &Resolved{Kind: "up", Title: "合集"}
	p, _, _ := computeTaskPaths(runItem{res: res, task: task}, opts, false)
	base := filepath.Base(p)
	if !strings.HasSuffix(base, " ["+bv+"].mp4") {
		t.Fatalf("multipart name must keep identity: %s", base)
	}
	stem := strings.TrimSuffix(base, ".mp4")
	if !strings.Contains(stem, " - P02") {
		t.Fatalf("multipart name must keep part label: %s", stem)
	}
	if len(stem) > maxFilenameBytes {
		t.Fatalf("multipart stem exceeds byte limit: %d bytes", len(stem))
	}
	if !utf8.ValidString(stem) {
		t.Fatalf("multipart stem is not valid UTF-8: %q", stem)
	}
}
