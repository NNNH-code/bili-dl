package core

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sync"
	"time"
)

// progressMarker prefixes one-line JSON progress events consumed by bilidl-gui.
// Regular CLI output stays unchanged; only the hidden --progress-json flag enables it.
const progressMarker = "@@BILIDL_PROGRESS@@"

type progressRange struct {
	start float64
	end   float64
	item  int // 1-based item index for concurrent workers; 0 falls back to p.item
}

type progressEvent struct {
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

var stdoutProgressMu sync.Mutex

// progressHook, when set by an embedding app (e.g. the Android binding), receives
// structured download progress events instead of stdout JSON lines.
var (
	progressHookMu sync.RWMutex
	progressHook   func(string)
)

// SetProgressHook installs a process-wide download progress listener. Pass nil to clear.
func SetProgressHook(fn func(string)) {
	progressHookMu.Lock()
	progressHook = fn
	progressHookMu.Unlock()
}

func currentProgressHook() func(string) {
	progressHookMu.RLock()
	fn := progressHook
	progressHookMu.RUnlock()
	return fn
}

type downloadProgress struct {
	mode string // "hook", "json", "human", or "" (disabled)
	tty  bool

	mu          sync.Mutex
	item        int
	total       int
	completed   int
	active      map[int]float64
	lastEmit    time.Time
	lastStage   string
	lastLabel   string
	lastPercent int
}

func newDownloadProgress(jobs int, listFormats bool) *downloadProgress {
	if listFormats {
		return &downloadProgress{}
	}
	if currentProgressHook() != nil {
		return &downloadProgress{mode: "hook"}
	}
	if globalFlags.ProgressJSON {
		return &downloadProgress{mode: "json"}
	}
	if jobs == 1 {
		return &downloadProgress{mode: "human", tty: isTerminal(os.Stdout)}
	}
	return &downloadProgress{}
}

func (p *downloadProgress) jsonEnabled() bool {
	return p != nil && (p.mode == "json" || p.mode == "hook")
}

func (p *downloadProgress) overallLocked(item int, frac float64) int {
	if p.total <= 0 {
		return -1
	}
	if item < 1 {
		item = 1
	}
	if frac < 0 {
		frac = 0
	}
	if frac > 1 {
		frac = 1
	}
	v := (float64(item-1) + frac) * 100 / float64(p.total)
	if v < 0 {
		v = 0
	}
	if v > 100 {
		v = 100
	}
	return int(math.Round(v))
}

func (p *downloadProgress) overallMultiLocked(fallbackItem int, fallbackFrac float64) int {
	if p.total <= 0 {
		return -1
	}
	sum := 0.0
	for _, frac := range p.active {
		if frac < 0 {
			frac = 0
		}
		if frac > 1 {
			frac = 1
		}
		sum += frac
	}
	if len(p.active) == 0 {
		return p.overallLocked(fallbackItem, fallbackFrac)
	}
	// A worker may still be resolving/merging without a fileProgress entry;
	// count its fallback fraction only if no active map exists for it.
	if _, ok := p.active[fallbackItem]; !ok && fallbackItem > 0 && fallbackFrac > 0 {
		sum += math.Min(math.Max(fallbackFrac, 0), 1)
	}
	v := (float64(p.completed) + sum) * 100 / float64(p.total)
	if v < 0 {
		v = 0
	}
	if v > 100 {
		v = 100
	}
	return int(math.Round(v))
}

func (p *downloadProgress) emitEvent(ev progressEvent, force bool) {
	if !p.jsonEnabled() {
		return
	}
	p.mu.Lock()
	if ev.Item == 0 {
		ev.Item = p.item
	}
	if ev.Total == 0 {
		ev.Total = p.total
	}
	ev.Completed = p.completed
	now := time.Now()
	if !force {
		if ev.Stage == p.lastStage && ev.Label == p.lastLabel && ev.Percent == p.lastPercent && now.Sub(p.lastEmit) < 150*time.Millisecond {
			p.mu.Unlock()
			return
		}
		if ev.Stage == "download" && now.Sub(p.lastEmit) < 130*time.Millisecond {
			p.mu.Unlock()
			return
		}
	}
	p.lastEmit = now
	p.lastStage = ev.Stage
	p.lastLabel = ev.Label
	p.lastPercent = ev.Percent
	b, err := json.Marshal(ev)
	hook := currentProgressHook()
	mode := p.mode
	p.mu.Unlock()
	if err != nil {
		return
	}
	if mode == "hook" && hook != nil {
		hook(string(b))
		return
	}
	stdoutProgressMu.Lock()
	_, _ = fmt.Fprintf(os.Stdout, "%s%s\n", progressMarker, b)
	stdoutProgressMu.Unlock()
}

func (p *downloadProgress) resolving(label string) {
	if !p.jsonEnabled() {
		return
	}
	p.mu.Lock()
	p.item = 0
	p.total = 0
	p.completed = 0
	p.mu.Unlock()
	p.emitEvent(progressEvent{Stage: "resolving", Label: label, Percent: -1}, true)
}

func (p *downloadProgress) itemsReady(total int) {
	if !p.jsonEnabled() {
		return
	}
	if total < 1 {
		total = 1
	}
	p.mu.Lock()
	p.total = total
	p.item = 1
	p.mu.Unlock()
}

func (p *downloadProgress) itemStart(index, total int) {
	if !p.jsonEnabled() {
		return
	}
	if total < 1 {
		total = 1
	}
	if index < 1 {
		index = 1
	}
	p.mu.Lock()
	p.item = index
	p.total = total
	percent := p.overallLocked(index, 0)
	p.mu.Unlock()
	p.emitEvent(progressEvent{Stage: "preparing", Label: "准备下载", Item: index, Total: total, Percent: percent}, true)
}

func (p *downloadProgress) stage(stage, label string) {
	if !p.jsonEnabled() {
		return
	}
	p.emitEvent(progressEvent{Stage: stage, Label: label, Percent: -1}, true)
}

func (p *downloadProgress) itemDone() {
	p.itemDoneFor(0)
}

func (p *downloadProgress) itemDoneFor(item int) {
	if !p.jsonEnabled() {
		return
	}
	p.mu.Lock()
	p.completed++
	if item > 0 && p.active != nil {
		delete(p.active, item)
	}
	p.mu.Unlock()
}

func (p *downloadProgress) allDone() {
	if !p.jsonEnabled() {
		return
	}
	p.mu.Lock()
	if p.total > 0 {
		p.completed = p.total
	}
	p.active = nil
	p.mu.Unlock()
	p.emitEvent(progressEvent{Stage: "done", Label: "下载完成", Percent: 100}, true)
}

func (p *downloadProgress) newFileProgress(label string, rng progressRange, offset, total int64) *fileProgress {
	if p == nil || p.mode == "" {
		return nil
	}
	if rng.end <= rng.start {
		rng = progressRange{start: 0, end: 1}
	}
	if offset < 0 {
		offset = 0
	}
	item := rng.item
	if item <= 0 {
		item = p.item
	}
	fp := &fileProgress{
		track:   p,
		item:    item,
		label:   label,
		rng:     rng,
		total:   total,
		offset:  offset,
		cur:     offset,
		start:   time.Now(),
		lastPct: -1,
	}
	fp.report(offset, true)
	return fp
}

func (p *downloadProgress) liveUpdate(bytes int64, elapsed, total time.Duration, force bool) {
	if !p.jsonEnabled() {
		return
	}
	p.mu.Lock()
	item := p.item
	percent := -1
	frac := 0.0
	known := total > 0
	if known {
		frac = 0.02 + 0.88*float64(elapsed)/float64(total)
		if frac > 0.90 {
			frac = 0.90
		}
		if elapsed < 0 {
			frac = 0.02
		}
		percent = p.overallLocked(item, frac)
	}
	p.mu.Unlock()
	speed := int64(0)
	if elapsed > 300*time.Millisecond && bytes > 0 {
		speed = int64(float64(bytes) / elapsed.Seconds())
	}
	ev := progressEvent{
		Stage:     "recording",
		Label:     "录制直播中",
		Percent:   percent,
		Bytes:     bytes,
		SpeedBPS:  speed,
		ElapsedMS: elapsed.Milliseconds(),
		TotalMS:   total.Milliseconds(),
	}
	p.emitEvent(ev, force)
}

// fileProgress maps one HTTP file download onto a slice of the current item's
// progress range, so video + audio downloads produce one smooth overall percent.
type fileProgress struct {
	track  *downloadProgress
	item   int
	label  string
	rng    progressRange
	total  int64
	offset int64
	cur    int64
	start  time.Time

	lastPct        int
	lastTime       time.Time
	lastHumanPrint time.Time
	humanWrote     bool
}

func (f *fileProgress) report(cur int64, force bool) {
	if f == nil || f.track == nil {
		return
	}
	if cur < 0 {
		cur = 0
	}
	if f.total > 0 && cur > f.total {
		cur = f.total
	}
	f.cur = cur
	elapsed := time.Since(f.start)
	transferred := cur - f.offset
	if transferred < 0 {
		transferred = 0
	}
	speed := int64(0)
	if elapsed > 200*time.Millisecond && transferred > 0 {
		speed = int64(float64(transferred) / elapsed.Seconds())
	}

	p := f.track
	if p.jsonEnabled() {
		known := f.total > 0
		frac := 0.0
		if known {
			frac = float64(cur) / float64(f.total)
			if frac < 0 {
				frac = 0
			}
			if frac > 1 {
				frac = 1
			}
		}
		itemFrac := f.rng.start + (f.rng.end-f.rng.start)*frac
		p.mu.Lock()
		if known && f.item > 0 {
			if p.active == nil {
				p.active = map[int]float64{}
			}
			p.active[f.item] = itemFrac
		}
		item := f.item
		if item <= 0 {
			item = p.item
		}
		percent := -1
		if known {
			percent = p.overallMultiLocked(item, itemFrac)
		}
		p.mu.Unlock()
		p.emitEvent(progressEvent{
			Stage:      "download",
			Item:       f.item,
			Label:      f.label,
			Percent:    percent,
			Bytes:      cur,
			TotalBytes: f.total,
			SpeedBPS:   speed,
			ElapsedMS:  elapsed.Milliseconds(),
		}, force)
		return
	}
	if p.mode == "human" {
		f.humanReport(cur, elapsed, speed, force)
	}
}

func (f *fileProgress) humanReport(cur int64, elapsed time.Duration, speed int64, force bool) {
	p := f.track
	now := time.Now()
	if p.tty {
		if !force && now.Sub(f.lastHumanPrint) < 80*time.Millisecond {
			return
		}
		f.lastHumanPrint = now
		var line string
		if f.total > 0 {
			pct := int(float64(cur) * 100 / float64(f.total))
			if pct > 100 {
				pct = 100
			}
			sp := ""
			if elapsed > 300*time.Millisecond && speed > 0 {
				sp = fmt.Sprintf(" · %.1f MB/s", float64(speed)/1048576)
			}
			line = fmt.Sprintf("\r  %s: %3d%% (%s / %s)%s   ", f.label, pct, formatSize(cur), formatSize(f.total), sp)
		} else {
			line = fmt.Sprintf("\r  %s: %s   ", f.label, formatSize(cur))
		}
		stdoutProgressMu.Lock()
		logInfo(line)
		stdoutProgressMu.Unlock()
		f.humanWrote = true
		return
	}
	if f.total > 0 {
		pct := int(float64(cur) * 100 / float64(f.total))
		if pct > 100 {
			pct = 100
		}
		if force || pct >= f.lastPct+25 || now.Sub(f.lastTime) > 10*time.Second || f.lastPct < 0 {
			if f.lastPct != 100 || !force {
				stdoutProgressMu.Lock()
				logInfof("  %s: %d%% (%s / %s)\n", f.label, pct, formatSize(cur), formatSize(f.total))
				stdoutProgressMu.Unlock()
			}
			f.lastPct = pct
			f.lastTime = now
		}
	}
}

func (f *fileProgress) done() {
	if f == nil || f.track == nil {
		return
	}
	cur := f.cur
	if f.total > 0 {
		cur = f.total
	}
	f.report(cur, true)
	if f.track.mode != "human" {
		return
	}
	if f.track.tty {
		if f.humanWrote {
			size := formatSize(cur)
			stdoutProgressMu.Lock()
			if f.total > 0 {
				logInfof("\r  %s: 100%% (%s) 已完成          \n", f.label, size)
			} else {
				logInfof("\r  %s: 已完成 (%s)          \n", f.label, size)
			}
			stdoutProgressMu.Unlock()
		}
		return
	}
	if f.total <= 0 || f.lastPct < 100 {
		stdoutProgressMu.Lock()
		logInfof("  %s: 已完成 (%s)\n", f.label, formatSize(cur))
		stdoutProgressMu.Unlock()
	}
}
