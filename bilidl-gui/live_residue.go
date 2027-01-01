package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// liveResidue represents an un-finished live recording left in a
// ".bilidl-tmp/<task>" folder (for example after the GUI was closed while
// recording). It can be remuxed into MP4 or removed from the startup prompt.
type liveResidue struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Dir      string   `json:"dir"`
	Root     string   `json:"root"`
	Files    []string `json:"files"`
	Size     int64    `json:"size"`
	Segments int      `json:"segments"`
	Modified string   `json:"modified"`
	Outputs  []string `json:"outputs"`
}

type liveResidueResult struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	OK      bool     `json:"ok"`
	Outputs []string `json:"outputs,omitempty"`
	Error   string   `json:"error,omitempty"`
}

var reLiveRecordFile = regexp.MustCompile(`^record(\d+)?\.(ts|flv)$`)
var reLogLivePath = regexp.MustCompile(`(?:录制|完成):\s+(.+?\.(?:mp4|mkv|ts|flv))`)

func (s *Server) defaultOutputDir() string {
	out := s.defaultDownloadsDir()
	if st, err := s.loadSettings(); err == nil && strings.TrimSpace(st.Naming.DefaultDir) != "" {
		d := st.Naming.DefaultDir
		if !isAbsPath(d) {
			d = joinPath(s.cliDir, d)
		}
		out = cleanPath(d)
	}
	return out
}

func (s *Server) liveRootsFile() string {
	return filepath.Join(s.stateDir(), "live-roots.json")
}

// rememberLiveRoot stores a custom output directory used by a live recording
// so a later launch can still find its unfinished temporary files.
func (s *Server) rememberLiveRoot(root string) {
	root = strings.TrimSpace(root)
	if root == "" {
		return
	}
	if !isAbsPath(root) {
		root = joinPath(s.cliDir, root)
	}
	root = cleanPath(root)
	roots := s.readLiveRoots()
	for _, r := range roots {
		if samePath(r, root) {
			return
		}
	}
	roots = append(roots, root)
	b, err := json.MarshalIndent(roots, "", "  ")
	if err != nil {
		return
	}
	tmp := s.liveRootsFile() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, s.liveRootsFile())
}

func (s *Server) readLiveRoots() []string {
	b, err := os.ReadFile(s.liveRootsFile())
	if err != nil {
		return nil
	}
	var roots []string
	if json.Unmarshal(b, &roots) != nil {
		return nil
	}
	return roots
}

func samePath(a, b string) bool {
	if isAbsPath(a) && isAbsPath(b) && len(a) >= 2 && len(b) >= 2 && a[1] == ':' && b[1] == ':' {
		return strings.EqualFold(cleanPath(a), cleanPath(b))
	}
	return cleanPath(a) == cleanPath(b)
}

// knownLiveRoots collects directories that may contain .bilidl-tmp folders:
// the default/config output directory, directories from earlier GUI live
// recordings, and output folders found in persisted job logs.
func (s *Server) knownLiveRoots() []string {
	var roots []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || strings.ContainsRune(p, 0) {
			return
		}
		if !isAbsPath(p) {
			p = joinPath(s.cliDir, p)
		}
		p = cleanPath(p)
		for _, r := range roots {
			if samePath(r, p) {
				return
			}
		}
		roots = append(roots, p)
	}
	add(s.defaultOutputDir())
	add(s.defaultDownloadsDir())
	for _, r := range s.readLiveRoots() {
		add(r)
	}
	if entries, err := os.ReadDir(s.logsDir()); err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".log") {
				continue
			}
			b, err := os.ReadFile(filepath.Join(s.logsDir(), e.Name()))
			if err != nil {
				continue
			}
			if len(b) > 2<<20 {
				b = b[len(b)-(2<<20):]
			}
			for _, m := range reLogLivePath.FindAllStringSubmatch(string(b), -1) {
				add(filepath.Dir(strings.TrimSpace(m[1])))
			}
		}
	}
	return roots
}

