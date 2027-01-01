package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ---------- SSE event hub ----------

type eventHub struct {
	mu   sync.Mutex
	subs map[chan []byte]struct{}
}

func newEventHub() *eventHub {
	return &eventHub{subs: map[chan []byte]struct{}{}}
}

func (h *eventHub) subscribe() (chan []byte, func()) {
	ch := make(chan []byte, 1024)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		if _, ok := h.subs[ch]; ok {
			delete(h.subs, ch)
			close(ch)
		}
		h.mu.Unlock()
	}
}

func (h *eventHub) publish(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- b:
		default:
			// Slow client; drop this event rather than blocking downloads.
		}
	}
}

// ---------- progress events from bilidl --progress-json ----------

const progressMarker = "@@BILIDL_PROGRESS@@"

type Progress struct {
	Stage      string `json:"stage"`
	Label      string `json:"label,omitempty"`
	Item       int    `json:"item,omitempty"`
	Total      int    `json:"total,omitempty"`
	Completed  int    `json:"completed,omitempty"`
	Percent    int    `json:"percent"`
	Bytes      int64  `json:"bytes,omitempty"`
	TotalBytes int64  `json:"total_bytes,omitempty"`
	SpeedBPS   int64  `json:"speed_bps,omitempty"`
	ElapsedMS  int64  `json:"elapsed_ms,omitempty"`
	TotalMS    int64  `json:"total_ms,omitempty"`
}

func parseProgressLine(line string) (*Progress, bool) {
	s := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
	if !strings.HasPrefix(s, progressMarker) {
		return nil, false
	}
	raw := strings.TrimSpace(strings.TrimPrefix(s, progressMarker))
	var p Progress
	if err := json.Unmarshal([]byte(raw), &p); err != nil || p.Stage == "" {
		return nil, false
	}
	return &p, true
}

// ---------- download jobs ----------

