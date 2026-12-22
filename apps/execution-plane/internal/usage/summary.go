package usage

import (
	"context"
	"github.com/jackc/pgx/v5"
	"math/big"
	"sort"
	"time"
)

type Money struct {
	Currency string `json:"currency"`
	Amount   string `json:"amount"`
}
type Summary struct {
	Status                 string    `json:"status"`
	Basis                  string    `json:"basis"`
	ScopeStatus            string    `json:"scope_status"`
	Revision               int64     `json:"revision"`
	AsOf                   time.Time `json:"as_of"`
	InvocationCount        int       `json:"invocation_count"`
	PendingInvocationCount int       `json:"pending_invocation_count"`
	Totals                 []Money   `json:"totals"`
	PricedSubtotals        []Money   `json:"priced_subtotals"`
}
type Reporter interface {
	CloseScope(context.Context, Scope) error
	Summary(context.Context, Scope) (Summary, error)
}

func (r *PGRecorder) CloseScope(ctx context.Context, scope Scope) error {
	tx, err := r.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var locked string
	if err = tx.QueryRow(ctx, `SELECT id FROM ai_usage_scopes WHERE origin_type=$1 AND origin_id=$2 AND project_id=$3 AND api_key_id=$4 AND workspace_id=$5 AND chat_id IS NOT DISTINCT FROM NULLIF($6,'') FOR UPDATE`, scope.OriginType, scope.OriginID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID, scope.ChatID).Scan(&locked); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE ai_usage_scopes SET revision=revision+CASE WHEN close_requested_at IS NULL THEN 1 ELSE 0 END,close_requested_at=COALESCE(close_requested_at,clock_timestamp()),status=CASE WHEN EXISTS(SELECT 1 FROM ai_invocations i WHERE i.origin_type=$1 AND i.origin_id=$2 AND i.status IN ('prepared','submitting','running')) THEN 'open' ELSE 'closed' END,updated_at=clock_timestamp() WHERE origin_type=$1 AND origin_id=$2 AND project_id=$3 AND api_key_id=$4 AND workspace_id=$5`, scope.OriginType, scope.OriginID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrUntracked
	}
	return tx.Commit(ctx)
}

func (r *PGRecorder) Summary(ctx context.Context, scope Scope) (Summary, error) {
	result := Summary{Status: "pending", Basis: "none", ScopeStatus: "unknown", AsOf: time.Now().UTC(), Totals: nil, PricedSubtotals: []Money{}}
	tx, err := r.DB.Begin(ctx)
	if err != nil {
		return result, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err = tx.Exec(ctx, `SET TRANSACTION ISOLATION LEVEL REPEATABLE READ READ ONLY`); err != nil {
		return result, err
	}
	result, err = ReadSummary(ctx, tx, scope)
	if err != nil {
		return result, err
	}
	return result, tx.Commit(ctx)
}
func ReadSummary(ctx context.Context, tx pgx.Tx, scope Scope) (Summary, error) {
	result := Summary{Status: "pending", Basis: "none", ScopeStatus: "unknown", AsOf: time.Now().UTC(), PricedSubtotals: []Money{}}
	var err error
	err = tx.QueryRow(ctx, `SELECT status,revision,clock_timestamp() FROM ai_usage_scopes WHERE origin_type=$1 AND origin_id=$2 AND project_id=$3 AND api_key_id=$4 AND workspace_id=$5 AND chat_id IS NOT DISTINCT FROM NULLIF($6,'')`, scope.OriginType, scope.OriginID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID, scope.ChatID).Scan(&result.ScopeStatus, &result.Revision, &result.AsOf)
	if err != nil {
		return result, err
	}
	rows, err := tx.Query(ctx, `SELECT o.currency,o.amount::text,o.provenance FROM ai_invocations i LEFT JOIN LATERAL (SELECT currency,amount,provenance FROM usage_cost_observations WHERE invocation_id=i.id ORDER BY CASE provenance WHEN 'provider_reported' THEN 0 WHEN 'tariff_calculated' THEN 1 ELSE 2 END,observed_at DESC,id DESC LIMIT 1) o ON true WHERE i.origin_type=$1 AND i.origin_id=$2 AND i.project_id=$3 AND i.api_key_id=$4 AND i.workspace_id=$5 AND NOT ((i.status='cancelled' AND i.error_code IS NOT DISTINCT FROM 'provider_not_submitted' AND NOT EXISTS(SELECT 1 FROM usage_cost_observations proof WHERE proof.invocation_id=i.id)) OR (i.status='failed' AND i.error_code IS NOT DISTINCT FROM 'billing_denied' AND (i.provider='openrouter' OR COALESCE(i.metadata->'billing_denied_before_submission'='true'::jsonb,false)) AND i.provider_request_id IS NULL AND i.resolved_model IS NULL AND o.amount IS NULL))`, scope.OriginType, scope.OriginID, scope.ProjectID, scope.APIKeyID, scope.WorkspaceID)
	if err != nil {
		return result, err
	}
	totals := map[string]*big.Rat{}
	reported, calculated := false, false
	for rows.Next() {
		var currency, amount, provenance *string
		if err = rows.Scan(&currency, &amount, &provenance); err != nil {
			rows.Close()
			return result, err
		}
		result.InvocationCount++
		if currency == nil || amount == nil || provenance == nil || *provenance == "unknown" {
			result.PendingInvocationCount++
			continue
		}
		value, ok := new(big.Rat).SetString(*amount)
		if !ok || value.Sign() < 0 {
			result.PendingInvocationCount++
			continue
		}
		if totals[*currency] == nil {
			totals[*currency] = new(big.Rat)
		}
		totals[*currency].Add(totals[*currency], value)
		reported = reported || *provenance == "provider_reported"
		calculated = calculated || *provenance == "tariff_calculated"
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return result, err
	}
	currencies := []string{}
	for currency := range totals {
		currencies = append(currencies, currency)
	}
	sort.Strings(currencies)
	for _, currency := range currencies {
		result.PricedSubtotals = append(result.PricedSubtotals, Money{currency, totals[currency].FloatString(12)})
	}
	if reported {
		result.Basis = "reported"
	}
	if calculated {
		result.Basis = "calculated"
	}
	if reported && calculated {
		result.Basis = "mixed"
	}
	result.Status = "complete"
	result.Totals = append([]Money{}, result.PricedSubtotals...)
	if result.PendingInvocationCount > 0 || result.ScopeStatus == "open" {
		result.Status = "pending"
		result.Totals = nil
	}
	return result, nil
}
