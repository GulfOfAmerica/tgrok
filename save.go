package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// parseSaveArgs splits the argument of /save into a path and a force flag.
// "--force" or "-f" may appear before or after the path; a path may be quoted
// with single or double quotes to keep spaces.
func parseSaveArgs(arg string) (path string, force bool, err error) {
	tokens, err := splitQuoted(arg)
	if err != nil {
		return "", false, err
	}
	var paths []string
	for _, t := range tokens {
		if t == "--force" || t == "-f" {
			force = true
			continue
		}
		paths = append(paths, t)
	}
	if len(paths) > 1 {
		return "", false, fmt.Errorf("/save takes a single file path (quote paths containing spaces)")
	}
	if len(paths) == 1 {
		path = paths[0]
	}
	return path, force, nil
}

// splitQuoted splits s on whitespace, honoring single and double quotes.
func splitQuoted(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	inToken := false
	var quote rune
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote = r
			inToken = true
		case r == ' ' || r == '\t':
			if inToken {
				out = append(out, cur.String())
				cur.Reset()
				inToken = false
			}
		default:
			cur.WriteRune(r)
			inToken = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("unterminated quote in path")
	}
	if inToken {
		out = append(out, cur.String())
	}
	return out, nil
}

// expandHome expands a leading "~/" to the user's home directory.
func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, strings.TrimPrefix(path[1:], "/"))
		}
	}
	return path
}

// saveConversation writes the conversation history to path. A .json extension
// writes {"model": ..., "messages": [...]}; any other extension writes Markdown.
// The file is created with mode 0600. An existing file is not overwritten
// unless force is true.
func saveConversation(arg, model string, history []chatMessage) error {
	path, force, err := parseSaveArgs(arg)
	if err != nil {
		return err
	}
	if path == "" {
		return fmt.Errorf("/save requires a file path, e.g. /save chat.md")
	}
	path = expandHome(path)
	if len(history) == 0 {
		return fmt.Errorf("nothing to save: conversation history is empty")
	}
	if dir := filepath.Dir(path); dir != "." {
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			return fmt.Errorf("cannot save to %s: directory does not exist", path)
		}
	}

	var data []byte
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
	flags := os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	if !force {
		flags |= os.O_EXCL
	}
	f, err := os.OpenFile(path, flags, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("%s already exists; use /save --force %s to overwrite it", path, path)
		}
		return fmt.Errorf("cannot write %s: %w", path, err)
	}
	if force {
		// WriteFile used to keep the existing mode; keep saved chats private.
		_ = f.Chmod(0o600)
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return fmt.Errorf("cannot write %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("cannot write %s: %w", path, err)
	}
	return nil
}
