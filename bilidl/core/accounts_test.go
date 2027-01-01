package core

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestConfig(t *testing.T, cfg *Config) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "config.json")
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func makeTestAccount(id, name string) Account {
	return Account{
		ID:   id,
		Name: name,
		Cookies: map[string]string{
			"SESSDATA":   "sess-" + id,
			"bili_jct":   "jct-" + id,
			"DedeUserID": id,
			"buvid3":     "buvid-" + id,
		},
		RefreshToken: "refresh-" + id,
		SavedAt:      "2026-12-22T18:00:00+08:00",
	}
}

func newTestPoolClient(t *testing.T, cfg *Config) (*Client, string) {
	t.Helper()
	path := writeTestConfig(t, cfg)
	cl, err := newClient(context.Background(), &GlobalFlags{ConfigPath: path})
	if err != nil {
		t.Fatalf("newClient: %v", err)
	}
	return cl, path
}

func TestLegacyConfigMigratesToAccountPool(t *testing.T) {
	legacy := &Config{
		Cookies: map[string]string{
			"SESSDATA": "old-sess", "bili_jct": "old-jct", "DedeUserID": "1725148588", "buvid3": "device",
		},
		RefreshToken: "old-refresh",
		SavedAt:      "2026-12-22T18:39:40+08:00",
	}
	cl, _ := newTestPoolClient(t, legacy)
	infos := cl.ListAccounts()
	if len(infos) != 1 || infos[0].ID != "1725148588" || !infos[0].Active || !infos[0].HasRefresh {
		t.Fatalf("unexpected migrated accounts: %+v", infos)
	}
	if got := cl.GetRefreshToken(); got != "old-refresh" {
		t.Fatalf("refresh token = %q", got)
	}
	if err := cl.saveConfig(); err != nil {
		t.Fatal(err)
	}
	var saved Config
	b, err := os.ReadFile(cl.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &saved); err != nil {
		t.Fatal(err)
	}
	if len(saved.Accounts) != 1 || saved.ActiveAccount != "1725148588" || saved.Cookies["SESSDATA"] != "old-sess" {
		t.Fatalf("unexpected saved config: %+v", saved)
	}
}

func TestUseRemoveAndLogoutAccounts(t *testing.T) {
	cfg := &Config{
		Accounts:      []Account{makeTestAccount("1001", "账号甲"), makeTestAccount("1002", "账号乙"), makeTestAccount("1003", "账号丙")},
		ActiveAccount: "1001",
	}
	cl, path := newTestPoolClient(t, cfg)
	if _, err := cl.UseAccountRef("2"); err != nil {
		t.Fatalf("use by index: %v", err)
	}
	if id, _ := cl.ActiveAccountIdentity(); id != "1002" {
		t.Fatalf("active = %q, want 1002", id)
	}
	if cl.getCookie("SESSDATA") != "sess-1002" {
		t.Fatalf("cookies not switched: %q", cl.getCookie("SESSDATA"))
	}
	// legacy top-level mirror should follow active account for bili-web/old clients
	var disk Config
	b, _ := os.ReadFile(path)
	_ = json.Unmarshal(b, &disk)
	if disk.Cookies["SESSDATA"] != "sess-1002" || disk.ActiveAccount != "1002" {
		t.Fatalf("mirror not updated: active=%q cookies=%v", disk.ActiveAccount, disk.Cookies)
	}

	removed, next, err := cl.RemoveAccountRef("1002")
	if err != nil {
		t.Fatalf("remove active: %v", err)
	}
	if !strings.Contains(removed, "账号乙") || !strings.Contains(next, "账号甲") {
		t.Fatalf("remove result removed=%q next=%q", removed, next)
	}
	if cl.AccountCount() != 2 || cl.getCookie("SESSDATA") != "sess-1001" {
		t.Fatalf("after remove count=%d active cookie=%q", cl.AccountCount(), cl.getCookie("SESSDATA"))
	}

	removed, next, err = cl.LogoutActive(false)
	if err != nil {
		t.Fatalf("logout active: %v", err)
	}
	if !strings.Contains(removed, "账号甲") || !strings.Contains(next, "账号丙") {
		t.Fatalf("logout result removed=%q next=%q", removed, next)
	}
	if cl.AccountCount() != 1 || cl.getCookie("SESSDATA") != "sess-1003" {
		t.Fatalf("after logout count=%d cookie=%q", cl.AccountCount(), cl.getCookie("SESSDATA"))
	}
	if _, next, err := cl.LogoutActive(false); err != nil || next != "" || cl.AccountCount() != 0 {
		t.Fatalf("final logout err=%v next=%q count=%d", err, next, cl.AccountCount())
	}
}

