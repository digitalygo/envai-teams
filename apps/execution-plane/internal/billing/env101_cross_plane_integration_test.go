package billing_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/decisions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/jackc/pgx/v5/pgxpool"
)

type env101Models struct {
	Fallback       string `json:"fallback"`
	Median         string `json:"median"`
	Priced         string `json:"priced"`
	Unknown        string `json:"unknown"`
	MaxTokens      int    `json:"max_tokens"`
	FallbackAmount string `json:"fallback_amount"`
	MedianAmount   string `json:"median_amount"`
	PricedAmount   string `json:"priced_amount"`
	UnknownAmount  string `json:"unknown_amount"`
}

type env101Tenant struct {
	CompanyID       string `json:"company_id"`
	ProjectID       string `json:"project_id"`
	APIKeyID        string `json:"api_key_id"`
	WorkspaceID     string `json:"workspace_id"`
	TeamID          string `json:"team_id"`
	ChatID          string `json:"chat_id"`
	TurnID          string `json:"turn_id"`
	TurnClaimToken  string `json:"turn_claim_token"`
	TurnFence       int64  `json:"turn_fence"`
	WikiOperationID string `json:"wiki_operation_id"`
	WikiClaimToken  string `json:"wiki_claim_token"`
	WikiFence       int64  `json:"wiki_fence"`
}

type env101FixtureState struct {
	Models  env101Models            `json:"models"`
	Tenants map[string]env101Tenant `json:"tenants"`
}

type env101DecisionCapture struct {
	Model             string
	Only              []string
	MaxPrice          json.RawMessage
	RequireParameters *bool
	Body              map[string]any
}

type env101Provider struct {
	server   *httptest.Server
	models   env101Models
	calls    atomic.Int64
	mu       sync.Mutex
	captured []env101DecisionCapture
}

func env101NewProvider(models env101Models) *env101Provider {
	provider := &env101Provider{models: models}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/alpha/decisions", provider.handle)
	provider.server = httptest.NewServer(mux)
	return provider
}

func (p *env101Provider) endpoint() string {
	return p.server.URL + "/api/alpha/decisions"
}

func (p *env101Provider) close() {
	p.server.Close()
}

func (p *env101Provider) callsNow() int64 {
	return p.calls.Load()
}

func (p *env101Provider) last() env101DecisionCapture {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.captured) == 0 {
		return env101DecisionCapture{}
	}
	return p.captured[len(p.captured)-1]
}

func (p *env101Provider) handle(w http.ResponseWriter, r *http.Request) {
	p.calls.Add(1)
	if r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer env101-synthetic-key" {
		http.Error(w, "invalid synthetic provider request", http.StatusUnauthorized)
		return
	}
	var body bytes.Buffer
	if _, err := body.ReadFrom(r.Body); err != nil {
		http.Error(w, "invalid synthetic provider payload", http.StatusBadRequest)
		return
	}
	raw := body.Bytes()
	var request struct {
		Model     string `json:"model"`
		Questions map[string]struct {
			Type     string            `json:"type"`
			Criteria map[string]string `json:"criteria"`
		} `json:"questions"`
		Provider struct {
			Only              []string        `json:"only"`
			MaxPrice          json.RawMessage `json:"max_price"`
			RequireParameters *bool           `json:"require_parameters"`
		} `json:"provider"`
	}
	if err := json.NewDecoder(bytes.NewReader(raw)).Decode(&request); err != nil || request.Model == "" {
		http.Error(w, "invalid synthetic provider payload", http.StatusBadRequest)
		return
	}
	var requestBody map[string]any
	if err := json.Unmarshal(raw, &requestBody); err != nil {
		http.Error(w, "invalid synthetic provider payload", http.StatusBadRequest)
		return
	}
	p.mu.Lock()
	p.captured = append(p.captured, env101DecisionCapture{
		Model:             request.Model,
		Only:              append([]string(nil), request.Provider.Only...),
		MaxPrice:          append(json.RawMessage(nil), request.Provider.MaxPrice...),
		RequireParameters: request.Provider.RequireParameters,
		Body:              requestBody,
	})
	p.mu.Unlock()
	answers := map[string]any{}
	for name, question := range request.Questions {
		if question.Type == "noul" {
			answers[name] = map[string]any{"type": "noul", "noul": 1}
			continue
		}
		keys := make([]string, 0, len(question.Criteria))
		for key := range question.Criteria {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		choice := ""
		if len(keys) > 0 {
			choice = keys[0]
		}
		probabilities := map[string]float64{}
		for _, key := range keys {
			probabilities[key] = 0
		}
		probabilities[choice] = 1
		answers[name] = map[string]any{"type": "choice", "choice": choice, "probabilities": probabilities}
	}
	usagePayload := map[string]any{"input_tokens": 1, "output_tokens": 1}
	if cost, ok := p.cost(request.Model); ok {
		usagePayload["cost"] = json.Number(cost)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id":      fmt.Sprintf("decision-%d", p.calls.Load()),
		"model":   request.Model,
		"answers": answers,
		"usage":   usagePayload,
	})
}

