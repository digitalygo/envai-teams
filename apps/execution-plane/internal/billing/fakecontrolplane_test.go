package billing

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

const fakeReservationID = "bres_01ARZ3NDEKTSV4RRFFQ69G5FAV"

var settlementIdentityFields = []string{"invocation_id", "owner_token", "project_id", "api_key_id", "workspace_id", "chat_id", "origin_type", "origin_id", "claim_token", "claim_fence"}

type fakeControlPlane struct {
	auth            *Authenticator
	server          *httptest.Server
	reserveBody     map[string]any
	lastSettleBody  map[string]any
	lastReleaseBody map[string]any
}

func newFakeControlPlane(t *testing.T) *fakeControlPlane {
	t.Helper()
	fake := &fakeControlPlane{auth: NewAuthenticator(testSecret)}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /internal/v1/billing/reservations", fake.reserve)
	mux.HandleFunc("POST /internal/v1/billing/reservations/{id}/settle", fake.settle)
	mux.HandleFunc("POST /internal/v1/billing/reservations/{id}/release", fake.release)
	fake.server = httptest.NewServer(mux)
	t.Cleanup(fake.server.Close)
	return fake
}

func (f *fakeControlPlane) reserve(w http.ResponseWriter, r *http.Request) {
	payload, ok := f.decode(w, r)
	if !ok {
		return
	}
	_, hasToken := payload["claim_token"]
	_, hasFence := payload["claim_fence"]
	if hasToken != hasFence {
		f.reject(w, "billing_source_unbound")
		return
	}
	if hasFence {
		token, _ := payload["claim_token"].(string)
		if token == "" || fenceOf(payload) < 1 {
			f.reject(w, "billing_source_unbound")
			return
		}
	}
	f.reserveBody = payload
	f.write(w, map[string]any{
		"reservation_id": fakeReservationID,
		"max_amount":     "0.003000000000",
		"currency":       "EUR",
		"max_tokens":     500,
		"max_price":      map[string]any{"prompt": 1, "completion": 4, "request": 0},
		"status":         "held",
	})
}

func (f *fakeControlPlane) settle(w http.ResponseWriter, r *http.Request) {
	f.conclude(w, r, "settled", &f.lastSettleBody)
}

func (f *fakeControlPlane) release(w http.ResponseWriter, r *http.Request) {
	f.conclude(w, r, "released", &f.lastReleaseBody)
}

func (f *fakeControlPlane) conclude(w http.ResponseWriter, r *http.Request, status string, captured *map[string]any) {
	payload, ok := f.decode(w, r)
	if !ok {
		return
	}
	if r.PathValue("id") != fakeReservationID || f.reserveBody == nil {
		f.reject(w, "billing_reservation_not_found")
		return
	}
	if identityMismatch(f.reserveBody, payload) != "" {
		f.reject(w, "billing_source_mismatch")
		return
	}
	*captured = payload
	f.write(w, map[string]any{"reservation_id": fakeReservationID, "status": status, "notices": []any{}})
}

func (f *fakeControlPlane) decode(w http.ResponseWriter, r *http.Request) (map[string]any, bool) {
	verified, err := f.auth.VerifyRequest(r, r.Body)
	if err != nil {
		w.WriteHeader(http.StatusUnauthorized)
		return nil, false
	}
	var payload map[string]any
	if err := json.Unmarshal(verified, &payload); err != nil || payload == nil {
		w.WriteHeader(http.StatusBadRequest)
		return nil, false
	}
	return payload, true
}

func (f *fakeControlPlane) reject(w http.ResponseWriter, code string) {
	f.writeStatus(w, http.StatusConflict, map[string]any{"error": map[string]any{"type": "billing_error", "code": code}})
}

func (f *fakeControlPlane) write(w http.ResponseWriter, data map[string]any) {
	f.writeStatus(w, http.StatusOK, map[string]any{"data": data})
}

func (f *fakeControlPlane) writeStatus(w http.ResponseWriter, status int, envelope map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(envelope)
}

func fenceOf(payload map[string]any) int64 {
	value, ok := payload["claim_fence"].(float64)
	if !ok {
		return 0
	}
	return int64(value)
}

