package main

import (
	"bytes"
	"encoding/json"
	"fmt"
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
	if strings.TrimSpace(stdout.String()) != "tgrok "+version {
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

func TestTrimHistory(t *testing.T) {
	hist := []chatMessage{
		{Role: "user", Content: "u1"},
		{Role: "assistant", Content: "a1"},
		{Role: "user", Content: "u2"},
		{Role: "assistant", Content: "a2"},
		{Role: "user", Content: "u3"},
		{Role: "assistant", Content: "a3"},
	}

	if got := trimHistory(hist, 0); got != nil {
		t.Fatalf("expected nil for maxTurns=0, got %+v", got)
	}
	if got := trimHistory(hist, -1); got != nil {
		t.Fatalf("expected nil for negative maxTurns, got %+v", got)
	}
	got2 := trimHistory(hist, 2)
	if len(got2) != 4 || got2[0].Content != "u2" || got2[3].Content != "a3" {
		t.Fatalf("unexpected trimmed history for maxTurns=2: %+v", got2)
	}
	gotAll := trimHistory(hist, 5)
	if len(gotAll) != 6 || gotAll[0].Content != "u1" {
		t.Fatalf("unexpected trimmed history for maxTurns=5: %+v", gotAll)
	}
}

func TestInteractiveMultiTurnHistoryAndTruncation(t *testing.T) {
	var seenRequests []chatRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode request: %v", err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		seenRequests = append(seenRequests, req)
		reply := fmt.Sprintf("reply-%d", len(seenRequests))
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, reply)
	}))
	defer srv.Close()

	input := strings.NewReader("first question\nsecond question\nthird question\nexit\n")
	var stdout, stderr bytes.Buffer
	code := run([]string{
		"-q",
		"-key", "test-key",
		"-url", srv.URL,
		"-model", "grok-3",
		"-system", "Be concise.",
		"-max-history", "1",
	}, input, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr: %s)", code, stderr.String())
	}
	if len(seenRequests) != 3 {
		t.Fatalf("expected 3 API requests, got %d", len(seenRequests))
	}

	// Request 1: system + user("first question")
	if len(seenRequests[0].Messages) != 2 || seenRequests[0].Messages[0].Role != "system" || seenRequests[0].Messages[1].Content != "first question" {
		t.Fatalf("unexpected request 1 messages: %+v", seenRequests[0].Messages)
	}
	// Request 2: system + u1 + a1 + u2
	if len(seenRequests[1].Messages) != 4 || seenRequests[1].Messages[1].Content != "first question" || seenRequests[1].Messages[2].Content != "reply-1" || seenRequests[1].Messages[3].Content != "second question" {
		t.Fatalf("unexpected request 2 messages: %+v", seenRequests[1].Messages)
	}
	// Request 3 (max-history=1): system + u2 + a2 + u3 (u1/a1 truncated!)
	if len(seenRequests[2].Messages) != 4 || seenRequests[2].Messages[1].Content != "second question" || seenRequests[2].Messages[2].Content != "reply-2" || seenRequests[2].Messages[3].Content != "third question" {
		t.Fatalf("unexpected request 3 messages (truncation failed): %+v", seenRequests[2].Messages)
	}
}

func TestInteractiveSlashCommands(t *testing.T) {
	var seenRequests []chatRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req chatRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		seenRequests = append(seenRequests, req)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer srv.Close()

	script := strings.Join([]string{
		"/help",
		"/history",
		"/model grok-3-mini",
		"/system You are a security analyst.",
		"hello",
		"/history",
		"/clear",
		"/history",
		"/system clear",
		"/unknowncmd",
		"after-clear",
		"quit",
	}, "\n") + "\n"

	var stdout, stderr bytes.Buffer
	code := run([]string{"-q", "-key", "test-key", "-url", srv.URL}, strings.NewReader(script), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr: %s)", code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{
		"Interactive slash commands:",
		"Conversation history: 0 turn(s)",
		"Model set to: grok-3-mini",
		"System prompt updated.",
		"Conversation history: 1 turn(s)",
		"Conversation history cleared.",
		"System prompt cleared.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout missing %q\nfull stdout:\n%s", want, out)
		}
	}
	if !strings.Contains(stderr.String(), "unknown command") {
		t.Errorf("expected unknown command warning on stderr, got: %q", stderr.String())
	}
	if len(seenRequests) != 2 {
		t.Fatalf("expected 2 API calls (slash commands must not hit API), got %d", len(seenRequests))
	}
	if seenRequests[0].Model != "grok-3-mini" || len(seenRequests[0].Messages) != 2 || seenRequests[0].Messages[0].Content != "You are a security analyst." {
		t.Fatalf("unexpected first request after slash commands: %+v", seenRequests[0])
	}
	if len(seenRequests[1].Messages) != 1 || seenRequests[1].Messages[0].Content != "after-clear" {
		t.Fatalf("expected cleared history and cleared system prompt on second request, got: %+v", seenRequests[1].Messages)
	}
}

func TestJSONOutputSingleShotAndInteractive(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"choices":[{"message":{"content":"answer-%d"}}]}`, calls)
	}))
	defer srv.Close()

	// Single-shot -json
	var stdout, stderr bytes.Buffer
	code := run([]string{"-q", "-json", "-key", "test-key", "-url", srv.URL, "-model", "grok-3", "ping"}, strings.NewReader(""), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr: %s)", code, stderr.String())
	}
	var single jsonOutputPayload
	if err := json.Unmarshal(stdout.Bytes(), &single); err != nil {
		t.Fatalf("invalid single-shot JSON: %v (%q)", err, stdout.String())
	}
	if single.Model != "grok-3" || single.Response != "answer-1" || single.Turns != 1 {
		t.Fatalf("unexpected single-shot JSON payload: %+v", single)
	}

	// Interactive -json (2 turns)
	stdout.Reset()
	stderr.Reset()
	code = run([]string{"-q", "-json", "-key", "test-key", "-url", srv.URL, "-model", "grok-3"}, strings.NewReader("q1\nq2\nexit\n"), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr: %s)", code, stderr.String())
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 NDJSON lines in interactive -json mode, got %d: %q", len(lines), stdout.String())
	}
	var turn1, turn2 jsonOutputPayload
	if err := json.Unmarshal([]byte(lines[0]), &turn1); err != nil {
		t.Fatalf("invalid JSON line 1: %v", err)
	}
	if err := json.Unmarshal([]byte(lines[1]), &turn2); err != nil {
		t.Fatalf("invalid JSON line 2: %v", err)
	}
	if turn1.Turns != 1 || turn1.Response != "answer-2" || turn2.Turns != 2 || turn2.Response != "answer-3" {
		t.Fatalf("unexpected interactive JSON turns: %+v / %+v", turn1, turn2)
	}
}

func TestNegativeMaxHistoryRejected(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"-max-history", "-2", "hello"}, strings.NewReader(""), &stdout, &stderr)
	if code != 2 {
		t.Fatalf("expected exit code 2 for negative -max-history, got %d", code)
	}
}
