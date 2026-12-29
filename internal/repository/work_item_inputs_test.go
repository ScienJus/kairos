package repository

import (
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ScienJus/kairos/internal/application"
	"github.com/ScienJus/kairos/internal/artifactstore"
	"github.com/ScienJus/kairos/internal/domain"
)

func TestWorkItemInputsRecoveryAndGC(t *testing.T) {
	forEachSQLRepository(t, func(t *testing.T, repo *SQLRepository, openPeer func(*testing.T) *SQLRepository) {
		ctx := t.Context()
		dir := t.TempDir()
		if err := os.Chmod(dir, 0700); err != nil {
			t.Fatal(err)
		}
		local, err := artifactstore.NewLocal(dir)
		if err != nil {
			t.Fatal(err)
		}
		service := repositoryTestService(t, repo)
		actor := application.Identity{Actor: domain.ActorRef{Kind: domain.ActorHuman, ID: "operator"}}
		def := attemptDefinition()
		if err := repo.CreateWorkflowDefinition(ctx, def); err != nil {
			t.Fatal(err)
		}
		create := application.CreateWorkItemCommand{Definition: def.Binding(), Identity: actor, OperationID: "create", Title: "Recovery", Goal: "Reuse inputs", Inputs: []application.WorkItemInputSpec{{Name: "brief", File: strings.NewReader("原始输入")}, {Name: "ref", URI: "urn:ref"}}}
		if _, err := service.CreateWorkItem(ctx, create); !errors.Is(err, application.ErrInvalidCommand) || !strings.Contains(err.Error(), "not configured") {
			t.Fatalf("no store: %v", err)
		}
		if err := service.ConfigureArtifactStore(local); err != nil {
			t.Fatal(err)
		}
		missing := create
		missing.Definition.ID = "missing"
		if _, err := service.CreateWorkItem(ctx, missing); !errors.Is(err, application.ErrNotFound) {
			t.Fatalf("missing definition: %v", err)
		}
		invalid := create
		invalid.Title = " "
		if _, err := service.CreateWorkItem(ctx, invalid); !errors.Is(err, domain.ErrInvalidModel) || !strings.Contains(err.Error(), "title") {
			t.Fatalf("empty title: %v", err)
		}
		var count int
		if err := repo.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM artifact_blobs").Scan(&count); err != nil || count != 0 {
			t.Fatalf("invalid requests registered %d blobs: %v", count, err)
		}
		// Fail after the first file has been written. No WorkItem or Task is published.
		if err := service.ConfigureArtifactStore(&failingInputStore{ArtifactContentStore: local}); err != nil {
			t.Fatal(err)
		}
		broken := create
		broken.Inputs = append(slices.Clone(create.Inputs), application.WorkItemInputSpec{Name: "extra", File: strings.NewReader("extra")})
		if _, err := service.CreateWorkItem(ctx, broken); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("store error: %v", err)
		}
		for _, table := range []string{"work_items", "tasks", "artifacts"} {
			var count int
			if err := repo.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&count); err != nil || count != 0 {
				t.Fatalf("%s: %d, %v", table, count, err)
			}
		}
		service = repositoryTestService(t, openPeer(t))
		if err := service.ConfigureArtifactStore(local); err != nil {
			t.Fatal(err)
		}
		create.Inputs[0].File = strings.NewReader("原始输入")
		work, err := service.CreateWorkItem(ctx, create)
		if err != nil {
			t.Fatal(err)
		}
		if replay, err := service.CreateWorkItem(ctx, create); err != nil || replay.ID != work.ID {
			t.Fatalf("replay: %s %v", replay.ID, err)
		}
		// Two reservations from the interrupted create and one committed file.
		if err := repo.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM artifact_blobs").Scan(&count); err != nil || count != 3 {
			t.Fatalf("unexpected blob count after replay: %d %v", count, err)
		}
		read := func(id domain.WorkItemID) application.WorkItemExecutionContext {
			t.Helper()
			v, err := service.GetWorkItemExecutionContext(ctx, application.GetWorkItemExecutionContextQuery{WorkItemID: id, Identity: actor})
			if err != nil || len(v.WorkItem.Inputs) != 2 || len(v.Artifacts) != 0 {
				t.Fatalf("inputs %+v, %v", v.WorkItem.Inputs, err)
			}
			return v
		}
		initial := read(work.ID)
		original := initial.WorkItem.Inputs
		if original[0].Name != "brief" || original[1].URI != "urn:ref" {
			t.Fatal(original)
		}
		fail := func(task domain.Task) {
			t.Helper()
			c, err := service.ClaimTask(ctx, application.ClaimTaskCommand{TaskID: task.ID, Identity: actor})
			if err != nil {
				t.Fatal(err)
			}
			v, err := service.GetTaskExecutionContext(ctx, application.GetTaskExecutionContextQuery{TaskID: task.ID, Identity: actor})
			if err != nil || !slices.Equal(v.WorkItem.Inputs, original) || len(v.InputArtifacts)+len(v.StagedArtifacts) != 0 {
				t.Fatalf("task inputs: %+v %v", v, err)
			}
			if _, err := service.SubmitTask(ctx, application.SubmitTaskCommand{TaskID: task.ID, ClaimID: c.ID, Identity: actor, Result: "attempt", ArtifactIDs: []domain.ArtifactID{original[0].ID}}); !errors.Is(err, application.ErrInvalidCommand) || !strings.Contains(err.Error(), "does not belong") {
				t.Fatalf("submitted input: %v", err)
			}
			if _, err := service.FailTask(ctx, application.FailTaskCommand{TaskID: task.ID, ClaimID: c.ID, Identity: actor, Action: domain.TaskFailureFailWorkItem, Reason: "try again"}); err != nil {
				t.Fatal(err)
			}
		}
		fail(initial.Tasks[0])
		if _, err := service.ContinueWorkflow(ctx, application.ContinueWorkflowCommand{Identity: actor, WorkItemID: work.ID, Version: read(work.ID).WorkItem.Version}); err != nil {
			t.Fatal(err)
		}
		continued := read(work.ID)
		if !slices.Equal(continued.WorkItem.Inputs, original) {
			t.Fatal("Continue changed original IDs")
		}
		for _, task := range continued.Tasks {
			if task.RetryOfTaskID != nil {
				fail(task)
				break
			}
		}
		fresh, err := service.StartOverWorkflow(ctx, application.StartOverWorkflowCommand{Identity: actor, WorkItemID: work.ID, Version: read(work.ID).WorkItem.Version, OperationID: "fresh"})
		if err != nil {
			t.Fatal(err)
		}
		copied := read(fresh.ID).WorkItem.Inputs
		for i, v := range copied {
			if v.ID == original[i].ID || v.Name != original[i].Name || v.URI != original[i].URI {
				t.Fatalf("incorrect copy %+v", v)
			}
		}
		later, err := application.NewService(repo, repositoryTestClockAt{repositoryTestTime.Add(48 * time.Hour)}, &repositoryTestIDs{})
		if err != nil {
			t.Fatal(err)
		}
		if err := later.ConfigureArtifactStore(local); err != nil {
			t.Fatal(err)
		}
		if gc, err := later.GarbageCollectArtifacts(ctx, time.Hour); err != nil || gc.BlobsDeleted != 2 || gc.ArtifactsDeleted != 0 {
			t.Fatalf("GC: %+v %v", gc, err)
		}
		for _, id := range []domain.WorkItemID{work.ID, fresh.ID} {
			input := read(id).WorkItem.Inputs[0]
			a, f, err := later.OpenArtifact(ctx, input.ID, actor)
			if err != nil {
				t.Fatal(err)
			}
			content, err := io.ReadAll(f)
			f.Close()
			if err != nil || string(content) != "原始输入" || a.WorkItemID != id || !a.IsWorkItemInput() {
				t.Fatalf("original: %+v %v", a, err)
			}
		}
	})
}

