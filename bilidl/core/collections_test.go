package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseCollectionInputs(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		in, kind, id string
	}{
		{"up:158597454", "up", "158597454"},
		{"space:158597454", "up", "158597454"},
		{"https://space.bilibili.com/158597454", "up", "158597454"},
		{"https://space.bilibili.com/158597454/video?tid=0", "up", "158597454"},
		{"https://space.bilibili.com/158597454/upload/video", "up", "158597454"},
		{"fav:3487600088", "fav", "3487600088"},
		{"favlist:3487600088", "fav", "3487600088"},
		{"https://space.bilibili.com/1725148588/favlist?fid=3487600088", "fav", "3487600088"},
		{"https://www.bilibili.com/medialist/detail/ml3487600088", "fav", "3487600088"},
		{"https://www.bilibili.com/list/ml3487600088?spm_id_from=333", "fav", "3487600088"},
	}
	for _, tc := range cases {
		got, err := parseInput(ctx, nil, tc.in)
		if err != nil {
			t.Fatalf("parseInput(%q): %v", tc.in, err)
		}
		if got.Kind != tc.kind || got.ID != tc.id {
			t.Fatalf("parseInput(%q) = %s/%s, want %s/%s", tc.in, got.Kind, got.ID, tc.kind, tc.id)
		}
	}
	if _, err := parseInput(ctx, nil, "https://space.bilibili.com/1725148588/favlist"); err == nil {
		t.Fatal("expected error for favlist URL without fid")
	}
	if _, err := parseInput(ctx, nil, "up:abc"); err == nil {
		t.Fatal("expected error for invalid up id")
	}
}

type rewriteAPITransport struct {
	target string
}

func (rt rewriteAPITransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host == "api.bilibili.com" {
		u := *r.URL
		u.Scheme = "http"
		u.Host = strings.TrimPrefix(rt.target, "http://")
		r2 := r.Clone(r.Context())
		r2.URL = &u
		return http.DefaultTransport.RoundTrip(r2)
	}
	return http.DefaultTransport.RoundTrip(r)
}

func newCollectionTestClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &Client{
		cookies: map[string]string{"SESSDATA": "test", "bili_jct": "test"},
		http:    &http.Client{Transport: rewriteAPITransport{target: srv.URL}},
		ua:      "test-agent",
		imgKey:  "7cd084941338484aae1ad9425b84077c",
		subKey:  "4932caff0ff746eab6f01bf08b70ac45",
		wbiAt:   time.Now(),
	}
}

