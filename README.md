[![CI](https://github.com/GulfOfAmerica/tgrok/actions/workflows/ci.yml/badge.svg)](https://github.com/GulfOfAmerica/tgrok/actions/workflows/ci.yml)

# tgrok

![Go](https://img.shields.io/badge/Go-1.21-blue)
![License](https://img.shields.io/badge/License-MIT-green)

## Overview

`tgrok` is a lightweight, terminal-based AI client for interacting with the Grok 3 API, designed for minimal resource usage. It supports command-line prompts, piped input, and a simple interactive mode, making it ideal for cybersecurity professionals and developers who need quick access to AI-driven insights. Developed under the MITRE-Cyber-Security-CVE-Database organization, `tgrok` is optimized for environments where low memory usage is critical, such as in vulnerability analysis workflows.

## Features

- **Lightweight**: Minimal dependencies and no heavy UI frameworks, ensuring low RAM usage.
- **Flexible Input**: Supports command-line prompts, piped input, and interactive mode.
- **Quiet Mode**: Optional flag to disable loading animations for scripting.
- **Error Handling**: Robust error messages for API, input, and network issues.
- **MIT License**: Open-source and free to use, modify, and distribute.

## Installation

### Prerequisites

- [Go](https://golang.org/dl/) 1.21 or later
- A valid Grok 3 API key (obtain from [xAI API](https://x.ai/api))

### Build from Source

1. Clone the repository:
   ```bash
   git clone https://github.com/GulfOfAmerica/tgrok.git
   cd tgrok
   ```

2. Install dependencies:
   ```bash
   go mod download
   ```

3. Build the binary:
   ```bash
   go build -o tgrok
   ```

4. (Optional) Install globally:
   ```bash
   sudo mv tgrok /usr/local/bin/
   ```

## Usage

### Command-Line Prompt
```bash
tgrok "What is the capital of France?"
```

### Piped Input
```bash
echo "Explain gravity" | tgrok
```

### Interactive Mode
```bash
tgrok
```
Enter prompts at the `You>` prompt, and press `Ctrl+C` or type `exit` to quit.

### Flags
- `-h, --help`: Show help message
- `-v, --version`: Show version (1.5.0)
- `-q, --quiet`: Disable loading animation
- `-key string`: Grok API key (or set `AI_API_KEY` or `XAI_API_KEY`)
- `-model string`: Model name (default: `grok-3`, or set `AI_MODEL`)
- `-url string`: Inference endpoint (or set `AI_API_URL`)
- `-timeout duration`: Request timeout (default: `60s`)
- `-retries int`: Retry transient failures (HTTP 429, 500, 502, 503, 504, or network errors) up to N times with exponential backoff, honoring `Retry-After` (default: `0`)
- `-config path`: JSON config file (default: `$TGROK_CONFIG`, else `$XDG_CONFIG_HOME/tgrok/config.json`, else `~/.config/tgrok/config.json`)
- `-provider string`: AI provider (default: grok, or set `AI_PROVIDER`)

### Example with Quiet Mode
```bash
tgrok -q "Define AI"
```

### Environment Variables
Set these for convenience:
```bash
export AI_API_KEY="your-api-key"
export AI_PROVIDER="grok"
```

## API Configuration

By default, `tgrok` calls the xAI chat completions endpoint (`https://api.x.ai/v1/chat/completions`) with a chat `messages` payload and reads the answer from `choices[0].message.content`. A legacy JSON body with a top-level `response` field is still accepted.

Override the endpoint with `-url` or `AI_API_URL`, and the model with `-model` or `AI_MODEL` (default `grok-3`). The API key can be passed with `-key` or set in `AI_API_KEY` or `XAI_API_KEY`.

Failed requests exit with a non-zero status and print the HTTP status plus the API error message when one is present.

## Interactive Mode & Slash Commands

When invoked without a prompt or piped stdin, `tgrok` starts a multi-turn interactive session that remembers previous turns (capped by `-max-history`, default `20`).

Available slash commands inside interactive mode:

- `/help` — Show available interactive commands
- `/clear` — Reset conversation history
- `/history` — Show the current turn count and history limit
- `/model <name>` — Switch the active model mid-session (or show current model)
- `/system <prompt>` — Set or update the system prompt (`/system clear` to unset)
- `/save <file> [--force]` — Save the conversation to a file (`.json` writes structured JSON, any other extension writes Markdown; file mode `0600`). An existing file is not overwritten unless `--force` (or `-f`) is given; paths may be quoted and a leading `~/` is expanded to your home directory
- `exit` / `quit` — Exit interactive mode

## Configuration File

`tgrok` reads an optional JSON config file. Settings precedence is: explicit flag, then environment variable, then config file, then built-in default. API keys are never read from the config file; use `-key`, `AI_API_KEY`, or `XAI_API_KEY`.

```json
{
  "model": "grok-3",
  "system_prompt": "Answer concisely.",
  "timeout": "45s",
  "max_history": 10,
  "retries": 2
}
```

Unknown keys, invalid values, extra data after the JSON object, or a missing file given explicitly with `-config` are reported as errors (exit code 2). A missing default config file is ignored. A UTF-8 byte-order mark at the start of the file is accepted.

```bash
tgrok -retries 3 "Summarize this log"
tgrok -config ./tgrok.json "Hello"
```

## JSON Output Mode

Pass `-json` for structured output suitable for scripting and pipelines:

```bash
tgrok -q -json "What is 2+2?"
# {"model":"grok-3","response":"4","turns":1}
```

## Development

```bash
go test -race -cover ./...
go vet ./...
gofmt -l .
```

## Contributing

Contributions are welcome! To contribute:
1. Fork the repository.
2. Create a feature branch (`git checkout -b feature/your-feature`).
3. Commit changes (`git commit -m "Add your feature"`).
4. Push to the branch (`git push origin feature/your-feature`).
5. Open a pull request.

Please ensure your changes keep `go test ./...`, `go vet ./...`, and `gofmt` clean.

## License

This project is licensed under the [MIT License](LICENSE.txt).

## Contact

For issues or questions, open an issue on the [GitHub repository](https://github.com/GulfOfAmerica/tgrok) or contact the MITRE-Cyber-Security-CVE-Database team.

## Acknowledgments

- Built with [Go](https://golang.org/) and [fatih/color](https://github.com/fatih/color).
- Inspired by the need for lightweight tools in cybersecurity workflows, aligned with MITRE’s mission to advance vulnerability management.[](https://github.com/MITRE-Cyber-Security-CVE-Database/mitre-cve-database)

---
Copyright © 2025 GulfOfAmerica
