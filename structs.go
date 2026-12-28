package main

import (
	"net/http"
	"time"
)

const (
	defaultEndpoint = "https://api.x.ai/v1/chat/completions"
	defaultModel    = "grok-3"
	defaultProvider = "grok"
	defaultTimeout  = 60 * time.Second
	maxResponseBody = 8 << 20
)

// Params holds API request parameters.
type Params struct {
	ApiKey       string
	Provider     string
	Url          string
	Model        string
	SystemPrompt string
	Timeout      time.Duration
	Client       *http.Client
}
