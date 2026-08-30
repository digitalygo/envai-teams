package orchestrator

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/fakesystem"
)

func TestRegisterArtifactToolParams(t *testing.T) {
	t.Parallel()

	if registerArtifactToolParams["type"] != "object" {
		t.Fatalf("schema type = %v, want object", registerArtifactToolParams["type"])
	}
	if registerArtifactToolParams["additionalProperties"] != false {
		t.Fatalf("additionalProperties = %v, want false", registerArtifactToolParams["additionalProperties"])
	}
	required, ok := registerArtifactToolParams["required"].([]string)
	if !ok || len(required) != 1 || required[0] != "path" {
		t.Fatalf("required = %v, want [path]", registerArtifactToolParams["required"])
	}
	properties, ok := registerArtifactToolParams["properties"].(map[string]any)
	if !ok {
		t.Fatalf("properties = %T, want map[string]any", registerArtifactToolParams["properties"])
	}
	wantProperties := map[string]string{
		"path":       "Workspace path of the artifact file under /artifact (for example /artifact/report.md)",
		"name":       "defaults to the file basename",
		"media_type": "defaults to the type derived from the file extension",
	}
	for name, description := range wantProperties {
		property, ok := properties[name].(map[string]any)
		if !ok || property["type"] != "string" || property["description"] != description {
			t.Errorf("property %q = %v, want string with description %q", name, properties[name], description)
		}
	}
	encoded, err := json.Marshal(registerArtifactToolParams)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"bearer", "webhook"} {
		if strings.Contains(strings.ToLower(string(encoded)), forbidden) {
			t.Errorf("schema contains forbidden field %q: %s", forbidden, encoded)
		}
	}
	tool := registerArtifactTool()
	if tool.Kind != ToolKindServer || tool.Name != "register_artifact" || tool.Description != registerArtifactToolDescription {
		t.Errorf("tool = %+v, want server register_artifact tool", tool)
	}
}

func TestParseRegisterArtifactArgs(t *testing.T) {
	t.Parallel()

	valid := []struct {
		name string
		args map[string]any
		path string
		file string
	}{
		{name: "relative artifact path", args: map[string]any{"path": "artifact/report.md"}, path: "/artifact/report.md", file: "report.md"},
		{name: "absolute artifact path", args: map[string]any{"path": "/artifact/report.md"}, path: "/artifact/report.md", file: "report.md"},
		{name: "trailing slash", args: map[string]any{"path": "/artifact/report.md/"}, path: "/artifact/report.md", file: "report.md"},
	}
	for _, tt := range valid {
		t.Run(tt.name, func(t *testing.T) {
			path, name, mediaType, err := parseRegisterArtifactArgs(tt.args)
			if err != nil {
				t.Fatalf("parseRegisterArtifactArgs() error = %v", err)
			}
			if path != tt.path || name != tt.file || mediaType != "text/markdown" {
				t.Errorf("parseRegisterArtifactArgs() = %q, %q, %q; want %q, %q, text/markdown", path, name, mediaType, tt.path, tt.file)
			}
		})
	}

	invalid := []struct {
		name string
		path string
	}{
		{name: "empty", path: ""},
		{name: "outside artifact", path: "/wiki/report.md"},
		{name: "parent segment", path: ".."},
		{name: "artifact escape", path: "/artifact/../etc"},
		{name: "nested parent segment", path: "/artifact/reports/../report.md"},
	}
	for _, tt := range invalid {
		t.Run(tt.name, func(t *testing.T) {
			_, _, _, err := parseRegisterArtifactArgs(map[string]any{"path": tt.path})
			if err == nil {
				t.Fatal("parseRegisterArtifactArgs() error = nil, want error")
			}
			if code := toolErrCode(err, ""); code != "artifact_path_invalid" {
				t.Errorf("error code = %q, want artifact_path_invalid (%v)", code, err)
			}
		})
	}

	path, name, mediaType, err := parseRegisterArtifactArgs(map[string]any{
		"path":       "artifact/report.md",
		"name":       "summary.custom",
		"media_type": "application/custom",
	})
	if err != nil {
		t.Fatal(err)
	}
	if path != "/artifact/report.md" || name != "summary.custom" || mediaType != "application/custom" {
		t.Errorf("provided metadata = %q, %q, %q", path, name, mediaType)
	}
}

