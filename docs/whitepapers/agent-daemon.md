# Kairos Agent Daemon

An Agent Daemon is a long-running process that acts on behalf of one Agent identity. It discovers candidates in Kairos Core, claims a Task or coordination work, starts a Harness through an Adapter, and sends the outcome to Core.

Core determines what work is available, who owns it, and whether an outcome takes effect. The Daemon manages local scheduling, supervises runs, and reconciles outcomes. The Harness performs the work within the permissions of its Claim.

## Architecture

```text
Kairos Core
  candidates / Claims / lifecycle / durable context
            ↑ Identity Token
Agent Daemon
  scheduling / dispatch tracking / heartbeats / reconciliation
            ↓ Executor Token
Adapter → Harness / Provider / process / workspace
```

Each Daemon instance uses one Agent identity and role and one Adapter configuration. Tasks and coordination work share a concurrency limit. Each Dispatch occupies one execution slot.

Core neither starts models nor manages workspaces. It does not infer Claim state from telemetry. Core enforces the rules for Tasks, Reviews, Failures, Workflow, and Blackboard.

## Dispatch and Claim

A Dispatch tracks one candidate from the claim request through reconciliation of the final outcome. The candidate type determines which Claim to request.

```text
Dispatch
├── Task Dispatch → Task Claim
└── Coordination Dispatch → Coordination Claim
      ├── empty_blackboard
      ├── blackboard_completion
      └── work_item_acceptance
```

If the claim response is lost, the Daemon uses the original `operation_id` to determine whether the Claim succeeded and avoid a duplicate Claim. Once the Claim succeeds, the Daemon renews the lease through an independent heartbeat during Harness startup, execution, retries, and finalization.

A Dispatch can make several attempts to run a Harness under the same Claim. On entering `finalizing`, the Daemon fixes the outcome it intends to submit. A lost response cannot change that outcome.

## Harness Permissions

The Daemon claims work with its Identity Token and generates a high-entropy Executor Token when requesting the Claim. Core stores only the hash of the Executor Token. The Harness receives only the Executor Token. Its permissions depend on the Claim, actor, WorkItem, and permission profile.

| Profile | Permitted operations |
| --- | --- |
| `task_executor` | Read context, original inputs, and submitted Artifacts within scope, create Task Artifacts, and perform permitted Blackboard planning operations |
| `coordination_executor` | Read context, original inputs, and submitted Artifacts within scope |

A Harness cannot directly submit a Task, report Task failure, release a Claim, or complete a WorkItem. The Daemon performs those operations with its Identity Token based on the outcome. Core rejects out-of-scope requests. The Executor Token expires as soon as the Claim ends or the WorkItem enters a terminal state.

## The Adapter Boundary

The Adapter starts and manages a specific Harness. Two Daemons can use different CLIs for successive Tasks in a Workflow. Task context, Submissions, and Artifacts carry the work between them without a shared CLI session or workspace.

All four Adapter methods must honor cancellation.

| Method | Contract |
| --- | --- |
| `Probe` | Check basic availability. A successful probe cannot guarantee that the next start will succeed. |
| `Start` | Return a valid `RunRef` on success. Return an error only after confirming that no run from this attempt remains active. |
| `Observe` | Return a snapshot of the run. A query error cannot establish that the run has ended. |
| `Stop` | Make an idempotent, best-effort stop request. The Daemon must still confirm termination through `Observe`. |

A `RunRef` contains no secrets and is used only within the current Daemon process. The Adapter can discard tracking records after a run ends. Discarding a record does not terminate the process.

## Harness Outcomes and Core Operations

The Daemon validates the outcome schema, coordination mode, and candidate kind before calling Core. Each Task outcome maps to a Core operation.

| Task outcome | Daemon action |
| --- | --- |
| `completed` | `submit_task` with the result and any applicable Artifact IDs, Review request, and Workflow progression decision |
| `decomposed` | `decompose_blackboard_task` (Blackboard only) |
| `retryable_failure` | `fail_task(action=retry)` |
| `human_intervention_required` | `fail_task(action=await_human)` (Workflow only) |
| `work_item_failure` | `fail_task(action=fail_work_item)` |
| `candidate_declined` | `release_claim` |

The candidate kind determines which coordination decisions are available.

