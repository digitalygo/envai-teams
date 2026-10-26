package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
)

func TestNewTurnProtocolRejectsLegacyBeforeProviderAndAdmission(t *testing.T) {
	provider := newFakeProvider([]providerHandler{respond("must not run")}, nil)
	rt := newTestRuntime(&fakeResolver{team: testTeam(nil), defaults: map[string]string{RoleOrchestrator: "model"}}, provider)
	for _, version := range []int{2, 4} {
		request := testRequest("chat", testUser("work"))
		request.ProtocolVersion = version
		buffer := &EventBuffer{}
		if _, err := rt.ExecuteTurn(context.Background(), request, buffer); !errors.Is(err, protocol.ErrUpgradeRequired) {
			t.Fatal(err)
		}
		if _, err := rt.AcceptTurn(context.Background(), request); !errors.Is(err, protocol.ErrUpgradeRequired) {
			t.Fatal(err)
		}
		if len(buffer.Events()) != 0 || provider.CallCount() != 0 {
			t.Fatal("legacy work began")
		}
	}
}

func TestAcceptedProtocolSurvivesSpoolTerminalAndRecovery(t *testing.T) {
	pool, rt, request := journalRuntimeFixture(t)
	request.ProtocolVersion = 3
	original := rt.provider
	rt.provider = managedProviderFunc(func(ctx context.Context, model string, messages []Message, tools []Tool) (ProviderResponse, error) {
		var raw []byte
		if err := pool.QueryRow(ctx, `SELECT completion_payload FROM execution_turn_journal WHERE turn_id=$1`, request.CompletionID).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var record completions.Record
		if err := json.Unmarshal(raw, &record); err != nil || record.ProtocolVersion != 3 {
			t.Fatal(string(raw), err)
		}
		entry, err := rt.journal.Spool.Entry(ctx, "turn_"+request.CompletionID)
		if err != nil {
			t.Fatal(err)
		}
		var reservation completions.Terminal
		if err = json.Unmarshal(entry, &reservation); err != nil || reservation.Record.ProtocolVersion != 3 || reservation.Claim.ProtocolVersion != 3 {
			t.Fatal(string(entry), err)
		}
		return original.Chat(ctx, model, messages, tools)
	})
	buffer := &EventBuffer{}
	result, err := rt.ExecuteTurn(context.Background(), request, buffer)
	if err != nil || result.ProtocolVersion != 3 {
		t.Fatal(result, err)
	}
	terminal, _ := lastEventOfType(buffer.Events(), EventTurnCompleted)
	var before []byte
	if err = pool.QueryRow(context.Background(), `SELECT terminal_payload FROM execution_turn_journal WHERE turn_id=$1`, request.CompletionID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	var snapshot map[string]any
	if err = json.Unmarshal(before, &snapshot); err != nil || snapshot["v"] != float64(3) || snapshot["accepted_protocol_version"] != float64(3) {
		t.Fatal(string(before), err)
	}
	recovered, err := rt.RecoverTerminal(context.Background(), request)
	if err != nil || recovered.V != 3 || recovered.ID != terminal.ID {
		t.Fatal(recovered, err)
	}
	after, err := rt.journal.TerminalSnapshot(context.Background(), request.CompletionID, request.ProjectID, request.APIKeyID, request.WorkspaceID, request.ChatID, request.TeamID)
	if err != nil || string(before) != string(after) || len(eventsOfType(buffer.Events(), EventTurnCompleted)) != 1 {
		t.Fatal("terminal rewritten or reemitted", err)
	}
}

func TestCommittedLegacyTerminalRemainsExactAndInvalidLegacyFailsClosed(t *testing.T) {
	pool, rt, request := journalRuntimeFixture(t)
	if _, err := rt.ExecuteTurn(context.Background(), request, &EventBuffer{}); err != nil {
		t.Fatal(err)
	}
	usage := UsageObject(Usage{}, 0, time.Millisecond.Milliseconds())
	snapshot := map[string]any{"event_id": NewEventID(), "event_type": EventTurnCompleted, "occurred_at": time.Now().UTC(), "data": map[string]any{"turn_id": request.CompletionID, "usage": usage, "chat_usage": usage, "cost": float64(0), "chat_cost": float64(0), "finish_reason": "stop"}}
	for _, version := range []int{0, 2, 3, 4} {
		if version == 0 {
			delete(snapshot, "v")
		} else {
			snapshot["v"] = version
		}
		encoded, _ := json.Marshal(snapshot)
		if _, err := pool.Exec(context.Background(), `UPDATE execution_turn_journal SET terminal_payload=$2 WHERE turn_id=$1`, request.CompletionID, encoded); err != nil {
			t.Fatal(err)
		}
		before, err := rt.journal.TerminalSnapshot(context.Background(), request.CompletionID, request.ProjectID, request.APIKeyID, request.WorkspaceID, request.ChatID, request.TeamID)
		if err != nil {
			t.Fatal(err)
		}
		event, err := rt.RecoverTerminal(context.Background(), request)
		want := version
		if want == 0 {
			want = 2
		}
		if version == 4 {
			if !errors.Is(err, protocol.ErrInvalidSnapshot) {
				t.Fatal(err)
			}
		} else if err != nil || event.V != want || event.ID != snapshot["event_id"] {
			t.Fatal(event, err)
		}
		after, err := rt.journal.TerminalSnapshot(context.Background(), request.CompletionID, request.ProjectID, request.APIKeyID, request.WorkspaceID, request.ChatID, request.TeamID)
		if err != nil || string(after) != string(before) {
			t.Fatal("committed history changed", err)
		}
	}
	snapshot["v"] = 2
	snapshot["data"].(map[string]any)["cost"] = nil
	encoded, _ := json.Marshal(snapshot)
	if _, err := pool.Exec(context.Background(), `UPDATE execution_turn_journal SET terminal_payload=$2 WHERE turn_id=$1`, request.CompletionID, encoded); err != nil {
		t.Fatal(err)
	}
	if _, err := rt.RecoverTerminal(context.Background(), request); !errors.Is(err, protocol.ErrInvalidSnapshot) {
		t.Fatal("invalid v2 cost accepted", err)
	}
}

func TestExpiredLegacyTurnProducesV3RecoveryWithAcceptedProvenance(t *testing.T) {
	for _, version := range []int{0, 2, 3} {
		t.Run(map[int]string{0: "unversioned", 2: "legacy", 3: "current"}[version], func(t *testing.T) {
			pool, rt, request := journalRuntimeFixture(t)
			t.Cleanup(func() {
				for _, query := range []string{
					`DELETE FROM execution_turn_journal WHERE project_id=$1`,
					`DELETE FROM ai_usage_scopes WHERE project_id=$1`,
					`DELETE FROM completions WHERE project_id=$1`,
					`DELETE FROM chats WHERE project_id=$1`,
				} {
					if _, cleanupErr := pool.Exec(context.Background(), query, request.ProjectID); cleanupErr != nil {
						t.Errorf("journal sweep: %v", cleanupErr)
					}
				}
			})
			claim, err := rt.AcceptTurn(context.Background(), request)
			if err != nil {
				t.Fatal(err)
			}
			entry, err := rt.journal.Spool.Entry(context.Background(), "turn_"+request.CompletionID)
			if err != nil {
				t.Fatal(err)
			}
			if err = rt.journal.Spool.DeleteIf(context.Background(), "turn_"+request.CompletionID, entry); err != nil {
				t.Fatal(err)
			}
			record := completions.Record{ProtocolVersion: version, ID: request.CompletionID, ProjectID: request.ProjectID, APIKeyID: request.APIKeyID, WorkspaceID: request.WorkspaceID, ChatID: request.ChatID, TeamID: request.TeamID, StartedAt: claim.StartedAt, CostUnknown: true}
			raw, _ := json.Marshal(record)
			if _, err = pool.Exec(context.Background(), `UPDATE execution_turn_journal SET completion_payload=$2,lease_expires_at=clock_timestamp()-interval '1 second' WHERE turn_id=$1`, request.CompletionID, raw); err != nil {
				t.Fatal(err)
			}
			event, err := rt.RecoverTerminal(context.Background(), request)
			if err != nil || event.V != 3 || event.Type != EventTurnFailed || event.Payload["cost"] != nil {
				t.Fatal(event, err)
			}
			before, err := rt.journal.TerminalSnapshot(context.Background(), request.CompletionID, request.ProjectID, request.APIKeyID, request.WorkspaceID, request.ChatID, request.TeamID)
			if err != nil {
				t.Fatal(err)
			}
			var snapshot map[string]any
			if err = json.Unmarshal(before, &snapshot); err != nil {
				t.Fatal(err)
			}
			accepted := version
			if accepted == 0 {
				accepted = 2
			}
			if snapshot["v"] != float64(3) || snapshot["accepted_protocol_version"] != float64(accepted) {
				t.Fatal(snapshot)
			}
			again, err := rt.RecoverTerminal(context.Background(), request)
			if err != nil || again.ID != event.ID {
				t.Fatal(again, err)
			}
			after, err := rt.journal.TerminalSnapshot(context.Background(), request.CompletionID, request.ProjectID, request.APIKeyID, request.WorkspaceID, request.ChatID, request.TeamID)
			if err != nil || string(after) != string(before) {
				t.Fatal("recovery rewrote terminal", err)
			}
		})
	}
}
