package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// saveConversation writes the conversation history to path. A .json extension
// writes {"model": ..., "messages": [...]}; any other extension writes Markdown.
// The file is created with mode 0600.
func saveConversation(path, model string, history []chatMessage) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("/save requires a file path, e.g. /save chat.md")
	}
	if len(history) == 0 {
		return fmt.Errorf("nothing to save: conversation history is empty")
	}
	if dir := filepath.Dir(path); dir != "." {
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			return fmt.Errorf("cannot save to %s: directory does not exist", path)
		}
	}

	var data []byte
	var err error
	if strings.EqualFold(filepath.Ext(path), ".json") {
		data, err = json.MarshalIndent(struct {
			Model    string        `json:"model"`
			Messages []chatMessage `json:"messages"`
		}{model, history}, "", "  ")
		if err != nil {
			return fmt.Errorf("cannot encode conversation: %w", err)
		}
		data = append(data, '\n')
	} else {
		var b strings.Builder
		fmt.Fprintf(&b, "# tgrok conversation (%s)\n", model)
		for _, m := range history {
			role := "Assistant"
			if m.Role == "user" {
				role = "You"
			}
			fmt.Fprintf(&b, "\n## %s\n\n%s\n", role, strings.TrimSpace(m.Content))
		}
		data = []byte(b.String())
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("cannot write %s: %w", path, err)
	}
	return nil
}
