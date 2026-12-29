package mcpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ScienJus/kairos/internal/application"
	"github.com/ScienJus/kairos/internal/artifactstore"
	"github.com/ScienJus/kairos/internal/domain"
	"github.com/ScienJus/kairos/internal/identity"
	"github.com/ScienJus/kairos/internal/repository"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestRequireOperationID(t *testing.T) {
	for _, value := range []string{"", " ", "\t"} {
		if err := requireOperationID(value); err == nil {
			t.Fatalf("requireOperationID(%q) unexpectedly succeeded", value)
		}
	}
	if err := requireOperationID("operation-1"); err != nil {
		t.Fatalf("requireOperationID valid value: %v", err)
	}
}

func TestMCPHeartbeatReportsCancelledWorkItemCode(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	service, _ := newMCPFixture(t)
	handler, err := New(service, identity.TrustedResolver{})
	if err != nil {
		t.Fatalf("new MCP handler: %v", err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	session := connectMCP(t, ctx, server.URL, http.Header{
		identity.HeaderActorID:   {"cancelled-worker"},
		identity.HeaderActorKind: {"agent"},
		identity.HeaderActorRole: {"backend"},
	})
	t.Cleanup(func() { _ = session.Close() })

	find := callTool[findWorkOutput](t, ctx, session, "find_work", findWorkInput{})
	workItemID := find.Candidates[0].WorkItem.ID
	planningClaim := callTool[coordinationClaimOutput](t, ctx, session, "claim_work_candidate", claimWorkCandidateInput{
		WorkItemID: workItemID, Kind: "empty_blackboard", OperationID: "claim-cancelled-planning",
	})
	created := callTool[taskOutput](t, ctx, session, "create_blackboard_task", createBlackboardTaskInput{
		WorkItemID: workItemID, CoordinationClaimID: planningClaim.Claim.ID, OperationID: "plan-cancelled-task",
		Title: "Stop after cancellation", Executor: "agent", AllowedRoles: []string{"backend"}, Tags: []string{},
	})
	claimed := callTool[claimOutput](t, ctx, session, "claim_task", claimTaskInput{
		TaskID: created.Task.ID, OperationID: "claim-cancelled-task",
	})
	_, err = service.CancelWorkItem(ctx, application.CancelWorkItemCommand{
		WorkItemID: domain.WorkItemID(workItemID),
		Identity:   identity.Identity{Actor: domain.ActorRef{Kind: domain.ActorHuman, ID: "operator"}},
		Reason:     "The request was superseded.",
	})
	if err != nil {
		t.Fatalf("cancel WorkItem: %v", err)
	}

	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "heartbeat_claim", Arguments: heartbeatClaimInput{
		TaskID: created.Task.ID, ClaimID: claimed.Claim.ID,
	}})
	if err != nil {
		t.Fatalf("call heartbeat_claim after cancellation: %v", err)
	}
	if !result.IsError || len(result.Content) != 1 {
		t.Fatalf("heartbeat_claim result = %+v, want one tool error", result)
	}
	message, ok := result.Content[0].(*mcp.TextContent)
	if !ok || !strings.HasPrefix(message.Text, workItemCancelledErrorCode+":") {
		t.Fatalf("heartbeat_claim error = %#v, want stable %q code", result.Content[0], workItemCancelledErrorCode)
	}
	initialized := session.InitializeResult()
	if initialized == nil || !strings.Contains(initialized.Instructions, workItemCancelledErrorCode) {
		t.Fatalf("server instructions do not describe %q: %#v", workItemCancelledErrorCode, initialized)
	}
}

