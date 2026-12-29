package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/fatih/color"
)

const version = "1.4.0"

var bold = color.New(color.Bold)
var blue = color.New(color.FgBlue)

// stderrWriter is the destination for the loading animation.
var stderrWriter io.Writer = os.Stderr

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("tgrok", flag.ContinueOnError)
	fs.SetOutput(stderr)

	provider := fs.String("provider", firstEnv("AI_PROVIDER"), "AI provider (default: grok)")
	apiKey := fs.String("key", firstEnv("AI_API_KEY", "XAI_API_KEY"), "API key for Grok (or set AI_API_KEY / XAI_API_KEY)")
	model := fs.String("model", firstEnv("AI_MODEL"), "Model name (default: grok-3, or set AI_MODEL)")
	endpoint := fs.String("url", firstEnv("AI_API_URL"), "Inference endpoint (default: https://api.x.ai/v1/chat/completions, or set AI_API_URL)")
	systemPrompt := fs.String("system", firstEnv("AI_SYSTEM_PROMPT"), "Optional system prompt (or set AI_SYSTEM_PROMPT)")
	timeout := fs.Duration("timeout", defaultTimeout, "Request timeout")
	maxHistory := fs.Int("max-history", defaultMaxHistory, "Maximum conversation turns to retain in interactive mode (0 disables history)")
	retries := fs.Int("retries", 0, "Retry transient failures (HTTP 429/5xx, network errors) up to this many times")
	configPath := fs.String("config", "", "JSON config file (default: $TGROK_CONFIG or ~/.config/tgrok/config.json)")
	jsonOut := fs.Bool("json", false, "Emit structured JSON output (model, response, turns)")
	isQuiet := fs.Bool("q", false, "Quiet mode (no loading animation)")
	isVersion := fs.Bool("v", false, "Show version")
	isHelp := fs.Bool("h", false, "Show help")
	fs.BoolVar(isQuiet, "quiet", false, "Quiet mode (no loading animation)")
	fs.BoolVar(isHelp, "help", false, "Show help")
	fs.BoolVar(isVersion, "version", false, "Show version")

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			showHelp(stdout)
			return 0
		}
		return 2
	}

	if *isVersion {
		fmt.Fprintf(stdout, "tgrok %s\n", version)
		return 0
	}
	if *isHelp {
		showHelp(stdout)
		return 0
	}

	setFlags := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { setFlags[f.Name] = true })

	cfgPath := strings.TrimSpace(*configPath)
	explicitCfg := cfgPath != ""
	if !explicitCfg {
		cfgPath = defaultConfigPath()
	}
	cfg, err := loadConfig(cfgPath, explicitCfg)
	if err != nil {
		PrintErrorTo(stderr, err.Error())
		return 2
	}
	// Precedence: explicit flag > environment variable > config file > built-in default.
	if !setFlags["provider"] && firstEnv("AI_PROVIDER") == "" && cfg.Provider != "" {
		*provider = cfg.Provider
	}
	if !setFlags["model"] && firstEnv("AI_MODEL") == "" && cfg.Model != "" {
		*model = cfg.Model
	}
	if !setFlags["url"] && firstEnv("AI_API_URL") == "" && cfg.URL != "" {
		*endpoint = cfg.URL
	}
	if !setFlags["system"] && firstEnv("AI_SYSTEM_PROMPT") == "" && cfg.SystemPrompt != "" {
		*systemPrompt = cfg.SystemPrompt
	}
	if !setFlags["timeout"] && cfg.Timeout != "" {
		d, err := time.ParseDuration(strings.TrimSpace(cfg.Timeout))
		if err != nil {
			PrintErrorTo(stderr, fmt.Sprintf("invalid config timeout %q: %v", cfg.Timeout, err))
			return 2
		}
		*timeout = d
	}
	if !setFlags["max-history"] && cfg.MaxHistory != nil {
		*maxHistory = *cfg.MaxHistory
	}
	if !setFlags["retries"] && cfg.Retries != nil {
		*retries = *cfg.Retries
	}

	if *provider == "" {
		*provider = defaultProvider
	}
	if *retries < 0 {
		PrintErrorTo(stderr, "retries must be zero or greater")
		return 2
	}
	if *timeout <= 0 {
		PrintErrorTo(stderr, "timeout must be greater than zero")
		return 2
	}
	if *maxHistory < 0 {
		PrintErrorTo(stderr, "max-history must be zero or greater")
		return 2
	}

	params := Params{
		ApiKey:       strings.TrimSpace(*apiKey),
		Provider:     *provider,
		Url:          strings.TrimSpace(*endpoint),
		Model:        strings.TrimSpace(*model),
		SystemPrompt: strings.TrimSpace(*systemPrompt),
		Timeout:      *timeout,
		MaxHistory:   *maxHistory,
		Retries:      *retries,
		JSONOutput:   *jsonOut,
	}
	if params.Url == "" {
		params.Url = defaultEndpoint
	}
	if params.Model == "" {
		params.Model = defaultModel
	}

	prompt := strings.TrimSpace(strings.Join(fs.Args(), " "))

	pipedInput, piped, err := readPipedInput(stdin)
	if err != nil {
		PrintErrorTo(stderr, fmt.Sprintf("Error reading standard input: %v", err))
		return 1
	}

	prevStderr := stderrWriter
	stderrWriter = stderr
	defer func() { stderrWriter = prevStderr }()

	switch {
	case prompt != "":
		input := prompt
		if pipedInput != "" {
			input += "\n\nContext:\n" + pipedInput
		}
		_, code := emitResponse(stdout, stderr, input, nil, 1, params, *isQuiet)
		return code
	case piped:
		if pipedInput == "" {
			PrintErrorTo(stderr, "You need to provide some text")
			return 1
		}
		_, code := emitResponse(stdout, stderr, pipedInput, nil, 1, params, *isQuiet)
		return code
	default:
		return interactive(stdin, stdout, stderr, params, *isQuiet)
	}
}

