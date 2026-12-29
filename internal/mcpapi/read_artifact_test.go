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
	"reflect"
	"strings"
	"testing"

	"github.com/ScienJus/kairos/internal/application"
	"github.com/ScienJus/kairos/internal/domain"
	"github.com/ScienJus/kairos/internal/identity"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestArtifactChunk(t *testing.T) {
	for _, tc := range []struct {
		name, data, encoding string
		firstBytes           int
	}{
		{"empty", "", "utf-8", 0},
		{"exact", strings.Repeat("a", artifactChunkBytes), "utf-8", artifactChunkBytes},
		{"extra", strings.Repeat("a", artifactChunkBytes+1), "utf-8", artifactChunkBytes},
		{"multibyte", strings.Repeat("a", artifactChunkBytes-3) + "😺中文", "utf-8", artifactChunkBytes - 3},
		{"nul", "abc\x00def", "base64", 7},
		{"binary", "\xff\xfe\x80", "base64", 3},
		{"binary then text", strings.Repeat("\xff", artifactChunkBytes) + "abc", "base64", artifactChunkBytes},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []byte
			for {
				// Exercise the non-seekable Store fallback as well as real files over MCP.
				chunk, err := artifactChunk(bytes.NewBufferString(tc.data), int64(len(got)))
				if err != nil {
					t.Fatal(err)
				}
				if len(got) == 0 && chunk.Encoding != tc.encoding {
					t.Fatalf("encoding = %q", chunk.Encoding)
				}
				part := []byte(chunk.Content)
				if chunk.Encoding == "base64" {
					part, err = base64.StdEncoding.DecodeString(chunk.Content)
					if err != nil {
						t.Fatal(err)
					}
				}
				if len(got) == 0 && len(part) != tc.firstBytes {
					t.Fatalf("first chunk = %d bytes", len(part))
				}
				got = append(got, part...)
				if chunk.NextOffset == nil {
					break
				}
				if len(part) == 0 || *chunk.NextOffset != int64(len(got)) || len(got) >= len(tc.data) {
					t.Fatalf("invalid continuation after %d bytes", len(got))
				}
			}
			if string(got) != tc.data {
				t.Fatal("content changed across chunks")
			}
		})
	}
}