var env101AutomaticTokenBoundKeys = map[string]bool{
	"max_tokens":            true,
	"max_completion_tokens": true,
	"max_output_tokens":     true,
	"maxtokens":             true,
	"maxcompletiontokens":   true,
	"maxoutputtokens":       true,
}

func env101AssertNoAutomaticTokenBounds(t *testing.T, wire map[string]any) {
	t.Helper()
	env101AssertNoAutomaticTokenBoundsInValue(t, wire, "request")
	provider, ok := wire["provider"].(map[string]any)
	if !ok {
		return
	}
	if _, ok := provider["options"]; ok {
		t.Fatalf("provider.options must be absent: %v", provider["options"])
	}
}

func env101AssertNoAutomaticTokenBoundsInValue(t *testing.T, value any, path string) {
	t.Helper()
	switch typed := value.(type) {
	case map[string]any:
		for key, nested := range typed {
			if env101AutomaticTokenBoundKeys[strings.ToLower(key)] {
				t.Fatalf("automatic token bound %s.%s = %v", path, key, nested)
			}
			env101AssertNoAutomaticTokenBoundsInValue(t, nested, path+"."+key)
		}
	case []any:
		for index, nested := range typed {
			env101AssertNoAutomaticTokenBoundsInValue(t, nested, fmt.Sprintf("%s[%d]", path, index))
		}
	}
}

func (p *env101Provider) cost(model string) (string, bool) {
	switch model {
	case p.models.Fallback:
		return "0.05", true
	case p.models.Median:
		return "0.25", true
	case p.models.Priced:
		return "0.0005", true
	default:
		return "", false
	}
}

type env101ExpiryRecorder struct {
	inner *usage.PGRecorder
	pool  *pgxpool.Pool
}

func (r *env101ExpiryRecorder) Begin(ctx context.Context, intent usage.Intent) error {
	if err := r.inner.Begin(ctx, intent); err != nil {
		return err
	}
	_, err := r.pool.Exec(ctx, `UPDATE ai_invocations SET lease_expires_at=clock_timestamp()-interval '1 second' WHERE id=$1`, intent.ID)
	return err
}

func (r *env101ExpiryRecorder) Finish(ctx context.Context, intent usage.Intent, observation usage.Observation) error {
	return r.inner.Finish(ctx, intent, observation)
}

type env101TamperLedger struct {
	inner  *billing.Ledger
	mutate func(*usage.Intent, *string)
}

func (l *env101TamperLedger) Enabled() bool {
	return l.inner.Enabled()
}

func (l *env101TamperLedger) Reserve(ctx context.Context, intent usage.Intent, operation string) (billing.Reservation, error) {
	l.mutate(&intent, &operation)
	return l.inner.Reserve(ctx, intent, operation)
}

func (l *env101TamperLedger) Settle(ctx context.Context, intent usage.Intent, reservationID string) (billing.Settlement, []billing.Notice, error) {
	return l.inner.Settle(ctx, intent, reservationID)
}

func (l *env101TamperLedger) Release(ctx context.Context, intent usage.Intent, reservationID string) error {
	return l.inner.Release(ctx, intent, reservationID)
}

type env101ReservationRow struct {
	ID            string
	Status        string
	MaxAmount     string
	SettledAmount string
	InvocationID  string
	SourceID      string
	OriginType    string
	OriginID      string
	ChatID        string
	ClaimToken    string
	OwnerToken    string
	Fence         int64
}

type env101InvocationRow struct {
	ID             string
	Phase          string
	Purpose        string
	Status         string
	ErrorCode      string
	OwnerToken     string
	ProjectID      string
	APIKeyID       string
	WorkspaceID    string
	OriginType     string
	OriginID       string
	RequestedModel string
}

func env101LoadState(t *testing.T) env101FixtureState {
	t.Helper()
	if os.Getenv("ENV101_BILLING_CROSSPLANE") != "1" {
		t.Skip("ENV101_BILLING_CROSSPLANE requires the private cross-plane harness")
	}
	path := os.Getenv("ENV101_BILLING_FIXTURE_STATE")
	if path == "" {
		t.Fatal("ENV101_BILLING_FIXTURE_STATE is required")
	}
	encoded, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var state env101FixtureState
	if err := json.Unmarshal(encoded, &state); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"classification", "reclassification", "turn", "unknown", "release", "duplicate", "replay", "invalid", "other"} {
		if state.Tenants[name].ProjectID == "" {
			t.Fatalf("fixture tenant %s is missing", name)
		}
	}
	if state.Models.Fallback == "" || state.Models.Median == "" || state.Models.Priced == "" || state.Models.Unknown == "" || state.Models.MaxTokens <= 0 {
		t.Fatal("fixture models are incomplete")
	}
	return state
}

func env101ValidateControlPlaneURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || parsed == nil {
		return errors.New("invalid control-plane URL")
	}
	if parsed.Scheme != "http" || parsed.Hostname() == "" || parsed.Port() == "" || parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return errors.New("control-plane URL must be an internal HTTP origin with a port")
	}
	if env101LoopbackHost(parsed.Hostname()) {
		return errors.New("control-plane URL must not target loopback")
	}
	return nil
}

