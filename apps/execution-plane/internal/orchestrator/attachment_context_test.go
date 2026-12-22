package orchestrator

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v4"
)

type attachmentResolver struct {
	*fakeResolver
	windows     map[string]int
	windowErr   error
	modalities  map[string][]string
	modalityErr error
}

func (r *attachmentResolver) ModelContextWindow(_ context.Context, model string) (int, error) {
	return r.windows[model], r.windowErr
}

func (r *attachmentResolver) ModelInputModalities(_ context.Context, model string) ([]string, error) {
	if r.modalityErr != nil {
		return nil, r.modalityErr
	}
	if r.modalities == nil {
		return []string{"text", "file", "image", "audio", "video"}, nil
	}
	return r.modalities[model], nil
}
func TestAttachmentContextUsesSmallestMemberWindowAndRejectsWithoutTruncation(t *testing.T) {
	team := testTeam(nil, member("reader", nil))
	team.Members[0].Agent.Model = "small"
	resolver := &attachmentResolver{fakeResolver: &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "parent"}}, windows: map[string]int{"parent": 128000, "small": 22000}}
	rt := newTestRuntime(resolver, nil)
	rt.SetCompaction(CompactionConfig{ContextWindowTokens: 128000, Threshold: .8})
	history := []Message{{Role: "user", Content: "complete synthetic attachment", Attachment: true}}
	if err := rt.ValidateAttachmentContext(context.Background(), "u", "w", "c", "", history); err != nil {
		t.Fatal(err)
	}
	history[0].Content = strings.Repeat("x", 30000)
	original := history[0].Content
	if err := rt.ValidateAttachmentContext(context.Background(), "u", "w", "c", "", history); err == nil || history[0].Content != original {
		t.Fatal("context was silently reduced", err)
	}
	resolver.windowErr = errors.New("catalog unavailable")
	if err := rt.ValidateAttachmentContext(context.Background(), "u", "w", "c", "", history); err == nil {
		t.Fatal("catalog failure ignored")
	}
	resolver.windowErr = nil
	resolver.teamErr = errors.New("foreign chat")
	if err := rt.ValidateAttachmentContext(context.Background(), "u", "w", "c", "", history); err == nil {
		t.Fatal("team failure ignored")
	}
	resolver.teamErr = nil
	rt.SetCompaction(CompactionConfig{})
	if err := rt.ValidateAttachmentContext(context.Background(), "u", "w", "c", "", history); err == nil {
		t.Fatal("unbounded context allowed")
	}
}

type exactAttachmentResolver struct {
	*attachmentResolver
	rootCalls      int
	windowsSeen    []string
	modalitiesSeen []string
	parents        []string
	rootErr        error
}

func (r *exactAttachmentResolver) ResolveOrchestratorModel(context.Context, string, AgentDefinition) (string, error) {
	r.rootCalls++
	return "fallback", r.rootErr
}

func (r *exactAttachmentResolver) ResolveMemberModel(ctx context.Context, member AgentDefinition, parent string) (string, error) {
	r.parents = append(r.parents, parent)
	return r.fakeResolver.ResolveMemberModel(ctx, member, parent)
}

func (r *exactAttachmentResolver) ModelContextWindow(ctx context.Context, model string) (int, error) {
	r.windowsSeen = append(r.windowsSeen, model)
	return r.attachmentResolver.ModelContextWindow(ctx, model)
}

func (r *exactAttachmentResolver) ModelInputModalities(ctx context.Context, model string) ([]string, error) {
	r.modalitiesSeen = append(r.modalitiesSeen, model)
	return r.attachmentResolver.ModelInputModalities(ctx, model)
}

