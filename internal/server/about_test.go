package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAboutChangelogHandlers(t *testing.T) {
	s := New(Deps{Version: "0.1.69"})

	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/about", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/about status = %d", rec.Code)
	}
	var about struct {
		Version       string `json:"version"`
		HelpFile      string `json:"help_file"`
		ChangelogFile string `json:"changelog_file"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &about); err != nil {
		t.Fatalf("decode about: %v", err)
	}
	if about.Version != "0.1.69" {
		t.Fatalf("version = %q, want 0.1.69", about.Version)
	}
	if about.HelpFile != "docs/HELP.md" || about.ChangelogFile != "docs/RELEASE_NOTES.md" {
		t.Fatalf("doc files = (%q, %q)", about.HelpFile, about.ChangelogFile)
	}

	rec = httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/about/changelog", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/about/changelog status = %d", rec.Code)
	}
	var cl struct {
		Title    string `json:"title"`
		File     string `json:"file"`
		Markdown string `json:"markdown"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &cl); err != nil {
		t.Fatalf("decode changelog: %v", err)
	}
	if cl.File != "docs/RELEASE_NOTES.md" || cl.Title == "" {
		t.Fatalf("changelog meta = %q %q", cl.Title, cl.File)
	}
	for _, want := range []string{"# MusicNet Desktop v0.1.69", "# MusicNet Desktop v0.1.68"} {
		if !strings.Contains(cl.Markdown, want) {
			t.Fatalf("changelog markdown missing %q", want)
		}
	}
}
