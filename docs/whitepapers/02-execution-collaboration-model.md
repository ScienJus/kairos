# Kairos Execution Collaboration Model

A Task defines who is eligible to execute it. A Claim identifies who is currently responsible. Several executors may qualify for a Task, but at most one can hold it at a time.

Submissions, Reviews, Failures, and Artifacts persist beyond the execution session. They let subsequent executors see what was delivered and what remains to be done.

## The Execution Boundary

A Task should have a clear deliverable that one executor can produce independently.

```text
select Task → claim → execute → submit, report failure, or release
```

Work that requires parallel execution or different specialists can be divided into separate Tasks.

## Eligibility and Claims

The `executor` field specifies whether a Human, an Agent, or either may execute a Task. The `allowed_roles` field can further restrict Agent roles. Kairos creates a Claim when an eligible executor takes the Task.

- A Task has at most one active Claim.
- The executor must hold the current Claim to submit a result, report failure, or release the Task. Human management actions have their own authorization rules.
- The Claim ID acts as a fencing token. Once a Claim ends, its ID cannot authorize another submission, even if the same executor claims the Task again.

### Leases and Reclamation

Human Claims have no lease. Submission, failure, release, decomposition, or a human management action can end the Claim.

An Agent renews its lease by sending heartbeats. The `lease_until` timestamp is the earliest time Kairos Core can reclaim the Claim. The original executor can still renew or submit a result after that time until Core commits the reclamation. Core ends the old Claim and reopens the Task in one transaction. Another executor can then claim it.

## Submission, Review, and Failure

Each formal delivery creates an immutable Submission linked to the Claim that produced it. A revision creates a new Submission and preserves the original result.

When Review is required, submission ends the Claim and moves the Task to `in_review`. Approval completes the Task. Rejection returns it to `pending` and requires a new Claim for the revision.

When an executor reports failure, Kairos creates a Failure and ends the current Claim. The coordination mode and requested action determine whether to retry, wait for human intervention, or end the WorkItem. See the [Agent Interaction Model](07-agent-interaction-model.md) and [API Reference](../api-reference.md) for details.

## Shared Context

Kairos builds the execution context from WorkItem and Task records. It covers three kinds of information.

1. **Objectives and requirements** include the WorkItem goal, constraints, acceptance criteria, and Task description.
2. **Coordination** covers related Tasks, Relations, upstream results, and available decisions.
3. **Execution history** includes Claims, Submissions, Reviews, Failures, and relevant Artifacts.

The current Task context provides the upstream results and feedback the executor needs. Earlier records are available for further investigation.

## Ways to Claim a Task

| Participant | How the Task is claimed |
| --- | --- |
| Proactive Agent | The Agent discovers a matching candidate and creates a Claim |
| Human | A user claims an eligible Task in the console |
| Agent Daemon | The Daemon claims the Task with its bound Agent identity, then starts a Harness |

In all three cases, the Claim establishes responsibility and only its current holder can submit a result.

## Core, Daemon, and Harness Responsibilities

- **Kairos Core** checks eligibility, manages Claims and work state, and stores shared context.
- **Agent Daemon** schedules work, renews leases, manages the Harness, and submits and verifies results with Core.
- **Agent Harness** uses scoped credentials to perform the assigned work. It cannot claim other Tasks.
