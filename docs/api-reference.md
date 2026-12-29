# Kairos API Reference

[Chinese](api-reference.zh-CN.md)

This page explains deployment, authentication, resource boundaries, and cross-interface behavior. [OpenAPI 3.1](openapi.yaml) is authoritative for HTTP paths, fields, request bodies, status codes, enums, and limits; this page does not duplicate field-by-field schemas.

## Startup and Storage

The default uses SQLite and Trusted Mode:

```bash
KAIROS_SQLITE_PATH=kairos.db \
KAIROS_LISTEN_ADDR=127.0.0.1:8080 \
go run ./cmd/kairos-server
```

Set `KAIROS_POSTGRES_DSN` to use PostgreSQL; it takes precedence over `KAIROS_SQLITE_PATH`. The server validates the connection and applies embedded migrations before accepting requests.

| Configuration | Default | Purpose |
| --- | --- | --- |
| `KAIROS_AGENT_CLAIM_LEASE` | `5m` | Default Agent Claim lease |
| `KAIROS_ARTIFACT_DIR` | `artifacts` | Managed Artifact root |
| `KAIROS_ARTIFACT_MAX_UPLOAD_BYTES` | `16777216` | HTTP/MCP upload limit |
| `KAIROS_ARTIFACT_GC_RETENTION` | `24h` | Retention for unreferenced files, expired staged deliverables and upload records |
| `KAIROS_ARTIFACT_GC_INTERVAL` | `15m` | Artifact GC interval |
| `KAIROS_HTTP_READ_TIMEOUT` | `60s` | Total request-read time |
| `KAIROS_HTTP_WRITE_TIMEOUT` | `120s` | Shared deadline for body read, handler, and response |
| `KAIROS_HTTP_IDLE_TIMEOUT` | `120s` | Keep-alive idle time |

SQLite files use `0600`. The Artifact root must be a dedicated, non-root, non-symlink directory with `0700`; managed files use `0600`. Kairos fails startup instead of weakening unsafe permissions.

Public deployments should terminate TLS and enforce connection, rate, and body limits at a reverse proxy. Proxy timeouts should be slightly longer than Kairos. When forwarding MCP to loopback, send the loopback upstream as `Host` while preserving `Authorization` and `Origin`. `403 invalid Host header` indicates proxy/loopback configuration, not a business conflict or expired Token.