func env101ValidateDatabaseTarget(raw string) error {
	config, err := pgxpool.ParseConfig(raw)
	if err != nil {
		return err
	}
	if config.ConnConfig.Database != "testing" {
		return fmt.Errorf("database %q is not the exact disposable database", config.ConnConfig.Database)
	}
	if config.ConnConfig.Host != "pgsql" {
		return fmt.Errorf("database host %q is not the exact internal host", config.ConnConfig.Host)
	}
	if env101LoopbackHost(config.ConnConfig.Host) {
		return errors.New("database host must not be loopback")
	}
	return nil
}

func env101LoopbackHost(host string) bool {
	normalized := strings.ToLower(strings.Trim(host, "[]"))
	return normalized == "localhost" || normalized == "::1" || normalized == "0.0.0.0" || strings.HasPrefix(normalized, "127.")
}

func env101SameAmount(left, right string) bool {
	leftValue, leftOK := new(big.Rat).SetString(left)
	rightValue, rightOK := new(big.Rat).SetString(right)
	return leftOK && rightOK && leftValue.Cmp(rightValue) == 0
}

func env101WikiScope(tenant env101Tenant, purpose string) usage.Scope {
	return usage.Scope{
		ProjectID:   tenant.ProjectID,
		APIKeyID:    tenant.APIKeyID,
		WorkspaceID: tenant.WorkspaceID,
		OriginType:  "wiki_operation",
		OriginID:    tenant.WikiOperationID,
		Phase:       "inbox",
		Purpose:     purpose,
		ClaimToken:  tenant.WikiClaimToken,
		ClaimFence:  tenant.WikiFence,
	}
}

func env101TurnScope(tenant env101Tenant, purpose string) usage.Scope {
	return usage.Scope{
		ProjectID:   tenant.ProjectID,
		APIKeyID:    tenant.APIKeyID,
		WorkspaceID: tenant.WorkspaceID,
		ChatID:      tenant.ChatID,
		OriginType:  "turn",
		OriginID:    tenant.TurnID,
		Purpose:     purpose,
		ClaimToken:  tenant.TurnClaimToken,
		ClaimFence:  tenant.TurnFence,
	}
}

func env101RunDecision(ctx context.Context, ledger decisions.BillingLedger, recorder usage.Recorder, provider *env101Provider, scope usage.Scope, model string) (decisions.Response, error) {
	client := decisions.NewClient("env101-synthetic-key", provider.endpoint(), "env101-synthetic-account", model, recorder)
	client.Billing = ledger
	if client.Billing == nil || !client.Billing.Enabled() {
		return decisions.Response{}, errors.New("decisions client requires a wired and enabled billing ledger")
	}
	request := decisions.Request{
		State: map[string]any{"slice": "env101-billing-crossplane"},
		Questions: map[string]decisions.Question{
			"choice": {
				Type:         "choice",
				Instructions: "Select the synthetic option.",
				Criteria:     map[string]string{"a": "Synthetic option A.", "b": "Synthetic option B."},
			},
		},
	}
	return client.Decide(usage.WithScope(ctx, scope), request)
}

func env101Reservation(ctx context.Context, pool *pgxpool.Pool, sourceID string) (env101ReservationRow, error) {
	var row env101ReservationRow
	err := pool.QueryRow(ctx, `
		SELECT id, status, max_amount::text, COALESCE(settled_amount::text, ''), invocation_id, source_id,
		       origin_type, origin_id, COALESCE(chat_id, ''), COALESCE(claim_token, ''), COALESCE(owner_token, ''), COALESCE(fence, 0)
		FROM billing_reservations
		WHERE source_kind = 'ai_invocation' AND source_id = $1
	`, sourceID).Scan(&row.ID, &row.Status, &row.MaxAmount, &row.SettledAmount, &row.InvocationID, &row.SourceID, &row.OriginType, &row.OriginID, &row.ChatID, &row.ClaimToken, &row.OwnerToken, &row.Fence)
	return row, err
}

func env101Invocation(ctx context.Context, pool *pgxpool.Pool, invocationID string) (env101InvocationRow, error) {
	var row env101InvocationRow
	err := pool.QueryRow(ctx, `
		SELECT id, COALESCE(phase, ''), purpose, status, COALESCE(error_code, ''), owner_token,
		       project_id, api_key_id, workspace_id, origin_type, origin_id, requested_model
		FROM ai_invocations
		WHERE id = $1
	`, invocationID).Scan(&row.ID, &row.Phase, &row.Purpose, &row.Status, &row.ErrorCode, &row.OwnerToken, &row.ProjectID, &row.APIKeyID, &row.WorkspaceID, &row.OriginType, &row.OriginID, &row.RequestedModel)
	return row, err
}

func env101Wallet(ctx context.Context, pool *pgxpool.Pool, companyID string) (string, string, error) {
	var balance, reserved string
	err := pool.QueryRow(ctx, `SELECT balance_amount::text, reserved_amount::text FROM billing_wallets WHERE company_id = $1`, companyID).Scan(&balance, &reserved)
	return balance, reserved, err
}