func TestSelectedAttachmentContextUsesExactRootAndChildCascade(t *testing.T) {
	team := testTeam(nil, member("inherited", nil), member("configured", nil))
	team.Orchestrator.Model = "fallback"
	team.Members[1].Agent.Model = "child"
	resolver := &exactAttachmentResolver{attachmentResolver: &attachmentResolver{
		fakeResolver: &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "fallback"}},
		windows:      map[string]int{"selected": 128000, "child": 128000, "fallback": 128000},
		modalities:   map[string][]string{"selected": {"image"}, "child": {"image"}, "fallback": {"text"}},
	}}
	rt := newTestRuntime(resolver, nil)
	rt.SetCompaction(CompactionConfig{ContextWindowTokens: 128000, Threshold: .8})
	history := []Message{{Role: "user", Files: []attachments.NativeFile{nativeTestFile([]byte("image"), "image/png")}}}
	if err := rt.ValidateSelectedModelAttachmentContext(context.Background(), "u", "w", "c", "selected", history); err != nil {
		t.Fatal(err)
	}
	if resolver.rootCalls != 0 || strings.Join(resolver.windowsSeen, ",") != "selected,selected,child" || strings.Join(resolver.modalitiesSeen, ",") != "selected,selected,child" || strings.Join(resolver.parents, ",") != "selected,selected" {
		t.Fatalf("root=%d windows=%v modalities=%v parents=%v", resolver.rootCalls, resolver.windowsSeen, resolver.modalitiesSeen, resolver.parents)
	}
	resolver.modalities["selected"] = []string{"text"}
	if err := rt.ValidateSelectedModelAttachmentContext(context.Background(), "u", "w", "c", "selected", history); !errors.Is(err, ErrModelIncompatible) {
		t.Fatalf("incompatible root: %v", err)
	}
	resolver.modalities["selected"] = []string{"image"}
	resolver.modalities["child"] = []string{"text"}
	if err := rt.ValidateSelectedModelAttachmentContext(context.Background(), "u", "w", "c", "selected", history); err == nil || errors.Is(err, ErrModelIncompatible) {
		t.Fatalf("child guard changed: %v", err)
	}
	resolver.modalityErr = errors.New("catalog offline")
	if err := rt.ValidateSelectedModelAttachmentContext(context.Background(), "u", "w", "c", "selected", history); !errors.Is(err, ErrModelCatalogUnavailable) {
		t.Fatalf("capability outage: %v", err)
	}
	resolver.modalityErr = nil
	resolver.windowErr = errors.New("catalog offline")
	if err := rt.ValidateSelectedModelAttachmentContext(context.Background(), "u", "w", "c", "selected", history); !errors.Is(err, ErrModelCatalogUnavailable) {
		t.Fatalf("window outage: %v", err)
	}
	resolver.windowErr = nil
	resolver.rootErr = errors.New("default unavailable")
	if err := rt.ValidateAttachmentContext(context.Background(), "u", "w", "c", "", history); err == nil {
		t.Fatal("legacy resolver failure ignored")
	}
}

func TestAttachmentProviderBudgetIncludesToolDefinitions(t *testing.T) {
	resolver := &attachmentResolver{fakeResolver: &fakeResolver{}, windows: map[string]int{"parent": 10000}}
	rt := newTestRuntime(resolver, nil)
	rt.SetCompaction(CompactionConfig{ContextWindowTokens: 128000, Threshold: .8})
	messages := []Message{{Role: "user", Content: "synthetic", Attachment: true}}
	if err := rt.checkAttachmentProviderInput(context.Background(), "parent", messages, nil); err != nil {
		t.Fatal(err)
	}
	fitting := []Tool{{Name: "small", Description: strings.Repeat("x", 8000)}}
	if err := rt.checkAttachmentProviderInput(context.Background(), "parent", messages, fitting); err != nil {
		t.Fatal(err)
	}
	tools := []Tool{{Name: "large", Description: strings.Repeat("x", 40000)}}
	if err := rt.checkAttachmentProviderInput(context.Background(), "parent", messages, tools); err == nil {
		t.Fatal("tool budget ignored")
	}
	if !hasAttachmentContext(messages) || hasAttachmentContext([]Message{{Role: "user", Content: "plain"}}) {
		t.Fatal("context marker lost")
	}
	if _, err := rt.AcceptTurn(context.Background(), CompletionRequest{InputID: "prepared"}); err == nil {
		t.Fatal("non-durable attachment turn accepted")
	}
}
func TestModelCatalogContextLengthMustBePositiveAndAvailable(t *testing.T) {
	for _, value := range []any{int64(128000), nil, int64(0)} {
		t.Run("window", func(t *testing.T) {
			mock := newStoreMock(t)
			mock.ExpectQuery("SELECT context_length FROM models").WithArgs("model").WillReturnRows(pgxmock.NewRows([]string{"context_length"}).AddRow(value))
			got, err := NewStore(mock).ModelContextWindow(context.Background(), "model")
			if value == int64(128000) {
				if err != nil || got != 128000 {
					t.Fatal(got, err)
				}
			} else if err == nil {
				t.Fatal("unknown context accepted")
			}
		})
	}
	mock := newStoreMock(t)
	mock.ExpectQuery("SELECT context_length FROM models").WithArgs("missing").WillReturnError(pgx.ErrNoRows)
	if _, err := NewStore(mock).ModelContextWindow(context.Background(), "missing"); err == nil {
		t.Fatal("unavailable model accepted")
	}
}

