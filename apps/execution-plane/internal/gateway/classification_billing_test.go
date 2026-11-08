package gateway

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/decisions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

type classificationBilling struct {
	reserves, settles, releases int
	denial                      error
	settleErr                   error
	intent                      usage.Intent
}

func (b *classificationBilling) Enabled() bool { return true }
func (b *classificationBilling) Reserve(_ context.Context, intent usage.Intent, operation string) (billing.Reservation, error) {
	b.reserves++
	b.intent = intent
	if operation != "decisions" {
		return billing.Reservation{}, errors.New("wrong operation")
	}
	return billing.Reservation{ReservationID: "bres_fixture", MaxTokens: 100, MaxPrice: billing.MaxPrice{Prompt: "1", Completion: "1", Request: "0"}}, b.denial
}
func (b *classificationBilling) Settle(_ context.Context, intent usage.Intent, id string) (billing.Settlement, []billing.Notice, error) {
	b.settles++
	if intent != b.intent || id != "bres_fixture" {
		return billing.Settlement{}, nil, errors.New("payer changed")
	}
	return billing.Settlement{}, nil, b.settleErr
}
func (b *classificationBilling) Release(context.Context, usage.Intent, string) error {
	b.releases++
	return nil
}

func TestClassificationBillingAdmissionAndSettlement(t *testing.T) {
	for _, tc := range []struct {
		name, denial, notice, scope string
		status                      int
		unknown                     bool
	}{
		{name: "success", status: 200},
		{name: "credit", denial: "insufficient_credit", notice: "billing.credit_exhausted", scope: "company", status: 402},
		{name: "project cap", denial: "project_limit_reached", notice: "billing.limit_reached", scope: "project", status: 402},
		{name: "key cap", denial: "api_key_limit_reached", notice: "billing.limit_reached", scope: "api_key", status: 402},
		{name: "uncertain", status: 502, unknown: true},
		{name: "settlement pending", status: 502},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if tc.unknown {
					w.WriteHeader(503)
					return
				}
				_, _ = w.Write([]byte(`{"id":"provider_id","model":"openai/gpt-6-luna-decisions","answers":{"blocked":{"type":"choice","choice":"NOT BLOCKED","probabilities":{"BLOCKED":0,"NOT BLOCKED":1}}},"usage":{"cost":"0.002"}}`))
			}))
			defer server.Close()
			ledger := &classificationBilling{}
			if tc.name == "settlement pending" {
				ledger.settleErr = errors.New("settlement response lost")
			}
			if tc.denial != "" {
				ledger.denial = &billing.DenialError{Code: tc.denial, Notice: billing.Notice{ID: "notice", Type: tc.notice, Scope: tc.scope, Currency: "EUR"}}
			}
			recorder := &classificationRecorder{}
			client := decisions.NewClient("fixture", server.URL, "fixture", decisions.Model, recorder)
			client.Billing = ledger
			fixture := &classificationFixture{claims: map[string]bool{}}
			a := classificationAPI(fixture)
			a.classifier.provider = client
			response := serveClassification(a, classificationBody, "prj_1")
			if response.Code != tc.status {
				t.Fatal(response.Code, response.Body.String())
			}
			expectedCalls := 1
			if tc.denial != "" {
				expectedCalls = 0
			}
			if calls != expectedCalls || ledger.reserves != 1 || ledger.settles != expectedCalls || ledger.releases != 0 || len(recorder.intents) != 1 || len(recorder.observations) != 1 {
				t.Fatal(calls, ledger, recorder)
			}
			if ledger.intent.Scope.ProjectID != "prj_1" || ledger.intent.Scope.APIKeyID != "key_1" {
				t.Fatal(ledger.intent)
			}
			if tc.name == "settlement pending" && (!strings.Contains(response.Body.String(), "classification_outcome_unknown") || recorder.observations[0].Status != "completed" || recorder.observations[0].Cost == nil || *recorder.observations[0].Cost != "0.002000000000") {
				t.Fatal(response.Body.String())
			}
			if tc.unknown && (!strings.Contains(response.Body.String(), "classification_outcome_unknown") || recorder.observations[0].Status != "outcome_unknown") {
				t.Fatal(response.Body.String(), recorder.observations)
			}
			retry := serveClassificationContext(a, classificationBody, auth.WithIdentity(context.Background(), auth.Identity{ProjectID: "prj_1", KeyID: "key_other"}), true)
			if retry.Code != 409 || calls != expectedCalls || ledger.reserves != 1 {
				t.Fatal(retry.Code, calls, ledger)
			}
		})
	}
}

func TestClassificationRevokedKeyBeforeProvider(t *testing.T) {
	projectID, keyID := usage.ID("prj_"), usage.ID("key_")
	ctx, err := auth.WithInternalIdentity(context.Background(), auth.Identity{ProjectID: projectID, KeyID: keyID}, func(context.Context, string, string) error { return errors.New("revoked") })
	if err != nil {
		t.Fatal(err)
	}
	ledger := &classificationBilling{}
	recorder := &classificationRecorder{}
	client := decisions.NewClient("fixture", "http://unused.invalid", "fixture", decisions.Model, recorder)
	client.Billing = ledger
	fixture := &classificationFixture{claims: map[string]bool{}}
	a := classificationAPI(fixture)
	a.authDB = classificationPGTarget{workspaceID: "wsp_1"}
	a.classifier.provider = client
	response := serveClassificationContext(a, classificationBody, ctx, true)
	if response.Code != 502 || ledger.reserves != 0 || len(recorder.intents) != 0 {
		t.Fatal(response.Code, response.Body.String(), ledger, recorder)
	}
	if retry := serveClassificationContext(a, classificationBody, ctx, true); retry.Code != 409 {
		t.Fatal(retry.Code)
	}
}

func TestClassificationProjectIsolationAndConstructorBilling(t *testing.T) {
	ledger := &classificationBilling{}
	if newPhaseClassifier(nil, nil, ledger).provider.(*decisions.Client).Billing != ledger {
		t.Fatal("billing ledger not wired")
	}
	fixture := &classificationFixture{claims: map[string]bool{}, choice: "NOT BLOCKED"}
	a := classificationAPI(fixture)
	a.authDB = classificationPGTarget{workspaceID: "wsp_1"}
	for _, project := range []string{"prj_1", "prj_2"} {
		if response := serveClassification(a, classificationBody, project); response.Code != 200 {
			t.Fatal(response.Code, response.Body.String())
		}
	}
	if fixture.calls != 2 || len(fixture.claims) != 2 {
		t.Fatal(fixture.calls, fixture.claims)
	}
}
