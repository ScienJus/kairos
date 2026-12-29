package cliadapter

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ScienJus/kairos/internal/daemon"
)

type ClaudeOptions struct {
	Executable string
	Model      string
	APIKey     daemon.Secret
	// BaseURL optionally points to a trusted Anthropic Messages gateway.
	BaseURL string
}

type Claude struct {
	*localAdapter
	options    ClaudeOptions
	authFailed atomic.Bool
}

var errClaudeAuth = errors.New("Claude Code provider rejected credentials, check credentials and restart the Daemon")

func NewClaude(options ClaudeOptions) (*Claude, error) {
	if strings.TrimSpace(options.Model) == "" || strings.TrimSpace(options.Model) != options.Model || strings.HasPrefix(options.Model, "-") {
		return nil, errors.New("Claude Code model is required")
	}
	if strings.TrimSpace(options.APIKey.Reveal()) == "" {
		return nil, errors.New("Claude Code requires ANTHROPIC_API_KEY")
	}
	if options.BaseURL != "" {
		endpoint, err := url.Parse(options.BaseURL)
		if err != nil || endpoint.Hostname() == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.ForceQuery || strings.Contains(options.BaseURL, "#") ||
			(endpoint.Scheme != "https" && !(endpoint.Scheme == "http" && (endpoint.Hostname() == "localhost" || net.ParseIP(endpoint.Hostname()).IsLoopback()))) {
			return nil, errors.New("Claude Code gateway requires HTTPS or loopback HTTP without credentials, query or fragment")
		}
	}
	if options.Executable == "" {
		options.Executable = "claude"
	}
	executable, err := exec.LookPath(options.Executable)
	if err != nil {
		return nil, errors.New("Claude Code executable not found")
	}
	options.Executable, err = filepath.Abs(executable)
	if err != nil {
		return nil, errors.New("invalid Claude Code executable path")
	}
	if err := configureProcess(exec.Command(options.Executable)); err != nil {
		return nil, err
	}
	a := &Claude{localAdapter: newLocalAdapter(), options: options}
	a.environment = append(a.environment, "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "ENABLE_TOOL_SEARCH=false")
	return a, nil
}

// Only match flag declarations. Descriptions can also mention unsupported flags.
var claudeFlag = regexp.MustCompile(`(?m)^[ \t]*(?:-[a-zA-Z], )?(--[a-zA-Z-]+)(?:[ ,\t]|$)`)

// Probe checks local capabilities only. Do not send credentials or start a model.
func (a *Claude) Probe(ctx context.Context) error {
	if a.authFailed.Load() {
		return errClaudeAuth
	}
	version, err := a.probe(ctx, a.options.Executable, "/", "--version")
	if err != nil || !strings.HasSuffix(strings.TrimSpace(version), "(Claude Code)") {
		return errors.New("Claude Code CLI unavailable")
	}
	help, err := a.probe(ctx, a.options.Executable, "/", "--help")
	if err != nil {
		return errors.New("Claude Code CLI help unavailable")
	}
	available := make(map[string]bool)
	for _, m := range claudeFlag.FindAllStringSubmatch(help, -1) {
		available[m[1]] = true
	}
	for _, flag := range []string{"--bare", "--restricted", "--print", "--no-session-persistence", "--model", "--output-format", "--json-schema", "--strict-mcp-config", "--mcp-config", "--permission-mode", "--tools", "--allowedTools"} {
		if !available[flag] {
			return errors.New("Claude Code CLI lacks required option " + flag)
		}
	}
	return ctx.Err()
}

func (a *Claude) Start(ctx context.Context, request daemon.StartRequest) (daemon.RunRef, error) {
	if a.authFailed.Load() {
		return daemon.RunRef{}, &daemon.SystemError{Err: errClaudeAuth}
	}
	return a.start(ctx, request, a.options.Executable, a.prepare)
}

func (a *Claude) Observe(ctx context.Context, ref daemon.RunRef) (daemon.RunObservation, error) {
	obs, err := a.localAdapter.Observe(ctx, ref)
	if obs.ProviderStatus == http.StatusUnauthorized {
		// The key is fixed for this instance. Local CLI probes cannot verify recovery.
		a.authFailed.Store(true)
	}
	return obs, err
}

// The CLI expands the token reference in its MCP headers, so secrets stay out
// of argv, the prompt and generated files. Only the claim's MCP tools are enabled.
func (a *Claude) prepare(cmd *exec.Cmd, request daemon.StartRequest, schema []byte) (outcomeReader, error) {
	if strings.Contains(request.MCPURL, "${") {
		return nil, errors.New("MCP endpoint must not contain environment references")
	}
	config, err := json.Marshal(map[string]any{"mcpServers": map[string]any{"kairos": map[string]any{
		"type": "http", "url": request.MCPURL, "headers": map[string]string{"Authorization": "Bearer ${" + executorEnv + "}"},
	}}})
	if err != nil {
		return nil, errors.New("cannot prepare Claude Code MCP configuration")
	}
	cmd.Args = append(cmd.Args, "--bare", "--restricted", "--print", "--no-session-persistence",
		"--model", a.options.Model, "--output-format", "json", "--json-schema", string(schema),
		"--strict-mcp-config", "--mcp-config", string(config), "--permission-mode", "dontAsk",
		"--tools", "", "--allowedTools", "mcp__kairos__*")
	cmd.Env = append(cmd.Env, "HOME="+cmd.Dir, "ANTHROPIC_API_KEY="+a.options.APIKey.Reveal())
	if a.options.BaseURL != "" {
		cmd.Env = append(cmd.Env, "ANTHROPIC_BASE_URL="+a.options.BaseURL)
	}
	prompt := executionPrompt(request, "the supplied StructuredOutput schema")
	prompt += "Use the kairos MCP tools for context, read_artifact for managed work_item.inputs and submitted files and upload_artifact for delivery. Follow next_offset until null when reading a whole file. No shell or external downloads are available. If required data is inaccessible, report runtime_failure. Finish with StructuredOutput.\n"
	cmd.Stdin = strings.NewReader(prompt)
	output := &limitedBuffer{limit: maxClaudeResponseBytes + 1}
	cmd.Stdout = output
	cmd.WaitDelay = 2 * time.Second
	return func(exitOK bool) (daemon.HarnessOutcome, error) {
		return decodeClaudeResponse(output.data.Bytes(), request.Candidate, exitOK)
	}, nil
}

// Claude Code includes usage metadata and can duplicate the output as text.
// Never fall back to free text, including when the CLI exits successfully.
const maxClaudeResponseBytes = 4 * maxOutcomeBytes

func decodeClaudeResponse(data []byte, candidate daemon.Candidate, exitOK bool) (daemon.HarnessOutcome, error) {
	var response struct {
		Type           string          `json:"type"`
		Subtype        string          `json:"subtype"`
		IsError        *bool           `json:"is_error"`
		APIErrorStatus int             `json:"api_error_status"`
		Output         json.RawMessage `json:"structured_output"`
	}
	if len(data) > maxClaudeResponseBytes {
		return daemon.HarnessOutcome{}, errors.New("Claude Code response exceeds limit")
	}
	if json.Unmarshal(data, &response) != nil || response.Type != "result" || response.IsError == nil {
		return daemon.HarnessOutcome{}, errors.New("invalid Claude Code result")
	}
	if status := response.APIErrorStatus; *response.IsError && status >= 400 && status <= 599 {
		// 403 can be scoped to a particular request. Ignore free-form error text.
		return daemon.HarnessOutcome{}, &runtimeFailure{System: status == http.StatusUnauthorized, ProviderStatus: status}
	}
	if !exitOK || *response.IsError || response.Subtype != "success" || len(response.Output) == 0 {
		return daemon.HarnessOutcome{}, errors.New("invalid Claude Code result")
	}
	return decodeOutcome(response.Output, candidate)
}
