# Changelog

All notable changes to tgrok are documented here.

## [Unreleased]

## [1.5.0] - 2026-12-28

### Added
- `/save` accepts `--force` (or `-f`) to overwrite an existing file, quoted paths containing spaces, and a leading `~/` expanded to the home directory.
- `-retries` now also honors `Retry-After` given as an HTTP-date (previously only delay-seconds were recognized), capped at 30s.
- `--help` and `/help` now list the `/save` command.

### Fixed
- A config file saved with a UTF-8 byte-order mark (BOM) failed with "invalid character"; the BOM is now ignored.
- A config file with extra data after the JSON object (for example two objects pasted together) was silently accepted; it is now reported as an error (exit code 2).
- Overwriting an existing file with `/save --force` now sets the file mode to `0600`, matching newly created saves.

### Behavior changes
- `/save <file>` no longer overwrites an existing file; it reports that the file exists and leaves it unchanged. Use `/save <file> --force` to overwrite.
- Config files containing more than one JSON value are now rejected with exit code 2.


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