func TestSaveLoginAccountUpsertsAndKeepsToken(t *testing.T) {
	cfg := &Config{Accounts: []Account{makeTestAccount("1001", "账号甲")}, ActiveAccount: "1001"}
	cl, _ := newTestPoolClient(t, cfg)
	// Simulate login result for a second account, carrying device cookies from the first session.
	cl.mu.Lock()
	cl.cookies = map[string]string{
		"SESSDATA": "sess-1002-new", "bili_jct": "jct-1002", "DedeUserID": "1002", "buvid3": "device",
	}
	cl.mu.Unlock()
	nav := &NavResp{}
	nav.Data.IsLogin = true
	nav.Data.Mid = 1002
	nav.Data.Uname = "账号乙"
	created, err := cl.saveLoginAccount(nav, "refresh-1002")
	if err != nil || !created {
		t.Fatalf("save new: created=%v err=%v", created, err)
	}
	if cl.AccountCount() != 2 || cl.getCookie("SESSDATA") != "sess-1002-new" {
		t.Fatalf("account count=%d cookie=%q", cl.AccountCount(), cl.getCookie("SESSDATA"))
	}
	// Updating same account without a new refresh token preserves the saved token.
	cl.mu.Lock()
	cl.cookies["SESSDATA"] = "sess-1002-updated"
	cl.mu.Unlock()
	created, err = cl.saveLoginAccount(nav, "")
	if err != nil || created {
		t.Fatalf("update same: created=%v err=%v", created, err)
	}
	if got := cl.GetRefreshToken(); got != "refresh-1002" {
		t.Fatalf("preserved refresh token = %q", got)
	}
	infos := cl.ListAccounts()
	if len(infos) != 2 || infos[1].Name != "账号乙" || !infos[1].Active {
		t.Fatalf("unexpected infos: %+v", infos)
	}
}

func TestFailoverRotatesToNextAccountAndSucceeds(t *testing.T) {
	cfg := &Config{
		Accounts:      []Account{makeTestAccount("1001", "甲"), makeTestAccount("1002", "乙"), makeTestAccount("1003", "丙")},
		ActiveAccount: "1001",
	}
	cl, _ := newTestPoolClient(t, cfg)
	var calls []string
	err := RunWithAccountFailover(context.Background(), cl, func() error {
		id, _ := cl.ActiveAccountIdentity()
		calls = append(calls, id)
		if id == "1001" || id == "1002" {
			return &APIError{Code: -412, Message: "请求被拦截"}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("failover returned error: %v", err)
	}
	want := []string{"1001", "1002", "1003"}
	if strings.Join(calls, ",") != strings.Join(want, ",") {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
	if id, _ := cl.ActiveAccountIdentity(); id != "1003" {
		t.Fatalf("active = %q, want 1003", id)
	}
	if cl.getCookie("SESSDATA") != "sess-1003" {
		t.Fatalf("cookies not switched: %q", cl.getCookie("SESSDATA"))
	}
	var disk Config
	b, _ := os.ReadFile(cl.cfgPath)
	_ = json.Unmarshal(b, &disk)
	if disk.ActiveAccount != "1003" || disk.Cookies["SESSDATA"] != "sess-1003" {
		t.Fatalf("active switch not persisted: %+v", disk)
	}
}

func TestFailoverAllAccountsUnavailableAndNonRiskError(t *testing.T) {
	cfg := &Config{Accounts: []Account{makeTestAccount("1001", "甲"), makeTestAccount("1002", "乙")}, ActiveAccount: "1001"}
	cl, _ := newTestPoolClient(t, cfg)
	attempts := 0
	err := RunWithAccountFailover(context.Background(), cl, func() error {
		attempts++
		return errors.New("HTTP 412: blocked")
	})
	if err == nil || !strings.Contains(err.Error(), "所有已保存账号均不可用") || attempts != 2 {
		t.Fatalf("all-fail err=%v attempts=%d", err, attempts)
	}

	cfg2 := &Config{Accounts: []Account{makeTestAccount("1001", "甲"), makeTestAccount("1002", "乙")}, ActiveAccount: "1001"}
	cl2, _ := newTestPoolClient(t, cfg2)
	attempts = 0
	boom := errors.New("视频不存在")
	err = RunWithAccountFailover(context.Background(), cl2, func() error {
		attempts++
		return boom
	})
	if !errors.Is(err, boom) || attempts != 1 {
		t.Fatalf("non-risk error err=%v attempts=%d", err, attempts)
	}
	if id, _ := cl2.ActiveAccountIdentity(); id != "1001" {
		t.Fatalf("non-risk error switched account to %q", id)
	}
}

func TestIsAccountFailoverError(t *testing.T) {
	yes := []error{
		&APIError{Code: -412, Message: "请求被拦截"},
		&APIError{Code: -101, Message: "账号未登录"},
		errors.New("HTTP 429: too many requests"),
		errors.New("下载失败: 触发风控"),
	}
	for _, err := range yes {
		if !IsAccountFailoverError(err) {
			t.Errorf("expected failover for %v", err)
		}
	}
	no := []error{nil, &APIError{Code: -404, Message: "啥都木有"}, errors.New("ffmpeg 混流失败")}
	for _, err := range no {
		if IsAccountFailoverError(err) {
			t.Errorf("unexpected failover for %v", err)
		}
	}
}
