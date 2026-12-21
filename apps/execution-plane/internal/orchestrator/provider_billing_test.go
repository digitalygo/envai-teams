package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

type fakeClientLedger struct {
	mu             sync.Mutex
	reserved       []string
	reservedScopes []usage.Scope
	settled        []string
	released       []string
	reservation    billing.Reservation
	reserveErr     error
	settleErr      error
}

func (l *fakeClientLedger) Enabled() bool { return true }

func (l *fakeClientLedger) Reserve(_ context.Context, intent usage.Intent, operation string) (billing.Reservation, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reserved = append(l.reserved, operation)
	l.reservedScopes = append(l.reservedScopes, intent.Scope)
	return l.reservation, l.reserveErr
}

func (l *fakeClientLedger) Settle(_ context.Context, intent usage.Intent, reservationID string) (billing.Settlement, []billing.Notice, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.settled = append(l.settled, reservationID)
	if l.settleErr != nil {
		return billing.Settlement{}, nil, l.settleErr
	}
	return billing.Settlement{ReservationID: reservationID, Status: "settled"}, []billing.Notice{{ID: "evt_01ARZ3NDEKTSV4RRFFQ69G5FAV", Type: "billing.limit_reached", Reason: "limit_reached", Scope: "project", Currency: "EUR"}}, nil
}

func (l *fakeClientLedger) Release(_ context.Context, _ usage.Intent, reservationID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.released = append(l.released, reservationID)
	return nil
}

func TestOpenRouterReservationsUseInvocationPurposeOrPhase(t *testing.T) {
	for _, streaming := range []bool{false, true} {
		transport := "Chat"
		if streaming {
			transport = "ChatStream"
		}

		for _, purpose := range []string{"title", "orchestrator", "compaction", "subagent"} {
			purpose := purpose
			t.Run(transport+"/"+purpose, func(t *testing.T) {
				assertOpenRouterReservationOperation(t, streaming, usage.Scope{Purpose: purpose}, purpose)
			})
		}

		t.Run(transport+"/phase takes precedence", func(t *testing.T) {
			assertOpenRouterReservationOperation(t, streaming, usage.Scope{Purpose: "wiki_classify", Phase: "inbox"}, "inbox")
		})
	}
}

func assertOpenRouterReservationOperation(t *testing.T, streaming bool, scope usage.Scope, expected string) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if streaming {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {\"id\":\"stream-request\",\"model\":\"resolved\",\"choices\":[],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":1,\"cost\":0}}\n\ndata: [DONE]\n\n"))
			return
		}
		_, _ = w.Write([]byte(`{"id":"chat-request","model":"resolved","choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1,"cost":0}}`))
	}))
	defer server.Close()

	ledger := &fakeClientLedger{}
	client := NewOpenRouterClient("fixture", server.URL)
	client.SetUsageRecorder(&fakeMeterRecorder{}, "account")
	client.SetBillingLedger(ledger)
	ctx := usage.WithScope(context.Background(), usage.Scope{
		ProjectID:   "prj_test",
		APIKeyID:    "key_test",
		WorkspaceID: "wsp_test",
		ChatID:      "chat_test",
		OriginType:  "turn",
		OriginID:    "turn_test",
		Phase:       scope.Phase,
		Purpose:     scope.Purpose,
	})

	if streaming {
		if _, err := client.ChatStream(ctx, "model", []Message{{Role: "user", Content: "hi"}}, nil, nil); err != nil {
			t.Fatalf("chat stream: %v", err)
		}
	} else if _, err := client.Chat(ctx, "model", []Message{{Role: "user", Content: "hi"}}, nil); err != nil {
		t.Fatalf("chat: %v", err)
	}

	if len(ledger.reserved) != 1 || ledger.reserved[0] != expected {
		t.Fatalf("reserved operations = %v, want [%s]", ledger.reserved, expected)
	}
	if len(ledger.reservedScopes) != 1 || ledger.reservedScopes[0].Purpose != scope.Purpose || ledger.reservedScopes[0].Phase != scope.Phase {
		t.Fatalf("reserved invocation scope = %v, want purpose=%q phase=%q", ledger.reservedScopes, scope.Purpose, scope.Phase)
	}
}

type billingOperationCase struct {
	Name       string  `json:"name"`
	Purpose    string  `json:"purpose"`
	Phase      *string `json:"phase"`
	Operation  string  `json:"operation"`
	OriginType string  `json:"origin_type"`
}

type billingOperationCases struct {
	Cases []billingOperationCase `json:"cases"`
}

type capturedBillingRequest struct {
	method      string
	path        string
	reservation *billing.ReservationRequest
	settlement  *billing.SettlementRequest
	verifyErr   error
	decodeErr   error
}

