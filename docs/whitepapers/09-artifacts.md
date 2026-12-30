# Kairos Artifact Model

An Artifact is a named file managed by Kairos or a reference to an external resource identified by a URI.

Artifacts supplied when a WorkItem is created are its original inputs. Artifacts created during a Task are deliverables that the executor attaches to a Submission. Their origin determines who can access them and how they carry over across retries and recovery.

## WorkItem Inputs

Both Workflow and Blackboard support original inputs. Inputs become visible with the WorkItem and have unique names within it. Executors and coordinators can read them before any Task has produced a Submission.

Input references are immutable. An input belongs directly to the WorkItem and has no Task, Claim, or Submission. It cannot satisfy a Task's delivery requirements. Kairos retains the original bytes of managed files. External resources remain under their owners' control, so reproducible work requires versioned URIs.

Retries and Continue retain the inputs and their IDs. Start over assigns each input a new Artifact ID in the new WorkItem and reuses the same managed bytes or external reference. Executors need access only to the new WorkItem.

## Declaring the Expected Deliverable

A Workflow Task Definition can specify required Artifacts by name and describe what each should contain. Each successful Submission must include exactly one Artifact for each required name and may include additional Artifacts.

Blackboard Tasks describe expected deliverables in the Task description. Kairos does not validate their names against a list of requirements.

Work instructions or deployment configuration specify media types, file formats, quantity ranges, and storage policies.

## From Creation to Submission

Only an executor with an active Task Claim can create Task deliverables. The executor can register an absolute URI for an external resource or upload a small file to the managed store. The Artifact is initially staged under the Claim that created it.

The executor specifies the Artifact IDs to deliver in `submit_task`. In one transaction, Kairos verifies Claim ownership and delivery requirements, creates an immutable Submission, binds the Artifacts to it, and ends the Claim.

## What Later Collaborators Can See

A staged Artifact is visible only within its creating Claim. Once submitted, it is visible to collaborators throughout the WorkItem. The WorkItem's deliverable list retains the complete submission history and excludes original inputs and staged Artifacts. Deliverable names must be unique only within a single Submission.

Task context groups Artifacts by source so executors can identify the inputs to the current Task.

| Source | Contents |
| --- | --- |
| `work_item.inputs` | Original inputs supplied at WorkItem creation |
| `staged_artifacts` | Unsubmitted Artifacts of the current Task Claim |
| `input_artifacts` | Artifacts from the direct upstream Submissions selected for this Workflow execution |
| `shared_artifacts` | All submitted Blackboard Artifacts, grouped by Submission with provenance and Review status |

Workflow uses the applied progression decisions recorded for the current activation to identify the exact Submission from each direct upstream source. It never selects the latest Artifact by name or time or searches further back through the graph. Skipped sources and Submissions without Artifacts contribute no group. A retry after failure retains the original input associations.

Blackboard shares pending and rejected Submissions regardless of Task Relations. For example, after a reviewer rejects a report, the executor can submit a revision under the same name. Each version remains attached to its own Submission.

Context includes Artifact metadata and omits file contents. Clients can fetch managed content on demand through the authenticated HTTP endpoint or the MCP tool `read_artifact`. The [API reference](../api-reference.md#artifacts) describes the fields and console preview limits.

## Artifact Storage and Retention

Each deployment has one managed store and sets its own upload, retention, and garbage collection policies. Kairos assigns each managed file a stable `kairos://` URI and records its digest and size. Large files should reside in durable external storage and be registered by absolute URI.

An active Claim protects its staged Artifacts. After the Claim ends, the system can collect expired staged Artifacts and incomplete upload records. Original inputs and submitted Artifacts remain part of the work history.

Exact upload transports, limits, replay behavior, permissions, and defaults are defined in the [API Reference](../api-reference.md) and [OpenAPI](../openapi.yaml).

## Artifact Invariants

- Each Artifact belongs to one WorkItem. Inputs are attached at WorkItem creation. Task deliverables originate from a Task Claim.
- A staged Artifact can be submitted only under the Claim that created it.
- An Artifact's binding to its Submission is immutable. Rejection and retries never overwrite or delete submitted Artifacts.
- Ordinary context and result fields do not contain Artifact file contents.
- Storage cleanup must preserve accepted work history.
