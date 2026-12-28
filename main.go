package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/fatih/color"
)

const version = "1.1.0"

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

	if *provider == "" {
		*provider = defaultProvider
	}
	if *timeout <= 0 {
		PrintErrorTo(stderr, "timeout must be greater than zero")
		return 2
	}

	params := Params{
		ApiKey:       strings.TrimSpace(*apiKey),
		Provider:     *provider,
		Url:          strings.TrimSpace(*endpoint),
		Model:        strings.TrimSpace(*model),
		SystemPrompt: strings.TrimSpace(*systemPrompt),
		Timeout:      *timeout,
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
		return emitResponse(stdout, stderr, input, params, *isQuiet)
	case piped:
		if pipedInput == "" {
			PrintErrorTo(stderr, "You need to provide some text")
			return 1
		}
		return emitResponse(stdout, stderr, pipedInput, params, *isQuiet)
	default:
		return interactive(stdin, stdout, stderr, params, *isQuiet)
	}
}

func emitResponse(stdout, stderr io.Writer, input string, params Params, quiet bool) int {
	text, err := GetResponse(input, params, quiet)
	if err != nil {
		PrintErrorTo(stderr, err.Error())
		return 1
	}
	fmt.Fprintln(stdout, text)
	return 0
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

	bold.Fprint(stdout, "Interactive mode started. Press Ctrl+C or type exit to quit.\n\n")
	scanner := bufio.NewScanner(stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for {
		blue.Fprint(stdout, "You> ")
		if !scanner.Scan() {
			break
		}
		input := strings.TrimSpace(scanner.Text())
		if input == "exit" || input == "quit" {
			bold.Fprintln(stdout, "Exiting...")
			return 0
		}
		if input == "" {
			continue
		}
		if code := emitResponse(stdout, stderr, input, params, quiet); code != 0 {
			// Keep the session open after a failed request.
			continue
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
	fmt.Fprintln(w, "  -h, --help          Show this help message")
	fmt.Fprintln(w, "  -v, --version       Show version")
	fmt.Fprintln(w, "  -q, --quiet         Quiet mode (no loading animation)")
	fmt.Fprintln(w, "  -key string         API key for Grok (or set AI_API_KEY / XAI_API_KEY)")
	fmt.Fprintln(w, "  -provider string    AI provider (default: grok, or set AI_PROVIDER)")
	fmt.Fprintln(w, "  -model string       Model name (default: grok-3, or set AI_MODEL)")
	fmt.Fprintln(w, "  -url string         Inference endpoint (or set AI_API_URL)")
	fmt.Fprintln(w, "  -system string      Optional system prompt (or set AI_SYSTEM_PROMPT)")
	fmt.Fprintln(w, "  -timeout duration   Request timeout (default: 60s)")
	fmt.Fprintln(w, "\nExamples:")
	fmt.Fprintln(w, `  tgrok "What is the capital of France?"`)
	fmt.Fprintln(w, `  echo "Explain gravity" | tgrok`)
	fmt.Fprintln(w, `  tgrok -q "Define AI"`)
	fmt.Fprintln(w, "\nFor API access, visit https://x.ai/api")
}