func TestOpenRouterRealLedgerUsesBoundOperationAndSettlesHeldReservation(t *testing.T) {
	fixturePath := filepath.Join("..", "..", "..", "..", "packages", "contracts", "fixtures", "billing-operation-cases.json")
	fixtureData, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatalf("read shared billing operation cases: %v", err)
	}
	var operationFixtures billingOperationCases
	if err := json.Unmarshal(fixtureData, &operationFixtures); err != nil {
		t.Fatalf("decode shared billing operation cases: %v", err)
	}
	if len(operationFixtures.Cases) == 0 {
		t.Fatal("shared billing operation cases are empty")
	}

	for _, streaming := range []bool{false, true} {
		transport := "Chat"
		if streaming {
			transport = "ChatStream"
		}
		for _, operationCase := range operationFixtures.Cases {
			operationCase := operationCase
			t.Run(transport+"/"+operationCase.Name, func(t *testing.T) {
				const secret = "billing-operation-fixture-secret-0123456789"
				verifier := billing.NewAuthenticator(secret)
				var billingMu sync.Mutex
				var billingRequests []capturedBillingRequest
				billingServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					call := capturedBillingRequest{method: r.Method, path: r.URL.EscapedPath()}
					body, verifyErr := verifier.VerifyRequest(r, r.Body)
					call.verifyErr = verifyErr
					if verifyErr == nil {
						switch {
						case call.path == "/internal/v1/billing/reservations":
							var request billing.ReservationRequest
							call.decodeErr = json.Unmarshal(body, &request)
							call.reservation = &request
						case strings.HasSuffix(call.path, "/settle"):
							var request billing.SettlementRequest
							call.decodeErr = json.Unmarshal(body, &request)
							call.settlement = &request
						default:
							call.decodeErr = errors.New("unexpected billing path")
						}
					}
					billingMu.Lock()
					billingRequests = append(billingRequests, call)
					billingMu.Unlock()
					if call.verifyErr != nil || call.decodeErr != nil {
						http.Error(w, "invalid signed request", http.StatusBadRequest)
						return
					}
					w.Header().Set("Content-Type", "application/json")
					if call.path == "/internal/v1/billing/reservations" {
						_, _ = w.Write([]byte(`{"data":{"reservation_id":"bres_01ARZ3NDEKTSV4RRFFQ69G5FAV","max_amount":"0.003000000000","currency":"EUR","max_tokens":235929,"max_price":{"prompt":1,"completion":4,"request":0},"status":"held"}}`))
						return
					}
					_, _ = w.Write([]byte(`{"data":{"reservation_id":"bres_01ARZ3NDEKTSV4RRFFQ69G5FAV","status":"settled","notices":[]}}`))
				}))
				defer billingServer.Close()

				var providerMu sync.Mutex
				var providerRequest map[string]any
				providerCalls := 0
				providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					var request map[string]any
					decodeErr := json.NewDecoder(r.Body).Decode(&request)
					providerMu.Lock()
					providerCalls++
					providerRequest = request
					providerMu.Unlock()
					if decodeErr != nil {
						http.Error(w, "invalid provider request", http.StatusBadRequest)
						return
					}
					if streaming {
						w.Header().Set("Content-Type", "text/event-stream")
						_, _ = w.Write([]byte("data: {\"id\":\"provider-stream\",\"model\":\"resolved\",\"choices\":[],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":1,\"cost\":0.003}}\n\ndata: [DONE]\n\n"))
						return
					}
					_, _ = w.Write([]byte(`{"id":"provider-chat","model":"resolved","choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1,"cost":0.003}}`))
				}))
				defer providerServer.Close()

				ledger, err := billing.NewLedger(billing.Config{ControlPlaneURL: billingServer.URL, ServiceSecret: secret}, true)
				if err != nil {
					t.Fatalf("create real billing ledger: %v", err)
				}
				recorder := &fakeMeterRecorder{}
				client := NewOpenRouterClient("provider-fixture", providerServer.URL)
				client.SetUsageRecorder(recorder, "billing-operation-fixture")
				client.SetBillingLedger(ledger)

				originID := "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV"
				if operationCase.OriginType == "wiki_operation" {
					originID = "wop_01ARZ3NDEKTSV4RRFFQ69G5FAV"
				}
				scope := usage.Scope{
					ProjectID:   "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV",
					APIKeyID:    "key_01ARZ3NDEKTSV4RRFFQ69G5FAV",
					WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV",
					ChatID:      "cht_01ARZ3NDEKTSV4RRFFQ69G5FAV",
					OriginType:  operationCase.OriginType,
					OriginID:    originID,
					ClaimToken:  "claim_billing_operation_fixture",
					ClaimFence:  4,
					Purpose:     operationCase.Purpose,
				}
				if operationCase.Phase != nil {
					scope.Phase = *operationCase.Phase
				}
				ctx := usage.WithScope(context.Background(), scope)
				var response ProviderResponse
				if streaming {
					response, err = client.ChatStream(ctx, "model-fixture", []Message{{Role: "user", Content: "hi"}}, nil, nil)
				} else {
					response, err = client.Chat(ctx, "model-fixture", []Message{{Role: "user", Content: "hi"}}, nil)
				}
				if err != nil {
					t.Fatalf("%s with real ledger: %v", transport, err)
				}
				if response.InvocationID == "" {
					t.Fatal("provider response has no invocation identity")
				}
				if observed := recorder.lastObservation(); observed.Status != "completed" || observed.Cost == nil || *observed.Cost != "0.003000000000" {
					t.Fatalf("provider observation = %+v, want completed cost 0.003000000000", observed)
				}

				recorder.mu.Lock()
				if len(recorder.begin) == 0 {
					recorder.mu.Unlock()
					t.Fatal("usage recorder captured no invocation")
				}
				intent := recorder.begin[0]
				recorder.mu.Unlock()

				billingMu.Lock()
				calls := append([]capturedBillingRequest(nil), billingRequests...)
				billingMu.Unlock()
				if len(calls) != 2 {
					t.Fatalf("billing requests = %d, want reservation and settlement", len(calls))
				}
				for _, call := range calls {
					if call.method != http.MethodPost || call.verifyErr != nil || call.decodeErr != nil {
						t.Fatalf("captured billing request = %+v, want valid HMAC-authenticated POST", call)
					}
				}
				reserve := calls[0]
				if reserve.path != "/internal/v1/billing/reservations" || reserve.reservation == nil {
					t.Fatalf("reservation request = %+v", reserve)
				}
				if reserve.reservation.Operation != operationCase.Operation {
					t.Fatalf("outgoing operation = %q, want persisted operation %q", reserve.reservation.Operation, operationCase.Operation)
				}
				if reserve.reservation.Operation == "chat" || reserve.reservation.Operation == "chat_stream" {
					t.Fatalf("outgoing operation used transport label %q", reserve.reservation.Operation)
				}
				if reserve.reservation.Purpose != operationCase.Purpose || reserve.reservation.InvocationID != intent.ID || reserve.reservation.OwnerToken != intent.OwnerToken || reserve.reservation.ProjectID != scope.ProjectID || reserve.reservation.APIKeyID != scope.APIKeyID || reserve.reservation.WorkspaceID != scope.WorkspaceID || reserve.reservation.ChatID != scope.ChatID || reserve.reservation.OriginType != scope.OriginType || reserve.reservation.OriginID != scope.OriginID || reserve.reservation.ClaimToken != scope.ClaimToken || reserve.reservation.ClaimFence != scope.ClaimFence {
					t.Fatalf("reservation source binding = %+v, want scope and invocation %+v", reserve.reservation, intent)
				}

				settlement := calls[1]
				if settlement.path != "/internal/v1/billing/reservations/bres_01ARZ3NDEKTSV4RRFFQ69G5FAV/settle" || settlement.settlement == nil {
					t.Fatalf("settlement request = %+v", settlement)
				}
				if settlement.settlement.InvocationID != intent.ID || settlement.settlement.OwnerToken != intent.OwnerToken || settlement.settlement.ProjectID != scope.ProjectID || settlement.settlement.APIKeyID != scope.APIKeyID || settlement.settlement.WorkspaceID != scope.WorkspaceID || settlement.settlement.ChatID != scope.ChatID || settlement.settlement.OriginType != scope.OriginType || settlement.settlement.OriginID != scope.OriginID || settlement.settlement.ClaimToken != scope.ClaimToken || settlement.settlement.ClaimFence != scope.ClaimFence {
					t.Fatalf("settlement source binding = %+v, want scope and invocation %+v", settlement.settlement, intent)
				}

				providerMu.Lock()
				capturedProviderCalls := providerCalls
				outbound := providerRequest
				providerMu.Unlock()
				if capturedProviderCalls != 1 {
					t.Fatalf("provider calls = %d, want exactly one", capturedProviderCalls)
				}
				assertNoAutomaticTokenBounds(t, outbound)
				providerRouting, ok := outbound["provider"].(map[string]any)
				if !ok {
					t.Fatalf("provider routing = %v, want billing spend bounds", outbound["provider"])
				}
				maxPrice, ok := providerRouting["max_price"].(map[string]any)
				if !ok || maxPrice["prompt"] != float64(1) || maxPrice["completion"] != float64(4) || maxPrice["request"] != float64(0) {
					t.Fatalf("provider max_price = %v, want held quote rates 1/4/0", providerRouting["max_price"])
				}
			})
		}
	}
}

