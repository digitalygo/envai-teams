package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/decisions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/go-chi/chi/v5"
)

func TestClassificationRealBillingClientSignedHTTP(t *testing.T) {
	for _, tc := range []struct{ route, body, purpose, phase, answer string }{
		{"classify-phase", classificationBody, "phase_classification", "review", "blocked"},
		{"classify-choice", choiceBody, "finite_choice_classification", "", "choice"},
	} {
		t.Run(tc.route, func(t *testing.T) {
			const secret = "0123456789abcdef0123456789abcdef"
			const reservationID = "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV"
			projectID, keyID, workspaceID, chatID := usage.ID("prj_"), usage.ID("key_"), usage.ID("wsp_"), usage.ID("cht_")
			verifier := billing.NewAuthenticator(secret)
			received := []map[string]string{}
			control := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, err := verifier.VerifyRequest(r, r.Body)
				if err != nil {
					t.Error(err)
					w.WriteHeader(401)
					return
				}
				var payload map[string]string
				if err = json.Unmarshal(raw, &payload); err != nil {
					t.Error(err)
					w.WriteHeader(422)
					return
				}
				received = append(received, payload)
				if payload["project_id"] != projectID || payload["api_key_id"] != keyID || payload["workspace_id"] != workspaceID || payload["chat_id"] != chatID || payload["origin_type"] != "classification" || payload["owner_token"] == "" || !strings.HasPrefix(payload["origin_id"], "cls_") {
					t.Error("wrong billing binding", payload)
					w.WriteHeader(409)
					return
				}
				if _, exists := payload["claim_token"]; exists {
					t.Error("fake parent claim", payload)
				}
				if _, exists := payload["claim_fence"]; exists {
					t.Error("fake parent fence", payload)
				}
				switch r.URL.Path {
				case "/internal/v1/billing/reservations":
					if len(payload) != 10 || payload["operation"] != "decisions" || payload["purpose"] != tc.purpose {
						t.Error("wrong operation", payload)
						w.WriteHeader(409)
						return
					}
					_, _ = w.Write([]byte(`{"data":{"reservation_id":"` + reservationID + `","max_amount":"0.003000000000","currency":"EUR","max_tokens":100,"max_price":{"prompt":1,"completion":1,"request":0},"status":"held"}}`))
				case "/internal/v1/billing/reservations/" + reservationID + "/settle":
					if len(payload) != 8 || payload["invocation_id"] != received[0]["invocation_id"] || payload["owner_token"] != received[0]["owner_token"] || payload["origin_id"] != received[0]["origin_id"] {
						t.Error("settlement payer changed", payload)
					}
					_, _ = w.Write([]byte(`{"data":{"reservation_id":"` + reservationID + `","status":"settled","notices":[]}}`))
				default:
					t.Error("unexpected billing request", r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer control.Close()
			ledger, err := billing.NewLedger(billing.Config{ControlPlaneURL: control.URL, ServiceSecret: secret}, true)
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				answer := `"blocked":{"type":"choice","choice":"NOT BLOCKED","probabilities":{"BLOCKED":0,"NOT BLOCKED":1}}`
				if tc.answer == "choice" {
					answer = `"choice":{"type":"choice","choice":"ready","probabilities":{"review":0,"ready":1}}`
				}
				_, _ = w.Write([]byte(`{"id":"provider_id","model":"openai/gpt-6-luna-decisions","answers":{` + answer + `},"usage":{"cost":"0.002"}}`))
			}))
			defer provider.Close()
			recorder := &classificationRecorder{}
			client := decisions.NewClient("fixture", provider.URL, "fixture", decisions.Model, recorder)
			client.Billing = ledger
			fixture := &classificationFixture{claims: map[string]bool{}}
			a := classificationAPI(fixture)
			a.authDB = classificationPGTarget{workspaceID}
			a.classifier.provider = client
			router := chi.NewRouter()
			router.Post("/api/v1/atp/v3/chats/{chat_id}/classify-phase", a.classifyPhase)
			router.Post("/api/v1/atp/v3/chats/{chat_id}/classify-choice", a.classifyChoice)
			request := v3TestRequest("POST", "/api/v1/atp/v3/chats/"+chatID+"/"+tc.route, strings.NewReader(tc.body))
			request = request.WithContext(auth.WithIdentity(request.Context(), auth.Identity{ProjectID: projectID, KeyID: keyID}))
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != 200 || calls != 1 || len(received) != 2 || len(recorder.intents) != 1 || len(recorder.observations) != 1 {
				t.Fatal(response.Code, response.Body.String(), calls, received, recorder)
			}
			if recorder.intents[0].Scope.Phase != tc.phase {
				t.Fatal(recorder.intents[0])
			}
		})
	}
}