func liveRecordFiles(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var files []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if !reLiveRecordFile.MatchString(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil || info.Size() <= 0 {
			continue
		}
		files = append(files, e.Name())
	}
	sort.Slice(files, func(i, j int) bool {
		return liveSegmentIndex(files[i]) < liveSegmentIndex(files[j])
	})
	return files
}

func liveSegmentIndex(name string) int {
	m := reLiveRecordFile.FindStringSubmatch(name)
	if m == nil || m[1] == "" {
		return 0
	}
	n := 0
	for _, ch := range m[1] {
		n = n*10 + int(ch-'0')
	}
	return n
}

func liveOutputBase(stem, recordName string) string {
	m := reLiveRecordFile.FindStringSubmatch(recordName)
	if m == nil || m[1] == "" {
		return stem
	}
	return stem + "_part" + m[1]
}

func liveOutputsFor(root, stem string, files []string) []string {
	out := make([]string, 0, len(files))
	for _, f := range files {
		base := liveOutputBase(stem, f) + ".mp4"
		if _, err := os.Stat(filepath.Join(root, base)); err == nil {
			base = uniqueRecoveredName(filepath.Join(root, base))
			if rel, err := filepath.Rel(root, base); err == nil {
				base = rel
			}
		}
		out = append(out, base)
	}
	return out
}

func uniqueRecoveredName(target string) string {
	if _, err := os.Stat(target); os.IsNotExist(err) {
		return target
	}
	ext := filepath.Ext(target)
	stem := strings.TrimSuffix(target, ext)
	for i := 1; ; i++ {
		suffix := "_recovered"
		if i > 1 {
			suffix = fmt.Sprintf("_recovered_%d", i)
		}
		p := stem + suffix + ext
		if _, err := os.Stat(p); os.IsNotExist(err) {
			return p
		}
	}
}

// scanLiveResidues looks for leftover live recording files under .bilidl-tmp
// folders and keeps the result in memory for the startup prompt and actions.
func (s *Server) scanLiveResidues() {
	found := map[string]liveResidue{}
	for _, root := range s.knownLiveRoots() {
		if st, err := os.Stat(root); err != nil || !st.IsDir() {
			continue
		}
		tmpRoot := filepath.Join(root, ".bilidl-tmp")
		entries, err := os.ReadDir(tmpRoot)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			dir := filepath.Join(tmpRoot, e.Name())
			files := liveRecordFiles(dir)
			if len(files) == 0 {
				continue
			}
			var total int64
			var latest time.Time
			for _, name := range files {
				if info, err := os.Stat(filepath.Join(dir, name)); err == nil {
					total += info.Size()
					if info.ModTime().After(latest) {
						latest = info.ModTime()
					}
				}
			}
			stem := e.Name()
			r := liveResidue{
				ID:       randomHex(8),
				Name:     stem,
				Dir:      cleanPath(dir),
				Root:     cleanPath(root),
				Files:    files,
				Size:     total,
				Segments: len(files),
				Modified: latest.Format(time.RFC3339),
				Outputs:  liveOutputsFor(root, stem, files),
			}
			found[r.ID] = r
		}
	}
	s.liveMu.Lock()
	s.liveResidues = found
	s.liveMu.Unlock()
}

