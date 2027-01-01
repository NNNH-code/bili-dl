package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAnnouncementDismissPersistence(t *testing.T) {
	dir := t.TempDir()
	srv := &Server{cliDir: dir}

	body := `{"sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`
	req := httptest.NewRequest(http.MethodPost, "/api/announcement/dismiss", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.handleAnnouncementDismiss(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || resp["ok"] != true {
		t.Fatalf("unexpected response: %s", rec.Body.String())
	}
	st := srv.loadAnnouncementState()
	if st.DismissedSHA256 != strings.Repeat("a", 64) {
		t.Fatalf("dismissed = %q", st.DismissedSHA256)
	}

	bad := httptest.NewRequest(http.MethodPost, "/api/announcement/dismiss", strings.NewReader(`{"sha256":"xyz"}`))
	bad.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	srv.handleAnnouncementDismiss(rec, bad)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad sha status = %d", rec.Code)
	}
}

func TestAnnouncementRejectsGetDismiss(t *testing.T) {
	srv := &Server{cliDir: t.TempDir()}
	req := httptest.NewRequest(http.MethodGet, "/api/announcement/dismiss", nil)
	rec := httptest.NewRecorder()
	srv.handleAnnouncementDismiss(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d", rec.Code)
	}
}