func env101ReservationCount(ctx context.Context, pool *pgxpool.Pool, projectID string) (int, error) {
	var count int
	err := pool.QueryRow(ctx, `SELECT count(*) FROM billing_reservations WHERE project_id = $1 AND source_kind = 'ai_invocation'`, projectID).Scan(&count)
	return count, err
}

func env101ReservationTotal(ctx context.Context, pool *pgxpool.Pool, projectIDs ...string) (int, error) {
	total := 0
	for _, projectID := range projectIDs {
		count, err := env101ReservationCount(ctx, pool, projectID)
		if err != nil {
			return 0, err
		}
		total += count
	}
	return total, nil
}

func env101ConsumptionCount(ctx context.Context, pool *pgxpool.Pool, reservationID string) (int, error) {
	var count int
	err := pool.QueryRow(ctx, `SELECT count(*) FROM billing_transactions WHERE reservation_id = $1 AND kind = 'consumption'`, reservationID).Scan(&count)
	return count, err
}

func env101Intent(ctx context.Context, pool *pgxpool.Pool, reservation env101ReservationRow) (usage.Intent, error) {
	invocation, err := env101Invocation(ctx, pool, reservation.InvocationID)
	if err != nil {
		return usage.Intent{}, err
	}
	return usage.Intent{
		ID:         invocation.ID,
		OwnerToken: invocation.OwnerToken,
		Scope: usage.Scope{
			ProjectID:   invocation.ProjectID,
			APIKeyID:    invocation.APIKeyID,
			WorkspaceID: invocation.WorkspaceID,
			ChatID:      reservation.ChatID,
			OriginType:  invocation.OriginType,
			OriginID:    invocation.OriginID,
			Phase:       invocation.Phase,
			Purpose:     invocation.Purpose,
			ClaimToken:  reservation.ClaimToken,
			ClaimFence:  reservation.Fence,
		},
	}, nil
}

func env101BillingCode(err error) string {
	var remote *billing.Error
	if errors.As(err, &remote) {
		return remote.Code
	}
	return ""
}

func env101ReservationRequest(intent usage.Intent, operation string) billing.ReservationRequest {
	return billing.ReservationRequest{
		InvocationID: intent.ID,
		OwnerToken:   intent.OwnerToken,
		ProjectID:    intent.Scope.ProjectID,
		APIKeyID:     intent.Scope.APIKeyID,
		WorkspaceID:  intent.Scope.WorkspaceID,
		ChatID:       intent.Scope.ChatID,
		OriginType:   intent.Scope.OriginType,
		OriginID:     intent.Scope.OriginID,
		ClaimToken:   intent.Scope.ClaimToken,
		ClaimFence:   intent.Scope.ClaimFence,
		Purpose:      intent.Scope.Purpose,
		Operation:    operation,
	}
}

func env101PostSigned(ctx context.Context, endpoint string, body []byte, headers http.Header) (int, []byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	for key, values := range headers {
		for _, value := range values {
			request.Header.Add(key, value)
		}
	}
	client := &http.Client{Timeout: 10 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = response.Body.Close() }()
	payload := new(bytes.Buffer)
	if _, err := payload.ReadFrom(response.Body); err != nil {
		return response.StatusCode, nil, err
	}
	return response.StatusCode, payload.Bytes(), nil
}

func env101ErrorCode(payload []byte) string {
	var envelope struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(payload, &envelope) != nil {
		return ""
	}
	return envelope.Error.Code
}