func TestOpenRouterRealLedgerOmitsAbsentPriceBoundsForChatAndStream(t *testing.T) {
	for _, streaming := range []bool{false, true} {
		transport := "Chat"
		if streaming {
			transport = "ChatStream"
		}
		t.Run(transport, func(t *testing.T) {
			const secret = "billing-empty-rates-fixture-secret-012345"
			verifier := billing.NewAuthenticator(secret)
			var billingMu sync.Mutex
			var billingRequests []capturedBillingRequest
			billingServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				call := capturedBillingRequest{method: r.Method, path: r.URL.EscapedPath()}
				body, verifyErr := verifier.VerifyRequest(r, r.Body)
				call.verifyErr = verifyErr
				if verifyErr == nil {
					switch {
					case call.path == "/internal/v1/billing/reservations":
						var request billing.ReservationRequest
						call.decodeErr = json.Unmarshal(body, &request)
						call.reservation = &request
					case strings.HasSuffix(call.path, "/settle"):
						var request billing.SettlementRequest
						call.decodeErr = json.Unmarshal(body, &request)
						call.settlement = &request
					default:
						call.decodeErr = errors.New("unexpected billing path")
					}
				}
				billingMu.Lock()
				billingRequests = append(billingRequests, call)
				billingMu.Unlock()
				if call.verifyErr != nil || call.decodeErr != nil {
					http.Error(w, "invalid signed request", http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				if call.path == "/internal/v1/billing/reservations" {
					_, _ = w.Write([]byte(`{"data":{"reservation_id":"bres_01ARZ3NDEKTSV4RRFFQ69G5FAV","max_amount":"0.003000000000","currency":"EUR","max_tokens":0,"max_price":{},"status":"held"}}`))
					return
				}
				_, _ = w.Write([]byte(`{"data":{"reservation_id":"bres_01ARZ3NDEKTSV4RRFFQ69G5FAV","status":"settled","notices":[]}}`))
			}))
			defer billingServer.Close()

			var providerMu sync.Mutex
			var providerRequest map[string]any
			providerCalls := 0
			providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request map[string]any
				decodeErr := json.NewDecoder(r.Body).Decode(&request)
				providerMu.Lock()
				providerCalls++
				providerRequest = request
				providerMu.Unlock()
				if decodeErr != nil {
					http.Error(w, "invalid provider request", http.StatusBadRequest)
					return
				}
				if streaming {
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = w.Write([]byte("data: {\"id\":\"provider-stream\",\"model\":\"resolved\",\"choices\":[],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":1,\"cost\":0.003}}\n\ndata: [DONE]\n\n"))
					return
				}
				_, _ = w.Write([]byte(`{"id":"provider-chat","model":"resolved","choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1,"cost":0.003}}`))
			}))
			defer providerServer.Close()

			ledger, err := billing.NewLedger(billing.Config{ControlPlaneURL: billingServer.URL, ServiceSecret: secret}, true)
			if err != nil {
				t.Fatalf("create real billing ledger: %v", err)
			}
			recorder := &fakeMeterRecorder{}
			client := NewOpenRouterClient("provider-fixture", providerServer.URL)
			client.SetUsageRecorder(recorder, "billing-empty-rates-fixture")
			client.SetBillingLedger(ledger)
			ctx := usage.WithScope(context.Background(), usage.Scope{
				ProjectID:   "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV",
				APIKeyID:    "key_01ARZ3NDEKTSV4RRFFQ69G5FAV",
				WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV",
				ChatID:      "cht_01ARZ3NDEKTSV4RRFFQ69G5FAV",
				OriginType:  "turn",
				OriginID:    "turn_01ARZ3NDEKTSV4RRFFQ69G5FAV",
				ClaimToken:  "claim_empty_rates_fixture",
				ClaimFence:  4,
				Purpose:     "orchestrator",
			})
			var response ProviderResponse
			if streaming {
				response, err = client.ChatStream(ctx, "model-fixture", []Message{{Role: "user", Content: "hi"}}, nil, nil)
			} else {
				response, err = client.Chat(ctx, "model-fixture", []Message{{Role: "user", Content: "hi"}}, nil)
			}
			if err != nil {
				t.Fatalf("%s with empty catalog rates: %v", transport, err)
			}
			if response.InvocationID == "" {
				t.Fatal("provider response has no invocation identity")
			}

			providerMu.Lock()
			capturedProviderCalls := providerCalls
			outbound := providerRequest
			providerMu.Unlock()
			if capturedProviderCalls != 1 {
				t.Fatalf("provider calls = %d, want exactly one", capturedProviderCalls)
			}
			assertNoAutomaticTokenBounds(t, outbound)
			providerRouting, ok := outbound["provider"].(map[string]any)
			if !ok {
				t.Fatalf("provider routing = %v", outbound["provider"])
			}
			if _, ok := providerRouting["max_price"]; ok {
				t.Fatalf("provider max_price = %v, want omitted", providerRouting["max_price"])
			}
			if providerRouting["require_parameters"] != true {
				t.Fatalf("require_parameters = %v, want true", providerRouting["require_parameters"])
			}

			billingMu.Lock()
			calls := append([]capturedBillingRequest(nil), billingRequests...)
			billingMu.Unlock()
			if len(calls) != 2 {
				t.Fatalf("billing requests = %d, want reservation and settlement", len(calls))
			}
			for _, call := range calls {
				if call.method != http.MethodPost || call.verifyErr != nil || call.decodeErr != nil {
					t.Fatalf("captured billing request = %+v, want valid HMAC-authenticated POST", call)
				}
			}
			if calls[0].path != "/internal/v1/billing/reservations" || calls[0].reservation == nil {
				t.Fatalf("reservation request = %+v", calls[0])
			}
			if calls[1].settlement == nil || calls[1].path != "/internal/v1/billing/reservations/bres_01ARZ3NDEKTSV4RRFFQ69G5FAV/settle" {
				t.Fatalf("settlement request = %+v", calls[1])
			}
		})
	}
}

