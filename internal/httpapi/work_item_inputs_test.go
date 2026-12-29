package httpapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ScienJus/kairos/internal/application"
	"github.com/ScienJus/kairos/internal/artifactstore"
	"github.com/ScienJus/kairos/internal/domain"
	"github.com/ScienJus/kairos/internal/httpapi"
	"github.com/ScienJus/kairos/internal/identity"
	"github.com/ScienJus/kairos/internal/repository"
)

func TestWorkItemInputsHTTP(t *testing.T) {
	repo, err := repository.OpenSQLite(t.Context(), filepath.Join(t.TempDir(), "inputs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	service, err := application.NewService(repo, endToEndClock{}, &endToEndIDs{})
	if err != nil {
		t.Fatal(err)
	}
	local, err := artifactstore.NewLocal(privateArtifactDir(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := service.ConfigureArtifactStore(local); err != nil {
		t.Fatal(err)
	}
	handler, err := httpapi.New(service, identity.TrustedResolver{}, httpapi.Options{MaxArtifactUploadBytes: 6})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	client, base := server.Client(), server.URL+"/api/v1"
	requestData[domain.BlackboardDefinition](t, client, "POST", base+"/definitions/blackboards/demo/versions", map[string]any{"name": "Demo"}, "def", 201)
	create := func(key, inputs string, files ...string) *httptest.ResponseRecorder {
		t.Helper()
		data := fmt.Sprintf(`{"definition_id":"demo","mode":"blackboard","title":"Inputs","goal":"Inspect","inputs":%s}`, inputs)
		body := bytes.NewBufferString(data)
		media := "application/json"
		if files != nil {
			body.Reset()
			form := multipart.NewWriter(body)
			if err := form.WriteField("work_item", data); err != nil {
				t.Fatal(err)
			}
			for _, file := range files {
				key, content, _ := strings.Cut(file, "=")
				part, err := form.CreateFormFile(key, "same.txt")
				if err != nil {
					t.Fatal(err)
				}
				if _, err := part.Write([]byte(content)); err != nil {
					t.Fatal(err)
				}
			}
			if err := form.Close(); err != nil {
				t.Fatal(err)
			}
			media = form.FormDataContentType()
		}
		req := httptest.NewRequest("POST", "/api/v1/work-items", body)
		req.Header.Set("Content-Type", media)
		req.Header.Set("Idempotency-Key", key)
		req.Header.Set(identity.HeaderActorID, "operator")
		req.Header.Set(identity.HeaderActorKind, "human")
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, req)
		return out
	}
	const mixed = `[{"name":" 文档 ","file":"a"},{"name":"ref","uri":"https://example.org"},{"name":"b","file":"b"}]`
	const single = `[{"name":"a","file":"a"}]`
	for _, test := range []struct {
		key, inputs string
		files       []string
		status      int
		reason      string
	}{
		{"dup", `[{"name":"a","uri":"urn:x"},{"name":" a ","uri":"urn:y"}]`, nil, 400, "unique"},
		{"invalid", `[{"name":"a","uri":"local.txt"}]`, nil, 400, "absolute"},
		{"managed", `[{"name":"a","uri":"KAIROS://blobs/uploads/x"}]`, nil, 400, "managed"},
		{"missing", single, nil, 400, "distinct uploaded file"},
		{"both", `[{"name":"a","uri":"urn:x","file":"a"}]`, []string{"a=abc"}, 400, "distinct uploaded file"},
		{"extra", single, []string{"a=abc", "b=1"}, 400, "unexpected input file"},
		{"repeated", single, []string{"a=abc", "a=1"}, 400, "distinct uploaded file"},
		{"reused", `[{"name":"a","file":"a"},{"name":"b","file":"a"}]`, []string{"a=abc"}, 400, "distinct uploaded file"},
		{"", single, []string{"a=abc"}, 400, "operation id"},
		{"large", mixed, []string{"a=文", "b=abc1"}, 413, "artifact_too_large"},
	} {
		if out := create(test.key, test.inputs, test.files...); out.Code != test.status || !strings.Contains(out.Body.String(), test.reason) {
			t.Fatalf("%s: %d %s", test.key, out.Code, out.Body)
		}
	}
	if items := requestPage[domain.WorkItem](t, client, base+"/work-items"); len(items.Data) != 0 {
		t.Fatal("invalid inputs published work")
	}
	refs := make([]string, application.MaxWorkItemInputs+1)
	for i := range refs {
		refs[i] = fmt.Sprintf(`{"name":"输入%d","uri":"urn:item:%d"}`, i, i)
	}
	if got := create("over", "["+strings.Join(refs, ",")+"]"); got.Code != 400 || !strings.Contains(got.Body.String(), "at most 64 work item inputs") {
		t.Fatalf("input count: %d %s", got.Code, got.Body)
	}
	if got := create("boundary", "["+strings.Join(refs[:len(refs)-1], ",")+"]"); got.Code != 201 {
		t.Fatalf("input boundary: %d %s", got.Code, got.Body)
	}
	for _, inputs := range []string{"[]", `[{"name":"ref","uri":"urn:source"}]`} {
		out := create("", inputs)
		if out.Code != 201 {
			t.Fatal(out.Body)
		}
		var result struct{ Data domain.WorkItem }
		if err := json.Unmarshal(out.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		work := requestData[application.WorkItemExecutionContext](t, client, "GET", base+"/work-items/"+string(result.Data.ID)+"/context", nil, "", 200)
		if work.WorkItem.Inputs == nil || (inputs == "[]" && len(work.WorkItem.Inputs) != 0) || (inputs != "[]" && (len(work.WorkItem.Inputs) != 1 || work.WorkItem.Inputs[0].URI != "urn:source")) {
			t.Fatalf("JSON inputs %+v", work.WorkItem.Inputs)
		}
	}
	out := create("mixed", mixed, "b=abc", "a=文")
	if out.Code != 201 {
		t.Fatal(out.Body)
	}
	retry := create("mixed", mixed, "a=文", "b=abc")
	if retry.Code != 201 || retry.Body.String() != out.Body.String() {
		t.Fatalf("retry changed response: %s vs %s", out.Body, retry.Body)
	}
	if clash := create("mixed", mixed, "a=新", "b=abc"); clash.Code != 409 || !strings.Contains(clash.Body.String(), "another request") {
		t.Fatalf("changed bytes: %d %s", clash.Code, clash.Body)
	}
	var result struct{ Data domain.WorkItem }
	if err := json.Unmarshal(out.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	url := base + "/work-items/" + string(result.Data.ID)
	work := requestData[application.WorkItemExecutionContext](t, client, "GET", url+"/context", nil, "", 200)
	if len(work.WorkItem.Inputs) != 3 || len(work.Artifacts) != 0 || len(requestPage[domain.Artifact](t, client, url+"/artifacts").Data) != 0 {
		t.Fatalf("unexpected history: %+v", work)
	}
	for _, input := range work.WorkItem.Inputs {
		if input.Name == "ref" && input.URI == "https://example.org" {
			continue
		}
		req := httptest.NewRequest(http.MethodGet, "/api/v1/artifacts/"+string(input.ID)+"/content", nil)
		req.Header.Set(identity.HeaderActorID, "operator")
		req.Header.Set(identity.HeaderActorKind, "human")
		got := httptest.NewRecorder()
		handler.ServeHTTP(got, req)
		if got.Code != 200 || got.Body.String() != map[string]string{"文档": "文", "b": "abc"}[input.Name] {
			t.Fatalf("download %s: %d %s", input.Name, got.Code, got.Body)
		}
	}
}
