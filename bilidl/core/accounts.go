package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

func cloneCookies(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneAccounts(in []Account) []Account {
	out := make([]Account, 0, len(in))
	for _, a := range in {
		b := a
		b.Cookies = cloneCookies(a.Cookies)
		out = append(out, b)
	}
	return out
}

func accountHasLogin(m map[string]string) bool {
	return strings.TrimSpace(m["SESSDATA"]) != "" && strings.TrimSpace(m["bili_jct"]) != ""
}

func accountIDFromCookies(m map[string]string) string {
	if id := strings.TrimSpace(m["DedeUserID"]); id != "" {
		return id
	}
	seed := strings.TrimSpace(m["SESSDATA"])
	if seed == "" {
		seed = strings.TrimSpace(m["bili_jct"])
	}
	if seed != "" {
		sum := sha256.Sum256([]byte(seed))
		return "acct-" + hex.EncodeToString(sum[:4])
	}
	return ""
}

func accountDisplayLabel(a Account) string {
	id := strings.TrimSpace(a.ID)
	name := strings.TrimSpace(a.Name)
	switch {
	case name != "" && id != "":
		if _, err := strconv.ParseInt(id, 10, 64); err == nil {
			return fmt.Sprintf("%s（UID %s）", name, id)
		}
		return name + "（" + id + "）"
	case name != "":
		return name
	case id != "":
		if _, err := strconv.ParseInt(id, 10, 64); err == nil {
			return "UID " + id
		}
		return id
	default:
		return "未命名账号"
	}
}

func normalizeConfig(cfg *Config) {
	if cfg == nil {
		return
	}
	if cfg.Cookies == nil {
		cfg.Cookies = map[string]string{}
	}
	if len(cfg.Accounts) == 0 && len(cfg.Cookies) > 0 {
		id := accountIDFromCookies(cfg.Cookies)
		if id == "" {
			id = "default"
		}
		cfg.Accounts = []Account{{
			ID:           id,
			Cookies:      cloneCookies(cfg.Cookies),
			RefreshToken: cfg.RefreshToken,
			SavedAt:      cfg.SavedAt,
		}}
		cfg.ActiveAccount = id
	}
	if len(cfg.Accounts) > 0 {
		out := make([]Account, 0, len(cfg.Accounts))
		seen := map[string]int{}
		for i, a := range cfg.Accounts {
			a.Cookies = cloneCookies(a.Cookies)
			if a.ID == "" {
				a.ID = accountIDFromCookies(a.Cookies)
			}
			if a.ID == "" {
				a.ID = fmt.Sprintf("account-%d", i+1)
			}
			if idx, ok := seen[a.ID]; ok {
				// Keep the later record if it actually has login cookies.
				if len(a.Cookies) >= len(out[idx].Cookies) {
					out[idx] = a
				}
				continue
			}
			seen[a.ID] = len(out)
			out = append(out, a)
		}
		cfg.Accounts = out
	}
	if len(cfg.Accounts) == 0 {
		cfg.ActiveAccount = ""
		return
	}
	if cfg.ActiveAccount == "" || !configHasAccount(cfg.Accounts, cfg.ActiveAccount) {
		cfg.ActiveAccount = ""
		for _, a := range cfg.Accounts {
			if !a.Disabled && accountHasLogin(a.Cookies) {
				cfg.ActiveAccount = a.ID
				break
			}
		}
		if cfg.ActiveAccount == "" {
			cfg.ActiveAccount = cfg.Accounts[0].ID
		}
	}
}

func configHasAccount(accounts []Account, id string) bool {
	for _, a := range accounts {
		if a.ID == id {
			return true
		}
	}
	return false
}

func (c *Client) findAccountLocked(id string) int {
	for i := range c.accounts {
		if c.accounts[i].ID == id {
			return i
		}
	}
	return -1
}

func (c *Client) activeIndexLocked() int {
	if c.activeAccount != "" {
		if i := c.findAccountLocked(c.activeAccount); i >= 0 {
			return i
		}
	}
	return -1
}

func (c *Client) applyAccountLocked(idx int) {
	if idx < 0 || idx >= len(c.accounts) {
		return
	}
	acc := c.accounts[idx]
	c.activeAccount = acc.ID
	c.cookies = cloneCookies(acc.Cookies)
	if c.cookies == nil {
		c.cookies = map[string]string{}
	}
	c.refreshToken = acc.RefreshToken
}

func (c *Client) syncCurrentToAccountLocked() {
	if c.override {
		return
	}
	idx := c.activeIndexLocked()
	if idx < 0 {
		return
	}
	c.accounts[idx].Cookies = cloneCookies(c.cookies)
	c.accounts[idx].RefreshToken = c.refreshToken
}

// GetRefreshToken returns the refresh token of the active account.
func (c *Client) GetRefreshToken() string {
	if c == nil {
		return ""
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.refreshToken
}

// SetRefreshToken updates the active account refresh token in memory.
func (c *Client) SetRefreshToken(tok string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.refreshToken = strings.TrimSpace(tok)
	c.mu.Unlock()
}

// HasStoredAccounts reports whether any account (saved or active) is available.
func (c *Client) HasStoredAccounts() bool {
	if c == nil {
		return false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if len(c.accounts) > 0 {
		return true
	}
	return len(c.cookies) > 0
}

// AccountCount returns the number of saved accounts in the pool.
func (c *Client) AccountCount() int {
	if c == nil {
		return 0
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.accounts)
}

// ListAccounts returns cookie-free account metadata for CLI/UI display.
func (c *Client) ListAccounts() []AccountInfo {
	if c == nil {
		return nil
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]AccountInfo, 0, len(c.accounts))
	for _, a := range c.accounts {
		out = append(out, AccountInfo{
			ID:         a.ID,
			Name:       a.Name,
			Label:      accountDisplayLabel(a),
			Active:     a.ID == c.activeAccount,
			LoggedIn:   accountHasLogin(a.Cookies),
			HasRefresh: strings.TrimSpace(a.RefreshToken) != "",
			SavedAt:    a.SavedAt,
		})
	}
	return out
}

// ActiveAccountIdentity returns the active account ID and label.
func (c *Client) ActiveAccountIdentity() (id, label string) {
	if c == nil {
		return "", "游客"
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.override {
		if accountHasLogin(c.cookies) {
			return "", "临时账号"
		}
		return "", "游客"
	}
	if idx := c.activeIndexLocked(); idx >= 0 {
		return c.accounts[idx].ID, accountDisplayLabel(c.accounts[idx])
	}
	if accountHasLogin(c.cookies) {
		return accountIDFromCookies(c.cookies), "当前账号"
	}
	return "", "游客"
}

func (c *Client) resolveAccountRefLocked(ref string) (int, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return -1, errors.New("请指定账号 UID 或序号")
	}
	for i := range c.accounts {
		if c.accounts[i].ID == ref {
			return i, nil
		}
	}
	if n, err := strconv.Atoi(ref); err == nil && n >= 1 && n <= len(c.accounts) {
		return n - 1, nil
	}
	for i := range c.accounts {
		if strings.EqualFold(strings.TrimSpace(c.accounts[i].Name), ref) {
			return i, nil
		}
	}
	return -1, fmt.Errorf("找不到账号 %q（可用 bilidl accounts 查看 UID/序号）", ref)
}

// UseAccountRef switches the active account by UID, 1-based index, or exact name.
func (c *Client) UseAccountRef(ref string) (AccountInfo, error) {
	c.mu.Lock()
	idx, err := c.resolveAccountRefLocked(ref)
	if err != nil {
		c.mu.Unlock()
		return AccountInfo{}, err
	}
	if c.activeIndexLocked() != idx {
		c.syncCurrentToAccountLocked()
		c.applyAccountLocked(idx)
	}
	c.override = false
	a := c.accounts[idx]
	info := AccountInfo{
		ID: a.ID, Name: a.Name, Label: accountDisplayLabel(a), Active: true,
		LoggedIn: accountHasLogin(a.Cookies), HasRefresh: a.RefreshToken != "", SavedAt: a.SavedAt,
	}
	c.mu.Unlock()
	if err := c.saveConfig(); err != nil {
		return AccountInfo{}, fmt.Errorf("保存当前账号失败: %w", err)
	}
	return info, nil
}

// RemoveAccountRef deletes an account by UID, 1-based index, or exact name.
// If the active account is removed, the next available account becomes active.
func (c *Client) RemoveAccountRef(ref string) (string, string, error) {
	c.mu.Lock()
	idx, err := c.resolveAccountRefLocked(ref)
	if err != nil {
		c.mu.Unlock()
		return "", "", err
	}
	removed := c.accounts[idx]
	wasActive := removed.ID == c.activeAccount
	if !wasActive {
		c.syncCurrentToAccountLocked()
	}
	c.accounts = append(c.accounts[:idx], c.accounts[idx+1:]...)
	if wasActive {
		c.activeAccount = ""
		c.cookies = map[string]string{}
		c.refreshToken = ""
		if len(c.accounts) > 0 {
			next := -1
			for i := range c.accounts {
				if !c.accounts[i].Disabled && accountHasLogin(c.accounts[i].Cookies) {
					next = i
					break
				}
			}
			if next < 0 {
				next = 0
			}
			c.applyAccountLocked(next)
		}
	}
	newActive := ""
	if ai := c.activeIndexLocked(); ai >= 0 {
		newActive = accountDisplayLabel(c.accounts[ai])
	}
	c.mu.Unlock()
	if err := c.saveConfig(); err != nil {
		return "", "", fmt.Errorf("保存账号配置失败: %w", err)
	}
	return accountDisplayLabel(removed), newActive, nil
}

// LogoutActive removes the current account from the pool (switching to the next
// one when available). With all=true every saved account is cleared.
func (c *Client) LogoutActive(all bool) (removed string, next string, err error) {
	c.mu.Lock()
	if all {
		removedCount := len(c.accounts)
		c.accounts = nil
		c.activeAccount = ""
		c.cookies = map[string]string{}
		c.refreshToken = ""
		c.override = false
		c.mu.Unlock()
		if err := c.saveConfig(); err != nil {
			return "", "", err
		}
		if removedCount > 0 {
			return fmt.Sprintf("%d 个账号", removedCount), "", nil
		}
		return "", "", nil
	}
	if c.activeIndexLocked() < 0 {
		// Anonymous or one-off override session: clear the in-memory session
		// without losing saved accounts.
		c.cookies = map[string]string{}
		c.refreshToken = ""
		c.override = false
		if len(c.accounts) > 0 {
			next := 0
			for i := range c.accounts {
				if !c.accounts[i].Disabled && accountHasLogin(c.accounts[i].Cookies) {
					next = i
					break
				}
			}
			c.applyAccountLocked(next)
		}
		c.mu.Unlock()
		if err := c.saveConfig(); err != nil {
			return "", "", err
		}
		return "", "", nil
	}
	idx := c.activeIndexLocked()
	removed = accountDisplayLabel(c.accounts[idx])
	c.accounts = append(c.accounts[:idx], c.accounts[idx+1:]...)
	c.activeAccount = ""
	c.cookies = map[string]string{}
	c.refreshToken = ""
	if len(c.accounts) > 0 {
		nextIdx := idx
		if nextIdx >= len(c.accounts) {
			nextIdx = 0
		}
		// Prefer the next account with login cookies.
		for n := 0; n < len(c.accounts); n++ {
			j := (idx + n) % len(c.accounts)
			if !c.accounts[j].Disabled && accountHasLogin(c.accounts[j].Cookies) {
				nextIdx = j
				break
			}
		}
		c.applyAccountLocked(nextIdx)
		next = accountDisplayLabel(c.accounts[nextIdx])
	}
	c.override = false
	c.mu.Unlock()
	if err := c.saveConfig(); err != nil {
		return "", "", err
	}
	return removed, next, nil
}

// beginLoginSession clears old login cookies while keeping anonymous device
// cookies, so a newly scanned/imported account never mixes with the previous one.
func (c *Client) beginLoginSession() {
	c.mu.Lock()
	defer c.mu.Unlock()
	keep := map[string]bool{
		"buvid3": true, "buvid4": true, "b_nut": true, "buvid_fp": true,
		"_uuid": true, "b_lsid": true, "browser_resolution": true, "home_feed_column": true,
	}
	next := map[string]string{}
	for k, v := range c.cookies {
		if keep[strings.ToLower(k)] {
			next[k] = v
		}
	}
	c.cookies = next
	c.refreshToken = ""
}

// saveLoginAccount upserts the current cookies as a saved account and makes it active.
// refreshToken is only updated when non-empty; an existing token for the same UID is preserved.
func (c *Client) saveLoginAccount(nav *NavResp, refreshToken string) (bool, error) {
	id := ""
	name := ""
	if nav != nil {
		if nav.Data.Mid != 0 {
			id = strconv.FormatInt(nav.Data.Mid, 10)
		}
		name = strings.TrimSpace(nav.Data.Uname)
	}
	c.mu.Lock()
	if id == "" {
		id = strings.TrimSpace(c.cookies["DedeUserID"])
	}
	if id == "" {
		id = accountIDFromCookies(c.cookies)
	}
	if id == "" {
		id = "default"
	}
	idx := c.findAccountLocked(id)
	if name == "" && idx >= 0 {
		name = c.accounts[idx].Name
	}
	tok := strings.TrimSpace(refreshToken)
	if tok == "" && idx >= 0 {
		tok = c.accounts[idx].RefreshToken
	}
	acc := Account{
		ID:           id,
		Name:         name,
		Cookies:      cloneCookies(c.cookies),
		RefreshToken: tok,
		SavedAt:      time.Now().Format(time.RFC3339),
	}
	created := idx < 0
	if idx >= 0 {
		acc.Disabled = c.accounts[idx].Disabled
		c.accounts[idx] = acc
	} else {
		c.accounts = append(c.accounts, acc)
	}
	c.activeAccount = id
	c.refreshToken = tok
	c.override = false
	c.mu.Unlock()
	if err := c.saveConfig(); err != nil {
		return created, err
	}
	return created, nil
}

// SyncActiveProfile updates the active account's UID/name after nav validation.
func (c *Client) SyncActiveProfile(nav *NavResp) {
	if c == nil || nav == nil || !nav.Data.IsLogin {
		return
	}
	c.mu.Lock()
	if c.override {
		c.mu.Unlock()
		return
	}
	idx := c.activeIndexLocked()
	if idx < 0 {
		c.mu.Unlock()
		return
	}
	changed := false
	if nav.Data.Mid != 0 {
		newID := strconv.FormatInt(nav.Data.Mid, 10)
		if c.accounts[idx].ID != newID && c.findAccountLocked(newID) < 0 {
			c.accounts[idx].ID = newID
			c.activeAccount = newID
			changed = true
		}
	}
	if n := strings.TrimSpace(nav.Data.Uname); n != "" && c.accounts[idx].Name != n {
		c.accounts[idx].Name = n
		changed = true
	}
	c.mu.Unlock()
	if changed {
		_ = c.saveConfig()
	}
}

// SyncProfileFromNav is the package-level bridge used by mobile status.
func SyncProfileFromNav(cl *Client, nav *NavResp) { cl.SyncActiveProfile(nav) }

func (c *Client) hasAlternateAccount() bool {
	if c == nil {
		return false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.override {
		return false
	}
	n := 0
	for _, a := range c.accounts {
		if !a.Disabled && accountHasLogin(a.Cookies) {
			n++
		}
	}
	return n > 1
}

// RotateAccountForRetry switches to the next untried account with login cookies.
// tried contains account IDs already used for the current task.
func (c *Client) RotateAccountForRetry(tried map[string]bool) (switched bool, from, to string, ok bool) {
	if c == nil {
		return false, "", "", false
	}
	c.rotateMu.Lock()
	defer c.rotateMu.Unlock()
	c.mu.Lock()
	if c.override {
		c.mu.Unlock()
		return false, "", "", false
	}
	curIdx := c.activeIndexLocked()
	if curIdx >= 0 {
		if tried == nil {
			tried = map[string]bool{}
		}
		tried[c.accounts[curIdx].ID] = true
		from = accountDisplayLabel(c.accounts[curIdx])
	}
	eligible := make([]int, 0, len(c.accounts))
	for i, a := range c.accounts {
		if !a.Disabled && accountHasLogin(a.Cookies) {
			eligible = append(eligible, i)
		}
	}
	if len(eligible) <= 1 {
		c.mu.Unlock()
		return false, from, "", false
	}
	pos := -1
	for i, idx := range eligible {
		if idx == curIdx {
			pos = i
			break
		}
	}
	rotation := strings.ToLower(strings.TrimSpace(c.settings.Accounts.Rotation))
	if rotation == "priority" {
		for _, pick := range eligible {
			if tried != nil && tried[c.accounts[pick].ID] {
				continue
			}
			c.syncCurrentToAccountLocked()
			c.applyAccountLocked(pick)
			c.noteAccountUseLocked(c.accounts[pick].ID)
			to = accountDisplayLabel(c.accounts[pick])
			c.mu.Unlock()
			_ = c.saveConfig()
			return true, from, to, true
		}
		c.mu.Unlock()
		return false, from, "", false
	}
	if rotation == "least_used" {
		best := -1
		bestUses := int(^uint(0) >> 1)
		for _, pick := range eligible {
			if tried != nil && tried[c.accounts[pick].ID] {
				continue
			}
			uses := c.accountUses[c.accounts[pick].ID]
			if best < 0 || uses < bestUses {
				best, bestUses = pick, uses
			}
		}
		if best >= 0 {
			c.syncCurrentToAccountLocked()
			c.applyAccountLocked(best)
			c.noteAccountUseLocked(c.accounts[best].ID)
			to = accountDisplayLabel(c.accounts[best])
			c.mu.Unlock()
			_ = c.saveConfig()
			return true, from, to, true
		}
		c.mu.Unlock()
		return false, from, "", false
	}
	for n := 1; n <= len(eligible); n++ {
		var pick int
		if pos >= 0 {
			pick = eligible[(pos+n)%len(eligible)]
		} else {
			pick = eligible[(n-1)%len(eligible)]
		}
		if tried != nil && tried[c.accounts[pick].ID] {
			continue
		}
		c.syncCurrentToAccountLocked()
		c.applyAccountLocked(pick)
		c.noteAccountUseLocked(c.accounts[pick].ID)
		to = accountDisplayLabel(c.accounts[pick])
		c.mu.Unlock()
		_ = c.saveConfig()
		return true, from, to, true
	}
	c.mu.Unlock()
	return false, from, "", false
}

func (c *Client) noteAccountUseLocked(id string) {
	if c.accountUses == nil {
		c.accountUses = map[string]int{}
	}
	if id != "" {
		c.accountUses[id]++
	}
}

func is412Error(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "HTTP 412") || strings.Contains(msg, "-412") || strings.Contains(msg, "code=-412")
}

func isAuthExpiredError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "-101") || strings.Contains(msg, "HTTP 401") || strings.Contains(msg, "账号未登录")
}