func identityMismatch(reserve, request map[string]any) string {
	for _, field := range settlementIdentityFields {
		if field == "claim_fence" {
			if fenceOf(reserve) != fenceOf(request) {
				return field
			}
			continue
		}
		stored, storedPresent := reserve[field]
		sent, sentPresent := request[field]
		if storedPresent != sentPresent || (storedPresent && stored != sent) {
			return field
		}
	}
	return ""
}

func isSourceMismatch(err error) bool {
	remote, ok := err.(*Error)
	return ok && remote.Status == http.StatusConflict && remote.Code == "billing_source_mismatch"
}

func TestFakeControlPlaneReplaysCapturedClaimProof(t *testing.T) {
	cases := []struct {
		name  string
		scope usage.Scope
	}{
		{
			name: "turn scope",
			scope: usage.Scope{
				ProjectID: "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV", APIKeyID: "key_01ARZ3NDEKTSV4RRFFQ69G5FAV",
				WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV", ChatID: "cht_01ARZ3NDEKTSV4RRFFQ69G5FAV",
				OriginType: "turn", OriginID: "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV",
				ClaimToken: "claim_01ARZ3NDEKTSV4RRFFQ69G5FAV", ClaimFence: 3,
			},
		},
		{
			name: "wiki operation scope",
			scope: usage.Scope{
				ProjectID: "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV", APIKeyID: "key_01ARZ3NDEKTSV4RRFFQ69G5FAV",
				WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV",
				OriginType:  "wiki_operation", OriginID: "wiop_01ARZ3NDEKTSV4RRFFQ69G5FAV",
				ClaimToken: "claim_01ARZ3NDEKTSV4RRFFQ69G5FAV", ClaimFence: 2,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeControlPlane(t)
			ledger, err := NewLedger(Config{ControlPlaneURL: fake.server.URL, ServiceSecret: testSecret}, true)
			if err != nil {
				t.Fatalf("ledger: %v", err)
			}
			intent := usage.Intent{ID: "ainv_01ARZ3NDEKTSV4RRFFQ69G5FAV", OwnerToken: "owner_test", Scope: tc.scope}
			reservation, err := ledger.Reserve(context.Background(), intent, "chat")
			if err != nil {
				t.Fatalf("reserve: %v", err)
			}
			if fake.reserveBody["claim_token"] != tc.scope.ClaimToken || fenceOf(fake.reserveBody) != tc.scope.ClaimFence {
				t.Fatalf("reserve claim proof = %v/%v, want %s/%d", fake.reserveBody["claim_token"], fake.reserveBody["claim_fence"], tc.scope.ClaimToken, tc.scope.ClaimFence)
			}
			settlement, _, err := ledger.Settle(context.Background(), intent, reservation.ReservationID)
			if err != nil || settlement.Status != "settled" {
				t.Fatalf("settle = %+v, %v", settlement, err)
			}
			if err := ledger.Release(context.Background(), intent, reservation.ReservationID); err != nil {
				t.Fatalf("release: %v", err)
			}
			if fake.lastSettleBody["claim_token"] != tc.scope.ClaimToken || fenceOf(fake.lastSettleBody) != tc.scope.ClaimFence {
				t.Fatalf("settle claim proof = %v/%v, want the captured reserve pair", fake.lastSettleBody["claim_token"], fenceOf(fake.lastSettleBody))
			}
			if fake.lastReleaseBody["claim_token"] != tc.scope.ClaimToken || fenceOf(fake.lastReleaseBody) != tc.scope.ClaimFence {
				t.Fatalf("release claim proof = %v/%v, want the captured reserve pair", fake.lastReleaseBody["claim_token"], fenceOf(fake.lastReleaseBody))
			}
			stripped := intent
			stripped.Scope.ClaimToken, stripped.Scope.ClaimFence = "", 0
			retokened := intent
			retokened.Scope.ClaimToken = "claim_01ARZ3NDEKTSV4RRFFQ69G5FAW"
			refenced := intent
			refenced.Scope.ClaimFence = intent.Scope.ClaimFence + 1
			variants := []struct {
				name   string
				intent usage.Intent
				run    func(context.Context, usage.Intent) error
			}{
				{name: "settle missing claim", intent: stripped, run: func(ctx context.Context, intent usage.Intent) error {
					_, _, err := ledger.Settle(ctx, intent, reservation.ReservationID)
					return err
				}},
				{name: "release missing claim", intent: stripped, run: func(ctx context.Context, intent usage.Intent) error {
					return ledger.Release(ctx, intent, reservation.ReservationID)
				}},
				{name: "settle changed token", intent: retokened, run: func(ctx context.Context, intent usage.Intent) error {
					_, _, err := ledger.Settle(ctx, intent, reservation.ReservationID)
					return err
				}},
				{name: "release changed token", intent: retokened, run: func(ctx context.Context, intent usage.Intent) error {
					return ledger.Release(ctx, intent, reservation.ReservationID)
				}},
				{name: "settle changed fence", intent: refenced, run: func(ctx context.Context, intent usage.Intent) error {
					_, _, err := ledger.Settle(ctx, intent, reservation.ReservationID)
					return err
				}},
				{name: "release changed fence", intent: refenced, run: func(ctx context.Context, intent usage.Intent) error {
					return ledger.Release(ctx, intent, reservation.ReservationID)
				}},
			}
			for _, variant := range variants {
				if err := variant.run(context.Background(), variant.intent); !isSourceMismatch(err) {
					t.Fatalf("%s error = %v, want 409 billing_source_mismatch", variant.name, err)
				}
			}
		})
	}
}

