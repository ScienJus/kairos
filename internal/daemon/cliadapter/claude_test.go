//go:build darwin || linux

package cliadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ScienJus/kairos/internal/daemon"
)

const claudeFlags = "--bare --restricted --print --no-session-persistence --model --output-format --json-schema --strict-mcp-config --mcp-config --permission-mode --tools --allowedTools"

// Invoked as a separate process by TestMain. Reject unsafe launch settings
// before simulating any model or contacting the isolated Core.
func helperClaude() {
	mode := os.Getenv("KAIROS_FAKE_MODE")
	fail := func() { os.Exit(2) }
	for _, key := range []string{"KAIROS_DAEMON_TOKEN", "OPENAI_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CONFIG_DIR", "UNRELATED_SECRET"} {
		if os.Getenv(key) != "" {
			fail()
		}
	}
	key, token := os.Getenv("ANTHROPIC_API_KEY"), os.Getenv(executorEnv)
	if len(os.Args) == 2 {
		if key != "" || token != "" || os.Getenv("ANTHROPIC_BASE_URL") != "" {
			fail()
		}
		switch os.Args[1] {
		case "--version":
			if mode == "bad_version" {
				fmt.Println("wrong CLI")
			} else {
				fmt.Println("2.1.358 (Claude Code)")
			}
		case "--help":
			for _, flag := range strings.Fields(claudeFlags) {
				if mode == "old" && flag == "--restricted" {
					fmt.Println("  This version lacks --restricted")
					continue
				}
				fmt.Println("  " + flag + "   example option")
			}
		default:
			fail()
		}
		return
	}
	prompt, _ := io.ReadAll(os.Stdin)
	all := strings.Join(os.Args, " ") + string(prompt)
	if key != "fake-provider-key" || token == "" || strings.Contains(all, key) || strings.Contains(all, token) || os.Getenv("ANTHROPIC_BASE_URL") != "http://127.0.0.1:1234" {
		fail()
	}
	wd, err := os.Stat(".")
	home, homeErr := os.Stat(os.Getenv("HOME"))
	if err != nil || homeErr != nil || !os.SameFile(wd, home) || !strings.Contains(string(prompt), "StructuredOutput") {
		fail()
	}
	for _, flag := range strings.Fields(claudeFlags) {
		if !slices.Contains(os.Args, flag) {
			fail()
		}
	}
	value := func(flag string) string { return os.Args[slices.Index(os.Args, flag)+1] }
	if value("--tools") != "" || value("--permission-mode") != "dontAsk" || value("--allowedTools") != "mcp__kairos__*" || value("--model") != "test" || value("--output-format") != "json" || !json.Valid([]byte(value("--json-schema"))) || !strings.Contains(value("--mcp-config"), "${KAIROS_EXECUTOR_TOKEN}") {
		fail()
	}
	switch mode {
	case "mcp":
		if helperMCP(prompt, "") != nil {
			fail()
		}
	case "failure":
		fail()
	case "unauthorized", "forbidden":
		status := 401
		if mode == "forbidden" {
			status = 403
		}
		fmt.Printf(`{"type":"result","subtype":"success","is_error":true,"api_error_status":%d,"result":"fake-provider-key"}`, status)
		os.Exit(1)
	case "sleep":
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, os.Interrupt)
		if os.WriteFile("started", nil, 0600) != nil {
			fail()
		}
		<-stop
	case "oversized":
		fmt.Print(strings.Repeat(" ", maxClaudeResponseBytes+1))
		fallthrough
	default:
		fmt.Print(`{"type":"result","subtype":"success","is_error":false,"structured_output":{"task":{"kind":"completed","result":"done"},"runtime_failure":null}}`)
		if mode == "nonzero" {
			os.Exit(1)
		}
	}
}

func claudeFixture(t *testing.T, mode string) (*Claude, daemon.StartRequest) {
	t.Helper()
	_, request := fixture(t, "success")
	a, err := NewClaude(ClaudeOptions{Executable: os.Args[0], Model: "test", APIKey: daemon.NewSecret("fake-provider-key"), BaseURL: "http://127.0.0.1:1234"})
	if err != nil {
		t.Fatal(err)
	}
	a.environment = append(a.environment, "KAIROS_FAKE_CLAUDE=1", "KAIROS_FAKE_MODE="+mode, "GORACE=atexit_sleep_ms=0")
	return a, request
}

