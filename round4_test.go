package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseSaveArgs(t *testing.T) {
	cases := []struct {
		in    string
		path  string
		force bool
		bad   bool
	}{
		{"chat.md", "chat.md", false, false},
		{"chat.md --force", "chat.md", true, false},
		{"-f chat.md", "chat.md", true, false},
		{`"my chat.md" --force`, "my chat.md", true, false},
		{"'my chat.md'", "my chat.md", false, false},
		{"", "", false, false},
		{"--force", "", true, false},
		{"a.md b.md", "", false, true},
		{`"unterminated`, "", false, true},
	}
	for _, c := range cases {
		path, force, err := parseSaveArgs(c.in)
		if c.bad {
			if err == nil {
				t.Errorf("%q: expected error", c.in)
			}
			continue
		}
		if err != nil || path != c.path || force != c.force {
			t.Errorf("%q: got (%q, %v, %v), want (%q, %v)", c.in, path, force, err, c.path, c.force)
		}
	}
}

func TestSaveRefusesOverwriteUnlessForced(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "chat.md")
	if err := os.WriteFile(path, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	history := []chatMessage{{Role: "user", Content: "hi"}, {Role: "assistant", Content: "hello"}}

	err := saveConversation(path, "m", history)
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected overwrite refusal, got %v", err)
	}
	if data, _ := os.ReadFile(path); string(data) != "original" {
		t.Fatalf("existing file was modified: %q", data)
	}

	if err := saveConversation(path+" --force", "m", history); err != nil {
		t.Fatalf("forced save failed: %v", err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "hello") {
		t.Fatalf("forced save did not write conversation: %q", data)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatalf("forced overwrite mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestSaveExpandsHomeAndQuotedPaths(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	history := []chatMessage{{Role: "user", Content: "hi"}, {Role: "assistant", Content: "hello"}}
	if err := saveConversation(`"~/my chat.json"`, "m", history); err != nil {
		t.Fatalf("save failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, "my chat.json")); err != nil {
		t.Fatalf("expected file in home dir: %v", err)
	}
}

func TestInteractiveSaveOverwriteProtection(t *testing.T) {
	isolateConfig(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"choices":[{"message":{"content":"pong"}}]}`))
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "chat.md")
	input := strings.Join([]string{"ping", "/save " + path, "/save " + path, "/save --force " + path, "exit"}, "\n") + "\n"
	var out, errb bytes.Buffer
	if code := run([]string{"-q", "-key", "k", "-url", srv.URL}, strings.NewReader(input), &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if strings.Count(out.String(), "Conversation saved to") != 2 {
		t.Errorf("expected two successful saves, got: %s", out.String())
	}
	if !strings.Contains(errb.String(), "already exists") {
		t.Errorf("expected overwrite refusal on stderr: %s", errb.String())
	}
}

func TestConfigRejectsTrailingDataAndAcceptsBOM(t *testing.T) {
	dir := t.TempDir()
	trailing := filepath.Join(dir, "trailing.json")
	os.WriteFile(trailing, []byte(`{"model":"a"} {"model":"b"}`), 0o600)
	if _, err := loadConfig(trailing, true); err == nil || !strings.Contains(err.Error(), "unexpected data") {
		t.Errorf("expected trailing data error, got %v", err)
	}
	bom := filepath.Join(dir, "bom.json")
	os.WriteFile(bom, append([]byte{0xEF, 0xBB, 0xBF}, []byte(`{"model":"bom-model"}`)...), 0o600)
	cfg, err := loadConfig(bom, true)
	if err != nil || cfg.Model != "bom-model" {
		t.Errorf("BOM config: model %q err %v", cfg.Model, err)
	}
}

func TestRetryDelayHonorsRetryAfterHTTPDate(t *testing.T) {
	resp := &http.Response{Header: http.Header{}}
	resp.Header.Set("Retry-After", time.Now().Add(10*time.Second).UTC().Format(http.TimeFormat))
	if d := retryDelay(0, resp); d < 7*time.Second || d > 10*time.Second {
		t.Errorf("HTTP-date Retry-After delay = %v, want about 10s", d)
	}
	resp.Header.Set("Retry-After", time.Now().Add(time.Hour).UTC().Format(http.TimeFormat))
	if d := retryDelay(0, resp); d != 30*time.Second {
		t.Errorf("far-future Retry-After should cap at 30s, got %v", d)
	}
	resp.Header.Set("Retry-After", time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat))
	if d := retryDelay(0, resp); d != 0 {
		t.Errorf("past Retry-After should give 0, got %v", d)
	}
}