type JobSummary struct {
	ID         string     `json:"id"`
	Title      string     `json:"title,omitempty"`
	Output     string     `json:"output,omitempty"`
	Command    string     `json:"command"`
	Status     string     `json:"status"`
	Running    bool       `json:"running"`
	ExitCode   int        `json:"exit_code"`
	StopReq    bool       `json:"stop_requested,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Progress   *Progress  `json:"progress,omitempty"`
}

type JobDetail struct {
	JobSummary
	Lines []string `json:"lines"`
}

type Job struct {
	mu         sync.Mutex
	id         string
	title      string
	output     string
	command    string
	args       []string // actual args including --stop-file / --progress-json
	origArgs   []string // user-facing args for queue restore
	cliPath    string
	cliDir     string
	lines      []string
	maxLines   int
	status     string // queued / running / done / stopped / failed
	running    bool
	exitCode   int
	stopReq    bool
	createdAt  time.Time
	startedAt  time.Time
	finishedAt *time.Time
	hasStarted bool
	stopFile   string
	live       bool
	workDir    string
	cancel     context.CancelFunc
	cmd        *exec.Cmd
	doneCh     chan struct{}
	hub        *eventHub
	manager    *jobManager
	progress   *Progress
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return time.Now().Format("150405.000000")
	}
	return hex.EncodeToString(b)
}

func (j *Job) addLine(line string) {
	line = stripANSI(line)
	if p, ok := parseProgressLine(line); ok {
		j.mu.Lock()
		j.progress = p
		j.mu.Unlock()
		if j.hub != nil {
			j.hub.publish(map[string]any{"type": "progress", "job": j.id, "progress": p})
		}
		return
	}
	j.mu.Lock()
	j.lines = append(j.lines, line)
	if j.maxLines > 0 && len(j.lines) > j.maxLines {
		j.lines = j.lines[len(j.lines)-j.maxLines:]
	}
	j.mu.Unlock()
	if j.hub != nil {
		j.hub.publish(map[string]any{"type": "log", "job": j.id, "line": line})
	}
}

func (j *Job) summaryLocked() JobSummary {
	status := j.status
	if status == "" {
		if j.running {
			status = "running"
		} else if j.finishedAt == nil {
			status = "queued"
		} else if j.exitCode == 0 {
			status = "done"
		} else if j.exitCode == 130 {
			status = "stopped"
		} else {
			status = "failed"
		}
	}
	var started *time.Time
	if j.hasStarted {
		t := j.startedAt
		started = &t
	}
	var prog *Progress
	if j.progress != nil {
		cp := *j.progress
		prog = &cp
	}
	return JobSummary{
		ID: j.id, Title: j.title, Output: j.output, Command: j.command,
		Status: status, Running: j.running, ExitCode: j.exitCode,
		StopReq: j.stopReq, CreatedAt: j.createdAt, StartedAt: started,
		FinishedAt: j.finishedAt, Progress: prog,
	}
}

func (j *Job) Summary() JobSummary {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.summaryLocked()
}

func (j *Job) Detail() JobDetail {
	j.mu.Lock()
	defer j.mu.Unlock()
	lines := make([]string, len(j.lines))
	copy(lines, j.lines)
	return JobDetail{JobSummary: j.summaryLocked(), Lines: lines}
}

func (j *Job) publishState() {
	if j.hub == nil {
		return
	}
	j.hub.publish(map[string]any{"type": "job", "job": j.Summary()})
}

func (j *Job) run() {
	defer close(j.doneCh)
	ctx, cancel := context.WithCancel(context.Background())
	j.mu.Lock()
	j.cancel = cancel
	j.mu.Unlock()
	defer cancel()

	cmd := exec.CommandContext(ctx, j.cliPath, appendNoUpdateCheck(j.args)...)
	cmd.Dir = j.cliDir
	cmd.Env = append(os.Environ(), "NO_COLOR=1", "BILIDL_NO_UPDATE_CHECK=1")
	cmd.SysProcAttr = newSysProcAttr()
	configureHideWindow(cmd)

	outW := &lineWriter{fn: j.addLine}
	errW := &lineWriter{fn: j.addLine}
	cmd.Stdout = outW
	cmd.Stderr = errW

	// Start under j.mu so Shutdown/Stop either see cmd before it starts or
	// wait until cmd.Process is fully initialized. Starting outside the lock
	// races with cmd.Process reads in Shutdown (-race).
	j.mu.Lock()
	j.cmd = cmd
	startErr := cmd.Start()
	j.mu.Unlock()
	if startErr != nil {
		j.addLine("启动失败: " + startErr.Error())
		j.finish(-1)
		return
	}
	waitErr := cmd.Wait()
	outW.Flush()
	errW.Flush()

	code := 0
	if waitErr != nil {
		var ee *exec.ExitError
		if errors.As(waitErr, &ee) {
			code = ee.ExitCode()
		} else if ctx.Err() != nil {
			code = 130
		} else {
			code = -1
			j.addLine("运行失败: " + waitErr.Error())
		}
	}
	j.finish(code)
}

func (j *Job) finish(code int) {
	now := time.Now()
	j.mu.Lock()
	j.running = false
	j.exitCode = code
	j.finishedAt = &now
	switch code {
	case 0:
		j.status = "done"
	case 130:
		j.status = "stopped"
	default:
		j.status = "failed"
	}
	workDir := j.workDir
	j.workDir = ""
	j.mu.Unlock()
	if workDir != "" {
		_ = os.RemoveAll(workDir)
	}
	j.mu.Lock()
	logLines := append([]string{}, j.lines...)
	jobID := j.id
	j.mu.Unlock()
	if j.manager != nil {
		j.manager.saveJobLog(jobID, logLines)
		j.manager.persistQueue()
	}
	j.publishState()
	if j.manager != nil {
		j.manager.startNext()
	}
}

func (j *Job) Stop() bool {
	j.mu.Lock()
	if j.status == "queued" {
		j.status = "stopped"
		j.exitCode = 130
		j.stopReq = true
		now := time.Now()
		j.finishedAt = &now
		workDir := j.workDir
		j.workDir = ""
		j.mu.Unlock()
		if workDir != "" {
			_ = os.RemoveAll(workDir)
		}
		if j.manager != nil {
			j.manager.persistQueue()
		}
		j.publishState()
		return true
	}
	if !j.running {
		j.mu.Unlock()
		return false
	}
	if j.stopReq {
		// Second click while stopping: force-kill the process tree immediately.
		cancel := j.cancel
		cmd := j.cmd
		j.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		if cmd != nil && cmd.Process != nil {
			killProcessTree(cmd.Process.Pid)
		}
		return true
	}
	j.stopReq = true
	stopFile := j.stopFile
	doneCh := j.doneCh
	j.mu.Unlock()

	_ = os.WriteFile(stopFile, []byte("stop"), 0o600)
	j.publishState()
	// Give bilidl time to cancel ffmpeg and finalize live recordings. Once the CLI
	// enters the finalizing/remux stage, keep waiting (up to 30 min) instead of
	// killing it mid-remux just because a large recording takes longer.
	go func() {
		ticker := time.NewTicker(400 * time.Millisecond)
		defer ticker.Stop()
		start := time.Now()
		var finalizingSince time.Time
		for {
			select {
			case <-doneCh:
				return
			case <-ticker.C:
			}
			j.mu.Lock()
			if !j.running {
				j.mu.Unlock()
				return
			}
			finalizing := j.isFinalizingLocked()
			elapsed := time.Since(start)
			if finalizing {
				if finalizingSince.IsZero() {
					finalizingSince = time.Now()
				}
				if time.Since(finalizingSince) < 30*time.Minute {
					j.mu.Unlock()
					continue
				}
			} else if elapsed < 6*time.Second {
				j.mu.Unlock()
				continue
			}
			cancel := j.cancel
			cmd := j.cmd
			j.mu.Unlock()
			if cancel != nil {
				cancel()
			}
			if cmd != nil && cmd.Process != nil {
				killProcessTree(cmd.Process.Pid)
			}
			return
		}
	}()
	return true
}

// isFinalizingLocked reports whether the CLI log/progress shows ffmpeg is
// stopping the recording or remuxing the output. Caller must hold j.mu.
func (j *Job) isFinalizingLocked() bool {
	if j.progress != nil && (j.progress.Stage == "merge" || j.progress.Stage == "finalize") {
		return true
	}
	start := 0
	if len(j.lines) > 40 {
		start = len(j.lines) - 40
	}
	for _, ln := range j.lines[start:] {
		if strings.Contains(ln, "正在封装") || strings.Contains(ln, "正在结束录制") || strings.Contains(ln, "正在转封装") {
			return true
		}
	}
	return false
}

type jobManager struct {
	mu       sync.Mutex
	jobs     map[string]*Job
	order    []string // oldest -> newest
	queue    []string // queued job IDs in FIFO order
	activeID string   // currently running job ID
	hub      *eventHub
	closed   bool
	storeDir string // cliDir: queue.json and logs/ live here
}

func newJobManager(hub *eventHub) *jobManager {
	return &jobManager{jobs: map[string]*Job{}, hub: hub}
}

func (m *jobManager) Start(cliPath, cliDir, title, output string, displayArgs, args []string) (*Job, error) {
	workDir, err := os.MkdirTemp("", "bilidl-gui-job-")
	if err != nil {
		return nil, err
	}
	stopFile := filepath.Join(workDir, "stop")
	runArgs := append([]string{}, args...)
	runArgs = append(runArgs, "--stop-file", stopFile, "--progress-json")
	if strings.TrimSpace(title) == "" {
		title = "下载任务"
	}
	now := time.Now()
	j := &Job{
		id:        randomHex(6),
		title:     title,
		output:    output,
		command:   formatCommand("bilidl", displayArgs),
		args:      runArgs,
		origArgs:  append([]string{}, displayArgs...),
		cliPath:   cliPath,
		cliDir:    cliDir,
		maxLines:  2000,
		status:    "queued",
		createdAt: now,
		stopFile:  stopFile,
		live:      argsLookLikeLive(displayArgs),
		workDir:   workDir,
		doneCh:    make(chan struct{}),
		hub:       m.hub,
		manager:   m,
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		_ = os.RemoveAll(workDir)
		return nil, errors.New("程序正在退出，无法开始新任务")
	}
	m.jobs[j.id] = j
	m.order = append(m.order, j.id)
	m.queue = append(m.queue, j.id)
	m.pruneLocked()
	m.mu.Unlock()

	j.publishState()
	m.persistQueue()
	m.startNext()
	return j, nil
}

// startNext launches the next queued job when no job is currently running.
func (m *jobManager) startNext() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	if m.activeID != "" {
		if active, ok := m.jobs[m.activeID]; ok {
			active.mu.Lock()
			running := active.running
			active.mu.Unlock()
			if running {
				m.mu.Unlock()
				return
			}
		}
		m.activeID = ""
	}
	var next *Job
	for len(m.queue) > 0 {
		id := m.queue[0]
		m.queue = m.queue[1:]
		j, ok := m.jobs[id]
		if !ok {
			continue
		}
		j.mu.Lock()
		if j.status != "queued" {
			j.mu.Unlock()
			continue
		}
		now := time.Now()
		j.status = "running"
		j.running = true
		j.hasStarted = true
		j.startedAt = now
		j.mu.Unlock()
		m.activeID = id
		next = j
		break
	}
	m.mu.Unlock()
	if next != nil {
		next.publishState()
		go next.run()
	}
}

func (m *jobManager) Get(id string) (*Job, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, ok := m.jobs[id]
	return j, ok
}

// Jobs returns all known jobs, newest first.
func (m *jobManager) Jobs() []JobSummary {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]JobSummary, 0, len(m.order))
	for i := len(m.order) - 1; i >= 0; i-- {
		if j, ok := m.jobs[m.order[i]]; ok {
			out = append(out, j.Summary())
		}
	}
	return out
}

// Active returns the running job, or the newest job when none is running.
func (m *jobManager) Active() *Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.activeID != "" {
		if j, ok := m.jobs[m.activeID]; ok {
			j.mu.Lock()
			running := j.running
			j.mu.Unlock()
			if running {
				return j
			}
		}
	}
	for i := len(m.order) - 1; i >= 0; i-- {
		if j, ok := m.jobs[m.order[i]]; ok {
			return j
		}
	}
	return nil
}

func (m *jobManager) Remove(id string) (bool, error) {
	m.mu.Lock()
	j, ok := m.jobs[id]
	m.mu.Unlock()
	if !ok {
		return false, errors.New("任务不存在")
	}
	j.mu.Lock()
	busy := j.running || j.status == "queued" || j.status == "running"
	j.mu.Unlock()
	if busy {
		return false, errors.New("任务尚未结束，请先停止后再移除")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.jobs[id]; !ok {
		return false, errors.New("任务不存在")
	}
	delete(m.jobs, id)
	order := make([]string, 0, len(m.order))
	for _, jid := range m.order {
		if jid != id {
			order = append(order, jid)
		}
	}
	m.order = order
	if m.activeID == id {
		m.activeID = ""
	}
	m.persistQueueLocked()
	return true, nil
}

func (m *jobManager) ClearFinished() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	removed := 0
	order := make([]string, 0, len(m.order))
	for _, id := range m.order {
		j, ok := m.jobs[id]
		if !ok {
			continue
		}
		j.mu.Lock()
		busy := j.running || j.status == "queued" || j.status == "running"
		j.mu.Unlock()
		if busy {
			order = append(order, id)
			continue
		}
		delete(m.jobs, id)
		if m.activeID == id {
			m.activeID = ""
		}
		removed++
	}
	m.order = order
	m.persistQueueLocked()
	return removed
}

func (m *jobManager) pruneLocked() {
	const maxJobs = 60
	if len(m.order) <= maxJobs {
		return
	}
	needDrop := len(m.order) - maxJobs
	kept := make([]string, 0, len(m.order))
	for _, id := range m.order {
		if needDrop > 0 {
			if j, ok := m.jobs[id]; ok {
				j.mu.Lock()
				busy := j.running || j.status == "queued" || j.status == "running"
				j.mu.Unlock()
				if !busy {
					delete(m.jobs, id)
					needDrop--
					continue
				}
			}
		}
		kept = append(kept, id)
	}
	m.order = kept
}

func (m *jobManager) Shutdown(wait time.Duration) {
	m.mu.Lock()
	m.closed = true
	var queued []*Job
	for _, j := range m.jobs {
		j.mu.Lock()
		st := j.status
		j.mu.Unlock()
		if st == "queued" {
			queued = append(queued, j)
		}
	}
	var active *Job
	if m.activeID != "" {
		active = m.jobs[m.activeID]
	}
	m.mu.Unlock()

	for _, j := range queued {
		j.Stop()
	}
	if active == nil {
		return
	}
	active.mu.Lock()
	running := active.running
	live := active.live || argsLookLikeLive(active.origArgs)
	doneCh := active.doneCh
	cmd := active.cmd
	cancel := active.cancel
	active.mu.Unlock()
	if !running {
		return
	}
	if live {
		// A live recording cannot be resumed and remuxing a long recording can
		// take minutes. On GUI exit, terminate the CLI/ffmpeg tree immediately
		// so neither keeps capturing in the background; the raw .ts stays in
		// the task's temp folder instead of leaving a half-written MP4.
		if cancel != nil {
			cancel()
		}
		if cmd != nil && cmd.Process != nil {
			killProcessTree(cmd.Process.Pid)
		}
		select {
		case <-doneCh:
		case <-time.After(time.Second):
		}
		return
	}
	active.Stop()
	select {
	case <-doneCh:
	case <-time.After(wait):
		active.mu.Lock()
		cmd := active.cmd
		cancel := active.cancel
		active.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		if cmd != nil && cmd.Process != nil {
			killProcessTree(cmd.Process.Pid)
		}
	}
}

type persistedJob struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Output    string    `json:"output"`
	Args      []string  `json:"args"`
	Live      bool      `json:"live,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// argsLookLikeLive reports whether the GUI-issued download arguments target
// a live room. Live recordings must never be auto-resumed after a restart.
func argsLookLikeLive(args []string) bool {
	start := -1
	for i, a := range args {
		if a == "download" {
			start = i + 1
			break
		}
	}
	if start < 0 {
		return false
	}
	for _, a := range args[start:] {
		if strings.HasPrefix(a, "-") {
			// Targets come before flags in GUI-built args; stop before flag
			// values such as "-j 2" are mistaken for numeric room IDs.
			if a == "--wait-live" || a == "--duration" || strings.HasPrefix(a, "--duration=") || a == "--live-format" {
				return true
			}
			break
		}
		t := strings.ToLower(strings.TrimSpace(a))
		if strings.HasPrefix(t, "live:") || strings.Contains(t, "live.bilibili.com") {
			return true
		}
		if t != "" && strings.Trim(t, "0123456789") == "" {
			return true
		}
	}
	return false
}

func (m *jobManager) queueFile() string {
	if strings.TrimSpace(m.storeDir) == "" {
		return ""
	}
	return filepath.Join(m.storeDir, "queue.json")
}

func (m *jobManager) logsDir() string {
	if strings.TrimSpace(m.storeDir) == "" {
		return ""
	}
	return filepath.Join(m.storeDir, "logs")
}

func (m *jobManager) saveJobLog(id string, lines []string) {
	dir := m.logsDir()
	if dir == "" {
		return
	}
	_ = os.MkdirAll(dir, 0o700)
	path := filepath.Join(dir, id+".log")
	_ = os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600)
}