func TestFakeControlPlaneLegacyClaimlessScopeSettles(t *testing.T) {
	fake := newFakeControlPlane(t)
	ledger, err := NewLedger(Config{ControlPlaneURL: fake.server.URL, ServiceSecret: testSecret}, true)
	if err != nil {
		t.Fatalf("ledger: %v", err)
	}
	intent := usage.Intent{
		ID: "ainv_01ARZ3NDEKTSV4RRFFQ69G5FAV", OwnerToken: "owner_test",
		Scope: usage.Scope{
			ProjectID: "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV", APIKeyID: "key_01ARZ3NDEKTSV4RRFFQ69G5FAV",
			WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV", ChatID: "cht_01ARZ3NDEKTSV4RRFFQ69G5FAV",
			OriginType: "turn", OriginID: "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		},
	}
	reservation, err := ledger.Reserve(context.Background(), intent, "chat")
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	if _, hasToken := fake.reserveBody["claim_token"]; hasToken {
		t.Fatal("claimless reserve carried a claim token")
	}
	if _, hasFence := fake.reserveBody["claim_fence"]; hasFence {
		t.Fatal("claimless reserve carried a claim fence")
	}
	settlement, _, err := ledger.Settle(context.Background(), intent, reservation.ReservationID)
	if err != nil || settlement.Status != "settled" {
		t.Fatalf("settle = %+v, %v", settlement, err)
	}
	if err := ledger.Release(context.Background(), intent, reservation.ReservationID); err != nil {
		t.Fatalf("release: %v", err)
	}
	for _, body := range []map[string]any{fake.lastSettleBody, fake.lastReleaseBody} {
		if _, hasToken := body["claim_token"]; hasToken {
			t.Fatal("claimless settlement carried a claim token")
		}
		if _, hasFence := body["claim_fence"]; hasFence {
			t.Fatal("claimless settlement carried a claim fence")
		}
	}
	claimed := intent
	claimed.Scope.ClaimToken, claimed.Scope.ClaimFence = "claim_01ARZ3NDEKTSV4RRFFQ69G5FAV", 1
	if _, _, err := ledger.Settle(context.Background(), claimed, reservation.ReservationID); !isSourceMismatch(err) {
		t.Fatalf("settle with injected claim error = %v, want 409 billing_source_mismatch", err)
	}
	if err := ledger.Release(context.Background(), claimed, reservation.ReservationID); !isSourceMismatch(err) {
		t.Fatalf("release with injected claim error = %v, want 409 billing_source_mismatch", err)
	}
}

func TestFakeControlPlaneRejectsUnsignedSettlement(t *testing.T) {
	fake := newFakeControlPlane(t)
	ledger, err := NewLedger(Config{ControlPlaneURL: fake.server.URL, ServiceSecret: testSecret}, true)
	if err != nil {
		t.Fatalf("ledger: %v", err)
	}
	intent := usage.Intent{
		ID: "ainv_01ARZ3NDEKTSV4RRFFQ69G5FAV", OwnerToken: "owner_test",
		Scope: usage.Scope{
			ProjectID: "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV", APIKeyID: "key_01ARZ3NDEKTSV4RRFFQ69G5FAV",
			WorkspaceID: "wsp_01ARZ3NDEKTSV4RRFFQ69G5FAV", ChatID: "cht_01ARZ3NDEKTSV4RRFFQ69G5FAV",
			OriginType: "turn", OriginID: "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV",
			ClaimToken: "claim_01ARZ3NDEKTSV4RRFFQ69G5FAV", ClaimFence: 3,
		},
	}
	reservation, err := ledger.Reserve(context.Background(), intent, "chat")
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	response, err := http.Post(fake.server.URL+"/internal/v1/billing/reservations/"+reservation.ReservationID+"/settle", "application/json", strings.NewReader(`{"invocation_id":"ainv_01ARZ3NDEKTSV4RRFFQ69G5FAV"}`))
	if err != nil {
		t.Fatalf("unsigned settle request: %v", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unsigned settle status = %d, want 401", response.StatusCode)
	}
	if fake.lastSettleBody != nil {
		t.Fatal("unsigned settlement captured by the fake control plane")
	}
}

func loadBillingServicePayloadsContract(t *testing.T) map[string]any {
	t.Helper()
	for _, candidate := range []string{
		"../../../../packages/contracts/billing-service-payloads.json",
		"/packages/contracts/billing-service-payloads.json",
	} {
		data, err := os.ReadFile(candidate)
		if err != nil {
			continue
		}
		var document map[string]any
		if err := json.Unmarshal(data, &document); err != nil {
			t.Fatalf("billing service payloads contract decode: %v", err)
		}
		return document
	}
	t.Fatal("billing service payloads contract missing: packages/contracts/billing-service-payloads.json must exist")
	return nil
}

func contractShapeFields(t *testing.T, name string, definition map[string]any) []string {
	t.Helper()
	list, ok := definition["fields"].([]any)
	if !ok || len(list) == 0 {
		t.Fatalf("%s shape missing a nonempty fields list", name)
	}
	fields := make([]string, 0, len(list))
	for _, field := range list {
		text, ok := field.(string)
		if !ok || text == "" {
			t.Fatalf("%s shape contains a non-string field name", name)
		}
		fields = append(fields, text)
	}
	return fields
}

func contractShapeExample(t *testing.T, name string, definition map[string]any) map[string]any {
	t.Helper()
	example, ok := definition["example"].(map[string]any)
	if !ok {
		t.Fatalf("%s shape missing an example object", name)
	}
	return example
}

func TestBillingServicePayloadsContractShapes(t *testing.T) {
	document := loadBillingServicePayloadsContract(t)
	shapes, ok := document["shapes"].(map[string]any)
	if !ok {
		t.Fatal("contract missing the shapes object")
	}
	definitions := map[string]map[string]any{}
	for _, name := range []string{"Reserve", "Settle", "Release"} {
		definition, ok := shapes[name].(map[string]any)
		if !ok {
			t.Fatalf("contract missing the %s shape", name)
		}
		definitions[name] = definition
	}
	identity := []string{"invocation_id", "owner_token", "project_id", "api_key_id", "workspace_id", "origin_type", "origin_id"}
	for _, name := range []string{"Reserve", "Settle", "Release"} {
		fields := contractShapeFields(t, name, definitions[name])
		sorted := slices.Clone(fields)
		slices.Sort(sorted)
		if !slices.Equal(fields, sorted) {
			t.Fatalf("%s fields %v are not sorted and unique", name, fields)
		}
		for _, field := range identity {
			if !slices.Contains(fields, field) {
				t.Fatalf("%s fields missing identity field %s", name, field)
			}
		}
		if !slices.Contains(fields, "claim_token") || !slices.Contains(fields, "claim_fence") {
			t.Fatalf("%s fields missing the optional claim pair", name)
		}
		example := contractShapeExample(t, name, definitions[name])
		if !slices.Equal(slices.Sorted(maps.Keys(example)), slices.Sorted(maps.Keys(mapOfFields(fields)))) {
			t.Fatalf("%s example keys %v do not match the declared fields %v", name, slices.Sorted(maps.Keys(example)), fields)
		}
		if example["claim_token"] != "unit_test" || example["owner_token"] != "owner_test" {
			t.Fatalf("%s example claim token or owner token is not the obvious synthetic marker", name)
		}
		if fenceOf(example) < 1 {
			t.Fatalf("%s example claim fence is missing or below the minimum of 1", name)
		}
		for _, field := range []string{"invocation_id", "project_id", "api_key_id", "workspace_id", "chat_id", "origin_id"} {
			if id, _ := example[field].(string); !ValidExternalID(id) {
				t.Fatalf("%s example %s = %q is not a synthetic external id", name, field, id)
			}
		}
	}
	settleFields := contractShapeFields(t, "Settle", definitions["Settle"])
	releaseFields := contractShapeFields(t, "Release", definitions["Release"])
	if !slices.Equal(settleFields, releaseFields) {
		t.Fatal("settle and release shapes diverge")
	}
	for _, field := range []string{"purpose", "operation", "observation_id"} {
		if slices.Contains(settleFields, field) {
			t.Fatalf("settle shape carries the unapproved request key %s", field)
		}
	}
	reserveFields := contractShapeFields(t, "Reserve", definitions["Reserve"])
	if !slices.Contains(reserveFields, "purpose") {
		t.Fatal("reserve shape missing purpose")
	}
	extensions, ok := definitions["Reserve"]["go_wire_extensions"].([]any)
	if !ok || len(extensions) != 1 || extensions[0] != "operation" {
		t.Fatal("reserve shape must document operation as the single Go wire extension")
	}
}

func mapOfFields(fields []string) map[string]any {
	out := make(map[string]any, len(fields))
	for _, field := range fields {
		out[field] = nil
	}
	return out
}

func assertWirePayload(t *testing.T, name string, example map[string]any, wire map[string]any, extra ...string) {
	t.Helper()
	expected := append(slices.Sorted(maps.Keys(example)), extra...)
	slices.Sort(expected)
	wireKeys := slices.Sorted(maps.Keys(wire))
	if !slices.Equal(expected, wireKeys) {
		t.Fatalf("%s wire keys %v, want contract fields %v with extensions %v", name, wireKeys, slices.Sorted(maps.Keys(example)), extra)
	}
	for key, want := range example {
		if !reflect.DeepEqual(wire[key], want) {
			t.Fatalf("%s wire %s = %#v, want the contract example %#v", name, key, wire[key], want)
		}
	}
}

func TestBillingServicePayloadsContractMatchesWire(t *testing.T) {
	document := loadBillingServicePayloadsContract(t)
	shapes := document["shapes"].(map[string]any)
	examples := map[string]map[string]any{}
	for _, name := range []string{"Reserve", "Settle", "Release"} {
		definition, ok := shapes[name].(map[string]any)
		if !ok {
			t.Fatalf("contract missing the %s shape", name)
		}
		examples[name] = contractShapeExample(t, name, definition)
	}
	reserve := examples["Reserve"]
	fake := newFakeControlPlane(t)
	ledger, err := NewLedger(Config{ControlPlaneURL: fake.server.URL, ServiceSecret: testSecret}, true)
	if err != nil {
		t.Fatalf("ledger: %v", err)
	}
	intent := usage.Intent{
		ID: reserve["invocation_id"].(string), OwnerToken: reserve["owner_token"].(string),
		Scope: usage.Scope{
			ProjectID: reserve["project_id"].(string), APIKeyID: reserve["api_key_id"].(string),
			WorkspaceID: reserve["workspace_id"].(string), ChatID: reserve["chat_id"].(string),
			OriginType: reserve["origin_type"].(string), OriginID: reserve["origin_id"].(string),
			ClaimToken: reserve["claim_token"].(string), ClaimFence: int64(reserve["claim_fence"].(float64)),
			Purpose: reserve["purpose"].(string),
		},
	}
	reservation, err := ledger.Reserve(context.Background(), intent, "chat")
	if err != nil {
		t.Fatalf("reserve: %v", err)
	}
	assertWirePayload(t, "reserve", reserve, fake.reserveBody, "operation")
	settlement, _, err := ledger.Settle(context.Background(), intent, reservation.ReservationID)
	if err != nil || settlement.Status != "settled" {
		t.Fatalf("settle = %+v, %v", settlement, err)
	}
	assertWirePayload(t, "settle", examples["Settle"], fake.lastSettleBody)
	if err := ledger.Release(context.Background(), intent, reservation.ReservationID); err != nil {
		t.Fatalf("release: %v", err)
	}
	assertWirePayload(t, "release", examples["Release"], fake.lastReleaseBody)
}
