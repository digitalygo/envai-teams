package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/openrouter"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v4"
)

type testCatalogRouting func(context.Context, string) ([]string, error)

func (f testCatalogRouting) OpenRouterOnly(ctx context.Context, model string) ([]string, error) {
	return f(ctx, model)
}

func TestOpenRouterCatalogRoutingAndCacheMeteringForChatAndStream(t *testing.T) {
	const billableUsage = `"usage":{"prompt_tokens":12,"completion_tokens":2,"prompt_tokens_details":{"cached_tokens":9,"cache_write_tokens":0},"cost":0.000123}`
	for _, streamed := range []bool{false, true} {
		t.Run(fmt.Sprint(streamed), func(t *testing.T) {
			bodyChannel := make(chan map[string]any, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				bodyChannel <- body
				if streamed {
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = fmt.Fprintf(w, "data: {\"id\":\"call\",\"model\":\"upstream/model\",\"choices\":[],%s}\n\ndata: [DONE]\n\n", billableUsage)
					return
				}
				_, _ = fmt.Fprintf(w, `{"id":"call","model":"upstream/model","choices":[],%s}`, billableUsage)
			}))
			defer server.Close()
			client := NewOpenRouterClient("fixture-not-a-secret", server.URL)
			client.SetOpenRouterCatalogRouting(testCatalogRouting(func(_ context.Context, model string) ([]string, error) {
				if model != "logical/model" {
					t.Fatalf("looked up upstream alias instead of the approved logical model: %s", model)
				}
				return []string{}, nil
			}))
			recorder := &captureUsageRecorder{}
			client.SetUsageRecorder(recorder, "test")
			ctx := usage.WithScope(context.Background(), usage.Scope{ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "w", OriginType: "turn", OriginID: "turn", Purpose: "orchestrator"})
			ctx = WithModelRoute(ctx, ModelRoute{LogicalModel: "logical/model", ProviderKey: OpenRouterAdapter, UpstreamModel: "upstream/model"})
			effortCtx, err := usage.WithReasoningEffort(ctx, "low")
			if err != nil {
				t.Fatal(err)
			}
			if streamed {
				_, err = client.ChatStream(effortCtx, "upstream/model", nil, nil, nil)
			} else {
				_, err = client.Chat(effortCtx, "upstream/model", nil, nil)
			}
			if err != nil {
				t.Fatal(err)
			}
			select {
			case body := <-bodyChannel:
				provider, ok := body["provider"].(map[string]any)
				if !ok || provider["require_parameters"] != true {
					t.Fatalf("provider policy = %v", body["provider"])
				}
				if _, exists := provider["only"]; exists {
					t.Fatalf("unrestricted catalog policy sent provider.only: %+v", provider)
				}
				if !reflect.DeepEqual(body["reasoning"], map[string]any{"effort": "low"}) {
					t.Fatalf("outgoing reasoning = %+v", body["reasoning"])
				}
			default:
				t.Fatal("request did not reach local HTTP fixture")
			}
			if recorder.intent.Model != "logical/model" || recorder.intent.ReasoningEffort != "low" {
				t.Fatalf("metered intent = %+v", recorder.intent)
			}
			metered := recorder.observed
			if metered.Units["cached_read_tokens"] != 9 || metered.Units["cached_write_tokens"] != 0 ||
				metered.Currency != "USD" || metered.Cost == nil || *metered.Cost != "0.000123000000" {
				t.Fatalf("metered usage = %+v", metered)
			}
		})
	}
}

func TestOpenRouterCatalogRoutingFailureAndLegacyPolicy(t *testing.T) {
	client := NewOpenRouterClient("fixture", "")
	ctx := context.Background()
	policy, err := client.providerPolicy(ctx, "m", nil)
	if err != nil || !slices.Equal(policy.Only, openrouter.TrustedProviders()) {
		t.Fatalf("no resolver: %+v %v", policy, err)
	}
	failed := errors.New("snapshot unavailable")
	client.SetOpenRouterCatalogRouting(testCatalogRouting(func(context.Context, string) ([]string, error) { return nil, failed }))
	if _, err := client.Chat(ctx, "m", nil, nil); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	if _, err := client.ChatStream(ctx, "m", nil, nil, nil); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	override := openrouter.SummaryPolicy()
	policy, err = client.providerPolicy(withChatOptions(ctx, chatOptions{providerPolicy: &override}), openrouter.ScaleDownSummaryModel, nil)
	if err != nil || !slices.Equal(policy.Only, []string{"scaledown"}) {
		t.Fatalf("summary policy = %+v %v", policy, err)
	}
	client.SetOpenRouterCatalogRouting(testCatalogRouting(func(context.Context, string) ([]string, error) {
		return []string{"deepseek"}, nil
	}))
	policy, err = client.providerPolicy(ctx, "m", nil)
	if err != nil || !slices.Equal(policy.Only, []string{"deepseek"}) {
		t.Fatalf("catalog policy = %+v %v", policy, err)
	}
	client.SetOpenRouterCatalogRouting(testCatalogRouting(func(context.Context, string) ([]string, error) { return nil, nil }))
	policy, err = client.providerPolicy(ctx, "m", nil)
	if err != nil || !slices.Equal(policy.Only, openrouter.TrustedProviders()) {
		t.Fatalf("non-catalog route = %+v %v", policy, err)
	}
}