func TestOpenRouterRealLedgerReleasesIncompletePriceBoundsForChatAndStream(t *testing.T) {
	for _, streaming := range []bool{false, true} {
		transport := "Chat"
		if streaming {
			transport = "ChatStream"
		}
		t.Run(transport, func(t *testing.T) {
			const secret = "billing-incomplete-rates-fixture-secret-0123"
			verifier := billing.NewAuthenticator(secret)
			var billingMu sync.Mutex
			var billingRequests []capturedBillingRequest
			billingServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				call := capturedBillingRequest{method: r.Method, path: r.URL.EscapedPath()}
				body, verifyErr := verifier.VerifyRequest(r, r.Body)
				call.verifyErr = verifyErr
				if verifyErr == nil {
					switch call.path {
					case "/internal/v1/billing/reservations":
						var request billing.ReservationRequest
						call.decodeErr = json.Unmarshal(body, &request)
						call.reservation = &request
					default:
						var request billing.SettlementRequest
						call.decodeErr = json.Unmarshal(body, &request)
						call.settlement = &request
					}
				}
				billingMu.Lock()
				billingRequests = append(billingRequests, call)
				billingMu.Unlock()
				if call.verifyErr != nil || call.decodeErr != nil {
					http.Error(w, "invalid signed request", http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				if call.path == "/internal/v1/billing/reservations" {
					_, _ = w.Write([]byte(`{"data":{"reservation_id":"bres_01ARZ3NDEKTSV4RRFFQ69G5FAV","max_amount":"0.003000000000","currency":"EUR","max_tokens":0,"max_price":{"prompt":1},"status":"held"}}`))
					return
				}
				_, _ = w.Write([]byte(`{"data":{"reservation_id":"bres_01ARZ3NDEKTSV4RRFFQ69G5FAV","status":"released","notices":[]}}`))
			}))
			defer billingServer.Close()

			providerCalls := 0
			providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				providerCalls++
				_, _ = w.Write([]byte(`{}`))
			}))
			defer providerServer.Close()

			ledger, err := billing.NewLedger(billing.Config{ControlPlaneURL: billingServer.URL, ServiceSecret: secret}, true)
			if err != nil {
				t.Fatalf("create real billing ledger: %v", err)
			}
			recorder := &fakeMeterRecorder{}
			client := NewOpenRouterClient("provider-fixture", providerServer.URL)
			client.SetUsageRecorder(recorder, "billing-incomplete-rates-fixture")
			client.SetBillingLedger(ledger)
			ctx := usage.WithScope(context.Background(), usage.Scope{
				ProjectID:   "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV",
				APIKeyID:    "key_01ARZ3NDEKTSV4RRFFQ69G5FAV",
				WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV",
				ChatID:      "cht_01ARZ3NDEKTSV4RRFFQ69G5FAV",
				OriginType:  "turn",
				OriginID:    "turn_01ARZ3NDEKTSV4RRFFQ69G5FAV",
				ClaimToken:  "claim_incomplete_rates_fixture",
				ClaimFence:  4,
				Purpose:     "orchestrator",
			})
			if streaming {
				_, err = client.ChatStream(ctx, "model-fixture", []Message{{Role: "user", Content: "hi"}}, nil, nil)
			} else {
				_, err = client.Chat(ctx, "model-fixture", []Message{{Role: "user", Content: "hi"}}, nil)
			}
			if !errors.Is(err, errBillingBound) {
				t.Fatalf("%s error = %v, want errBillingBound", transport, err)
			}
			if providerCalls != 0 {
				t.Fatalf("provider calls = %d, want none", providerCalls)
			}
			if observed := recorder.lastObservation(); observed.Status != "cancelled" || observed.ErrorCode != "provider_not_submitted" {
				t.Fatalf("no-call observation = %+v", observed)
			}

			billingMu.Lock()
			calls := append([]capturedBillingRequest(nil), billingRequests...)
			billingMu.Unlock()
			if len(calls) != 2 {
				t.Fatalf("billing requests = %d, want reserve and release", len(calls))
			}
			for _, call := range calls {
				if call.method != http.MethodPost || call.verifyErr != nil || call.decodeErr != nil {
					t.Fatalf("captured billing request = %+v, want valid HMAC-authenticated POST", call)
				}
			}
			if calls[0].path != "/internal/v1/billing/reservations" || calls[0].reservation == nil {
				t.Fatalf("reservation request = %+v", calls[0])
			}
			if !strings.HasSuffix(calls[1].path, "/release") || calls[1].settlement == nil {
				t.Fatalf("release request = %+v", calls[1])
			}
			if calls[1].settlement.InvocationID == "" || calls[1].settlement.ClaimToken != "claim_incomplete_rates_fixture" || calls[1].settlement.ClaimFence != 4 {
				t.Fatalf("release source proof = %+v", calls[1].settlement)
			}
		})
	}
}