type failingInputStore struct {
	application.ArtifactContentStore
	writes int
}

func (s *failingInputStore) Put(ctx context.Context, uri string, r io.Reader) (domain.ArtifactBlob, error) {
	s.writes++
	if s.writes == 2 {
		return domain.ArtifactBlob{}, io.ErrUnexpectedEOF
	}
	return s.ArtifactContentStore.Put(ctx, uri, r)
}

func TestWorkItemInputsMigrationPreservesTaskArtifacts(t *testing.T) {
	forEachSQLRepository(t, func(t *testing.T, repo *SQLRepository, openPeer func(*testing.T) *SQLRepository) {
		ctx := t.Context()
		// Restore the released table definition and mark only 011 as pending.
		old, err := migrationFiles.ReadFile("migrations/" + string(repo.dialect) + "/002_artifacts.sql")
		if err != nil {
			t.Fatal(err)
		}
		statements := []string{"DROP TABLE artifacts", "DELETE FROM schema_migrations WHERE version = '011_work_item_inputs'"}
		statements = append(statements, strings.Split(string(old), migrationSeparator)[1:]...)
		for _, statement := range statements {
			if _, err := repo.db.ExecContext(ctx, statement); err != nil {
				t.Fatal(err)
			}
		}
		service := repositoryTestService(t, repo)
		def := attemptDefinition()
		if err := repo.CreateWorkflowDefinition(ctx, def); err != nil {
			t.Fatal(err)
		}
		actor := application.Identity{Actor: domain.ActorRef{Kind: domain.ActorHuman, ID: "operator"}}
		work, err := service.CreateWorkItem(ctx, application.CreateWorkItemCommand{Definition: def.Binding(), Identity: actor, Title: "Old", Goal: "Existing data"})
		if err != nil {
			t.Fatal(err)
		}
		view, err := service.GetWorkItemExecutionContext(ctx, application.GetWorkItemExecutionContextQuery{WorkItemID: work.ID, Identity: actor})
		if err != nil {
			t.Fatal(err)
		}
		task := view.Tasks[0]
		claim, err := service.ClaimTask(ctx, application.ClaimTaskCommand{TaskID: task.ID, Identity: actor})
		if err != nil {
			t.Fatal(err)
		}
		a, err := service.CreateArtifact(ctx, application.CreateArtifactCommand{TaskID: task.ID, ClaimID: claim.ID, Identity: actor, Name: "legacy", URI: "urn:legacy"})
		if err != nil {
			t.Fatal(err)
		}
		sub, err := service.SubmitTask(ctx, application.SubmitTaskCommand{TaskID: task.ID, ClaimID: claim.ID, Identity: actor, Result: "done", ArtifactIDs: []domain.ArtifactID{a.ID}, Transition: &application.WorkflowTransitionCommand{ChoiceGroupID: "exit:" + domain.WorkflowChoiceGroupID(*task.WorkflowTaskID)}})
		if err != nil {
			t.Fatal(err)
		}
		upgraded := repositoryTestService(t, openPeer(t))
		view, err = upgraded.GetWorkItemExecutionContext(ctx, application.GetWorkItemExecutionContextQuery{WorkItemID: work.ID, Identity: actor})
		if err != nil || view.WorkItem.Inputs == nil || len(view.WorkItem.Inputs) != 0 || len(view.Artifacts) != 1 {
			t.Fatalf("upgrade: %+v %v", view, err)
		}
		got := view.Artifacts[0]
		if got.ID != a.ID || got.URI != a.URI || got.Name != a.Name || got.TaskID != task.ID || got.ClaimID != claim.ID || got.SubmissionID == nil || *got.SubmissionID != sub.ID {
			t.Fatalf("altered history: %+v", got)
		}
	})
}
