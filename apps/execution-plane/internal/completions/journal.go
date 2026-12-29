package completions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/jackc/pgx/v5"
)

var ErrTurnClaim = errors.New("completions: turn claim unavailable")
var ErrContextImportConflict = errors.New("completions: client context import conflict")
var ErrTurnPending = errors.New("completions: authoritative terminal commit pending")

type Claim struct {
	ExecutionKind   string `json:"execution_kind,omitempty"`
	Replayed        bool
	ProtocolVersion int `json:"protocol_version,omitempty"`
	TurnID          string
	ProjectID       string
	APIKeyID        string
	Token           string
	Fence           int64
	StartedAt       time.Time
}
type Terminal struct {
	Claim     Claim
	Record    Record
	EventType string
	Payload   json.RawMessage
	ErrorCode string
}
type Journal struct {
	DB    usage.DB
	Spool *usage.Spool
}

func (j *Journal) Accept(ctx context.Context, r Record) (Claim, error) {
	return j.accept(ctx, r, "", nil, "turn", false)
}

func (j *Journal) AcceptInput(ctx context.Context, r Record, inputID string, snapshot []byte) (Claim, error) {
	return j.accept(ctx, r, inputID, snapshot, "turn", false)
}

func (j *Journal) AcceptProtectedInput(ctx context.Context, r Record, inputID string) (Claim, error) {
	return j.accept(ctx, r, inputID, nil, "turn", true)
}

