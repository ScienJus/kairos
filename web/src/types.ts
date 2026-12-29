export type WorkItemStatus = 'open' | 'completed' | 'cancelled' | 'failed' | 'awaiting_agent_acceptance' | 'awaiting_human_acceptance'
export type TaskStatus = 'pending' | 'working' | 'waiting_children' | 'in_review' | 'completed' | 'skipped' | 'failed'
export type Mode = 'blackboard' | 'workflow'
export type AuthenticationMode = 'trusted' | 'authenticated'

export type DaemonConnectivity = 'reporting' | 'stale' | 'stopped'
export type DaemonHealth = 'unknown' | 'healthy' | 'paused'
export interface DaemonDispatch {
  id: string; candidate_kind: 'task' | 'empty_blackboard' | 'blackboard_completion' | 'work_item_acceptance'
  work_item_id: string; task_id: string | null; claim_id: string | null
  claim_status: 'not_attempted' | 'uncertain' | 'active' | 'ended'
  state: 'prepared' | 'claimed' | 'starting' | 'running' | 'finalizing' | 'stopping' | 'finished' | 'lost'
  attempts: number; started_at: string
}
export interface DaemonInstance {
  active_titles: Array<DaemonTitles & { dispatch_id: string }>
  id: string; name: string; agent_id: string; process_started_at: string; registered_at: string
  last_report_at: string; stopped_at: string | null; daemon_version: string; adapter: string
  slots: number; tags: string[]; lifecycle: 'running' | 'stopping' | 'stopped'
  health: DaemonHealth; connectivity: DaemonConnectivity; as_of: string
  active_count: number; active_dispatches: DaemonDispatch[]; omitted_active_count: number
  dropped_events: number; last_revision: number
}
export interface DaemonEvent {
  sequence: number; kind: string; candidate_kind: DaemonDispatch['candidate_kind'] | null; occurred_at: string; received_at: string
  dispatch_id: string | null; work_item_id: string | null; task_id: string | null; claim_id: string | null
  details: { reason?: string; state?: string; outcome?: string; applied?: boolean; attempts?: number; duration_ms?: number }
}

export type DaemonScope = 'instance' | 'agent'
export type DaemonWindow = '24h' | '7d'
interface DaemonTitles { work_item_title: string | null; task_title: string | null }
export type DaemonStatusFilter = 'all' | 'reporting' | 'paused' | 'stale' | 'incidents' | 'stopped'
export interface DaemonSummary {
  total: number
  reporting: number
  paused: number
  stale: number
  incidents: number
  stopped: number
  active_count: number
  slots: number
}
export interface DaemonOverview extends DaemonInstance { dispatches_24h: number; incidents_24h: number }
export interface DaemonRun extends DaemonTitles {
  instance_id: string
  end: DaemonEvent
  result: 'incident' | 'declined' | 'applied' | 'unconfirmed' | 'stopped'
}
export interface DaemonHealthReport {
  as_of: string
  dispatches: number
  incidents: number
  applied: number
  retried: number
  pauses: number
  quarantined: number
  consecutive_incidents: number
  last_applied_at: string | null
  reasons: Array<{ reason: string; count: number }>
  has_gaps: boolean
  buckets: Array<{ start: string; dispatches: number; incidents: number }>
}