func TestOpenRouterChatOmitsLegacyOutputCapAndSettles(t *testing.T) {
	var outbound map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&outbound)
		_, _ = w.Write([]byte(`{"id":"req_1","model":"openai/gpt-6-luna","choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":5,"completion_tokens":3,"cost":0.003}}`))
	}))
	defer server.Close()

	messages := []Message{
		{Role: "system", Content: "previous summary", Compact: true},
		{Role: "user", Content: "hi"},
		{Role: "assistant", Content: "", ToolCalls: []ToolCall{{ID: "call_1", Name: "read", Arguments: `{"path":"/a"}`}}},
		{Role: "tool", Content: "result", ToolCallID: "call_1"},
	}
	tools := []Tool{{Name: "delegate_task", Description: "delegate", Parameters: map[string]any{"type": "object"}}}
	recorder := &fakeMeterRecorder{}
	ledger := &fakeClientLedger{reservation: billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.003000000000", Currency: "EUR", MaxTokens: 235929, Status: "held", MaxPrice: billing.MaxPrice{Prompt: "1", Completion: "4", Request: "0"}}}
	client := NewOpenRouterClient("sk-test", server.URL)
	client.SetUsageRecorder(recorder, "acc")
	client.SetBillingLedger(ledger)
	ctx := meterScopeContext()

	response, err := client.Chat(ctx, "openai/gpt-6-luna", messages, tools)
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	if len(ledger.reserved) != 1 || ledger.reserved[0] != "orchestrator" {
		t.Fatalf("reserved = %v", ledger.reserved)
	}
	assertNoAutomaticTokenBounds(t, outbound)
	assertWirePreservesExactMessagesAndTools(t, outbound, messages, tools)
	provider, _ := outbound["provider"].(map[string]any)
	if provider == nil || provider["max_price"] == nil {
		t.Fatalf("provider routing = %v", outbound["provider"])
	}
	rates, _ := provider["max_price"].(map[string]any)
	if rates["prompt"] != float64(1) || rates["completion"] != float64(4) || rates["request"] != float64(0) {
		t.Fatalf("max_price = %v, want exact per-million passthrough 1/4/0", rates)
	}
	if _, ok := rates["total"]; ok {
		t.Fatal("total budget key on the provider wire")
	}
	if len(ledger.settled) != 1 || ledger.settled[0] == "" {
		t.Fatalf("settled = %v", ledger.settled)
	}
	if len(response.SettlementNotices) != 1 || response.SettlementNotices[0].Type != "billing.limit_reached" {
		t.Fatalf("settlement notices = %v", response.SettlementNotices)
	}
	observed := recorder.lastObservation()
	if observed.Status != "completed" || observed.Cost == nil || *observed.Cost != "0.003000000000" || observed.Currency != "USD" {
		t.Fatalf("observation = %+v", observed)
	}
}

func TestOpenRouterChatDenialBeforeProviderCall(t *testing.T) {
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()

	recorder := &fakeMeterRecorder{}
	ledger := &fakeClientLedger{reserveErr: &billing.DenialError{Code: "billing_project_limit_reached", Notice: billing.Notice{ID: "evt_01ARZ3NDEKTSV4RRFFQ69G5FAV", Type: "billing.limit_reached", Reason: "limit_reached", Scope: "project", Currency: "EUR"}}}
	client := NewOpenRouterClient("sk-test", server.URL)
	client.SetUsageRecorder(recorder, "acc")
	client.SetBillingLedger(ledger)

	_, err := client.Chat(meterScopeContext(), "openai/gpt-6-luna", []Message{{Role: "user", Content: "hi"}}, nil)
	denial, ok := err.(*billing.DenialError)
	if !ok {
		t.Fatalf("chat error = %v, want typed denial", err)
	}
	if denial.Notice.Scope != "project" {
		t.Fatalf("notice = %+v", denial.Notice)
	}
	if called {
		t.Fatal("provider called after denial")
	}
	if len(ledger.settled) != 0 {
		t.Fatal("denied call settled")
	}
	if observed := recorder.lastObservation(); observed.Status != "failed" || observed.Cost != nil {
		t.Fatalf("denied observation = %+v", observed)
	}
}

