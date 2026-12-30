# Kairos Coordination Semantics

Workflow and Blackboard share a Task model. The coordination mode determines which constraints the Task Graph imposes on execution.

In Workflow, the graph defines the permitted paths. Kairos uses the Definition and prior results to create subsequent Tasks. In Blackboard, the graph describes the current plan. Collaborators can add Tasks as work proceeds, and Relations suggest an order of execution.

## The Shared Coordination Loop

```text
Task Graph and current context
              ↓
      discover candidates
              ↓
     select and claim work
              ↓
        submit a result
              ↓
   update graph or work state
```

Candidates describe work available at the time of the query. Listing a candidate does not reserve it, and list order carries no global priority. A Human, Agent, or Agent Daemon takes responsibility by selecting a candidate and successfully creating a Claim.

## How Workflow Produces Candidates

The pinned Workflow Definition determines which Task instances Kairos can create. Prerequisite completion, branch decisions, Review outcomes, and loop progress determine when it creates them.

An existing Task must be claimable and have no active Claim. The WorkItem must permit execution, and the executor type and Agent role must match the Task requirements.

Executors can choose only paths allowed by the Definition. See [Workflow Mode](04-workflow.md) for branches, optional steps, reviews, loops, and recovery.

## How Blackboard Produces Candidates

Blackboard selects candidates by Task and WorkItem state, executor eligibility, and any tags specified in the query. An unfinished predecessor does not block a subsequent Task.

For example, a Relation might connect “collect evidence” to “draft report.” If evidence collection is required in a Workflow, Kairos waits for it to finish before creating the drafting Task. In Blackboard, both Tasks can be open at the same time. The executor decides whether the evidence available is sufficient to begin drafting.

Kairos offers a **coordination candidate** for an open WorkItem when its graph is empty or all Tasks have completed or been skipped. A WorkItem awaiting Agent acceptance also produces a coordination candidate. An Agent acquires a Coordination Claim before reading the full context and deciding whether to create work, submit completion, or accept the result.

See [Blackboard Mode](05-blackboard.md) for decomposition, additions, skipping, and acceptance.

## Plans and Execution History

| Dimension | Workflow | Blackboard |
| --- | --- | --- |
| Basis of the plan | Pinned Definition version | Tasks and Relations saved in the WorkItem |
| Changes during execution | Choose among predefined options | Add Tasks, children, and Relations |
| Effect of a Relation | Constrains progression | Suggests an order |
| History | Every Task instance and workflow decision | Plan changes and execution results |

A WorkItem uses one coordination mode. Both modes preserve decisions and execution records as the plan evolves.

## WorkItem Completion

- **Workflow** completes when all Tasks on the selected paths have completed or been skipped, all necessary decisions have taken effect, and no further Tasks need to be created.
- **Blackboard** stays open after all current Tasks have completed or been skipped. A collaborator must explicitly submit a completion result. The acceptance policy (`acceptance_mode`) determines whether the WorkItem completes immediately or awaits Agent or human acceptance.

Cancellation and failure are distinct terminal states. Entering a terminal state ends all active Claims and prevents changes to the WorkItem's Tasks.
