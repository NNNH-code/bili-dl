package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/NNNH-code/bili-dl/bilidl/settings"
)

func TestParseSubscriptionListing(t *testing.T) {
	raw := `类型: 合集
标题: 合集·样片日记
UP主: 测试UP
共 2 个视频
[1/2] 第一篇 标题里有 [方括号] [BV1YHU5zNEcc]
[2/2] 第二篇 [av12345]
`
	listing, err := parseSubscriptionListing(raw)
	if err != nil {
		t.Fatalf("parse listing: %v", err)
	}
	if listing.Title != "合集·样片日记" || listing.Kind != "合集" {
		t.Fatalf("unexpected meta: %+v", listing)
	}
	if len(listing.Entries) != 2 || listing.Entries[0].ID != "BV1YHU5zNEcc" || listing.Entries[1].ID != "av12345" {
		t.Fatalf("unexpected entries: %+v", listing.Entries)
	}
	if listing.Entries[0].Title != "第一篇 标题里有 [方括号]" {
		t.Fatalf("unexpected title: %q", listing.Entries[0].Title)
	}
	if _, err := parseSubscriptionListing("没有任何视频条目"); err == nil {
		t.Fatal("expected error for empty listing")
	}
}

func TestSubscriptionAddCheckAndPersist(t *testing.T) {
	dir := t.TempDir()
	cli := filepath.Join(dir, "bilidl")
	listingPath := filepath.Join(dir, "listing.txt")
	logPath := filepath.Join(dir, "downloads.log")
	script := "#!/bin/sh\n" +
		"cmd=\"$1\"; shift\n" +
		"if [ \"$cmd\" = \"info\" ]; then cat \"" + listingPath + "\"; exit 0; fi\n" +
		"if [ \"$cmd\" = \"download\" ]; then echo \"download $*\" >> \"" + logPath + "\"; exit 0; fi\n" +
		"exit 0\n"
	if err := os.WriteFile(cli, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(listingPath, []byte("类型: UP主\n标题: 测试UP\n[1/2] 旧视频一 [BV1aaaaaaaaa]\n[2/2] 旧视频二 [BV1bbbbbbbbb]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	hub := newEventHub()
	jobs := newJobManager(hub)
	jobs.storeDir = dir
	cfg := settings.Defaults()
	cfg.Naming.DefaultDir = filepath.Join(dir, "downloads")
	cfg.Download.Quality = "1080p"
	cfg.Download.Jobs = 1
	m := newSubscriptionManager(cli, dir, dir, jobs, hub, func() (settings.Settings, error) { return cfg, nil })
	view, err := m.Add(context.Background(), "https://space.bilibili.com/12345/video", 15)
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if view.SeenCount != 2 || view.Title != "测试UP" || view.IntervalMin != 15 || !view.Enabled {
		t.Fatalf("unexpected view: %+v", view)
	}
	if _, err := m.Add(context.Background(), "https://space.bilibili.com/12345/video", 15); err == nil {
		t.Fatal("expected duplicate subscription error")
	}

	// No new videos yet.
	v, err := m.check(view.ID, true, false)
	if err != nil {
		t.Fatalf("check no updates: %v", err)
	}
	if v.LastNewCount != 0 || v.LastError != "" {
		t.Fatalf("expected no updates, got %+v", v)
	}

	// New video appears; it should be enqueued and marked seen.
	if err := os.WriteFile(listingPath, []byte("类型: UP主\n标题: 测试UP\n[1/3] 新视频 [BV1ccccccccc]\n[2/3] 旧视频一 [BV1aaaaaaaaa]\n[3/3] 旧视频二 [BV1bbbbbbbbb]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	v, err = m.check(view.ID, true, false)
	if err != nil {
		t.Fatalf("check update: %v", err)
	}
	if v.LastNewCount != 1 || v.SeenCount != 3 {
		t.Fatalf("expected 1 new / 3 seen, got %+v", v)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		b, _ := os.ReadFile(logPath)
		if strings.Contains(string(b), "BV1ccccccccc") {
			if !strings.Contains(string(b), "1080p") {
				t.Fatalf("expected configured quality in args: %s", string(b))
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("new video was not enqueued, log=%q", string(b))
		}
		time.Sleep(30 * time.Millisecond)
	}
	// Waiting for the fake job to finish avoids a stray process after TempDir cleanup.
	time.Sleep(150 * time.Millisecond)

	// Persistence: a fresh manager sees the updated seen set.
	m2 := newSubscriptionManager(cli, dir, dir, jobs, hub, func() (settings.Settings, error) { return cfg, nil })
	views := m2.Views()
	if len(views) != 1 || views[0].SeenCount != 3 || views[0].IntervalMin != 15 {
		t.Fatalf("persistence mismatch: %+v", views)
	}
	disabled := false
	updated, err := m2.Update(view.ID, &disabled, nil)
	if err != nil || updated.Enabled {
		t.Fatalf("update disable: %+v err=%v", updated, err)
	}
	// Manual check still works while auto-check is disabled.
	if _, err := m2.check(view.ID, true, false); err != nil {
		t.Fatalf("manual check: %v", err)
	}
	if !m2.Delete(view.ID) || len(m2.Views()) != 0 {
		t.Fatal("delete failed")
	}
	jobs.Shutdown(2 * time.Second)
}

func TestSplitCookieRecordsAndLinks(t *testing.T) {
	records := splitCookieRecords("SESSDATA=a; bili_jct=1\n\nSESSDATA=b; bili_jct=2\n\nSESSDATA=c; bili_jct=3")
	if len(records) != 3 {
		t.Fatalf("expected 3 cookie records, got %d: %#v", len(records), records)
	}
	links := extractBilibiliTargets("分享标题 https://b23.tv/abc 还有 BV1YHU5zNEcc，合集 https://space.bilibili.com/946974/lists/2046621?type=season")
	if len(links) != 3 || links[0] != "https://b23.tv/abc" || links[1] != "BV1YHU5zNEcc" {
		t.Fatalf("unexpected links: %#v", links)
	}
}

func TestSubscriptionCheckDueRunsBackground(t *testing.T) {
	dir := t.TempDir()
	cli := filepath.Join(dir, "bilidl")
	listingPath := filepath.Join(dir, "listing.txt")
	logPath := filepath.Join(dir, "downloads.log")
	script := "#!/bin/sh\n" +
		"cmd=\"$1\"; shift\n" +
		"if [ \"$cmd\" = \"info\" ]; then cat \"" + listingPath + "\"; exit 0; fi\n" +
		"if [ \"$cmd\" = \"download\" ]; then echo \"download $*\" >> \"" + logPath + "\"; exit 0; fi\n" +
		"exit 0\n"
	if err := os.WriteFile(cli, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(listingPath, []byte("类型: 收藏夹\n标题: 稍后再看\n[1/1] 旧收藏 [BV1aaaaaaaaa]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	hub := newEventHub()
	jobs := newJobManager(hub)
	jobs.storeDir = dir
	cfg := settings.Defaults()
	cfg.Naming.DefaultDir = filepath.Join(dir, "downloads")
	m := newSubscriptionManager(cli, dir, dir, jobs, hub, func() (settings.Settings, error) { return cfg, nil })
	view, err := m.Add(context.Background(), "fav:3487600088", 10)
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if err := os.WriteFile(listingPath, []byte("类型: 收藏夹\n标题: 稍后再看\n[1/2] 新收藏 [BV1ddddddddd]\n[2/2] 旧收藏 [BV1aaaaaaaaa]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Simulate that the configured interval has elapsed.
	m.mu.Lock()
	m.subs[view.ID].LastChecked = time.Now().Add(-11 * time.Minute)
	m.mu.Unlock()
	m.checkDue()
	deadline := time.Now().Add(4 * time.Second)
	for {
		m.mu.Lock()
		seen := len(m.subs[view.ID].Seen)
		m.mu.Unlock()
		b, _ := os.ReadFile(logPath)
		if seen == 2 && strings.Contains(string(b), "BV1ddddddddd") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("background check did not enqueue new video; seen=%d log=%q", seen, string(b))
		}
		time.Sleep(40 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	jobs.Shutdown(2 * time.Second)
}