func TestResolveUploaderAndFetch(t *testing.T) {
	var viewCalls atomic.Int32
	cl := newCollectionTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/x/space/wbi/acc/info":
			_, _ = w.Write([]byte(`{"code":0,"data":{"mid":158597454,"name":"测试UP","face":"http://i2.hdslb.com/face.jpg","sign":"签名"}}`))
		case "/x/space/wbi/arc/search":
			if r.URL.Query().Get("pn") != "1" {
				t.Errorf("unexpected pn=%s", r.URL.Query().Get("pn"))
			}
			_, _ = w.Write([]byte(`{"code":0,"data":{"page":{"pn":1,"ps":50,"count":2},"list":{"vlist":[
				{"aid":100,"bvid":"BV1aaaaaaaaa","title":"视频一","pic":"//i2.hdslb.com/p1.jpg","length":"04:53","author":"测试UP","created":1700000000},
				{"aid":200,"bvid":"BV1bbbbbbbbb","title":"视频二","pic":"http://i2.hdslb.com/p2.jpg","length":"1:02:03","author":"测试UP","created":1700000001}
			]}}}`))
		case "/x/web-interface/wbi/view":
			viewCalls.Add(1)
			_, _ = w.Write([]byte(`{"code":0,"data":{"bvid":"BV1aaaaaaaaa","aid":100,"cid":111,"title":"视频一","pages":[{"cid":222,"page":1,"part":"P1"}]}}`))
		case "/x/player/wbi/playurl":
			if r.URL.Query().Get("cid") != "222" || r.URL.Query().Get("bvid") != "BV1aaaaaaaaa" {
				t.Errorf("unexpected playurl query: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"code":0,"data":{"quality":16,"accept_quality":[16]}}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	})
	res, err := ResolveTarget(context.Background(), cl, "up:158597454", ResolveOptions{CollectionAll: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Kind != "up" || res.Title != "测试UP" || len(res.Tasks) != 2 {
		t.Fatalf("unexpected resolved: %+v tasks=%d", res, len(res.Tasks))
	}
	if res.Tasks[0].Label != "BV1aaaaaaaaa" || res.Tasks[1].GroupTitle != "视频二" {
		t.Fatalf("unexpected task labels: %+v %+v", res.Tasks[0], res.Tasks[1])
	}
	if got := metaInt64(res.Tasks[1].Meta, "duration"); got != 3723 {
		t.Fatalf("duration = %d, want 3723", got)
	}
	if res.Tasks[0].Cover != "https://i2.hdslb.com/p1.jpg" {
		t.Fatalf("cover = %q", res.Tasks[0].Cover)
	}
	play, err := res.Tasks[0].Fetch(context.Background())
	if err != nil || play == nil {
		t.Fatalf("Fetch: play=%v err=%v", play, err)
	}
	if got := metaInt64(res.Tasks[0].Meta, "cid"); got != 222 {
		t.Fatalf("cid meta = %d, want 222", got)
	}
	if viewCalls.Load() != 1 {
		t.Fatalf("view calls = %d", viewCalls.Load())
	}
}

func TestResolveFavlistSelectionAndSkip(t *testing.T) {
	cl := newCollectionTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/x/v3/fav/resource/list" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("media_id") != "3487600088" {
			t.Errorf("media_id=%s", r.URL.Query().Get("media_id"))
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"info":{"id":3487600088,"title":"测试收藏夹","upper":{"mid":1,"name":"收藏者"}},"has_more":false,"medias":[
			{"id":100,"type":2,"bvid":"BV1ccccccccc","title":"收藏视频一","cover":"//i2.hdslb.com/c1.jpg","duration":38,"pubtime":1700000000,"upper":{"mid":2,"name":"UP1"}},
			{"id":999,"type":24,"bvid":"BV1ddddddddd","title":"音频内容","duration":100,"upper":{"mid":0,"name":""}},
			{"id":200,"type":2,"bvid":"BV1eeeeeeeee","title":"收藏视频二","cover":"http://i2.hdslb.com/c2.jpg","duration":60,"upper":{"mid":3,"name":"UP2"}}
		]}}`))
	})
	ctx := context.Background()
	all, err := ResolveTarget(ctx, cl, "https://space.bilibili.com/1725148588/favlist?fid=3487600088", ResolveOptions{CollectionAll: true})
	if err != nil {
		t.Fatal(err)
	}
	if all.Kind != "fav" || all.Title != "测试收藏夹" || all.Owner != "收藏者" || len(all.Tasks) != 2 {
		t.Fatalf("unexpected favorite resolved: %+v tasks=%d", all, len(all.Tasks))
	}
	if !strings.Contains(all.Desc, "已跳过 1 项非视频内容") {
		t.Fatalf("desc=%q", all.Desc)
	}
	first, err := ResolveTarget(ctx, cl, "fav:3487600088", ResolveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Tasks) != 1 || first.Tasks[0].Label != "BV1ccccccccc" {
		t.Fatalf("default selection should be first item, got %+v", first.Tasks)
	}
	second, err := ResolveTarget(ctx, cl, "fav:3487600088", ResolveOptions{PartSpec: "2"})
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Tasks) != 1 || second.Tasks[0].Label != "BV1eeeeeeeee" {
		t.Fatalf("part selection failed: %+v", second.Tasks)
	}
}

func TestComputeTaskPathsCollectionFolder(t *testing.T) {
	res := &Resolved{Kind: "fav", Title: "我的收藏"}
	task := &Task{Kind: "video", GroupTitle: "标题", Label: "BV1xxxxxxxxx", TotalInSet: 1}
	opts := defaultDownloadOptions()
	final, _, _ := computeTaskPaths(runItem{res: res, task: task}, opts, false)
	if !strings.Contains(final, "我的收藏") || !strings.HasSuffix(final, "标题.mp4") {
		t.Fatalf("unexpected collection path: %s", final)
	}
}