func (m *jobManager) collectBusyLocked(includeActive bool) []persistedJob {
	out := []persistedJob{}
	for _, id := range m.order {
		j, ok := m.jobs[id]
		if !ok {
			continue
		}
		j.mu.Lock()
		busy := j.status == "queued" || (includeActive && (j.status == "running" || j.running))
		live := j.live
		rec := persistedJob{ID: j.id, Title: j.title, Output: j.output, Args: append([]string{}, j.origArgs...), Live: live, CreatedAt: j.createdAt}
		j.mu.Unlock()
		// Live recordings are continuous streams and cannot be "resumed":
		// restarting them creates a new ffmpeg/temp file and duplicates capture.
		if busy && len(rec.Args) > 0 && !live && !argsLookLikeLive(rec.Args) {
			out = append(out, rec)
		}
	}
	return out
}

func (m *jobManager) writeQueueRecs(recs []persistedJob) {
	p := m.queueFile()
	if p == "" {
		return
	}
	if len(recs) == 0 {
		_ = os.Remove(p)
		return
	}
	b, err := json.MarshalIndent(recs, "", "  ")
	if err != nil {
		return
	}
	_ = writeFileAtomic(p, append(b, '\n'), 0o600)
}

func (m *jobManager) persistQueueLocked() {
	if m.closed {
		return
	}
	m.writeQueueRecs(m.collectBusyLocked(false))
}

