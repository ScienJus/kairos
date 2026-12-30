# Kairos Blackboard Mode

Blackboard supports work with a defined objective and a plan that develops during execution. A WorkItem can start with no Tasks. People and Agents can add Tasks, decompose them, and record a suggested order of execution.

A collaborator submits the completion result for the WorkItem separately. The WorkItem can remain open after all its Tasks have ended.

## Plans and Versions

A Blackboard Definition supplies a description, Agent guidance, and suggested tags. The acceptance policy is set when the WorkItem is created. Collaborators build and extend the Task Graph within that WorkItem.

The server maintains a WorkItem version to track changes to the plan. When collaborators add different Tasks or Relations concurrently, the server can apply the changes in sequence. Changes to the state of an individual Task still use the Task version.

For creation operations that require an `operation_id`, a caller can retry with the same ID and parameters after a lost response without creating a duplicate resource.

## Changing the Plan

Collaborators can change the Task Graph in several ways.

- Create a top-level Task in the WorkItem.
- Decompose a claimed Task that has no Submissions, Reviews, or Failures.
- Add children while a parent Task is waiting for its children.
- Add advisory Relations between Tasks.
- Skip a pending, unclaimed Task that is no longer needed and record the reason.

Decomposition ends the parent Claim and moves the parent Task to `waiting_children`. The parent completes when all children have completed or been skipped. It produces no Submission of its own.

Tasks and Relations that a Harness creates with an Executor Credential become visible to collaborators once committed. They persist even if the executor later reports failure or releases the Claim.

## Relations and Candidates

A Relation suggests an order of execution. An executor can start a later Task while a predecessor remains unfinished. Existing Relations cannot be changed or removed. Collaborators record changes of plan by adding Tasks or Relations and explaining why they skip obsolete Tasks.

An ordinary Task must meet the following conditions to become a candidate.

```text
state = pending
+ no active Claim
+ WorkItem permits execution
+ executor kind, Agent role, and queried tags match
```

An `open` WorkItem produces a [coordination candidate](03-coordination-semantics.md) when the graph is empty or all Tasks have completed or been skipped. A WorkItem awaiting Agent acceptance produces an acceptance candidate. An Agent acquires a Coordination Claim before reading the full context and making a decision.

## Task Review

An executor can request human review at submission. A Human may also require review of a Task's next Submission in advance.

If review is required, submission ends the current Claim and moves the Task to `in_review`. Approval completes the Task. Rejection returns it to `pending`. Kairos retains every Submission, Review, and comment.

## WorkItem Completion and Acceptance

The WorkItem stays `open` when all Tasks have completed or been skipped. A collaborator can add follow-up Tasks or submit a completion result for the WorkItem.

For example, the findings of a completed investigation may call for a rollout check. A collaborator can add that Task without reopening the WorkItem.

Once a collaborator submits a completion result, Kairos applies the `acceptance_mode` policy.

| Mode | Result |
| --- | --- |
| `none` | Complete immediately |
| `agent` | Produce an Agent acceptance candidate |
| `human` | Enter Human acceptance |

Acceptance completes the WorkItem. While Agent acceptance is pending, the Agent holding the Coordination Claim or a Human can also create a new Task. Doing so withdraws the current completion proposal and returns the WorkItem to execution.

## Blackboard Invariants

- Plan changes never overwrite committed Tasks, Relations, Submissions, Reviews, or Artifacts.
- Relations remain advisory and never block subsequent Tasks.
- Agents must hold the corresponding Coordination Claim to plan on an empty graph, decide on completion, or perform acceptance.
- A WorkItem completes only after a collaborator submits an explicit result and the acceptance policy is satisfied.