func TestOpenRouterInvalidQuoteAfterReserveReleasesNoCallForChatAndStream(t *testing.T) {
	for _, streaming := range []bool{false, true} {
		transport := "Chat"
		if streaming {
			transport = "ChatStream"
		}
		t.Run(transport, func(t *testing.T) {
			called := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called++
				_, _ = w.Write([]byte(`{}`))
			}))
			defer server.Close()

			recorder := &fakeMeterRecorder{}
			ledger := &fakeClientLedger{reservation: billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.003000000000", Currency: "EUR", MaxTokens: 0, Status: "held", MaxPrice: billing.MaxPrice{Prompt: "abc", Completion: "4"}}}
			client := NewOpenRouterClient("sk-test", server.URL)
			client.SetUsageRecorder(recorder, "acc")
			client.SetBillingLedger(ledger)

			var err error
			if streaming {
				_, err = client.ChatStream(meterScopeContext(), "openai/gpt-6-luna", []Message{{Role: "user", Content: "hi"}}, nil, nil)
			} else {
				_, err = client.Chat(meterScopeContext(), "openai/gpt-6-luna", []Message{{Role: "user", Content: "hi"}}, nil)
			}
			if !errors.Is(err, errBillingBound) {
				t.Fatalf("%s error = %v, want errBillingBound", transport, err)
			}
			if called != 0 {
				t.Fatalf("provider called %d times on an invalid held quote", called)
			}
			if len(ledger.released) != 1 || ledger.released[0] != "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV" {
				t.Fatalf("released = %v, want exactly one release with the reservation source proof", ledger.released)
			}
			if len(ledger.settled) != 0 {
				t.Fatalf("settled = %v, want none before any provider call", ledger.settled)
			}
			if observed := recorder.lastObservation(); observed.Status != "cancelled" || observed.ErrorCode != "provider_not_submitted" || observed.Cost != nil {
				t.Fatalf("observation = %+v, want the persisted no-call proof", observed)
			}
		})
	}
}

func TestOpenRouterChatBoundsReleaseFailureSurfacesWithOriginalError(t *testing.T) {
	recorder := &fakeMeterRecorder{}
	ledger := &failingClientReleaseLedger{fakeClientLedger: fakeClientLedger{reservation: billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.003000000000", Currency: "EUR", MaxTokens: 0, Status: "held", MaxPrice: billing.MaxPrice{Prompt: "1", Completion: "4"}}}}
	client := NewOpenRouterClient("sk-test", "http://localhost:1")
	client.SetUsageRecorder(recorder, "acc")
	client.SetBillingLedger(ledger)

	_, err := client.Chat(meterScopeContext(), "m", []Message{{Role: "user", Content: "hi"}}, nil)
	if !errors.Is(err, errBillingBound) || !strings.Contains(err.Error(), "release unavailable") {
		t.Fatalf("error = %v, want the bound error joined with the release failure", err)
	}
	if len(ledger.released) != 1 {
		t.Fatalf("released = %v, want the release attempted once", ledger.released)
	}
}

func TestOpenRouterChatBoundsNoCallProofFailureKeepsHold(t *testing.T) {
	recorder := &failingFinishRecorder{}
	ledger := &fakeClientLedger{reservation: billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.003000000000", Currency: "EUR", MaxTokens: 0, Status: "held", MaxPrice: billing.MaxPrice{Prompt: "abc", Completion: "4"}}}
	client := NewOpenRouterClient("sk-test", "http://localhost:1")
	client.SetUsageRecorder(recorder, "acc")
	client.SetBillingLedger(ledger)

	_, err := client.Chat(meterScopeContext(), "m", []Message{{Role: "user", Content: "hi"}}, nil)
	if !errors.Is(err, errBillingBound) || !strings.Contains(err.Error(), "usage storage offline") {
		t.Fatalf("error = %v, want the bound error joined with the metadata failure", err)
	}
	if len(ledger.released) != 0 || len(ledger.settled) != 0 {
		t.Fatalf("released=%v settled=%v, want the hold kept until recovery", ledger.released, ledger.settled)
	}
}

type failingClientReleaseLedger struct {
	fakeClientLedger
}

func (l *failingClientReleaseLedger) Release(_ context.Context, _ usage.Intent, reservationID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.released = append(l.released, reservationID)
	return errors.New("billing: release unavailable")
}

func TestOpenRouterChatFailClosedWithoutRecorderWhenEnabled(t *testing.T) {
	client := NewOpenRouterClient("sk-test", "http://localhost:1")
	client.SetBillingLedger(&fakeClientLedger{})
	_, err := client.Chat(meterScopeContext(), "m", nil, nil)
	coded, ok := err.(*codedError)
	if !ok || coded.code != BillingCodeRecorder {
		t.Fatalf("error = %v, want %s", err, BillingCodeRecorder)
	}
}

func TestOpenRouterBillingDisabledOmitOutputCapsForChatAndStream(t *testing.T) {
	for _, streaming := range []bool{false, true} {
		transport := "Chat"
		if streaming {
			transport = "ChatStream"
		}
		t.Run(transport, func(t *testing.T) {
			var outbound map[string]any
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewDecoder(r.Body).Decode(&outbound)
				if streaming {
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = w.Write([]byte("data: {\"id\":\"stream-request\",\"model\":\"m\",\"choices\":[],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":1}}\n\ndata: [DONE]\n\n"))
					return
				}
				_, _ = w.Write([]byte(`{"id":"req_1","model":"m","choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`))
			}))
			defer server.Close()

			client := NewOpenRouterClient("sk-test", server.URL)
			var err error
			if streaming {
				_, err = client.ChatStream(context.Background(), "m", []Message{{Role: "user", Content: "hi"}}, nil, nil)
			} else {
				_, err = client.Chat(context.Background(), "m", []Message{{Role: "user", Content: "hi"}}, nil)
			}
			if err != nil {
				t.Fatalf("legacy %s: %v", transport, err)
			}
			assertNoAutomaticTokenBounds(t, outbound)
			if outbound["stream"] != streaming && (outbound["stream"] != nil || streaming) {
				t.Fatalf("stream = %v, want %v", outbound["stream"], streaming)
			}
			if provider, ok := outbound["provider"].(map[string]any); ok {
				if _, ok := provider["max_price"]; ok {
					t.Fatalf("legacy wire carried max_price: %v", provider)
				}
				if _, ok := provider["require_parameters"]; ok {
					t.Fatalf("legacy wire carried require_parameters: %v", provider)
				}
			}
		})
	}
}