func TestTrustedMCPBlackboardLifecycle(t *testing.T) {
	ctx := context.Background()
	service, _ := newMCPFixture(t, domain.WorkItemAcceptanceAgent)
	handler, err := New(service, identity.TrustedResolver{})
	if err != nil {
		t.Fatalf("new MCP handler: %v", err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	headers := http.Header{
		identity.HeaderActorID:   {"codex-backend"},
		identity.HeaderActorKind: {"agent"},
		identity.HeaderActorRole: {"backend"},
	}
	session := connectMCP(t, ctx, server.URL, headers)
	t.Cleanup(func() { _ = session.Close() })
	if initialized := session.InitializeResult(); initialized == nil || initialized.Instructions != serverInstructions {
		t.Fatalf("server instructions = %#v, want Kairos execution guidance", initialized)
	}

	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	wantTools := []string{
		"accept_blackboard_completion", "add_blackboard_child_task", "add_blackboard_relation", "claim_task", "claim_work_candidate",
		"create_artifact", "create_blackboard_task", "decompose_blackboard_task", "fail_task", "find_work",
		"get_task_context", "get_work_item_context", "heartbeat_claim", "heartbeat_coordination_claim", "read_artifact", "release_claim", "release_coordination_claim",
		"skip_blackboard_task", "submit_blackboard_completion", "submit_task", "upload_artifact",
	}
	gotTools := make([]string, 0, len(tools.Tools))
	for _, tool := range tools.Tools {
		gotTools = append(gotTools, tool.Name)
		if tool.Name == "read_artifact" && (tool.Annotations == nil || !tool.Annotations.ReadOnlyHint || tool.Annotations.OpenWorldHint == nil || *tool.Annotations.OpenWorldHint) {
			t.Fatal("read_artifact must be read-only and closed-world")
		}
		if tool.Name == "fail_task" {
			encoded, err := json.Marshal(tool.InputSchema)
			if err != nil {
				t.Fatal(err)
			}
			var schema struct {
				Properties map[string]struct {
					Enum []string `json:"enum"`
				} `json:"properties"`
			}
			if err := json.Unmarshal(encoded, &schema); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(schema.Properties["action"].Enum, []string{"retry", "await_human", "fail_work_item"}) {
				t.Fatalf("failure action schema: %s", encoded)
			}
		}
	}
	slices.Sort(gotTools)
	if !slices.Equal(gotTools, wantTools) {
		t.Fatalf("tools = %v, want %v", gotTools, wantTools)
	}
	toolPayload, err := json.Marshal(tools.Tools)
	if err != nil {
		t.Fatalf("marshal tool definitions: %v", err)
	}
	// Provenance groups add input/shared artifact schemas to get_task_context.
	if len(toolPayload) > 39_000 {
		t.Fatalf("tool definitions are %d bytes, want at most 39000", len(toolPayload))
	}
	prettyToolPayload, err := json.MarshalIndent(tools.Tools, "", "  ")
	if err != nil {
		t.Fatalf("marshal formatted tool definitions: %v", err)
	}
	if len(prettyToolPayload) > 92_000 {
		t.Fatalf("formatted tool definitions are %d bytes, want at most 92000", len(prettyToolPayload))
	}

	find := callTool[findWorkOutput](t, ctx, session, "find_work", findWorkInput{})
	if len(find.Candidates) != 1 || find.Candidates[0].Kind != string(application.WorkCandidateEmptyBlackboard) || find.Candidates[0].Task != nil {
		t.Fatalf("initial candidates = %+v, want one empty blackboard without a zero-value task", find.Candidates)
	}
	if find.Candidates[0].Definition.AgentInstructions == "" {
		t.Fatalf("empty blackboard definition = %+v", find.Candidates[0].Definition)
	}
	workItemID := find.Candidates[0].WorkItem.ID
	planningClaim := callTool[coordinationClaimOutput](t, ctx, session, "claim_work_candidate", claimWorkCandidateInput{
		WorkItemID: workItemID, Kind: "empty_blackboard", OperationID: "claim-planning-1",
	})

	created := callTool[taskOutput](t, ctx, session, "create_blackboard_task", createBlackboardTaskInput{
		WorkItemID: workItemID, CoordinationClaimID: planningClaim.Claim.ID, OperationID: "plan-task-1",
		Title: "Implement MCP lifecycle", Description: "Exercise the agent execution tools.",
		AcceptanceCriteria: "Task can be claimed and submitted through MCP.",
		Executor:           "agent", AllowedRoles: []string{"backend"}, Tags: []string{"mcp"},
	})
	if created.Task.ID == "" || created.Task.WorkItemID != workItemID {
		t.Fatalf("created task = %+v", created.Task)
	}
	retryTask := callTool[taskOutput](t, ctx, session, "create_blackboard_task", createBlackboardTaskInput{
		WorkItemID: workItemID, OperationID: "plan-task-2",
		Title: "Exercise failure recovery", Executor: "agent", AllowedRoles: []string{"backend"}, Tags: []string{"mcp"},
	})
	relation := callTool[relationOutput](t, ctx, session, "add_blackboard_relation", addBlackboardRelationInput{WorkItemID: workItemID, FromTaskID: created.Task.ID, ToTaskID: retryTask.Task.ID})
	if relation.Relation.FromTaskID != created.Task.ID || relation.Relation.ToTaskID != retryTask.Task.ID {
		t.Fatalf("relation = %+v", relation.Relation)
	}
	skippable := callTool[taskOutput](t, ctx, session, "create_blackboard_task", createBlackboardTaskInput{WorkItemID: workItemID, OperationID: "plan-task-3", Title: "Obsolete task", Executor: "agent", AllowedRoles: []string{"backend"}, Tags: []string{"mcp"}})
	skipped := callTool[taskOutput](t, ctx, session, "skip_blackboard_task", skipBlackboardTaskInput{TaskID: skippable.Task.ID, Reason: "Covered by the main lifecycle task."})
	if skipped.Task.Status != string(domain.TaskStatusSkipped) {
		t.Fatalf("skipped task = %+v", skipped.Task)
	}

	find = callTool[findWorkOutput](t, ctx, session, "find_work", findWorkInput{Tags: []string{"mcp"}})
	if len(find.Candidates) != 2 || find.Candidates[0].Task == nil || find.Candidates[1].Task == nil ||
		find.Candidates[0].Task.ID != created.Task.ID || find.Candidates[1].Task.ID != retryTask.Task.ID {
		t.Fatalf("planned candidates = %+v, want tasks %q and %q", find.Candidates, created.Task.ID, retryTask.Task.ID)
	}
	if find.Candidates[0].Definition.AgentInstructions == "" {
		t.Fatalf("task candidate definition = %+v", find.Candidates[0].Definition)
	}

	claimed := callTool[claimOutput](t, ctx, session, "claim_task", claimTaskInput{
		TaskID: created.Task.ID, OperationID: "claim-task-1",
	})
	if claimed.Claim.Executor.ID != "codex-backend" {
		t.Fatalf("claim executor = %+v", claimed.Claim.Executor)
	}

	taskContext := callTool[taskContextOutput](t, ctx, session, "get_task_context", taskContextInput{
		TaskID: created.Task.ID,
	})
	if taskContext.Task.Status != string(domain.TaskStatusWorking) || taskContext.Blackboard == nil {
		t.Fatalf("task context = %+v", taskContext)
	}
	encodedContext, err := json.Marshal(taskContext)
	if err != nil {
		t.Fatal(err)
	}
	var artifactFields map[string]json.RawMessage
	if err := json.Unmarshal(encodedContext, &artifactFields); err != nil {
		t.Fatal(err)
	}
	if taskContext.WorkItem.Inputs == nil || len(taskContext.WorkItem.Inputs) != 0 {
		t.Fatalf("empty work_item.inputs should be []: %s", encodedContext)
	}
	for _, field := range []string{"staged_artifacts", "input_artifacts", "shared_artifacts"} {
		if string(artifactFields[field]) != "[]" {
			t.Fatalf("%s = %s, want []", field, artifactFields[field])
		}
	}
	if _, exists := artifactFields["artifacts"]; exists {
		t.Fatal("obsolete flat execution artifact field is present")
	}
	if taskContext.Blackboard.CurrentTaskID != created.Task.ID {
		t.Fatalf("blackboard current_task_id = %q, want %q", taskContext.Blackboard.CurrentTaskID, created.Task.ID)
	}
	if len(taskContext.Blackboard.Tasks) != 2 || taskContext.Blackboard.Tasks[0].ID != retryTask.Task.ID || taskContext.Blackboard.Tasks[1].ID != skippable.Task.ID {
		t.Fatalf("blackboard context duplicated current Task: %+v", taskContext.Blackboard.Tasks)
	}
	if !taskContext.Blackboard.CanDecompose {
		t.Fatalf("freshly claimed task cannot decompose: %+v", taskContext.Blackboard)
	}
	released := callTool[releasedOutput](t, ctx, session, "release_claim", releaseClaimInput{
		TaskID: created.Task.ID, ClaimID: claimed.Claim.ID,
		Reason: "Waiting for dependency access",
	})
	if !released.Released {
		t.Fatal("release_claim did not acknowledge release")
	}
	claimed = callTool[claimOutput](t, ctx, session, "claim_task", claimTaskInput{
		TaskID: created.Task.ID, OperationID: "claim-task-2",
	})
	missingOperation, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "create_artifact", Arguments: createArtifactInput{
		TaskID: created.Task.ID, ClaimID: claimed.Claim.ID, Name: "missing-operation", URI: "https://example.test/missing-operation",
	}})
	if err != nil {
		t.Fatalf("call create_artifact without operation_id: %v", err)
	}
	if !missingOperation.IsError {
		t.Fatal("create_artifact without operation_id unexpectedly succeeded")
	}
	artifactContent := []byte("managed MCP artifact content\x00\xff")
	uploaded := callTool[artifactOutput](t, ctx, session, "upload_artifact", uploadArtifactInput{
		TaskID: created.Task.ID, ClaimID: claimed.Claim.ID, OperationID: "upload-task-artifact-1",
		Name: "managed-report", ContentBase64: base64.StdEncoding.EncodeToString(artifactContent),
	})
	if uploaded.Artifact.URI[:len("kairos://")] != "kairos://" {
		t.Fatalf("uploaded Artifact URI = %q", uploaded.Artifact.URI)
	}

	submitted := callTool[submissionOutput](t, ctx, session, "submit_task", submitTaskInput{
		TaskID: created.Task.ID, ClaimID: claimed.Claim.ID,
		Result: "MCP lifecycle verified end to end.", ArtifactIDs: []string{uploaded.Artifact.ID},
	})
	if submitted.Submission.TaskID != created.Task.ID {
		t.Fatalf("submission = %+v", submitted.Submission)
	}

	retryClaim := callTool[claimOutput](t, ctx, session, "claim_task", claimTaskInput{
		TaskID: retryTask.Task.ID, OperationID: "claim-retry-task-1",
	})
	for _, action := range []string{"reopen", "fail_task", "await_human"} {
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "fail_task", Arguments: failTaskInput{
			TaskID: retryTask.Task.ID, ClaimID: retryClaim.Claim.ID, Action: action, Reason: "Must reject without ending Claim",
		}})
		if err == nil && !result.IsError {
			t.Fatalf("invalid Blackboard failure action %q succeeded", action)
		}
	}
	failure := callTool[failureOutput](t, ctx, session, "fail_task", failTaskInput{
		TaskID: retryTask.Task.ID, ClaimID: retryClaim.Claim.ID,
		Action: "retry",
		Reason: "First attempt found missing context.", RetryPrompt: "Use the complete Blackboard context on retry.",
	})
	if failure.Failure.Action != string(domain.TaskFailureRetry) {
		t.Fatalf("failure = %+v", failure.Failure)
	}
	retryClaim = callTool[claimOutput](t, ctx, session, "claim_task", claimTaskInput{
		TaskID: retryTask.Task.ID, OperationID: "claim-retry-task-2",
	})
	callTool[submissionOutput](t, ctx, session, "submit_task", submitTaskInput{
		TaskID: retryTask.Task.ID, ClaimID: retryClaim.Claim.ID,
		Result: "Failure recovery verified.",
	})

	taskContext = callTool[taskContextOutput](t, ctx, session, "get_task_context", taskContextInput{
		TaskID: retryTask.Task.ID,
	})
	if taskContext.Task.Status != string(domain.TaskStatusCompleted) || taskContext.WorkItem.Status != string(domain.WorkItemStatusOpen) || len(taskContext.Task.Failures) != 1 {
		t.Fatalf("converged context = %+v", taskContext)
	}
	if len(taskContext.SharedArtifacts) != 1 || len(taskContext.SharedArtifacts[0].Artifacts) != 1 || taskContext.SharedArtifacts[0].Artifacts[0].ID != uploaded.Artifact.ID || taskContext.SharedArtifacts[0].TaskID != uploaded.Artifact.TaskID || taskContext.SharedArtifacts[0].SubmissionID == "" || taskContext.SharedArtifacts[0].ReviewStatus != "none" || taskContext.SharedArtifacts[0].SubmittedAt == "" {
		t.Fatalf("MCP shared artifact provenance = %+v", taskContext.SharedArtifacts)
	}
	find = callTool[findWorkOutput](t, ctx, session, "find_work", findWorkInput{Tags: []string{"mcp"}})
	if len(find.Candidates) != 1 || find.Candidates[0].Kind != string(application.WorkCandidateBlackboardCompletion) {
		t.Fatalf("completion candidates = %+v", find.Candidates)
	}
	completionClaim := callTool[coordinationClaimOutput](t, ctx, session, "claim_work_candidate", claimWorkCandidateInput{
		WorkItemID: workItemID, Kind: "blackboard_completion", OperationID: "claim-completion-1",
	})
	completion := callTool[workItemOutput](t, ctx, session, "submit_blackboard_completion", submitBlackboardCompletionInput{
		WorkItemID: workItemID, CoordinationClaimID: completionClaim.Claim.ID, Result: "MCP lifecycle and recovery verified.",
	})
	if completion.WorkItem.Status != string(domain.WorkItemStatusAwaitingAgentAcceptance) {
		t.Fatalf("completion = %+v", completion.WorkItem)
	}
	find = callTool[findWorkOutput](t, ctx, session, "find_work", findWorkInput{Tags: []string{"mcp"}})
	if len(find.Candidates) != 1 || find.Candidates[0].Kind != string(application.WorkCandidateWorkItemAcceptance) {
		t.Fatalf("acceptance candidates = %+v", find.Candidates)
	}
	acceptanceClaim := callTool[coordinationClaimOutput](t, ctx, session, "claim_work_candidate", claimWorkCandidateInput{
		WorkItemID: workItemID, Kind: "work_item_acceptance", OperationID: "claim-acceptance-1",
	})
	accepted := callTool[workItemOutput](t, ctx, session, "accept_blackboard_completion", acceptBlackboardCompletionInput{
		WorkItemID: workItemID, CoordinationClaimID: acceptanceClaim.Claim.ID,
	})
	if accepted.WorkItem.Status != string(domain.WorkItemStatusCompleted) || accepted.WorkItem.Result != completion.WorkItem.Result {
		t.Fatalf("accepted completion = %+v", accepted.WorkItem)
	}
	workItemContext := callTool[workItemContextOutput](t, ctx, session, "get_work_item_context", workItemContextInput{
		WorkItemID: workItemID,
	})
	if workItemContext.WorkItem.Status != string(domain.WorkItemStatusCompleted) || workItemContext.WorkItem.Result == "" || len(workItemContext.Tasks) != 3 || len(workItemContext.Artifacts) != 1 || workItemContext.Artifacts[0].ID != uploaded.Artifact.ID {
		t.Fatalf("completed work item context = %+v", workItemContext)
	}
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "read_artifact", Arguments: readArtifactInput{ArtifactID: uploaded.Artifact.ID}})
	if err != nil || result.IsError {
		t.Fatalf("read committed binary via MCP: %v, %v", result, err)
	}
	binary, ok := result.StructuredContent.(map[string]any)
	if !ok || binary["encoding"] != "base64" || binary["content"] != base64.StdEncoding.EncodeToString(artifactContent) || binary["next_offset"] != nil {
		t.Fatalf("binary content: %v", binary)
	}
	storedArtifact, content, err := service.OpenArtifact(ctx, domain.ArtifactID(uploaded.Artifact.ID), identity.Identity{Actor: domain.ActorRef{Kind: domain.ActorAgent, ID: "codex-backend"}, Role: "backend"})
	if err != nil {
		t.Fatalf("open uploaded Artifact %q: %v", uploaded.Artifact.ID, err)
	}
	downloaded, readErr := io.ReadAll(content)
	content.Close()
	if readErr != nil || !bytes.Equal(downloaded, artifactContent) || storedArtifact.SubmissionID == nil {
		t.Fatalf("downloaded Artifact = %q, read error = %v, metadata = %#v", downloaded, readErr, storedArtifact)
	}
	find = callTool[findWorkOutput](t, ctx, session, "find_work", findWorkInput{Tags: []string{"mcp"}})
	if find.Candidates == nil || len(find.Candidates) != 0 {
		t.Fatalf("terminal candidate list = %#v, want non-nil empty list", find.Candidates)
	}
}

