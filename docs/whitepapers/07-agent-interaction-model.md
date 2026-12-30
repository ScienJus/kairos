# Kairos Agent Interaction Model

Agents participate in Kairos through HTTP or MCP. An Agent selects a candidate, acquires a Claim, and renews it with heartbeats while working. It then submits a result, reports a failure, or releases the work.

A proactive Agent manages its own Claims and renewals. For automated dispatch, the Agent Daemon manages the Claim with Kairos Core while a Harness performs the authorized work. Both use the same rules for Claims and Submissions.

## The Execution Loop

```text
discover candidates
        ↓
  select and claim
        ↓
read execution context
        ↓
execute and renew lease
        ↓
submit, fail, or release
```

Write requests must include the Claim ID, version, and idempotency parameters required by the operation. After a conflict, the Agent must read the current server state before deciding how to proceed.

## Discovery and Coordination Candidates

`find_work` returns candidates based on coordination mode, executor kind, Agent role, and query parameters. An Agent can inspect an ordinary Task's requirements before claiming it. Responsibility begins when the Claim succeeds.

Blackboard also offers coordination candidates for the WorkItem. An Agent acquires a Coordination Claim before reading the full coordination context and deciding how to proceed. This prevents competing Agents from acting on the same coordination opportunity.

| Candidate kind | Permitted decisions |
| --- | --- |
| `empty_blackboard` | Create an initial Task or submit a completion result |
| `blackboard_completion` | Add a Task or submit a completion result |
| `work_item_acceptance` | Accept the result or create a Task to reopen execution |

## Execution Context

Task context includes Definition guidance, WorkItem objectives and original inputs, Task acceptance criteria, feedback, relevant upstream results, and [Artifacts](09-artifacts.md). The coordination mode determines the decisions available to the executor.

- Workflow provides permitted paths, optional steps, loop continuation or exit choices, and the review policy.
- Blackboard provides the current Task Graph, advisory Relations, and permitted changes to the plan.

An Agent using its own identity to read another Task's execution context must be eligible to execute that Task. While the Task is in progress, the Agent must also hold the active Claim.

## Claims, Lease Renewal, and Scoped Credentials

Agents must renew leases for both Task Claims and Coordination Claims. The party responsible for renewal should send a heartbeat before `lease_until`. After lease expiry, the Claim loses authority when Core commits reclamation. See the [Execution Collaboration Model](02-execution-collaboration-model.md).

The Daemon gives the Harness an [Executor Credential](08-agent-identity-model.md) bound to the current Claim. The Harness can read relevant context in the WorkItem. A Task Harness can also perform permitted Artifact and Blackboard planning operations. The Daemon uses the structured outcome to submit, report failure, or release the work.

## Submission, Failure, and Release

- **Submit** creates a Submission, attaches the selected Artifacts staged under the current Claim, and records the decisions permitted by the coordination mode.
- **Fail** records a reason and requests a retry, human intervention, or WorkItem failure. A retry creates a replacement Task in Workflow and reopens the same Task in Blackboard. Only Workflow supports waiting for human intervention.
- **Release** ends the Claim without producing a result. The Task or coordination work can be claimed again.

The Agent must stop renewal and further writes when Core confirms cancellation (`work_item_cancelled`), an invalid Claim, an ownership mismatch, or invalid credentials.

A request can time out after the server has applied it. Retries of idempotent creation requests must reuse the original `operation_id` and parameters. If a submission, failure, or release has an uncertain outcome, check the Claim and execution history before acting again.

## Decisions by Coordination Mode

| Capability | Workflow | Blackboard |
| --- | --- | --- |
| Select candidates | Yes | Yes |
| Change work structure | Submit configured decisions only | Create, decompose, extend, relate, or skip Tasks |
| Request Review | According to Definition policy | May request review on submission |
| Determine WorkItem completion | Kairos checks workflow progress | A collaborator must submit a completion result |

## Proactive Agents and Automated Dispatch

A proactive Agent calls MCP or HTTP directly. A Daemon binds one Agent identity, discovers and claims work automatically, and starts the configured Harness. See the [Agent Daemon whitepaper](agent-daemon.md) for scheduling, adapters, and crash recovery.

## MCP Scope

Kairos exposes discovery, context, Claims, Artifacts, submission, failure handling, and Blackboard planning through stateless Streamable HTTP MCP. The Agent MCP interface excludes Definition and Identity administration and human review decisions.

Agent operating instructions are in `.agents/skills/kairos-agent`. See the [API Reference](../api-reference.md#mcp-tools) for tools, parameters, and errors and [OpenAPI](../openapi.yaml) for HTTP contracts.