func TestOpenRouterChatAndStreamIgnoreLegacyMaxTokensForValidAndAbsentPrices(t *testing.T) {
	caps := map[string]int{
		"negative":   -1,
		"zero":       0,
		"former cap": 235929,
		"huge":       int(^uint(0) >> 1),
	}
	prices := map[string]billing.MaxPrice{
		"valid":  {Prompt: "1", Completion: "4", Request: "0"},
		"absent": {},
	}
	messages := []Message{
		{Role: "system", Content: "previous summary", Compact: true},
		{Role: "user", Content: "question"},
		{Role: "assistant", Content: "", ToolCalls: []ToolCall{{ID: "call_1", Name: "read", Arguments: `{"path":"/a"}`}}},
		{Role: "tool", Content: "result", ToolCallID: "call_1"},
	}
	tools := []Tool{{Name: "delegate_task", Description: "delegate", Parameters: map[string]any{"type": "object"}}}
	for _, streaming := range []bool{false, true} {
		transport := "Chat"
		if streaming {
			transport = "ChatStream"
		}
		for capName, legacyCap := range caps {
			for priceName, maxPrice := range prices {
				t.Run(transport+"/"+capName+"/"+priceName, func(t *testing.T) {
					var outbound map[string]any
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						_ = json.NewDecoder(r.Body).Decode(&outbound)
						if streaming {
							w.Header().Set("Content-Type", "text/event-stream")
							_, _ = w.Write([]byte("data: {\"id\":\"provider-stream\",\"model\":\"resolved\",\"choices\":[],\"usage\":{\"prompt_tokens\":5,\"completion_tokens\":3,\"cost\":0.003}}\n\ndata: [DONE]\n\n"))
							return
						}
						_, _ = w.Write([]byte(`{"id":"provider-chat","model":"resolved","choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":5,"completion_tokens":3,"cost":0.003}}`))
					}))
					defer server.Close()

					recorder := &fakeMeterRecorder{}
					ledger := &fakeClientLedger{reservation: billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.003000000000", Currency: "EUR", MaxTokens: legacyCap, MaxPrice: maxPrice, Status: "held"}}
					client := NewOpenRouterClient("sk-fixture", server.URL)
					client.SetUsageRecorder(recorder, "acc")
					client.SetBillingLedger(ledger)

					var response ProviderResponse
					var err error
					if streaming {
						response, err = client.ChatStream(meterScopeContext(), "model-fixture", messages, tools, nil)
					} else {
						response, err = client.Chat(meterScopeContext(), "model-fixture", messages, tools)
					}
					if err != nil {
						t.Fatalf("%s: %v", transport, err)
					}
					assertNoAutomaticTokenBounds(t, outbound)
					assertWirePreservesExactMessagesAndTools(t, outbound, messages, tools)
					if outbound["stream"] != streaming && (outbound["stream"] != nil || streaming) {
						t.Fatalf("stream = %v, want %v", outbound["stream"], streaming)
					}
					provider := outbound["provider"].(map[string]any)
					if provider["require_parameters"] != true {
						t.Fatalf("require_parameters = %v, want true", provider["require_parameters"])
					}
					only, ok := provider["only"].([]any)
					if !ok || len(only) == 0 || provider["allow_fallbacks"] != true {
						t.Fatalf("trusted provider routing changed: %v", provider)
					}
					maxPriceWire, hasMaxPrice := provider["max_price"].(map[string]any)
					if priceName == "valid" {
						if !hasMaxPrice || maxPriceWire["prompt"] != float64(1) || maxPriceWire["completion"] != float64(4) || maxPriceWire["request"] != float64(0) {
							t.Fatalf("max_price = %v, want held quote rates 1/4/0", provider["max_price"])
						}
					} else if hasMaxPrice {
						t.Fatalf("max_price = %v, want omitted for absent rates", provider["max_price"])
					}
					if len(ledger.reserved) != 1 || ledger.reserved[0] != "orchestrator" {
						t.Fatalf("reserved = %v, want [orchestrator]", ledger.reserved)
					}
					if len(ledger.settled) != 1 || len(ledger.released) != 0 {
						t.Fatalf("settled=%v released=%v, want one settlement and no release", ledger.settled, ledger.released)
					}
					if response.InvocationID == "" || response.PromptTokens != 5 || response.CompletionTokens != 3 || response.CostUSD != 0.003 || len(response.SettlementNotices) != 1 {
						t.Fatalf("response = %+v", response)
					}
					observed := recorder.lastObservation()
					if observed.Status != "completed" || observed.Cost == nil || *observed.Cost != "0.003000000000" || observed.Currency != "USD" {
						t.Fatalf("observation = %+v", observed)
					}
				})
			}
		}
	}
}

