# Kairos Human Interaction Model

People and Agents share the same WorkItems, Tasks, and Claims. A Human can execute Tasks, review results, accept completed work, recover a Workflow, or cancel a WorkItem.

Kairos checks eligibility, review permissions, and management permissions separately. Available actions depend on the actor's identity, the operation, and the current state of the work.

## Human Responsibilities

| Responsibility | Scope |
| --- | --- |
| Task execution | Claim an eligible Task, submit a result, release the Task, or report failure |
| Task review | Decide on a specific Submission and explain any requested revisions |
| Planning | Create, decompose, extend, or skip Blackboard Tasks |
| WorkItem completion and acceptance | Submit a Blackboard completion result or decide whether to accept it when human acceptance is required |
| Workflow recovery | Continue or start over after a Workflow failure |
| Cancellation | Record the reason and stop a WorkItem that permits cancellation |

## Work Requiring Human Attention

Kairos uses the current user's identity and the state of the work to identify Tasks the user can claim or already holds, Submissions awaiting review, WorkItems awaiting human acceptance, and Workflows that need recovery.

These items derive directly from WorkItem and Task records and have no independent queue or lifecycle. For example, several failed Tasks in one Workflow produce a single recovery item for that WorkItem. See the [API Reference](../api-reference.md#human-attention) for selection rules.

## Viewing and Executing Tasks

Task Detail gives authorized viewers the current executor, latest outcome, Artifacts, and history of Reviews and Failures. Execution Context also includes the materials and decisions needed to perform the Task. A Human must be eligible to execute the Task to read this context. While the Task is in progress, the Human must also hold the active Claim.

Clients use the `capabilities` returned by the server to display available actions. They cannot infer permissions from state, history, or actor IDs. If another executor claims a Task after the query, an attempt to claim it may conflict. The server checks permissions and state again on each request.

## Review, Acceptance, and Intervention

**Review** applies to one Task Submission. Approval completes the Task. Rejection reopens it, and the next executor can consult the original Submission and revision guidance.

**Acceptance** applies to the overall result of a Blackboard WorkItem. The person responsible for acceptance evaluates the result against the WorkItem objective and acceptance criteria. Even if all Task Reviews have passed, WorkItem acceptance may still be pending. See [Blackboard Mode](05-blackboard.md).

**Recovery and cancellation** apply to the entire WorkItem. A Human can continue a Workflow after failure, preserving completed work, or [start over](04-workflow.md#completion-and-recovery) in a new WorkItem. Cancellation ends active Claims and preserves prior execution history.

## History and Traceability

The workspace distinguishes ongoing work, past work, and items requiring human attention. The WorkItem records overall state and Task structure. Task Detail retains the history of Claims, Submissions, Reviews, and Failures. WorkItem events record the sequence of changes.

The console may summarize history. Workflow nodes without a Task instance cannot be marked as claimable. The console must use the WorkItem's recorded status and cannot infer it from Task counts.

Clients should confirm successful operations. On failure, they must distinguish conflicts, authorization failures, and network errors. They must retain unsubmitted input when a connection fails.

## Interaction Invariants

- Permission to view does not imply permission to execute.
- `capabilities` reflect the state at query time and cannot authorize a request.
- Humans and Agents share the same work state and lifecycle.
- Current work and history are presented separately, but history remains accessible.
- The server determines which actions are valid. Clients present those actions and convey the user's choice.
