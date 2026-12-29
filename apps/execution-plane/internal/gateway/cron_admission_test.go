package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chat"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chatcontext"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/cron"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/testredis"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pashagolub/pgxmock/v4"
)

type cronBillingChecker struct{ err error }

func (checker cronBillingChecker) AdmissionCheck(context.Context, string, string, string, string) error {
	return checker.err
}

func cronAdmissionFixture(t *testing.T, checker chat.AdmissionChecker, journal *completions.Journal) (*api, *chat.Manager, *httptest.Server, *cronGatewayProvider) {
	t.Helper()
	provider := &cronGatewayProvider{}
	occurrence := cronOccurrence("dispatching", cronGWOriginChat, "2030-01-01T00:00:00Z")
	api, oldManager, server := newCronDeliveryAPI(t, occurrence, provider)
	oldManager.Close()
	resolver := cronGatewayResolver{team: orchestrator.TeamDefinition{ID: cronGWTeamID, Orchestrator: orchestrator.AgentDefinition{ID: cronGWAgentID, Name: "orchestrator", Mode: orchestrator.ModePrimary}}}
	runtime := orchestrator.NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	runtime.SetJournal(journal)
	manager := chat.NewManager(runtime, resolver, chat.Config{Billing: checker, ContextStore: &cronGatewayContextStore{rows: map[string]chatcontext.Row{}}})
	api.mgr = manager
	t.Cleanup(manager.Close)
	t.Cleanup(server.Close)
	return api, manager, server, provider
}

func TestCronBillingFailurePrecedesReservation(t *testing.T) {
	for _, test := range []struct {
		name   string
		err    error
		status int
	}{
		{"denied", &billing.DenialError{Code: "billing_wallet_insufficient"}, http.StatusPaymentRequired},
		{"unavailable", errors.New("billing offline"), http.StatusServiceUnavailable},
	} {
		t.Run(test.name, func(t *testing.T) {
			api, manager, server, provider := cronAdmissionFixture(t, cronBillingChecker{err: test.err}, nil)
			response := serveCronDelivery(t, api, server.URL, cronGWOccurrence, cronGWLease, nil)
			if response.Code != test.status {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
			occurrence, admissions := server.Config.Handler.(*cronControlPlaneStub).snapshot()
			if admissions != 0 || occurrence.Status != "dispatching" || occurrence.TurnID != "" {
				t.Fatalf("billing failure reserved execution: %+v, admissions=%d", occurrence, admissions)
			}
			live, ok := manager.Get(cronGWOriginChat)
			if !ok || live.TurnInProgress() || live.TurnID() != "" || len(provider.Calls()) != 0 {
				t.Fatal("billing failure started a turn")
			}
		})
	}
}

func TestCronReservationWithoutAcceptedTurnFailsClosedOnRetry(t *testing.T) {
	for _, ambiguous := range []bool{false, true} {
		t.Run(map[bool]string{false: "journal_unavailable", true: "commit_outcome_unknown"}[ambiguous], func(t *testing.T) {
			pool, err := pgxmock.NewPool()
			if err != nil {
				t.Fatal(err)
			}
			defer pool.Close()
			if ambiguous {
				pool.ExpectBegin()
				pool.ExpectQuery("SELECT id FROM chats").WithArgs(cronGWOriginChat, cronGWProjectID, cronGWWorkspaceID, cronGWTeamID).WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(cronGWOriginChat))
				pool.ExpectQuery("SELECT k.id FROM api_keys").WithArgs(cronGWOriginAPIKeyID, cronGWProjectID).WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(cronGWOriginAPIKeyID))
				pool.ExpectQuery("SELECT COALESCE").WithArgs(cronGWOriginChat, cronGWProjectID, cronGWWorkspaceID).WillReturnRows(pgxmock.NewRows([]string{"digest", "key", "pending", "context", "summary_consumed"}).AddRow("", "", false, nil, false))
				for _, table := range []struct {
					name string
					args int
				}{{"execution_turn_journal", 10}, {"ai_usage_scopes", 6}, {"completions", 16}} {
					args := make([]any, table.args)
					for i := range args {
						args[i] = pgxmock.AnyArg()
					}
					pool.ExpectExec("INSERT INTO " + table.name).WithArgs(args...).WillReturnResult(pgconn.NewCommandTag("INSERT 0 1"))
				}
				pool.ExpectCommit().WillReturnError(errors.New("commit acknowledgement lost"))
				pool.ExpectRollback()
			} else {
				pool.ExpectBegin().WillReturnError(errors.New("journal unavailable after reservation"))
			}
			spool, err := usage.NewSpool(testredis.Options(t), "cron_admission")
			if err != nil {
				t.Fatal(err)
			}
			defer spool.Close()
			api, manager, server, provider := cronAdmissionFixture(t, nil, &completions.Journal{DB: pool, Spool: spool})
			for attempt := 0; attempt < 2; attempt++ {
				response := serveCronDelivery(t, api, server.URL, cronGWOccurrence, cronGWLease, nil)
				var body struct {
					Error struct {
						Code string `json:"code"`
					} `json:"error"`
				}
				if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
					t.Fatal(err)
				}
				if response.Code != http.StatusServiceUnavailable || body.Error.Code != "admission_unconfirmed" {
					t.Fatalf("attempt %d returned %d %s", attempt, response.Code, response.Body.String())
				}
			}
			occurrence, admissions := server.Config.Handler.(*cronControlPlaneStub).snapshot()
			if admissions != 1 || occurrence.Status != "admitted" {
				t.Fatalf("reservation replayed: %+v, admissions=%d", occurrence, admissions)
			}
			live, _ := manager.Get(cronGWOriginChat)
			if live.TurnInProgress() || live.TurnID() != "" || len(provider.Calls()) != 0 || live.HasAcceptedCronDelivery(occurrence.OccurrenceID, occurrence.TurnID, occurrence.DispatchMode) {
				t.Fatal("unaccepted reservation reported as execution")
			}
			if err := pool.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}

		})
	}
}

