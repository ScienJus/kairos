# Kairos Artifact Model

Kairos uses Artifacts to track files and external links. When two agents collaborate on a report, the brief (`brief.md`) you attach at creation is an input to the entire WorkItem. The draft (`draft.md`) the writer submits is a deliverable of the writing Task. Both are Artifacts.

## WorkItem Inputs

In both Workflows and Blackboards, every Task can read `brief.md` directly. The writer can use it to draft the report, and the editor can check the draft against the same brief.

Each input has a unique name within the WorkItem. The input list is fixed at creation. Kairos stores the contents of uploaded files and only the address of an external resource. If you need to reproduce a result, upload the file or use a versioned link.

Retries and Continue keep the same input IDs. Start over creates a new WorkItem with fresh IDs for the same files and links. Its executors can read them without access to the original WorkItem.

## Declaring the Expected Deliverable

A Workflow Task Definition can specify required deliverables by name and description. For example, if the writing Task requires a `draft`, the executor must submit an Artifact with that name. Executors may include additional deliverables. All names within a Submission must be unique. A WorkItem input cannot satisfy a delivery requirement.

Blackboard Tasks describe deliverables in the Task description. Work instructions and deployment settings govern file formats, sizes and storage.

## From Creation to Submission

After claiming the writing Task, the executor can upload `draft.md` or register a link to it. Until submission, only the executor holding that Claim can see the staged draft.

The executor passes the draft's Artifact ID to `submit_task`. Kairos verifies Claim ownership and delivery requirements, then records the Submission, attaches the Artifacts and ends the Claim in one transaction. The draft is now visible to other collaborators on the WorkItem.

## What Later Collaborators Can See

The editor reads the brief from the WorkItem and the draft from the writer's Submission. Even if someone later submits another file with the same name, the editor needs the version that led to this Task.

- **Workflow** supplies the Artifacts from the exact direct upstream Submissions that triggered this Task. Earlier ancestors, skipped Tasks and Submissions without Artifacts contribute no files. Retries retain those dependencies.
- **Blackboard** shares the WorkItem's submission history across Tasks, regardless of Task Relations. Check the Review status before using a file because pending and rejected versions remain visible.

The WorkItem's Artifact history includes every submitted version. If a reviewer rejects a draft, the writer can submit a revision and the reviewer can compare both versions and their feedback. WorkItem inputs and staged files stay out of this history.

The console groups Workflow history by node, execution instance and Submission. Execution counts apply to each node individually. Blackboard history groups by Task, even when titles match. Expand older entries to see submission times and Review feedback.

Contexts provide names, IDs and URIs. Use the HTTP content endpoint or the MCP tool `read_artifact` to read managed files. See the [API reference](../api-reference.md#artifacts) for fields and permissions.

## Artifact Storage and Retention

Kairos registers a stable `kairos://` URI before writing a managed file and records its SHA-256 digest and size. For large files, use durable external storage and register an absolute URI.

An active Claim protects its staged files. Once it ends, Kairos can collect expired staged files and incomplete uploads. It retains WorkItem inputs and submitted deliverables.

## Artifact Invariants

- Each Artifact belongs to one WorkItem. Inputs arrive at creation. Task deliverables originate from an active Claim.
- Only the creating Claim can submit a deliverable. Its link to the Submission is permanent and survives Review.
- Kairos never copies file contents into ordinary context or result fields automatically.
- Storage cleanup preserves WorkItem inputs and submitted Artifacts.
