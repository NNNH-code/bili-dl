package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPreferredCDNHostList(t *testing.T) {
	want := []string{
		"upos-sz-mirrorali.bilivideo.com",
		"upos-sz-mirroralio1.bilivideo.com",
		"upos-sz-mirrorcos.bilivideo.com",
		"upos-sz-mirrorcosb.bilivideo.com",
		"upos-sz-mirrorcoso2.bilivideo.com",
		"upos-sz-mirrorhw.bilivideo.com",
		"upos-sz-mirrorhwo1.bilivideo.com",
		"upos-sz-mirrorhwo2.bilivideo.com",
		"upos-sz-mirror08c.bilivideo.com",
		"upos-sz-mirror08h.bilivideo.com",
		"upos-sz-mirror08ct.bilivideo.com",
		"upos-tf-all-hw.bilivideo.com",
		"upos-tf-all-tx.bilivideo.com",
		"upos-hz-mirrorakam.akamaized.net",
		"upos-sz-mirroraliov.bilivideo.com",
		"upos-sz-mirrorcosov.bilivideo.com",
		"upos-sz-mirrorhwov.bilivideo.com",
		"cn-hk-eq-bcache-01.bilivideo.com",
		"upos-sz-estgoss.bilivideo.com",
		"upos-sz-estgcos.bilivideo.com",
	}
	if len(PreferredCDNHosts) != len(want) {
		t.Fatalf("preferred CDN count = %d, want %d", len(PreferredCDNHosts), len(want))
	}
	for i := range want {
		if PreferredCDNHosts[i] != want[i] {
			t.Fatalf("preferred CDN[%d] = %s, want %s", i, PreferredCDNHosts[i], want[i])
		}
	}
}

func TestSplitCDNCandidatesRewritesAndFallsBack(t *testing.T) {
	pcdn := "https://b-baaaw79txv1hrw3c8upt73k9fsi.edge.mountaintoys.cn:4483/upgcxcode/12/34/567-1-192.mp4?deadline=123&sign=abc"
	preferred, fallback := splitCDNCandidates([]string{pcdn})
	if len(preferred) != len(PreferredCDNHosts) {
		t.Fatalf("preferred count = %d, want %d", len(preferred), len(PreferredCDNHosts))
	}
	for i, host := range PreferredCDNHosts {
		want := "https://" + host + "/upgcxcode/12/34/567-1-192.mp4?deadline=123&sign=abc"
		if preferred[i] != want {
			t.Fatalf("preferred[%d] = %s, want %s", i, preferred[i], want)
		}
	}
	if len(fallback) != 1 || fallback[0] != pcdn {
		t.Fatalf("fallback = %v, want [%s]", fallback, pcdn)
	}

	// Local/test URLs must not be rewritten to real CDN hosts.
	local := "http://127.0.0.1:12345/file.bin"
	preferred, fallback = splitCDNCandidates([]string{local})
	if len(preferred) != 0 || len(fallback) != 1 || fallback[0] != local {
		t.Fatalf("local split = preferred %v fallback %v", preferred, fallback)
	}
}

func TestPickStreamURLFallsBackToRespondingMirror(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer slow.Close()
	fast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write([]byte{0})
	}))
	defer fast.Close()
	cl := &Client{ua: "test", http: &http.Client{Timeout: 10 * time.Second}}
	start := time.Now()
	u, ok := pickStreamURL(context.Background(), cl, []string{slow.URL, fast.URL}, "")
	if !ok || u != fast.URL {
		t.Fatalf("pickStreamURL = %q ok=%v, want %s", u, ok, fast.URL)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("pickStreamURL waited too long: %v", time.Since(start))
	}
}

func TestPreferredStreamURLUsesMirrorForBilibiliMedia(t *testing.T) {
	// Ensure a Bilibili-looking URL is recognized for mirror rewrites, but do
	// not make real network calls here; just verify the candidate split.
	u := "https://upos-sz-mirrorhw.bilivideo.com/upgcxcode/a/b/c.m4s?x=1"
	preferred, fallback := splitCDNCandidates([]string{u})
	if len(preferred) != len(PreferredCDNHosts) {
		t.Fatalf("preferred = %d, want %d", len(preferred), len(PreferredCDNHosts))
	}
	if len(fallback) != 0 {
		t.Fatalf("known mirror original should be covered by preferred list, fallback=%v", fallback)
	}
	if !strings.HasSuffix(preferred[len(preferred)-1], "/upgcxcode/a/b/c.m4s?x=1") {
		t.Fatalf("unexpected rewritten URL: %s", preferred[len(preferred)-1])
	}
}

func TestBuildCDNOrderPutsProbedMirrorBeforeFallback(t *testing.T) {
	preferred := []string{"https://a.mirror/x", "https://b.mirror/x", "https://c.mirror/x"}
	fallback := []string{"https://pcdn/x", "https://pcdn2/x"}
	order := buildCDNOrder("https://b.mirror/x", preferred, fallback)
	want := []string{"https://b.mirror/x", "https://pcdn/x", "https://pcdn2/x", "https://a.mirror/x", "https://c.mirror/x"}
	if len(order) != len(want) {
		t.Fatalf("order = %v, want %v", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("order[%d] = %q, want %q (order=%v)", i, order[i], want[i], order)
		}
	}
	fallbackOnly := buildCDNOrder("https://pcdn2/x", nil, fallback)
	if len(fallbackOnly) != 2 || fallbackOnly[0] != "https://pcdn2/x" || fallbackOnly[1] != "https://pcdn/x" {
		t.Fatalf("fallback-only order = %v", fallbackOnly)
	}
}
