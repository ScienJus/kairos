# Local CLI adapters

A Daemon on macOS or Linux can run a Dispatch with Codex or Claude Code. Select one adapter per process. Both use the same Claim lifecycle and outcome validation. Model execution is always explicit and can consume provider quota or modify the selected Kairos workload.

The [Daemon package guide](../README.md) owns scheduling and Dispatch semantics. The Daemon defaults to the non-running `unavailable` adapter. Set `KAIROS_DAEMON_TOKEN` securely for the Agent identity. Give each Daemon its own workspace root. When using a proxy, include local Core and gateway addresses in `NO_PROXY`.

## Claude Code

Use an installed Claude Code CLI that supports all required options. The installed-CLI regression was verified with 2.1.358 on macOS. Supply `ANTHROPIC_API_KEY` in the Daemon environment and select a model explicitly.

```sh
make daemon-build
./bin/kairos-daemon \
  --adapter claude \
  --core-url http://localhost:8080 \
  --claude-executable claude \
  --claude-model "$MODEL" \
  --workspace-root /absolute/path/claude-workspaces
```

Omit `ANTHROPIC_BASE_URL` for the default provider. Set it only for a trusted Anthropic Messages gateway that supports streaming and tool calls. The gateway receives the configured provider key and task data. Use HTTPS or loopback HTTP with no URL credentials, query or fragment. A Codex login alone cannot authenticate Claude Code. A gateway translating model requests is an external deployment choice.

Probe checks the executable identity and flags without invoking a model or providing credentials. It cannot verify key validity, quota or model access. Each attempt runs with its own private home, `--bare`, `--restricted`, strict MCP configuration, no interactive permission prompts and no saved session. Managed machine policies may still apply. Use a dedicated OS user for isolation.

Claude Code receives only the Claim-scoped Kairos MCP tools and structured output. It can inspect context, coordinate Blackboard work and upload Artifacts. Built-in file, shell and web tools are disabled. Managed Artifact downloads require a separate authenticated HTTP request. Assign tasks that require those bytes to a capable executor such as Codex. For example, a Claude Code writer can upload text and a Codex checker can verify the bytes in a later Workflow Task.

The adapter passes the Executor Token through an MCP header environment reference. It accepts only a successful JSON result containing `structured_output`. The stdout envelope is limited to 4 MiB and the outcome to 1 MiB. Free text never becomes a business result. The Daemon discards stderr and keeps stdout in memory. CLI caches or logs can contain sensitive data under the private run directory.

### Provider failures

When Claude Code returns a structured error result, the Daemon records only the numeric `api_error_status` (400–599) as `provider_status` and whether the failure is systemic. This also works on a nonzero exit. The CLI may retry a request internally before producing that result.

- HTTP 401 means the provider rejected the configured credentials. The Daemon releases the Claim without another attempt and pauses new Claims. Check the key and gateway settings, then restart the Daemon. A local CLI probe cannot validate a replacement key.
- HTTP 403 may be specific to the request. It and other provider errors follow the usual per-candidate runtime retry limits. Free-form messages cannot trigger an authentication pause.

## Codex

Use Codex CLI 0.146.0 or newer with the required execution options.

Use a dedicated authentication directory. Do not reuse the Daemon workspace or Kairos Identity Token storage.

```sh
install -d -m 700 /absolute/path/codex-auth
CODEX_HOME=/absolute/path/codex-auth codex login

make daemon-build
# Set KAIROS_DAEMON_TOKEN securely and choose a model explicitly.
./bin/kairos-daemon \
  --adapter codex \
  --core-url http://localhost:8080 \
  --codex-home /absolute/path/codex-auth \
  --codex-model "$MODEL" \
  --workspace-root /absolute/path/daemon-workspaces
```

`--codex-home` and `--codex-model` are required; `--codex-executable` selects the binary.

Probe checks:

- `codex --version` meets the minimum;
- `codex exec --help` exposes required flags;
- the selected `CODEX_HOME` has a valid local login.

Probe does not validate provider quota, model availability, network reachability, browser launch, or task fitness. Passing it is not a runtime compatibility guarantee.

### Codex execution boundary

Every Start creates a private `run-*` directory beneath the Dispatch workspace and writes a candidate-specific output schema. A short prompt supplies the execution identity and outcome convention; the scoped MCP server supplies work context and operations. No separate managed Skill is installed. Task context exposes exact Workflow `input_artifacts`, Blackboard `shared_artifacts`, and current Claim `staged_artifacts`; the WorkItem artifact collection remains history. Artifact metadata is separate from authenticated content downloads.

Codex runs non-interactively with:

