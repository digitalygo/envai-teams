package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/imagegen"
	"github.com/digitalygo/envai-api/apps/execution-plane/internal/subagent"
)

type fakeImageGenerator struct {
	mu          sync.Mutex
	bearer      string
	requests    []imagegen.Request
	filesystems []fakesystem.Filesystem
	result      imagegen.Result
	err         error
}

func (f *fakeImageGenerator) Generate(_ context.Context, bearer string, req imagegen.Request, fs fakesystem.Filesystem) (imagegen.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.bearer = bearer
	f.requests = append(f.requests, req)
	f.filesystems = append(f.filesystems, fs)
	return f.result, f.err
}

func (f *fakeImageGenerator) Request() (string, imagegen.Request, fakesystem.Filesystem) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == 0 {
		return f.bearer, imagegen.Request{}, nil
	}
	return f.bearer, f.requests[0], f.filesystems[0]
}

func (f *fakeImageGenerator) CallCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.requests)
}

func TestGenerateImageToolParams(t *testing.T) {
	t.Parallel()

	if generateImageToolParams["type"] != "object" {
		t.Fatalf("schema type = %v, want object", generateImageToolParams["type"])
	}
	required, ok := generateImageToolParams["required"].([]string)
	if !ok || len(required) != 1 || required[0] != "prompt" {
		t.Fatalf("required = %v, want [prompt]", generateImageToolParams["required"])
	}
	properties, ok := generateImageToolParams["properties"].(map[string]any)
	if !ok {
		t.Fatalf("properties = %T, want map[string]any", generateImageToolParams["properties"])
	}
	for _, name := range []string{"model", "prompt", "aspect_ratio", "width", "height", "resolution", "format", "quality", "output_name"} {
		if _, ok := properties[name]; !ok {
			t.Errorf("properties missing %q", name)
		}
	}
	model, ok := properties["model"].(map[string]any)
	if !ok || model["description"] != "Platform image model id from the image model catalog. Optional: when omitted the default model is used. Unknown ids are rejected with the list of valid models." {
		t.Errorf("model schema = %v, want catalog description", properties["model"])
	}
	for _, forbidden := range []string{"webhook_url", "bearer", "base64", "image_base64"} {
		if _, ok := properties[forbidden]; ok {
			t.Errorf("properties contains forbidden field %q", forbidden)
		}
	}
	encoded, err := json.Marshal(generateImageToolParams)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "webhook_url") {
		t.Errorf("schema contains webhook_url: %s", encoded)
	}
	wantDescription := "Generates an image via the platform image service, waits for completion and stores it under /artifact (the tool result contains the artifact paths). model is optional; pass a valid platform image model id or omit it to use the default."
	if generateImageTool().Description != wantDescription {
		t.Errorf("tool description = %q, want %q", generateImageTool().Description, wantDescription)
	}
}

