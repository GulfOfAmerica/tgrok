package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestParseChatCompletion(t *testing.T) {
	body := []byte(`{"choices":[{"message":{"role":"assistant","content":"Paris"}}]}`)
	got, err := parseInferenceResponse(body)
	if err != nil {
		t.Fatal(err)
	}
	if got != "Paris" {
		t.Fatalf("got %q", got)
	}
}

func TestParseContentParts(t *testing.T) {
	body := []byte(`{"choices":[{"message":{"content":[{"type":"text","text":"hello"},{"type":"text","text":"world"}]}}]}`)
	got, err := parseInferenceResponse(body)
	if err != nil {
		t.Fatal(err)
	}
	if got != "hello\nworld" {
		t.Fatalf("got %q", got)
	}
}

func TestParseLegacyResponseField(t *testing.T) {
	got, err := parseInferenceResponse([]byte(`{"response":"legacy answer"}`))
	if err != nil {
		t.Fatal(err)
	}
	if got != "legacy answer" {
		t.Fatalf("got %q", got)
	}
}

func TestParseChoiceText(t *testing.T) {
	got, err := parseInferenceResponse([]byte(`{"choices":[{"text":"completion text"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if got != "completion text" {
		t.Fatalf("got %q", got)
	}
}

func TestParseAPIErrorObject(t *testing.T) {
	_, err := parseInferenceResponse([]byte(`{"error":{"message":"invalid api key","type":"auth"}}`))
	if err == nil || !strings.Contains(err.Error(), "invalid api key") {
		t.Fatalf("expected api error, got %v", err)
	}
}

func TestParseInvalidJSON(t *testing.T) {
	_, err := parseInferenceResponse([]byte(`not-json`))
	if err == nil {
		t.Fatal("expected parse error")
	}
}

func TestParseMissingContent(t *testing.T) {
	_, err := parseInferenceResponse([]byte(`{"choices":[]}`))
	if err == nil || !strings.Contains(err.Error(), "invalid response format") {
		t.Fatalf("expected invalid format, got %v", err)
	}
}

func TestGetResponseSendsChatCompletionsPayload(t *testing.T) {
	var gotAuth, gotType, gotMethod string
	var payload chatRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotType = r.Header.Get("Content-Type")
		gotMethod = r.Method
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer srv.Close()

	got, err := GetResponse("hello", Params{
		ApiKey: "test-key",
		Url:    srv.URL,
		Model:  "grok-3",
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	if got != "ok" {
		t.Fatalf("got %q", got)
	}
	if gotMethod != http.MethodPost {
		t.Fatalf("method %s", gotMethod)
	}
	if gotAuth != "Bearer test-key" {
		t.Fatalf("auth %q", gotAuth)
	}
	if gotType != "application/json" {
		t.Fatalf("content type %q", gotType)
	}
	if payload.Model != "grok-3" || payload.Stream {
		t.Fatalf("payload %+v", payload)
	}
	if len(payload.Messages) != 1 || payload.Messages[0].Role != "user" || payload.Messages[0].Content != "hello" {
		t.Fatalf("messages %+v", payload.Messages)
	}
}

func TestGetResponseHTTPErrorIncludesMessage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":{"message":"Incorrect API key"}}`)
	}))
	defer srv.Close()

	_, err := GetResponse("hello", Params{ApiKey: "bad", Url: srv.URL}, true)
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), "Incorrect API key") {
		t.Fatalf("got %v", err)
	}
}

func TestGetResponseMissingKey(t *testing.T) {
	_, err := GetResponse("hello", Params{Url: "http://127.0.0.1:1"}, true)
	if err == nil || !strings.Contains(err.Error(), "missing API key") {
		t.Fatalf("got %v", err)
	}
}

func TestGetResponseUnsupportedProvider(t *testing.T) {
	_, err := GetResponse("hello", Params{ApiKey: "k", Provider: "other"}, true)
	if err == nil || !strings.Contains(err.Error(), "unsupported provider") {
		t.Fatalf("got %v", err)
	}
}

func TestSpinnerStops(t *testing.T) {
	var buf bytes.Buffer
	prev := stderrWriter
	stderrWriter = &buf
	defer func() { stderrWriter = prev }()

	stop := startSpinner(false)
	time.Sleep(20 * time.Millisecond)
	stop()
	if !strings.Contains(buf.String(), "Thinking") {
		t.Fatalf("spinner output %q", buf.String())
	}
}

func TestRunVersionAndHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-v"}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("version exit %d", code)
	}
	if strings.TrimSpace(stdout.String()) != "tgrok 1.1.0" {
		t.Fatalf("version output %q", stdout.String())
	}

	stdout.Reset()
	if code := run([]string{"-h"}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("help exit %d", code)
	}
	if !strings.Contains(stdout.String(), "tgrok [flags]") {
		t.Fatalf("help output %q", stdout.String())
	}
	if strings.Contains(stdout.String(), "grok-light") {
		t.Fatal("help still says grok-light")
	}
}