func (j *Journal) accept(ctx context.Context, r Record, inputID string, snapshot []byte, kind string, skipContext bool) (Claim, error) {
	if r.ProtocolVersion == 0 {
		r.ProtocolVersion = protocol.Current
	}
	if r.ProtocolVersion != protocol.Current {
		return Claim{}, protocol.ErrUpgradeRequired
	}
	if r.ProjectID == "" || r.APIKeyID == "" || r.WorkspaceID == "" || r.ChatID == "" || r.TeamID == "" {
		return Claim{}, ErrTurnClaim
	}
	claim := Claim{ExecutionKind: kind, ProtocolVersion: r.ProtocolVersion, TurnID: r.ID, ProjectID: r.ProjectID, APIKeyID: r.APIKeyID, Token: usage.ID("claim_"), Fence: 1, StartedAt: r.StartedAt}
	if inputID == "" {
		if err := j.Spool.Put(ctx, "turn_"+r.ID, Terminal{Claim: claim, Record: r}); err != nil {
			return Claim{}, err
		}
	}
	tx, err := j.DB.Begin(ctx)
	if err != nil {
		return Claim{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var chat string
	err = tx.QueryRow(ctx, `SELECT id FROM chats WHERE id=$1 AND project_id=$2 AND workspace_id=$3 AND team_id=$4 AND deleted_at IS NULL FOR UPDATE`, r.ChatID, r.ProjectID, r.WorkspaceID, r.TeamID).Scan(&chat)
	if err != nil {
		return Claim{}, ErrTurnClaim
	}
	var activeKey string
	if err = tx.QueryRow(ctx, `SELECT k.id FROM api_keys k JOIN projects p ON p.id=k.project_id JOIN companies co ON co.id=p.company_id WHERE k.id=$1 AND k.project_id=$2 AND k.revoked_at IS NULL AND (k.expires_at IS NULL OR k.expires_at>clock_timestamp()) AND p.deleted_at IS NULL AND co.deleted_at IS NULL`, r.APIKeyID, r.ProjectID).Scan(&activeKey); err != nil {
		return Claim{}, ErrTurnClaim
	}
	if inputID != "" {
		var accepted *time.Time
		var manifest []byte
		var retention int
		if err = tx.QueryRow(ctx, `SELECT accepted_at,manifest,retention_days FROM chat_message_inputs WHERE id=$1 AND turn_id=$2 AND chat_id=$3 AND project_id=$4 AND api_key_id=$5 AND workspace_id=$6 AND snapshot_state='ready' FOR UPDATE`, inputID, r.ID, r.ChatID, r.ProjectID, r.APIKeyID, r.WorkspaceID).Scan(&accepted, &manifest, &retention); err != nil {
			return Claim{}, ErrTurnClaim
		}
		if accepted != nil {
			return Claim{TurnID: r.ID, Replayed: true}, nil
		}
		if err := validateContextImportAdmission(ctx, tx, r, inputID, snapshot, kind, skipContext); err != nil {
			return Claim{}, err
		}
		var files []struct {
			ID       string `json:"attachment_id"`
			Revision int64  `json:"revision"`
		}
		if json.Unmarshal(manifest, &files) != nil {
			return Claim{}, ErrTurnClaim
		}
		for _, file := range files {
			var id string
			if err = tx.QueryRow(ctx, `SELECT id FROM chat_attachments WHERE id=$1 AND chat_id=$2 AND project_id=$3 AND workspace_id=$4 AND source_revision=$5 AND lifecycle='ready' AND withdrawn_at IS NULL AND expires_at>clock_timestamp() FOR SHARE`, file.ID, r.ChatID, r.ProjectID, r.WorkspaceID, file.Revision).Scan(&id); err != nil {
				return Claim{}, ErrTurnClaim
			}
			if retention < 1 || retention > 3650 {
				return Claim{}, ErrTurnClaim
			}
			if _, err = tx.Exec(ctx, `UPDATE chat_attachments SET attached_at=COALESCE(attached_at,clock_timestamp()),expires_at=clock_timestamp()+make_interval(days=>$2),updated_at=clock_timestamp() WHERE id=$1 AND project_id=$3`, file.ID, retention, r.ProjectID); err != nil {
				return Claim{}, err
			}
		}
		if err = j.Spool.Put(ctx, "turn_"+r.ID, Terminal{Claim: claim, Record: r}); err != nil {
			return Claim{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE chat_message_inputs SET accepted_at=clock_timestamp(),updated_at=clock_timestamp() WHERE id=$1 AND project_id=$2 AND api_key_id=$3`, inputID, r.ProjectID, r.APIKeyID); err != nil {
			return Claim{}, err
		}
		if !skipContext {
			if _, err = tx.Exec(ctx, `INSERT INTO chat_contexts(project_id,workspace_id,chat_id,context,updated_at) VALUES($1,$2,$3,$4,clock_timestamp()) ON CONFLICT(chat_id) DO UPDATE SET context=EXCLUDED.context,updated_at=EXCLUDED.updated_at WHERE chat_contexts.project_id=EXCLUDED.project_id AND chat_contexts.workspace_id=EXCLUDED.workspace_id`, r.ProjectID, r.WorkspaceID, r.ChatID, snapshot); err != nil {
				return Claim{}, err
			}
		}
		if r.ContextSummary {
			tag, err := tx.Exec(ctx, `UPDATE chat_contexts SET client_summary_consumed_at=clock_timestamp() WHERE chat_id=$1 AND project_id=$2 AND workspace_id=$3 AND client_import_digest IS NULL AND client_summary_consumed_at IS NULL`, r.ChatID, r.ProjectID, r.WorkspaceID)
			if err != nil || tag.RowsAffected() != 1 {
				return Claim{}, ErrContextImportConflict
			}
		}
	}
	if inputID == "" {
		if err := validateContextImportAdmission(ctx, tx, r, inputID, snapshot, kind, skipContext); err != nil {
			return Claim{}, err
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO execution_turn_journal(turn_id,chat_id,project_id,api_key_id,workspace_id,team_id,claim_token,fence,lease_expires_at,status,started_at,completion_payload,execution_kind,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,1,clock_timestamp()+interval '90 seconds','running',$8,$9,$10,clock_timestamp(),clock_timestamp())`, r.ID, r.ChatID, r.ProjectID, r.APIKeyID, r.WorkspaceID, r.TeamID, claim.Token, r.StartedAt, mustJSON(r), kind)
	if err != nil {
		return Claim{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO ai_usage_scopes(id,project_id,api_key_id,workspace_id,origin_type,origin_id,chat_id,status,revision,created_at,updated_at) VALUES($1,$2,$3,$4,'turn',$5,$6,'open',1,clock_timestamp(),clock_timestamp())`, usage.ID("usc_"), r.ProjectID, r.APIKeyID, r.WorkspaceID, r.ID, r.ChatID)
	if err != nil {
		return Claim{}, err
	}
	r.CostUnknown = true
	if err = NewPGWriter(tx).Write(ctx, r); err != nil {
		return Claim{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Claim{}, err
	}
	return claim, nil
}
func mustJSON(value any) []byte { data, _ := json.Marshal(value); return data }
func (j *Journal) Renew(ctx context.Context, c Claim) error {
	tx, err := j.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var token string
	var fence int64
	var live bool
	err = tx.QueryRow(ctx, `SELECT claim_token,fence FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3 AND status='running' FOR UPDATE`, c.TurnID, c.ProjectID, c.APIKeyID).Scan(&token, &fence)
	if err != nil || token != c.Token || fence != c.Fence {
		return ErrTurnClaim
	}
	err = tx.QueryRow(ctx, `SELECT lease_expires_at>clock_timestamp() FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3`, c.TurnID, c.ProjectID, c.APIKeyID).Scan(&live)
	if err != nil {
		return err
	}
	if !live {
		return ErrTurnClaim
	}
	_, err = tx.Exec(ctx, `UPDATE execution_turn_journal SET lease_expires_at=clock_timestamp()+interval '90 seconds',updated_at=clock_timestamp() WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3`, c.TurnID, c.ProjectID, c.APIKeyID)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func (j *Journal) Finish(ctx context.Context, t Terminal) error {
	if t.Record.ProjectID == "" || t.Record.APIKeyID == "" || t.Record.ProjectID != t.Claim.ProjectID || t.Record.APIKeyID != t.Claim.APIKeyID {
		return ErrTurnClaim
	}
	if t.Record.ProtocolVersion == 0 {
		t.Record.ProtocolVersion = t.Claim.ProtocolVersion
	}
	if err := j.checkTerminalClaim(ctx, t); err != nil {
		if errors.Is(err, ErrTurnClaim) {
			return err
		}
		if spoolErr := j.Spool.Put(ctx, "turn_"+t.Claim.TurnID, t); spoolErr != nil {
			return errors.Join(err, spoolErr)
		}
		return errors.Join(ErrTurnPending, err)
	}
	if err := j.Spool.Put(ctx, "turn_"+t.Claim.TurnID, t); err != nil {
		if dbErr := j.persist(ctx, t, false); dbErr != nil {
			return errors.Join(err, dbErr)
		}
		return nil
	}
	if err := j.persist(ctx, t, false); err != nil {
		if errors.Is(err, ErrTurnClaim) {
			return err
		}
		return errors.Join(ErrTurnPending, err)
	}
	_ = j.Spool.DeleteIf(ctx, "turn_"+t.Claim.TurnID, mustJSON(t))
	return nil
}
func (j *Journal) persist(ctx context.Context, t Terminal, recovery bool) error {
	tx, err := j.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var token, status, kind string
	var fence int64
	var live bool
	var existing []byte
	err = tx.QueryRow(ctx, `SELECT claim_token,fence,status,terminal_payload,execution_kind FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4 AND chat_id=$5 AND team_id=$6 FOR UPDATE`, t.Claim.TurnID, t.Record.ProjectID, t.Record.APIKeyID, t.Record.WorkspaceID, t.Record.ChatID, t.Record.TeamID).Scan(&token, &fence, &status, &existing, &kind)
	if err != nil {
		return err
	}
	if !matchingExecutionKind(kind, t.Claim.ExecutionKind) {
		return ErrTurnClaim
	}
	if status != "running" {
		var previous, current any
		_ = json.Unmarshal(existing, &previous)
		_ = json.Unmarshal(t.Payload, &current)
		if token == t.Claim.Token && fence == t.Claim.Fence && reflect.DeepEqual(previous, current) {
			return tx.Commit(ctx)
		}
		return ErrTurnClaim
	}
	if token != t.Claim.Token || fence != t.Claim.Fence || !matchingExecutionKind(kind, t.Claim.ExecutionKind) {
		return ErrTurnClaim
	}
	if err = tx.QueryRow(ctx, `SELECT lease_expires_at>clock_timestamp() FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3`, t.Claim.TurnID, t.Record.ProjectID, t.Record.APIKeyID).Scan(&live); err != nil {
		return err
	}
	if !live && !recovery {
		return ErrTurnClaim
	}
	if err = j.writeTerminal(ctx, tx, t); err != nil {
		return err
	}
	if !recovery {
		if err = tx.QueryRow(ctx, `SELECT lease_expires_at>clock_timestamp() FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3`, t.Claim.TurnID, t.Record.ProjectID, t.Record.APIKeyID).Scan(&live); err != nil {
			return err
		}
		if !live {
			return ErrTurnClaim
		}
	}
	return tx.Commit(ctx)
}
func (j *Journal) writeTerminal(ctx context.Context, tx pgx.Tx, t Terminal) error {
	if t.Record.ProtocolVersion == 0 {
		t.Record.ProtocolVersion = t.Claim.ProtocolVersion
	}
	var err error
	terminalStatus := "completed"
	if t.Record.Status == StatusFailed {
		terminalStatus = "failed"
	}
	if t.Record.Status == StatusCanceled {
		terminalStatus = "cancelled"
	}
	_, err = tx.Exec(ctx, `UPDATE execution_turn_journal SET status=$2,finished_at=$3,terminal_event_type=$4,terminal_payload=$5,completion_payload=$6,error_code=NULLIF($7,''),updated_at=clock_timestamp() WHERE turn_id=$1 AND project_id=$8 AND api_key_id=$9`, t.Claim.TurnID, terminalStatus, t.Record.FinishedAt, t.EventType, []byte(t.Payload), mustJSON(t.Record), t.ErrorCode, t.Record.ProjectID, t.Record.APIKeyID)
	if err != nil {
		return err
	}
	if err = NewPGWriter(tx).Write(ctx, t.Record); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE ai_usage_scopes SET close_requested_at=COALESCE(close_requested_at,clock_timestamp()),status=CASE WHEN EXISTS(SELECT 1 FROM ai_invocations i WHERE i.origin_type='turn' AND i.origin_id=$1 AND i.status IN ('prepared','submitting','running')) THEN 'open' ELSE 'closed' END,revision=revision+1,updated_at=clock_timestamp() WHERE origin_type='turn' AND origin_id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4`, t.Claim.TurnID, t.Record.ProjectID, t.Record.APIKeyID, t.Record.WorkspaceID)
	if err != nil {
		return err
	}
	return nil
}

func (j *Journal) Recover(ctx context.Context) error {
	entries, failures := j.Spool.Entries(ctx, "turn")
	for key, data := range entries {
		var terminal Terminal
		if err := json.Unmarshal(data, &terminal); err != nil || !validSpoolTerminal(key, terminal) {
			failures = errors.Join(failures, errors.New("completions: corrupt terminal quarantined"), j.Spool.Quarantine(ctx, key, data))
			continue
		}
		if terminal.EventType == "" {
			tx, err := j.DB.Begin(ctx)
			if err != nil {
				return errors.Join(failures, err)
			}
			var running bool
			err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3 AND status='running')`, terminal.Claim.TurnID, terminal.Claim.ProjectID, terminal.Claim.APIKeyID).Scan(&running)
			_ = tx.Rollback(ctx)
			if err != nil {
				failures = errors.Join(failures, err)
				continue
			}
			if !running {
				failures = errors.Join(failures, j.Spool.DeleteIf(ctx, key, data))
			}
			continue
		}
		if err := j.persist(ctx, terminal, true); err != nil {
			failures = errors.Join(failures, err)
			if errors.Is(err, ErrTurnClaim) {
				failures = errors.Join(failures, j.Spool.Quarantine(ctx, key, data))
			}
			continue
		}
		failures = errors.Join(failures, j.Spool.DeleteIf(ctx, key, data))
	}
	return errors.Join(failures, j.recoverExpired(ctx))
}
func (j *Journal) recoverExpired(ctx context.Context) error {
	var failures error
	tx, err := j.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rows, err := tx.Query(ctx, `SELECT turn_id,project_id,api_key_id,claim_token,fence,completion_payload,execution_kind FROM execution_turn_journal WHERE status='running' AND lease_expires_at<=clock_timestamp() ORDER BY lease_expires_at,turn_id LIMIT 100`)
	if err != nil {
		return err
	}
	var terminals []Terminal
	for rows.Next() {
		var t Terminal
		var record []byte
		if err = rows.Scan(&t.Claim.TurnID, &t.Claim.ProjectID, &t.Claim.APIKeyID, &t.Claim.Token, &t.Claim.Fence, &record, &t.Claim.ExecutionKind); err != nil {
			rows.Close()
			return err
		}
		if err = json.Unmarshal(record, &t.Record); err != nil {
			failures = errors.Join(failures, fmt.Errorf("completions: expired turn %s skipped: unreadable journal record: %w", t.Claim.TurnID, err))
			continue
		}
		if t.Record.ID != "" && t.Record.ID != t.Claim.TurnID || t.Record.ProjectID == "" || t.Record.ProjectID != t.Claim.ProjectID || t.Record.APIKeyID == "" || t.Record.APIKeyID != t.Claim.APIKeyID {
			failures = errors.Join(failures, fmt.Errorf("completions: expired turn %s skipped: journal record provenance missing or inconsistent with the journal row", t.Claim.TurnID))
			continue
		}
		terminals = append(terminals, t)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if err = tx.Rollback(ctx); err != nil {
		return err
	}
	for _, t := range terminals {
		raw, readErr := j.Spool.Entry(ctx, "turn_"+t.Claim.TurnID)
		if readErr != nil {
			failures = errors.Join(failures, readErr)
			continue
		}
		if err = j.recoverExpiredTurn(ctx, t, raw); err != nil {
			failures = errors.Join(failures, err)
			continue
		}
	}
	return failures
}

func validSpoolTerminal(key string, t Terminal) bool {
	if t.Claim.ExecutionKind != "" && t.Claim.ExecutionKind != "turn" && t.Claim.ExecutionKind != "task" {
		return false
	}
	if key != "turn_"+t.Claim.TurnID || t.Record.ID != t.Claim.TurnID || t.Claim.Token == "" || t.Claim.Fence < 1 || t.Record.ProjectID == "" || t.Record.APIKeyID == "" || t.Record.ProjectID != t.Claim.ProjectID || t.Record.APIKeyID != t.Claim.APIKeyID || t.Record.WorkspaceID == "" || t.Record.ChatID == "" || t.Record.TeamID == "" {
		return false
	}
	if t.EventType == "" {
		return t.Record.Status == StatusRunning
	}
	prefix := "turn."
	if t.Claim.ExecutionKind == "task" {
		prefix = "task."
	}
	return t.Record.FinishedAt != nil && json.Valid(t.Payload) && ((t.EventType == prefix+"completed" && t.Record.Status == StatusSucceeded) || (t.EventType == prefix+"failed" && t.Record.Status == StatusFailed) || (t.EventType == prefix+"cancelled" && t.Record.Status == StatusCanceled))
}

func (j *Journal) recoverExpiredTurn(ctx context.Context, t Terminal, raw []byte) error {
	tx, err := j.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var token string
	var fence int64
	err = tx.QueryRow(ctx, `SELECT claim_token,fence FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3 AND status='running' AND lease_expires_at<=clock_timestamp() FOR UPDATE SKIP LOCKED`, t.Claim.TurnID, t.Claim.ProjectID, t.Claim.APIKeyID).Scan(&token, &fence)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if token != t.Claim.Token || fence != t.Claim.Fence {
		return nil
	}
	if len(raw) > 0 {
		var known Terminal
		if decodeErr := json.Unmarshal(raw, &known); decodeErr == nil && validSpoolTerminal("turn_"+t.Claim.TurnID, known) && known.EventType != "" && known.Claim.TurnID == t.Claim.TurnID && known.Claim.Token == t.Claim.Token && known.Claim.Fence == t.Claim.Fence && matchingExecutionKind(t.Claim.ExecutionKind, known.Claim.ExecutionKind) && known.Claim.ProjectID == t.Claim.ProjectID && known.Claim.APIKeyID == t.Claim.APIKeyID && known.Record.ProjectID == t.Record.ProjectID && known.Record.APIKeyID == t.Record.APIKeyID && known.Record.WorkspaceID == t.Record.WorkspaceID && known.Record.ChatID == t.Record.ChatID && known.Record.TeamID == t.Record.TeamID {
			if err = j.writeTerminal(ctx, tx, known); err != nil {
				return err
			}
			return tx.Commit(ctx)
		}
	}
	_, err = tx.Exec(ctx, `UPDATE ai_usage_scopes SET close_requested_at=COALESCE(close_requested_at,clock_timestamp()),status=CASE WHEN EXISTS(SELECT 1 FROM ai_invocations i WHERE i.origin_type='turn' AND i.origin_id=$1 AND i.status IN ('prepared','submitting','running')) THEN 'open' ELSE 'closed' END,revision=revision+1,updated_at=clock_timestamp() WHERE origin_type='turn' AND origin_id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4`, t.Claim.TurnID, t.Record.ProjectID, t.Record.APIKeyID, t.Record.WorkspaceID)
	if err != nil {
		return err
	}
	snapshot, err := usage.ReadSummary(ctx, tx, usage.Scope{ProjectID: t.Record.ProjectID, APIKeyID: t.Record.APIKeyID, WorkspaceID: t.Record.WorkspaceID, ChatID: t.Record.ChatID, OriginType: "turn", OriginID: t.Claim.TurnID})
	if err != nil {
		return err
	}
	if err = tx.QueryRow(ctx, `SELECT COALESCE(SUM((usage->>'input_tokens')::bigint),0),COALESCE(SUM((usage->>'output_tokens')::bigint),0) FROM ai_invocations WHERE origin_type='turn' AND origin_id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4`, t.Claim.TurnID, t.Record.ProjectID, t.Record.APIKeyID, t.Record.WorkspaceID).Scan(&t.Record.Usage.PromptTokens, &t.Record.Usage.CompletionTokens); err != nil {
		return err
	}
	now := time.Now().UTC()
	duration := now.Sub(t.Record.StartedAt).Milliseconds()
	t.Record.Status = StatusFailed
	t.Record.FinishReason = FinishError
	t.Record.FinishedAt = &now
	t.Record.DurationMs = &duration
	t.Record.CostUnknown = true
	t.EventType = "turn.failed"
	t.ErrorCode = "owner_lease_expired"
	recoveredUsage := map[string]any{"input_tokens": t.Record.Usage.PromptTokens, "output_tokens": t.Record.Usage.CompletionTokens, "duration_ms": duration, "sprite_ms": t.Record.Usage.SpriteCPUMs, "sprite_ram_gb_ms": t.Record.Usage.SpriteRAMGBMs, "tool_calls": t.Record.Usage.ToolCalls, "cost_usd": nil, "billing": map[string]string{"status": "inactive"}, "usage_cost": snapshot}
	chatUsage := map[string]any{"input_tokens": t.Record.Usage.PromptTokens, "output_tokens": t.Record.Usage.CompletionTokens, "duration_ms": duration, "sprite_ms": t.Record.Usage.SpriteCPUMs, "sprite_ram_gb_ms": t.Record.Usage.SpriteRAMGBMs, "tool_calls": t.Record.Usage.ToolCalls, "cost_usd": nil}
	var previousInput, previousOutput, previousDuration, previousSprite, previousRAM int64
	if err = tx.QueryRow(ctx, `SELECT COALESCE(SUM((usage->>'prompt_tokens')::bigint),0),COALESCE(SUM((usage->>'completion_tokens')::bigint),0),COALESCE(SUM(duration_ms),0),COALESCE(SUM((usage->>'sprite_cpu_ms')::bigint),0),COALESCE(SUM((usage->>'sprite_ram_gb_ms')::bigint),0) FROM completions WHERE project_id=$1 AND workspace_id=$2 AND chat_id=$3 AND id<>$4 AND status<>'running'`, t.Record.ProjectID, t.Record.WorkspaceID, t.Record.ChatID, t.Claim.TurnID).Scan(&previousInput, &previousOutput, &previousDuration, &previousSprite, &previousRAM); err != nil {
		return err
	}
	chatUsage["input_tokens"] = previousInput + int64(t.Record.Usage.PromptTokens)
	chatUsage["output_tokens"] = previousOutput + int64(t.Record.Usage.CompletionTokens)
	chatUsage["duration_ms"] = previousDuration + duration
	chatUsage["sprite_ms"] = previousSprite + t.Record.Usage.SpriteCPUMs
	chatUsage["sprite_ram_gb_ms"] = previousRAM + t.Record.Usage.SpriteRAMGBMs
	acceptedVersion := t.Record.ProtocolVersion
	if acceptedVersion == 0 {
		acceptedVersion = protocol.Legacy
	}
	terminalData := map[string]any{"turn_id": t.Claim.TurnID, "code": t.ErrorCode, "message": "turn interrupted by gateway restart", "cost": nil, "usage": recoveredUsage, "chat_cost": nil, "chat_usage": chatUsage}
	if t.Record.Anonymize {
		terminalData["anonymize"] = true
		terminalData["dictionary_revision"] = t.Record.DictionaryRevision
	}
	t.Payload = mustJSON(map[string]any{"v": protocol.Current, "accepted_protocol_version": acceptedVersion, "event_id": usage.ID("evt_"), "event_type": t.EventType, "occurred_at": now, "data": terminalData})
	if t.Claim.ExecutionKind == "task" {
		t.EventType = "task.failed"
		taskData := map[string]any{"task_id": t.Claim.TurnID, "code": t.ErrorCode, "message": "task interrupted by gateway restart; outcome uncertain", "usage": recoveredUsage}
		if t.Record.Anonymize {
			taskData["anonymize"] = true
			taskData["dictionary_revision"] = t.Record.DictionaryRevision
		}
		t.Payload = mustJSON(map[string]any{"v": protocol.Current, "accepted_protocol_version": acceptedVersion, "event_id": usage.ID("evt_"), "event_type": t.EventType, "occurred_at": now, "data": taskData})
	}
	_, err = tx.Exec(ctx, `UPDATE execution_turn_journal SET fence=fence+1,status='failed',finished_at=$2,terminal_event_type=$3,terminal_payload=$4,completion_payload=$5,error_code=$6,updated_at=clock_timestamp() WHERE turn_id=$1 AND project_id=$7 AND api_key_id=$8`, t.Claim.TurnID, now, t.EventType, []byte(t.Payload), mustJSON(t.Record), t.ErrorCode, t.Record.ProjectID, t.Record.APIKeyID)
	if err != nil {
		return err
	}
	if err = NewPGWriter(tx).Write(ctx, t.Record); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

func (j *Journal) TerminalSnapshot(ctx context.Context, id, projectID, apiKeyID, workspace, chat, team string) ([]byte, error) {
	tx, err := j.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var raw []byte
	err = tx.QueryRow(ctx, `SELECT terminal_payload FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4 AND chat_id=$5 AND team_id=$6 AND status<>'running'`, id, projectID, apiKeyID, workspace, chat, team).Scan(&raw)
	return raw, err
}
func (j *Journal) checkTerminalClaim(ctx context.Context, t Terminal) error {
	tx, err := j.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var token, status, kind string
	var fence int64
	err = tx.QueryRow(ctx, `SELECT claim_token,fence,status,execution_kind FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3 AND workspace_id=$4 AND chat_id=$5 AND team_id=$6 FOR UPDATE`, t.Claim.TurnID, t.Record.ProjectID, t.Record.APIKeyID, t.Record.WorkspaceID, t.Record.ChatID, t.Record.TeamID).Scan(&token, &fence, &status, &kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrTurnClaim
	}
	if err != nil {
		return err
	}
	if token != t.Claim.Token || fence != t.Claim.Fence || !matchingExecutionKind(kind, t.Claim.ExecutionKind) {
		return ErrTurnClaim
	}
	if status != "running" {
		return nil
	}
	var live bool
	if err = tx.QueryRow(ctx, `SELECT lease_expires_at>clock_timestamp() FROM execution_turn_journal WHERE turn_id=$1 AND project_id=$2 AND api_key_id=$3`, t.Claim.TurnID, t.Claim.ProjectID, t.Claim.APIKeyID).Scan(&live); err != nil {
		return err
	}
	if !live {
		return ErrTurnClaim
	}
	return nil
}

func (j *Journal) AcceptTask(ctx context.Context, r Record) (Claim, error) {
	return j.accept(ctx, r, "", nil, "task", false)
}

func matchingExecutionKind(stored, claimed string) bool {
	if stored == "" {
		stored = "turn"
	}
	if claimed == "" {
		claimed = "turn"
	}
	return stored == claimed
}
