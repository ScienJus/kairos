//go:build darwin || linux

package cliadapter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ScienJus/kairos/internal/daemon"
	"github.com/ScienJus/kairos/internal/domain"
)

func TestMain(m *testing.M) {
	if os.Getenv("KAIROS_FAKE_CLAUDE") == "1" {
		helperClaude()
		os.Exit(0)
	}
	if os.Getenv("KAIROS_FAKE_CLI") == "1" {
		helperCLI()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// Execute real processes without involving a model or provider.
func helperCLI() {
	mode := os.Getenv("KAIROS_FAKE_MODE")
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		if version := os.Getenv("KAIROS_FAKE_VERSION"); version != "" {
			fmt.Println(version)
		} else if mode == "bad_version" {
			fmt.Println("codex-cli 0.1.0")
		} else {
			fmt.Println("codex-cli 0.146.0")
		}
		return
	}
	for _, arg := range os.Args[1:] {
		if arg == "--help" {
			if mode == "unsupported_options" {
				os.Exit(2)
			}
			return
		}
	}
	if len(os.Args) > 2 && os.Args[1] == "login" {
		if mode == "unauthenticated" {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "child" {
		for {
			time.Sleep(time.Hour)
		}
	}
	output := ""
	for i, arg := range os.Args {
		if arg == "--output-last-message" && i+1 < len(os.Args) {
			output = os.Args[i+1]
		}
	}
	if output == "" {
		os.Exit(3)
	}
	prompt, _ := io.ReadAll(os.Stdin)
	if mode == "review_loop" {
		if err := helperReviewLoop(prompt, output); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(6)
		}
		return
	}
	if mode == "mcp" {
		if err := helperMCP(prompt, output); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(6)
		}
		return
	}
	report := map[string]bool{
		"human_intervention_prompt": strings.Contains(string(prompt), "return human_intervention_required") && strings.Contains(string(prompt), "empty retry_prompt"),
		"identity_seen":             os.Getenv("KAIROS_DAEMON_TOKEN") != "",
		"other_secret_seen":         os.Getenv("UNRELATED_SECRET") != "" || os.Getenv("OPENAI_API_KEY") != "",
		"executor_seen":             os.Getenv(executorEnv) != "",
		"secret_in_args":            strings.Contains(strings.Join(os.Args, " "), os.Getenv(executorEnv)),
		"secret_in_prompt":          strings.Contains(string(prompt), os.Getenv(executorEnv)),
		"execution_prompt":          strings.Contains(string(prompt), "outcome.schema.json") && strings.Contains(string(prompt), "MCP server's credential-specific instructions"),
	}
	data, _ := json.Marshal(report)
	_ = os.WriteFile("report.json", data, 0600)
	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt)
	_ = os.WriteFile("started", []byte(fmt.Sprint(os.Getpid())), 0600)
	if mode == "tree" {
		child := exec.Command(os.Args[0], "child")
		child.Env = os.Environ()
		if child.Start() != nil {
			os.Exit(4)
		}
		_ = os.WriteFile("child.pid", []byte(fmt.Sprint(child.Process.Pid)), 0600)
		<-interrupt
		_ = child.Process.Kill()
		_ = child.Wait()
		return
	}
	if mode == "sleep" {
		<-interrupt
		return
	}
	if mode == "delayed_stop" {
		<-interrupt
		_ = os.WriteFile("stopping", nil, 0600)
		for {
			if _, err := os.Stat("allow-exit"); err == nil {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	if mode == "ignore_interrupt" {
		for {
			time.Sleep(time.Hour)
		}
	}
	if mode == "failure" {
		os.Exit(2)
	}
	if mode == "missing" {
		return
	}
	text := os.Getenv("KAIROS_FAKE_OUTCOME")
	if text == "" {
		text = `{"task":{"kind":"completed","result":"done"},"runtime_failure":null}`
	}
	if mode == "malformed" {
		text = "not JSON"
	}
	if mode == "oversized" {
		text = strings.Repeat("x", maxOutcomeBytes+1)
	}
	if os.WriteFile(output, []byte(text), 0600) != nil {
		os.Exit(5)
	}
}

func fixture(t *testing.T, mode string) (*Codex, daemon.StartRequest) {
	t.Helper()
	a, err := NewCodex(CodexOptions{Executable: os.Args[0], Home: t.TempDir(), Model: "test-model"})
	if err != nil {
		t.Fatal(err)
	}
	a.environment = append(a.environment, "KAIROS_FAKE_CLI=1", "KAIROS_FAKE_MODE="+mode, "GORACE=atexit_sleep_ms=0")
	r := daemon.StartRequest{Candidate: daemon.Candidate{Kind: daemon.TaskCandidate, WorkItemID: "work", TaskID: "task", Mode: domain.CoordinationModeBlackboard}, ClaimID: "claim", Attempt: 1, Workspace: t.TempDir(), CoreURL: "http://localhost:8080", MCPURL: "http://localhost:8080/mcp", ExecutorToken: daemon.NewSecret("krs_claim_" + strings.Repeat("A", 43))}
	return a, r
}

func observeEnd(t *testing.T, a daemon.Adapter, ref daemon.RunRef) daemon.RunObservation {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	for {
		observation, err := a.Observe(ctx, ref)
		if err != nil {
			t.Fatal(err)
		}
		if observation.State != daemon.RunRunning {
			return observation
		}
		select {
		case <-ctx.Done():
			_ = a.Stop(context.Background(), ref, daemon.StopRequested)
			t.Fatal("fake CLI did not end")
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func TestRealProcessOutcomesAndEnvironment(t *testing.T) {
	t.Setenv("KAIROS_DAEMON_TOKEN", "must-not-inherit")
	t.Setenv("UNRELATED_SECRET", "must-not-inherit")
	t.Setenv("OPENAI_API_KEY", "must-not-inherit")
	for _, mode := range []string{"success", "malformed", "oversized", "missing", "failure"} {
		t.Run(mode, func(t *testing.T) {
			a, r := fixture(t, mode)
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			if err := a.Probe(ctx); err != nil {
				t.Fatal(err)
			}
			ref, err := a.Start(ctx, r)
			if err != nil || ref.ID == "" {
				t.Fatalf("Start: %+v %v", ref, err)
			}
			observation := observeEnd(t, a, ref)
			want := daemon.RuntimeFailed
			if mode == "success" {
				want = daemon.OutcomeReady
			}
			if observation.State != want {
				t.Fatalf("outcome: %+v", observation)
			}
			if mode == "success" && (observation.Outcome == nil || observation.Outcome.Kind() != daemon.Completed) {
				t.Fatal("missing result")
			}
			data, err := os.ReadFile(filepath.Join(ref.ID, "report.json"))
			if err != nil {
				t.Fatal(err)
			}
			var report map[string]bool
			if json.Unmarshal(data, &report) != nil {
				t.Fatal("invalid report")
			}
			if report["identity_seen"] || report["other_secret_seen"] || report["secret_in_args"] || report["secret_in_prompt"] || !report["executor_seen"] || !report["execution_prompt"] {
				t.Fatalf("unsafe environment: %s", data)
			}
			if _, err := os.Stat(filepath.Join(ref.ID, ".agents")); !os.IsNotExist(err) {
				t.Fatal("Adapter must not install a separate skill")
			}
			for _, name := range []string{"outcome.json", "outcome.schema.json"} {
				info, err := os.Stat(filepath.Join(ref.ID, name))
				if err != nil {
					t.Fatal(err)
				}
				if info.Mode().Perm() != 0600 {
					t.Fatalf("file permissions: %s", name)
				}
			}
			if err = a.Stop(context.Background(), ref, daemon.StopRequested); err != nil {
				t.Fatal(err)
			}
			a.Forget(ref)
			if len(a.runs) != 0 {
				t.Fatal("terminal metadata leaked")
			}
			if _, err = os.Stat(ref.ID); err != nil {
				t.Fatal("Forget deleted workspace")
			}
		})
	}
}

func TestProbeAndStartFailures(t *testing.T) {
	for _, mode := range []string{"bad_version", "unauthenticated"} {
		a, _ := fixture(t, mode)
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		if a.Probe(ctx) == nil {
			t.Fatalf("Probe accepted %s", mode)
		}
		cancel()
		if len(a.runs) != 0 {
			t.Fatal("Probe created a run")
		}
	}
	a, r := fixture(t, "success")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if ref, err := a.Start(ctx, r); err == nil || ref.ID != "" {
		t.Fatalf("cancelled Start: %+v %v", ref, err)
	}
	r.ExecutorToken = daemon.NewSecret("identity-token")
	if ref, err := a.Start(context.Background(), r); err == nil || ref.ID != "" {
		t.Fatalf("invalid token Start: %+v %v", ref, err)
	}
	if len(a.runs) != 0 {
		t.Fatal("failed Start created a run")
	}
}

func TestProbeVersionAndOptionsCompatibility(t *testing.T) {
	for _, tc := range []struct {
		version string
		mode    string
		want    string
	}{
		{"codex-cli 0.145.9", "success", "Codex CLI 0.146.0 or newer is required"},
		{"codex-cli 0.146.0", "success", ""},
		{"codex-cli 0.146.1", "success", ""},
		{"codex-cli 0.147.0", "success", ""},
		{"codex-cli 0.153.4", "success", ""},
		{"codex-cli 1.0.0", "success", ""},
		{"codex-cli 0.153.4-beta", "success", ""},
		{"codex-cli 0.154.0-alpha.6.2", "success", ""},
		{"codex-cli 0.154.0-alpha.6.2+build.1", "success", ""},
		{"codex-cli 0.154.0-alpha-6", "success", ""},
		{"codex-cli 0.154.0-alpha.6-2", "success", ""},
		{"codex-cli 0.154.0+build-macos", "success", ""},
		{"codex-cli 0.154.0-alpha-6+build.macos-arm64", "success", ""},
		{"codex-cli 0.146.0+build.1", "success", ""},
		{"codex-cli 0.146.0+build-macos", "success", ""},
		{"codex-cli 0.146.0-alpha.1", "success", "Codex CLI 0.146.0 or newer is required"},
		{"codex-cli 0.146.0-alpha-6", "success", "Codex CLI 0.146.0 or newer is required"},
		{"codex-cli 0.146.1-alpha.1", "success", ""},
		{"codex-cli 0.154.0-alpha..1", "success", "Codex CLI 0.146.0 or newer is required"},
		{"codex-cli 0.154.0-alpha-6..2", "success", "Codex CLI 0.146.0 or newer is required"},
		{"codex-cli 0.154.0+build-macos..1", "success", "Codex CLI 0.146.0 or newer is required"},
		{"codex-cli 0.154.0-alpha.6.2", "unsupported_options", "Codex CLI does not support the required execution options"},
		{"codex-cli 0.154.0-alpha-6+build-macos", "unsupported_options", "Codex CLI does not support the required execution options"},
		{"codex-cli 0.153", "success", "Codex CLI 0.146.0 or newer is required"},
		{"codex-cli 0.153.18446744073709551616", "success", "Codex CLI 0.146.0 or newer is required"},
		{"codex-cli 0.153.4", "unsupported_options", "Codex CLI does not support the required execution options"},
	} {
		t.Run(tc.version+"/"+tc.mode, func(t *testing.T) {
			a, _ := fixture(t, tc.mode)
			a.environment = append(a.environment, "KAIROS_FAKE_VERSION="+tc.version)
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			err := a.Probe(ctx)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || err.Error() != tc.want {
				t.Fatalf("Probe error = %v, want %q", err, tc.want)
			}
			if len(a.runs) != 0 {
				t.Fatal("Probe created a run")
			}
		})
	}
}

func TestStopConfirmsExitAndPreservesIsolation(t *testing.T) {
	for _, mode := range []string{"sleep", "tree", "ignore_interrupt"} {
		t.Run(mode, func(t *testing.T) {
			a, r := fixture(t, mode)
			ref, err := a.Start(context.Background(), r)
			if err != nil {
				t.Fatal(err)
			}
			marker := "started"
			if mode == "tree" {
				marker = "child.pid"
			}
			deadline := time.Now().Add(4 * time.Second)
			for {
				if _, err = os.Stat(filepath.Join(ref.ID, marker)); err == nil {
					break
				}
				if time.Now().After(deadline) {
					_ = a.Stop(context.Background(), ref, daemon.StopRequested)
					t.Fatal("fake did not start")
				}
				time.Sleep(5 * time.Millisecond)
			}
			if err = a.Stop(context.Background(), ref, daemon.StopRequested); err != nil {
				t.Fatal(err)
			}
			observation := observeEnd(t, a, ref)
			if observation.State != daemon.RunStopped && observation.State != daemon.RunLost {
				t.Fatalf("Stop became a business result: %+v", observation)
			}
			if mode == "sleep" && observation.State != daemon.RunStopped {
				t.Fatal("root process not confirmed stopped")
			}
			if mode == "ignore_interrupt" && observation.State != daemon.RunLost {
				t.Fatal("forced shutdown must not confirm shell cleanup")
			}
			if err = a.Stop(context.Background(), ref, daemon.StopRequested); err != nil {
				t.Fatal(err)
			}
			r.Attempt++
			other, err := a.Start(context.Background(), r)
			if err != nil {
				t.Fatal(err)
			}
			if other.ID == ref.ID {
				t.Fatal("retry reused workspace")
			}
			_ = a.Stop(context.Background(), other, daemon.StopRequested)
			_ = observeEnd(t, a, other)
		})
	}
}

func TestRuntimeFailureAndCoordination(t *testing.T) {
	for _, system := range []bool{false, true} {
		a, r := fixture(t, "success")
		a.environment = append(a.environment, fmt.Sprintf(`KAIROS_FAKE_OUTCOME={"task":null,"runtime_failure":{"system":%t}}`, system))
		ref, err := a.Start(context.Background(), r)
		if err != nil {
			t.Fatal(err)
		}
		observation := observeEnd(t, a, ref)
		if observation.State != daemon.RuntimeFailed || observation.SystemFailure != system || observation.Outcome != nil {
			t.Fatalf("runtime envelope: %+v", observation)
		}
	}
	for _, kind := range []daemon.CandidateKind{daemon.EmptyBlackboard, daemon.BlackboardCompletion, daemon.WorkItemAcceptance} {
		a, r := fixture(t, "success")
		r.Candidate.Kind = kind
		r.Candidate.TaskID = ""
		a.environment = append(a.environment, `KAIROS_FAKE_OUTCOME={"coordination":{"kind":"candidate_declined"},"runtime_failure":null}`)
		ref, err := a.Start(context.Background(), r)
		if err != nil {
			t.Fatal(err)
		}
		if observation := observeEnd(t, a, ref); observation.State != daemon.OutcomeReady {
			t.Fatalf("kind %s: %+v", kind, observation)
		}
	}
}

func TestRuntimeFailureReason(t *testing.T) {
	_, request := fixture(t, "success")
	for _, tc := range []struct {
		name, reason string
		tooLong      bool
	}{
		{"legacy", "", false},
		{"diagnostic", "Chrome exited before page load; verify in a working browser.", false},
		{"boundary", strings.Repeat("a", 4096), false},
		{"beyond", strings.Repeat("a", 4097), true},
		{"multibyte boundary", strings.Repeat("界", 1365) + "a", false},
		{"multibyte beyond", strings.Repeat("界", 1365) + "ab", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "outcome.json")
			data, err := json.Marshal(map[string]any{"task": nil, "runtime_failure": runtimeFailure{System: true, Reason: tc.reason}})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			_, err = readOutcome(path, request.Candidate)
			var failure *runtimeFailure
			if tc.tooLong {
				if err == nil || err.Error() != "runtime failure reason exceeds 4096 UTF-8 bytes" || errors.As(err, &failure) {
					t.Fatalf("wanted reason limit error, got %v", err)
				}
			} else if !errors.As(err, &failure) || !failure.System || failure.Reason != tc.reason || err.Error() != "Harness reported runtime failure" {
				t.Fatalf("reason not retained privately: %v", err)
			}
		})
	}
}

func TestHumanInterventionAdapterOutcome(t *testing.T) {
	for _, mode := range []domain.CoordinationMode{domain.CoordinationModeWorkflow, domain.CoordinationModeBlackboard} {
		t.Run(string(mode), func(t *testing.T) {
			a, request := fixture(t, "success")
			request.Candidate.Mode = mode
			a.environment = append(a.environment, `KAIROS_FAKE_OUTCOME={"task":{"kind":"human_intervention_required","reason":"Human decision needed"},"runtime_failure":null}`)
			ref, err := a.Start(context.Background(), request)
			if err != nil {
				t.Fatal(err)
			}
			defer a.Forget(ref)
			observation := observeEnd(t, a, ref)
			if mode == domain.CoordinationModeWorkflow {
				if observation.State != daemon.OutcomeReady || observation.Outcome == nil || observation.Outcome.Kind() != daemon.HumanInterventionRequired {
					t.Fatalf("Workflow result: %+v", observation)
				}
			} else if observation.State != daemon.RuntimeFailed {
				t.Fatalf("Blackboard result: %+v", observation)
			}
			data, err := os.ReadFile(filepath.Join(ref.ID, "report.json"))
			if err != nil {
				t.Fatal(err)
			}
			var report map[string]bool
			if err := json.Unmarshal(data, &report); err != nil {
				t.Fatal(err)
			}
			if report["human_intervention_prompt"] != (mode == domain.CoordinationModeWorkflow) {
				t.Fatalf("mode %s prompt report: %s", mode, data)
			}
		})
	}
}