// IsAccountFailoverError reports whether an error means the current account was
// risk-controlled/rate-limited or its login became invalid.
func IsAccountFailoverError(err error) bool {
	if err == nil {
		return false
	}
	var ae *APIError
	if errors.As(err, &ae) {
		switch ae.Code {
		case -101, -111, -352, -412, -509, -799:
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	for _, p := range []string{
		"http 412", "http 429", "请求被拦截", "风控", "请求过于频繁",
		"访问过于频繁", "操作过于频繁", "账号异常", "账号存在风险",
		"risk control", "too many requests",
	} {
		if strings.Contains(msg, p) {
			return true
		}
	}
	return false
}

// RunWithAccountFailover executes fn and, on risk-control/login-invalid errors,
// switches to the next saved account and retries from scratch (re-fetching play
// URLs under the new account; existing .part files allow resume).
func RunWithAccountFailover(ctx context.Context, cl *Client, fn func() error) error {
	if fn == nil {
		return nil
	}
	if cl == nil {
		return fn()
	}
	tried := map[string]bool{}
	refreshed := map[string]bool{}
	switchedAny := false
	var lastErr error
	for {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				if lastErr != nil {
					return lastErr
				}
				return err
			}
		}
		if id, _ := cl.ActiveAccountIdentity(); id != "" {
			tried[id] = true
		}
		err := fn()
		if err == nil {
			return nil
		}
		lastErr = err
		if ctx != nil && ctx.Err() != nil {
			return err
		}
		if !IsAccountFailoverError(err) {
			return err
		}
		if is412Error(err) && !cl.settings.Accounts.AutoSwitch412 {
			return err
		}
		if cl.settings.Accounts.AutoRefreshCookie && isAuthExpiredError(err) {
			id, _ := cl.ActiveAccountIdentity()
			if id != "" && !refreshed[id] && cl.GetRefreshToken() != "" {
				refreshed[id] = true
				fmt.Println("  [Cookie 续期] 登录已失效，正在尝试用 Refresh Token 自动续期…")
				if rerr := cmdRefreshCookie(ctx, cl); rerr == nil {
					fmt.Println("  [Cookie 续期] 已续期，继续当前任务")
					lastErr = nil
					continue
				} else {
					fmt.Printf("  [Cookie 续期] 失败: %v\n", rerr)
				}
			}
		}
		_, from, to, ok := cl.RotateAccountForRetry(tried)
		if !ok {
			if switchedAny || len(tried) > 1 {
				return fmt.Errorf("所有已保存账号均不可用（已尝试 %d 个账号）: %w", len(tried), lastErr)
			}
			return err
		}
		switchedAny = true
		fmt.Printf("  [账号切换] %s 触发风控/登录失效，自动切换到 %s 重试…\n", from, to)
	}
}

// SaveCurrentConfig exposes saveConfig for bridge helpers.
func (c *Client) SaveCurrentConfig() error { return c.saveConfig() }

// AccountsJSON returns a JSON snapshot for GUI/mobile bridges.
func (c *Client) AccountsJSON() (string, error) {
	infos := c.ListAccounts()
	activeID, _ := c.ActiveAccountIdentity()
	b, err := json.Marshal(map[string]any{"ok": true, "accounts": infos, "active": activeID})
	if err != nil {
		return "", err
	}
	return string(b), nil
}