func TestArtifactMediaType(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"report.PNG":    "image/png",
		"photo.jpg":     "image/jpeg",
		"photo.jpeg":    "image/jpeg",
		"animation.gif": "image/gif",
		"image.webp":    "image/webp",
		"diagram.svg":   "image/svg+xml",
		"document.pdf":  "application/pdf",
		"notes.md":      "text/markdown",
		"notes.txt":     "text/plain",
		"data.json":     "application/json",
		"data.csv":      "text/csv",
		"page.html":     "text/html",
		"config.yaml":   "application/yaml",
		"config.yml":    "application/yaml",
		"script.js":     "text/javascript",
		"script.ts":     "text/javascript",
		"main.go":       "text/x-go",
		"index.php":     "text/x-php",
		"job.py":        "text/x-python",
		"query.sql":     "text/sql",
		"document.xml":  "application/xml",
		"archive.bin":   "application/octet-stream",
	}
	for name, want := range cases {
		if got := artifactMediaType(name, ""); got != want {
			t.Errorf("artifactMediaType(%q, empty) = %q, want %q", name, got, want)
		}
	}
	if got := artifactMediaType("report.md", "application/custom"); got != "application/custom" {
		t.Errorf("provided media type = %q, want application/custom", got)
	}
}

func TestNewArtifactID(t *testing.T) {
	t.Parallel()

	seen := make(map[string]bool)
	for i := 0; i < 16; i++ {
		id := newArtifactID()
		if !strings.HasPrefix(id, "art_") || len(id) != len("art_")+32 {
			t.Fatalf("newArtifactID() = %q, want art_ plus 32 hex characters", id)
		}
		if _, err := hex.DecodeString(strings.TrimPrefix(id, "art_")); err != nil {
			t.Fatalf("newArtifactID() = %q, suffix is not lowercase hex: %v", id, err)
		}
		if seen[id] {
			t.Fatalf("newArtifactID() repeated %q", id)
		}
		seen[id] = true
	}
}

func TestRegisterArtifactToolParentAndChild(t *testing.T) {
	t.Parallel()

	t.Run("parent", func(t *testing.T) {
		t.Parallel()
		buf := &EventBuffer{}
		st := imageToolTestState(buf)
		mem := fakesystem.NewMemory("workspace-1")
		if err := mem.Preseed(map[string][]byte{"/artifact/report.md": []byte("report")}); err != nil {
			t.Fatal(err)
		}
		st.fs = mem
		result := (&Runtime{}).executeParentRegisterArtifactTool(st, ToolCall{
			ID:        "tc_parent",
			Name:      "register_artifact",
			Arguments: `{"path":"artifact/report.md"}`,
		})
		if result.isError {
			t.Fatalf("parent result = %+v, want success", result)
		}
		assertRegisteredArtifactSuccess(t, buf.Events(), result.content, "orchestrator")
	})

	t.Run("child", func(t *testing.T) {
		t.Parallel()
		buf := &EventBuffer{}
		st := imageToolTestState(buf)
		mem := fakesystem.NewMemory("workspace-1")
		if err := mem.Preseed(map[string][]byte{"/artifact/report.md": []byte("report")}); err != nil {
			t.Fatal(err)
		}
		st.fs = mem
		child := &childTask{
			st:         st,
			completion: &Completion{InstanceID: "ag_child"},
			agent:      &AgentRef{InstanceID: "ag_child", Name: "researcher", Role: "leaf", ParentID: "ag_parent"},
		}
		content, isError, err := (&Runtime{}).executeChildRegisterArtifactTool(context.Background(), child, ToolCall{
			ID:        "tc_child",
			Name:      "register_artifact",
			Arguments: `{"path":"/artifact/report.md"}`,
		})
		if err != nil || isError {
			t.Fatalf("child result = %q, %v, %v; want success", content, isError, err)
		}
		assertRegisteredArtifactSuccess(t, buf.Events(), content, "researcher")
	})
}

func TestRegisterArtifactToolErrors(t *testing.T) {
	t.Parallel()

	t.Run("missing file", func(t *testing.T) {
		t.Parallel()
		buf := &EventBuffer{}
		st := imageToolTestState(buf)
		result := (&Runtime{}).executeParentRegisterArtifactTool(st, ToolCall{
			Name:      "register_artifact",
			Arguments: `{"path":"/artifact/missing.md"}`,
		})
		if !result.isError || !strings.Contains(result.content, `"artifact_not_found"`) {
			t.Fatalf("missing result = %+v, want artifact_not_found", result)
		}
		assertRegisterArtifactErrorEvents(t, buf.Events(), result.content)
	})

	t.Run("directory", func(t *testing.T) {
		t.Parallel()
		buf := &EventBuffer{}
		st := imageToolTestState(buf)
		mem := fakesystem.NewMemory("workspace-1")
		if err := mem.Preseed(map[string][]byte{"/artifact/reports/report.md": []byte("report")}); err != nil {
			t.Fatal(err)
		}
		st.fs = mem
		result := (&Runtime{}).executeParentRegisterArtifactTool(st, ToolCall{
			Name:      "register_artifact",
			Arguments: `{"path":"/artifact/reports"}`,
		})
		if !result.isError || !strings.Contains(result.content, `"artifact_not_found"`) {
			t.Fatalf("directory result = %+v, want artifact_not_found", result)
		}
		assertRegisterArtifactErrorEvents(t, buf.Events(), result.content)
	})

	t.Run("outside artifact does not stat", func(t *testing.T) {
		t.Parallel()
		buf := &EventBuffer{}
		st := imageToolTestState(buf)
		fs := &registerArtifactTrackingFS{Filesystem: fakesystem.NewMemory("workspace-1")}
		st.fs = fs
		result := (&Runtime{}).executeParentRegisterArtifactTool(st, ToolCall{
			Name:      "register_artifact",
			Arguments: `{"path":"/wiki/report.md"}`,
		})
		if !result.isError || !strings.Contains(result.content, `"artifact_path_invalid"`) {
			t.Fatalf("outside result = %+v, want artifact_path_invalid", result)
		}
		if fs.statCalls != 0 {
			t.Fatalf("Stat calls = %d, want 0", fs.statCalls)
		}
		assertRegisterArtifactErrorEvents(t, buf.Events(), result.content)
	})
}