func TestParseImageRequest(t *testing.T) {
	t.Parallel()

	for _, args := range []map[string]any{
		{},
		{"prompt": " "},
		{"model": "model/name"},
		{"model": "model/name", "prompt": " "},
	} {
		if _, err := parseImageRequest(args); err == nil {
			t.Errorf("parseImageRequest(%v) error = nil, want error", args)
		}
	}

	withoutModel, err := parseImageRequest(map[string]any{"prompt": "a prompt"})
	if err != nil {
		t.Fatal(err)
	}
	if withoutModel.Model != "" || withoutModel.Prompt != "a prompt" {
		t.Fatalf("parseImageRequest() without model = %+v, want empty model and prompt", withoutModel)
	}

	got, err := parseImageRequest(map[string]any{
		"model":        "model/name",
		"prompt":       "a prompt",
		"aspect_ratio": "4:3",
		"width":        float64(1024),
		"height":       768,
		"resolution":   "1k",
		"format":       "png",
		"quality":      float64(80),
		"output_name":  "render.png",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := imagegen.Request{
		Model:       "model/name",
		Prompt:      "a prompt",
		AspectRatio: "4:3",
		Width:       1024,
		Height:      768,
		Resolution:  "1k",
		Format:      "png",
		Quality:     80,
		OutputName:  "render.png",
	}
	if got != want {
		t.Errorf("parseImageRequest() = %+v, want %+v", got, want)
	}
}

func TestImageToolExecutorsEmitArtifactsInOrder(t *testing.T) {
	t.Parallel()

	result := imagegen.Result{
		GenerationID: "igr_1",
		CostUSD:      0.0039,
		Artifacts: []imagegen.Artifact{
			{ID: "art_1", Name: "one.png", Path: "/artifact/art_1/one.png", MediaType: "image/png", Size: 10},
			{ID: "art_2", Name: "two.jpg", Path: "/artifact/art_2/two.jpg", MediaType: "image/jpeg", Size: 20},
		},
	}
	callbackURL := "https://callback.example/api/v1/webhooks/image-generations/callback-secret"

	t.Run("parent", func(t *testing.T) {
		t.Parallel()
		buf := &EventBuffer{}
		st := imageToolTestState(buf)
		gen := &fakeImageGenerator{result: result}
		rt := &Runtime{}
		out := rt.executeParentImageToolWithGenerator(st, ToolCall{
			ID:        "tc_1",
			Name:      "generate_image",
			Arguments: `{"model":"model/name","prompt":"draw a landscape","callback_url":"https://callback.example/api/v1/webhooks/image-generations/callback-secret","bearer":"bearer-secret"}`,
		}, gen)
		if out.isError || out.content != renderImageResult(result) {
			t.Fatalf("parent result = %+v, want successful rendered result", out)
		}
		var rendered map[string]any
		if err := json.Unmarshal([]byte(out.content), &rendered); err != nil {
			t.Fatal(err)
		}
		if rendered["cost_usd"] != result.CostUSD {
			t.Fatalf("rendered cost_usd = %v, want %v", rendered["cost_usd"], result.CostUSD)
		}
		bearer, req, fs := gen.Request()
		if bearer != "bearer-secret" || fs != st.fs {
			t.Errorf("generator credentials/filesystem = %q/%v, want bearer and state filesystem", bearer, fs)
		}
		if req.UserID != "user-1" || req.WorkspaceID != "workspace-1" || req.ChatID != "chat-1" || req.TurnID != "cmpl_turn" || req.AgentInstanceID != "ag_parent" || req.AgentName != "orchestrator" || !strings.HasPrefix(req.CallID, "call_") {
			t.Errorf("parent image scope = %+v", req)
		}
		assertImageEvents(t, buf.Events(), "orchestrator", result, callbackURL, "bearer-secret")
		if got := st.parent.Usage.CostUSD; got != result.CostUSD {
			t.Fatalf("parent image cost = %v, want %v", got, result.CostUSD)
		}
	})

	t.Run("child", func(t *testing.T) {
		t.Parallel()
		buf := &EventBuffer{}
		st := imageToolTestState(buf)
		child := &childTask{
			st:         st,
			completion: &Completion{InstanceID: "ag_child"},
			member:     Member{Agent: AgentDefinition{Name: "researcher"}},
			derived:    subagent.PermissionSet{"generate_image": true},
			agent:      &AgentRef{InstanceID: "ag_child", Name: "researcher", Role: "leaf", ParentID: "ag_parent"},
		}
		gen := &fakeImageGenerator{result: result}
		rt := &Runtime{}
		content, isError, err := rt.executeChildImageToolWithGenerator(context.Background(), child, ToolCall{
			ID:        "tc_1",
			Name:      "generate_image",
			Arguments: `{"model":"model/name","prompt":"draw a landscape","callback_url":"https://callback.example/api/v1/webhooks/image-generations/callback-secret","bearer":"bearer-secret"}`,
		}, gen)
		if err != nil || isError || content != renderImageResult(result) {
			t.Fatalf("child result = %q, %v, %v", content, isError, err)
		}
		bearer, req, fs := gen.Request()
		if bearer != "bearer-secret" || fs != st.fs {
			t.Errorf("generator credentials/filesystem = %q/%v, want bearer and state filesystem", bearer, fs)
		}
		if req.UserID != "user-1" || req.WorkspaceID != "workspace-1" || req.ChatID != "chat-1" || req.TurnID != "cmpl_turn" || req.AgentInstanceID != "ag_child" || req.AgentName != "researcher" || !strings.HasPrefix(req.CallID, "call_") {
			t.Errorf("child image scope = %+v", req)
		}
		assertImageEvents(t, buf.Events(), "researcher", result, callbackURL, "bearer-secret")
		if got := child.completion.Usage.CostUSD; got != result.CostUSD {
			t.Fatalf("child image cost = %v, want %v", got, result.CostUSD)
		}
	})
}

func TestImageToolErrorAndUnavailableEvents(t *testing.T) {
	t.Parallel()

	t.Run("generation error", func(t *testing.T) {
		t.Parallel()
		buf := &EventBuffer{}
		st := imageToolTestState(buf)
		gen := &fakeImageGenerator{err: &imagegen.GenerationError{GenerationID: "igr_failed", Status: imagegen.StatusFailed}}
		result := (&Runtime{}).executeParentImageToolWithGenerator(st, validImageToolCall(), gen)
		if !result.isError {
			t.Fatal("parent generation error isError = false, want true")
		}
		complete := eventsOfType(buf.Events(), EventAgentToolComplete)
		if len(complete) != 1 || complete[0].Payload["is_error"] != true {
			t.Fatalf("complete events = %+v, want one error completion", complete)
		}
		assertImageToolUsage(t, complete[0].Payload["usage"], 0)
		if !strings.Contains(complete[0].Payload["result"].(string), "image_generation_failed") || !strings.Contains(complete[0].Payload["result"].(string), "igr_failed") || !strings.Contains(complete[0].Payload["result"].(string), "status=failed") {
			t.Errorf("error result = %q", complete[0].Payload["result"])
		}
	})

	t.Run("unavailable parent and child", func(t *testing.T) {
		t.Parallel()
		parentBuffer := &EventBuffer{}
		parentState := imageToolTestState(parentBuffer)
		parentResult := (&Runtime{}).executeParentImageTool(parentState, validImageToolCall())
		if !parentResult.isError || !strings.Contains(parentResult.content, "image_generation_unavailable") {
			t.Errorf("parent unavailable result = %+v", parentResult)
		}
		parentComplete := eventsOfType(parentBuffer.Events(), EventAgentToolComplete)
		if len(parentComplete) != 1 || parentComplete[0].Payload["is_error"] != true || !strings.Contains(parentComplete[0].Payload["result"].(string), "image_generation_unavailable") {
			t.Errorf("parent unavailable events = %+v", parentComplete)
		}
		if len(parentComplete) == 1 {
			assertImageToolUsage(t, parentComplete[0].Payload["usage"], 0)
		}

		childBuffer := &EventBuffer{}
		childState := imageToolTestState(childBuffer)
		child := &childTask{
			st:         childState,
			completion: &Completion{InstanceID: "ag_child"},
			member:     Member{Agent: AgentDefinition{Name: "researcher"}},
			derived:    subagent.PermissionSet{"generate_image": true},
			agent:      &AgentRef{InstanceID: "ag_child", Name: "researcher", Role: "leaf", ParentID: "ag_parent"},
		}
		content, isError, err := (&Runtime{}).executeChildImageTool(context.Background(), child, validImageToolCall())
		if err != nil || !isError || !strings.Contains(content, "image_generation_unavailable") {
			t.Errorf("child unavailable result = %q, %v, %v", content, isError, err)
		}
		childComplete := eventsOfType(childBuffer.Events(), EventAgentToolComplete)
		if len(childComplete) != 1 || childComplete[0].Payload["is_error"] != true || !strings.Contains(childComplete[0].Payload["result"].(string), "image_generation_unavailable") {
			t.Errorf("child unavailable events = %+v", childComplete)
		}
		if len(childComplete) == 1 {
			assertImageToolUsage(t, childComplete[0].Payload["usage"], 0)
		}
	})
}

func TestImageToolPermissionDenied(t *testing.T) {
	t.Parallel()

	t.Run("parent", func(t *testing.T) {
		t.Parallel()
		buf := &EventBuffer{}
		st := imageToolTestState(buf)
		st.perms = PermissionSet{}
		gen := &fakeImageGenerator{result: imagegen.Result{
			GenerationID: "igr_denied",
			Artifacts:    []imagegen.Artifact{{ID: "art_denied", Name: "denied.png"}},
		}}

		result := (&Runtime{}).executeParentImageToolWithGenerator(st, validImageToolCall(), gen)
		if !result.isError {
			t.Fatal("parent permission-denied result isError = false, want true")
		}
		assertImagePermissionDenied(t, result.content, buf.Events(), "orchestrator")
		if calls := gen.CallCount(); calls != 0 {
			t.Fatalf("parent generator calls = %d, want 0", calls)
		}
	})

	t.Run("child", func(t *testing.T) {
		t.Parallel()
		buf := &EventBuffer{}
		st := imageToolTestState(buf)
		child := &childTask{
			st:         st,
			completion: &Completion{InstanceID: "ag_child"},
			member:     Member{Agent: AgentDefinition{Name: "researcher"}},
			derived:    subagent.PermissionSet{},
			agent:      &AgentRef{InstanceID: "ag_child", Name: "researcher", Role: "leaf", ParentID: "ag_parent"},
		}
		gen := &fakeImageGenerator{result: imagegen.Result{
			GenerationID: "igr_denied",
			Artifacts:    []imagegen.Artifact{{ID: "art_denied", Name: "denied.png"}},
		}}

		content, isError, err := (&Runtime{}).executeChildImageToolWithGenerator(context.Background(), child, validImageToolCall(), gen)
		if err != nil || !isError {
			t.Fatalf("child permission-denied result = %q, %v, %v; want structured error", content, isError, err)
		}
		assertImagePermissionDenied(t, content, buf.Events(), "researcher")
		if calls := gen.CallCount(); calls != 0 {
			t.Fatalf("child generator calls = %d, want 0", calls)
		}
	})
}

func assertImagePermissionDenied(t *testing.T, content string, events []Event, agentName string) {
	t.Helper()
	if !strings.Contains(content, `"error":"permission_denied"`) || !strings.Contains(content, "generate_image is not permitted for this agent") {
		t.Fatalf("permission-denied content = %q", content)
	}
	if len(events) != 2 || events[0].Type != EventAgentToolStart || events[1].Type != EventAgentToolComplete {
		t.Fatalf("permission-denied events = %+v, want start then complete", events)
	}
	if events[1].Payload["is_error"] != true || events[1].Payload["result"] != content {
		t.Fatalf("permission-denied complete payload = %+v", events[1].Payload)
	}
	assertImageToolUsage(t, events[1].Payload["usage"], 0)
	if len(eventsOfType(events, EventAgentArtifact)) != 0 {
		t.Fatalf("permission-denied events contain artifacts: %+v", events)
	}
	if events[1].Agent == nil || events[1].Agent.Name != agentName {
		t.Fatalf("permission-denied complete agent = %+v, want %s", events[1].Agent, agentName)
	}
}

func TestImageToolErrorMapping(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		err  error
		code string
		text string
	}{
		{name: "timeout sentinel", err: imagegen.ErrTimeout, code: "image_generation_timeout", text: "timed out"},
		{name: "timeout typed", err: &imagegen.ImageGenerationTimeoutError{GenerationID: "igr_timeout"}, code: "image_generation_timeout", text: "igr_timeout"},
		{name: "pending sentinel", err: imagegen.ErrPendingLimit, code: "image_generation_limit", text: "pending limit"},
		{name: "pending typed", err: &imagegen.PendingLimitError{Scope: "user", Limit: 1, Current: 1}, code: "image_generation_limit", text: "pending limit"},
		{name: "generation", err: &imagegen.GenerationError{GenerationID: "igr_failed", Status: "failed"}, code: "image_generation_failed", text: "status=failed"},
		{name: "unknown model", err: &imagegen.UnknownModelError{Requested: "model/missing", Valid: []string{"model/one", "model/two"}}, code: "image_generation_invalid_model", text: "model/one, model/two"},
		{name: "other", err: errors.New("underlying image service failure"), code: "image_generation_error", text: "underlying image service failure"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			content := imageToolErrorContent(tt.err)
			if !strings.Contains(content, `"error":"`+tt.code+`"`) || !strings.Contains(content, tt.text) {
				t.Errorf("imageToolErrorContent() = %q, want code %q and %q", content, tt.code, tt.text)
			}
			if strings.Contains(content, "secret bearer") || strings.Contains(content, "callback URL") {
				t.Errorf("imageToolErrorContent() leaked error details: %q", content)
			}
		})
	}
}