func TestOpenRouterLargeCompactionInputOmitsLegacyCapAndPreservesHistory(t *testing.T) {
	server, recorder := startRoutingServer(t, func(rec routingRequestRecord) (int, string, string) {
		if rec.stream {
			return http.StatusOK, "text/event-stream", sseBody(sseContentChunk("final answer"), sseUsageChunk(5, 3))
		}
		return http.StatusOK, "application/json", nonStreamContentBody("compacted summary", 2, 1)
	})

	team := testTeam(nil)
	resolver := &fakeResolver{team: team, defaults: map[string]string{RoleOrchestrator: "orch-model", RoleSubagent: "sub-model"}, contextWindow: 262144}
	ledger := &fakeClientLedger{reservation: billing.Reservation{ReservationID: "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV", MaxAmount: "0.003000000000", Currency: "EUR", MaxTokens: 235929, MaxPrice: billing.MaxPrice{Prompt: "1", Completion: "4", Request: "0"}, Status: "held"}}
	client := NewOpenRouterClient("sk-compaction", server.URL)
	client.SetUsageRecorder(&fakeMeterRecorder{}, "acc")
	client.SetBillingLedger(ledger)
	rt := newTestRuntime(resolver, client)
	rt.SetCompaction(CompactionConfig{ContextWindowTokens: 262144, Threshold: 0.5})

	history := make([]Message, 0, 121)
	for index := 0; index < 120; index++ {
		role := "assistant"
		if index%2 == 0 {
			role = "user"
		}
		history = append(history, Message{Role: role, Content: strconv.Itoa(index) + ":" + strings.Repeat("x", 5000)})
	}
	history = append(history, Message{Role: "user", Content: "final question"})
	compactionIndex := lastUserIndex(history)
	wantCompactionInput := renderConversation(history[:compactionIndex])
	if len(wantCompactionInput) <= fullHistoryLegacyByteCap {
		t.Fatalf("compaction input = %d bytes, want above %d", len(wantCompactionInput), fullHistoryLegacyByteCap)
	}

	buf := &EventBuffer{}
	completion, err := rt.ExecuteTurn(testCtx(t), testRequest("cht_large_compaction", history...), buf)
	if err != nil || completion.Status != StatusSucceeded {
		t.Fatalf("ExecuteTurn() = %+v, %v", completion, err)
	}
	events := buf.Events()
	compacting := eventsOfType(events, EventAgentContextCompacting)
	if len(compacting) != 1 || compacting[0].Payload["window_tokens"] != 262144 {
		t.Fatalf("compacting events = %+v, want one at the 262144-token model window", compacting)
	}
	if compacted := eventsOfType(events, EventAgentContextCompacted); len(compacted) != 1 {
		t.Fatalf("compacted events = %d, want 1", len(compacted))
	}

	requests := recorder.snapshot()
	if len(requests) != 2 {
		t.Fatalf("provider requests = %d, want one compaction and one parent", len(requests))
	}
	compaction := requests[0]
	parent := requests[1]
	if compaction.stream || parent.stream != true {
		t.Fatalf("provider transports = %v/%v, want non-streaming compaction and streaming parent", compaction.stream, parent.stream)
	}
	assertNoAutomaticTokenBounds(t, compaction.body)
	assertNoAutomaticTokenBounds(t, parent.body)
	if _, ok := compaction.body["stream"]; ok {
		t.Fatalf("compaction wire carries stream: %v", compaction.body["stream"])
	}
	if _, ok := compaction.body["tools"]; ok {
		t.Fatalf("compaction wire carries tools: %v", compaction.body["tools"])
	}
	compactionMessages, ok := compaction.body["messages"].([]any)
	if !ok || len(compactionMessages) != 2 {
		t.Fatalf("compaction messages = %v, want the system prompt and the complete rendered history", compaction.body["messages"])
	}
	if first, ok := compactionMessages[0].(map[string]any); !ok || first["content"] != contextCompactionSystemPrompt {
		t.Fatalf("compaction system prompt = %v", compactionMessages[0])
	}
	if rendered, ok := compactionMessages[1].(map[string]any); !ok || rendered["content"] != wantCompactionInput {
		t.Fatalf("compaction input was truncated or changed")
	}
	parentMessages, ok := parent.body["messages"].([]any)
	if !ok || len(parentMessages) != 3 {
		t.Fatalf("parent messages = %v, want system prompt, compact, and final question", parent.body["messages"])
	}
	if compactMessage, ok := parentMessages[1].(map[string]any); !ok || compactMessage["content"] != "compacted summary" {
		t.Fatalf("parent compact message = %v", parentMessages[1])
	}
	if finalMessage, ok := parentMessages[2].(map[string]any); !ok || finalMessage["content"] != "final question" {
		t.Fatalf("parent final message = %v", parentMessages[2])
	}
	parentTools, ok := parent.body["tools"].([]any)
	if !ok || len(parentTools) != 6 {
		t.Fatalf("parent tools = %v, want set_chat_title and the five native utilities for a team with no members", parent.body["tools"])
	}
	for index, name := range []string{"set_chat_title", "execute", "exa_search", "exa_contents", "calculator", "convert_units"} {
		tool, ok := parentTools[index].(map[string]any)
		if !ok {
			t.Fatalf("parent tool %d = %v", index, parentTools[index])
		}
		function, ok := tool["function"].(map[string]any)
		if !ok || function["name"] != name {
			t.Fatalf("parent tool %d name = %v, want %q", index, function["name"], name)
		}
	}
	if len(ledger.reserved) != 2 || ledger.reserved[0] != "compaction" || ledger.reserved[1] != "orchestrator" {
		t.Fatalf("reserved operations = %v, want [compaction orchestrator]", ledger.reserved)
	}
	if len(ledger.settled) != 2 || len(ledger.released) != 0 {
		t.Fatalf("settled=%v released=%v, want two settlements and no release", ledger.settled, ledger.released)
	}
	if completion.Usage.PromptTokens != 7 || completion.Usage.CompletionTokens != 4 {
		t.Fatalf("completion usage = %+v, want 7/4 across compaction and parent", completion.Usage)
	}
}
