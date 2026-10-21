package usage

import "context"

func (r *PGRecorder) OpenScope(ctx context.Context, scope Scope) error {
	tx, err := r.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `INSERT INTO ai_usage_scopes(id,project_id,api_key_id,workspace_id,origin_type,origin_id,chat_id,status,revision,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,NULLIF($7,''),'open',1,clock_timestamp(),clock_timestamp()) ON CONFLICT(origin_type,origin_id) DO UPDATE SET updated_at=ai_usage_scopes.updated_at WHERE ai_usage_scopes.project_id=EXCLUDED.project_id AND ai_usage_scopes.api_key_id=EXCLUDED.api_key_id AND ai_usage_scopes.workspace_id=EXCLUDED.workspace_id AND ai_usage_scopes.chat_id IS NOT DISTINCT FROM EXCLUDED.chat_id AND ai_usage_scopes.status='open' AND ai_usage_scopes.close_requested_at IS NULL`, ID("usc_"), scope.ProjectID, scope.APIKeyID, scope.WorkspaceID, scope.OriginType, scope.OriginID, scope.ChatID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrUntracked
	}
	return tx.Commit(ctx)
}
func (r *PGRecorder) RecoverAbandoned(ctx context.Context) error {
	tx, err := r.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rows, err := tx.Query(ctx, `SELECT id,origin_type,origin_id,project_id,api_key_id,workspace_id FROM ai_usage_scopes s WHERE EXISTS(SELECT 1 FROM ai_invocations i WHERE i.origin_type=s.origin_type AND i.origin_id=s.origin_id AND i.project_id=s.project_id AND i.api_key_id=s.api_key_id AND i.workspace_id=s.workspace_id AND i.status IN ('prepared','submitting','running') AND i.owner_token IS NOT NULL AND i.lease_expires_at<=clock_timestamp()) FOR UPDATE OF s SKIP LOCKED LIMIT 100`)
	if err != nil {
		return err
	}
	type entry struct {
		id    string
		scope Scope
	}
	var scopes []entry
	for rows.Next() {
		var e entry
		if err = rows.Scan(&e.id, &e.scope.OriginType, &e.scope.OriginID, &e.scope.ProjectID, &e.scope.APIKeyID, &e.scope.WorkspaceID); err != nil {
			rows.Close()
			return err
		}
		scopes = append(scopes, e)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, e := range scopes {
		_, err = tx.Exec(ctx, `UPDATE ai_invocations SET status='outcome_unknown',error_code='owner_lease_expired',finished_at=COALESCE(finished_at,clock_timestamp()),revision=revision+1,updated_at=clock_timestamp() WHERE origin_type=$1 AND origin_id=$2 AND project_id=$3 AND api_key_id=$4 AND workspace_id=$5 AND status IN ('prepared','submitting','running') AND owner_token IS NOT NULL AND lease_expires_at<=clock_timestamp()`, e.scope.OriginType, e.scope.OriginID, e.scope.ProjectID, e.scope.APIKeyID, e.scope.WorkspaceID)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE ai_usage_scopes SET revision=revision+1,status=CASE WHEN close_requested_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM ai_invocations i WHERE i.origin_type=$2 AND i.origin_id=$3 AND i.status IN ('prepared','submitting','running')) THEN 'closed' ELSE status END,updated_at=clock_timestamp() WHERE id=$1 AND project_id=$4 AND api_key_id=$5 AND workspace_id=$6`, e.id, e.scope.OriginType, e.scope.OriginID, e.scope.ProjectID, e.scope.APIKeyID, e.scope.WorkspaceID)
		if err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