func TestRunJoinsPromptArgsAndUsesServer(t *testing.T) {
	var payload chatRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&payload)
		io.WriteString(w, `{"choices":[{"message":{"content":"joined"}}]}`)
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	code := run([]string{"-q", "-key", "k", "-url", srv.URL, "What", "is", "up"}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit %d stderr %q", code, stderr.String())
	}
	if strings.TrimSpace(stdout.String()) != "joined" {
		t.Fatalf("stdout %q", stdout.String())
	}
	if len(payload.Messages) != 1 || payload.Messages[0].Content != "What is up" {
		t.Fatalf("prompt %+v", payload.Messages)
	}
}

func TestRunMissingKeyExitsNonzero(t *testing.T) {
	t.Setenv("AI_API_KEY", "")
	t.Setenv("XAI_API_KEY", "")
	var stdout, stderr bytes.Buffer
	code := run([]string{"-q", "hello"}, strings.NewReader(""), &stdout, &stderr)
	if code == 0 {
		t.Fatal("expected nonzero exit")
	}
	if !strings.Contains(stderr.String(), "missing API key") {
		t.Fatalf("stderr %q", stderr.String())
	}
}

func TestRunPipedInput(t *testing.T) {
	var payload chatRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&payload)
		io.WriteString(w, `{"choices":[{"message":{"content":"piped-ok"}}]}`)
	}))
	defer srv.Close()

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(w, "Explain gravity\n"); err != nil {
		t.Fatal(err)
	}
	w.Close()
	defer r.Close()

	var stdout, stderr bytes.Buffer
	code := run([]string{"-q", "-key", "k", "-url", srv.URL}, r, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit %d stderr %q", code, stderr.String())
	}
	if strings.TrimSpace(stdout.String()) != "piped-ok" {
		t.Fatalf("stdout %q", stdout.String())
	}
	if len(payload.Messages) != 1 || payload.Messages[0].Content != "Explain gravity" {
		t.Fatalf("prompt %+v", payload.Messages)
	}
}

func TestRunPromptPlusPipeAddsContext(t *testing.T) {
	var payload chatRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&payload)
		io.WriteString(w, `{"choices":[{"message":{"content":"ctx"}}]}`)
	}))
	defer srv.Close()

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(w, "context line"); err != nil {
		t.Fatal(err)
	}
	w.Close()
	defer r.Close()

	var stdout, stderr bytes.Buffer
	code := run([]string{"-q", "-key", "k", "-url", srv.URL, "Summarize"}, r, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit %d stderr %q", code, stderr.String())
	}
	want := "Summarize\n\nContext:\ncontext line"
	if len(payload.Messages) != 1 || payload.Messages[0].Content != want {
		t.Fatalf("prompt %q", payload.Messages[0].Content)
	}
}

func TestInteractiveExit(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run(nil, strings.NewReader("exit\n"), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit %d stderr %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Exiting...") {
		t.Fatalf("stdout %q", stdout.String())
	}
}

func TestGetResponseRejectsInvalidEndpointAndKey(t *testing.T) {
	if _, err := GetResponse("hi", Params{ApiKey: "k", Url: "file:///etc/passwd"}, true); err == nil {
		t.Fatal("expected error for file:// scheme")
	}
	if _, err := GetResponse("hi", Params{ApiKey: "k", Url: "http://"}, true); err == nil {
		t.Fatal("expected error for missing host")
	}
	if _, err := GetResponse("hi", Params{ApiKey: "bad\r\nkey", Url: "https://api.x.ai/v1/chat/completions"}, true); err == nil {
		t.Fatal("expected error for newline in API key")
	}
}

func TestGetResponseIncludesSystemPrompt(t *testing.T) {
	var received chatRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Errorf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer srv.Close()

	got, err := GetResponse("user msg", Params{
		ApiKey:       "test-key",
		Url:          srv.URL,
		SystemPrompt: "be concise",
		Client:       srv.Client(),
	}, true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "ok" {
		t.Fatalf("got %q, want %q", got, "ok")
	}
	if len(received.Messages) != 2 || received.Messages[0].Role != "system" || received.Messages[0].Content != "be concise" {
		t.Fatalf("unexpected messages: %+v", received.Messages)
	}
}

func TestParseModelRefusal(t *testing.T) {
	_, err := parseInferenceResponse([]byte(`{"choices":[{"message":{"content":null,"refusal":"policy"}}]}`))
	if err == nil || !strings.Contains(err.Error(), "policy") {
		t.Fatalf("expected refusal error, got %v", err)
	}
}

func TestRunSupportsLongQuietFlagAndRejectsInvalidTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"quiet-ok"}}]}`))
	}))
	defer srv.Close()

	var out, errBuf bytes.Buffer
	code := run([]string{"--quiet", "-key", "k", "-url", srv.URL, "hello"}, strings.NewReader(""), &out, &errBuf)
	if code != 0 || strings.TrimSpace(out.String()) != "quiet-ok" {
		t.Fatalf("code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	code = run([]string{"-timeout", "0s", "-key", "k", "hello"}, strings.NewReader(""), &out, &errBuf)
	if code != 2 {
		t.Fatalf("expected exit code 2 for zero timeout, got %d", code)
	}
}
