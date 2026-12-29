package domain

import (
	"errors"
	"testing"
	"time"
)

func TestWorkflowArtifactDefinitionsRequireUniqueNamesAndInstructions(t *testing.T) {
	task := WorkflowTaskDefinition{
		ID: "implement", Title: "Implement", Executor: ExecutorAgent,
		Execution: ExecutionRequired, ReviewPolicy: ReviewNone,
		Artifacts: []ArtifactDefinition{
			{Name: "commit", Description: "Provide the immutable commit."},
			{Name: "commit", Description: "Provide it again."},
		},
	}
	if err := task.Validate(); !errors.Is(err, ErrInvalidModel) {
		t.Fatalf("duplicate Artifact names: %v", err)
	}
	task.Artifacts = []ArtifactDefinition{{Name: "commit"}}
	if err := task.Validate(); !errors.Is(err, ErrInvalidModel) {
		t.Fatalf("missing Artifact instruction: %v", err)
	}
}

func TestArtifactRequiresAbsoluteURI(t *testing.T) {
	artifact := Artifact{
		ID: "artifact", WorkItemID: "work", TaskID: "task", ClaimID: "claim",
		Name: "commit", URI: "relative/path", CreatedAt: time.Now(),
	}
	if err := artifact.Validate(); !errors.Is(err, ErrInvalidModel) {
		t.Fatalf("relative Artifact URI: %v", err)
	}
}

func TestWorkItemInputProvenance(t *testing.T) {
	a := Artifact{ID: "input", WorkItemID: "work", Name: "brief", URI: "https://example.org/brief", CreatedAt: time.Now()}
	if err := a.Validate(); err != nil || !a.IsWorkItemInput() {
		t.Fatalf("valid original: %v", err)
	}
	submission := SubmissionID("submitted")
	for _, mutate := range []func(*Artifact){
		func(a *Artifact) { a.TaskID = "task" },
		func(a *Artifact) { a.ClaimID = "claim" },
		func(a *Artifact) { a.SubmissionID = &submission },
		func(a *Artifact) { a.TaskID = " "; a.ClaimID = " " },
	} {
		bad := a
		mutate(&bad)
		if bad.IsWorkItemInput() || !errors.Is(bad.Validate(), ErrInvalidModel) {
			t.Fatalf("accepted mixed provenance %+v", bad)
		}
	}
}
