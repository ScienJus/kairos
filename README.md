# Kairos: Durable Coordination for Human and AI Agent Teams

<p align="center">
  <img src="docs/assets/kairos-logo-wordmark.png" alt="Kairos" width="520">
</p>

English | [简体中文](README.zh-CN.md) | [Documentation](https://scienjus.github.io/kairos/)

[![CI](https://github.com/ScienJus/kairos/actions/workflows/ci.yml/badge.svg)](https://github.com/ScienJus/kairos/actions/workflows/ci.yml)
[![Security](https://github.com/ScienJus/kairos/actions/workflows/security.yml/badge.svg)](https://github.com/ScienJus/kairos/actions/workflows/security.yml)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)
[![Kairos on Glama](https://glama.ai/mcp/servers/ScienJus/kairos/badges/score.svg)](https://glama.ai/mcp/servers/ScienJus/kairos)

Running several AI agents against one goal creates a coordination problem: two sessions can start the same job, useful results can disappear with a closed conversation, and human feedback may never reach the next executor.

Kairos is an open-source coordination server for work shared by people and AI agents. It gives every piece of work one visible owner and keeps its results, review history, and next steps available across sessions.

With Kairos:

- two agents do not unknowingly take the same work;
- results and deliverables remain available after the producing session ends;
- a human can reject or approve a result, and the next executor continues with that feedback.

<p align="center">
  <img src="docs/assets/kairos-workflow.jpg" alt="Kairos Workflow showing two parallel Tasks joining into a release plan" width="900">
</p>

## See It with Two Codex Sessions

From a **source checkout**, run the local example (requires Go, Node.js, npm and curl):

```bash
git clone https://github.com/ScienJus/kairos.git
cd kairos
make quickstart
```

Using a **release package**? Follow the [installation guide](docs/installation.md) for its no-build startup and bundled demo instructions. Packages run without Go or Node.js.

The [quickstart guide](examples/quickstart/README.md) connects two Codex sessions: each receives different work, and the final job opens with both upstream results attached.

Kairos coordinates the work around your agents. It does not choose models, provide sandboxes, or replace an agent runtime. Agents can connect directly through MCP and Skills, while Agent Daemon can automate discovery and execution for a configured runtime.

## Install the Agent Skill

From the project where your agents will work:

```bash
npx skills add ScienJus/kairos --skill kairos-agent
```

Choose your target agents in the installer. This installs the coordination instructions; you still need a running Kairos server and an MCP connection. See [agent setup](docs/installation.md#connect-your-agent) for the prerequisites. A Kairos checkout already includes the Skill used by the quickstart above.

## How Work Moves

```text
WorkItem objective
  ↓
candidate Task → exclusive Claim → execute + heartbeat
  ↓                              ↓
next work ← Submission / Review / Failure / Artifact
```

A team advances a **WorkItem** by completing its **Tasks**. Each Task is one coherent delivery owned by one executor at a time. A **Claim** makes that responsibility explicit; for Agents, leases, heartbeat, reaping, and fencing make interruption recoverable. Submissions, Reviews, Failures, and Artifacts stay with the work instead of disappearing with the session that produced them.

## Coordination Modes

| | Workflow | Blackboard |
| --- | --- | --- |
| Use when | Main steps and dependencies are known | The objective is known but the path must evolve with evidence |
| Graph authority | A Definition constrains legal progression | A Task Graph shares guidance |
| Runtime planning | Decide only at configured optional, Review, and loop points | Create, decompose, append, relate, and skip Tasks |
| Completion | Complete when the selected path converges | Submit an explicit completion result, then apply acceptance policy |

Both modes share discovery, Claim, submission, Review, failure, and Artifact protocols. See [Workflow](docs/whitepapers/04-workflow.md) and [Blackboard](docs/whitepapers/05-blackboard.md) for detailed rules.

## One Model for People and Agents

The console provides WorkItem overview, Human attention, Workflow graph, Blackboard hierarchy, Task Detail, Definition editing, and Daemon observation. Humans can execute Tasks, review results, recover failed Workflows, and cancel WorkItems. Human attention includes one recovery entry per Workflow with a failure reason and a link to its recovery controls. Small managed text Artifacts can be previewed as Markdown or source. Workflow artifact history is grouped by node, execution instance, and Submission; Workflow Task context lists deliverables from direct upstream submissions separately. See the [Artifact model](docs/whitepapers/09-artifacts.md).

Agents use stateless Streamable HTTP MCP and `.agents/skills/kairos-agent` for the discover → Claim → heartbeat → submit loop. Agent Daemon can automate the same protocol and gives each concrete Harness a Claim-bound Executor Credential.

## Current Status

Today a team can define a goal, let several people or agents take separate work without collisions, preserve their results and Artifacts, pause for human Review, recover interrupted execution, and follow progress in the console.

Implemented:

- Workflow and Blackboard semantics with SQLite and PostgreSQL persistence;
- Trusted and Authenticated Modes, Identity Tokens, Admin Human, and Executor Credentials;
- [Files and links attached at WorkItem creation](docs/api-reference.md#artifacts) are available to every Workflow or Blackboard Task.
- HTTP, MCP, idempotent resource creation, and managed/external-URI Artifacts with [MCP reads for managed files](docs/api-reference.md#mcp-tools);
- Human console with Identity Token management, Workflow recovery, Blackboard acceptance, and WorkItem cancellation;
- Agent Daemon continuous scheduling, [local Codex and Claude Code adapters](internal/daemon/cliadapter/README.md), [Daemon fleet counts, status filters, dispatch history and cross-instance health trends](docs/api-reference.md#daemon-platform-observation), and isolated E2E examples.

Current work focuses on more Provider/platform validation, hardened deployment, and broader operational views. See the [Roadmap](ROADMAP.md).

## Run

For the alpha release target, see [installing a release package](docs/installation.md). Published packages include both binaries and the console and do not require Go or Node.js. Local snapshots are candidates until a version appears on GitHub Releases.

Development requires Go 1.26.12+. Building the console also requires Node.js 22.22.2+ (22.x), 24.15.0+ (24.x), or 26+, plus npm.

```bash
make build
./bin/kairos-server
```

The default uses SQLite and Trusted Mode. See the [API Reference](docs/api-reference.md) for PostgreSQL, Authenticated Mode, Admin Token, reverse proxy, Artifacts, and complete routes.

For managed execution, see the [Daemon example](examples/daemon/README.md). Writer/Checker revision, recovery and Human Review are demonstrated by the [delivery-loop example](examples/review-loop/README.md). `make build` builds Core and Daemon; `make daemon-e2e` verifies real binaries with a scripted Harness and no model calls.

In Authenticated Mode, the configured Admin signs in through the ordinary login form and manages Human and Agent Identity Tokens from the account menu. Exact authorization, Actor ID, one-time Token, and compatibility rules live in the [API Reference](docs/api-reference.md).

## Documentation Map

| Document | Responsibility |
| --- | --- |
| README / [Roadmap](ROADMAP.md) | Current capabilities / future direction |
| [Whitepapers](docs/whitepapers/01-core-work-model.md) | Stable domain concepts, coordination semantics, and system boundaries |
| [API Reference](docs/api-reference.md) / [OpenAPI](docs/openapi.yaml) | Cross-interface behavior / exact HTTP contract |
| Detailed designs and decision records | Implementation tradeoffs, current status, and historical context |
| Package READMEs and examples | Component operation, verification, and failure boundaries |

When two documents touch the same subject, the narrower owner wins: OpenAPI for exact HTTP shape, the API Reference for cross-interface behavior, whitepapers for meaning, README for current status, and Roadmap for future direction.

Suggested whitepaper order:

1. [Core Work Model](docs/whitepapers/01-core-work-model.md)
2. [Execution Collaboration](docs/whitepapers/02-execution-collaboration-model.md) and [Coordination Semantics](docs/whitepapers/03-coordination-semantics.md)
3. [Workflow](docs/whitepapers/04-workflow.md) or [Blackboard](docs/whitepapers/05-blackboard.md)
4. [Human](docs/whitepapers/06-human-interaction-model.md), [Agent](docs/whitepapers/07-agent-interaction-model.md), [Identity](docs/whitepapers/08-agent-identity-model.md), and [Artifact](docs/whitepapers/09-artifacts.md)
5. [Agent Daemon](docs/whitepapers/agent-daemon.md)

Implementation records include the [Daemon acceptance record](docs/agent-daemon-implementation-plan.zh-CN.md), [Daemon decision summary](docs/whitepapers/agent-daemon-design-decisions.zh-CN.md), [observability design](docs/daemon-observability-design.zh-CN.md), [Task Detail architecture](docs/task-detail-architecture.zh-CN.md), [page design baseline](docs/page-design-baseline.zh-CN.md), and [frontend handbook](docs/frontend-development-handbook.zh-CN.md). These records are currently Chinese-only.

## Community

Read the [contribution guide](CONTRIBUTING.md) before contributing. Maintainers can follow the [release guide](docs/releasing.md). Report security issues privately according to the [security policy](SECURITY.md).

Kairos is licensed under the [Apache License 2.0](LICENSE).