export interface DefinitionBinding { id: string; version: number; mode: Mode }
export interface WorkItemFailure {
  kind: 'execution_failure' | 'workflow_task_instance_limit'
  message: string; workflow_task_id: string; task_instances: number; limit: number
}
export interface WorkItem {
 started_over_from_work_item_id: string | null; start_over_context: string; recovery_instructions: string
  id: string; definition: DefinitionBinding; status: WorkItemStatus; acceptance_mode: 'none' | 'agent' | 'human'; title: string; goal: string
  context: string; constraints: string; acceptance_criteria: string; tags: string[]; result: string
  version: number; created_at: string; updated_at: string; completed_at: string | null
  failure: WorkItemFailure | null; workflow_max_task_instances_per_node: number
  cancelled_at: string | null; cancelled_by: ActorRef | null; cancellation_reason: string
}
export interface Review {
  id: string; task_id: string; submission_id: string | null; status: 'pending' | 'approved' | 'rejected'
  requested_by: string; requested_at: string; decided_by: string | null; decided_at: string | null; feedback: string
}
export interface Submission { id: string; task_id: string; claim_id: string; result: string; submitted_at: string }
export interface ArtifactDefinition { name: string; description: string }
export interface Artifact {
  id: string; work_item_id: string; task_id: string; claim_id: string; submission_id: string | null
  name: string; uri: string; created_at: string
}
export type TaskFailureAction = 'retry' | 'await_human' | 'fail_work_item'
export interface Failure { id: string; task_id: string; claim_id: string; action: TaskFailureAction; reason: string; retry_prompt: string; failed_at: string }
export interface Task {
 retry_of_task_id: string | null; retry_context: string; retry_instructions: string
  id: string; work_item_id: string; status: TaskStatus; active_claim_id: string | null; parent_task_id: string | null
  workflow_task_id: string | null; workflow_activation_id: string | null; decomposed_at: string | null
  title: string; description: string; acceptance_criteria: string; executor: 'agent' | 'human' | 'either'
  skipped_by: ActorRef | null; skip_reason: string
  allowed_roles: string[]; tags: string[]; reviews: Review[]; submissions: Submission[]; failures: Failure[]; transition_decisions: unknown[]
  position: number; created_at: string; updated_at: string; completed_at: string | null
  execution: 'required' | 'optional' | null; review_policy: 'none' | 'executor_decides' | 'required' | null; version: number
}
// Actor IDs are nonblank and cannot equal "." or ".."; meaningful whitespace is preserved.
export interface ActorRef { kind: 'human' | 'agent'; id: string }
export interface Claim {
  id: string; task_id: string; executor: ActorRef; claimed_at: string; last_heartbeat_at: string
  lease_until: string; lease_seconds: number; ended_at: string | null; end_reason: string
}
export type CoordinationClaimKind = 'empty_blackboard' | 'blackboard_completion' | 'work_item_acceptance'
export interface CoordinationClaim {
  id: string; work_item_id: string; kind: CoordinationClaimKind; executor: ActorRef
  claimed_at: string; last_heartbeat_at: string; lease_until: string; lease_seconds: number
  ended_at: string | null; end_reason: string
}
export interface WorkflowChoiceOption {
  id: string; kind: 'continue' | 'exit'
  targets: Array<{ id: string; title: string }>
  relations: Array<{ relation_id: string; target: { id: string; title: string }; label: string; agent_guidance: string }>
  skippable_optional_tasks: Array<{ id: string; title: string }>
}
export interface ArtifactSubmission {
  task_id: string; submission_id: string; submitted_at: string
  review_status: 'none' | 'pending' | 'approved' | 'rejected'; artifacts: Artifact[]
}
export type WorkItemInput = Pick<Artifact, 'id' | 'name' | 'uri'>
export type ContextWorkItem = WorkItem & { inputs: WorkItemInput[] }
export interface TaskExecutionContext {
  work_item: ContextWorkItem; task: Task; claims: Claim[]; staged_artifacts: Artifact[]; input_artifacts: ArtifactSubmission[]; shared_artifacts: ArtifactSubmission[]; expected_artifacts: ArtifactDefinition[]
  responsibility: { kind: string; actor: ActorRef | null }; outcome: { kind: string; actor: ActorRef | null; reason: string; occurred_at: string | null }
  workflow: { upstream_tasks: Task[]; choice_groups: WorkflowChoiceOption[] } | null
  blackboard: { tasks: Task[]; relations: TaskRelation[]; can_decompose: boolean } | null
}
export interface TaskCapabilities { can_claim: boolean; can_submit: boolean; can_release: boolean; can_fail: boolean; can_review: boolean; can_skip: boolean; can_decompose: boolean; can_add_child: boolean }
export interface TaskDetailView {
  task: Task; responsibility: { kind: string; actor: ActorRef | null }; outcome: { kind: string; actor: ActorRef | null; reason: string; occurred_at: string | null }
  current_review: Review | null; history: { claims: Claim[]; submissions: Submission[]; reviews: Review[]; failures: Failure[]; transition_decisions: unknown[] }; artifacts: Artifact[]; capabilities: TaskCapabilities
}
export interface TaskRelation { work_item_id: string; from_task_id: string; to_task_id: string }
export interface BlackboardTaskDecomposition { parent: Task; children: Task[] }
export interface DefinitionContext { name: string; description: string; agent_instructions: string; suggested_tags: string[] }
export interface WorkItemContext {
  recovery_task_ids: string[]
  work_item: ContextWorkItem; definition: DefinitionContext; tasks: Task[]; relations: TaskRelation[]
  claims: Claim[]; active_claims: Claim[]; coordination_claims: CoordinationClaim[]
  active_coordination_claim: CoordinationClaim | null; artifacts: Artifact[]
}
export interface Definition {
  id: string; version: number; name: string; description: string; agent_instructions: string
  suggested_tags: string[]; graph?: unknown
}
export interface WorkflowTaskDefinition {
  id: string; title: string; description: string; acceptance_criteria: string
  executor: Task['executor']; allowed_roles: string[]; execution: 'required' | 'optional'
  review_policy: 'none' | 'executor_decides' | 'required'; default_tags: string[]; artifacts: ArtifactDefinition[]
}
export interface WorkflowRelationDefinition { id: string; from_task_id: string; to_task_id: string; label?: string; agent_guidance?: string }
export interface WorkflowDefinition extends Definition {
  // max_task_instances_per_node applies separately to each node in a WorkItem; 0 uses 100.
  graph: { start_task_ids: string[]; tasks: WorkflowTaskDefinition[]; relations: WorkflowRelationDefinition[]; max_task_instances_per_node: number }
}
export interface AuthenticationConfig { mode: AuthenticationMode }
export interface Identity { id: string; kind: 'human' | 'agent'; role: string; display_name?: string; can_manage_identities?: boolean }
// Deployment-managed Humans have no issued Identity Token (token_active is false).
export interface IdentityRecord { id: string; kind: 'human' | 'agent'; role: string; credential_source: 'identity' | 'admin'; token_active: boolean; version: number; created_at: string; updated_at: string }
// human_task includes unclaimed Human Tasks and the current Human’s actively claimed Tasks (including either).
export interface HumanAttentionItem { kind: 'review' | 'human_task' | 'work_item_acceptance' | 'workflow_recovery'; work_item: WorkItem; task: Task | null }

