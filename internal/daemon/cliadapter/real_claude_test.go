//go:build darwin || linux

package cliadapter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ScienJus/kairos/internal/daemon"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Exercise real CLI option handling, environment expansion, MCP authorization
// and StructuredOutput without sending a prompt or token to a model provider.
func TestRealClaudeMCP(t *testing.T) {
	cli := os.Getenv("KAIROS_TEST_CLAUDE_EXECUTABLE")
	if cli == "" {
		t.Skip("set KAIROS_TEST_CLAUDE_EXECUTABLE for the local Claude Code regression")
	}
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	_, request := claudeFixture(t, "success")
	const key = "loopback-test-key"
	server := mcp.NewServer(&mcp.Implementation{Name: "kairos", Version: "1"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "get_task_context", Description: "Read current task."}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "context-was-read"}}}, nil, nil
	})
	endpoint := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		if r.Header.Get("Authorization") != "Bearer "+request.ExecutorToken.Reveal() || r.Header.Get("X-Api-Key") != "" {
			t.Error("wrong MCP credentials")
			return nil
		}
		return server
	}, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
	defer endpoint.Close()
	request.CoreURL, request.MCPURL = endpoint.URL, endpoint.URL+"/mcp"
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		text := string(body)
		if err != nil || r.URL.Path != "/v1/messages" || r.Header.Get("X-Api-Key") != key || strings.Contains(text, request.ExecutorToken.Reveal()) || strings.Contains(text, key) || r.Header.Get("Authorization") != "" {
			t.Error("unexpected provider request or credentials")
			w.WriteHeader(400)
			return
		}
		var req struct{ Tools []struct{ Name string } }
		if json.Unmarshal(body, &req) != nil || len(req.Tools) != 2 {
			t.Error("expected exactly the scoped MCP tool and StructuredOutput")
			w.WriteHeader(400)
			return
		}
		n := calls.Add(1)
		name, args := "mcp__kairos__get_task_context", `{}`
		if n == 2 && strings.Contains(text, "context-was-read") {
			name, args = "StructuredOutput", `{"task":{"kind":"completed","result":"verified","artifact_ids":[],"request_review":false,"transition":null,"children":[],"reason":"","retry_prompt":""},"runtime_failure":null}`
		} else if n != 1 {
			t.Error("expected authenticated MCP tool result")
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		send := func(kind, payload string) {
			fmt.Fprintf(w, "event: %s\ndata: {\"type\":%q%s}\n\n", kind, kind, payload)
		}
		send("message_start", fmt.Sprintf(`,"message":{"id":"msg_%d","type":"message","role":"assistant","model":"test","content":[],"stop_reason":null,"usage":{"input_tokens":1,"output_tokens":0}}`, n))
		send("content_block_start", fmt.Sprintf(`,"index":0,"content_block":{"type":"tool_use","id":"toolu_%d","name":%q,"input":{}}`, n, name))
		send("content_block_delta", fmt.Sprintf(`,"index":0,"delta":{"type":"input_json_delta","partial_json":%q}`, args))
		send("content_block_stop", `,"index":0`)
		send("message_delta", `,"delta":{"stop_reason":"tool_use","stop_sequence":null},"usage":{"output_tokens":10}`)
		send("message_stop", "")
	}))
	defer provider.Close()
	_, obs := runInstalledClaude(t, cli, key, provider.URL, request)
	if calls.Load() != 2 || obs.State != daemon.OutcomeReady || obs.Outcome.Task.Result != "verified" {
		t.Fatalf("Claude Code state %s after %d calls", obs.State, calls.Load())
	}
}

func TestRealClaudeProviderFailure(t *testing.T) {
	cli := os.Getenv("KAIROS_TEST_CLAUDE_EXECUTABLE")
	if cli == "" {
		t.Skip("set KAIROS_TEST_CLAUDE_EXECUTABLE for the local Claude Code regression")
	}
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	server := mcp.NewServer(&mcp.Implementation{Name: "kairos", Version: "1"}, nil)
	endpoint := httptest.NewServer(mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true}))
	defer endpoint.Close()
	for _, tc := range []struct {
		status int
		kind   string
	}{
		{http.StatusUnauthorized, "authentication_error"},
		{http.StatusForbidden, "permission_error"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			_, request := claudeFixture(t, "success")
			request.CoreURL, request.MCPURL = endpoint.URL, endpoint.URL+"/mcp"
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				// Avoid the CLI's own exponential retries in this regression.
				w.Header().Set("X-Should-Retry", "false")
				w.Header().Set("Retry-After", "0.1")
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				fmt.Fprintf(w, `{"type":"error","error":{"type":%q,"message":"private"}}`, tc.kind)
			}))
			defer provider.Close()
			a, obs := runInstalledClaude(t, cli, "loopback-test-key", provider.URL, request)
			auth := tc.status == http.StatusUnauthorized
			if obs.State != daemon.RuntimeFailed || obs.Outcome != nil || obs.ProviderStatus != tc.status || obs.SystemFailure != auth {
				t.Fatalf("unexpected provider failure: %+v", obs)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := a.Probe(ctx); (auth && !errors.Is(err, errClaudeAuth)) || (!auth && err != nil) {
				t.Fatalf("probe after status %d: %v", tc.status, err)
			}
		})
	}
}

func runInstalledClaude(t *testing.T, cli, key, baseURL string, request daemon.StartRequest) (*Claude, daemon.RunObservation) {
	t.Helper()
	a, err := NewClaude(ClaudeOptions{Executable: cli, Model: "test", APIKey: daemon.NewSecret(key), BaseURL: baseURL})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	if err := a.Probe(ctx); err != nil {
		t.Fatal(err)
	}
	ref, err := a.Start(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Forget(ref)
	defer a.Stop(context.Background(), ref, daemon.StopRequested)
	for {
		obs, err := a.Observe(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		if obs.State != daemon.RunRunning {
			return a, obs
		}
		time.Sleep(25 * time.Millisecond)
	}
}
