package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/NNNH-code/bili-dl/bilidl/core"
)

type announcementState struct {
	LastSHA256      string `json:"last_sha256"`
	DismissedSHA256 string `json:"dismissed_sha256"`
	FetchedAt       string `json:"fetched_at,omitempty"`
}

var announcementMu sync.Mutex

func (s *Server) announcementStatePath() string {
	return filepath.Join(s.stateDir(), "announcement.json")
}

func (s *Server) loadAnnouncementState() announcementState {
	var st announcementState
	data, err := os.ReadFile(s.announcementStatePath())
	if err != nil {
		return st
	}
	_ = json.Unmarshal(data, &st)
	return st
}

// saveAnnouncementState must be called with announcementMu held.
func (s *Server) saveAnnouncementState(st announcementState) {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return
	}
	_ = writeFileAtomic(s.announcementStatePath(), append(data, '\n'), 0o600)
}

// handleAnnouncement fetches the remote announcement on each app startup. It
// returns the Markdown content, its SHA-256 digest, and the digest previously
// dismissed by the user so the frontend can suppress unchanged notices.
func (s *Server) handleAnnouncement(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 14*time.Second)
	defer cancel()
	a, err := core.FetchAnnouncement(ctx)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	announcementMu.Lock()
	st := s.loadAnnouncementState()
	st.LastSHA256 = a.SHA256
	st.FetchedAt = time.Now().Format(time.RFC3339)
	s.saveAnnouncementState(st)
	announcementMu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":               true,
		"content":          a.Content,
		"sha256":           a.SHA256,
		"url":              a.URL,
		"dismissed_sha256": st.DismissedSHA256,
		"fetched_at":       st.FetchedAt,
	})
}

func (s *Server) handleAnnouncementDismiss(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		SHA256 string `json:"sha256"`
	}
	if err := decodeBody(w, r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	sha := strings.ToLower(strings.TrimSpace(body.SHA256))
	if len(sha) != 64 {
		writeErr(w, http.StatusBadRequest, "公告 SHA-256 无效")
		return
	}
	for _, ch := range sha {
		if (ch < '0' || ch > '9') && (ch < 'a' || ch > 'f') {
			writeErr(w, http.StatusBadRequest, "公告 SHA-256 无效")
			return
		}
	}
	announcementMu.Lock()
	st := s.loadAnnouncementState()
	st.DismissedSHA256 = sha
	s.saveAnnouncementState(st)
	announcementMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "dismissed_sha256": sha})
}