- `workspace-write` sandboxing and network access;
- no approval prompts;
- ephemeral session history;
- a schema-constrained final output file;
- ignored user config, execpolicy rules, project instructions, profiles, providers, and hooks.

Machine-managed Codex policies still apply. This is not an operating-system isolation boundary: another process under the same user can read that user's accessible files. Run untrusted workloads in a dedicated user or container.

Directories use mode 0700 and files 0600. The child environment is allowlisted to required path, home, temporary, locale, certificate/proxy, `CODEX_HOME`, and `KAIROS_EXECUTOR_TOKEN` values. The ordinary Kairos Identity Token and unrelated environment secrets are not inherited.

The Executor Token is referenced by environment-variable name in generated MCP configuration. Its value is never placed in argv, prompts, generated config, or logs. Raw CLI stdout and stderr are discarded. Output must be a size-bounded regular file, not a symlink. Workspace files may still contain sensitive task data and remain available for operator inspection.

## Outcomes

The output envelope contains exactly one of the mode-specific `task` / `coordination` member or `runtime_failure`.

Business outcomes retain the Daemon's normal typed semantics. Infrastructure failures use:

```json
{"runtime_failure":{"system":false,"reason":"concise diagnostic"}}
```

`system: true` marks a Harness- or provider-wide problem; `false` affects only the candidate. The Adapter does not infer provider health from free-form messages. Missing, malformed, oversized, or invalid results and ordinary nonzero exits are runtime failures; signal termination is `lost`.

The optional diagnostic `reason` is limited to 4096 UTF-8 bytes and should contain the failed operation, observed error, and recovery step. Codex keeps it in a private outcome file. Neither adapter copies it to Core business state, Scheduler logs or returned errors. It must not contain credentials or raw tool output.

Browser capability is separate from CLI Probe. If Chrome cannot launch inside the sandbox, record that as missing validation; do not disable the sandbox or report an unperformed browser check as passing.

## Process cleanup

Start errors occur before process creation. Once `exec.Start` succeeds, Start returns a valid RunRef even if cancellation races with it.

Stop sends one SIGINT and lets the CLI clean up its own command sessions. If exit is not confirmed within two seconds, the Adapter attempts SIGKILL on the root process group and reports `lost`; it does not claim that detached processes were removed. After normal exit, remaining root-group helpers are killed and checked for up to two seconds.

No process-tree supervisor or cross-process reconnection is provided. Forced or abnormal termination can require operator cleanup. A Daemon crash loses the in-memory run registry; Core only reaps the unrenewed Claim.

`RunForgetter` removes terminal in-memory metadata once cleanup finishes. It never stops live processes or deletes workspace files, and repeated calls are safe.

## Verification

Package tests cover child processes, Probe failures, environment separation, atomic Start, cancellation, result validation, process-group stopping, and unique attempt directories. Integration tests use real Core HTTP/MCP and SQLite with simulated CLIs, including a handoff where Claude Code uses only MCP and Codex downloads the submitted Task input over HTTP. They do not call a live model.

The Claude Code regressions use a loopback provider and MCP server. They verify authorization, tool scope, structured output, and HTTP 401 and 403 handling without live provider credentials or paid model calls.

```sh
KAIROS_TEST_CLAUDE_EXECUTABLE=/absolute/path/claude \
  go test ./internal/daemon/cliadapter -run '^TestRealClaude' -count=1 -v
```

The Codex regression uses a loopback provider to verify ordinary command completion, graceful Stop, repeated Stop and forced termination.

```sh
KAIROS_TEST_CODEX_EXECUTABLE=/absolute/path/codex \
  go test ./internal/daemon/cliadapter \
  -run '^TestRealCodexShellLifecycle$' -count=1 -v
```

The [Writer/Checker revision-loop example](../../../examples/review-loop/README.md) runs two role-bound Daemons with managed Artifacts and Human Review; its binary regression cases also exercise Continue and crash recovery.

Live-model smoke testing is a separate operator action. Validate the exact CLI, model, platform, sandbox, and reviewed commit; one successful combination does not establish support for others.

## References

- [Claude Code headless execution](https://code.claude.com/docs/en/headless)
- [Claude Code CLI options](https://code.claude.com/docs/en/cli-reference)
- [Claude Code MCP configuration](https://code.claude.com/docs/en/mcp)
- [Codex non-interactive execution](https://learn.chatgpt.com/docs/non-interactive-mode)
- [Codex MCP configuration](https://learn.chatgpt.com/docs/extend/mcp?surface=cli)
- [Codex configuration reference](https://learn.chatgpt.com/docs/config-file/config-reference)