func (s *Server) liveResidueList() []liveResidue {
	s.liveMu.Lock()
	defer s.liveMu.Unlock()
	out := make([]liveResidue, 0, len(s.liveResidues))
	for _, r := range s.liveResidues {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (s *Server) liveResidueByIDs(ids []string) []liveResidue {
	want := map[string]bool{}
	for _, id := range ids {
		want[strings.TrimSpace(id)] = true
	}
	s.liveMu.Lock()
	defer s.liveMu.Unlock()
	var out []liveResidue
	for _, r := range s.liveResidues {
		if len(want) == 0 || want[r.ID] {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (s *Server) removeLiveResidues(ids []string) {
	s.liveMu.Lock()
	defer s.liveMu.Unlock()
	for _, id := range ids {
		delete(s.liveResidues, id)
	}
}

func (s *Server) ffmpegForRecovery() string {
	if st, err := s.loadSettings(); err == nil {
		if p := strings.TrimSpace(st.Advanced.FFmpeg); p != "" {
			return p
		}
	}
	return "ffmpeg"
}

func cleanupEmptyTmpParent(dir string) {
	parent := filepath.Dir(dir)
	if filepath.Base(parent) != ".bilidl-tmp" {
		return
	}
	if entries, err := os.ReadDir(parent); err == nil && len(entries) == 0 {
		_ = os.Remove(parent)
	}
}

func (s *Server) convertLiveResidue(ctx context.Context, r liveResidue) liveResidueResult {
	res := liveResidueResult{ID: r.ID, Name: r.Name}
	files := liveRecordFiles(r.Dir)
	if len(files) == 0 {
		res.Error = "目录中已没有可封装的录制文件"
		return res
	}
	ff := s.ffmpegForRecovery()
	var outputs []string
	for _, name := range files {
		src := filepath.Join(r.Dir, name)
		dst := uniqueRecoveredName(filepath.Join(r.Root, liveOutputBase(r.Name, name)+".mp4"))
		// Write to a hidden temporary file next to the destination and only
		// rename after ffmpeg succeeds; failure/crash never leaves a half MP4
		// in the user's output directory.
		tmp := filepath.Join(r.Root, ".bilidl-remux-"+fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano())+".mp4")
		_ = os.Remove(tmp)
		cctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
		cmd := exec.CommandContext(cctx, ff, "-nostdin", "-y", "-hide_banner", "-loglevel", "error", "-i", src, "-c", "copy", "-movflags", "+faststart", tmp)
		cmd.SysProcAttr = newSysProcAttr()
		configureHideWindow(cmd)
		out, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			_ = os.Remove(tmp)
			msg := strings.TrimSpace(string(out))
			if msg == "" {
				if errors.Is(err, exec.ErrNotFound) {
					msg = "未找到 ffmpeg，请安装并加入 PATH，或在设置中填写 ffmpeg 路径"
				} else {
					msg = err.Error()
				}
			}
			if len(msg) > 300 {
				msg = msg[len(msg)-300:]
			}
			res.Error = fmt.Sprintf("封装 %s 失败: %s", name, msg)
			res.Outputs = outputs
			return res
		}
		if st, statErr := os.Stat(tmp); statErr != nil || st.Size() == 0 {
			_ = os.Remove(tmp)
			res.Error = fmt.Sprintf("封装 %s 失败: 未生成有效输出", name)
			res.Outputs = outputs
			return res
		}
		finalDst := uniqueRecoveredName(dst)
		if err := os.Rename(tmp, finalDst); err != nil {
			_ = os.Remove(tmp)
			res.Error = fmt.Sprintf("保存封装结果 %s 失败: %v", name, err)
			res.Outputs = outputs
			return res
		}
		if err := os.Chmod(finalDst, 0o644); err != nil {
			_ = os.Remove(finalDst)
			res.Error = fmt.Sprintf("保存封装结果 %s 失败: %v", name, err)
			res.Outputs = outputs
			return res
		}
		outputs = append(outputs, finalDst)
		_ = os.Remove(src)
	}
	_ = os.RemoveAll(r.Dir)
	cleanupEmptyTmpParent(r.Dir)
	res.OK = true
	res.Outputs = outputs
	return res
}

func (s *Server) handleLiveResidues(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "items": s.liveResidueList()})
}

func decodeResidueIDs(w http.ResponseWriter, r *http.Request) ([]string, bool) {
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return nil, false
	}
	if len(body.IDs) > 200 {
		writeErr(w, http.StatusBadRequest, "一次选择的文件过多")
		return nil, false
	}
	return body.IDs, true
}

