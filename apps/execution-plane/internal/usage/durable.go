package usage

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"
)

type DurableRecorder struct {
	*PGRecorder
	Spool  *Spool
	mu     sync.Mutex
	active map[string]Intent
}
type observationEnvelope struct {
	Intent      Intent
	Observation *Observation
}

func NewDurableRecorder(db DB, spool *Spool) *DurableRecorder {
	return &DurableRecorder{PGRecorder: &PGRecorder{DB: db}, Spool: spool, active: map[string]Intent{}}
}

func validOriginType(originType string) bool {
	switch originType {
	case "turn", "wiki_operation", "upload":
		return true
	default:
		return false
	}
}
func (r *DurableRecorder) Begin(ctx context.Context, intent Intent) error {
	if err := r.Spool.Put(ctx, "invocation_"+intent.ID, observationEnvelope{Intent: intent}); err != nil {
		return err
	}
	if err := r.PGRecorder.Begin(ctx, intent); err != nil {
		return err
	}
	r.mu.Lock()
	r.active[intent.ID] = intent
	r.mu.Unlock()
	return nil
}
func (r *DurableRecorder) Finish(ctx context.Context, intent Intent, observed Observation) error {
	spoolErr := r.Spool.Put(ctx, "invocation_"+intent.ID, observationEnvelope{intent, &observed})
	if spoolErr == nil {
		r.mu.Lock()
		delete(r.active, intent.ID)
		r.mu.Unlock()
	}
	err := r.PGRecorder.Finish(ctx, intent, observed)
	if err != nil {
		if spoolErr == nil && !errors.Is(err, ErrObservationConflict) {
			return nil
		}
		return errors.Join(err, spoolErr)
	}
	r.mu.Lock()
	delete(r.active, intent.ID)
	r.mu.Unlock()
	data, _ := json.Marshal(observationEnvelope{intent, &observed})
	_ = r.Spool.DeleteIf(ctx, "invocation_"+intent.ID, data)
	return nil
}
func (r *DurableRecorder) Recover(ctx context.Context) error {
	entries, failures := r.Spool.Entries(ctx, "invocation")
	for key, data := range entries {
		var e observationEnvelope
		if err := json.Unmarshal(data, &e); err != nil || key != "invocation_"+e.Intent.ID || e.Intent.OwnerToken == "" || e.Intent.Scope.ProjectID == "" || e.Intent.Scope.APIKeyID == "" || e.Intent.Scope.WorkspaceID == "" || !validOriginType(e.Intent.Scope.OriginType) || e.Intent.Scope.OriginID == "" {
			failures = errors.Join(failures, errors.New("usage: corrupt observation quarantined"), r.Spool.Quarantine(ctx, key, data))
			continue
		}
		if e.Observation == nil {
			tx, err := r.DB.Begin(ctx)
			if err != nil {
				return errors.Join(failures, err)
			}
			var pending bool
			err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM ai_invocations WHERE id=$1 AND status IN ('prepared','submitting','running'))`, e.Intent.ID).Scan(&pending)
			_ = tx.Rollback(ctx)
			if err != nil {
				failures = errors.Join(failures, err)
				continue
			}
			if !pending {
				failures = errors.Join(failures, r.Spool.DeleteIf(ctx, key, data))
			}
			continue
		}
		if err := r.PGRecorder.Finish(ctx, e.Intent, *e.Observation); err != nil {
			failures = errors.Join(failures, err)
			if errors.Is(err, ErrObservationConflict) {
				failures = errors.Join(failures, r.Spool.Quarantine(ctx, key, data))
			}
			continue
		}
		failures = errors.Join(failures, r.Spool.DeleteIf(ctx, key, data))
	}
	return errors.Join(failures, r.RecoverAbandoned(ctx))
}
func (r *DurableRecorder) Renew(ctx context.Context) error {
	r.mu.Lock()
	intents := make([]Intent, 0, len(r.active))
	for _, i := range r.active {
		intents = append(intents, i)
	}
	r.mu.Unlock()
	for _, intent := range intents {
		tx, err := r.DB.Begin(ctx)
		if err != nil {
			return err
		}
		var id string
		err = tx.QueryRow(ctx, `SELECT id FROM ai_invocations WHERE id=$1 AND project_id=$3 AND api_key_id=$4 AND workspace_id=$5 AND owner_token=$2 AND status IN ('submitting','running') FOR UPDATE`, intent.ID, intent.OwnerToken, intent.Scope.ProjectID, intent.Scope.APIKeyID, intent.Scope.WorkspaceID).Scan(&id)
		if err != nil {
			_ = tx.Rollback(ctx)
			r.mu.Lock()
			delete(r.active, intent.ID)
			r.mu.Unlock()
			return ErrUntracked
		}
		var live bool
		err = tx.QueryRow(ctx, `SELECT lease_expires_at>clock_timestamp() FROM ai_invocations WHERE id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4`, intent.ID, intent.Scope.ProjectID, intent.Scope.APIKeyID, intent.Scope.WorkspaceID).Scan(&live)
		if err != nil || !live {
			_ = tx.Rollback(ctx)
			r.mu.Lock()
			delete(r.active, intent.ID)
			r.mu.Unlock()
			return ErrUntracked
		}
		_, err = tx.Exec(ctx, `UPDATE ai_invocations SET lease_expires_at=clock_timestamp()+interval '90 seconds' WHERE id=$1 AND project_id=$3 AND api_key_id=$4 AND workspace_id=$5 AND owner_token=$2`, intent.ID, intent.OwnerToken, intent.Scope.ProjectID, intent.Scope.APIKeyID, intent.Scope.WorkspaceID)
		if err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		if err = tx.Commit(ctx); err != nil {
			return err
		}
	}
	return nil
}
func (r *DurableRecorder) Run(ctx context.Context, onError func(error)) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := errors.Join(r.Renew(runCtx), r.Recover(runCtx))
			cancel()
			if err != nil && onError != nil {
				onError(err)
			}
		}
	}
}