func TestModelContextAndModalitiesRequireTextOutputWithoutSunsetFilter(t *testing.T) {
	const availability = `upstream_available = true AND (architecture IS NULL OR NOT jsonb_exists(architecture, 'output_modalities') OR jsonb_exists(architecture->'output_modalities', 'text'))`

	mock := newStoreMock(t)
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT context_length FROM models WHERE id=$1 AND ` + availability)).
		WithArgs("openai/gpt-6-luna-decisions").
		WillReturnError(pgx.ErrNoRows)
	if _, err := NewStore(mock).ModelContextWindow(context.Background(), "openai/gpt-6-luna-decisions"); err == nil {
		t.Fatal("decisions-only model supplied a chat context window")
	}

	mock = newStoreMock(t)
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT architecture FROM models WHERE id=$1 AND ` + availability)).
		WithArgs("openai/gpt-6-luna-decisions").
		WillReturnError(pgx.ErrNoRows)
	if _, err := NewStore(mock).ModelInputModalities(context.Background(), "openai/gpt-6-luna-decisions"); err == nil {
		t.Fatal("decisions-only model supplied chat input modalities")
	}
}

func TestDelegatedAttachmentContextReachesChildWithoutReadingMutableParentHistory(t *testing.T) {
	team := testTeam(nil, member("reader", nil))
	resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "parent", RoleSubagent: "child"}}
	const source = "synthetic source token retained in complete context"
	provider := newFakeProvider([]providerHandler{respond("", delegateCall("delegation", "Read attachment", "Read the attached source", "reader", "", false)), respond("done")}, []providerHandler{func(_ context.Context, call providerCall) (ProviderResponse, error) {
		if !strings.Contains(call.messages[len(call.messages)-1].Content, source) {
			t.Fatal("child did not receive full attachment context")
		}
		return ProviderResponse{Message: AssistantMessage{Content: "read"}}, nil
	}})
	runtime := newTestRuntime(resolver, provider)
	runtime.SetCompaction(CompactionConfig{ContextWindowTokens: 128000, Threshold: .8})
	request := testRequest("chat", Message{Role: "user", Content: source, Attachment: true})
	_, err := runtime.ExecuteTurn(context.Background(), request, &EventBuffer{})
	if err != nil {
		t.Fatal(err)
	}
}

func nativeTestFile(data []byte, mime string) attachments.NativeFile {
	sum := sha256.Sum256(data)
	return attachments.NativeFile{ProjectID: "prj_test", OriginAPIKeyID: "key_test", WorkspaceID: "w", ChatID: "c", InputID: "cmi", AttachmentID: "catt", Name: "file.bin", MIME: mime, SHA256: hex.EncodeToString(sum[:]), Revision: 1, Bytes: int64(len(data))}
}