func writeFormattedResponse(stdout io.Writer, model, text string, turns int, asJSON bool) error {
	if asJSON {
		payload := jsonOutputPayload{
			Model:    model,
			Response: text,
			Turns:    turns,
		}
		data, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(stdout, string(data))
		return err
	}
	_, err := fmt.Fprintln(stdout, text)
	return err
}

func emitResponse(stdout, stderr io.Writer, input string, history []chatMessage, turns int, params Params, quiet bool) (string, int) {
	text, err := GetResponseWithHistory(input, history, params, quiet)
	if err != nil {
		PrintErrorTo(stderr, err.Error())
		return "", 1
	}
	if err := writeFormattedResponse(stdout, params.Model, text, turns, params.JSONOutput); err != nil {
		PrintErrorTo(stderr, fmt.Sprintf("Error formatting output: %v", err))
		return "", 1
	}
	return text, 0
}

func showInteractiveHelp(w io.Writer) {
	fmt.Fprintln(w, "Interactive slash commands:")
	fmt.Fprintln(w, "  /help               Show interactive commands")
	fmt.Fprintln(w, "  /clear              Clear conversation history")
	fmt.Fprintln(w, "  /history            Show current conversation turn count")
	fmt.Fprintln(w, "  /model [name]       Show or change the active model")
	fmt.Fprintln(w, "  /system [prompt]    Show or update the system prompt (/system clear to unset)")
	fmt.Fprintln(w, "  /save <file> [--force]  Save the conversation to a .json or .md file (--force overwrites)")
	fmt.Fprintln(w, "  exit | quit         Exit interactive mode")
}

// handleSlashCommand processes interactive slash commands. It returns true if input was handled.
func handleSlashCommand(input string, stdout, stderr io.Writer, params *Params, history *[]chatMessage) bool {
	if !strings.HasPrefix(input, "/") {
		return false
	}
	parts := strings.SplitN(strings.TrimSpace(input), " ", 2)
	cmd := strings.ToLower(parts[0])
	arg := ""
	if len(parts) > 1 {
		arg = strings.TrimSpace(parts[1])
	}

	switch cmd {
	case "/help":
		showInteractiveHelp(stdout)
	case "/clear":
		*history = nil
		fmt.Fprintln(stdout, "Conversation history cleared.")
	case "/history":
		turns := len(*history) / 2
		fmt.Fprintf(stdout, "Conversation history: %d turn(s) (max: %d)\n", turns, params.MaxHistory)
	case "/model":
		if arg == "" {
			fmt.Fprintf(stdout, "Current model: %s\n", params.Model)
		} else {
			params.Model = arg
			fmt.Fprintf(stdout, "Model set to: %s\n", params.Model)
		}
	case "/system":
		if arg == "" {
			if params.SystemPrompt == "" {
				fmt.Fprintln(stdout, "System prompt is not set.")
			} else {
				fmt.Fprintf(stdout, "Current system prompt: %s\n", params.SystemPrompt)
			}
		} else if strings.EqualFold(arg, "clear") {
			params.SystemPrompt = ""
			fmt.Fprintln(stdout, "System prompt cleared.")
		} else {
			params.SystemPrompt = arg
			fmt.Fprintf(stdout, "System prompt updated.\n")
		}
	case "/save":
		if err := saveConversation(arg, params.Model, *history); err != nil {
			PrintErrorTo(stderr, err.Error())
		} else {
			path, _, _ := parseSaveArgs(arg)
			fmt.Fprintf(stdout, "Conversation saved to %s\n", expandHome(path))
		}
	default:
		PrintErrorTo(stderr, fmt.Sprintf("unknown command %q (type /help for available commands)", cmd))
	}
	return true
}

