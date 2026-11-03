package orchestrator

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
)

func TestMarshalWikiModelResultProjectsCopiesAndPreservesJSONPrecision(t *testing.T) {
	content := "prefix data:image/png;base64,iVBORw0KGgo= transcribed suffix"
	checksum := modelContextChecksum(content)
	result := map[string]any{
		"source":       fakesystem.Document{Handle: "source-handle", Path: "wiki/raw/source.md", Revision: 11, Checksum: checksum, Content: content, TotalBytes: 9007199254740993},
		"catalog":      []any{map[string]any{"description": "Catalog " + content, "entry_id": "entry_exact"}},
		"precision":    json.Number("90071992547409931234567890.123456789"),
		"plain_base64": "SGVsbG8+/==",
		"text_data":    "data:text/plain;base64,SGVsbG8=",
	}
	encoded, err := marshalWikiModelResult(result)
	if err != nil || strings.Contains(encoded, "data:image/") || strings.Contains(encoded, "iVBORw0KGgo=") {
		t.Fatalf("projected JSON=%s error=%v", encoded, err)
	}
	if !strings.Contains(encoded, "90071992547409931234567890.123456789") || !strings.Contains(encoded, "9007199254740993") || !strings.Contains(encoded, "SGVsbG8+/==") || !strings.Contains(encoded, "data:text/plain;base64,SGVsbG8=") {
		t.Fatalf("JSON metadata, exact numbers, or ordinary base64 changed: %s", encoded)
	}
	decoded := decodeModelContextJSON(t, encoded)
	document := decoded["source"].(map[string]any)
	if document["content"] != "prefix [image omitted: visual content was not analyzed] transcribed suffix" || document["checksum"] != checksum || document["revision"] != json.Number("11") || document["total_bytes"] != json.Number("9007199254740993") {
		t.Fatalf("projected source metadata=%+v", document)
	}
	if decoded["precision"] != json.Number("90071992547409931234567890.123456789") {
		t.Fatalf("numeric precision changed: %v", decoded["precision"])
	}
	catalog := decoded["catalog"].([]any)[0].(map[string]any)
	if catalog["description"] != "Catalog prefix [image omitted: visual content was not analyzed] transcribed suffix" || catalog["entry_id"] != "entry_exact" {
		t.Fatalf("projected catalog metadata=%+v", catalog)
	}
	if result["source"].(fakesystem.Document).Content != content || result["catalog"].([]any)[0].(map[string]any)["description"] != "Catalog "+content {
		t.Fatal("model serialization mutated canonical result")
	}
}

type wikiProjectionFilesystem struct {
	wiki.ManagedFS
	documents map[string]fakesystem.Document
}

func (filesystem *wikiProjectionFilesystem) ReadAll(_ context.Context, handle string) (fakesystem.Document, error) {
	document, ok := filesystem.documents[handle]
	if !ok {
		return fakesystem.Document{}, fakesystem.ErrNotFound
	}
	return document, nil
}

