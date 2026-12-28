# Changelog

All notable changes to tgrok are documented here.

## [Unreleased]

## [1.4.0] - 2026-12-28

### Added
- Optional JSON config file (`-config`, `$TGROK_CONFIG`, or `~/.config/tgrok/config.json`) for `provider`, `model`, `url`, `system_prompt`, `timeout`, `max_history`, and `retries`. Precedence: flag > environment > config > default. API keys are not read from the file.
- `-retries N`: retries transient failures (HTTP 429/500/502/503/504 and non-timeout network errors) with exponential backoff, honoring `Retry-After`.
- Interactive `/save <file>` command that writes the conversation as JSON (`.json`) or Markdown, with mode 0600.
- `CHANGELOG.md`.

### Changed
- `-version` now reports `1.4.0`, matching the v1.4.0 release tag; README version text updated to match.

## [1.3.0]

- Multi-turn interactive history, slash commands, `-max-history`, and `-json` output mode.
