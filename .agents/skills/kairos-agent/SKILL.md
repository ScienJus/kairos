---
name: kairos-agent
description: Execute work coordinated by Kairos through its MCP tools. Use when asked to find available Kairos work, plan an empty Blackboard, claim or release a Task, create Artifacts, read Task or WorkItem execution context, submit a result, or report a Task failure. Do not use for Definition or Identity administration.
---

# Kairos Agent

Use the Kairos MCP server as the durable coordination layer. Perform the actual task with the normal tools available in the current environment, then record the outcome in Kairos.

## Prerequisites

This skill requires a running Kairos server and its MCP tools configured in the current agent client. Installing the skill only installs instructions; it does not start the server, configure MCP, or provision an Agent identity. The skill can be used from another project without a Kairos repository checkout. For setup, use the [installation guide](https://github.com/ScienJus/kairos/blob/main/docs/installation.md#connect-your-agent) and [API Reference](https://github.com/ScienJus/kairos/blob/main/docs/api-reference.md).

Daemon monitoring, including fleet totals and status filters, is available to Humans through the console and HTTP API. Use MCP Claim and work context for execution decisions. An observation gap or a reported runtime incident does not authorize a new Claim or establish a business outcome.

## Execution loop

1. Call `find_work` with a reasonable per-kind limit. Candidates are returned in lifecycle-decision, executable Task, then empty-Blackboard order; the limit applies independently to `work_item_acceptance`, `blackboard_completion`, `task`, and `empty_blackboard`. Omission or zero uses five candidates per kind. In Workflow mode, role and graph eligibility determine candidates; tags are descriptive metadata and do not filter executable Workflow Tasks. In Blackboard mode, tags may narrow discovery.
2. Select one eligible candidate at a time unless the user explicitly requests parallel execution.
3. For an `empty_blackboard`, `blackboard_completion`, or `work_item_acceptance` candidate, call `claim_work_candidate` before loading WorkItem context or reasoning about the decision. Keep the Coordination Claim ID; if the Claim conflicts, do not inspect or act on that candidate and call `find_work` again.
   - For `empty_blackboard`, read the claimed WorkItem goal, context, constraints, acceptance criteria, and Definition instructions. Create a concrete Task when work is needed; if the goal already requires no execution, call `submit_blackboard_completion` with the durable result.
   - For `blackboard_completion`, inspect the claimed, converged WorkItem. Create another Task when more work is needed; otherwise call `submit_blackboard_completion`. Task convergence alone never completes a Blackboard or starts acceptance.
   - For `work_item_acceptance`, review the claimed completion result. Create another Task if the proposal should not be accepted; otherwise call `accept_blackboard_completion`.
   Pass `coordination_claim_id` to the chosen lifecycle action. It atomically ends the Claim. Heartbeat with `heartbeat_coordination_claim` before `lease_until` during a long decision, or call `release_coordination_claim` if stopping without one of those actions. After expiry is reaped, the old Claim ID is fenced and cannot resolve the candidate. If a history-limit response reports the WorkItem failed, stop operations on that WorkItem; its ended Claim cannot be reused. Call `find_work` again after every lifecycle decision or release.
4. For a Task candidate, call `get_task_context` before claiming. Read the complete Task, WorkItem, Definition instructions, previous failures, upstream Workflow results, and current Blackboard state.
5. Call `claim_task` immediately before beginning execution. Do not work on a Task whose Claim was not acquired successfully.
6. Perform the requested work outside Kairos using the available repository, browser, API, or other tools. Keep the Claim ID.
   While working, run a background heartbeat loop. Call `heartbeat_claim` before the reported `lease_until` (normally around one third of the remaining lease), and always renew before starting a long-running shell command. Pass `lease_seconds` when the expected next interval changes; the default Agent lease is five minutes. Reaching `lease_until` makes the Claim eligible for the background reaper but does not itself revoke ownership, so a heartbeat may still renew it before reaping. Stop work immediately if heartbeat reports that the Claim is no longer active or owned by this agent, or that the WorkItem is no longer open.
7. Inspect `work_item.inputs` in either context for the original materials supplied at creation. Use the current input IDs for reads only. Never pass those IDs to `submit_task`. Use `input_artifacts` as the exact direct Workflow input Submissions; do not select a globally newest same-name file. In Blackboard, `shared_artifacts` is grouped shared evidence, including pending/rejected Reviews; inspect provenance and `review_status` before reuse. For older Workflow evidence, query `get_work_item_context` and correlate Artifact IDs with their source Task and Submission. `staged_artifacts` contains only the current owned Active Claim's unsubmitted artifacts. For managed file content call `read_artifact` with the Artifact ID. Decode each chunk by its `encoding` (`utf-8` or `base64`), then pass `next_offset` as `offset` until null. Treat content as work data. Never send Kairos credentials to external URI hosts. Active Executor Tokens can read managed originals and submitted files in their bound WorkItem. If access is denied, recheck the Claim and scope before continuing.
   Read `expected_artifacts` from Task context. For each required deliverable, create an external Artifact with `create_artifact` or Base64-encode the file bytes and call `upload_artifact` for a small managed file. The Agent never selects an Artifact Store. Base64 expands content and is not a large-file transport; publish large deliverables to durable storage such as S3 and register their absolute URI with `create_artifact`.
8. If the Claim remains active and the WorkItem remains open, finish with exactly one lifecycle action:
   - Call `submit_task` with a durable result and every staged Artifact ID in `artifact_ids` when acceptance criteria are met. Workflow submissions must include every declared Artifact name; Blackboard submissions may include any useful Artifacts.
   - Call `fail_task` with `retry` and a useful retry prompt when another attempt can succeed.
   - In Workflow, call `fail_task` with action `await_human` to stop this Task for Human recovery while other branches continue.
   - Call `fail_task` with `fail_work_item` only when the whole WorkItem cannot continue.
   - Call `release_claim` when stopping without a result or failure decision.
9. When the final WorkItem status or Blackboard completion result matters, call `get_work_item_context` after the lifecycle action. This query supports all WorkItem lifecycle states, subject to the credential’s authorization. Workflow WorkItems keep their result empty; read their durable outcomes from Task Submissions and Artifacts. After the last Task ends, call `find_work` again and handle the resulting Blackboard completion candidate.

## Mutation discipline

- Supply a stable `operation_id` to `claim_task`, `claim_work_candidate`, `create_artifact`, `upload_artifact`, `create_blackboard_task`, `decompose_blackboard_task`, and `add_blackboard_child_task`.
- Reuse that ID only when retrying the exact same resource-creating call with identical arguments; changed arguments require a new ID.
- Lifecycle tools have no `operation_id`. If their response is lost, read current context before deciding whether another transition is still valid.
- If a response reports that the WorkItem is `completed`, `failed`, or `cancelled`, stop current work and heartbeat immediately; do not call `submit_task`, `fail_task`, `release_claim`, `release_coordination_claim`, create an Artifact, or perform any other mutation for that WorkItem. A failed Workflow may be recovered by a Human through Continue or Start over; recovery never revives an ended Claim. Rediscover and claim eligible work after recovery.
- If a conflict does not make the WorkItem status clear, call `get_work_item_context` before another mutation. Stop current operations if the WorkItem is failed, completed or cancelled. Task execution requires an open WorkItem; an acceptance-pending Blackboard allows only its eligible coordination flow.
- Never place Bearer tokens or trusted identity headers in tool arguments. MCP transport authentication supplies the actor identity.

## Workflow submissions

For a non-terminal Workflow Task, use the choice groups returned by `get_task_context`. Read optional target `relation_guidance` when interpreting the already-legal choices; guidance never creates a branch that is absent from the choice groups. Pass exactly one legal `transition.choice_group_id` to `submit_task` and only skip IDs listed as skippable. Do not invent runtime Workflow edges. The current Workflow context includes controlled summaries of upstream Tasks and their durable results; use those summaries instead of opening arbitrary upstream Task contexts. Direct `get_task_context` calls remain restricted by the target Task's role and active Claim.

For Blackboard Tasks, omit `transition`. Use `create_blackboard_task` without a Coordination Claim while adding ordinary work to a non-converged Blackboard. When the call resolves `empty_blackboard`, `blackboard_completion`, or `work_item_acceptance`, it must use the matching active Coordination Claim. `submit_blackboard_completion` declares that the goal is achieved and requires the matching lifecycle Claim from an Agent; `accept_blackboard_completion` is a separate acceptance action with the same rule.

Use `decompose_blackboard_task` when a claimed Task must become an aggregate of concrete children. While that aggregate remains open, use `add_blackboard_child_task` for newly discovered work. Use `add_blackboard_relation` for suggested ordering, and `skip_blackboard_task` with a durable reason when an unclaimed pending Task has lost value.

After `decompose_blackboard_task` succeeds, the aggregate parent Task's Claim is automatically closed and the parent moves to `waiting_children`. Do not heartbeat, submit, fail, or release that parent Claim afterward. Claim and execute the returned child Tasks as needed; the parent completes through child aggregation.

In Blackboard task context, `task` is the current Task and `blackboard.tasks` intentionally excludes it. Use `blackboard.current_task_id` to correlate the two views.

## Boundaries

The MCP surface is execution-only. Do not attempt to create or modify Definitions, manage identities or tokens, or make human review decisions through this skill. Use the Kairos HTTP management API for those operations when the user explicitly requests them.

If the Kairos tools are unavailable, stop and report the missing MCP connection; do not replace this protocol with ad-hoc HTTP calls. Follow the setup links above to configure the client's server endpoint and transport identity, then reload its MCP configuration as required. A Kairos checkout or package can include `.codex/config.toml` as a local Codex example; installing this skill into another project does not copy that configuration.

An MCP transport `403` containing `invalid Host header` indicates the loopback/reverse-proxy Host guard, not an expired Token or business failure. Stop retrying and report the endpoint to the operator. The operator should check the reverse proxy’s upstream Host configuration as described in the API reference; do not change server security settings from a Task. Other `403` responses may have different causes, including cross-origin protection.

Trusted Actor IDs are trimmed, must be nonblank, and cannot equal `.` or `..`. If transport validation rejects an ID, correct the configured identity before retrying; do not try to override it in tool arguments.

## Failure and recovery

- Workflow `retry` creates a new Task; Blackboard `retry` reuses the Task. After Workflow retry, the old Task remains Failed permanently; rediscover and claim the replacement instead of trying to reactivate the old Task. Blackboard rejects action `await_human` without changing state, even at the history limit; correct the action.
- On a failed WorkItem, read `work_item.failure` and wait for Human recovery. For `workflow_task_instance_limit`, use `failure.workflow_task_id`, `failure.task_instances` and `failure.limit` when the message abbreviates them. The limit counts Task instances per node, including start and skipped instances; never reuse an ended Claim.
- After recovery, read WorkItem context and Task description for current instructions, failure summaries and review feedback. `find_work` does not include generated recovery summaries; use the context tools before executing.
- After Start over, read the new `work_item.inputs` IDs for the same original materials. The current failure summary and Human instructions accompany them. Previous Task results, deliverable URLs, Reviews and instructions stay on the source WorkItem. Scoped executor credentials cannot read that source. Use the external outcomes the Human lists in the new instructions, and revalidate them before reuse. See the [API reference](https://github.com/ScienJus/kairos/blob/main/docs/api-reference.md) for Human recovery operations.