func TestNativeFileCapabilityAndByteLimitsFailBeforeProviderTransport(t *testing.T) {
	resolver := &attachmentResolver{fakeResolver: &fakeResolver{}, windows: map[string]int{"parent": 100000}, modalities: map[string][]string{"parent": {"text"}}}
	rt := newTestRuntime(resolver, nil)
	rt.SetCompaction(CompactionConfig{ContextWindowTokens: 128000, Threshold: .8})
	file := nativeTestFile([]byte("exact"), "application/pdf")
	err := validateNativeFiles(context.Background(), resolver, "parent", []Message{{Role: "user", Content: "read", Files: []attachments.NativeFile{file}}})
	var coded *codedError
	if !errors.As(err, &coded) || coded.code != "attachment_model_unsupported" {
		t.Fatal(err)
	}
	resolver.modalities = map[string][]string{"parent": {"file"}}
	if err := validateNativeFiles(context.Background(), resolver, "parent", []Message{{Role: "user", Content: "read", Files: []attachments.NativeFile{file}}}); err != nil {
		t.Fatal(err)
	}
	resolver.modalityErr = errors.New("catalog down")
	if err := validateNativeFiles(context.Background(), resolver, "parent", []Message{{Role: "user", Content: "read", Files: []attachments.NativeFile{file}}}); err == nil {
		t.Fatal("unknown capability accepted")
	}
	resolver.modalityErr = nil
	t.Setenv("CHAT_ATTACHMENTS_MAX_ORIGINAL_BYTES", "2")
	if err := validateNativeFiles(context.Background(), resolver, "parent", []Message{{Role: "user", Content: "read", Files: []attachments.NativeFile{file}}}); err == nil {
		t.Fatal("oversized file accepted")
	}
	t.Setenv("CHAT_ATTACHMENTS_MAX_ORIGINAL_BYTES", "20971520")
	unsupported := nativeTestFile([]byte("exact"), "application/x-unknown")
	if err := validateNativeFiles(context.Background(), resolver, "parent", []Message{{Role: "user", Content: "read", Files: []attachments.NativeFile{unsupported}}}); err == nil {
		t.Fatal("unsupported format accepted")
	}
	provider := newFakeProvider([]providerHandler{respond("never")}, nil)
	unsupportedRuntime := newTestRuntime(resolver, provider)
	request := testRequest("chat", Message{Role: "user", Content: "read", Files: []attachments.NativeFile{unsupported}})
	_, _ = unsupportedRuntime.ExecuteTurn(context.Background(), request, &EventBuffer{})
	if provider.CallCount() != 0 {
		t.Fatal("paid transport happened for an unsupported file")
	}
}

func TestCompactionSeesNativeFilesAndRetainsThem(t *testing.T) {
	file := nativeTestFile([]byte("native source body"), "application/pdf")
	u1 := Message{Role: "user", Content: strings.Repeat("a", 100000), Files: []attachments.NativeFile{file}}
	a1 := longMessage("assistant", "b", 100000)
	u2 := longMessage("user", "c", 100)
	rt, provider, buf := newCompactRuntime(t, 100000, 0.5, respondUsage("compact summary", 2, 1))
	_, err := rt.ExecuteTurn(testCtx(t), testRequest("cht_1", u1, a1, u2), buf)
	if err != nil {
		t.Fatal(err)
	}
	compaction := provider.ChildCalls()
	if len(compaction) != 1 || len(compaction[0].messages[1].Files) != 1 || compaction[0].messages[1].Files[0].AttachmentID != file.AttachmentID {
		t.Fatalf("compaction did not receive native files: %+v", compaction)
	}
	parent := provider.ParentCalls()
	if len(parent) != 1 || len(parent[0].messages[2].Files) != 0 {
		t.Fatalf("post-compact history changed: %+v", parent)
	}
}

