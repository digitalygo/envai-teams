package chat

import (
	"encoding/json"
	"errors"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"strings"
	"testing"
)

func TestPreparedAttachmentTurnPersistsCompleteContextBeforeProviderAndNeverRepeats(t *testing.T) {
	pool, _, manager, provider, chat := reviewChatJournal(t)
	manager.rt.SetCompaction(orchestrator.CompactionConfig{ContextWindowTokens: 128000, Threshold: .8})
	ctx := testAuthContext()
	file, input, turn := usage.ID("catt_"), usage.ID("cmi_"), usage.ID("cmpl_")
	_, err := pool.Exec(ctx, `INSERT INTO chat_attachments(id,project_id,api_key_id,workspace_id,chat_id,idempotency_key,payload_hash,original_name,mime_type,byte_size,original_sha256,storage_disk,storage_key,lifecycle,conversion_status,expires_at) VALUES($1::text,$2,$3,'wsp_1','cht_1',$1::text,repeat('a',64),'synthetic.txt','text/plain',1,repeat('a',64),'fixture',$1::text,'ready','completed',clock_timestamp()+interval '1 day')`, file, testProjectID, testAPIKeyID)
	if err != nil {
		t.Fatal(err)
	}
	manifest := []attachments.Manifest{{ID: file, Name: "synthetic.txt", Revision: 1, SHA256: strings.Repeat("a", 64), Bytes: 22, Conversion: map[string]any{"converter": "native_text"}}}
	raw, _ := json.Marshal(manifest)
	text := "Read the file.\n\nComplete synthetic source context"
	_, err = pool.Exec(ctx, `INSERT INTO chat_message_inputs(id,project_id,api_key_id,workspace_id,chat_id,idempotency_key,payload_hash,turn_id,message,prepared_input,manifest,retention_days,created_at,updated_at) VALUES($1::text,$2,$3,'wsp_1','cht_1',$1::text,repeat('b',64),$4,'Read the file.',$5,$6,14,clock_timestamp(),clock_timestamp())`, input, testProjectID, testAPIKeyID, turn, text, raw)
	if err != nil {
		t.Fatal(err)
	}
	prepared := attachments.Prepared{ProjectID: testProjectID, APIKeyID: testAPIKeyID, InputID: input, TurnID: turn, Message: "Read the file.", Input: text, Manifest: manifest}
	if err = chat.StartPreparedTurn(ctx, prepared); err != nil {
		t.Fatal(err)
	}
	waitForCall(t, provider, 1)
	var persisted []byte
	if err = pool.QueryRow(ctx, `SELECT context FROM chat_contexts WHERE project_id=$1 AND workspace_id='wsp_1' AND chat_id='cht_1'`, testProjectID).Scan(&persisted); err != nil || !strings.Contains(string(persisted), "Complete synthetic source context") {
		t.Fatal(string(persisted), err)
	}
	if err = chat.StartPreparedTurn(ctx, prepared); err != nil {
		t.Fatal(err)
	}
	different := prepared
	different.TurnID = usage.ID("cmpl_")
	if err = chat.StartPreparedTurn(ctx, different); !errors.Is(err, ErrTurnInProgress) {
		t.Fatal(err)
	}
	started := waitForEventType(t, chat, orchestrator.EventTurnStarted)
	if started.Payload["input"] != "Read the file." || started.Payload["attachments"] == nil {
		t.Fatal(started.Payload)
	}
	close(provider.release)
	waitForNthTerminal(t, chat, 1)
	waitState(t, chat, false)
	if err = chat.StartPreparedTurn(ctx, prepared); err != nil {
		t.Fatal(err)
	}
	if provider.CallCount() != 1 {
		t.Fatal("duplicate provider invocation", provider.CallCount())
	}
	chat.mu.Lock()
	history := append([]orchestrator.Message(nil), chat.history...)
	chat.mu.Unlock()
	if len(history) == 0 || !history[0].Attachment || history[0].Content != text {
		t.Fatal("attachment context lost", history)
	}
}
