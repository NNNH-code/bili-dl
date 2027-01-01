package main

import (
	"context"
	"encoding/base64"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

type QRSnapshot struct {
	ID        string    `json:"id"`
	Status    string    `json:"status"` // starting|waiting|scanned|expired|success|error|canceled
	Message   string    `json:"message"`
	URL       string    `json:"url,omitempty"`
	QRImage   string    `json:"qr_image,omitempty"` // data:image/png;base64,...
	Done      bool      `json:"done"`
	OK        bool      `json:"ok"`
	StartedAt time.Time `json:"started_at"`
	Lines     []string  `json:"lines,omitempty"`
}

type qrSession struct {
	mu        sync.Mutex
	id        string
	status    string
	message   string
	url       string
	qrImage   string
	done      bool
	ok        bool
	startedAt time.Time
	lines     []string
	cancel    context.CancelFunc
	doneCh    chan struct{}
}

func (q *qrSession) snapshot() QRSnapshot {
	q.mu.Lock()
	defer q.mu.Unlock()
	lines := make([]string, len(q.lines))
	copy(lines, q.lines)
	return QRSnapshot{
		ID: q.id, Status: q.status, Message: q.message, URL: q.url, QRImage: q.qrImage,
		Done: q.done, OK: q.ok, StartedAt: q.startedAt, Lines: lines,
	}
}

var reURL = regexp.MustCompile(`https?://[^\s"'<>]+`)

func (q *qrSession) setStatus(status, message string) {
	q.mu.Lock()
	q.status = status
	if message != "" {
		q.message = message
	}
	q.mu.Unlock()
}

func (q *qrSession) markSuccess(message string) {
	q.mu.Lock()
	q.status = "success"
	q.message = message
	q.ok = true
	q.done = true
	q.mu.Unlock()
}

func (q *qrSession) finish(code int, err error, raw string) {
	defer close(q.doneCh)
	q.mu.Lock()
	alreadyDone := q.done
	canceled := q.status == "canceled"
	q.mu.Unlock()
	if alreadyDone {
		return
	}
	if canceled {
		q.mu.Lock()
		q.status = "canceled"
		q.message = "已取消扫码登录"
		q.done = true
		q.ok = false
		q.mu.Unlock()
		return
	}
	if code == 0 {
		msg := "扫码登录成功"
		if m := extractSuccessLine(raw); m != "" {
			msg = m
		}
		q.markSuccess(msg)
		return
	}
	msg := lastMeaningfulLine(raw)
	if msg == "" {
		if err != nil {
			msg = "登录失败: " + err.Error()
		} else {
			msg = "登录失败"
		}
	}
	q.mu.Lock()
	q.status = "error"
	q.message = msg
	q.done = true
	q.ok = false
	q.mu.Unlock()
}

func extractSuccessLine(raw string) string {
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(stripANSI(line))
		if strings.Contains(t, "扫码登录成功") {
			return t
		}
	}
	return ""
}

func (q *qrSession) handleLine(rawLine string) {
	// Ignore the ANSI QR art lines.
	if strings.Contains(rawLine, "\x1b[") {
		return
	}
	line := strings.TrimSpace(rawLine)
	if line == "" {
		return
	}
	q.mu.Lock()
	if len(q.lines) < 60 {
		q.lines = append(q.lines, line)
	}
	q.mu.Unlock()

	if strings.Contains(line, "二维码") || strings.Contains(line, "链接") || strings.Contains(line, "http") {
		if m := reURL.FindString(line); m != "" {
			u := strings.TrimRight(m, ".,;，。；）)")
			q.mu.Lock()
			changed := q.url != u || q.qrImage == ""
			if changed {
				q.url = u
				if png, err := qrcode.Encode(u, qrcode.Medium, 280); err == nil {
					q.qrImage = "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
				}
				if q.status == "" || q.status == "starting" || q.status == "expired" {
					q.status = "waiting"
					q.message = "请使用哔哩哔哩手机 App 扫码登录"
				}
			}
			q.mu.Unlock()
			return
		}
	}
	switch {
	case strings.Contains(line, "扫码登录成功"):
		q.markSuccess(line)
	case strings.Contains(line, "已扫码"):
		q.setStatus("scanned", "已扫码，请在手机上点击确认登录")
	case strings.Contains(line, "等待扫码"):
		q.setStatus("waiting", "请使用哔哩哔哩手机 App 扫码登录")
	case strings.Contains(line, "二维码已过期"):
		q.setStatus("expired", "二维码已过期，正在重新生成…")
	case strings.Contains(line, "超时") || strings.HasPrefix(line, "错误:") || strings.Contains(line, "失败"):
		q.mu.Lock()
		if !q.done {
			q.status = "error"
			q.message = strings.TrimSpace(strings.TrimPrefix(line, "错误:"))
			q.done = true
			q.ok = false
		}
		q.mu.Unlock()
	}
}

type qrManager struct {
	mu      sync.Mutex
	current *qrSession
	cliPath string
	cliDir  string
}

func newQRManager(cliPath, cliDir string) *qrManager {
	return &qrManager{cliPath: cliPath, cliDir: cliDir}
}

func (m *qrManager) Start() (*qrSession, error) {
	m.mu.Lock()
	if m.current != nil {
		old := m.current
		old.mu.Lock()
		running := !old.done
		old.mu.Unlock()
		if running {
			m.mu.Unlock()
			return nil, errors.New("扫码登录正在进行中，请先完成或取消")
		}
	}
	q := &qrSession{
		id:        randomHex(6),
		status:    "starting",
		message:   "正在生成二维码…",
		startedAt: time.Now(),
		doneCh:    make(chan struct{}),
	}
	ctx, cancel := context.WithCancel(context.Background())
	q.cancel = cancel
	m.current = q
	m.mu.Unlock()

	go func() {
		res := runCLI(ctx, m.cliPath, m.cliDir, []string{"login", "--qr", "--timeout", "180s"}, 210*time.Second, q.handleLine)
		cancel()
		q.finish(res.ExitCode, res.Err, res.Raw)
	}()
	return q, nil
}

func (m *qrManager) Get(id string) (*qrSession, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current == nil || m.current.id != id {
		return nil, false
	}
	return m.current, true
}

func (m *qrManager) Cancel(id string) bool {
	q, ok := m.Get(id)
	if !ok {
		return false
	}
	q.mu.Lock()
	done := q.done
	cancel := q.cancel
	if !done {
		q.status = "canceled"
		q.message = "已取消扫码登录"
	}
	q.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return true
}

func (m *qrManager) Shutdown() {
	m.mu.Lock()
	q := m.current
	m.mu.Unlock()
	if q == nil {
		return
	}
	q.mu.Lock()
	cancel := q.cancel
	done := q.done
	doneCh := q.doneCh
	q.mu.Unlock()
	if !done && cancel != nil {
		cancel()
		select {
		case <-doneCh:
		case <-time.After(1500 * time.Millisecond):
		}
	}
}
