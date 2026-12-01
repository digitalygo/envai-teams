package chat

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
)

type chatFakeProducer struct {
	mu      sync.Mutex
	files   map[string]string
	ids     map[string]string
	counter int
}

func newChatFakeProducer() *chatFakeProducer {
	return &chatFakeProducer{files: map[string]string{}, ids: map[string]string{}}
}

func (p *chatFakeProducer) handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		var body map[string]any
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		target, _ := body["path"].(string)
		w.Header().Set("Content-Type", "application/json")
		switch path.Base(r.URL.Path) {
		case "mkdir":
			_ = json.NewEncoder(w).Encode(map[string]any{"response": "", "truncated": false})
		case "write_file":
			_, exists := p.files[target]
			kind := "created"
			id, ok := p.ids[target]
			if exists && ok {
				kind = "updated"
			} else {
				p.counter++
				id = fmt.Sprintf("%064x", p.counter)
				p.ids[target] = id
			}
			content, _ := body["content_text"].(string)
			p.files[target] = content
			_ = json.NewEncoder(w).Encode(map[string]any{
				"response":  "",
				"truncated": false,
				"mutation":  map[string]any{"kind": kind, "path": target, "file_id": id},
			})
		case "rm_file":
			id, exists := p.ids[target]
			if !exists {
				_ = json.NewEncoder(w).Encode(map[string]any{"response": "rm_file: cannot remove '" + target + "': No such file or directory"})
				return
			}
			delete(p.files, target)
			delete(p.ids, target)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"response":  "",
				"truncated": false,
				"mutation":  map[string]any{"kind": "deleted", "path": target, "file_id": id},
			})
		case "get_file_metadata":
			content, exists := p.files[target]
			if !exists {
				_ = json.NewEncoder(w).Encode(map[string]any{"response": "get_file_metadata: " + target + ": No such file or directory"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"response": fmt.Sprintf("Size: %d\nType: file\nModified: 2026-01-02 15:04:05", len(content))})
		case "read_file":
			content, exists := p.files[target]
			if !exists {
				_ = json.NewEncoder(w).Encode(map[string]any{"response": "read_file: " + target + ": No such file or directory"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"response": content})
		default:
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"response": "unknown command"})
		}
	}
}

func artifactTeam() orchestrator.TeamDefinition {
	return orchestrator.TeamDefinition{
		ID:   testTeamID,
		Name: "artifact-team",
		Orchestrator: orchestrator.AgentDefinition{
			ID:           "agt_orch",
			Name:         "orch",
			Mode:         orchestrator.ModePrimary,
			ToolsEnabled: []orchestrator.ToolSpec{{Name: "register_artifact"}},
			Permissions:  orchestrator.PermissionSet{"read": true, "write": true, "register_artifact": true},
		},
		Members: []orchestrator.Member{{
			Role:     "leaf",
			Position: 1,
			Agent: orchestrator.AgentDefinition{
				ID:           "agt_writer",
				Name:         "writer",
				Mode:         orchestrator.ModeSubagent,
				ToolsEnabled: []orchestrator.ToolSpec{{Name: "register_artifact"}},
				Permissions:  orchestrator.PermissionSet{"read": true, "write": true, "register_artifact": true},
			},
		}},
	}
}