func (s *Server) handleLiveResiduesConvert(w http.ResponseWriter, r *http.Request) {
	ids, ok := decodeResidueIDs(w, r)
	if !ok {
		return
	}
	if len(ids) == 0 {
		writeErr(w, http.StatusBadRequest, "请选择要封装的录制文件")
		return
	}
	items := s.liveResidueByIDs(ids)
	if len(items) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "results": []liveResidueResult{}, "items": s.liveResidueList()})
		return
	}
	s.liveJobMu.Lock()
	if s.liveJobRunning {
		s.liveJobMu.Unlock()
		writeErr(w, http.StatusConflict, "已有直播残留封装任务正在进行，请等待完成")
		return
	}
	s.liveJobRunning = true
	s.liveJobResults = nil
	jobCtx, cancel := context.WithCancel(context.Background())
	s.liveJobCancel = cancel
	s.liveJobMu.Unlock()
	go s.runLiveResiduesConvert(jobCtx, items)
	writeJSON(w, http.StatusAccepted, map[string]any{
		"ok": true, "pending": true, "results": []liveResidueResult{}, "items": s.liveResidueList(),
	})
}

func (s *Server) runLiveResiduesConvert(ctx context.Context, items []liveResidue) {
	results := make([]liveResidueResult, 0, len(items))
	var done []string
	for _, item := range items {
		if ctx.Err() != nil {
			results = append(results, liveResidueResult{ID: item.ID, Name: item.Name, Error: "封装已取消"})
			continue
		}
		res := s.convertLiveResidue(ctx, item)
		results = append(results, res)
		if res.OK {
			done = append(done, item.ID)
		}
	}
	s.removeLiveResidues(done)
	for i, res := range results {
		if !res.OK && len(res.Outputs) > 0 {
			s.refreshLiveResidue(items[i])
		}
	}
	s.liveJobMu.Lock()
	if s.liveJobCancel != nil {
		s.liveJobCancel()
		s.liveJobCancel = nil
	}
	s.liveJobResults = results
	s.liveJobRunning = false
	s.liveJobMu.Unlock()
}

// cleanupStaleRemuxTemps removes hidden temporary MP4 files left by a previous
// GUI process that crashed during live-remux. Normal shutdown cancels ffmpeg
// and removes its temporary file before returning.
func (s *Server) cleanupStaleRemuxTemps() {
	for _, root := range s.knownLiveRoots() {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if strings.HasPrefix(name, ".bilidl-remux-") && strings.HasSuffix(strings.ToLower(name), ".mp4") {
				_ = os.Remove(filepath.Join(root, name))
			}
		}
	}
}

func (s *Server) handleLiveResiduesStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	s.liveJobMu.Lock()
	busy := s.liveJobRunning
	results := append([]liveResidueResult{}, s.liveJobResults...)
	s.liveJobMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "busy": busy, "results": results, "items": s.liveResidueList(),
	})
}

func (s *Server) refreshLiveResidue(r liveResidue) {
	files := liveRecordFiles(r.Dir)
	s.liveMu.Lock()
	defer s.liveMu.Unlock()
	if _, ok := s.liveResidues[r.ID]; !ok {
		return
	}
	if len(files) == 0 {
		delete(s.liveResidues, r.ID)
		return
	}
	var total int64
	var latest time.Time
	for _, name := range files {
		if info, err := os.Stat(filepath.Join(r.Dir, name)); err == nil {
			total += info.Size()
			if info.ModTime().After(latest) {
				latest = info.ModTime()
			}
		}
	}
	r.Files = files
	r.Size = total
	r.Segments = len(files)
	r.Modified = latest.Format(time.RFC3339)
	r.Outputs = liveOutputsFor(r.Root, r.Name, files)
	s.liveResidues[r.ID] = r
}

func (s *Server) handleLiveResiduesDelete(w http.ResponseWriter, r *http.Request) {
	ids, ok := decodeResidueIDs(w, r)
	if !ok {
		return
	}
	if len(ids) == 0 {
		writeErr(w, http.StatusBadRequest, "请选择要清理的录制文件")
		return
	}
	items := s.liveResidueByIDs(ids)
	results := make([]liveResidueResult, 0, len(items))
	var done []string
	for _, item := range items {
		res := liveResidueResult{ID: item.ID, Name: item.Name}
		if err := os.RemoveAll(item.Dir); err != nil {
			res.Error = "清理失败: " + err.Error()
		} else {
			cleanupEmptyTmpParent(item.Dir)
			res.OK = true
			done = append(done, item.ID)
		}
		results = append(results, res)
	}
	s.removeLiveResidues(done)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "results": results, "items": s.liveResidueList()})
}