| Coordination decision | Eligible candidates | Daemon action |
| --- | --- | --- |
| `create_task` | all three | `create_blackboard_task` |
| `submit_completion` | `empty_blackboard`, `blackboard_completion` | `submit_blackboard_completion` |
| `accept_completion` | `work_item_acceptance` | `accept_blackboard_completion` |
| `candidate_declined` | all three | `release_coordination_claim` |

Large logs, patches, and files belong in Artifacts. Provider authentication and quota errors, process crashes, invalid output, and Adapter failures are runtime failures. The Daemon does not use them to create a Submission or mark a Task or WorkItem as failed.

## Run State and Outcome Reconciliation

RunState describes a single Harness run and can be `starting`, `running`, `outcome_ready`, `runtime_failed`, `stopped`, or `lost`. DispatchState covers the whole Dispatch, including acquisition, execution, retries, and reconciliation.

```text
prepared → claimed → starting → running → finalizing → finished
                       ↑          │
                       └─ retry ──┘

starting / running / finalizing → stopping → finished | lost
```

After a successful Claim, a Dispatch releases its slot only when the Harness has ended or been marked `lost` and Core has confirmed that the Claim ended. A `lost` run may still be executing because the Daemon can no longer determine its state.

After a timeout, a 5xx response, or a missing heartbeat response, the Daemon retries within the lease safety window. If it cannot renew in time, it requests a stop and reconciles when Core becomes available. If Core confirms that the Claim ended, the fencing check failed, ownership changed, or the WorkItem was canceled, the Daemon immediately stops renewals and further business writes.

For example, Core may have stored a Submission and ended the Claim before the response was lost in transit. The Daemon checks the Claim end reason and the associated Submission, Failure, decomposition, or WorkItem history. It continues checking while the Claim's status is unknown. Once Core confirms the Claim ended, the Daemon still has to determine from the records whether the intended outcome took effect.

## Scheduling and Retries

The Daemon rotates between Task and coordination candidates. The order returned by `find_work` carries no global priority, and local rotation does not guarantee fairness across Daemons.

When an Adapter or provider failure affects multiple candidates, the Daemon pauses new Claims and calls `Probe` with bounded backoff to detect recovery.

For an individual candidate, the Daemon distinguishes generations by business state, plan, and result. It tracks failures and restrictions separately for each generation.

- Exhausting the run retries within a Claim puts the candidate in cooldown. Reaching the failure limit across Claims quarantines that generation and prevents further Claims by this Daemon.
- `candidate_declined` releases the Claim and immediately quarantines the current generation.
- When a change creates a new generation, the previous restrictions expire.
- When a health check succeeds, the Daemon resumes claiming work and retains cooldowns, failure counts, and quarantines.

These restrictions live only in the current Daemon's memory. Other Daemons can still claim the work.

## Shutdown and Crash Recovery

The Daemon keeps Dispatch state in memory and does not take over earlier runs after a restart. During graceful shutdown, it tries to stop known Harnesses and release Claims. After a crash, Core reclaims expired Claims and invalidates their Executor Tokens.

Lease expiry protects only Kairos state. Orphan processes may keep running, and workspaces and external side effects may persist. Each Dispatch should use an isolated workspace. Untrusted work needs additional isolation such as a separate OS user, cgroup, container, or Kubernetes Pod.

Recovery across processes also requires a durable Dispatch journal, independent runtime supervision, and an Adapter that can reattach to, observe, and stop a run. A `RunRef` alone is insufficient for safe recovery.

## Platform Observation

The Daemon reports instance snapshots and key events to Core with its Agent Identity Token. Delivery is best effort. Reporting failures do not affect scheduling, Claims, heartbeats, or outcome handling. Core records determine business state.

History can span processes for the same Agent. Connectivity and live load are per instance. Total capacity includes only instances still reporting. Runtime incidents and business failures are counted separately. For example, a Daemon that successfully reports a Task failure has delivered its outcome.

The [platform observability design (Chinese)](../daemon-observability-design.zh-CN.md) describes instance states, events, retention, and console behavior.

## Agent Daemon Invariants

- Core is the sole authority for candidate eligibility, Claim state, and final business outcomes.
- A Harness uses only short-lived credentials scoped to its Claim.
- Runtime failures cannot be recorded directly as business failures.
- A replacement run cannot start under the same Claim until the previous Harness run is confirmed to have ended.
- After claiming work, a Dispatch releases its slot only once the Harness has ended or been marked `lost` and Core has confirmed the Claim ended.
- Core enforces its business rules independently of telemetry, logs, and in-memory scheduling state.