func TestTaskContextViewIncludesOptionalWorkflowRelationGuidance(t *testing.T) {
	t.Parallel()
	target := domain.WorkflowTaskDefinition{
		ID: "verify", Title: "Verify", Executor: domain.ExecutorAgent,
		Execution: domain.ExecutionOptional, ReviewPolicy: domain.ReviewNone,
	}
	view := taskContextView(application.TaskExecutionContext{
		Workflow: &application.WorkflowExecutionContext{ChoiceGroups: []application.WorkflowChoiceOption{{
			ID: "exit:implement", Kind: domain.WorkflowChoiceGroupExit,
			Targets: []domain.WorkflowTaskDefinition{target},
			Relations: []application.WorkflowChoiceRelation{{
				RelationID: "implement-verify", Target: target, Label: "Needs verification",
				AgentGuidance: "Keep this step when behavior changed.",
			}},
		}}},
	})
	if view.Workflow == nil || len(view.Workflow.ChoiceGroups) != 1 {
		t.Fatalf("workflow context = %#v", view.Workflow)
	}
	targets := view.Workflow.ChoiceGroups[0].Targets
	if len(targets) != 1 || targets[0].ID != "verify" || targets[0].RelationGuidance != "Keep this step when behavior changed." {
		t.Fatalf("workflow relation guidance = %#v", targets)
	}
}

