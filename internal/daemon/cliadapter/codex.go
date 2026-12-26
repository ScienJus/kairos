package cliadapter

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/ScienJus/kairos/internal/daemon"
)

var cliVersion = regexp.MustCompile(`^codex-cli ([0-9]+)\.([0-9]+)\.([0-9]+)(-[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?\s*$`)

func supportedVersion(version string) bool {
	parts := cliVersion.FindStringSubmatch(version)
	if parts == nil {
		return false
	}
	var numbers [3]uint64
	for i := range numbers {
		n, err := strconv.ParseUint(parts[i+1], 10, 64)
		if err != nil {
			return false
		}
		numbers[i] = n
	}
	return numbers[0] > 0 || numbers[1] > 146 || (numbers[1] == 146 && (numbers[2] > 0 || parts[4] == ""))
}

// Share the behavioral flags between the no-model parser probe and real runs.
func executionArgs() []string {
	return []string{"--ask-for-approval", "never", "exec", "--ignore-user-config", "--ignore-rules", "--ephemeral", "--skip-git-repo-check", "--sandbox", "workspace-write", "--color", "never"}
}

type CodexOptions struct {
	Executable string
	// Home is a dedicated Codex authentication directory, not Daemon configuration.
	Home  string
	Model string
}

type Codex struct {
	*localAdapter
	options CodexOptions
}

func NewCodex(options CodexOptions) (*Codex, error) {
	if options.Executable == "" {
		options.Executable = "codex"
	}
	executable, err := exec.LookPath(options.Executable)
	if err != nil {
		return nil, errors.New("Codex executable not found")
	}
	executable, err = filepath.Abs(executable)
	if err != nil {
		return nil, errors.New("invalid Codex executable path")
	}
	if options.Home == "" || strings.TrimSpace(options.Model) == "" || strings.HasPrefix(options.Model, "-") {
		return nil, errors.New("Codex authentication home and model are required")
	}
	home, err := filepath.Abs(options.Home)
	if err != nil {
		return nil, errors.New("invalid Codex authentication home")
	}
	info, err := os.Stat(home)
	if err != nil || !info.IsDir() {
		return nil, errors.New("Codex authentication home must be an existing directory")
	}
	options.Executable, options.Home = executable, home
	adapter := &Codex{localAdapter: newLocalAdapter(), options: options}
	if value, ok := os.LookupEnv("HOME"); ok {
		adapter.environment = append(adapter.environment, "HOME="+value)
	}
	adapter.environment = append(adapter.environment, "CODEX_HOME="+home)
	if err := configureProcess(exec.Command(executable)); err != nil {
		return nil, err
	}
	return adapter, nil
}

func (a *Codex) probeCommand(ctx context.Context, args ...string) (string, error) {
	return a.probe(ctx, a.options.Executable, a.options.Home, args...)
}

// Probe checks the minimum version, required CLI flags and saved login without a model request.
func (a *Codex) Probe(ctx context.Context) error {
	version, err := a.probeCommand(ctx, "--version")
	if err != nil || !supportedVersion(version) {
		return errors.New("Codex CLI 0.146.0 or newer is required")
	}
	args := append(executionArgs(), "--model", a.options.Model, "--cd", a.options.Home,
		"--output-schema", "kairos-probe.schema.json", "--output-last-message", "kairos-probe.out",
		"-c", "sandbox_workspace_write.network_access=true", "--help")
	if _, err = a.probeCommand(ctx, args...); err != nil {
		return errors.New("Codex CLI does not support the required execution options")
	}
	if _, err = a.probeCommand(ctx, "login", "status"); err != nil {
		return errors.New("Codex login unavailable; authenticate the configured Codex home")
	}
	return ctx.Err()
}

func (a *Codex) Start(ctx context.Context, request daemon.StartRequest) (daemon.RunRef, error) {
	return a.start(ctx, request, a.options.Executable, a.prepare)
}

func (a *Codex) prepare(cmd *exec.Cmd, request daemon.StartRequest, schema []byte) (outcomeReader, error) {
	root := cmd.Dir
	if markerErr := os.WriteFile(filepath.Join(root, ".kairos-run"), nil, 0600); markerErr != nil {
		return nil, errors.New("cannot isolate Codex project root")
	}
	schemaPath := filepath.Join(root, "outcome.schema.json")
	outputPath := filepath.Join(root, "outcome.json")
	if err := os.WriteFile(schemaPath, schema, 0600); err != nil {
		return nil, errors.New("cannot write outcome schema")
	}
	if err := os.WriteFile(outputPath, nil, 0600); err != nil {
		return nil, errors.New("cannot prepare outcome file")
	}
	prompt := executionPrompt(request, "outcome.schema.json")
	prompt += "Managed Artifact bytes: GET " + strings.TrimRight(request.CoreURL, "/") + "/api/v1/artifacts/{id}/content using the Bearer credential from KAIROS_EXECUTOR_TOKEN. Never print or persist it, log headers, follow redirects with it, or send it to external Artifact hosts.\n"
	args := append(executionArgs(), "--model", a.options.Model, "--cd", root, "--output-schema", schemaPath, "--output-last-message", outputPath,
		"-c", "mcp_servers.kairos.url="+strconv.Quote(request.MCPURL), "-c", "mcp_servers.kairos.bearer_token_env_var="+strconv.Quote(executorEnv), "-c", "mcp_servers.kairos.required=true",
		"-c", "project_root_markers=[\".kairos-run\"]", "-c", "project_doc_max_bytes=0",
		"-c", "sandbox_workspace_write.network_access=true",
		"-c", "shell_environment_policy.experimental_use_profile=false", "-c", "shell_environment_policy.inherit=\"all\"", "-")
	cmd.Args = append(cmd.Args, args...)
	cmd.Stdin = strings.NewReader(prompt)
	return func(exitOK bool) (daemon.HarnessOutcome, error) {
		if !exitOK {
			return daemon.HarnessOutcome{}, errors.New("Codex exited unsuccessfully")
		}
		return readOutcome(outputPath, request.Candidate)
	}, nil
}

func readOutcome(path string, candidate daemon.Candidate) (daemon.HarnessOutcome, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxOutcomeBytes {
		return daemon.HarnessOutcome{}, errors.New("invalid outcome file")
	}
	file, err := openOutcome(path)
	if err != nil {
		return daemon.HarnessOutcome{}, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return daemon.HarnessOutcome{}, errors.New("outcome file changed")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxOutcomeBytes+1))
	if err != nil || len(data) > maxOutcomeBytes {
		return daemon.HarnessOutcome{}, errors.New("outcome exceeds limit")
	}
	return decodeOutcome(data, candidate)
}
