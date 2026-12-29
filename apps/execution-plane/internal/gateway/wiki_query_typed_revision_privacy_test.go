package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/decisions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
)

type queryRevisionRewriteAnalyzer struct{}

func (queryRevisionRewriteAnalyzer) Analyze(ctx context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
	if text == "123456" {
		return "[AMOUNT_1]", map[string]string{}, nil
	}
	return privacyRecoveryAnalyzer{}.Analyze(ctx, text, dictionary)
}

type queryRevisionTestRecorder struct{}

func (queryRevisionTestRecorder) Begin(context.Context, usage.Intent) error { return nil }
func (queryRevisionTestRecorder) Finish(context.Context, usage.Intent, usage.Observation) error {
	return nil
}

func TestProtectedWikiClassifierQueryTypedCategoryRevisionReachesHTTP(t *testing.T) {
	for _, revision := range []int64{123456, 123456789} {
		t.Run(strconv.FormatInt(revision, 10), func(t *testing.T) {
			seed := map[string]string{"[EMAIL_1]": "alice@example.test", "[AMOUNT_1]": "123456"}
			snap := pii.Snapshot{TurnID: "cmpl_1", Dictionary: seed, Delta: map[string]string{}, Seed: seed, Revision: 2, TurnRevision: 1}
			service, err := pii.NewService(queryRevisionRewriteAnalyzer{}, privacyRecoveryStore{scope: snap, turn: snap})
			if err != nil {
				t.Fatal(err)
			}
			turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: "prj_test", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_test", Token: "claim_1", Fence: 1}, seed)
			if err != nil {
				t.Fatal(err)
			}
			requests := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				data, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
					return
				}
				var wire struct {
					State struct {
						Category struct {
							Revision int64 `json:"revision"`
						} `json:"category"`
					} `json:"state"`
				}
				if err = json.Unmarshal(data, &wire); err != nil || wire.State.Category.Revision != revision {
					t.Error("typed revision not preserved")
				}
				if strings.Contains(string(data), "alice@example.test") || !strings.Contains(string(data), "[EMAIL_1]") {
					t.Error("raw description or query reached Decisions")
				}
				_, _ = io.WriteString(w, `{"id":"req_1","model":"synthetic-model","answers":{"entry":{"type":"noul","noul":0.987654321}},"usage":{"cost":0}}`)
			}))
			defer server.Close()
			provider := privacyDecisionProvider{provider: decisions.NewClient("synthetic-key", server.URL, "synthetic-account", "synthetic-model", queryRevisionTestRecorder{})}
			classifier := wiki.Classifier{Provider: provider}
			actor := wiki.Actor{ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "wsp_1", ChatID: "cht_1", TurnID: "cmpl_1", ClaimToken: "claim_1", Fence: 1}
			catalog := wiki.Index{Entries: []wiki.Entry{{ID: "entry", Type: "raw", TargetID: "file", Path: "raw/source.md", Description: "alice@example.test"}}, TotalCount: 1, ReturnedCount: 1, Revision: revision, IsComplete: true}
			result, err := classifier.Query(pii.WithTurn(context.Background(), turn), actor, catalog, wiki.Category{ID: "cat", Name: "Category", Description: "alice@example.test", Revision: revision}, "alice@example.test", 0.5)
			if err != nil || requests != 1 || len(result.Entries) != 1 || result.Entries[0].Score == nil || *result.Entries[0].Score != 0.987654321 {
				t.Fatalf("protected query did not reach HTTP: requests=%d error=%v", requests, err)
			}
		})
	}
}

func TestProtectedWikiQueryRevisionExceptionRequiresTypedExactScope(t *testing.T) {
	seed := map[string]string{"[EMAIL_1]": "alice@example.test", "[AMOUNT_1]": "123456"}
	snap := pii.Snapshot{TurnID: "cmpl_1", Dictionary: seed, Delta: map[string]string{}, Seed: seed, Revision: 2, TurnRevision: 1}
	service, err := pii.NewService(queryRevisionRewriteAnalyzer{}, privacyRecoveryStore{scope: snap, turn: snap})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := service.Begin(context.Background(), pii.Scope{ProjectID: "prj_test", WorkspaceID: "wsp_1", ChatID: "cht_1"}, pii.Claim{TurnID: "cmpl_1", APIKeyID: "key_test", Token: "claim_1", Fence: 1}, seed)
	if err != nil {
		t.Fatal(err)
	}
	ctx := pii.WithTurn(context.Background(), turn)
	scope := usage.Scope{ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "wsp_1", ChatID: "cht_1", OriginID: "cmpl_1", OriginType: "turn", Purpose: "category_query", ClaimFence: 1, ClaimToken: "claim_1"}
	exact := usage.WithScope(ctx, scope)
	typed := func(revision int64) map[string]any {
		return map[string]any{"category": wiki.Category{ID: "cat", Revision: revision}, "request": "question", "entries": []wiki.Entry{{ID: "entry", Type: "raw"}}}
	}
	for _, tc := range []struct {
		name  string
		ctx   context.Context
		state any
	}{
		{"untyped arbitrary map", exact, map[string]any{"category": map[string]any{"revision": 123456789}, "request": "question", "entries": []wiki.Entry{}}},
		{"missing scope", ctx, typed(123456789)},
		{"wrong purpose", usage.WithScope(ctx, func() usage.Scope { x := scope; x.Purpose = "classification"; return x }()), typed(123456789)},
		{"foreign turn", usage.WithScope(ctx, func() usage.Scope { x := scope; x.OriginID = "cmpl_other"; return x }()), typed(123456789)},
		{"foreign fence", usage.WithScope(ctx, func() usage.Scope { x := scope; x.ClaimFence = 2; return x }()), typed(123456789)},
		{"foreign project", usage.WithScope(ctx, func() usage.Scope { x := scope; x.ProjectID = "prj_other"; return x }()), typed(123456789)},
		{"foreign api key", usage.WithScope(ctx, func() usage.Scope { x := scope; x.APIKeyID = "key_other"; return x }()), typed(123456789)},
		{"foreign claim", usage.WithScope(ctx, func() usage.Scope { x := scope; x.ClaimToken = "claim_other"; return x }()), typed(123456789)},
		{"overflow revision", exact, typed(9007199254740992)},
		{"negative revision", exact, typed(-1)},
		{"extra arbitrary numeric", exact, func() map[string]any { x := typed(123456789); x["arbitrary"] = 123456789; return x }()},
		{"entry score still protected", exact, func() map[string]any {
			x := typed(123456789)
			p := 0.987654321
			x["entries"] = []wiki.Entry{{ID: "entry", Type: "raw", Score: &p}}
			return x
		}()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := protectDecisionQueryState(tc.ctx, turn, tc.state); !errors.Is(err, pii.ErrUnsupportedJSON) {
				t.Fatalf("arbitrary/foreign numeric metadata accepted: %v", err)
			}
		})
	}
}