func TestAuthenticatedMCPRequiresBearerAndUsesManagedIdentity(t *testing.T) {
	ctx := context.Background()
	service, repo := newMCPFixtureWithInputs(t, []application.WorkItemInputSpec{{Name: "brief", File: strings.NewReader("original text")}})
	identityService, err := identity.NewService(repo, mcpClock{}, identity.SecureTokenGenerator{})
	if err != nil {
		t.Fatalf("new identity service: %v", err)
	}
	issued, err := identityService.CreateIdentity(ctx, domain.ActorRef{Kind: domain.ActorAgent, ID: "authenticated-agent"}, "backend")
	if err != nil {
		t.Fatalf("create identity: %v", err)
	}
	handler, err := New(service, identity.AuthenticatedResolver{Authenticator: identityService})
	if err != nil {
		t.Fatalf("new authenticated MCP handler: %v", err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL, bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{}}`))
	if err != nil {
		t.Fatalf("new unauthenticated request: %v", err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatalf("send unauthenticated request: %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		body, _ := io.ReadAll(response.Body)
		t.Fatalf("unauthenticated status = %d, want 401: %s", response.StatusCode, body)
	}

	session := connectMCP(t, ctx, server.URL, http.Header{"Authorization": {"Bearer " + issued.Token}})
	t.Cleanup(func() { _ = session.Close() })
	if initialized := session.InitializeResult(); initialized == nil || initialized.Instructions != serverInstructions {
		t.Fatalf("identity instructions = %#v, want native Agent guidance", initialized)
	}
	find := callTool[findWorkOutput](t, ctx, session, "find_work", findWorkInput{})
	if len(find.Candidates) != 1 || find.Candidates[0].Kind != string(application.WorkCandidateEmptyBlackboard) {
		t.Fatalf("authenticated candidates = %+v", find.Candidates)
	}
	planningClaim := callTool[coordinationClaimOutput](t, ctx, session, "claim_work_candidate", claimWorkCandidateInput{
		WorkItemID: find.Candidates[0].WorkItem.ID, Kind: "empty_blackboard", OperationID: "authenticated-coordination-1",
		ExecutorToken: mcpExecutorToken(1),
	})
	coordSession := connectMCP(t, ctx, server.URL, http.Header{"Authorization": {"Bearer " + mcpExecutorToken(1)}})
	t.Cleanup(func() { _ = coordSession.Close() })
	assertExecutorInstructions(t, coordSession, coordinationExecutorInstructions)
	assertMCPTools(t, ctx, coordSession, []string{"get_task_context", "get_work_item_context", "read_artifact"})
	planning := callTool[workItemContextOutput](t, ctx, coordSession, "get_work_item_context", workItemContextInput{WorkItemID: find.Candidates[0].WorkItem.ID})
	if len(planning.WorkItem.Inputs) != 1 || planning.WorkItem.Inputs[0].Name != "brief" || len(planning.Artifacts) != 0 {
		t.Fatalf("planning inputs: %+v", planning)
	}
	read := readArtifactInput{ArtifactID: string(planning.WorkItem.Inputs[0].ID)}
	assertOriginal := func(session *mcp.ClientSession) {
		t.Helper()
		result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "read_artifact", Arguments: read})
		if err != nil || result.IsError || len(result.Content) != 1 {
			t.Fatalf("read original: %+v %v", result, err)
		}
		var got readArtifactOutput
		if err := json.Unmarshal([]byte(result.Content[0].(*mcp.TextContent).Text), &got); err != nil || got.Content != "original text" || got.Encoding != "utf-8" || got.NextOffset != nil {
			t.Fatalf("input bytes: %+v %v", got, err)
		}
	}
	assertOriginal(coordSession)

	created := callTool[taskOutput](t, ctx, session, "create_blackboard_task", createBlackboardTaskInput{
		WorkItemID: find.Candidates[0].WorkItem.ID, CoordinationClaimID: planningClaim.Claim.ID, OperationID: "authenticated-plan-1",
		Title: "Authenticated task", Executor: "agent", AllowedRoles: []string{"backend"},
	})
	claimed := callTool[claimOutput](t, ctx, session, "claim_task", claimTaskInput{
		TaskID: created.Task.ID, OperationID: "authenticated-claim-1", ExecutorToken: mcpExecutorToken(2),
	})
	if claimed.Claim.Executor.ID != "authenticated-agent" || claimed.Claim.Executor.Kind != string(domain.ActorAgent) {
		t.Fatalf("authenticated claim executor = %+v", claimed.Claim.Executor)
	}
	taskSession := connectMCP(t, ctx, server.URL, http.Header{"Authorization": {"Bearer " + mcpExecutorToken(2)}})
	t.Cleanup(func() { _ = taskSession.Close() })
	assertExecutorInstructions(t, taskSession, taskExecutorInstructions)
	assertMCPTools(t, ctx, taskSession, []string{
		"add_blackboard_child_task", "add_blackboard_relation", "create_artifact", "create_blackboard_task",
		"get_task_context", "get_work_item_context", "read_artifact", "upload_artifact",
	})
	execution := callTool[taskContextOutput](t, ctx, taskSession, "get_task_context", taskContextInput{TaskID: created.Task.ID})
	if len(execution.WorkItem.Inputs) != 1 || execution.WorkItem.Inputs[0] != planning.WorkItem.Inputs[0] || len(execution.SharedArtifacts)+len(execution.StagedArtifacts)+len(execution.InputArtifacts) != 0 {
		t.Fatalf("execution inputs: %+v", execution)
	}
	assertOriginal(taskSession)
	// The planning Claim ended when the first Task was created.
	if got, err := coordSession.CallTool(ctx, &mcp.CallToolParams{Name: "read_artifact", Arguments: read}); err == nil && !got.IsError {
		t.Fatal("ended coordination credential retained input access")
	}

	nativeSession := connectMCP(t, ctx, server.URL, http.Header{"Authorization": {"Bearer " + issued.Token}})
	t.Cleanup(func() { _ = nativeSession.Close() })
	if initialized := nativeSession.InitializeResult(); initialized == nil || initialized.Instructions != serverInstructions {
		t.Fatalf("identity instructions after Executor sessions = %#v, want native Agent guidance", initialized)
	}
}

func assertExecutorInstructions(t *testing.T, session *mcp.ClientSession, want string) {
	t.Helper()
	initialized := session.InitializeResult()
	if initialized == nil || initialized.Instructions != want {
		t.Fatalf("Executor instructions = %#v, want %q", initialized, want)
	}
	for _, name := range []string{"find_work", "claim_task", "claim_work_candidate", "heartbeat_claim", "heartbeat_coordination_claim", "submit_task", "fail_task", "release_claim", "release_coordination_claim", "decompose_blackboard_task", "skip_blackboard_task", "submit_blackboard_completion", "accept_blackboard_completion"} {
		if strings.Contains(initialized.Instructions, name) {
			t.Errorf("Executor instructions reference unavailable tool %q", name)
		}
	}
	if want == coordinationExecutorInstructions {
		for _, name := range []string{"create_artifact", "upload_artifact", "create_blackboard_task", "add_blackboard_relation", "add_blackboard_child_task"} {
			if strings.Contains(initialized.Instructions, name) {
				t.Errorf("Coordination Executor instructions reference write tool %q", name)
			}
		}
	}
}

func mcpExecutorToken(seed byte) string {
	return identity.ExecutorTokenPrefix + base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{seed}, 32))
}

func assertMCPTools(t *testing.T, ctx context.Context, session *mcp.ClientSession, want []string) {
	t.Helper()
	result, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("list MCP tools: %v", err)
	}
	got := make([]string, 0, len(result.Tools))
	for _, tool := range result.Tools {
		got = append(got, tool.Name)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("MCP tools = %v, want %v", got, want)
	}
}

func TestMCPBlackboardPlanningTools(t *testing.T) {
	ctx := context.Background()
	service, _ := newMCPFixture(t)
	handler, err := New(service, identity.TrustedResolver{})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	session := connectMCP(t, ctx, server.URL, http.Header{identity.HeaderActorID: {"planner"}, identity.HeaderActorKind: {"agent"}, identity.HeaderActorRole: {"backend"}})
	t.Cleanup(func() { _ = session.Close() })
	find := callTool[findWorkOutput](t, ctx, session, "find_work", findWorkInput{})
	workItemID := find.Candidates[0].WorkItem.ID
	planningClaim := callTool[coordinationClaimOutput](t, ctx, session, "claim_work_candidate", claimWorkCandidateInput{WorkItemID: workItemID, Kind: "empty_blackboard", OperationID: "claim-parent-planning"})
	parent := callTool[taskOutput](t, ctx, session, "create_blackboard_task", createBlackboardTaskInput{WorkItemID: workItemID, CoordinationClaimID: planningClaim.Claim.ID, OperationID: "parent-1", Title: "Aggregate", Executor: "agent", AllowedRoles: []string{"backend"}})
	claim := callTool[claimOutput](t, ctx, session, "claim_task", claimTaskInput{TaskID: parent.Task.ID, OperationID: "parent-claim-1"})
	decomposed := callTool[decompositionOutput](t, ctx, session, "decompose_blackboard_task", decomposeBlackboardTaskInput{TaskID: parent.Task.ID, ClaimID: claim.Claim.ID, OperationID: "decompose-1", Children: []addBlackboardChildSpec{{Title: "Child one", Executor: "agent", AllowedRoles: []string{"backend"}}, {Title: "Child two", Executor: "agent", AllowedRoles: []string{"backend"}}}})
	if decomposed.Parent.Status != string(domain.TaskStatusWaitingChildren) || len(decomposed.Children) != 2 {
		t.Fatalf("decomposition = %+v", decomposed)
	}
	child := callTool[taskOutput](t, ctx, session, "add_blackboard_child_task", addBlackboardChildTaskInput{ParentTaskID: parent.Task.ID, OperationID: "child-append-1", Task: addBlackboardChildSpec{Title: "Child three", Executor: "agent", AllowedRoles: []string{"backend"}}})
	if child.Task.ParentTaskID == nil || *child.Task.ParentTaskID != parent.Task.ID {
		t.Fatalf("child = %+v", child.Task)
	}

	secondService, _ := newMCPFixture(t)
	secondHandler, err := New(secondService, identity.TrustedResolver{})
	if err != nil {
		t.Fatal(err)
	}
	secondServer := httptest.NewServer(secondHandler)
	t.Cleanup(secondServer.Close)
	secondSession := connectMCP(t, ctx, secondServer.URL, http.Header{identity.HeaderActorID: {"planner"}, identity.HeaderActorKind: {"agent"}, identity.HeaderActorRole: {"backend"}})
	t.Cleanup(func() { _ = secondSession.Close() })
	empty := callTool[findWorkOutput](t, ctx, secondSession, "find_work", findWorkInput{})
	emptyClaim := callTool[coordinationClaimOutput](t, ctx, secondSession, "claim_work_candidate", claimWorkCandidateInput{WorkItemID: empty.Candidates[0].WorkItem.ID, Kind: "empty_blackboard", OperationID: "claim-empty-completion"})
	completed := callTool[workItemOutput](t, ctx, secondSession, "submit_blackboard_completion", submitBlackboardCompletionInput{WorkItemID: empty.Candidates[0].WorkItem.ID, CoordinationClaimID: emptyClaim.Claim.ID, Result: "No execution task was required."})
	if completed.WorkItem.Status != string(domain.WorkItemStatusCompleted) {
		t.Fatalf("completed = %+v", completed.WorkItem)
	}
}

func newMCPFixture(t *testing.T, acceptanceModes ...domain.WorkItemAcceptanceMode) (*application.Service, *repository.SQLRepository) {
	t.Helper()
	return newMCPFixtureWithInputs(t, nil, acceptanceModes...)
}

func newMCPFixtureWithInputs(t *testing.T, inputs []application.WorkItemInputSpec, acceptanceModes ...domain.WorkItemAcceptanceMode) (*application.Service, *repository.SQLRepository) {
	t.Helper()
	ctx := context.Background()
	repo, err := repository.OpenSQLite(ctx, filepath.Join(t.TempDir(), "mcp.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = repo.Close() })
	service, err := application.NewService(repo, mcpClock{}, &mcpIDs{})
	if err != nil {
		t.Fatalf("new application service: %v", err)
	}
	localArtifacts, err := artifactstore.NewLocal(privateArtifactDir(t))
	if err != nil {
		t.Fatalf("new local Artifact Store: %v", err)
	}
	if err := service.ConfigureArtifactStore(localArtifacts); err != nil {
		t.Fatalf("configure Artifact Store: %v", err)
	}
	setup := identity.Identity{Actor: domain.ActorRef{Kind: domain.ActorHuman, ID: "setup"}}
	definition, err := service.CreateBlackboardDefinition(ctx, application.CreateBlackboardDefinitionCommand{
		Identity: setup,
		Metadata: application.DefinitionMetadataCommand{
			ID: "mcp-blackboard", Name: "MCP Blackboard",
			AgentInstructions: "Plan missing tasks, then claim and complete executable work.",
			SuggestedTags:     []string{"mcp"},
		},
	})
	if err != nil {
		t.Fatalf("create blackboard definition: %v", err)
	}
	acceptanceMode := domain.WorkItemAcceptanceNone
	if len(acceptanceModes) > 0 {
		acceptanceMode = acceptanceModes[0]
	}
	_, err = service.CreateWorkItem(ctx, application.CreateWorkItemCommand{
		Definition: definition.Binding(), Identity: setup, Inputs: inputs, OperationID: "fixture-work",
		Title: "MCP end-to-end", Goal: "Prove an agent can plan and execute through MCP.", Tags: []string{"mcp"}, AcceptanceMode: acceptanceMode,
	})
	if err != nil {
		t.Fatalf("create work item: %v", err)
	}
	return service, repo
}

func connectMCP(t *testing.T, ctx context.Context, endpoint string, headers http.Header) *mcp.ClientSession {
	t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "kairos-test", Version: "v1"}, &mcp.ClientOptions{
		Capabilities: &mcp.ClientCapabilities{},
	})
	httpClient := &http.Client{Transport: headerTransport{base: http.DefaultTransport, headers: headers}}
	transport := &mcp.StreamableClientTransport{
		Endpoint: endpoint, HTTPClient: httpClient, MaxRetries: -1, DisableStandaloneSSE: true,
	}
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		t.Fatalf("connect MCP client: %v", err)
	}
	return session
}

func callTool[T any](t *testing.T, ctx context.Context, session *mcp.ClientSession, name string, input any) T {
	t.Helper()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: input})
	if err != nil {
		t.Fatalf("call tool %s: %v", name, err)
	}
	if result.IsError {
		t.Fatalf("tool %s returned error: %+v", name, result.Content)
	}
	if len(result.Content) != 1 {
		t.Fatalf("tool %s content blocks = %d, want one concise summary", name, len(result.Content))
	}
	text, ok := result.Content[0].(*mcp.TextContent)
	if !ok || len(text.Text) == 0 || len(text.Text) > 256 || text.Text[0] == '{' {
		t.Fatalf("tool %s content is not a concise summary: %#v", name, result.Content[0])
	}
	payload, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatalf("marshal %s structured content: %v", name, err)
	}
	var output T
	if err := json.Unmarshal(payload, &output); err != nil {
		t.Fatalf("decode %s structured content %s: %v", name, payload, err)
	}
	return output
}

type headerTransport struct {
	base    http.RoundTripper
	headers http.Header
}

func (t headerTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	clone.Header = request.Header.Clone()
	for name, values := range t.headers {
		for _, value := range values {
			clone.Header.Add(name, value)
		}
	}
	return t.base.RoundTrip(clone)
}

type mcpClock struct{}

func privateArtifactDir(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "artifacts")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatalf("create private artifact root: %v", err)
	}
	return root
}

func (mcpClock) Now() time.Time { return time.Date(2026, 8, 16, 12, 0, 0, 0, time.UTC) }

type mcpIDs struct{ next atomic.Uint64 }

func (g *mcpIDs) NewID() string { return fmt.Sprintf("mcp-%d", g.next.Add(1)) }

func TestMCPWorkItemFailureView(t *testing.T) {
	for _, failure := range []*domain.WorkItemFailure{nil, {Kind: domain.FailureWorkflowTaskInstanceLimit, Message: "节点达到上限", WorkflowTaskID: "dev", TaskInstances: 10, Limit: 10}} {
		view := workItemLifecycleViewFrom(application.ContextWorkItem{WorkItem: domain.WorkItem{Failure: failure, WorkflowMaxTaskInstancesPerNode: 20}, Inputs: []application.WorkItemInput{}})
		data, err := json.Marshal(view)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		if string(fields["inputs"]) != "[]" {
			t.Fatalf("empty work item inputs: %s", fields["inputs"])
		}
		if _, ok := fields["failure"]; !ok {
			t.Fatal("MCP omits failure field")
		}
		if failure == nil && string(fields["failure"]) != "null" {
			t.Fatalf("empty failure: %s", fields["failure"])
		}
		if failure != nil {
			var got domain.WorkItemFailure
			if err := json.Unmarshal(fields["failure"], &got); err != nil || got != *failure {
				t.Fatalf("failure projection: %+v / %v", got, err)
			}
		}
		if string(fields["workflow_max_task_instances_per_node"]) != "20" {
			t.Fatal("MCP omits effective override")
		}
	}
}

func TestMCPRecoveryContextPreservesOperatorInstructions(t *testing.T) {
	source := domain.WorkItemID("failed-source")
	notes := strings.Repeat("界", domain.MaxHistoryTextBytes/3) + "xx"
	work := domain.WorkItem{Context: "Original context", StartedOverFromWorkItemID: &source, StartOverContext: "Failure and external references", RecoveryInstructions: notes}
	previous := domain.TaskID("old-attempt")
	task := domain.Task{Description: "Original task", RetryOfTaskID: &previous, RetryContext: "Previous attempt failure", RetryInstructions: notes}
	taskContext := taskContextView(application.TaskExecutionContext{WorkItem: application.ContextWorkItem{WorkItem: work}, Task: task})
	workContext := workItemContextView(application.WorkItemExecutionContext{WorkItem: application.ContextWorkItem{WorkItem: work}, Tasks: []domain.Task{task}})
	for _, context := range []string{taskContext.WorkItem.Context, workContext.WorkItem.Context} {
		for _, fragment := range []string{work.Context, work.StartOverContext, notes} {
			if !strings.Contains(context, fragment) {
				t.Fatal("MCP context tool lost WorkItem recovery context")
			}
		}
	}
	for _, description := range []string{taskContext.Task.Description, workContext.Tasks[0].Description} {
		for _, fragment := range []string{task.Description, task.RetryContext, notes} {
			if !strings.Contains(description, fragment) {
				t.Fatal("MCP lost Task retry context")
			}
		}
	}
	discovery := findWorkView([]application.WorkCandidate{
		{Kind: application.WorkCandidateTask, WorkItem: work, Task: &task},
		{Kind: application.WorkCandidateTask, WorkItem: work, Task: &task},
	})
	for _, candidate := range discovery.Candidates {
		if candidate.WorkItem.Context != work.Context || candidate.Task.Description != task.Description {
			t.Fatal("discovery must retain original context without recovery expansion")
		}
	}
	payload, err := json.Marshal(discovery)
	if err != nil {
		t.Fatal(err)
	}
	for _, fragment := range []string{work.StartOverContext, task.RetryContext, notes} {
		if strings.Contains(string(payload), fragment) {
			t.Fatal("find_work leaked generated recovery context into candidate batch")
		}
	}
}

func TestMCPRejectsReservedActorIDBeforeDispatch(t *testing.T) {
	service, _ := newMCPFixture(t)
	handler, err := New(service, identity.TrustedResolver{})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{".", ".."} {
		request := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`))
		request.Header.Set(identity.HeaderActorID, id)
		request.Header.Set(identity.HeaderActorRole, "developer")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("reserved actor ID accepted: status %d", response.Code)
		}
	}
}
