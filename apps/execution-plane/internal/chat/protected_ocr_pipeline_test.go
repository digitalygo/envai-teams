package chat

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

func TestProtectedOCRProviderPayload(t *testing.T) {
	for _, tc := range []struct {
		name      string
		status    attachments.OCRStatus
		analyzer  string
		preflight string
	}{
		{name: "all_ready", status: attachments.OCRStatusReady, preflight: "succeeded"},
		{name: "second_failed", status: attachments.OCRStatusFailed, preflight: "failed"},
		{name: "second_pending", status: attachments.OCRStatusPending, preflight: "failed"},
		{name: "ocr_pii_failed", status: attachments.OCRStatusReady, analyzer: "ocr_error", preflight: "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CHAT_PROTECTED_OCR_ATTACHMENTS_ENABLED", "true")
			t.Setenv("CHAT_PROTECTED_TEXT_ATTACHMENTS_ENABLED", "true")
			t.Setenv("CHAT_PROTECTED_OCR_POLL_INTERVAL", "1ms")
			t.Setenv("CHAT_PROTECTED_OCR_POLL_ATTEMPTS", "3")
			payloads := make(chan string, 8)
			var modelCalls atomic.Int64
			model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				modelCalls.Add(1)
				body, err := io.ReadAll(r.Body)
				var request struct {
					Stream bool `json:"stream"`
				}
				if err != nil || json.Unmarshal(body, &request) != nil || r.URL.Path != "/chat/completions" {
					t.Error("invalid model request")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				select {
				case payloads <- string(body):
				default:
					t.Error("unexpected excess model calls")
				}
				if request.Stream {
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = io.WriteString(w, "data: {\"model\":\"fixture\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"Reviewed\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"model":"fixture","choices":[{"message":{"role":"assistant","content":"Document review"},"finish_reason":"stop"}]}`)
			}))
			t.Cleanup(model.Close)
			setup := newOCRSetupWithProvider(t, tc.analyzer, orchestrator.NewOpenRouterClient("fixture-token", model.URL))
			setup.manager.rt.SetChatTitleStore(&historyTitleStore{})
			prepared := ocrPrepared("input_pipeline", "cmpl_ocr_pipeline")
			prepared.Input += " Embedded legacy projection"
			prepared.Manifest[0].Conversion["extracted_text"] = "Untrusted prepared metadata [EMAIL_99]"
			second := prepared.Manifest[0]
			second.ID = "file2"
			second.Revision = 3
			second.Bytes = 128
			second.SHA256 = strings.Repeat("b", 64)
			prepared.Manifest = append(prepared.Manifest, second)
			var firstPolls, secondPolls atomic.Int64
			resolver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var content map[string]any
				var envelope map[string]json.RawMessage
				if json.NewDecoder(r.Body).Decode(&envelope) != nil || json.Unmarshal(envelope["content"], &content) != nil {
					t.Error("invalid resolver request")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				for key, want := range map[string]string{"project_id": testProjectID, "api_key_id": testAPIKeyID, "workspace_id": testWSPID, "chat_id": testChatID} {
					var got string
					if json.Unmarshal(envelope[key], &got) != nil || got != want {
						t.Errorf("resolver %s = %q, want %q", key, got, want)
					}
				}
				if r.Method != http.MethodPost || r.URL.Path != "/api/v1/internal/chat-attachments/resolve" || r.Header.Get("Authorization") != "Bearer fixture-token" {
					t.Error("unexpected resolver endpoint or authorization")
				}
				if setup.analyzerCalls.Load() != 0 || modelCalls.Load() != 0 {
					t.Error("started PII analysis or inference before all OCR texts were ready")
				}
				entry := prepared.Manifest[0]
				status, text := attachments.OCRStatusReady, ocrFixtureText
				switch content["attachment_id"] {
				case "file1":
					firstPolls.Add(1)
				case "file2":
					entry = second
					status, text = tc.status, "Second invoice: Alice Smith"
					if secondPolls.Add(1) == 1 {
						status = attachments.OCRStatusPending
					}
				default:
					t.Error("unexpected attachment")
				}
				data := map[string]any{"input_id": prepared.InputID, "attachment_id": entry.ID, "revision": float64(entry.Revision), "sha256": entry.SHA256, "bytes": float64(entry.Bytes), "turn_id": prepared.TurnID}
				for key, want := range data {
					if content[key] != want {
						t.Errorf("resolver proof %s = %v, want %v", key, content[key], want)
					}
				}
				if content["purpose"] != "ocr_text" || content["claim_token"] != "claim_1" || content["fence"] != float64(1) || len(content) != 9 {
					t.Error("incorrect resolver purpose or accepted claim")
				}
				data["status"] = status
				if status == attachments.OCRStatusReady {
					data["text"] = text
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
			}))
			t.Cleanup(resolver.Close)
			client := attachments.NewClient(resolver.URL, "fixture-token")
			setup.manager.cfg.ProtectedOCR = client
			setup.manager.cfg.ProtectedText = client
			if err := setup.chat.StartAnonymizedTurn(testAuthContext(), prepared.Message, nil, &prepared); err != nil {
				t.Fatal(err)
			}
			store := setup.manager.cfg.ContextStore.(*fakeContextStore)
			if tc.preflight == "succeeded" {
				waitForEventType(t, setup.chat, orchestrator.EventTurnCompleted)
				if modelCalls.Load() != 2 || len(payloads) != 2 {
					t.Fatalf("model calls = %d, want title and chat", modelCalls.Load())
				}
				title, chatPayload := <-payloads, <-payloads
				if !strings.Contains(title, "Read doc about [EMAIL_1]") || strings.Contains(title, "Invoice") || strings.Contains(title, "[FULLNAME_1]") {
					t.Error("title request did not contain just the pseudonymized user input")
				}
				context, ok := store.upsertFor(testChatID)
				if !ok {
					t.Fatal("no context persisted")
				}
				for _, destination := range []string{chatPayload, string(context.context)} {
					for _, want := range []string{"Invoice of [FULLNAME_1], phone [TELEPHONENUM_1], mail [EMAIL_1]", "Second invoice: [FULLNAME_1]", "report alice@example.test.pdf"} {
						if !strings.Contains(destination, want) {
							t.Errorf("sanitized context missing %q", want)
						}
					}
				}
				for _, destination := range []string{title, chatPayload, string(context.context)} {
					for _, raw := range []string{"Alice Smith", "4155550123", "alice@example.test", "Untrusted prepared metadata", "Embedded legacy projection", "data:application/pdf", `"type":"file"`} {
						if strings.Contains(strings.ReplaceAll(destination, "report alice@example.test.pdf", ""), raw) {
							t.Errorf("unsanitized content reached a downstream surface: %q", raw)
						}
					}
				}
			} else {
				terminal := waitForEventType(t, setup.chat, orchestrator.EventTurnFailed)
				if terminal.Payload["code"] != "pii_preflight_failed" || modelCalls.Load() != 0 {
					t.Fatalf("terminal code = %v, model calls = %d, want pii_preflight_failed and no calls", terminal.Payload["code"], modelCalls.Load())
				}
				if _, ok := store.upsertFor(testChatID); ok {
					t.Error("failed preflight persisted history")
				}
			}
			outcome := waitForEventType(t, setup.chat, orchestrator.EventTurnAnonymizationFinished)
			if outcome.Payload["status"] != tc.preflight {
				t.Fatalf("preflight = %v, want %s", outcome.Payload["status"], tc.preflight)
			}
			wantPolls := int64(2)
			if tc.status == attachments.OCRStatusPending {
				wantPolls = 3
			}
			if firstPolls.Load() != 1 || secondPolls.Load() != wantPolls || setup.fileAnalyzer.callCount() != 0 {
				t.Fatalf("first OCR=%d second OCR=%d binary analyzer=%d", firstPolls.Load(), secondPolls.Load(), setup.fileAnalyzer.callCount())
			}
			if tc.status != attachments.OCRStatusReady && setup.analyzerCalls.Load() != 0 {
				t.Error("failed or exhausted OCR ran the PII analyzer")
			}
		})
	}
}