func TestReadArtifactMCP(t *testing.T) {
	ctx := context.Background()
	service, repo := newMCPFixture(t)
	ids, err := identity.NewService(repo, mcpClock{}, identity.SecureTokenGenerator{})
	if err != nil {
		t.Fatal(err)
	}
	issued, err := ids.CreateIdentity(ctx, domain.ActorRef{Kind: domain.ActorAgent, ID: "reader"}, "backend")
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(service, identity.AuthenticatedResolver{Authenticator: ids})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	connect := func(token string) *mcp.ClientSession {
		session := connectMCP(t, ctx, server.URL, http.Header{"Authorization": {"Bearer " + token}})
		t.Cleanup(func() { _ = session.Close() })
		return session
	}
	agent := connect(issued.Token)
	workID := callTool[findWorkOutput](t, ctx, agent, "find_work", findWorkInput{}).Candidates[0].WorkItem.ID
	plan := callTool[coordinationClaimOutput](t, ctx, agent, "claim_work_candidate", claimWorkCandidateInput{WorkItemID: workID, Kind: "empty_blackboard", OperationID: "plan"})
	task := callTool[taskOutput](t, ctx, agent, "create_blackboard_task", createBlackboardTaskInput{WorkItemID: workID, CoordinationClaimID: plan.Claim.ID, Title: "Write", Executor: "agent", OperationID: "write"}).Task
	claim := callTool[claimOutput](t, ctx, agent, "claim_task", claimTaskInput{TaskID: task.ID, OperationID: "claim", ExecutorToken: mcpExecutorToken(1)}).Claim
	writer := connect(mcpExecutorToken(1))
	prefix := strings.Repeat("x", artifactChunkBytes-1)
	data := prefix + "你好"
	file := callTool[artifactOutput](t, ctx, writer, "upload_artifact", uploadArtifactInput{TaskID: task.ID, ClaimID: claim.ID, OperationID: "upload", Name: "proof", ContentBase64: base64.StdEncoding.EncodeToString([]byte(data))}).Artifact
	external := callTool[artifactOutput](t, ctx, writer, "create_artifact", createArtifactInput{TaskID: task.ID, ClaimID: claim.ID, OperationID: "uri", Name: "link", URI: "https://example.invalid/no-fetch"}).Artifact
	read := func(session *mcp.ClientSession, id string, offset int64, wantErr string) readArtifactOutput {
		t.Helper()
		res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "read_artifact", Arguments: readArtifactInput{ArtifactID: id, Offset: offset}})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Content) != 1 {
			t.Fatalf("expected one content block, got %d", len(res.Content))
		}
		text := res.Content[0].(*mcp.TextContent).Text
		if wantErr != "" {
			if !res.IsError || !strings.Contains(text, wantErr) || res.StructuredContent != nil {
				t.Fatalf("expected %q, got %.120s", wantErr, text)
			}
			return readArtifactOutput{}
		}
		if res.IsError {
			t.Fatal(text)
		}
		var out readArtifactOutput
		if err := json.Unmarshal([]byte(text), &out); err != nil {
			t.Fatal(err)
		}
		var fallback map[string]any
		dec := json.NewDecoder(strings.NewReader(text))
		dec.UseNumber() // Match the MCP SDK structured content decoder.
		if err := dec.Decode(&fallback); err != nil || !reflect.DeepEqual(fallback, res.StructuredContent) {
			t.Fatal("structured result and text fallback differ")
		}
		if _, ok := fallback["next_offset"]; !ok {
			t.Fatal("missing next_offset")
		}
		return out
	}
	read(writer, file.ID, 0, "executor reads require a committed artifact")
	first := read(agent, file.ID, 0, "")
	if first.Encoding != "utf-8" || first.Content != prefix || first.NextOffset == nil || *first.NextOffset != int64(len(prefix)) {
		t.Fatal("bad staged read or UTF-8 split")
	}
	read(agent, " ", 0, "artifact_id is required")
	read(agent, file.ID, -1, "offset must be non-negative")
	read(agent, file.ID, int64(len(data)), "past the last byte")
	read(agent, external.ID, 0, "managed Artifact not found")
	read(agent, "unknown", 0, "managed Artifact not found")
	callTool[submissionOutput](t, ctx, agent, "submit_task", submitTaskInput{TaskID: task.ID, ClaimID: claim.ID, ArtifactIDs: []string{file.ID}, Result: "ready"})
	// The old executor loses access even with a previously valid byte offset.
	request := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"read_artifact","arguments":{"artifact_id":%q,"offset":%d}}}`, file.ID, *first.NextOffset)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL, strings.NewReader(request))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+mcpExecutorToken(1))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusUnauthorized || bytes.Contains(body, []byte("你好")) {
		t.Fatalf("ended Claim response %d", resp.StatusCode)
	}
	callTool[coordinationClaimOutput](t, ctx, agent, "claim_work_candidate", claimWorkCandidateInput{WorkItemID: workID, Kind: "blackboard_completion", OperationID: "completion", ExecutorToken: mcpExecutorToken(2)})
	last := read(connect(mcpExecutorToken(2)), file.ID, *first.NextOffset, "")
	if last.Encoding != "utf-8" || last.Content != "你好" || last.NextOffset != nil {
		t.Fatalf("bad continuation: %+v", last)
	}
	other, err := service.CreateWorkItem(ctx, application.CreateWorkItemCommand{Definition: domain.DefinitionBinding{ID: "mcp-blackboard", Mode: domain.CoordinationModeBlackboard, Version: 1}, Identity: identity.Identity{Actor: domain.ActorRef{Kind: domain.ActorHuman, ID: "setup"}}, Title: "Other", Goal: "Separate scope", OperationID: "other-inputs", Inputs: []application.WorkItemInputSpec{{Name: "private", File: strings.NewReader("separate original")}}})
	if err != nil {
		t.Fatal(err)
	}
	callTool[coordinationClaimOutput](t, ctx, agent, "claim_work_candidate", claimWorkCandidateInput{WorkItemID: string(other.ID), Kind: "empty_blackboard", OperationID: "other", ExecutorToken: mcpExecutorToken(3)})
	otherReader := connect(mcpExecutorToken(3))
	read(otherReader, file.ID, *first.NextOffset, "outside the executor WorkItem scope")
	otherContext := callTool[workItemContextOutput](t, ctx, otherReader, "get_work_item_context", workItemContextInput{WorkItemID: string(other.ID)})
	if len(otherContext.WorkItem.Inputs) != 1 {
		t.Fatalf("missing input: %+v", otherContext.WorkItem)
	}
	read(connect(mcpExecutorToken(2)), string(otherContext.WorkItem.Inputs[0].ID), 0, "outside the executor WorkItem scope")
}
