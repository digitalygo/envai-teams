package usage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"
)

type DB interface {
	Begin(context.Context) (pgx.Tx, error)
}
type PGRecorder struct{ DB DB }

func (r *PGRecorder) Begin(ctx context.Context, intent Intent) error {
	tx, err := r.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	s := intent.Scope
	var active bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM workspaces w WHERE w.id=$1 AND w.project_id=$2 AND w.deleted_at IS NULL AND ($3='' OR EXISTS(SELECT 1 FROM chats c WHERE c.id=$3 AND c.workspace_id=w.id AND c.project_id=w.project_id AND c.deleted_at IS NULL)))`, s.WorkspaceID, s.ProjectID, s.ChatID).Scan(&active); err != nil {
		return err
	}
	if !active {
		return ErrUntracked
	}
	if err = checkScopeClaim(ctx, tx, s, true); err != nil {
		return err
	}
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM api_keys k JOIN projects p ON p.id=k.project_id JOIN companies co ON co.id=p.company_id WHERE k.id=$1 AND k.project_id=$2 AND k.revoked_at IS NULL AND (k.expires_at IS NULL OR k.expires_at>clock_timestamp()) AND p.deleted_at IS NULL AND co.deleted_at IS NULL)`, s.APIKeyID, s.ProjectID).Scan(&active); err != nil {
		return err
	}
	if !active {
		return ErrUntracked
	}

	var existingID, projectID, apiKeyID, workspaceID, originType, originID, model, provider string
	err = tx.QueryRow(ctx, `SELECT id,project_id,api_key_id,workspace_id,origin_type,origin_id,requested_model,provider FROM ai_invocations WHERE attempt_id=$1`, intent.AttemptID).Scan(&existingID, &projectID, &apiKeyID, &workspaceID, &originType, &originID, &model, &provider)
	if err == nil {
		if existingID != intent.ID || projectID != s.ProjectID || apiKeyID != s.APIKeyID || workspaceID != s.WorkspaceID || originType != s.OriginType || originID != s.OriginID || model != intent.Model || provider != intent.Provider {
			return ErrUntracked
		}
		return tx.Commit(ctx)
	}
	if err != pgx.ErrNoRows {
		return err
	}

	scopeTag, err := tx.Exec(ctx, `INSERT INTO ai_usage_scopes (id,project_id,api_key_id,workspace_id,origin_type,origin_id,chat_id,status,revision,created_at,updated_at) VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,''),'open',1,clock_timestamp(),clock_timestamp()) ON CONFLICT (origin_type,origin_id) DO UPDATE SET status='open',revision=ai_usage_scopes.revision+1,updated_at=clock_timestamp() WHERE ai_usage_scopes.project_id=excluded.project_id AND ai_usage_scopes.api_key_id=excluded.api_key_id AND ai_usage_scopes.workspace_id=excluded.workspace_id AND ai_usage_scopes.close_requested_at IS NULL AND ai_usage_scopes.chat_id IS NOT DISTINCT FROM EXCLUDED.chat_id`, ID("usc_"), s.ProjectID, s.APIKeyID, s.WorkspaceID, s.OriginType, s.OriginID, s.ChatID)
	if err != nil {
		return err
	}
	if scopeTag.RowsAffected() != 1 {
		return ErrUntracked
	}
	metadata := invocationMetadata(intent)
	_, err = tx.Exec(ctx, `INSERT INTO ai_invocations (id,attempt_id,logical_request_id,project_id,api_key_id,workspace_id,origin_type,origin_id,phase,purpose,provider,provider_account,requested_model,status,usage,metadata,started_at,owner_token,lease_expires_at,revision,created_at,updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,NULLIF($9,''),$10,$11,$12,$13,'submitting','{}',$14,$15,$16,clock_timestamp()+interval '90 seconds',1,clock_timestamp(),clock_timestamp())`, intent.ID, intent.AttemptID, intent.LogicalRequestID, s.ProjectID, s.APIKeyID, s.WorkspaceID, s.OriginType, s.OriginID, s.Phase, s.Purpose, intent.Provider, intent.Account, intent.Model, metadata, intent.StartedAt, intent.OwnerToken)
	if err != nil {
		return err
	}
	if err = checkScopeClaim(ctx, tx, s, false); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *PGRecorder) Finish(ctx context.Context, intent Intent, observed Observation) error {
	tx, err := r.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var lockedScope string
	if err = tx.QueryRow(ctx, `SELECT id FROM ai_usage_scopes WHERE origin_type=$1 AND origin_id=$2 AND project_id=$3 AND api_key_id=$4 AND workspace_id=$5 FOR UPDATE`, intent.Scope.OriginType, intent.Scope.OriginID, intent.Scope.ProjectID, intent.Scope.APIKeyID, intent.Scope.WorkspaceID).Scan(&lockedScope); err != nil {
		return err
	}
	var lockedInvocation, lockedStatus, lockedErrorCode, lockedRequestID, lockedModel string
	var lockedPreDispatchDenial bool
	if err = tx.QueryRow(ctx, `SELECT id,status,COALESCE(error_code,''),COALESCE(provider_request_id,''),COALESCE(resolved_model,''),COALESCE(metadata->'billing_denied_before_submission'='true'::jsonb,false) FROM ai_invocations WHERE id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4 AND origin_type=$5 AND origin_id=$6 AND attempt_id=$7 AND provider=$8 AND provider_account=$9 AND requested_model=$10 FOR UPDATE`, intent.ID, intent.Scope.ProjectID, intent.Scope.APIKeyID, intent.Scope.WorkspaceID, intent.Scope.OriginType, intent.Scope.OriginID, intent.AttemptID, intent.Provider, intent.Account, intent.Model).Scan(&lockedInvocation, &lockedStatus, &lockedErrorCode, &lockedRequestID, &lockedModel, &lockedPreDispatchDenial); err != nil {
		return err
	}
	if observed.BillingDeniedBeforeSubmission {
		if observed.Status != "failed" || observed.ErrorCode != ErrorCodeBillingDenied || !observed.withoutProviderEvidence() {
			return ErrObservationConflict
		}
		if lockedRequestID != "" || lockedModel != "" {
			return ErrObservationConflict
		}
		var hasObservation bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM usage_cost_observations WHERE invocation_id=$1)`, intent.ID).Scan(&hasObservation); err != nil {
			return err
		}
		if hasObservation {
			return ErrObservationConflict
		}
		if lockedPreDispatchDenial {
			if lockedStatus != observed.Status || lockedErrorCode != observed.ErrorCode {
				return ErrObservationConflict
			}
			return tx.Commit(ctx)
		}
		if lockedStatus != "prepared" && lockedStatus != "submitting" {
			return ErrObservationConflict
		}
		tag, err := tx.Exec(ctx, `UPDATE ai_invocations SET status=$2,error_code=$3,metadata=metadata||'{"billing_denied_before_submission":true}'::jsonb,finished_at=$4,revision=revision+1,updated_at=clock_timestamp() WHERE id=$1 AND project_id=$5 AND api_key_id=$6 AND workspace_id=$7`, intent.ID, observed.Status, observed.ErrorCode, observed.FinishedAt, intent.Scope.ProjectID, intent.Scope.APIKeyID, intent.Scope.WorkspaceID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrUntracked
		}
		if err := closeScopeAfterFinish(ctx, tx, intent.Scope); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	if lockedPreDispatchDenial {
		return ErrObservationConflict
	}
	payload, err := json.Marshal(observed)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(payload)
	hash := hex.EncodeToString(digest[:])
	var existing string
	err = tx.QueryRow(ctx, `SELECT payload_hash FROM usage_cost_observations WHERE invocation_id=$1 AND observation_key='response'`, intent.ID).Scan(&existing)
	if err == nil {
		if observed.NoCall() {
			return ErrNoCallConflict
		}
		if existing != hash {
			return ErrObservationConflict
		}
		return tx.Commit(ctx)
	}
	if err != pgx.ErrNoRows {
		return err
	}
	if observed.NoCall() {
		if lockedRequestID != "" || lockedStatus == "completed" || lockedStatus == "failed" || lockedStatus == "outcome_unknown" {
			return ErrNoCallConflict
		}
		if lockedStatus != observed.Status || lockedErrorCode != observed.ErrorCode {
			tag, err := tx.Exec(ctx, `UPDATE ai_invocations SET status=$2,error_code=NULLIF($3,''),finished_at=$4,revision=revision+1,updated_at=clock_timestamp() WHERE id=$1 AND project_id=$5 AND api_key_id=$6 AND workspace_id=$7`, intent.ID, observed.Status, observed.ErrorCode, observed.FinishedAt, intent.Scope.ProjectID, intent.Scope.APIKeyID, intent.Scope.WorkspaceID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return ErrUntracked
			}
		}
		if err := closeScopeAfterFinish(ctx, tx, intent.Scope); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	status := observed.Status
	switch status {
	case "completed", "failed", "cancelled", "outcome_unknown":
	default:
		return fmt.Errorf("usage: invalid invocation status")
	}
	units := observed.Units
	if units == nil {
		units = map[string]any{"input_tokens": observed.InputTokens, "output_tokens": observed.OutputTokens}
	}
	unitsPayload, unitsErr := json.Marshal(units)
	if unitsErr != nil {
		unitsPayload = []byte("{}")
	}
	tag, err := tx.Exec(ctx, `UPDATE ai_invocations SET status=$2,provider_request_id=NULLIF($3,''),resolved_model=NULLIF($4,''),usage=$5,error_code=NULLIF($6,''),finished_at=$7,revision=revision+1,updated_at=clock_timestamp() WHERE id=$1 AND project_id=$8 AND api_key_id=$9 AND workspace_id=$10`, intent.ID, status, observed.RequestID, observed.Model, unitsPayload, observed.ErrorCode, observed.FinishedAt, intent.Scope.ProjectID, intent.Scope.APIKeyID, intent.Scope.WorkspaceID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrUntracked
	}
	// The serving provider is provenance only; it cannot change the billing adapter.
	if status == "completed" && observed.RequestID != "" && observed.ServingProvider != "" {
		tag, err := tx.Exec(ctx, `UPDATE ai_invocations SET metadata=metadata||jsonb_build_object('serving_provider',$2::text) WHERE id=$1`, intent.ID, observed.ServingProvider)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrUntracked
		}
	}
	provenance, reason := "unknown", "provider_cost_missing"
	if observed.Cost != nil {
		provenance, reason = "provider_reported", ""
	}
	_, err = tx.Exec(ctx, `INSERT INTO usage_cost_observations (id,invocation_id,observation_key,payload_hash,provenance,currency,amount,units,formula,reason,observed_at,created_at,updated_at) VALUES ($1,$2,'response',$3,$4,NULLIF($5,''),$6,$7,'{}',NULLIF($8,''),$9,clock_timestamp(),clock_timestamp())`, ID("ucob_"), intent.ID, hash, provenance, observed.Currency, observed.Cost, unitsPayload, reason, observed.FinishedAt)
	if err != nil {
		return err
	}
	if err := closeScopeAfterFinish(ctx, tx, intent.Scope); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func invocationMetadata(intent Intent) []byte {
	metadata := map[string]string{"agent_id": intent.Scope.AgentID, "file_attempt_id": intent.Scope.FileAttemptID, "file_id": intent.Scope.FileID}
	if intent.RouteProvider != "" && intent.UpstreamModel != "" && intent.UpstreamModel != intent.Model {
		metadata["route_provider"] = intent.RouteProvider
		metadata["upstream_model"] = intent.UpstreamModel
	}
	if intent.ReasoningEffort != "" {
		metadata["reasoning_effort"] = intent.ReasoningEffort
	}
	payload, _ := json.Marshal(metadata)
	return payload
}

func closeScopeAfterFinish(ctx context.Context, tx pgx.Tx, s Scope) error {
	_, err := tx.Exec(ctx, `UPDATE ai_usage_scopes SET revision=revision+1,status=CASE WHEN close_requested_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM ai_invocations i WHERE i.origin_type=$1 AND i.origin_id=$2 AND i.status IN ('prepared','submitting','running')) THEN 'closed' ELSE status END,updated_at=clock_timestamp() WHERE origin_type=$1 AND origin_id=$2 AND project_id=$3 AND api_key_id=$4 AND workspace_id=$5`, s.OriginType, s.OriginID, s.ProjectID, s.APIKeyID, s.WorkspaceID)
	return err
}

func checkScopeClaim(ctx context.Context, tx pgx.Tx, s Scope, lock bool) error {
	if s.ClaimToken == "" {
		if s.FileAttemptID != "" {
			return ErrUntracked
		}
		return nil
	}
	var query string
	var args []any
	switch s.OriginType {
	case "turn":
		query = `SELECT claim_token,fence FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4 AND chat_id=$5 AND status='running'`
		args = []any{s.OriginID, s.ProjectID, s.APIKeyID, s.WorkspaceID, s.ChatID}
	case "wiki_operation":
		query = `SELECT claim_token,fence FROM wiki_operations WHERE id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4 AND phase=$5 AND status='running'`
		args = []any{s.OriginID, s.ProjectID, s.APIKeyID, s.WorkspaceID, s.Phase}
	default:
		return ErrUntracked
	}
	if lock {
		query += " FOR SHARE"
	}
	var token string
	var fence int64
	if err := tx.QueryRow(ctx, query, args...).Scan(&token, &fence); err != nil {
		return ErrUntracked
	}
	if token != s.ClaimToken || fence != s.ClaimFence {
		return ErrUntracked
	}
	leaseQuery := `SELECT lease_expires_at>clock_timestamp() FROM execution_turn_journal WHERE turn_id=$1`
	if s.OriginType == "wiki_operation" {
		leaseQuery = `SELECT lease_expires_at>clock_timestamp() FROM wiki_operations WHERE id=$1`
	}
	var live bool
	if err := tx.QueryRow(ctx, leaseQuery, s.OriginID).Scan(&live); err != nil {
		return err
	}
	if !live {
		return ErrUntracked
	}
	if s.FileAttemptID != "" {
		var id string
		if err := tx.QueryRow(ctx, `SELECT a.id FROM wiki_file_attempts a JOIN wiki_operation_files f ON f.operation_id=a.operation_id AND f.file_id=a.file_id AND f.phase=a.phase WHERE a.id=$1 AND a.operation_id=$2 AND a.file_id=$3 AND a.fence=$4 AND a.status='running' AND f.active_attempt_id=a.id AND f.attempt_fence=a.fence FOR SHARE OF a,f`, s.FileAttemptID, s.OriginID, s.FileID, s.AttemptFence).Scan(&id); err != nil {
			return ErrUntracked
		}
		if err := tx.QueryRow(ctx, `SELECT lease_expires_at>clock_timestamp() FROM wiki_file_attempts WHERE id=$1`, id).Scan(&live); err != nil || !live {
			return ErrUntracked
		}
	}
	return nil
}