func interactive(stdin io.Reader, stdout, stderr io.Writer, params Params, quiet bool) int {
	terminate := make(chan os.Signal, 1)
	done := make(chan struct{})
	signal.Notify(terminate, os.Interrupt, syscall.SIGTERM)
	defer func() {
		signal.Stop(terminate)
		close(done)
	}()
	go func() {
		select {
		case <-terminate:
			fmt.Fprintln(stdout)
			os.Exit(0)
		case <-done:
			return
		}
	}()

	if !params.JSONOutput {
		bold.Fprint(stdout, "Interactive mode started. Type /help for commands, or Ctrl+C / exit to quit.\n\n")
	}
	var history []chatMessage
	scanner := bufio.NewScanner(stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for {
		if !params.JSONOutput {
			blue.Fprint(stdout, "You> ")
		}
		if !scanner.Scan() {
			break
		}
		input := strings.TrimSpace(scanner.Text())
		if input == "exit" || input == "quit" {
			if !params.JSONOutput {
				bold.Fprintln(stdout, "Exiting...")
			}
			return 0
		}
		if input == "" {
			continue
		}
		if handleSlashCommand(input, stdout, stderr, &params, &history) {
			continue
		}
		turnCount := len(history)/2 + 1
		reply, code := emitResponse(stdout, stderr, input, history, turnCount, params, quiet)
		if code != 0 {
			// Keep the session open after a failed request without polluting history.
			continue
		}
		if params.MaxHistory > 0 {
			history = append(history,
				chatMessage{Role: "user", Content: input},
				chatMessage{Role: "assistant", Content: reply},
			)
			history = trimHistory(history, params.MaxHistory)
		}
	}
	if err := scanner.Err(); err != nil {
		PrintErrorTo(stderr, fmt.Sprintf("Error reading input: %v", err))
		return 1
	}
	return 0
}

func readPipedInput(stdin io.Reader) (string, bool, error) {
	file, isFile := stdin.(*os.File)
	if !isFile {
		return "", false, nil
	}
	stat, err := file.Stat()
	if err != nil {
		return "", false, err
	}
	if (stat.Mode() & os.ModeCharDevice) != 0 {
		return "", false, nil
	}

	scanner := bufio.NewScanner(stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var b strings.Builder
	for scanner.Scan() {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(scanner.Text())
	}
	if err := scanner.Err(); err != nil {
		return "", true, err
	}
	return strings.TrimSpace(b.String()), true, nil
}

func firstEnv(keys ...string) string {
	for _, key := range keys {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			return value
		}
	}
	return ""
}

func showHelp(w io.Writer) {
	fmt.Fprintln(w, "tgrok - Lightweight terminal AI client for Grok")
	fmt.Fprintln(w, "\nUsage:")
	fmt.Fprintln(w, "  tgrok [flags] [prompt]")
	fmt.Fprintln(w, "\nFlags:")
	fmt.Fprintln(w, "  -h, --help            Show this help message")
	fmt.Fprintln(w, "  -v, --version         Show version")
	fmt.Fprintln(w, "  -q, --quiet           Quiet mode (no loading animation)")
	fmt.Fprintln(w, "  -json                 Emit structured JSON output (model, response, turns)")
	fmt.Fprintln(w, "  -max-history int      Max conversation turns in interactive mode (default: 20, 0 disables)")
	fmt.Fprintln(w, "  -key string           API key for Grok (or set AI_API_KEY / XAI_API_KEY)")
	fmt.Fprintln(w, "  -provider string      AI provider (default: grok, or set AI_PROVIDER)")
	fmt.Fprintln(w, "  -model string         Model name (default: grok-3, or set AI_MODEL)")
	fmt.Fprintln(w, "  -url string           Inference endpoint (or set AI_API_URL)")
	fmt.Fprintln(w, "  -system string        Optional system prompt (or set AI_SYSTEM_PROMPT)")
	fmt.Fprintln(w, "  -timeout duration     Request timeout (default: 60s)")
	fmt.Fprintln(w, "  -retries int          Retry transient failures (429/5xx/network) up to N times (default: 0)")
	fmt.Fprintln(w, "  -config path          JSON config file (default: $TGROK_CONFIG or ~/.config/tgrok/config.json)")
	fmt.Fprintln(w, "\nInteractive Commands:")
	fmt.Fprintln(w, "  /help, /clear, /history, /model <name>, /system <prompt>, /save <file> [--force], exit")
	fmt.Fprintln(w, "\nExamples:")
	fmt.Fprintln(w, `  tgrok "What is the capital of France?"`)
	fmt.Fprintln(w, `  tgrok -q -json "Summarize CVE-2024-3094"`)
	fmt.Fprintln(w, `  echo "Explain gravity" | tgrok`)
	fmt.Fprintln(w, `  tgrok -max-history 10`)
	fmt.Fprintln(w, "\nFor API access, visit https://x.ai/api")
}
