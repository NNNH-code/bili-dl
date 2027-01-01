package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/NNNH-code/bili-dl/bilidl/settings"
)

type Subscription struct {
	ID           string    `json:"id"`
	Target       string    `json:"target"`
	Title        string    `json:"title"`
	Kind         string    `json:"kind"`
	IntervalMin  int       `json:"interval_min"`
	Enabled      bool      `json:"enabled"`
	Seen         []string  `json:"seen"`
	LastChecked  time.Time `json:"last_checked"`
	LastStatus   string    `json:"last_status"`
	LastError    string    `json:"last_error,omitempty"`
	LastNewCount int       `json:"last_new_count,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

type subscriptionView struct {
	ID           string     `json:"id"`
	Target       string     `json:"target"`
	Title        string     `json:"title"`
	Kind         string     `json:"kind"`
	IntervalMin  int        `json:"interval_min"`
	Enabled      bool       `json:"enabled"`
	SeenCount    int        `json:"seen_count"`
	LastChecked  *time.Time `json:"last_checked,omitempty"`
	LastStatus   string     `json:"last_status"`
	LastError    string     `json:"last_error,omitempty"`
	LastNewCount int        `json:"last_new_count,omitempty"`
	Checking     bool       `json:"checking"`
	CreatedAt    time.Time  `json:"created_at"`
}

type subListingEntry struct {
	ID    string
	Title string
}

type subListing struct {
	Title   string
	Kind    string
	Entries []subListingEntry
}

type subscriptionFile struct {
	Version       int             `json:"version"`
	Subscriptions []*Subscription `json:"subscriptions"`
}

type subscriptionManager struct {
	mu         sync.Mutex
	subs       map[string]*Subscription
	order      []string
	checking   map[string]bool
	path       string
	cliPath    string
	cliDir     string
	jobs       *jobManager
	hub        *eventHub
	loadConfig func() (settings.Settings, error)

	stopOnce sync.Once
	stopCh   chan struct{}
	ctx      context.Context
	cancel   context.CancelFunc
	wg       sync.WaitGroup
}

func newSubscriptionManager(cliPath, cliDir, stateDir string, jobs *jobManager, hub *eventHub, loadConfig func() (settings.Settings, error)) *subscriptionManager {
	ctx, cancel := context.WithCancel(context.Background())
	m := &subscriptionManager{
		subs:       map[string]*Subscription{},
		checking:   map[string]bool{},
		path:       filepath.Join(stateDir, "subscriptions.json"),
		cliPath:    cliPath,
		cliDir:     cliDir,
		jobs:       jobs,
		hub:        hub,
		loadConfig: loadConfig,
		stopCh:     make(chan struct{}),
		ctx:        ctx,
		cancel:     cancel,
	}
	m.load()
	return m
}

func (m *subscriptionManager) load() {
	b, err := os.ReadFile(m.path)
	if err != nil {
		return
	}
	var f subscriptionFile
	if json.Unmarshal(b, &f) != nil {
		return
	}
	for _, s := range f.Subscriptions {
		if s == nil || s.ID == "" || strings.TrimSpace(s.Target) == "" {
			continue
		}
		if s.IntervalMin < 1 {
			s.IntervalMin = 30
		}
		m.subs[s.ID] = s
		m.order = append(m.order, s.ID)
	}
}

func (m *subscriptionManager) saveLocked() error {
	f := subscriptionFile{Version: 1}
	for _, id := range m.order {
		if s, ok := m.subs[id]; ok {
			f.Subscriptions = append(f.Subscriptions, s)
		}
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if err := os.MkdirAll(filepath.Dir(m.path), 0o700); err != nil {
		return err
	}
	tmp := m.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, m.path); err != nil {
		_ = os.Remove(m.path)
		if err2 := os.Rename(tmp, m.path); err2 != nil {
			_ = os.Remove(tmp)
			return err
		}
	}
	return nil
}

func (m *subscriptionManager) Start() {
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-m.stopCh:
				return
			case <-ticker.C:
				m.checkDue()
			}
		}
	}()
}

func (m *subscriptionManager) Stop() {
	m.stopOnce.Do(func() {
		m.cancel()
		close(m.stopCh)
	})
	m.wg.Wait()
}

func (m *subscriptionManager) checkDue() {
	now := time.Now()
	m.mu.Lock()
	var due []string
	for _, id := range m.order {
		s := m.subs[id]
		if s == nil || !s.Enabled || m.checking[id] {
			continue
		}
		interval := time.Duration(s.IntervalMin) * time.Minute
		if s.LastChecked.IsZero() || now.Sub(s.LastChecked) >= interval {
			m.checking[id] = true
			due = append(due, id)
		}
	}
	m.mu.Unlock()
	for _, id := range due {
		m.wg.Add(1)
		go func(id string) {
			defer m.wg.Done()
			_, _ = m.check(id, true, true)
		}(id)
	}
}

func (m *subscriptionManager) viewLocked(s *Subscription) subscriptionView {
	v := subscriptionView{
		ID: s.ID, Target: s.Target, Title: s.Title, Kind: s.Kind,
		IntervalMin: s.IntervalMin, Enabled: s.Enabled, SeenCount: len(s.Seen),
		LastStatus: s.LastStatus, LastError: s.LastError, LastNewCount: s.LastNewCount,
		Checking: m.checking[s.ID], CreatedAt: s.CreatedAt,
	}
	if !s.LastChecked.IsZero() {
		t := s.LastChecked
		v.LastChecked = &t
	}
	return v
}

func (m *subscriptionManager) Views() []subscriptionView {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]subscriptionView, 0, len(m.order))
	for _, id := range m.order {
		if s, ok := m.subs[id]; ok {
			out = append(out, m.viewLocked(s))
		}
	}
	return out
}

var reSubEntryID = regexp.MustCompile(`\[((?:BV[0-9A-Za-z]{10})|(?:av[0-9]+))\]\s*$`)

func parseSubscriptionListing(raw string) (subListing, error) {
	var out subListing
	seen := map[string]bool{}
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	for _, line := range lines {
		t := strings.TrimSpace(stripANSI(line))
		switch {
		case strings.HasPrefix(t, "标题:"):
			out.Title = strings.TrimSpace(strings.TrimPrefix(t, "标题:"))
		case strings.HasPrefix(t, "类型:"):
			out.Kind = strings.TrimSpace(strings.TrimPrefix(t, "类型:"))
		}
		if strings.HasPrefix(t, "[") {
			if m := reSubEntryID.FindStringSubmatch(t); m != nil {
				id := m[1]
				if strings.HasPrefix(strings.ToLower(id), "bv") {
					id = "BV" + id[2:]
				}
				if seen[id] {
					continue
				}
				seen[id] = true
				title := t
				if i := strings.Index(t, "]"); i > 0 {
					title = strings.TrimSpace(t[i+1:])
				}
				for {
					loc := reSubEntryID.FindStringIndex(title)
					if loc == nil || loc[1] != len(title) || loc[0] == 0 {
						break
					}
					title = strings.TrimSpace(title[:loc[0]])
				}
				if title == "" {
					title = id
				}
				out.Entries = append(out.Entries, subListingEntry{ID: id, Title: title})
			}
		}
	}
	if len(out.Entries) == 0 {
		if msg := lastMeaningfulLine(raw); msg != "" {
			return out, errors.New(msg)
		}
		return out, errors.New("未解析到视频条目")
	}
	return out, nil
}

func fetchSubscriptionListing(ctx context.Context, cliPath, cliDir, target string) (subListing, error) {
	res := runCLI(ctx, cliPath, cliDir, []string{"info", target}, 90*time.Second, nil)
	if res.ExitCode != 0 || res.Err != nil {
		msg := lastMeaningfulLine(res.Raw)
		if msg == "" && res.Err != nil {
			msg = res.Err.Error()
		}
		if msg == "" {
			msg = "获取订阅列表失败"
		}
		return subListing{}, errors.New(msg)
	}
	return parseSubscriptionListing(res.Raw)
}

func normalizeInterval(v int) (int, error) {
	if v == 0 {
		v = 30
	}
	if v < 1 || v > 10080 {
		return 0, errors.New("检查间隔需在 1–10080 分钟之间")
	}
	return v, nil
}

func cleanSubscriptionTarget(target string) (string, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return "", errors.New("请输入 UP 主空间、收藏夹或合集链接")
	}
	if len(target) > 2048 {
		return "", errors.New("链接过长")
	}
	if strings.HasPrefix(target, "-") || strings.ContainsAny(target, "\r\n\x00") {
		return "", errors.New("链接格式无效")
	}
	return target, nil
}

func (m *subscriptionManager) Add(ctx context.Context, target string, intervalMin int) (subscriptionView, error) {
	target, err := cleanSubscriptionTarget(target)
	if err != nil {
		return subscriptionView{}, err
	}
	intervalMin, err = normalizeInterval(intervalMin)
	if err != nil {
		return subscriptionView{}, err
	}
	m.mu.Lock()
	for _, s := range m.subs {
		if strings.EqualFold(strings.TrimSpace(s.Target), target) {
			m.mu.Unlock()
			return subscriptionView{}, errors.New("该订阅已存在")
		}
	}
	m.mu.Unlock()

	listing, err := fetchSubscriptionListing(ctx, m.cliPath, m.cliDir, target)
	if err != nil {
		return subscriptionView{}, fmt.Errorf("解析订阅失败：%w", err)
	}
	seen := make([]string, 0, len(listing.Entries))
	for _, e := range listing.Entries {
		seen = append(seen, e.ID)
	}
	title := listing.Title
	if title == "" {
		title = target
	}
	now := time.Now()
	sub := &Subscription{
		ID:          randomHex(4),
		Target:      target,
		Title:       title,
		Kind:        listing.Kind,
		IntervalMin: intervalMin,
		Enabled:     true,
		Seen:        seen,
		LastChecked: now,
		LastStatus:  fmt.Sprintf("已记录 %d 个现有视频，之后出现新视频会自动下载", len(seen)),
		CreatedAt:   now,
	}
	m.mu.Lock()
	m.subs[sub.ID] = sub
	m.order = append(m.order, sub.ID)
	err = m.saveLocked()
	view := m.viewLocked(sub)
	m.mu.Unlock()
	if err != nil {
		return subscriptionView{}, fmt.Errorf("保存订阅失败：%w", err)
	}
	return view, nil
}

func (m *subscriptionManager) Delete(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.subs[id]; !ok {
		return false
	}
	delete(m.subs, id)
	delete(m.checking, id)
	order := make([]string, 0, len(m.order))
	for _, x := range m.order {
		if x != id {
			order = append(order, x)
		}
	}
	m.order = order
	_ = m.saveLocked()
	return true
}

func (m *subscriptionManager) Update(id string, enabled *bool, intervalMin *int) (subscriptionView, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sub := m.subs[id]
	if sub == nil {
		return subscriptionView{}, errors.New("订阅不存在")
	}
	if enabled != nil {
		sub.Enabled = *enabled
	}
	if intervalMin != nil {
		v, err := normalizeInterval(*intervalMin)
		if err != nil {
			return subscriptionView{}, err
		}
		sub.IntervalMin = v
	}
	if err := m.saveLocked(); err != nil {
		return subscriptionView{}, err
	}
	return m.viewLocked(sub), nil
}

func subscriptionDownloadRequest(st settings.Settings, target, title string) DownloadRequest {
	d := st.Download
	e := st.Extras
	n := st.Naming
	l := st.Live
	subLang := ""
	if e.Subtitle || e.EmbedSubtitle {
		subLang = e.SubLang
	}
	audioFormat := ""
	if d.AudioOnly {
		audioFormat = d.AudioFormat
	}
	output := strings.TrimSpace(n.DefaultDir)
	return DownloadRequest{
		Target:        target,
		Title:         title,
		Quality:       d.Quality,
		Codec:         d.Codec,
		Audio:         d.Audio,
		AudioOnly:     d.AudioOnly,
		Output:        output,
		Subtitle:      e.Subtitle,
		SubLang:       subLang,
		EmbedSubtitle: e.EmbedSubtitle,
		Cover:         e.Cover,
		Danmaku:       e.Danmaku,
		DanmakuFormat: e.DanmakuFormat,
		SaveInfo:      e.SaveInfo,
		Jobs:          d.Jobs,
		Retries:       d.Retries,
		Overwrite:     n.Conflict == "overwrite",
		Container:     d.Container,
		AudioFormat:   audioFormat,
		LiveFormat:    l.Format,
		WaitLive:      l.WaitLive,
	}
}

func (m *subscriptionManager) enqueueEntry(entry subListingEntry) (string, error) {
	st, err := m.loadConfig()
	if err != nil {
		return "", err
	}
	target := "https://www.bilibili.com/video/" + entry.ID
	if strings.HasPrefix(entry.ID, "av") {
		target = "https://www.bilibili.com/video/" + entry.ID
	}
	title := strings.TrimSpace(entry.Title)
	if title == "" {
		title = entry.ID
	}
	req := subscriptionDownloadRequest(st, target, title)
	args, out, err := buildDownloadArgs(req, m.cliDir)
	if err != nil {
		return "", err
	}
	job, err := m.jobs.Start(m.cliPath, m.cliDir, "订阅更新 · "+title, out, args, args)
	if err != nil {
		return "", err
	}
	return job.id, nil
}

func (m *subscriptionManager) publish(id string, found, enqueued int, errMsg string) {
	if m.hub == nil {
		return
	}
	m.hub.publish(map[string]any{
		"type": "subscription", "id": id, "found": found, "enqueued": enqueued, "error": errMsg,
	})
}

// check fetches the subscribed list and enqueues downloads for unseen entries.
// manual is true for user-triggered "check now"; preMarked is true when the
// background ticker already set m.checking[id].
func (m *subscriptionManager) check(id string, manual, preMarked bool) (subscriptionView, error) {
	m.mu.Lock()
	sub := m.subs[id]
	if sub == nil {
		m.mu.Unlock()
		return subscriptionView{}, errors.New("订阅不存在")
	}
	if m.checking[id] && !preMarked {
		m.mu.Unlock()
		return subscriptionView{}, errors.New("该订阅正在检查中，请稍候")
	}
	target := sub.Target
	m.checking[id] = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.checking, id)
		m.mu.Unlock()
	}()

	listing, err := fetchSubscriptionListing(m.ctx, m.cliPath, m.cliDir, target)
	if err != nil {
		m.mu.Lock()
		sub = m.subs[id]
		var view subscriptionView
		if sub != nil {
			sub.LastChecked = time.Now()
			sub.LastError = err.Error()
			sub.LastStatus = "检查失败：" + err.Error()
			sub.LastNewCount = 0
			_ = m.saveLocked()
			view = m.viewLocked(sub)
		}
		m.mu.Unlock()
		m.publish(id, 0, 0, err.Error())
		return view, err
	}

	m.mu.Lock()
	sub = m.subs[id]
	if sub == nil {
		m.mu.Unlock()
		return subscriptionView{}, errors.New("订阅已被删除")
	}
	seen := make(map[string]bool, len(sub.Seen))
	for _, x := range sub.Seen {
		seen[x] = true
	}
	var fresh []subListingEntry
	for _, e := range listing.Entries {
		if !seen[e.ID] {
			fresh = append(fresh, e)
		}
	}
	m.mu.Unlock()

	const maxEnqueuePerCheck = 30
	enqueuedIDs := make([]string, 0, len(fresh))
	var enqueueErrs []string
	for i, e := range fresh {
		if i >= maxEnqueuePerCheck {
			break
		}
		if _, err := m.enqueueEntry(e); err != nil {
			enqueueErrs = append(enqueueErrs, e.ID+": "+err.Error())
			continue
		}
		enqueuedIDs = append(enqueuedIDs, e.ID)
	}

	m.mu.Lock()
	sub = m.subs[id]
	if sub == nil {
		m.mu.Unlock()
		return subscriptionView{}, errors.New("订阅已被删除")
	}
	// Update seen from the latest stored list plus successfully enqueued IDs.
	seen = make(map[string]bool, len(sub.Seen))
	for _, x := range sub.Seen {
		seen[x] = true
	}
	for _, x := range enqueuedIDs {
		if !seen[x] {
			seen[x] = true
			sub.Seen = append(sub.Seen, x)
		}
	}
	if len(sub.Seen) > 5000 {
		sub.Seen = sub.Seen[len(sub.Seen)-5000:]
	}
	sub.LastChecked = time.Now()
	sub.LastNewCount = len(enqueuedIDs)
	if len(fresh) > 0 {
		sub.Title = firstNonEmpty(listing.Title, sub.Title)
	}
	if len(enqueueErrs) > 0 {
		sub.LastError = strings.Join(enqueueErrs, "；")
		if len(enqueuedIDs) > 0 {
			sub.LastStatus = fmt.Sprintf("发现 %d 个新视频，已加入 %d 个；%d 个加入队列失败", len(fresh), len(enqueuedIDs), len(enqueueErrs))
		} else {
			sub.LastStatus = fmt.Sprintf("发现 %d 个新视频，但加入下载队列失败", len(fresh))
		}
	} else if len(enqueuedIDs) > 0 {
		sub.LastError = ""
		sub.LastStatus = fmt.Sprintf("发现 %d 个新视频，已加入下载队列", len(enqueuedIDs))
	} else {
		sub.LastError = ""
		sub.LastStatus = "已检查，无更新"
	}
	_ = m.saveLocked()
	view := m.viewLocked(sub)
	errMsg := ""
	if len(enqueueErrs) > 0 {
		errMsg = sub.LastError
	}
	m.mu.Unlock()
	m.publish(id, len(fresh), len(enqueuedIDs), errMsg)
	return view, nil
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

// ---------- HTTP handlers ----------

func (s *Server) handleSubscriptions(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "subscriptions": s.subs.Views()})
	case http.MethodPost:
		var body struct {
			Target      string `json:"target"`
			IntervalMin int    `json:"interval_min"`
		}
		if err := decodeBody(w, r, &body); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		view, err := s.subs.Add(r.Context(), body.Target, body.IntervalMin)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "subscription": view, "subscriptions": s.subs.Views()})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
	}
}

func (s *Server) handleSubscriptionDelete(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID string `json:"id"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.subs.Delete(strings.TrimSpace(body.ID)) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "订阅不存在"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "subscriptions": s.subs.Views()})
}

func (s *Server) handleSubscriptionCheck(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID string `json:"id"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	target, err := s.subs.check(strings.TrimSpace(body.ID), true, false)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error(), "subscriptions": s.subs.Views()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "subscription": target, "subscriptions": s.subs.Views()})
}

func (s *Server) handleSubscriptionUpdate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID          string `json:"id"`
		Enabled     *bool  `json:"enabled"`
		IntervalMin *int   `json:"interval_min"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	view, err := s.subs.Update(strings.TrimSpace(body.ID), body.Enabled, body.IntervalMin)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "subscription": view, "subscriptions": s.subs.Views()})
}
