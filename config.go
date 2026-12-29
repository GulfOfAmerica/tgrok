package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// fileConfig is the optional JSON configuration file. API keys are deliberately
// not read from the config file; pass them with -key or environment variables.
type fileConfig struct {
	Provider     string `json:"provider,omitempty"`
	Model        string `json:"model,omitempty"`
	URL          string `json:"url,omitempty"`
	SystemPrompt string `json:"system_prompt,omitempty"`
	Timeout      string `json:"timeout,omitempty"`
	MaxHistory   *int   `json:"max_history,omitempty"`
	Retries      *int   `json:"retries,omitempty"`
}

// defaultConfigPath returns $TGROK_CONFIG, else $XDG_CONFIG_HOME/tgrok/config.json,
// else ~/.config/tgrok/config.json. It returns "" if no location can be determined.
func defaultConfigPath() string {
	if p := strings.TrimSpace(os.Getenv("TGROK_CONFIG")); p != "" {
		return p
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "tgrok", "config.json")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".config", "tgrok", "config.json")
}

// loadConfig reads a config file. When explicit is false a missing file is not an error.
func loadConfig(path string, explicit bool) (fileConfig, error) {
	var cfg fileConfig
	if path == "" {
		return cfg, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && !explicit {
			return cfg, nil
		}
		return cfg, fmt.Errorf("cannot read config %s: %w", path, err)
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if len(bytes.TrimSpace(data)) == 0 {
		return cfg, nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return fileConfig{}, fmt.Errorf("invalid config %s: %w", path, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return fileConfig{}, fmt.Errorf("invalid config %s: unexpected data after the JSON object", path)
	}
	if cfg.MaxHistory != nil && *cfg.MaxHistory < 0 {
		return fileConfig{}, fmt.Errorf("invalid config %s: max_history must be zero or greater", path)
	}
	if cfg.Retries != nil && *cfg.Retries < 0 {
		return fileConfig{}, fmt.Errorf("invalid config %s: retries must be zero or greater", path)
	}
	return cfg, nil
}