func (m *jobManager) persistQueue() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.persistQueueLocked()
}

// SnapshotQueue writes the running and queued jobs before shutdown so they can
// be restored on the next launch.
func (m *jobManager) SnapshotQueue() {
	m.mu.Lock()
	recs := m.collectBusyLocked(true)
	m.mu.Unlock()
	m.writeQueueRecs(recs)
}

// Restore re-enqueues jobs persisted by a previous run. The queue file is
// consumed (removed) before restoring so a crash cannot duplicate jobs forever.
func (m *jobManager) Restore(cliPath, cliDir string) int {
	p := m.queueFile()
	if p == "" {
		return 0
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return 0
	}
	_ = os.Remove(p)
	var recs []persistedJob
	if err := json.Unmarshal(b, &recs); err != nil {
		return 0
	}
	restored := 0
	for _, rec := range recs {
		if len(rec.Args) == 0 {
			continue
		}
		if rec.Live || argsLookLikeLive(rec.Args) {
			// Never auto-start a live recording after restart.
			continue
		}
		title := strings.TrimSpace(rec.Title)
		if title == "" {
			title = "恢复的下载任务"
		}
		if _, err := m.Start(cliPath, cliDir, title+"（已恢复）", rec.Output, rec.Args, rec.Args); err == nil {
			restored++
		}
	}
	return restored
}

func trimLogLines(lines []string, max int) []string {
	if len(lines) <= max {
		return lines
	}
	return lines[len(lines)-max:]
}