func TestEnv101BillingCrossPlane(t *testing.T) {
	state := env101LoadState(t)
	controlPlaneURL := os.Getenv("ENV101_BILLING_CONTROL_PLANE_URL")
	if err := env101ValidateControlPlaneURL(controlPlaneURL); err != nil {
		t.Fatal(err)
	}
	dsn := os.Getenv("TEST_DATABASE_URL")
	if err := env101ValidateDatabaseTarget(dsn); err != nil {
		t.Fatal(err)
	}
	secret := os.Getenv("ENVAI_BILLING_SERVICE_SECRET")
	if len(secret) < 32 {
		t.Fatal("ENVAI_BILLING_SERVICE_SECRET is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 240*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var resolvedDatabase string
	if err := pool.QueryRow(ctx, "SELECT current_database()").Scan(&resolvedDatabase); err != nil {
		t.Fatal(err)
	}
	if resolvedDatabase != "testing" {
		t.Fatalf("resolved database %q is not the exact disposable database", resolvedDatabase)
	}
	provider := env101NewProvider(state.Models)
	defer provider.close()
	ledger, err := billing.NewLedger(billing.Config{ControlPlaneURL: controlPlaneURL, ServiceSecret: secret}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !ledger.Enabled() {
		t.Fatal("cross-plane harness requires an enabled billing ledger")
	}
	recorder := &usage.PGRecorder{DB: pool}

	t.Run("inbox phase precedence classification", func(t *testing.T) {
		tenant := state.Tenants["classification"]
		before := provider.callsNow()
		response, err := env101RunDecision(ctx, ledger, recorder, provider, env101WikiScope(tenant, "classification"), state.Models.Fallback)
		if err != nil {
			t.Fatal(err)
		}
		if response.InvocationID == "" {
			t.Fatal("classification response did not carry an invocation id")
		}
		reservation, err := env101Reservation(ctx, pool, response.InvocationID)
		if err != nil {
			t.Fatal(err)
		}
		invocation, err := env101Invocation(ctx, pool, reservation.InvocationID)
		if err != nil {
			t.Fatal(err)
		}
		if invocation.Phase != "inbox" || invocation.Purpose != "classification" {
			t.Fatalf("invocation phase/purpose = %s/%s", invocation.Phase, invocation.Purpose)
		}
		if reservation.Status != "settled" || !env101SameAmount(reservation.MaxAmount, state.Models.FallbackAmount) {
			t.Fatalf("reservation = %+v", reservation)
		}
		if reservation.ClaimToken != tenant.WikiClaimToken || reservation.Fence != tenant.WikiFence || reservation.OriginType != "wiki_operation" {
			t.Fatalf("reservation source/claim = %+v", reservation)
		}
		balance, reserved, err := env101Wallet(ctx, pool, tenant.CompanyID)
		if err != nil {
			t.Fatal(err)
		}
		if !env101SameAmount(balance, "99.95") || !env101SameAmount(reserved, "0") {
			t.Fatalf("wallet after classification = %s/%s", balance, reserved)
		}
		capture := provider.last()
		if len(capture.MaxPrice) != 0 {
			t.Fatalf("fallback quote leaked max_price: %s", string(capture.MaxPrice))
		}
		if capture.RequireParameters == nil || !*capture.RequireParameters {
			t.Fatal("provider require_parameters was not preserved")
		}
		env101AssertNoAutomaticTokenBounds(t, capture.Body)
		if provider.callsNow() != before+1 {
			t.Fatalf("provider calls = %d, want %d", provider.callsNow(), before+1)
		}
	})

	t.Run("reclassification uses seeded median and settles actual cost once", func(t *testing.T) {
		tenant := state.Tenants["reclassification"]
		before := provider.callsNow()
		response, err := env101RunDecision(ctx, ledger, recorder, provider, env101WikiScope(tenant, "reclassification"), state.Models.Median)
		if err != nil {
			t.Fatal(err)
		}
		reservation, err := env101Reservation(ctx, pool, response.InvocationID)
		if err != nil {
			t.Fatal(err)
		}
		invocation, err := env101Invocation(ctx, pool, reservation.InvocationID)
		if err != nil {
			t.Fatal(err)
		}
		if invocation.Phase != "inbox" || invocation.Purpose != "reclassification" {
			t.Fatalf("invocation phase/purpose = %s/%s", invocation.Phase, invocation.Purpose)
		}
		if reservation.Status != "settled" || !env101SameAmount(reservation.MaxAmount, state.Models.MedianAmount) || !env101SameAmount(reservation.SettledAmount, "0.25") {
			t.Fatalf("reservation = %+v", reservation)
		}
		balance, reserved, err := env101Wallet(ctx, pool, tenant.CompanyID)
		if err != nil {
			t.Fatal(err)
		}
		if !env101SameAmount(balance, "99.75") || !env101SameAmount(reserved, "0") {
			t.Fatalf("wallet after median settlement = %s/%s", balance, reserved)
		}
		intent, err := env101Intent(ctx, pool, reservation)
		if err != nil {
			t.Fatal(err)
		}
		for attempt := 0; attempt < 2; attempt++ {
			settlement, _, err := ledger.Settle(ctx, intent, reservation.ID)
			if err != nil {
				t.Fatal(err)
			}
			if settlement.Status != "settled" {
				t.Fatalf("replayed settlement status = %s", settlement.Status)
			}
		}
		balanceAfter, reservedAfter, err := env101Wallet(ctx, pool, tenant.CompanyID)
		if err != nil {
			t.Fatal(err)
		}
		if !env101SameAmount(balance, balanceAfter) || !env101SameAmount(reserved, reservedAfter) {
			t.Fatalf("duplicate settlement changed wallet to %s/%s", balanceAfter, reservedAfter)
		}
		consumption, err := env101ConsumptionCount(ctx, pool, reservation.ID)
		if err != nil {
			t.Fatal(err)
		}
		if consumption != 1 {
			t.Fatalf("consumption transactions = %d, want exactly one", consumption)
		}
		capture := provider.last()
		if len(capture.MaxPrice) != 0 {
			t.Fatalf("median quote leaked max_price: %s", string(capture.MaxPrice))
		}
		env101AssertNoAutomaticTokenBounds(t, capture.Body)
		if provider.callsNow() != before+1 {
			t.Fatalf("provider calls = %d, want %d", provider.callsNow(), before+1)
		}
	})

	t.Run("turn category query keeps catalog rates", func(t *testing.T) {
		tenant := state.Tenants["turn"]
		before := provider.callsNow()
		response, err := env101RunDecision(ctx, ledger, recorder, provider, env101TurnScope(tenant, "category_query"), state.Models.Priced)
		if err != nil {
			t.Fatal(err)
		}
		reservation, err := env101Reservation(ctx, pool, response.InvocationID)
		if err != nil {
			t.Fatal(err)
		}
		invocation, err := env101Invocation(ctx, pool, reservation.InvocationID)
		if err != nil {
			t.Fatal(err)
		}
		if invocation.Phase != "" || invocation.Purpose != "category_query" {
			t.Fatalf("invocation phase/purpose = %q/%s", invocation.Phase, invocation.Purpose)
		}
		if reservation.Status != "settled" || !env101SameAmount(reservation.MaxAmount, state.Models.PricedAmount) || !env101SameAmount(reservation.SettledAmount, "0.0005") {
			t.Fatalf("reservation = %+v", reservation)
		}
		if reservation.OriginType != "turn" || reservation.ChatID != tenant.ChatID || reservation.ClaimToken != tenant.TurnClaimToken || reservation.Fence != tenant.TurnFence {
			t.Fatalf("turn reservation source/claim = %+v", reservation)
		}
		capture := provider.last()
		if len(capture.MaxPrice) == 0 || string(capture.MaxPrice) == "null" {
			t.Fatal("priced quote did not carry max_price")
		}
		env101AssertNoAutomaticTokenBounds(t, capture.Body)
		if provider.callsNow() != before+1 {
			t.Fatalf("provider calls = %d, want %d", provider.callsNow(), before+1)
		}
	})

	t.Run("wrong tenant owner fence operation and stale lease do not hold or call", func(t *testing.T) {
		tenant := state.Tenants["invalid"]
		other := state.Tenants["other"]
		cases := []struct {
			name        string
			mutate      func(*usage.Intent, *string)
			recorderFor func() usage.Recorder
			wantCode    string
		}{
			{
				name: "wrong tenant",
				mutate: func(intent *usage.Intent, _ *string) {
					intent.Scope.ProjectID = other.ProjectID
					intent.Scope.APIKeyID = other.APIKeyID
				},
				recorderFor: func() usage.Recorder { return recorder },
				wantCode:    "billing_source_mismatch",
			},
			{
				name: "wrong owner",
				mutate: func(intent *usage.Intent, _ *string) {
					intent.OwnerToken = "owner_env101_wrong"
				},
				recorderFor: func() usage.Recorder { return recorder },
				wantCode:    "billing_source_mismatch",
			},
			{
				name: "wrong fence",
				mutate: func(intent *usage.Intent, _ *string) {
					intent.Scope.ClaimFence++
				},
				recorderFor: func() usage.Recorder { return recorder },
				wantCode:    "billing_source_unbound",
			},
			{
				name: "literal purpose operation",
				mutate: func(_ *usage.Intent, operation *string) {
					*operation = "classification"
				},
				recorderFor: func() usage.Recorder { return recorder },
				wantCode:    "billing_source_mismatch",
			},
			{
				name: "literal decisions operation",
				mutate: func(_ *usage.Intent, operation *string) {
					*operation = "decisions"
				},
				recorderFor: func() usage.Recorder { return recorder },
				wantCode:    "billing_source_mismatch",
			},
			{
				name:   "stale lease",
				mutate: func(_ *usage.Intent, _ *string) {},
				recorderFor: func() usage.Recorder {
					return &env101ExpiryRecorder{inner: recorder, pool: pool}
				},
				wantCode: "billing_source_unbound",
			},
		}
		for _, testCase := range cases {
			t.Run(testCase.name, func(t *testing.T) {
				beforeCalls := provider.callsNow()
				beforeReservations, err := env101ReservationTotal(ctx, pool, tenant.ProjectID, other.ProjectID)
				if err != nil {
					t.Fatal(err)
				}
				var billingLedger decisions.BillingLedger = ledger
				if testCase.mutate != nil {
					billingLedger = &env101TamperLedger{inner: ledger, mutate: testCase.mutate}
				}
				_, err = env101RunDecision(ctx, billingLedger, testCase.recorderFor(), provider, env101WikiScope(tenant, "classification"), state.Models.Fallback)
				if err == nil {
					t.Fatal("invalid source claim was accepted")
				}
				if code := env101BillingCode(err); code != testCase.wantCode {
					t.Fatalf("error code = %q, want %q: %v", code, testCase.wantCode, err)
				}
				afterReservations, err := env101ReservationTotal(ctx, pool, tenant.ProjectID, other.ProjectID)
				if err != nil {
					t.Fatal(err)
				}
				if afterReservations != beforeReservations {
					t.Fatalf("invalid reserve created a hold: %d -> %d", beforeReservations, afterReservations)
				}
				if provider.callsNow() != beforeCalls {
					t.Fatalf("invalid reserve called the provider: %d -> %d", beforeCalls, provider.callsNow())
				}
			})
		}
	})

	t.Run("unknown cost retains hold", func(t *testing.T) {
		tenant := state.Tenants["unknown"]
		before := provider.callsNow()
		response, err := env101RunDecision(ctx, ledger, recorder, provider, env101WikiScope(tenant, "classification"), state.Models.Unknown)
		if err != nil {
			t.Fatal(err)
		}
		reservation, err := env101Reservation(ctx, pool, response.InvocationID)
		if err != nil {
			t.Fatal(err)
		}
		if reservation.Status != "unknown" || !env101SameAmount(reservation.MaxAmount, state.Models.UnknownAmount) || reservation.SettledAmount != "" {
			t.Fatalf("reservation = %+v", reservation)
		}
		balance, reserved, err := env101Wallet(ctx, pool, tenant.CompanyID)
		if err != nil {
			t.Fatal(err)
		}
		if !env101SameAmount(balance, "100") || !env101SameAmount(reserved, state.Models.UnknownAmount) {
			t.Fatalf("unknown cost wallet = %s/%s", balance, reserved)
		}
		consumption, err := env101ConsumptionCount(ctx, pool, reservation.ID)
		if err != nil {
			t.Fatal(err)
		}
		if consumption != 0 {
			t.Fatalf("unknown cost posted %d consumption transactions", consumption)
		}
		if provider.callsNow() != before+1 {
			t.Fatalf("provider calls = %d, want %d", provider.callsNow(), before+1)
		}
	})

	t.Run("no-call release is idempotent", func(t *testing.T) {
		tenant := state.Tenants["release"]
		scope := env101WikiScope(tenant, "classification")
		intent, err := env101PrepareWithScope(ctx, recorder, scope, state.Models.Priced)
		if err != nil {
			t.Fatal(err)
		}
		reservation, err := ledger.Reserve(ctx, intent, "inbox")
		if err != nil {
			t.Fatal(err)
		}
		if reservation.Status != "held" || !env101SameAmount(reservation.MaxAmount, state.Models.PricedAmount) {
			t.Fatalf("reservation = %+v", reservation)
		}
		if err := usage.Complete(ctx, recorder, intent, usage.NoCallObservation()); err != nil {
			t.Fatal(err)
		}
		for attempt := 0; attempt < 2; attempt++ {
			if err := ledger.Release(ctx, intent, reservation.ReservationID); err != nil {
				t.Fatal(err)
			}
		}
		row, err := env101Reservation(ctx, pool, intent.ID)
		if err != nil {
			t.Fatal(err)
		}
		if row.Status != "released" || reservation.ReservationID != row.ID {
			t.Fatalf("released reservation = %+v", row)
		}
		invocation, err := env101Invocation(ctx, pool, intent.ID)
		if err != nil {
			t.Fatal(err)
		}
		if invocation.Status != "cancelled" || invocation.ErrorCode != "provider_not_submitted" {
			t.Fatalf("no-call invocation = %+v", invocation)
		}
		balance, reserved, err := env101Wallet(ctx, pool, tenant.CompanyID)
		if err != nil {
			t.Fatal(err)
		}
		if !env101SameAmount(balance, "100") || !env101SameAmount(reserved, "0") {
			t.Fatalf("released wallet = %s/%s", balance, reserved)
		}
		consumption, err := env101ConsumptionCount(ctx, pool, reservation.ReservationID)
		if err != nil {
			t.Fatal(err)
		}
		if consumption != 0 {
			t.Fatalf("release posted %d consumption transactions", consumption)
		}
	})

	t.Run("duplicate reserve returns the same reservation", func(t *testing.T) {
		tenant := state.Tenants["duplicate"]
		scope := env101WikiScope(tenant, "classification")
		intent, err := env101PrepareWithScope(ctx, recorder, scope, state.Models.Priced)
		if err != nil {
			t.Fatal(err)
		}
		first, err := ledger.Reserve(ctx, intent, "inbox")
		if err != nil {
			t.Fatal(err)
		}
		second, err := ledger.Reserve(ctx, intent, "inbox")
		if err != nil {
			t.Fatal(err)
		}
		if first.ReservationID != second.ReservationID || first.MaxAmount != second.MaxAmount {
			t.Fatalf("duplicate reservation = %+v / %+v", first, second)
		}
		count, err := env101ReservationCount(ctx, pool, tenant.ProjectID)
		if err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("duplicate reserve persisted %d reservations", count)
		}
		_, reserved, err := env101Wallet(ctx, pool, tenant.CompanyID)
		if err != nil {
			t.Fatal(err)
		}
		if !env101SameAmount(reserved, state.Models.PricedAmount) {
			t.Fatalf("duplicate reserve reserved %s", reserved)
		}
		if err := usage.Complete(ctx, recorder, intent, usage.NoCallObservation()); err != nil {
			t.Fatal(err)
		}
		if err := ledger.Release(ctx, intent, first.ReservationID); err != nil {
			t.Fatal(err)
		}
		_, reservedAfter, err := env101Wallet(ctx, pool, tenant.CompanyID)
		if err != nil {
			t.Fatal(err)
		}
		if !env101SameAmount(reservedAfter, "0") {
			t.Fatalf("released duplicate reserve kept %s", reservedAfter)
		}
	})

	t.Run("stale signed replay is rejected", func(t *testing.T) {
		tenant := state.Tenants["replay"]
		scope := env101WikiScope(tenant, "classification")
		intent, err := env101PrepareWithScope(ctx, recorder, scope, state.Models.Priced)
		if err != nil {
			t.Fatal(err)
		}
		body, err := json.Marshal(env101ReservationRequest(intent, "inbox"))
		if err != nil {
			t.Fatal(err)
		}
		authenticator := billing.NewAuthenticator(secret)
		headers, err := authenticator.Headers(http.MethodPost, "/internal/v1/billing/reservations", body)
		if err != nil {
			t.Fatal(err)
		}
		endpoint := strings.TrimRight(controlPlaneURL, "/") + "/internal/v1/billing/reservations"
		status, payload, err := env101PostSigned(ctx, endpoint, body, headers)
		if err != nil {
			t.Fatal(err)
		}
		if status != http.StatusOK {
			t.Fatalf("first signed reservation status = %d: %s", status, payload)
		}
		status, payload, err = env101PostSigned(ctx, endpoint, body, headers)
		if err != nil {
			t.Fatal(err)
		}
		if status != http.StatusConflict || env101ErrorCode(payload) != "billing_internal_replay_detected" {
			t.Fatalf("replay status/code = %d/%s: %s", status, env101ErrorCode(payload), payload)
		}
		reservation, err := env101Reservation(ctx, pool, intent.ID)
		if err != nil {
			t.Fatal(err)
		}
		if reservation.Status != "held" || !env101SameAmount(reservation.MaxAmount, state.Models.PricedAmount) {
			t.Fatalf("replay reservation = %+v", reservation)
		}
		count, err := env101ReservationCount(ctx, pool, tenant.ProjectID)
		if err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("replay persisted %d reservations", count)
		}
		if err := usage.Complete(ctx, recorder, intent, usage.NoCallObservation()); err != nil {
			t.Fatal(err)
		}
		if err := ledger.Release(ctx, intent, reservation.ID); err != nil {
			t.Fatal(err)
		}
	})
}

func env101PrepareWithScope(ctx context.Context, recorder usage.Recorder, scope usage.Scope, model string) (usage.Intent, error) {
	scoped := usage.WithScope(ctx, scope)
	return usage.Prepare(scoped, recorder, "openrouter", "env101-synthetic-account", model, "")
}

func TestEnv101CrossPlaneGuards(t *testing.T) {
	urlCases := []struct {
		name string
		raw  string
		ok   bool
	}{
		{name: "valid internal URL", raw: "http://control-plane:8081", ok: true},
		{name: "loopback", raw: "http://127.0.0.1:8081"},
		{name: "https", raw: "https://control-plane:8081"},
		{name: "path", raw: "http://control-plane:8081/internal"},
		{name: "query", raw: "http://control-plane:8081?x=1"},
		{name: "userinfo", raw: "http://user@control-plane:8081"},
		{name: "missing port", raw: "http://control-plane"},
	}
	for _, testCase := range urlCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := env101ValidateControlPlaneURL(testCase.raw)
			if testCase.ok && err != nil {
				t.Fatal(err)
			}
			if !testCase.ok && err == nil {
				t.Fatal("invalid control-plane URL was accepted")
			}
		})
	}
	dbCases := []struct {
		name string
		raw  string
		ok   bool
	}{
		{name: "valid internal database", raw: "postgres://envai_test@pgsql:5432/testing?sslmode=disable", ok: true},
		{name: "wrong database", raw: "postgres://envai_test@pgsql:5432/laravel?sslmode=disable"},
		{name: "wrong host", raw: "postgres://envai_test@postgres:5432/testing?sslmode=disable"},
		{name: "loopback host", raw: "postgres://envai_test@127.0.0.1:5432/testing?sslmode=disable"},
		{name: "invalid URL", raw: "not-a-dsn"},
	}
	for _, testCase := range dbCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := env101ValidateDatabaseTarget(testCase.raw)
			if testCase.ok && err != nil {
				t.Fatal(err)
			}
			if !testCase.ok && err == nil {
				t.Fatal("invalid database target was accepted")
			}
		})
	}
	amountCases := []struct {
		name  string
		left  string
		right string
		ok    bool
	}{
		{name: "equal scale", left: "100", right: "100.000000000000", ok: true},
		{name: "different amount", left: "0.01", right: "0.010000000001"},
		{name: "invalid amount", left: "", right: "0"},
	}
	for _, testCase := range amountCases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := env101SameAmount(testCase.left, testCase.right); got != testCase.ok {
				t.Fatalf("same amount = %t, want %t", got, testCase.ok)
			}
		})
	}
	loopbackCases := []struct {
		name string
		host string
		ok   bool
	}{
		{name: "loopback IPv4", host: "127.0.0.1", ok: true},
		{name: "loopback IPv6", host: "[::1]", ok: true},
		{name: "unspecified", host: "0.0.0.0", ok: true},
		{name: "internal service", host: "pgsql"},
	}
	for _, testCase := range loopbackCases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := env101LoopbackHost(testCase.host); got != testCase.ok {
				t.Fatalf("loopback = %t, want %t", got, testCase.ok)
			}
		})
	}
}
