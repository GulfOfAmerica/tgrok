package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model    string        `json:"model"`
	Messages []chatMessage `json:"messages"`
	Stream   bool          `json:"stream"`
}

// trimHistory keeps at most maxTurns user/assistant pairs (2*maxTurns messages).
// A maxTurns of 0 discards all history.
func trimHistory(history []chatMessage, maxTurns int) []chatMessage {
	if maxTurns <= 0 || len(history) == 0 {
		return nil
	}
	maxMessages := maxTurns * 2
	if len(history) <= maxMessages {
		out := make([]chatMessage, len(history))
		copy(out, history)
		return out
	}
	out := make([]chatMessage, maxMessages)
	copy(out, history[len(history)-maxMessages:])
	return out
}

// GetResponse sends a single-turn input to the configured inference endpoint and returns the model text.
func GetResponse(input string, params Params, isQuiet bool) (string, error) {
	return GetResponseWithHistory(input, nil, params, isQuiet)
}

// GetResponseWithHistory sends input along with prior conversation turns to the configured inference endpoint.
func GetResponseWithHistory(input string, history []chatMessage, params Params, isQuiet bool) (string, error) {
	apiKey := strings.TrimSpace(params.ApiKey)
	if apiKey == "" {
		return "", fmt.Errorf("missing API key: pass -key or set AI_API_KEY or XAI_API_KEY")
	}
	if strings.ContainsAny(apiKey, "\r\n") {
		return "", fmt.Errorf("invalid API key: contains newline characters")
	}
	if strings.TrimSpace(input) == "" {
		return "", fmt.Errorf("prompt is empty")
	}
	provider := strings.ToLower(strings.TrimSpace(params.Provider))
	if provider == "" {
		provider = defaultProvider
	}
	if provider != defaultProvider {
		return "", fmt.Errorf("unsupported provider %q (supported: grok)", params.Provider)
	}

	endpoint := strings.TrimSpace(params.Url)
	if endpoint == "" {
		endpoint = defaultEndpoint
	}
	if err := validateEndpointURL(endpoint); err != nil {
		return "", err
	}
	model := strings.TrimSpace(params.Model)
	if model == "" {
		model = defaultModel
	}

	messages := make([]chatMessage, 0, len(history)+2)
	if sp := strings.TrimSpace(params.SystemPrompt); sp != "" {
		messages = append(messages, chatMessage{Role: "system", Content: sp})
	}
	messages = append(messages, history...)
	messages = append(messages, chatMessage{Role: "user", Content: input})

	payloadBytes, err := json.Marshal(chatRequest{
		Model:    model,
		Messages: messages,
		Stream:   false,
	})
	if err != nil {
		return "", fmt.Errorf("error marshaling payload: %w", err)
	}

	timeout := params.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payloadBytes))
	if err != nil {
		return "", fmt.Errorf("error creating request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)

	stop := startSpinner(isQuiet)
	client := params.Client
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	retries := params.Retries
	if retries < 0 {
		retries = 0
	}
	var resp *http.Response
	for attempt := 0; ; attempt++ {
		attemptReq := req
		if attempt > 0 {
			attemptReq = req.Clone(ctx)
			attemptReq.Body = io.NopCloser(bytes.NewReader(payloadBytes))
		}
		resp, err = client.Do(attemptReq)
		retryable := false
		if err != nil {
			retryable = ctx.Err() == nil && !isTimeoutError(err)
		} else if isRetryableStatus(resp.StatusCode) {
			retryable = true
		}
		if !retryable || attempt >= retries {
			break
		}
		delay := retryDelay(attempt, resp)
		if resp != nil {
			io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
			resp.Body.Close()
			resp = nil
		}
		select {
		case <-ctx.Done():
			stop()
			return "", fmt.Errorf("error sending request: %w", ctx.Err())
		case <-time.After(delay):
		}
	}
	stop()
	if err != nil {
		return "", fmt.Errorf("error sending request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBody+1))
	if err != nil {
		return "", fmt.Errorf("error reading response: %w", err)
	}
	if len(body) > maxResponseBody {
		return "", fmt.Errorf("response exceeded %d bytes", maxResponseBody)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("API request failed with status %d: %s", resp.StatusCode, parseErrMessage(body, ""))
	}
	return parseInferenceResponse(body)
}

func parseErrMessage(body []byte, fallback string) string {
	if msg := apiErrorMessage(body); msg != "" {
		return msg
	}
	if strings.TrimSpace(fallback) != "" {
		return strings.TrimSpace(fallback)
	}
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return "empty error response"
	}
	if len(trimmed) > 300 {
		return trimmed[:300]
	}
	return trimmed
}

func apiErrorMessage(body []byte) string {
	var envelope struct {
		Error json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil || len(envelope.Error) == 0 || string(envelope.Error) == "null" {
		return ""
	}
	var asString string
	if err := json.Unmarshal(envelope.Error, &asString); err == nil {
		return strings.TrimSpace(asString)
	}
	var asObject struct {
		Message string `json:"message"`
		Type    string `json:"type"`
		Code    string `json:"code"`
	}
	if err := json.Unmarshal(envelope.Error, &asObject); err == nil {
		if strings.TrimSpace(asObject.Message) != "" {
			return strings.TrimSpace(asObject.Message)
		}
		if strings.TrimSpace(asObject.Type) != "" {
			return strings.TrimSpace(asObject.Type)
		}
		if strings.TrimSpace(asObject.Code) != "" {
			return strings.TrimSpace(asObject.Code)
		}
	}
	return ""
}

func parseInferenceResponse(body []byte) (string, error) {
	if msg := apiErrorMessage(body); msg != "" {
		return "", fmt.Errorf("API error: %s", msg)
	}

	var raw struct {
		Response string `json:"response"`
		Choices  []struct {
			Text    string `json:"text"`
			Message struct {
				Content json.RawMessage `json:"content"`
				Refusal string          `json:"refusal"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return "", fmt.Errorf("error parsing response: %w", err)
	}

	if len(raw.Choices) > 0 {
		choice := raw.Choices[0]
		if text, ok := decodeContent(choice.Message.Content); ok {
			return text, nil
		}
		if strings.TrimSpace(choice.Text) != "" {
			return choice.Text, nil
		}
		if strings.TrimSpace(choice.Message.Refusal) != "" {
			return "", fmt.Errorf("model refused to answer: %s", strings.TrimSpace(choice.Message.Refusal))
		}
	}
	if strings.TrimSpace(raw.Response) != "" {
		return raw.Response, nil
	}
	return "", fmt.Errorf("invalid response format: expected choices[0].message.content")
}

func decodeContent(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", false
	}
	var asString string
	if err := json.Unmarshal(raw, &asString); err == nil {
		return asString, true
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parts); err == nil {
		var b strings.Builder
		for _, part := range parts {
			if part.Text == "" {
				continue
			}
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(part.Text)
		}
		if b.Len() > 0 {
			return b.String(), true
		}
	}
	return "", false
}

func startSpinner(quiet bool) func() {
	if quiet {
		return func() {}
	}
	done := make(chan struct{})
	finished := make(chan struct{})
	fmt.Fprint(stderrWriter, "Thinking")
	go func() {
		defer close(finished)
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				fmt.Fprint(stderrWriter, ".")
			}
		}
	}()
	return func() {
		close(done)
		<-finished
		fmt.Fprintln(stderrWriter)
	}
}

func validateEndpointURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid endpoint URL: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("invalid endpoint URL scheme %q (must be http or https)", parsed.Scheme)
	}
	if strings.TrimSpace(parsed.Host) == "" {
		return fmt.Errorf("invalid endpoint URL: missing host")
	}
	return nil
}

// isRetryableStatus reports whether an HTTP status is transient.
func isRetryableStatus(code int) bool {
	switch code {
	case http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusBadGateway,
		http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

func isTimeoutError(err error) bool {
	var ne interface{ Timeout() bool }
	if errors.As(err, &ne) {
		return ne.Timeout()
	}
	return false
}

// retryDelay returns exponential backoff (250ms, 500ms, 1s, ... capped at 5s),
// honoring a Retry-After header in seconds or as an HTTP-date when present,
// and at most 30s.
func retryDelay(attempt int, resp *http.Response) time.Duration {
	if resp != nil {
		if ra := strings.TrimSpace(resp.Header.Get("Retry-After")); ra != "" {
			if secs, err := strconv.Atoi(ra); err == nil && secs >= 0 {
				d := time.Duration(secs) * time.Second
				if d > 30*time.Second {
					d = 30 * time.Second
				}
				return d
			}
			if t, err := http.ParseTime(ra); err == nil {
				d := time.Until(t)
				if d < 0 {
					d = 0
				}
				if d > 30*time.Second {
					d = 30 * time.Second
				}
				return d
			}
		}
	}
	d := 250 * time.Millisecond << attempt
	if d > 5*time.Second {
		d = 5 * time.Second
	}
	return d
}
