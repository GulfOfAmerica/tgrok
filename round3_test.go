package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func isolateConfig(t *testing.T) {
	t.Helper()
	t.Setenv("TGROK_CONFIG", filepath.Join(t.TempDir(), "missing.json"))
}

func modelEchoServer(t *testing.T, got *chatRequest) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(got)
		w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
}

func TestConfigFileSuppliesDefaultsAndPrecedence(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfg, []byte(`{"model":"cfg-model","system_prompt":"be brief","timeout":"30s"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var got chatRequest
	srv := modelEchoServer(t, &got)
	defer srv.Close()

	t.Setenv("AI_MODEL", "")
	t.Setenv("AI_SYSTEM_PROMPT", "")
	var out, errb bytes.Buffer
	if code := run([]string{"-q", "-key", "k", "-url", srv.URL, "-config", cfg, "hi"}, strings.NewReader(""), &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if got.Model != "cfg-model" || len(got.Messages) != 2 || got.Messages[0].Content != "be brief" {
		t.Fatalf("config not applied: %+v", got)
	}

	// Flag overrides config.
	if code := run([]string{"-q", "-key", "k", "-url", srv.URL, "-config", cfg, "-model", "flag-model", "hi"}, strings.NewReader(""), &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if got.Model != "flag-model" {
		t.Fatalf("flag should override config, got %q", got.Model)
	}

	// Env overrides config.
	t.Setenv("AI_MODEL", "env-model")
	if code := run([]string{"-q", "-key", "k", "-url", srv.URL, "-config", cfg, "hi"}, strings.NewReader(""), &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if got.Model != "env-model" {
		t.Fatalf("env should override config, got %q", got.Model)
	}

	// TGROK_CONFIG is used when -config is absent.
	t.Setenv("AI_MODEL", "")
	t.Setenv("TGROK_CONFIG", cfg)
	if code := run([]string{"-q", "-key", "k", "-url", srv.URL, "hi"}, strings.NewReader(""), &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if got.Model != "cfg-model" {
		t.Fatalf("TGROK_CONFIG not applied, got %q", got.Model)
	}
}

func TestConfigErrorsAreUsageErrors(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.json")
	_ = os.WriteFile(bad, []byte(`{"modle":"x"}`), 0o600)
	var out, errb bytes.Buffer
	if code := run([]string{"-q", "-config", bad, "-v"}, strings.NewReader(""), &out, &errb); code != 0 {
		t.Fatalf("-v should short-circuit before config, got %d", code)
	}
	if code := run([]string{"-q", "-config", bad, "hi"}, strings.NewReader(""), &out, &errb); code != 2 || !strings.Contains(errb.String(), "invalid config") {
		t.Fatalf("unknown field should fail with exit 2, got %d: %s", code, errb.String())
	}
	errb.Reset()
	if code := run([]string{"-q", "-config", filepath.Join(dir, "nope.json"), "hi"}, strings.NewReader(""), &out, &errb); code != 2 {
		t.Fatalf("missing explicit config should exit 2, got %d", code)
	}
	badTimeout := filepath.Join(dir, "t.json")
	_ = os.WriteFile(badTimeout, []byte(`{"timeout":"soon"}`), 0o600)
	if code := run([]string{"-q", "-config", badTimeout, "hi"}, strings.NewReader(""), &out, &errb); code != 2 {
		t.Fatalf("bad timeout should exit 2, got %d", code)
	}
	neg := filepath.Join(dir, "n.json")
	_ = os.WriteFile(neg, []byte(`{"retries":-1}`), 0o600)
	if _, err := loadConfig(neg, true); err == nil {
		t.Fatal("negative retries in config should be rejected")
	}
	if code := run([]string{"-q", "-retries", "-2", "hi"}, strings.NewReader(""), &out, &errb); code != 2 {
		t.Fatalf("negative -retries should exit 2, got %d", code)
	}
}

func TestRetriesOnTransientStatus(t *testing.T) {
	isolateConfig(t)
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req chatRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		if len(req.Messages) == 0 || req.Messages[0].Content != "hi" {
			t.Errorf("retry lost request body: %+v", req)
		}
		n := atomic.AddInt32(&calls, 1)
		if n < 3 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte(`{"choices":[{"message":{"content":"recovered"}}]}`))
	}))
	defer srv.Close()

	var out, errb bytes.Buffer
	code := run([]string{"-q", "-key", "k", "-url", srv.URL, "-retries", "3", "hi"}, strings.NewReader(""), &out, &errb)
	if code != 0 || strings.TrimSpace(out.String()) != "recovered" {
		t.Fatalf("exit %d out %q err %q", code, out.String(), errb.String())
	}
	if calls != 3 {
		t.Fatalf("expected 3 calls, got %d", calls)
	}

	// Without retries a 503 fails immediately.
	atomic.StoreInt32(&calls, 0)
	out.Reset()
	if code := run([]string{"-q", "-key", "k", "-url", srv.URL, "hi"}, strings.NewReader(""), &out, &errb); code != 1 {
		t.Fatalf("expected failure without retries, got %d", code)
	}
	if calls != 1 {
		t.Fatalf("expected 1 call without retries, got %d", calls)
	}
}

func TestRetriesExhaustedAndNonRetryable(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	_, err := GetResponse("hi", Params{ApiKey: "k", Url: srv.URL, Retries: 2}, true)
	if err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("expected 429 error, got %v", err)
	}
	if calls != 3 {
		t.Fatalf("expected 3 attempts, got %d", calls)
	}

	atomic.StoreInt32(&calls, 0)
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer bad.Close()
	if _, err := GetResponse("hi", Params{ApiKey: "k", Url: bad.URL, Retries: 3}, true); err == nil {
		t.Fatal("expected 401 error")
	}
	if calls != 1 {
		t.Fatalf("401 must not be retried, got %d calls", calls)
	}
}

func TestRetryDelayHonorsRetryAfterAndCaps(t *testing.T) {
	resp := &http.Response{Header: http.Header{}}
	resp.Header.Set("Retry-After", "120")
	if d := retryDelay(0, resp); d.Seconds() != 30 {
		t.Fatalf("Retry-After should cap at 30s, got %v", d)
	}
	if d := retryDelay(10, nil); d.Seconds() != 5 {
		t.Fatalf("backoff should cap at 5s, got %v", d)
	}
	if !isRetryableStatus(502) || isRetryableStatus(404) {
		t.Fatal("retryable status classification wrong")
	}
}

func TestInteractiveSaveCommand(t *testing.T) {
	isolateConfig(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"choices":[{"message":{"content":"pong"}}]}`))
	}))
	defer srv.Close()
	dir := t.TempDir()
	jsonPath := filepath.Join(dir, "chat.json")
	mdPath := filepath.Join(dir, "chat.md")

	input := strings.Join([]string{"/save " + filepath.Join(dir, "empty.md"), "ping", "/save " + jsonPath, "/save " + mdPath, "/save", "/save " + filepath.Join(dir, "nodir", "x.md"), "exit"}, "\n") + "\n"
	var out, errb bytes.Buffer
	code := run([]string{"-q", "-key", "k", "-url", srv.URL}, strings.NewReader(input), &out, &errb)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	data, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatalf("json not saved: %v", err)
	}
	var doc struct {
		Model    string        `json:"model"`
		Messages []chatMessage `json:"messages"`
	}
	if err := json.Unmarshal(data, &doc); err != nil || len(doc.Messages) != 2 || doc.Messages[1].Content != "pong" {
		t.Fatalf("bad json save: %v %s", err, data)
	}
	md, err := os.ReadFile(mdPath)
	if err != nil || !strings.Contains(string(md), "## You") || !strings.Contains(string(md), "pong") {
		t.Fatalf("bad markdown save: %v %s", err, md)
	}
	if info, _ := os.Stat(mdPath); info.Mode().Perm() != 0o600 {
		t.Fatalf("saved file mode = %v, want 0600", info.Mode().Perm())
	}
	for _, want := range []string{"history is empty", "requires a file path", "directory does not exist"} {
		if !strings.Contains(errb.String(), want) {
			t.Errorf("stderr missing %q: %s", want, errb.String())
		}
	}
}