func imageToolTestState(sink EventSink) *turnState {
	return &turnState{
		ctx: context.Background(),
		req: CompletionRequest{
			UserID:      "user-1",
			WorkspaceID: "workspace-1",
			ChatID:      "chat-1",
			BearerToken: "bearer-secret",
		},
		team:             TeamDefinition{Orchestrator: AgentDefinition{Name: "orchestrator"}},
		sink:             sink,
		fs:               fakesystem.NewMemory("workspace-1"),
		parent:           &Completion{InstanceID: "ag_parent"},
		turnID:           "cmpl_turn",
		parentInstanceID: "ag_parent",
		perms:            PermissionSet{"generate_image": true},
	}
}

func validImageToolCall() ToolCall {
	return ToolCall{Name: "generate_image", Arguments: `{"model":"model/name","prompt":"draw a landscape"}`}
}

func assertImageToolUsage(t *testing.T, value any, wantCost float64) {
	t.Helper()
	usage, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("image tool usage = %v, want object", value)
	}
	if usage["input_tokens"] != 0 || usage["output_tokens"] != 0 {
		t.Errorf("image tool token usage = %v/%v, want 0/0", usage["input_tokens"], usage["output_tokens"])
	}
	if got, ok := usage["cost_usd"].(float64); !ok || got != wantCost {
		t.Errorf("image tool cost usage = %v, want %v", usage["cost_usd"], wantCost)
	}
	if duration, ok := usage["duration_ms"].(int64); !ok || duration < 0 {
		t.Errorf("image tool duration usage = %v, want non-negative int64", usage["duration_ms"])
	}
}

