package completions

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/jackc/pgx/v5"
)

var ErrTurnClaim = errors.New("completions: turn claim unavailable")
var ErrTurnPending = errors.New("completions: authoritative terminal commit pending")

type Claim struct {
	ExecutionKind   string `json:"execution_kind,omitempty"`
	Replayed        bool
	ProtocolVersion int `json:"protocol_version,omitempty"`
	TurnID          string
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
	return j.accept(ctx, r, "", nil, "turn")
}

func (j *Journal) AcceptInput(ctx context.Context, r Record, inputID string, snapshot []byte) (Claim, error) {
	return j.accept(ctx, r, inputID, snapshot, "turn")
}

func (j *Journal) accept(ctx context.Context, r Record, inputID string, snapshot []byte, kind string) (Claim, error) {
	if r.ProtocolVersion == 0 {
		r.ProtocolVersion = protocol.Current
	}
	if r.ProtocolVersion != protocol.Current {
		return Claim{}, protocol.ErrUpgradeRequired
	}
	claim := Claim{ExecutionKind: kind, ProtocolVersion: r.ProtocolVersion, TurnID: r.ID, Token: usage.ID("claim_"), Fence: 1, StartedAt: r.StartedAt}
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
	err = tx.QueryRow(ctx, `SELECT id FROM chats WHERE id=$1 AND user_id=$2 AND workspace_id=$3 AND team_id=$4 FOR UPDATE`, r.ChatID, r.UserID, r.WorkspaceID, r.TeamID).Scan(&chat)
	if err != nil {
		return Claim{}, ErrTurnClaim
	}
	if inputID != "" {
		var accepted *time.Time
		var manifest []byte
		var retention int
		if err = tx.QueryRow(ctx, `SELECT accepted_at,manifest,retention_days FROM chat_message_inputs WHERE id=$1 AND turn_id=$2 AND chat_id=$3 AND user_id=$4 AND workspace_id=$5 AND snapshot_state='ready' FOR UPDATE`, inputID, r.ID, r.ChatID, r.UserID, r.WorkspaceID).Scan(&accepted, &manifest, &retention); err != nil {
			return Claim{}, ErrTurnClaim
		}
		if accepted != nil {
			return Claim{TurnID: r.ID, Replayed: true}, nil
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
			if err = tx.QueryRow(ctx, `SELECT id FROM chat_attachments WHERE id=$1 AND chat_id=$2 AND user_id=$3 AND workspace_id=$4 AND source_revision=$5 AND lifecycle='ready' AND withdrawn_at IS NULL AND expires_at>clock_timestamp() FOR SHARE`, file.ID, r.ChatID, r.UserID, r.WorkspaceID, file.Revision).Scan(&id); err != nil {
				return Claim{}, ErrTurnClaim
			}
			if retention < 1 || retention > 3650 {
				return Claim{}, ErrTurnClaim
			}
			if _, err = tx.Exec(ctx, `UPDATE chat_attachments SET attached_at=COALESCE(attached_at,clock_timestamp()),expires_at=clock_timestamp()+make_interval(days=>$2),updated_at=clock_timestamp() WHERE id=$1`, file.ID, retention); err != nil {
				return Claim{}, err
			}
		}
		if err = j.Spool.Put(ctx, "turn_"+r.ID, Terminal{Claim: claim, Record: r}); err != nil {
			return Claim{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE chat_message_inputs SET accepted_at=clock_timestamp(),updated_at=clock_timestamp() WHERE id=$1`, inputID); err != nil {
			return Claim{}, err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO chat_contexts(chat_id,workspace_id,context,updated_at) VALUES($1,$2,$3,clock_timestamp()) ON CONFLICT(chat_id) DO UPDATE SET context=EXCLUDED.context,updated_at=EXCLUDED.updated_at`, r.ChatID, r.WorkspaceID, snapshot); err != nil {
			return Claim{}, err
		}
	}
	query := `INSERT INTO execution_turn_journal(turn_id,chat_id,user_id,workspace_id,team_id,claim_token,fence,lease_expires_at,status,started_at,completion_payload,execution_kind,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,1,clock_timestamp()+interval '90 seconds','running',$7,$8,$9,clock_timestamp(),clock_timestamp())`
	_, err = tx.Exec(ctx, query, r.ID, r.ChatID, r.UserID, r.WorkspaceID, r.TeamID, claim.Token, r.StartedAt, mustJSON(r), kind)
	if err != nil {
		return Claim{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO ai_usage_scopes(id,user_id,workspace_id,origin_type,origin_id,chat_id,status,revision,created_at,updated_at) VALUES($1,$2,$3,'turn',$4,$5,'open',1,clock_timestamp(),clock_timestamp())`, usage.ID("usc_"), r.UserID, r.WorkspaceID, r.ID, r.ChatID)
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
	err = tx.QueryRow(ctx, `SELECT claim_token,fence FROM execution_turn_journal WHERE turn_id=$1 AND status='running' FOR UPDATE`, c.TurnID).Scan(&token, &fence)
	if err != nil || token != c.Token || fence != c.Fence {
		return ErrTurnClaim
	}
	err = tx.QueryRow(ctx, `SELECT lease_expires_at>clock_timestamp() FROM execution_turn_journal WHERE turn_id=$1`, c.TurnID).Scan(&live)
	if err != nil {
		return err
	}
	if !live {
		return ErrTurnClaim
	}
	_, err = tx.Exec(ctx, `UPDATE execution_turn_journal SET lease_expires_at=clock_timestamp()+interval '90 seconds',updated_at=clock_timestamp() WHERE turn_id=$1`, c.TurnID)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func (j *Journal) Finish(ctx context.Context, t Terminal) error {
	if t.Record.ProtocolVersion == 0 {
		t.Record.ProtocolVersion = t.Claim.ProtocolVersion
	}
	if err := j.checkTerminalClaim(ctx, t); errors.Is(err, ErrTurnClaim) {
		return err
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
	err = tx.QueryRow(ctx, `SELECT claim_token,fence,status,terminal_payload,execution_kind FROM execution_turn_journal WHERE turn_id=$1 AND user_id=$2 AND workspace_id=$3 AND chat_id=$4 AND team_id=$5 FOR UPDATE`, t.Claim.TurnID, t.Record.UserID, t.Record.WorkspaceID, t.Record.ChatID, t.Record.TeamID).Scan(&token, &fence, &status, &existing, &kind)
	if err != nil {
		return err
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
	if err = tx.QueryRow(ctx, `SELECT lease_expires_at>clock_timestamp() FROM execution_turn_journal WHERE turn_id=$1`, t.Claim.TurnID).Scan(&live); err != nil {
		return err
	}
	if !live && !recovery {
		return ErrTurnClaim
	}
	if err = j.writeTerminal(ctx, tx, t); err != nil {
		return err
	}
	if !recovery {
		if err = tx.QueryRow(ctx, `SELECT lease_expires_at>clock_timestamp() FROM execution_turn_journal WHERE turn_id=$1`, t.Claim.TurnID).Scan(&live); err != nil {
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
	_, err = tx.Exec(ctx, `UPDATE execution_turn_journal SET status=$2,finished_at=$3,terminal_event_type=$4,terminal_payload=$5,completion_payload=$6,error_code=NULLIF($7,''),updated_at=clock_timestamp() WHERE turn_id=$1`, t.Claim.TurnID, terminalStatus, t.Record.FinishedAt, t.EventType, []byte(t.Payload), mustJSON(t.Record), t.ErrorCode)
	if err != nil {
		return err
	}
	if err = NewPGWriter(tx).Write(ctx, t.Record); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE ai_usage_scopes SET close_requested_at=COALESCE(close_requested_at,clock_timestamp()),status=CASE WHEN EXISTS(SELECT 1 FROM ai_invocations i WHERE i.origin_type='turn' AND i.origin_id=$1 AND i.status IN ('prepared','submitting','running')) THEN 'open' ELSE 'closed' END,revision=revision+1,updated_at=clock_timestamp() WHERE origin_type='turn' AND origin_id=$1 AND user_id=$2 AND workspace_id=$3`, t.Claim.TurnID, t.Record.UserID, t.Record.WorkspaceID)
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
			err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM execution_turn_journal WHERE turn_id=$1 AND status='running')`, terminal.Claim.TurnID).Scan(&running)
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
	tx, err := j.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rows, err := tx.Query(ctx, `SELECT turn_id,claim_token,fence,completion_payload,execution_kind FROM execution_turn_journal WHERE status='running' AND lease_expires_at<=clock_timestamp() ORDER BY lease_expires_at,turn_id LIMIT 100`)
	if err != nil {
		return err
	}
	var terminals []Terminal
	for rows.Next() {
		var t Terminal
		var record []byte
		if err = rows.Scan(&t.Claim.TurnID, &t.Claim.Token, &t.Claim.Fence, &record, &t.Claim.ExecutionKind); err != nil {
			rows.Close()
			return err
		}
		if err = json.Unmarshal(record, &t.Record); err != nil {
			rows.Close()
			return err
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
			return readErr
		}
		if err = j.recoverExpiredTurn(ctx, t, raw); err != nil {
			return err
		}
	}
	return nil
}

func validSpoolTerminal(key string, t Terminal) bool {
	if t.Claim.ExecutionKind != "" && t.Claim.ExecutionKind != "turn" && t.Claim.ExecutionKind != "task" {
		return false
	}
	if key != "turn_"+t.Claim.TurnID || t.Record.ID != t.Claim.TurnID || t.Claim.Token == "" || t.Claim.Fence < 1 || t.Record.UserID == "" || t.Record.WorkspaceID == "" || t.Record.ChatID == "" || t.Record.TeamID == "" {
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
	err = tx.QueryRow(ctx, `SELECT claim_token,fence FROM execution_turn_journal WHERE turn_id=$1 AND status='running' AND lease_expires_at<=clock_timestamp() FOR UPDATE SKIP LOCKED`, t.Claim.TurnID).Scan(&token, &fence)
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
		if decodeErr := json.Unmarshal(raw, &known); decodeErr == nil && validSpoolTerminal("turn_"+t.Claim.TurnID, known) && known.EventType != "" && known.Claim.TurnID == t.Claim.TurnID && known.Claim.Token == t.Claim.Token && known.Claim.Fence == t.Claim.Fence && known.Record.UserID == t.Record.UserID && known.Record.WorkspaceID == t.Record.WorkspaceID && known.Record.ChatID == t.Record.ChatID && known.Record.TeamID == t.Record.TeamID {
			if err = j.writeTerminal(ctx, tx, known); err != nil {
				return err
			}
			return tx.Commit(ctx)
		}
	}
	_, err = tx.Exec(ctx, `UPDATE ai_usage_scopes SET close_requested_at=COALESCE(close_requested_at,clock_timestamp()),status=CASE WHEN EXISTS(SELECT 1 FROM ai_invocations i WHERE i.origin_type='turn' AND i.origin_id=$1 AND i.status IN ('prepared','submitting','running')) THEN 'open' ELSE 'closed' END,revision=revision+1,updated_at=clock_timestamp() WHERE origin_type='turn' AND origin_id=$1 AND user_id=$2 AND workspace_id=$3`, t.Claim.TurnID, t.Record.UserID, t.Record.WorkspaceID)
	if err != nil {
		return err
	}
	snapshot, err := usage.ReadSummary(ctx, tx, usage.Scope{UserID: t.Record.UserID, WorkspaceID: t.Record.WorkspaceID, ChatID: t.Record.ChatID, OriginType: "turn", OriginID: t.Claim.TurnID})
	if err != nil {
		return err
	}
	if err = tx.QueryRow(ctx, `SELECT COALESCE(SUM((usage->>'input_tokens')::bigint),0),COALESCE(SUM((usage->>'output_tokens')::bigint),0) FROM ai_invocations WHERE origin_type='turn' AND origin_id=$1 AND user_id=$2 AND workspace_id=$3`, t.Claim.TurnID, t.Record.UserID, t.Record.WorkspaceID).Scan(&t.Record.Usage.PromptTokens, &t.Record.Usage.CompletionTokens); err != nil {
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
	if err = tx.QueryRow(ctx, `SELECT COALESCE(SUM((usage->>'prompt_tokens')::bigint),0),COALESCE(SUM((usage->>'completion_tokens')::bigint),0),COALESCE(SUM(duration_ms),0),COALESCE(SUM((usage->>'sprite_cpu_ms')::bigint),0),COALESCE(SUM((usage->>'sprite_ram_gb_ms')::bigint),0) FROM completions WHERE user_id=$1 AND workspace_id=$2 AND chat_id=$3 AND id<>$4 AND status<>'running'`, t.Record.UserID, t.Record.WorkspaceID, t.Record.ChatID, t.Claim.TurnID).Scan(&previousInput, &previousOutput, &previousDuration, &previousSprite, &previousRAM); err != nil {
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
	t.Payload = mustJSON(map[string]any{"v": protocol.Current, "accepted_protocol_version": acceptedVersion, "event_id": usage.ID("evt_"), "event_type": t.EventType, "occurred_at": now, "data": map[string]any{"turn_id": t.Claim.TurnID, "code": t.ErrorCode, "message": "turn interrupted by gateway restart", "cost": nil, "usage": recoveredUsage, "chat_cost": nil, "chat_usage": chatUsage}})
	if t.Claim.ExecutionKind == "task" {
		t.EventType = "task.failed"
		t.Payload = mustJSON(map[string]any{"v": protocol.Current, "accepted_protocol_version": acceptedVersion, "event_id": usage.ID("evt_"), "event_type": t.EventType, "occurred_at": now, "data": map[string]any{"task_id": t.Claim.TurnID, "code": t.ErrorCode, "message": "task interrupted by gateway restart; outcome uncertain", "usage": recoveredUsage}})
	}
	_, err = tx.Exec(ctx, `UPDATE execution_turn_journal SET fence=fence+1,status='failed',finished_at=$2,terminal_event_type=$3,terminal_payload=$4,completion_payload=$5,error_code=$6,updated_at=clock_timestamp() WHERE turn_id=$1`, t.Claim.TurnID, now, t.EventType, []byte(t.Payload), mustJSON(t.Record), t.ErrorCode)
	if err != nil {
		return err
	}
	if err = NewPGWriter(tx).Write(ctx, t.Record); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

func (j *Journal) TerminalSnapshot(ctx context.Context, id, user, workspace, chat, team string) ([]byte, error) {
	tx, err := j.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var raw []byte
	err = tx.QueryRow(ctx, `SELECT terminal_payload FROM execution_turn_journal WHERE turn_id=$1 AND user_id=$2 AND workspace_id=$3 AND chat_id=$4 AND team_id=$5 AND status<>'running'`, id, user, workspace, chat, team).Scan(&raw)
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
	err = tx.QueryRow(ctx, `SELECT claim_token,fence,status,execution_kind FROM execution_turn_journal WHERE turn_id=$1 AND user_id=$2 AND workspace_id=$3 AND chat_id=$4 AND team_id=$5 FOR UPDATE`, t.Claim.TurnID, t.Record.UserID, t.Record.WorkspaceID, t.Record.ChatID, t.Record.TeamID).Scan(&token, &fence, &status, &kind)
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
	if err = tx.QueryRow(ctx, `SELECT lease_expires_at>clock_timestamp() FROM execution_turn_journal WHERE turn_id=$1`, t.Claim.TurnID).Scan(&live); err != nil {
		return err
	}
	if !live {
		return ErrTurnClaim
	}
	return nil
}

func (j *Journal) AcceptTask(ctx context.Context, r Record) (Claim, error) {
	return j.accept(ctx, r, "", nil, "task")
}

func matchingExecutionKind(stored, claimed string) bool {
	if claimed == "" {
		claimed = "turn"
	}
	return stored == claimed
}