type registerArtifactTrackingFS struct {
	fakesystem.Filesystem
	statCalls int
}

func (f *registerArtifactTrackingFS) Stat(ctx context.Context, path string) (fakesystem.FileInfo, error) {
	f.statCalls++
	return f.Filesystem.Stat(ctx, path)
}

func assertRegisteredArtifactSuccess(t *testing.T, events []Event, content, agentName string) {
	t.Helper()
	if len(events) != 3 {
		t.Fatalf("events = %+v, want start, artifact, complete", events)
	}
	if events[0].Type != EventAgentToolStart || events[1].Type != EventAgentArtifact || events[2].Type != EventAgentToolComplete {
		t.Fatalf("event order = %v, want start, artifact, complete", []string{events[0].Type, events[1].Type, events[2].Type})
	}
	for _, event := range events {
		if event.Agent == nil || event.Agent.Name != agentName {
			t.Errorf("event agent = %+v, want %s", event.Agent, agentName)
		}
	}
	start := events[0]
	callID, ok := start.Payload["call_id"].(string)
	if !ok || !strings.HasPrefix(callID, "call_") {
		t.Fatalf("start call_id = %v, want call_ prefix", start.Payload["call_id"])
	}
	if start.Payload["tool_name"] != "register_artifact" || start.Payload["kind"] != ToolKindServer {
		t.Errorf("start payload = %v", start.Payload)
	}
	artifact := events[1].Payload
	artifactID, ok := artifact["artifact_id"].(string)
	if !ok || !strings.HasPrefix(artifactID, "art_") {
		t.Fatalf("artifact_id = %v, want art_ prefix", artifact["artifact_id"])
	}
	if artifact["name"] != "report.md" || artifact["path"] != "/artifact/report.md" || artifact["media_type"] != "text/markdown" || artifact["size"] != int64(6) {
		t.Fatalf("artifact payload = %v, want report.md, path, media type and size", artifact)
	}
	complete := events[2]
	if complete.Payload["call_id"] != callID || complete.Payload["is_error"] != false {
		t.Errorf("complete payload = %v, want matching call id and is_error false", complete.Payload)
	}
	assertImageToolUsage(t, complete.Payload["usage"], 0)
	if complete.Payload["result"] != content {
		t.Errorf("complete result = %v, want %q", complete.Payload["result"], content)
	}
	var result struct {
		ArtifactID string `json:"artifact_id"`
		Name       string `json:"name"`
		Path       string `json:"path"`
		MediaType  string `json:"media_type"`
		Size       int64  `json:"size"`
	}
	if err := json.Unmarshal([]byte(content), &result); err != nil {
		t.Fatalf("tool result = %q, not JSON: %v", content, err)
	}
	if result.ArtifactID != artifactID || result.Name != artifact["name"] || result.Path != artifact["path"] || result.MediaType != artifact["media_type"] || result.Size != artifact["size"] {
		t.Errorf("tool result = %+v, want artifact payload %v", result, artifact)
	}
}

func assertRegisterArtifactErrorEvents(t *testing.T, events []Event, content string) {
	t.Helper()
	if len(events) != 2 || events[0].Type != EventAgentToolStart || events[1].Type != EventAgentToolComplete {
		t.Fatalf("error events = %+v, want start then complete", events)
	}
	if events[1].Payload["is_error"] != true || events[1].Payload["result"] != content {
		t.Errorf("error complete payload = %v, want result and is_error true", events[1].Payload)
	}
	if len(eventsOfType(events, EventAgentArtifact)) != 0 {
		t.Fatalf("error events contain an artifact: %+v", events)
	}
	assertImageToolUsage(t, events[1].Payload["usage"], 0)
}
