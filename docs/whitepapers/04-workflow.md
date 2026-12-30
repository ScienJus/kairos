# Kairos Workflow Mode

Workflow is for work whose important steps and dependencies can be stated before execution begins. The Workflow Definition specifies the permitted paths and the conditions for starting each step.

## Workflow Definitions and Task Instances

A Workflow Definition contains Task Definitions, Relations, and initial nodes. A WorkItem pins the Definition ID and version at creation. Later revisions do not affect running WorkItems.

A Task Definition describes a node in the graph. Kairos creates a Task instance only when execution reaches that node. A loop can produce multiple instances of one node, each with its own Claims, Submissions, and Reviews.

A Relation may carry a concise `label` and `agent_guidance` to explain an existing choice. Guidance does not create additional conditional branches.

## Workflow Progression

On an acyclic path, parallel branches progress independently. At a join, Kairos waits for the corresponding predecessor instances to complete or be skipped. It then uses their decisions to determine whether to create the downstream Task.

For a loop, Kairos groups the outgoing edges of the current node according to the graph structure. The executor selects exactly one group.

- Each edge that stays in the loop forms its own **Continue Group**. Selecting that group keeps the target step.
- All edges leaving the loop form a single **Exit Group**. Selecting it keeps the required steps and lets the executor decide which optional steps to skip.

Every loop needs an exit. For example, an investigation node can start another investigation pass or exit toward publication. Each pass creates a new Task instance. A Definition can contain cycles, but the execution history links individual instances and remains a directed acyclic graph.

## Task Definitions

| Configuration | Meaning |
| --- | --- |
| `executor` | Allow a Human, an Agent, or either |
| `allowed_roles` | Restrict Agent roles only |
| `required` / `optional` | Required steps on a selected path must run. Optional steps may be skipped at configured decision points |
| Review policy | None, executor-decided, or mandatory human review |
| Artifact requirements | [Artifacts](09-artifacts.md) that must accompany a Submission |

Kairos limits the number of nodes and Relations in each Definition. Within a WorkItem, the Task instance limit applies separately to each node. See [OpenAPI](../openapi.yaml) for exact limits.

## When a Task Becomes a Candidate

A Task instance must meet all of the following conditions before it can be claimed.

```text
state = pending
+ no active Claim
+ WorkItem permits execution
+ executor kind and Agent role match
```

Workflow candidates are not filtered by Blackboard tags. When several Tasks qualify, a Human, Agent, or Agent Daemon may claim any one of them.

## Optional Steps and Review

When submitting a Task, the executor decides which eligible optional steps to skip. Kairos applies those decisions using the Relations in the Definition.

When several paths meet at an optional step, Kairos skips it only if every relevant branch requests a skip. A single decision to keep the step causes Kairos to create the Task.

For example, two analyses may each call for an optional verification step. If one analysis skips verification and the other requires it, verification proceeds.

Review applies to a specific Submission. If review is required, submission ends the current Claim and moves the Task to `in_review`. The result and progression decisions take effect only on approval. Rejection returns the Task to `pending` and requires a new Claim for the revision.

## Completion and Recovery

A WorkItem completes when the Tasks on the selected paths have completed or been skipped, all necessary decisions have taken effect, and no further Tasks need to be created. Submissions awaiting review do not advance the workflow.

A Human has two recovery options for a failed WorkItem or an open WorkItem with failed Tasks that have not been replaced.

- **Continue execution** preserves the WorkItem, successful branches, join progress, and Reviews. Kairos creates replacement instances for failed or interrupted Tasks.
- **Start over** creates a new WorkItem with the original goal and Definition version. It reuses the [original inputs](09-artifacts.md#workitem-inputs) and includes a length-limited failure summary and the instructions supplied for this recovery. Existing Submissions and Reviews remain on the source WorkItem.

New Tasks require new Claims. Ended Claims remain invalid. Neither operation supports restarting at an arbitrary node. See the [API Reference](../api-reference.md#workflow-recovery) for recovery conditions, instance limits, and conflict handling.

## Workflow Invariants

- A WorkItem remains pinned to one Definition version.
- Only Tasks allowed by the graph can be created and claimed.
- Executors can choose only among the options specified in the Definition.
- Progression and recovery never overwrite prior Task instances, Submissions, Reviews, or Failures.

See [runtime measurements](../workflow-runtime-performance.md) for the storage and query costs of graph expansion.