`GET /healthz` needs no authentication. HTTP API lives under `/api/v1`; Streamable HTTP MCP lives at `/mcp`. See [`examples/daemon`](https://github.com/ScienJus/kairos/blob/main/examples/daemon/README.md) for complete Core and Daemon startup.

## HTTP Conventions

- JSON fields use `snake_case`, and request objects reject unknown fields.
- JSON success uses `{ "data": ... }`; errors use `{ "error": { "code": string, "message": string } }`.
- Empty collections are `[]`; only optional singular values are `null`.
- Claim release, Daemon reports, and Token revocation return bodyless `204`.
- Lists use `{ "data": [...], "next_cursor": string | null }`; cursors are opaque and bound to the collection and filters.

| HTTP | Common error code |
| --- | --- |
| `400` | `invalid_request` |
| `401` | `unauthenticated` |
| `403` | `forbidden` |
| `404` | `not_found` |
| `409` | `conflict` or `work_item_cancelled` |
| `413` | `artifact_too_large` |
| `500` | `internal_error` |

Requests creating WorkItems, Claims, Artifacts, and Blackboard Tasks may use a stable `Idempotency-Key`; managed uploads require one. Same key and parameters return the original resource. Lifecycle mutations evaluate current state instead of replaying an old response.

## Identity and Authentication

### Trusted Mode

Trusted Mode accepts headers supplied by a trusted boundary:

```text
X-Kairos-Actor-Id: codex-backend
X-Kairos-Actor-Kind: agent
X-Kairos-Actor-Role: backend
```

`kind` defaults to `agent`. Agents require a role; Humans must omit it.

### Authenticated Mode

```bash
KAIROS_AUTH_MODE=authenticated \
KAIROS_ADMIN_TOKEN='<at-least-32-visible-ASCII-high-entropy-token>' \
go run ./cmd/kairos-server
```

Authenticated Mode ignores Trusted headers. Business routes accept an Identity Token, the deployment Admin Token as a Human, or an Executor Token bound to an active Claim. Identity administration accepts only the Admin Token.

`GET /api/v1/auth/config` is public. `GET /api/v1/session` returns the transport-resolved `id`, `kind`, `role`, optional `display_name`, and `can_manage_identities`; clients must not infer them from Token or ID prefixes.

### Admin Token Business Identity

The Admin Token maps to one stable, database-bound ordinary Human actor. Business permissions follow Human rules; only the configured credential can administer Identities.

The Token requires at least 32 visible ASCII characters with no whitespace or controls. Rotation requires restarting every server instance and preserves the Human actor in the same database. Backups must include the complete database; manually deleting or editing this actor row is unsupported.

The console stores credentials only in the current tab's `sessionStorage`. Sign-out or a `401` for the current credential clears credentials and business caches. Never place credentials in URLs, WorkItems, logs, or screenshots.

### Executor Token

When creating a Task or Coordination Claim, an Agent may supply a 256-bit random Token prefixed `krs_claim_`. Core stores only its SHA-256 hash. While the Claim is active, it reads bound WorkItem context; a Task Executor may also create Artifacts and allowed nonterminal Blackboard writes, while a Coordination Executor is read-only.

The Token fails after Claim end. A credential matching Executor format but failing authentication never falls back to Identity lookup.

Authenticated Mode is one global trust domain, not multi-tenant isolation. Mutually untrusted groups require separate deployments.

### Identity Administration and Console

In Authenticated Mode, the configured Admin opens **Token management** at `/admin/identities` to create Human or Agent Identities and rotate or revoke their Tokens. Ordinary Identity Tokens cannot manage Identities. `/session` returns `can_manage_identities`; the UI uses that capability only for presentation, while every endpoint still authenticates the Admin credential.

The management page reuses the current-tab login rather than creating a second admin session. Newly issued Tokens exist only in page memory and never return from list or detail APIs. Copy them before dismissing the result, starting another credential operation, navigating away, or refreshing. Mutation requests are not automatically retried because the first request may already have committed; refresh metadata before deciding whether to rotate a replacement.

Actor IDs must contain a non-whitespace character and cannot equal `.` or `..`. Unicode and meaningful surrounding whitespace are allowed. HTTP identity creation preserves the supplied value; Trusted HTTP/MCP headers trim surrounding whitespace before validation. Encode the complete Actor ID as one URL path component for detail, rotation, and revocation.

Installations created by older unreleased builds may contain `.` or `..` IDs that can no longer authenticate. No automatic migration is provided. Disposable data should use a fresh database; retained history requires migrating the Identity and every historical Actor reference together.

## HTTP Resource Index

| Domain | Main routes |
| --- | --- |
| Authentication | `/auth/config`, `/session` |
| Identity | `/identities`, `/identities/{kind}/{actor_id}`, and `/token` |
| Workflow Definition | `/definitions/workflows`, `/{id}`, `/{id}/versions`, `/{id}/versions/{version}` |
| Blackboard Definition | `/definitions/blackboards`, `/{id}`, `/{id}/versions`, `/{id}/versions/{version}` |
| Discovery and Human attention | `/work`, `/human-attention` |
| WorkItem | `/work-items`, `/{id}/context`, `/completion`, `/acceptance`, `/continue`, `/start-over`, `/cancellation` |
| Coordination Claim | `/work-items/{id}/coordination-claims`, `/{claim_id}/heartbeat`, `/{claim_id}` |
| Blackboard planning | `/work-items/{id}/tasks`, `/relations`; Task `/decomposition`, `/children`, `/skip` |
| Task detail and execution | `/tasks/{id}`, `/context`, `/claims`, `/submissions`, `/failures`, `/reviews/{review_id}/decision` |
| Artifact | `/work-items/{id}/artifacts`, `/tasks/{id}/artifacts`, `/artifact-uploads`, `/artifacts/{id}/content` |
| Daemon observation | `/daemon-instances`, `/{id}`, `/{id}/reports`, `/{id}/events`, `/{id}/dispatches`, `/{id}/health` |

Paths are relative to `/api/v1`. See OpenAPI for exact methods and schemas.

## Key Resource Semantics

### Human Attention

`GET /human-attention` includes pending Reviews, available Human Tasks, the requesting Human's actively claimed Tasks, and Human acceptances. Human callers also receive `workflow_recovery`: one entry per Failed Workflow or Open Workflow with unreplaced Failed Tasks. Cancelled/completed WorkItems, Blackboards, replaced Task attempts, and WorkItems already used as a `start-over` source do not contribute recovery entries. Grouping and eligibility filtering happen before pagination; Reviews retain priority.

A recovery entry carries the most recently updated unreplaced Failed Task when available (ties use ascending Task ID), otherwise `task: null`. Its action belongs to the WorkItem, not that representative Task. The console shows the WorkItem failure message, falling back to the attached Task's latest failure reason, and opens existing WorkItem recovery controls. Successful `continue` removes resolved failures; `start-over` removes the original WorkItem from attention while preserving its history. Other Human Tasks and Reviews remain independently actionable. `human_task` entries now represent only Pending or Working Tasks; clients must recognize the new recovery kind.

### Definition and WorkItem

Definition IDs use lowercase ASCII letters, digits, and hyphens. Omit `base_version` to create an ID; appending requires the current base and conflicts on stale input. Versions are immutable.

Specify `definition_id` and `mode` when creating a WorkItem. Kairos binds the latest Definition version. A Workflow starts with its initial Tasks. A Blackboard can start empty. Both modes accept [files and links](#artifacts).

### Workflow Recovery

- **Continue** (`continue`) keeps the WorkItem, input IDs, successful branches, join progress and Reviews. Kairos creates replacements for failed or interrupted Tasks.
- **Start over** (`start-over`) creates a WorkItem with the original goal and Definition version. The same files and links receive new IDs. The new WorkItem links to its source, where previous Task deliverables and Reviews remain.

Both operations apply to the whole WorkItem. Executors must claim the new Tasks. You cannot restart at an arbitrary step. Recovery leaves external changes in place. Include links to any existing PRs or documents the next executor should reuse.

### Blackboard Completion

Task convergence leaves the WorkItem `open`. A collaborator creates follow-up work or submits a durable completion result. Only then does `acceptance_mode` apply: `none` completes, `agent` creates an Agent acceptance candidate, and `human` enters Human acceptance.

Agents create a Coordination Claim before handling `empty_blackboard`, `blackboard_completion`, or `work_item_acceptance`. Creating work, submitting completion, or accepting it consumes the Claim transactionally.

### Failure and Cancellation

`fail_task` supports `retry`, `await_human`, and `fail_work_item`. Workflow retry creates a replacement Task; Blackboard retry reopens the same Task. `await_human` is Workflow-only. `fail_work_item` ends the WorkItem and other Claims.

`cancellation` is Human-only and requires a reason. It ends active Task and Coordination Claims and prevents later mutation without rewriting old results or inventing a Task Failure. Agents stop writes on `work_item_cancelled`.

### History and Detail

`GET /work-items/{id}/context` is readable in every lifecycle state and returns normalized Tasks and Relations, complete Claim history, and active-Claim projections.

`GET /tasks/{id}` is a viewer-oriented Detail containing responsibility, outcome, current Review, history, submitted Artifacts, and capabilities. It does not require execution eligibility. `/tasks/{id}/context` is protected execution context and should not load ordinary detail pages.

### Artifacts

#### Attach files and links at creation

List materials in `inputs` on `POST /work-items`. Each entry needs a `name` and exactly one of `uri` or `file`. Names must be nonblank and unique within the WorkItem after trimming whitespace. You cannot add, remove or replace inputs later.

- **Links** can be sent as JSON. Use an absolute `uri`. Managed schemes such as `kairos://` are reserved for uploads. Kairos stores only the external address.
- **File uploads** require `multipart/form-data`. Send the creation JSON in the `work_item` text field and each file in a separate field. Set `file` to the corresponding field name. You can include links in the same request.

This example assumes a Blackboard Definition with ID `demo` and a local `brief.md`. Set `KAIROS_URL` to the server URL and `TOKEN` to an Identity Token. Here `source` is the form field and `brief` is the name executors see.

```sh
curl --fail-with-body "$KAIROS_URL/api/v1/work-items" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Idempotency-Key: report-001" \
  -F 'source=@brief.md' \
  --form-string 'work_item={
    "definition_id": "demo",
    "mode": "blackboard",
    "title": "Write a report",
    "goal": "Draft the report from the brief and check it against the style guide.",
    "inputs": [
      {"name": "brief", "file": "source"},
      {"name": "style", "uri": "https://example.org/style"}
    ]
  }'
```

Uploads require an `Idempotency-Key`. If you lose the response, repeat the same request. Changing parameters or file contents under the same key returns `409`. Kairos validates the WorkItem and Definition before writing files. The WorkItem, inputs and initial Tasks become visible together.

#### Find materials in context

Both WorkItem context (`GET /work-items/{id}/context`, `get_work_item_context`) and Task context (`GET /tasks/{id}/context`, `get_task_context`) include `work_item.inputs`. Each entry has an `id`, `name` and `uri`. All collections below return `[]` when empty.

| Material | Field | Where to look |
| --- | --- | --- |
| The brief and style guide attached at creation | `work_item.inputs` | Both contexts |
| Direct upstream Submissions for this Task, such as the writer's draft | `input_artifacts` | Workflow Task context |
| All submitted files and links, including pending and rejected revisions | `shared_artifacts` | Blackboard Task context |
| Deliverables staged under the current Claim | `staged_artifacts` | The current executor's Task context |

`input_artifacts` and `shared_artifacts` group files by Submission. Each group includes `task_id`, `submission_id`, `submitted_at`, `review_status` and `artifacts`. Review status is `none` (no Review requested), `pending`, `approved` or `rejected`. For all submitted versions, see `artifacts` in WorkItem context or call `GET /work-items/{id}/artifacts`. Task Detail lists only that Task's submitted Artifacts. See the [Artifact model](whitepapers/09-artifacts.md#what-later-collaborators-can-see).

#### Read files and submit deliverables

Use a managed file's `id` in `GET /artifacts/{id}/content` or pass it as `artifact_id` to the MCP tool [`read_artifact`](#mcp-tools). Open external links separately. The console previews UTF-8 text up to 256 KiB as Markdown or source. It skips raw HTML and images and enables only absolute HTTP(S) links. Other managed files remain downloadable.

To deliver work, upload a file or register an external URI under your active Claim. Pass the staged IDs in `submit_task.artifact_ids`. Check `expected_artifacts` for required Workflow deliverables. WorkItem input IDs cannot be submitted.

## Key Limits

The table helps operational planning. OpenAPI and server validation remain authoritative.

| Scope | Limit |
| --- | --- |
| Workflow Definition | 100 Task Definitions; 1,000 Relations |
| Workflow node instances | Default 100 per node and WorkItem; configurable to 500 |
| Blackboard WorkItem | 1,000 Tasks; 10,000 Relations |
| Claim history | 128 Coordination Claims per WorkItem; 128 Claims per Task |
| WorkItem inputs | 64 entries. Combined uploads default to 16 MiB, configured by `KAIROS_ARTIFACT_MAX_UPLOAD_BYTES`. JSON is limited to 1 MiB. The full multipart request may use the file budget plus 1 MiB |
| Task-associated history | 64 each of Submissions, Reviews, ordinary Failures, Transition Decisions, and Artifacts |
| Historical text field | 32 KiB UTF-8 |
| `find_work` | Default 5 and maximum 50 per candidate kind |

Reaching a history safety limit fails the WorkItem and ends active Claims while retaining accepted history. Store long content in Artifacts or durable external storage and keep a summary plus absolute URI in lifecycle text.

## Claim Leases

Agent Task and Coordination Claims use leases; Human Claims do not. An Agent may request 15 seconds to 30 minutes; omission uses the server default.

`lease_until` is when the reaper may first recover the Claim, not an instant revocation. Until recovery commits, the current Agent may renew or perform protected operations. Afterwards the old Claim ID remains a fencing token and cannot revive.

## Daemon Platform Observation

Each `kairos-daemon` start creates a new instance ID, registers with its Agent Identity Token, and reports snapshots and meaningful events about every 15 seconds. Telemetry failure never changes scheduling, Claims, heartbeats, or business outcomes.

Core computes connectivity from receipt time: `reporting` within 45 seconds, `stale` afterwards, and `stopped` only after an explicit report. Lost contact does not mean a Claim ended. Event and dispatch queries cover the last 30 days by Core receive time, including the cutoff even if cleanup has yet to run. Inactive instances are retained for 90 days.

Only the owning Agent reports; only Humans read. Snapshots and events are operational observations, while WorkItem, Task, and Claim records remain authoritative. See the [observability design (Chinese)](daemon-observability-design.zh-CN.md) for the full contract.

The console at `/daemons` uses these Human-only reads. The MCP tool set is unchanged.

- `GET /daemon-instances?sort=attention` puts reporting processes with paused admission or a recent incident first, followed by stale, other reporting and stopped processes. The default sort remains most recent report first. Each row counts dispatch endings and incidents over 24 hours. List and detail responses join `active_titles` by dispatch ID. Unresolved references and Tasks outside the referenced WorkItem have null titles.
- The list `summary` counts the full scope selected by `agent_id` and `include_history`. Status and pagination affect only `data`. Empty matches return an empty array alongside the full summary. Each page and its summary share a database snapshot. Status can change between requests.
- Use `status` to filter by connectivity. It defaults to `all`. Restart pagination when switching filters. The `paused` subset includes reporting instances with a running lifecycle and paused admission. The `incidents` subset counts each instance with an execution incident in the last 24 hours once, including stale and stopped instances. Both subsets can overlap other categories.
- `summary.active_count` and `summary.slots` sum occupied and configured slots on reporting instances only. Occupied slots include dispatches omitted from the detailed snapshot. Very large totals may round beyond the exact integer range of double precision.
- `GET /daemon-instances/{id}/dispatches` paginates by Core receive time, instance ID and sequence, all descending. The first retained `dispatch_ended` by sequence for each instance and dispatch ID represents the run. Endings without IDs stand alone. Missing endings remain visible only through available snapshots and events. Expand a run with the originating instance's `/events?dispatch_id=...` in descending sequence order. Subtract reported duration from occurrence time to estimate the start.
- `GET /daemon-instances/{id}/health?window=24h|7d` uses a rolling interval ending at Core observation time. Both endpoints are included. Interior boundaries belong to the next bucket. Trends contain 24 hourly or seven 24-hour buckets, oldest first. The incident streak starts at the newest ending and stops at the first non-incident within the interval. The latest confirmed result is also window-local. Retries count endings with multiple attempts. Pauses and quarantines count events.
- History and health default to `scope=instance`. Use `scope=agent` for all retained processes of the exact Agent ID across restarts and concurrent instances. Live workload stays instance-specific. Core keeps the highest `dropped_events` count from snapshots that advanced the revision of each instance. A nonzero count in scope sets `has_gaps` even if the timing is unknown. Delivery is best effort. Receive order cannot establish causality across instances.

A lost execution is always an `incident`. Otherwise, Core rejection without a Claim is `declined`, and a requested stop is `stopped` only if the outcome is unconfirmed. Other stop reasons are incidents. Incidents are grouped by reason, using `lost` for loss without a specific failure reason. For other endings, a candidate decline is `declined` and a confirmed outcome is `applied`, even if a shutdown request arrived during confirmation. This includes business failure, retry requests and requests for human help. Everything else is `unconfirmed`. The signals never change business state.

## MCP Tools

MCP and HTTP share identity resolution and application authorization. Identity comes from transport, never tool arguments. Executor sessions expose only profile-allowed tools, and Agent Daemon owns Claim lifecycle.

| Category | Tools |
| --- | --- |
| Discovery and context | `find_work`, `get_task_context`, `get_work_item_context`, `read_artifact` |
| Task Claim and delivery | `claim_task`, `heartbeat_claim`, `create_artifact`, `upload_artifact`, `release_claim`, `submit_task`, `fail_task` |
| Coordination Claim | `claim_work_candidate`, `heartbeat_coordination_claim`, `release_coordination_claim` |
| Blackboard planning and closure | `create_blackboard_task`, `add_blackboard_relation`, `decompose_blackboard_task`, `add_blackboard_child_task`, `skip_blackboard_task`, `submit_blackboard_completion`, `accept_blackboard_completion` |

Resource-creating tools require `operation_id`: `claim_task`, `claim_work_candidate`, `create_artifact`, `upload_artifact`, `create_blackboard_task`, `decompose_blackboard_task`, and `add_blackboard_child_task`. Same retries return the original resource; changed parameters require a new ID.

`read_artifact` takes an `artifact_id` from context and an optional zero-based byte `offset` (default 0). Each call returns up to 8 KiB of source bytes in `content`. Check `encoding` on each chunk. Valid UTF-8 without NUL uses `utf-8`, other chunks use standard `base64`. Decode each chunk separately. Pass `next_offset` as the next `offset` until it is `null`. An empty file returns empty text. Negative offsets and nonzero offsets at or beyond EOF are errors.

MCP and HTTP enforce the same download permissions. While a Claim is active, both Task and Coordination Executor Tokens can read managed inputs and submitted files in the bound WorkItem. A Task Executor Token also exposes its Claim's staged metadata. Downloading staged files requires the ordinary identity that owns the Claim.

`upload_artifact` accepts standard Base64 without a data-URI prefix and is intended for small files. Register a durable external URI with `create_artifact` for large content.

Project Codex configuration lives in `.codex/config.toml`; execution guidance lives in `.agents/skills/kairos-agent/SKILL.md`.