func TestClaudeProcess(t *testing.T) {
	for _, key := range []string{"KAIROS_DAEMON_TOKEN", "OPENAI_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CONFIG_DIR", "UNRELATED_SECRET", "ANTHROPIC_API_KEY", "ANTHROPIC_BASE_URL"} {
		t.Setenv(key, "must-not-inherit")
	}
	for _, mode := range []string{"success", "old", "bad_version", "failure", "nonzero", "sleep", "oversized"} {
		t.Run(mode, func(t *testing.T) {
			a, r := claudeFixture(t, mode)
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			err := a.Probe(ctx)
			if mode == "old" || mode == "bad_version" {
				if err == nil || (mode == "old" && !strings.Contains(err.Error(), "--restricted")) {
					t.Fatalf("Probe: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			ref, err := a.Start(ctx, r)
			if err != nil {
				t.Fatal(err)
			}
			defer a.Stop(context.Background(), ref, daemon.StopRequested)
			want := daemon.RuntimeFailed
			if mode == "success" {
				want = daemon.OutcomeReady
			}
			if mode == "sleep" {
				awaitBinary(t, 3*time.Second, func() bool { _, err := os.Stat(filepath.Join(ref.ID, "started")); return err == nil })
				if err := a.Stop(ctx, ref, daemon.StopRequested); err != nil {
					t.Fatal(err)
				}
				want = daemon.RunStopped
			}
			obs := observeEnd(t, a, ref)
			if obs.State != want || (want == daemon.OutcomeReady && obs.Outcome.Task.Result != "done") {
				t.Fatalf("unexpected observation %+v", obs)
			}
			a.Forget(ref)
		})
	}
}

func TestClaudeConfiguration(t *testing.T) {
	opts := ClaudeOptions{Executable: os.Args[0], Model: "test"}
	if _, err := NewClaude(opts); err == nil || !strings.Contains(err.Error(), "ANTHROPIC_API_KEY") {
		t.Fatalf("missing key: %v", err)
	}
	opts.APIKey = daemon.NewSecret("provider")
	for _, url := range []string{"http://example.org", "https://user:secret@example.org", "https://example.org/?secret", "https://example.org/#secret", "invalid"} {
		opts.BaseURL = url
		if _, err := NewClaude(opts); err == nil || !strings.Contains(err.Error(), "gateway") || strings.Contains(err.Error(), "secret") {
			t.Fatalf("unsafe gateway: %v", err)
		}
	}
	for _, url := range []string{"", "https://example.org/gateway", "http://localhost:123", "http://[::1]:8080"} {
		opts.BaseURL = url
		if _, err := NewClaude(opts); err != nil {
			t.Fatal(err)
		}
	}
	a, r := claudeFixture(t, "success")
	r.MCPURL = "https://example.org/${ANTHROPIC_API_KEY}"
	if _, err := a.Start(context.Background(), r); err == nil || !strings.Contains(err.Error(), "environment references") {
		t.Fatalf("MCP URL expansion: %v", err)
	}
}

func TestClaudeResponse(t *testing.T) {
	_, request := claudeFixture(t, "success")
	valid := `{"type":"result","subtype":"success","is_error":false,"structured_output":{"task":{"kind":"completed","result":"ok"}}}`
	for _, bad := range []string{
		"", valid + valid, strings.Replace(valid, "false", "true", 1), strings.Replace(valid, "success", "error_max_turns", 1),
		strings.Replace(valid, "structured_output", "result", 1), strings.Replace(valid, `"task"`, `"unexpected":true,"task"`, 1),
		strings.Replace(valid, `"task"`, `"runtime_failure":{"system":true},"task"`, 1), strings.Replace(valid, `"task"`, `"coordination"`, 1),
		strings.Replace(valid, `"is_error":false,`, "", 1),
	} {
		if _, err := decodeClaudeResponse([]byte(bad), request.Candidate, true); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
	for _, tc := range []struct {
		limit int
		inner bool
	}{{maxClaudeResponseBytes, false}, {maxOutcomeBytes, true}} {
		for _, extra := range []int{0, 1} {
			data := []byte(valid + strings.Repeat(" ", tc.limit+extra-len(valid)))
			if tc.inner {
				inner := `{"task":{"kind":"completed","result":"ok"}}`
				data = []byte(strings.Replace(valid, inner, "{"+strings.Repeat(" ", tc.limit+extra-len(inner))+inner[1:], 1))
			}
			_, err := decodeClaudeResponse(data, request.Candidate, true)
			want := ""
			if extra != 0 {
				want = "Claude Code response exceeds limit"
				if tc.inner {
					want = "outcome exceeds limit"
				}
			}
			if (err == nil && want != "") || (err != nil && err.Error() != want) {
				t.Fatalf("limit %d extra %d: %v, want %q", tc.limit, extra, err, want)
			}
		}
	}
	var out = limitedBuffer{limit: 4}
	_, _ = io.Copy(&out, io.LimitReader(bytes.NewReader([]byte("123456")), 6))
	if out.data.String() != "1234" {
		t.Fatal("output limit exceeded")
	}
}

func TestClaudeProviderStatus(t *testing.T) {
	_, r := claudeFixture(t, "success")
	for _, tc := range []struct {
		body   string
		status int
	}{
		{`{"type":"result","is_error":true,"api_error_status":401,"result":"private"}`, 401},
		{`{"type":"result","is_error":true,"api_error_status":403,"result":"private"}`, 403},
		{`{"type":"result","is_error":true,"api_error_status":429}`, 429},
		{`{"type":"result","is_error":true,"api_error_status":400}`, 400},
		{`{"type":"result","is_error":true,"api_error_status":599}`, 599},
		{`{"type":"result","is_error":true,"api_error_status":399}`, 0},
		{`{"type":"result","is_error":true,"api_error_status":600}`, 0},
		{`{"type":"result","is_error":true,"result":"private 401 unauthorized"}`, 0},
		{`{"type":"result","is_error":false,"api_error_status":401}`, 0},
		{`{"type":"result","is_error":true,"api_error_status":"401"}`, 0},
		{`{"type":"result","api_error_status":401}`, 0},
		{`{"type":"assistant","is_error":true,"api_error_status":401}`, 0},
		{`{"type":"result","subtype":"success","is_error":false,"structured_output":{"runtime_failure":{"system":true,"provider_status":401}}}`, 0},
	} {
		for _, ok := range []bool{true, false} {
			_, err := decodeClaudeResponse([]byte(tc.body), r.Candidate, ok)
			var failure *runtimeFailure
			classified := errors.As(err, &failure)
			if err == nil || strings.Contains(err.Error(), "private") || classified != (tc.status != 0) || (classified && (failure.ProviderStatus != tc.status || failure.System != (tc.status == 401))) {
				t.Fatalf("exitOK=%v body=%s: %v (%+v)", ok, tc.body, err, failure)
			}
		}
	}
}