export interface TaskDraftInput {
  title: string; description: string; acceptance_criteria: string
  executor: Task['executor']; allowed_roles: string[]; tags: string[]
}
export interface SubmitTaskInput {
  claim_id: string; result: string; artifact_ids: string[]; request_review: boolean
  transition: { choice_group_id: string; skip_optional_task_ids: string[]; review_skipped_task_ids: string[]; reason: string } | null
}
export interface FailTaskInput { claim_id: string; action: TaskFailureAction; reason: string; retry_prompt: string }
export interface DecomposeTaskInput { claim_id: string; children: TaskDraftInput[] }
export interface ReviewDecisionInput { decision: 'approved' | 'rejected'; feedback: string }
export interface CreateDefinitionInput {
  id: string; base_version?: number; name: string; description: string
  agent_instructions: string; suggested_tags: string[]
}
export interface CreateWorkflowDefinitionInput extends CreateDefinitionInput {
  graph: {
    start_task_ids: string[]
    tasks: Array<{
      id: string; title: string; description: string; acceptance_criteria: string
      executor: Task['executor']; allowed_roles: string[]; execution: 'required' | 'optional'
      review_policy: 'none' | 'executor_decides' | 'required'; default_tags: string[]
      artifacts: Array<{ name: string; description: string }>
    }>
    relations: Array<{ id: string; from_task_id: string; to_task_id: string; label: string; agent_guidance: string }>
    // Per-node Task instance limit (including skipped instances); 0 uses 100.
    max_task_instances_per_node: number
  }
}
export type InputDraft = { name: string; file: File } | { name: string; uri: string }
export interface CreateWorkItemInput {
  inputs?: InputDraft[]
  definition_id: string; mode: Mode; title: string; goal: string
  context: string; constraints: string; acceptance_criteria: string; acceptance_mode: 'none' | 'agent' | 'human'; tags: string[]
}

// Admin issuance is separate from the console's business identity session.
// Uses the same Actor ID contract as ActorRef.
export interface CreateIdentityInput {
  id: string
  kind: 'human' | 'agent'
  role: string
}
export interface IssuedIdentityToken extends CreateIdentityInput {
  token: string
}