func TestChatArtifactMutationATPLiveReplayLegacyAndManualUnchanged(t *testing.T) {
	srv := httptest.NewServer(newChatFakeProducer().handler())
	defer srv.Close()

	provider := &scriptedProvider{
		parent: []orchestrator.ProviderResponse{
			toolCallResponse("del_1", "delegate_task", `{"description":"Manage","prompt":"Create update register delete","subagent_type":"writer"}`),
			textResponse("all done"),
		},
		child: []orchestrator.ProviderResponse{
			toolCallResponse("w1", "write", `{"path":"/artifact/live.md","content":"v1"}`),
			toolCallResponse("w2", "write", `{"path":"/artifact/live.md","content":"v2"}`),
			toolCallResponse("r1", "register_artifact", `{"path":"/artifact/live.md"}`),
			toolCallResponse("d1", "delete_artifact", `{"path":"/artifact/live.md"}`),
			textResponse("child done"),
		},
	}

	mgr, resolver := newTestManager(t, provider, Config{
		HeartbeatInterval: 5 * time.Millisecond,
		FSCfg:             fakesystem.Config{APIURL: srv.URL, HTTPTimeout: 5 * time.Second},
	})
	resolver.team = artifactTeam()

	c := getTestChat(t, mgr)
	rec := newStreamRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/atp/v3/chats/"+testChatID+"/events?after=0", nil).WithContext(rec.ctx)
	done := make(chan struct{})
	go func() {
		_ = c.StreamVersion(rec, req, 0, protocol.Current)
		close(done)
	}()
	waitNative(t, func() bool { c.mu.Lock(); defer c.mu.Unlock(); return len(c.subscribers) == 1 })

	if err := c.StartTurn(testAuthContext(), "Run artifact lifecycle"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}
	waitNative(t, func() bool {
		for _, ev := range nativeStreamEvents(rec) {
			if ev.Type == orchestrator.EventTurnCompleted {
				return true
			}
		}
		return false
	})
	rec.cancel()
	<-done

	liveEvents := nativeStreamEvents(rec)
	var mutations []orchestrator.Event
	var manuals []orchestrator.Event
	for _, ev := range liveEvents {
		switch ev.Type {
		case orchestrator.EventAgentArtifactMutation:
			mutations = append(mutations, ev)
		case orchestrator.EventAgentArtifact:
			manuals = append(manuals, ev)
		}
	}
	if len(mutations) != 3 {
		t.Fatalf("live v3 mutation events = %d, want 3: %+v", len(mutations), liveEvents)
	}
	if mutations[0].Payload["operation"] != "created" || mutations[1].Payload["operation"] != "updated" || mutations[2].Payload["operation"] != "deleted" {
		t.Fatalf("mutation operations = %+v", mutations)
	}
	if mutations[0].Payload["artifact_id"] != mutations[1].Payload["artifact_id"] || mutations[0].Payload["artifact_id"] != mutations[2].Payload["artifact_id"] {
		t.Fatalf("artifact_id changed across overwrite/delete: %+v", mutations)
	}
	if len(manuals) != 1 || manuals[0].Payload["path"] != "/artifact/live.md" {
		t.Fatalf("manual agent.artifact changed: %+v", manuals)
	}

	afterSeq := mutations[0].Seq
	replayed := c.Replay(afterSeq)
	var replayMuts []orchestrator.Event
	for _, ev := range replayed {
		if ev.Seq <= afterSeq {
			t.Fatalf("Replay(%d) included seq %d", afterSeq, ev.Seq)
		}
		if ev.Type == orchestrator.EventAgentArtifactMutation {
			replayMuts = append(replayMuts, ev)
		}
	}
	if len(replayMuts) != 2 || replayMuts[0].Payload["operation"] != "updated" || replayMuts[1].Payload["operation"] != "deleted" {
		t.Fatalf("after replay mutations = %+v", replayMuts)
	}

	legacyRec := newStreamRecorder()
	legacyReq := httptest.NewRequest(http.MethodGet, "/api/v1/chats/"+testChatID+"/events?after=0", nil).WithContext(legacyRec.ctx)
	if err := c.StreamVersion(legacyRec, legacyReq, 0, protocol.Legacy); !errors.Is(err, ErrIncompatibleReplay) {
		t.Fatalf("legacy v2 replay err = %v, want ErrIncompatibleReplay", err)
	}
}

func TestChatArtifactMutationDetachedNestedProjection(t *testing.T) {
	srv := httptest.NewServer(newChatFakeProducer().handler())
	defer srv.Close()

	provider := &scriptedProvider{
		parent: []orchestrator.ProviderResponse{
			toolCallResponse("del_bg", "delegate_task", `{"description":"Background","prompt":"Write and delete in bg","subagent_type":"writer","background":true}`),
			textResponse("started background"),
		},
		child: []orchestrator.ProviderResponse{
			toolCallResponse("w1", "write", `{"path":"/artifact/bg.md","content":"bg"}`),
			toolCallResponse("d1", "delete_artifact", `{"path":"/artifact/bg.md"}`),
			textResponse("bg done"),
		},
	}

	mgr, resolver := newTestManager(t, provider, Config{
		HeartbeatInterval: 5 * time.Millisecond,
		FSCfg:             fakesystem.Config{APIURL: srv.URL, HTTPTimeout: 5 * time.Second},
	})
	resolver.team = artifactTeam()

	c := getTestChat(t, mgr)
	extRec := newStreamRecorder()
	extReq := httptest.NewRequest(http.MethodGet, "/api/v1/atp/v3/chats/"+testChatID+"/events?after=0", nil).WithContext(extRec.ctx)
	extReq.Header.Set("X-Envai-Extensions", "native-tasks-v1")
	extDone := make(chan struct{})
	go func() {
		_ = c.StreamVersion(extRec, extReq, 0, protocol.Current)
		close(extDone)
	}()

	plainRec := newStreamRecorder()
	plainReq := httptest.NewRequest(http.MethodGet, "/api/v1/atp/v3/chats/"+testChatID+"/events?after=0", nil).WithContext(plainRec.ctx)
	plainDone := make(chan struct{})
	go func() {
		_ = c.StreamVersion(plainRec, plainReq, 0, protocol.Current)
		close(plainDone)
	}()

	waitNative(t, func() bool { c.mu.Lock(); defer c.mu.Unlock(); return len(c.subscribers) == 2 })

	if err := c.StartTurn(testAuthContext(), "Run detached artifact lifecycle"); err != nil {
		t.Fatalf("StartTurn() error = %v", err)
	}

	var ops []string
	waitNative(t, func() bool {
		ops = nil
		var completed bool
		for _, ev := range nativeStreamEvents(extRec) {
			if ev.Type == "task.event" && ev.Payload["event_type"] == orchestrator.EventAgentArtifactMutation {
				payload, _ := ev.Payload["event_payload"].(map[string]any)
				op, _ := payload["operation"].(string)
				ops = append(ops, op)
			}
			if ev.Type == "task.completed" {
				completed = true
			}
		}
		return completed && len(ops) == 2
	})
	extRec.cancel()
	plainRec.cancel()
	<-extDone
	<-plainDone

	if len(ops) != 2 || ops[0] != "created" || ops[1] != "deleted" {
		t.Fatalf("detached nested task.event ops = %v, want [created deleted]", ops)
	}
	for _, ev := range nativeStreamEvents(plainRec) {
		if ev.Type == "task.event" {
			t.Fatalf("plain v3 stream without extension received task.event: %+v", ev)
		}
	}
}
