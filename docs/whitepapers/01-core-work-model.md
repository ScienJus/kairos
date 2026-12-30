# Kairos Core Work Model

A WorkItem represents a shared objective in Kairos. Tasks describe the work required to achieve that objective. Relations connect Tasks into a Task Graph.

Workflow and Blackboard use the graph in different ways. Both modes use the same records to track responsibility, submissions, reviews, and deliverables.

## Definition, WorkItem, and Task

### Definition

A Definition is a reusable, versioned collaboration template. It supplies a name, description, default guidance, and mode-specific configuration. Each WorkItem pins one version. Later revisions leave work in progress unchanged.

### WorkItem

A WorkItem records the objective, context, constraints, original inputs, and acceptance criteria for one collaboration. It uses one coordination mode (Workflow or Blackboard) and retains the Tasks, Relations, and execution history for that work.

A WorkItem has its own lifecycle. It can be open, awaiting acceptance, or in a terminal state. Kairos retains the execution history after the WorkItem ends.

Workflow results remain on Task Submissions and Artifacts. In Blackboard, a collaborator also submits a separate completion result for the WorkItem.

### Task

A Task defines a unit of work for one executor at a time. It records the objective, description, eligibility criteria, acceptance requirements, and current state.

In Blackboard mode, an executor can decompose a Task into child Tasks. The children's progress determines when the parent completes. The parent produces no Submission of its own.

## The Task Graph

In this WorkItem, Tasks A and B both have a Relation to Task C.

```text
WorkItem
├── Task A ──→ Task C
└── Task B ──↗
```

The coordination mode determines whether these Relations constrain the execution of Task C.

| Mode | Source of graph | Effect of a Relation | Changes during execution |
| --- | --- | --- | --- |
| Workflow | The pinned Definition version | Constrains the paths the workflow can follow | Kairos creates Task instances and records decisions under the fixed Definition |
| Blackboard | The collaborators' current plan | Suggests an order without blocking later work | Collaborators can add Tasks and Relations |

See [Coordination Semantics](03-coordination-semantics.md) for candidate and completion rules, and [Workflow](04-workflow.md) and [Blackboard](05-blackboard.md) for details of each mode.

## Records That Survive the Session

Kairos keeps the following records so that collaborators can trace the progress of a WorkItem.

- A **Claim** identifies the executor responsible for a unit of work and the period of responsibility.
- A **Submission** records a result delivered by an executor.
- A **Review** records a decision and feedback on one Submission.
- A **Failure** explains why an executor could not complete a Task.
- An **Artifact** represents a WorkItem input or Task deliverable as a managed file or external reference.
- An **Event** records one change in a WorkItem's ordered, append-only history.

These records belong to the WorkItem and its Tasks. A later executor can consult the history and continue the work after the original Agent session ends.

## Lifecycle Boundaries

- Task state must agree with the active Claim. Terminal Tasks cannot be modified.
- When a WorkItem enters a terminal state, all active Claims end. Its Tasks cannot change while the WorkItem remains terminal.
- Kairos records execution failure, human cancellation, and Task Review rejection separately.
- Retries and recovery never overwrite historical Claims, Submissions, Reviews, Failures, or Artifacts.
- Empty collection fields are encoded as `[]`. Only optional single values can be `null`.
