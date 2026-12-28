package main

import (
	"net/http"
	"time"
)

const (
	defaultEndpoint   = "https://api.x.ai/v1/chat/completions"
	defaultModel      = "grok-3"
	defaultProvider   = "grok"
	defaultTimeout    = 60 * time.Second
	defaultMaxHistory = 20
	maxResponseBody   = 8 << 20
)

// Params holds API request parameters.
type Params struct {
	ApiKey       string
	Provider     string
	Url          string
	Model        string
	SystemPrompt string
	Timeout      time.Duration
	MaxHistory   int
	Retries      int
	JSONOutput   bool
	Client       *http.Client
}

type jsonOutputPayload struct {
	Model    string `json:"model"`
	Response string `json:"response"`
	Turns    int    `json:"turns"`
}