func TestDelegatedNativeFilesReachChildWithoutTextProjection(t *testing.T) {
	file := nativeTestFile([]byte("native source body"), "application/pdf")
	team := testTeam(nil, member("reader", nil))
	resolver := &attachmentResolver{fakeResolver: &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "parent", RoleSubagent: "child"}}, windows: map[string]int{"parent": 128000, "child": 128000}}
	provider := newFakeProvider([]providerHandler{respond("", delegateCall("delegation", "Read attachment", "Read the attached source", "reader", "", false)), respond("done")}, []providerHandler{func(_ context.Context, call providerCall) (ProviderResponse, error) {
		if len(call.messages) != 2 || len(call.messages[1].Files) != 1 || call.messages[1].Files[0].AttachmentID != file.AttachmentID {
			t.Fatalf("child did not receive native files: %+v", call.messages)
		}
		if strings.Contains(call.messages[1].Content, "native source body") {
			t.Fatal("child received text projection")
		}
		return ProviderResponse{Message: AssistantMessage{Content: "read"}}, nil
	}})
	runtime := newTestRuntime(resolver, provider)
	runtime.SetCompaction(CompactionConfig{ContextWindowTokens: 128000, Threshold: .8})
	request := testRequest("chat", Message{Role: "user", Content: "Read the attached source", Files: []attachments.NativeFile{file}})
	if _, err := runtime.ExecuteTurn(context.Background(), request, &EventBuffer{}); err != nil {
		t.Fatal(err)
	}
}

func TestModelInputModalitiesComeFromTheModelArchitecture(t *testing.T) {
	mock := newStoreMock(t)
	mock.ExpectQuery("SELECT architecture FROM models").WithArgs("model").WillReturnRows(pgxmock.NewRows([]string{"architecture"}).AddRow([]byte(`{"input_modalities":["text","file"],"output_modalities":["text"]}`)))
	got, err := NewStore(mock).ModelInputModalities(context.Background(), "model")
	if err != nil || len(got) != 2 || got[0] != "text" || got[1] != "file" {
		t.Fatal(got, err)
	}
	mock = newStoreMock(t)
	mock.ExpectQuery("SELECT architecture FROM models").WithArgs("missing").WillReturnError(pgx.ErrNoRows)
	if _, err := NewStore(mock).ModelInputModalities(context.Background(), "missing"); err == nil {
		t.Fatal("missing architecture accepted")
	}
	mock = newStoreMock(t)
	mock.ExpectQuery("SELECT architecture FROM models").WithArgs("invalid").WillReturnRows(pgxmock.NewRows([]string{"architecture"}).AddRow([]byte(`{}`)))
	if _, err := NewStore(mock).ModelInputModalities(context.Background(), "invalid"); err == nil {
		t.Fatal("missing input modalities accepted")
	}
}

func TestTurnStartedAttachmentManifestIsMetadataOnly(t *testing.T) {
	file := nativeTestFile([]byte("secret original bytes"), "application/pdf")
	provider := newFakeProvider([]providerHandler{respond("done")}, nil)
	runtime := newTestRuntime(&fakeResolver{}, provider)
	request := testRequest("chat", Message{Role: "user", Content: "read", Files: []attachments.NativeFile{file}})
	request.Attachments = []attachments.Manifest{{ID: file.AttachmentID, Name: file.Name, MIME: file.MIME, Mode: "native", Revision: file.Revision, SHA256: file.SHA256, Bytes: file.Bytes, Conversion: map[string]any{"status": "not_required"}}}
	buf := &EventBuffer{}
	if _, err := runtime.ExecuteTurn(context.Background(), request, buf); err != nil {
		t.Fatal(err)
	}
	started := eventsOfType(buf.Events(), EventTurnStarted)
	if len(started) != 1 {
		t.Fatalf("turn.started = %d", len(started))
	}
	raw, _ := json.Marshal(started[0].Payload)
	wire := string(raw)
	for _, forbidden := range []string{"data:", "secret original bytes", "storage_key", "storage_disk", base64.StdEncoding.EncodeToString([]byte("secret original bytes"))} {
		if strings.Contains(wire, forbidden) {
			t.Fatalf("turn.started leaked %q: %s", forbidden, wire)
		}
	}
}
