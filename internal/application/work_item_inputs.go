package application

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/ScienJus/kairos/internal/domain"
)

// WorkItemInputSpec names an external reference or an uploaded original.
type WorkItemInputSpec struct {
	Name string
	URI  string
	File io.ReadSeeker `json:"-"`
}

// ContextWorkItem adds original materials only to execution contexts.
type ContextWorkItem struct {
	domain.WorkItem
	Inputs []WorkItemInput `json:"inputs"`
}

type WorkItemInput struct {
	ID   domain.ArtifactID `json:"id"`
	Name string            `json:"name"`
	URI  string            `json:"uri"`
}

func contextWorkItem(work domain.WorkItem, artifacts []domain.Artifact) ContextWorkItem {
	inputs := make([]WorkItemInput, 0)
	for _, a := range artifacts {
		if a.IsWorkItemInput() {
			inputs = append(inputs, WorkItemInput{ID: a.ID, Name: a.Name, URI: a.URI})
		}
	}
	sort.Slice(inputs, func(i, j int) bool { return inputs[i].Name < inputs[j].Name })
	return ContextWorkItem{WorkItem: normalizeWorkItemCollections(work), Inputs: inputs}
}

// Only Digest and Size participate in the idempotency hash. The source
// and its destination stay paired even when files and links are interleaved.
type inputUpload struct {
	Digest string
	Size   int64
	file   io.ReadSeeker
	target *domain.Artifact
}

func (s *Service) prepareWorkItemInputs(command CreateWorkItemCommand) ([]domain.Artifact, []inputUpload, error) {
	if len(command.Inputs) > MaxWorkItemInputs {
		return nil, nil, invalidCommand("at most %d work item inputs are allowed", MaxWorkItemInputs)
	}
	inputs := make([]domain.Artifact, len(command.Inputs))
	seen := make(map[string]bool)
	var uploads []inputUpload
	for i, spec := range command.Inputs {
		name, uri := strings.TrimSpace(spec.Name), strings.TrimSpace(spec.URI)
		if name == "" || strings.ContainsRune(name, 0) || seen[name] {
			return nil, nil, invalidCommand("input names must be non-empty and unique")
		}
		seen[name] = true
		if (spec.File != nil) == (uri != "") {
			return nil, nil, invalidCommand("input %q requires exactly one file or URI", name)
		}
		inputs[i] = domain.Artifact{Name: name, URI: uri}
		if spec.File == nil {
			if err := s.validateExternalArtifactURI(uri); err != nil {
				return nil, nil, err
			}
			continue
		}
		if command.OperationID == "" || strings.TrimSpace(command.OperationID) != command.OperationID {
			return nil, nil, invalidCommand("a valid operation id is required for input uploads")
		}
		if _, err := spec.File.Seek(0, io.SeekStart); err != nil {
			return nil, nil, fmt.Errorf("seek input %q: %w", name, err)
		}
		digest, size, err := artifactDigest(spec.File)
		if err != nil {
			return nil, nil, fmt.Errorf("read input %q: %w", name, err)
		}
		uploads = append(uploads, inputUpload{Digest: digest, Size: size, file: spec.File, target: &inputs[i]})
	}
	return inputs, uploads, nil
}

// An interrupted create leaves unreferenced blobs for regular Artifact GC.
func (s *Service) registerInputBlobs(store WriteStore, uploads []inputUpload) error {
	for _, upload := range uploads {
		uri, err := s.artifactStore.UploadURI("input/" + rand.Text())
		if err != nil {
			return err
		}
		upload.target.URI = uri
		blob := domain.ArtifactBlob{URI: uri, Digest: upload.Digest, Size: upload.Size, CreatedAt: s.clock.Now()}
		if err := store.CreateArtifactBlob(blob); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) writeInputFiles(ctx context.Context, uploads []inputUpload) error {
	for _, upload := range uploads {
		input := upload.target
		if _, err := upload.file.Seek(0, io.SeekStart); err != nil {
			return fmt.Errorf("rewind input %q: %w", input.Name, err)
		}
		got, err := s.artifactStore.Put(ctx, input.URI, upload.file)
		if err != nil {
			return fmt.Errorf("store input %q: %w", input.Name, err)
		}
		if got.URI != input.URI || got.Size != upload.Size || got.Digest != upload.Digest {
			return fmt.Errorf("artifact store content mismatch for input %q", input.Name)
		}
	}
	return nil
}

func (s *Service) createWorkItemInputs(store WriteStore, work domain.WorkItem, inputs []domain.Artifact) error {
	for _, input := range inputs {
		id, err := s.newID("artifact id")
		if err != nil {
			return err
		}
		a := domain.Artifact{ID: domain.ArtifactID(id), WorkItemID: work.ID, Name: input.Name, URI: input.URI, CreatedAt: work.CreatedAt}
		if err := store.CreateArtifact(a); err != nil {
			return fmt.Errorf("create work item input %q: %w", a.Name, err)
		}
	}
	return nil
}
