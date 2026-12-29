package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ScienJus/kairos/internal/domain"
)

// CreateWorkItemCommand creates one concrete unit of work using the latest Definition.
type CreateWorkItemCommand struct {
	Definition  domain.DefinitionBinding
	Identity    Identity
	OperationID string

	Title              string
	Goal               string
	Context            string
	Constraints        string
	AcceptanceCriteria string
	AcceptanceMode     domain.WorkItemAcceptanceMode
	Tags               []string
	Inputs             []WorkItemInputSpec `json:",omitempty"`
}

// CreateWorkItem resolves the latest version and binds the WorkItem to it.
// Workflow start Tasks are created in the same transaction.
func (s *Service) CreateWorkItem(ctx context.Context, command CreateWorkItemCommand) (domain.WorkItem, error) {
	if err := command.Identity.Validate(); err != nil {
		return domain.WorkItem{}, err
	}
	if strings.TrimSpace(string(command.Definition.ID)) == "" || !command.Definition.Mode.Valid() {
		return domain.WorkItem{}, invalidCommand("definition id and mode are required")
	}
	if command.AcceptanceMode == "" {
		command.AcceptanceMode = domain.WorkItemAcceptanceNone
	}
	if command.Definition.Mode == domain.CoordinationModeWorkflow && command.AcceptanceMode != domain.WorkItemAcceptanceNone {
		return domain.WorkItem{}, invalidCommand("acceptance mode is only supported for blackboards")
	}
	if !command.AcceptanceMode.Valid() {
		return domain.WorkItem{}, invalidCommand("unsupported acceptance mode %q", command.AcceptanceMode)
	}

	if command.Identity.Executor != nil {
		return domain.WorkItem{}, ErrForbidden
	}
	inputs, uploads, err := s.prepareWorkItemInputs(command)
	if err != nil {
		return domain.WorkItem{}, err
	}

	// Resolve the immutable Definition once, before registering any files.
	// Without files this runs in the normal creation transaction.
	var workflow *domain.WorkflowDefinition
	var workItem domain.WorkItem
	prepare := func(store WriteStore) error {
		if len(uploads) > 0 {
			// Leave existing operations to replayableCreate. Retrying must not
			// write another copy or require the latest Definition to be valid.
			if _, err := store.GetIdempotencyRecord(command.Identity.Actor, command.OperationID); !errors.Is(err, ErrNotFound) {
				return err
			}
		}
		var binding domain.DefinitionBinding
		switch command.Definition.Mode {
		case domain.CoordinationModeWorkflow:
			definition, err := store.GetLatestWorkflowDefinition(command.Definition.ID)
			if err != nil {
				return fmt.Errorf("get latest workflow definition: %w", err)
			}
			if err := definition.Validate(); err != nil {
				return fmt.Errorf("validate workflow definition: %w", err)
			}
			workflow = &definition
			binding = definition.Binding()
		case domain.CoordinationModeBlackboard:
			definition, err := store.GetLatestBlackboardDefinition(command.Definition.ID)
			if err != nil {
				return fmt.Errorf("get latest blackboard definition: %w", err)
			}
			if err := definition.Validate(); err != nil {
				return fmt.Errorf("validate blackboard definition: %w", err)
			}
			binding = definition.Binding()
		default:
			return invalidCommand("unsupported coordination mode %q", command.Definition.Mode)
		}

		id, err := s.newID("work item id")
		if err != nil {
			return err
		}
		now := s.clock.Now()
		workItem = domain.WorkItem{
			ID:                 domain.WorkItemID(id),
			Definition:         binding,
			Status:             domain.WorkItemStatusOpen,
			Title:              strings.TrimSpace(command.Title),
			Goal:               strings.TrimSpace(command.Goal),
			Context:            strings.TrimSpace(command.Context),
			Constraints:        strings.TrimSpace(command.Constraints),
			AcceptanceCriteria: strings.TrimSpace(command.AcceptanceCriteria),
			AcceptanceMode:     command.AcceptanceMode,
			Tags:               append([]string(nil), command.Tags...),
			CreatedAt:          now,
			UpdatedAt:          now,
		}
		if err := workItem.Validate(); err != nil {
			return err
		}
		return s.registerInputBlobs(store, uploads)
	}

	if len(uploads) > 0 {
		// Exclude GC while the registered blobs have no committed references.
		s.artifactStoreMu.Lock()
		defer s.artifactStoreMu.Unlock()
		if s.artifactStore == nil {
			return domain.WorkItem{}, invalidCommand("artifact store is not configured")
		}
		if err := s.repository.Update(ctx, prepare); err != nil {
			return domain.WorkItem{}, err
		}
		if workItem.ID != "" {
			if err := s.writeInputFiles(ctx, uploads); err != nil {
				return domain.WorkItem{}, err
			}
		}
	}

	request := struct {
		CreateWorkItemCommand
		Uploads []inputUpload `json:",omitempty"`
	}{command, uploads}
	err = s.replayableCreate(ctx, command.Identity, command.OperationID, "create_work_item", request, &workItem, func(store WriteStore) error {
		if len(uploads) == 0 {
			if err := prepare(store); err != nil {
				return err
			}
		}
		if err := store.CreateWorkItem(workItem); err != nil {
			return fmt.Errorf("create work item: %w", err)
		}
		if err := s.createWorkItemInputs(store, workItem, inputs); err != nil {
			return err
		}
		actor := command.Identity.Actor
		if err := s.appendEvent(store, workItem.ID, nil, domain.WorkItemEventWorkItemCreated, string(workItem.ID), &actor, ""); err != nil {
			return err
		}

		if workflow != nil {
			if err := s.createWorkflowStartTasks(store, workItem, *workflow, actor); err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return domain.WorkItem{}, err
	}
	return workItem, nil
}

func (s *Service) newWorkflowTask(
	workItemID domain.WorkItemID,
	definition domain.WorkflowTaskDefinition,
	activationID domain.WorkflowTaskActivationID,
	position int64,
	now time.Time,
) (domain.Task, error) {
	id, err := s.newID("task id")
	if err != nil {
		return domain.Task{}, err
	}
	workflowTaskID := definition.ID
	execution := definition.Execution
	review := definition.ReviewPolicy
	task := domain.Task{
		ID:                   domain.TaskID(id),
		WorkItemID:           workItemID,
		WorkflowTaskID:       &workflowTaskID,
		WorkflowActivationID: &activationID,
		Status:               domain.TaskStatusPending,
		Title:                definition.Title,
		Description:          definition.Description,
		AcceptanceCriteria:   definition.AcceptanceCriteria,
		Executor:             definition.Executor,
		AllowedRoles:         append([]string(nil), definition.AllowedRoles...),
		Tags:                 append([]string(nil), definition.DefaultTags...),
		Execution:            &execution,
		ReviewPolicy:         &review,
		Position:             position,
		CreatedAt:            now,
		UpdatedAt:            now,
	}
	if err := task.Validate(domain.CoordinationModeWorkflow); err != nil {
		return domain.Task{}, err
	}
	return task, nil
}

func (s *Service) completeWorkItemIfDone(
	store WriteStore,
	workItem *domain.WorkItem,
	actor *domain.ActorRef,
) error {
	if workItem.Status != domain.WorkItemStatusOpen {
		return nil
	}
	// Blackboard convergence is advisory. A collaborator must explicitly
	// submit completion before the WorkItem can advance to acceptance.
	if workItem.CoordinationMode() == domain.CoordinationModeBlackboard {
		return nil
	}
	tasks, err := store.ListTasks(workItem.ID)
	if err != nil {
		return fmt.Errorf("list tasks for completion: %w", err)
	}
	if len(tasks) == 0 {
		return nil
	}
	tasks = currentWorkflowAttempts(tasks)
	for _, task := range tasks {
		if task.Status != domain.TaskStatusCompleted && task.Status != domain.TaskStatusSkipped {
			return nil
		}
	}
	if workItem.CoordinationMode() == domain.CoordinationModeWorkflow {
		definition, err := store.GetWorkflowDefinition(workItem.Definition.ID, workItem.Definition.Version)
		if err != nil {
			return fmt.Errorf("get workflow definition for completion: %w", err)
		}
		for _, task := range tasks {
			groups, err := workflowChoiceGroups(definition, task)
			if err != nil {
				return err
			}
			if len(groups) > 0 && !hasAppliedDecision(task) {
				return nil
			}
		}
		activations, err := store.ListWorkflowTaskActivations(workItem.ID)
		if err != nil {
			return fmt.Errorf("list workflow activations for completion: %w", err)
		}
		for _, activation := range activations {
			if activation.Status == domain.WorkflowActivationWaiting {
				return nil
			}
		}
	}
	// Workflow completion is structural. Its durable outcomes remain on Task
	// Submissions and Artifacts; WorkItem Result is reserved for Blackboard
	// completion proposals and accepted outcomes.
	return s.completeWorkItem(store, workItem, actor, "")
}

func (s *Service) completeWorkItem(
	store WriteStore,
	workItem *domain.WorkItem,
	actor *domain.ActorRef,
	result string,
) error {
	now := s.clock.Now()
	workItem.Status = domain.WorkItemStatusCompleted
	workItem.Result = strings.TrimSpace(result)
	workItem.CompletedAt = &now
	workItem.UpdatedAt = now
	workItem.Version++
	if err := workItem.Validate(); err != nil {
		return err
	}
	if err := store.SaveWorkItem(*workItem); err != nil {
		return fmt.Errorf("save completed work item: %w", err)
	}
	return s.appendEvent(store, workItem.ID, nil, domain.WorkItemEventWorkItemCompleted, string(workItem.ID), actor, workItem.Result)
}

// SubmitBlackboardCompletionCommand declares that an open Blackboard has achieved its goal.
type SubmitBlackboardCompletionCommand struct {
	WorkItemID          domain.WorkItemID
	CoordinationClaimID domain.CoordinationClaimID
	Identity            Identity
	Result              string
}

// SubmitBlackboardCompletion records a durable completion proposal after all current Tasks converge.
func (s *Service) SubmitBlackboardCompletion(ctx context.Context, command SubmitBlackboardCompletionCommand) (domain.WorkItem, error) {
	if strings.TrimSpace(string(command.WorkItemID)) == "" {
		return domain.WorkItem{}, invalidCommand("work item id is required")
	}
	if err := command.Identity.Validate(); err != nil {
		return domain.WorkItem{}, err
	}
	if strings.TrimSpace(command.Result) == "" {
		return domain.WorkItem{}, invalidCommand("result is required")
	}

	var submitted domain.WorkItem
	err := s.repository.Update(ctx, func(store WriteStore) error {
		workItem, err := store.GetWorkItem(command.WorkItemID)
		if err != nil {
			return fmt.Errorf("get work item %q: %w", command.WorkItemID, err)
		}
		if workItem.CoordinationMode() != domain.CoordinationModeBlackboard {
			return conflict("work item %q is not a blackboard", workItem.ID)
		}
		if err := rejectCancelledWorkItem(workItem); err != nil {
			return err
		}
		if workItem.Status != domain.WorkItemStatusOpen {
			return conflict("work item %q is %s", workItem.ID, workItem.Status)
		}
		candidateKind, candidate, err := coordinationCandidate(store, workItem)
		if err != nil {
			return err
		}
		if !candidate || (candidateKind != domain.CoordinationClaimEmptyBlackboard && candidateKind != domain.CoordinationClaimBlackboardCompletion) {
			return conflict("work item %q is not ready for completion", workItem.ID)
		}
		var coordinationClaim domain.CoordinationClaim
		if command.Identity.Actor.Kind == domain.ActorAgent {
			coordinationClaim, err = requireCoordinationClaim(store, workItem, candidateKind, command.CoordinationClaimID, command.Identity)
			if err != nil {
				return err
			}
		} else if err := endActiveCoordinationClaim(store, workItem.ID, domain.CoordinationClaimEndRevoked, s.clock.Now()); err != nil {
			return err
		}
		tasks, err := store.ListTasks(workItem.ID)
		if err != nil {
			return fmt.Errorf("list tasks: %w", err)
		}
		if !blackboardTasksConverged(tasks) {
			return conflict("blackboard %q has unfinished tasks", workItem.ID)
		}

		actor := command.Identity.Actor
		result := strings.TrimSpace(command.Result)
		if coordinationClaim.ID != "" {
			if err := endCoordinationClaim(store, &coordinationClaim, domain.CoordinationClaimEndCompletionSubmitted, s.clock.Now()); err != nil {
				return err
			}
		}
		if err := s.appendEvent(store, workItem.ID, nil, domain.WorkItemEventCompletionSubmitted, string(workItem.ID), &actor, result); err != nil {
			return err
		}

		if workItem.AcceptanceMode == domain.WorkItemAcceptanceNone {
			if err := s.completeWorkItem(store, &workItem, &actor, result); err != nil {
				return err
			}
		} else {
			now := s.clock.Now()
			workItem.Result = result
			if workItem.AcceptanceMode == domain.WorkItemAcceptanceAgent {
				workItem.Status = domain.WorkItemStatusAwaitingAgentAcceptance
			} else {
				workItem.Status = domain.WorkItemStatusAwaitingHumanAcceptance
			}
			workItem.UpdatedAt = now
			workItem.Version++
			if err := store.SaveWorkItem(workItem); err != nil {
				return fmt.Errorf("save work item awaiting acceptance: %w", err)
			}
			if err := s.appendEvent(store, workItem.ID, nil, domain.WorkItemEventAcceptanceRequested, string(workItem.ID), &actor, string(workItem.Status)); err != nil {
				return err
			}
		}
		submitted = workItem
		return nil
	})
	if err != nil {
		return domain.WorkItem{}, err
	}
	return normalizeWorkItemCollections(submitted), nil
}

// AcceptBlackboardCompletionCommand accepts a previously submitted completion proposal.
type AcceptBlackboardCompletionCommand struct {
	WorkItemID          domain.WorkItemID
	CoordinationClaimID domain.CoordinationClaimID
	Identity            Identity
}

// AcceptBlackboardCompletion completes a Blackboard whose configured acceptance is pending.
func (s *Service) AcceptBlackboardCompletion(ctx context.Context, command AcceptBlackboardCompletionCommand) (domain.WorkItem, error) {
	if strings.TrimSpace(string(command.WorkItemID)) == "" {
		return domain.WorkItem{}, invalidCommand("work item id is required")
	}
	if err := command.Identity.Validate(); err != nil {
		return domain.WorkItem{}, err
	}

	var accepted domain.WorkItem
	err := s.repository.Update(ctx, func(store WriteStore) error {
		workItem, err := store.GetWorkItem(command.WorkItemID)
		if err != nil {
			return fmt.Errorf("get work item %q: %w", command.WorkItemID, err)
		}
		if workItem.CoordinationMode() != domain.CoordinationModeBlackboard {
			return conflict("work item %q is not a blackboard", workItem.ID)
		}
		if err := rejectCancelledWorkItem(workItem); err != nil {
			return err
		}
		switch workItem.Status {
		case domain.WorkItemStatusAwaitingAgentAcceptance:
			if command.Identity.Actor.Kind != domain.ActorAgent {
				return forbidden("agent acceptance is required for work item %q", workItem.ID)
			}
			coordinationClaim, err := requireCoordinationClaim(store, workItem, domain.CoordinationClaimWorkItemAcceptance, command.CoordinationClaimID, command.Identity)
			if err != nil {
				return err
			}
			if err := endCoordinationClaim(store, &coordinationClaim, domain.CoordinationClaimEndCompletionAccepted, s.clock.Now()); err != nil {
				return err
			}
		case domain.WorkItemStatusAwaitingHumanAcceptance:
			if command.Identity.Actor.Kind != domain.ActorHuman {
				return forbidden("human acceptance is required for work item %q", workItem.ID)
			}
		default:
			return conflict("work item %q is %s", workItem.ID, workItem.Status)
		}

		actor := command.Identity.Actor
		if err := s.completeWorkItem(store, &workItem, &actor, workItem.Result); err != nil {
			return err
		}
		accepted = workItem
		return nil
	})
	if err != nil {
		return domain.WorkItem{}, err
	}
	return normalizeWorkItemCollections(accepted), nil
}

func (s *Service) createWorkflowStartTasks(store WriteStore, workItem domain.WorkItem, workflow domain.WorkflowDefinition, actor domain.ActorRef) error {
	now := s.clock.Now()

	definitions := make(map[domain.WorkflowTaskID]domain.WorkflowTaskDefinition, len(workflow.Graph.Tasks))
	for _, definition := range workflow.Graph.Tasks {
		definitions[definition.ID] = definition
	}
	correlationID, err := s.newID("workflow correlation id")
	if err != nil {
		return err
	}
	for position, taskID := range workflow.Graph.StartTaskIDs {
		activationID, err := s.newID("workflow activation id")
		if err != nil {
			return err
		}
		task, err := s.newWorkflowTask(
			workItem.ID,
			definitions[taskID],
			domain.WorkflowTaskActivationID(activationID),
			int64(position),
			now,
		)
		if err != nil {
			return err
		}
		activation := domain.WorkflowTaskActivation{
			ID:             domain.WorkflowTaskActivationID(activationID),
			WorkItemID:     workItem.ID,
			WorkflowTaskID: taskID,
			CorrelationID:  domain.WorkflowCorrelationID(correlationID),
			Status:         domain.WorkflowActivationResolved,
			Outcome:        domain.WorkflowActivationCreated,
			CreatedAt:      now,
			UpdatedAt:      now,
			ResolvedAt:     &now,
		}
		if err := activation.Validate(); err != nil {
			return err
		}
		if err := store.CreateTask(task); err != nil {
			return fmt.Errorf("create workflow start task: %w", err)
		}
		if err := store.CreateWorkflowTaskActivation(activation); err != nil {
			return fmt.Errorf("create workflow start activation: %w", err)
		}
		if err := s.appendEvent(store, workItem.ID, &task.ID, domain.WorkItemEventTaskCreated, string(task.ID), &actor, ""); err != nil {
			return err
		}
	}
	return nil
}