func assertImageEvents(t *testing.T, events []Event, agentName string, result imagegen.Result, callbackURL, bearer string) {
	t.Helper()
	if len(events) != 4 {
		t.Fatalf("events = %d, want start, two artifacts, complete: %+v", len(events), events)
	}
	if events[0].Type != EventAgentToolStart || events[1].Type != EventAgentArtifact || events[2].Type != EventAgentArtifact || events[3].Type != EventAgentToolComplete {
		t.Fatalf("event order = %v, want start, artifact, artifact, complete", []string{events[0].Type, events[1].Type, events[2].Type, events[3].Type})
	}
	for _, event := range events {
		if event.Agent == nil || event.Agent.Name != agentName {
			t.Errorf("event agent = %+v, want %s", event.Agent, agentName)
		}
	}
	start := events[0]
	callID, ok := start.Payload["call_id"].(string)
	if !ok || !strings.HasPrefix(callID, "call_") {
		t.Fatalf("start call_id = %v, want call_ id", start.Payload["call_id"])
	}
	if start.Payload["tool_name"] != "generate_image" || start.Payload["kind"] != ToolKindServer {
		t.Errorf("start payload = %v", start.Payload)
	}
	args, ok := start.Payload["args"].(map[string]any)
	if !ok || args["model"] != "model/name" || args["prompt"] != "draw a landscape" {
		t.Errorf("start args = %v", start.Payload["args"])
	}
	for i, artifact := range result.Artifacts {
		payload := events[i+1].Payload
		if payload["artifact_id"] != artifact.ID || payload["name"] != artifact.Name || payload["path"] != artifact.Path || payload["media_type"] != artifact.MediaType || payload["size"] != artifact.Size {
			t.Errorf("artifact[%d] payload = %v, want id/name/path/type/size from %+v", i, payload, artifact)
		}
	}
	complete := events[3]
	if complete.Payload["call_id"] != callID || complete.Payload["is_error"] != false || complete.Payload["result"] != renderImageResult(result) {
		t.Errorf("complete payload = %v", complete.Payload)
	}
	assertImageToolUsage(t, complete.Payload["usage"], result.CostUSD)
	encoded, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), bearer) || strings.Contains(string(encoded), callbackURL) {
		t.Errorf("events contain sensitive value: %s", encoded)
	}
}