func TestMalformedAndMissingCacheUnitsDoNotBecomeZero(t *testing.T) {
	res, err := parseWireChatResponse([]byte(`{"usage":{"prompt_tokens":4,"prompt_tokens_details":{"cached_tokens":null,"cache_write_tokens":"broken"}}}`))
	if err != nil || res.CachedReadTokensObserved != nil || res.CachedWriteTokensObserved != nil {
		t.Fatalf("unknown usage was treated as counted: %+v %v", res, err)
	}
}

func TestCatalogRoutingKeepsPrivacyAndNativeFilePolicies(t *testing.T) {
	client := NewOpenRouterClient("fixture", "")
	client.SetOpenRouterCatalogRouting(testCatalogRouting(func(context.Context, string) ([]string, error) {
		return []string{}, nil
	}))
	base := context.Background()
	policy, err := client.providerPolicy(pii.WithTurn(base, &pii.Turn{}), "m", nil)
	if err != nil || !slices.Equal(policy.Only, openrouter.TrustedProviders()) {
		t.Fatalf("private turn policy = %+v %v", policy, err)
	}
	msgs := []Message{{Files: []attachments.NativeFile{{}}}}
	policy, err = client.providerPolicy(base, "m", msgs)
	if err != nil || !slices.Equal(policy.Only, openrouter.TrustedProviders()) {
		t.Fatalf("native file policy = %+v %v", policy, err)
	}
	client.SetOpenRouterCatalogRouting(testCatalogRouting(func(context.Context, string) ([]string, error) {
		return []string{"together"}, nil
	}))
	if _, err := client.providerPolicy(pii.WithTurn(base, &pii.Turn{}), "m", nil); !errors.Is(err, openrouter.ErrIncompatibleCatalogRouting) {
		t.Fatalf("PII route broadened to untrusted endpoint: %v", err)
	}
}

func TestStoreDistinguishesUnrestrictedCatalogFromUnmanagedOrMalformedRows(t *testing.T) {
	const query = `SELECT catalog_metadata FROM models WHERE id=$1`
	db := newStoreMock(t)
	store := NewStore(db)
	expectQuery(db, query).WithArgs("missing").WillReturnError(pgx.ErrNoRows)
	expectQuery(db, query).WithArgs("legacy").WillReturnRows(pgxmock.NewRows([]string{"catalog_metadata"}).AddRow(nil))
	expectQuery(db, query).WithArgs("managed").WillReturnRows(pgxmock.NewRows([]string{"catalog_metadata"}).AddRow([]byte(`{"revision":"abc","routing_only":[]}`)))
	expectQuery(db, query).WithArgs("bad").WillReturnRows(pgxmock.NewRows([]string{"catalog_metadata"}).AddRow([]byte(`{"revision":"abc"}`)))
	expectQuery(db, query).WithArgs("error").WillReturnError(errors.New("catalog read failed"))
	for _, id := range []string{"missing", "legacy", "managed", "bad", "error"} {
		only, err := store.OpenRouterOnly(context.Background(), id)
		switch id {
		case "managed":
			if only == nil || len(only) != 0 || err != nil {
				t.Fatalf("managed empty allowlist = %v %v", only, err)
			}
		case "bad", "error":
			if !errors.Is(err, ErrModelCatalogUnavailable) {
				t.Fatalf("%s read = %v %v", id, only, err)
			}
		default:
			if only != nil || err != nil {
				t.Fatalf("unmanaged %s = %v %v", id, only, err)
			}
		}
	}
	if err := db.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