func TestOrdinaryWikiSourceAndManagedOutboxArtifactResultsAreProjectedCopies(t *testing.T) {
	sourceContent := "Source start. data:image/webp;base64,UklGRg== source end."
	artifactContent := "Artifact start. ![figure](data:image/jpeg;base64,/9j/4AAQSkZJRg==) Citation text."
	sourceChecksum := modelContextChecksum(sourceContent)
	artifactChecksum := modelContextChecksum(artifactContent)
	sourceDocument := fakesystem.Document{Handle: "source-handle", Path: "wiki/raw/source.md", Kind: "raw", Revision: 11, Checksum: sourceChecksum, Content: sourceContent, Offset: 0, IsComplete: true, TotalBytes: 9007199254740993}
	artifactDocument := fakesystem.Document{Handle: "artifact-handle", Path: "wiki/artifacts/brief.md", Kind: "artifact", Revision: 13, Checksum: artifactChecksum, Content: artifactContent, Offset: 0, IsComplete: true, TotalBytes: 31}
	filesystem := &wikiProjectionFilesystem{documents: map[string]fakesystem.Document{"source-handle": sourceDocument, "artifact-handle": artifactDocument}}
	domain := ordinaryWikiDomain(func(_ context.Context, _ wiki.Actor, action string, _ any, output any) error {
		switch action {
		case "resolve_source":
			*output.(*wiki.Source) = wiki.Source{ID: "source_exact", Path: sourceDocument.Path, Handle: sourceDocument.Handle, Revision: sourceDocument.Revision, Checksum: sourceDocument.Checksum, SourceRevision: 7, Lifecycle: "active", HasReference: true}
		case "resolve_artifact":
			*output.(*wiki.Artifact) = wiki.Artifact{ID: "artifact_exact", Handle: artifactDocument.Handle, Path: artifactDocument.Path, Revision: artifactDocument.Revision, Status: "active"}
		default:
			t.Errorf("unexpected wiki action %q", action)
		}
		return nil
	})
	service := &wiki.Service{Domain: domain, Filesystem: func(wiki.Actor) (wiki.ManagedFS, error) { return filesystem, nil }}
	actor := wiki.Actor{ProjectID: "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV", APIKeyID: "key_01ARZ3NDEKTSV4RRFFQ69G5FAV", WorkspaceID: "wsp_1", ChatID: "chat", TurnID: "turn", ClaimToken: "liveclaim", Fence: 7}
	canonicalSource, err := service.ReadSource(context.Background(), actor, map[string]any{"file_id": "source_exact"})
	if err != nil || canonicalSource.Content != sourceContent || canonicalSource.Checksum != sourceChecksum {
		t.Fatalf("canonical source read=%+v error=%v", canonicalSource, err)
	}
	canonicalArtifact, err := service.ReadArtifact(context.Background(), managedOutboxActor(), map[string]any{"artifact_id": "artifact_exact"})
	if err != nil || canonicalArtifact.(map[string]any)["document"].(fakesystem.Document).Content != artifactContent {
		t.Fatalf("canonical artifact read=%+v error=%v", canonicalArtifact, err)
	}

	runtime := &Runtime{}
	runtime.SetWiki(service)
	request := testRequest("chat", testUser("read wiki"))
	request.Claim = &completions.Claim{Token: "liveclaim", Fence: 7}
	state := &turnState{req: request, turnID: "turn"}
	ordinaryResult, failed := runtime.executeWikiTool(context.Background(), state, ToolCall{Name: "wiki_read_source", Arguments: `{"file_id":"source_exact"}`})
	if failed {
		t.Fatalf("ordinary source tool failed: %s", ordinaryResult)
	}
	ordinaryDocument := decodeModelContextJSON(t, ordinaryResult)
	if ordinaryDocument["content"] != "Source start. [image omitted: visual content was not analyzed] source end." || ordinaryDocument["checksum"] != sourceChecksum || ordinaryDocument["total_bytes"] != json.Number("9007199254740993") {
		t.Fatalf("ordinary source tool result=%s", ordinaryResult)
	}

	providerCalls := 0
	runner := &ManagedRunner{Provider: managedProviderFunc(func(_ context.Context, _ string, messages []Message, _ []Tool) (ProviderResponse, error) {
		providerCalls++
		if providerCalls == 1 {
			return ProviderResponse{Message: AssistantMessage{ToolCalls: []ToolCall{
				{ID: "read-source", Name: "wiki_read_source", Arguments: `{"file_id":"source_exact"}`},
				{ID: "read-artifact", Name: "wiki_read_artifact", Arguments: `{"artifact_id":"artifact_exact"}`},
			}}}, nil
		}
		if len(messages) < 5 || messages[len(messages)-2].Role != "tool" || messages[len(messages)-1].Role != "tool" {
			t.Fatalf("managed outbox history lacks projected tool results: %+v", messages)
		}
		projectedSource := decodeModelContextJSON(t, messages[len(messages)-2].Content)
		projectedArtifact := decodeModelContextJSON(t, messages[len(messages)-1].Content)
		artifactResult := projectedArtifact["document"].(map[string]any)
		if projectedSource["content"] != "Source start. [image omitted: visual content was not analyzed] source end." || projectedSource["checksum"] != sourceChecksum {
			t.Errorf("managed source result=%+v", projectedSource)
		}
		if artifactResult["content"] != "Artifact start. ![figure]([image omitted: visual content was not analyzed]) Citation text." || artifactResult["checksum"] != artifactChecksum || projectedArtifact["artifact_id"] != "artifact_exact" {
			t.Errorf("managed artifact result=%+v", projectedArtifact)
		}
		if strings.Contains(messages[len(messages)-2].Content, "data:image/") || strings.Contains(messages[len(messages)-1].Content, "data:image/") {
			t.Error("managed outbox tool JSON leaked image data")
		}
		if !strings.Contains(messages[0].Content, "visual contents were not analyzed") || !strings.Contains(messages[0].Content, "checksum binds the original canonical content") {
			t.Error("managed outbox prompt omitted representation or source-binding disclosure")
		}
		return ProviderResponse{Message: AssistantMessage{Content: "done"}}, nil
	}), Wiki: service, SubagentModel: "outbox-model"}
	_, err = runner.runChild(context.Background(), managedOutboxActor(), managedOutboxFile())
	if err != nil {
		t.Fatal(err)
	}
	if providerCalls != 2 || filesystem.documents["source-handle"].Content != sourceContent || filesystem.documents["artifact-handle"].Content != artifactContent {
		t.Fatal("outbox serialization mutated canonical documents")
	}
	for _, tool := range WikiTools("outbox") {
		if tool.Name == "wiki_read_source" || tool.Name == "wiki_read_artifact" {
			if !strings.Contains(tool.Description, "visual contents were not analyzed") || !strings.Contains(tool.Description, "canonical stored content") {
				t.Errorf("tool %s lacks projection provenance guidance: %s", tool.Name, tool.Description)
			}
		}
	}
}

func decodeModelContextJSON(t *testing.T, encoded string) map[string]any {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewBufferString(encoded))
	decoder.UseNumber()
	var decoded map[string]any
	if err := decoder.Decode(&decoded); err != nil {
		t.Fatal(err)
	}
	return decoded
}

func modelContextChecksum(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}