func TestCronReceiptMatchesCrossPlaneFixture(t *testing.T) {
	raw, err := os.ReadFile("../../../../packages/contracts/fixtures/cron/delivery-receipt.json")
	if err != nil {
		t.Fatal(err)
	}
	var expected map[string]any
	if err := json.Unmarshal(raw, &expected); err != nil {
		t.Fatal(err)
	}
	occurrence := cronOccurrence("delivered", cronGWOriginChat, "2030-01-01T00:00:00Z")
	occurrence.TurnID = "cmpl_01J5ABCDEFGHJKMNPQRSTVWXYZ"
	occurrence.DispatchMode = "turn_started"
	receipt := receiptFromOccurrence(occurrence)
	if err := cron.ValidateDeliveryReceipt(receipt); err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	writeCronReceipt(response, receipt)
	var actual map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &actual); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(actual, expected) {
		t.Fatalf("receipt=%v fixture=%v", actual, expected)
	}
	receipt.OccurrenceID = ""
	if cron.ValidateDeliveryReceipt(receipt) == nil {
		t.Fatal("missing occurrence_id accepted")
	}
	receipt.OccurrenceID = "invalid"
	if cron.ValidateDeliveryReceipt(receipt) == nil {
		t.Fatal("invalid occurrence_id accepted")
	}
}

func TestCronConfirmedReceiptRejectsInvalidIdentity(t *testing.T) {
	response := httptest.NewRecorder()
	handler := &api{}
	handler.writeConfirmedCronReceipt(response, cron.Occurrence{Status: "delivered"})
	if response.Code != http.StatusBadGateway {
		t.Fatalf("invalid receipt status=%d body=%s", response.Code, response.Body.String())
	}
}
