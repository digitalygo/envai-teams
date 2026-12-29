package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

func (rt *Runtime) SetJournal(j *completions.Journal) {
	rt.journal = j
	rt.taskJournal = nil
	if j != nil {
		rt.taskJournal = j
	}
}
func (rt *Runtime) AcceptTurn(ctx context.Context, req CompletionRequest) (*completions.Claim, error) {
	rt.mu.Lock()
	admission := rt.turnAdmission
	rt.mu.Unlock()
	if admission != nil {
		return admission(ctx, req)
	}
	if req.ProtocolVersion == 0 {
		req.ProtocolVersion = protocol.Current
	}
	if req.ProtocolVersion != protocol.Current {
		return nil, protocol.ErrUpgradeRequired
	}
	if rt.journal == nil {
		if req.InputID != "" {
			return nil, completions.ErrTurnClaim
		}
		return nil, nil
	}
	record := completions.Record{ProtocolVersion: req.ProtocolVersion, ID: req.CompletionID, ProjectID: req.ProjectID, APIKeyID: req.APIKeyID, WorkspaceID: req.WorkspaceID, ChatID: req.ChatID, TeamID: req.TeamID, StartedAt: time.Now().UTC(), Status: StatusRunning, CostUnknown: true, Anonymize: req.Anonymize, ContextDigest: req.ContextDigest, ContextSummary: req.ContextSummary}
	var claim completions.Claim
	var err error
	if req.InputID != "" {
		if req.Anonymize {
			claim, err = rt.journal.AcceptProtectedInput(ctx, record, req.InputID)
		} else {
			claim, err = rt.journal.AcceptInput(ctx, record, req.InputID, req.ContextSnapshot)
		}
	} else {
		claim, err = rt.journal.Accept(ctx, record)
	}
	if err != nil {
		return nil, err
	}
	return &claim, nil
}
func (rt *Runtime) prepareJournal(ctx context.Context, req *CompletionRequest, parent *Completion) error {
	if rt.journal == nil {
		if opener, ok := rt.usageReporter.(interface {
			OpenScope(context.Context, usage.Scope) error
		}); ok {
			return opener.OpenScope(ctx, usage.Scope{ProjectID: req.ProjectID, APIKeyID: req.APIKeyID, WorkspaceID: req.WorkspaceID, ChatID: req.ChatID, OriginType: "turn", OriginID: parent.ID})
		}
		return nil
	}
	if req.Claim == nil {
		req.CompletionID = parent.ID
		claim, err := rt.AcceptTurn(ctx, *req)
		if err != nil {
			return err
		}
		req.Claim = claim
	}
	if req.Claim.TurnID != parent.ID || req.Claim.ProtocolVersion != req.ProtocolVersion {
		return completions.ErrTurnClaim
	}
	parent.StartedAt = req.Claim.StartedAt
	return nil
}
func (rt *Runtime) journalLifecycle(st *turnState, claim *completions.Claim) {
	if rt.journal == nil || claim == nil {
		return
	}
	st.lifecycle.persistTerminal = func(parent *Completion, event Event) error {
		payload, err := json.Marshal(map[string]any{"v": event.V, "accepted_protocol_version": parent.ProtocolVersion, "event_id": event.ID, "event_type": event.Type, "occurred_at": event.Timestamp, "data": event.Payload})
		if err != nil {
			return err
		}
		code, _ := event.Payload["code"].(string)
		ctx, cancel := context.WithTimeout(context.WithoutCancel(st.lifecycle.ctx), 10*time.Second)
		defer cancel()
		return rt.journal.Finish(ctx, completions.Terminal{Claim: *claim, Record: RecordFromCompletion(*parent), EventType: event.Type, Payload: payload, ErrorCode: code})
	}
	go func() {
		interval := rt.journalInterval
		if interval <= 0 {
			interval = 20 * time.Second
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-st.lifecycle.done():
				return
			case <-ticker.C:
				select {
				case <-st.lifecycle.done():
					return
				default:
				}
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				err := rt.journal.Renew(ctx, *claim)
				cancel()
				if err != nil {
					st.lifecycle.requestInterrupt(turnOutcome{status: StatusFailed, reason: FinishError, code: "turn_lease_lost", message: "turn ownership could not be renewed"})
					st.cancel()
					return
				}
			}
		}
	}()
}

func (rt *Runtime) HasJournal() bool { return rt.journal != nil }

func (rt *Runtime) RenewClaim(ctx context.Context, claim *completions.Claim) error {
	if claim == nil {
		return completions.ErrTurnClaim
	}
	if rt.journal == nil {
		return nil
	}
	return rt.journal.Renew(ctx, *claim)
}
func explicitZeroDictionaryRevision(payload map[string]any) bool {
	revision, present := payload["dictionary_revision"]
	if !present {
		return false
	}
	value, numeric := revision.(float64)
	return numeric && value == 0
}

func (rt *Runtime) RecoverTerminal(ctx context.Context, req CompletionRequest) (Event, error) {
	_ = rt.journal.Recover(ctx)
	raw, err := rt.journal.TerminalSnapshot(ctx, req.CompletionID, req.ProjectID, req.APIKeyID, req.WorkspaceID, req.ChatID, req.TeamID)
	if err != nil {
		return Event{}, err
	}
	var snapshot struct {
		Version int            `json:"v"`
		ID      string         `json:"event_id"`
		Type    string         `json:"event_type"`
		Time    time.Time      `json:"occurred_at"`
		Payload map[string]any `json:"data"`
	}
	if err = json.Unmarshal(raw, &snapshot); err != nil {
		return Event{}, err
	}
	if snapshot.ID == "" || snapshot.Time.IsZero() || (snapshot.Type != EventTurnCompleted && snapshot.Type != EventTurnCancelled && snapshot.Type != EventTurnFailed) || snapshot.Payload["turn_id"] != req.CompletionID {
		return Event{}, protocol.ErrInvalidSnapshot
	}
	if snapshot.Version == 0 {
		snapshot.Version = protocol.Legacy
	}
	if (snapshot.Version != protocol.Legacy && snapshot.Version != protocol.Current) || (snapshot.Version == protocol.Legacy && !protocol.LegacyCosts(snapshot.Type, snapshot.Payload)) {
		return Event{}, protocol.ErrInvalidSnapshot
	}
	event := Event{V: snapshot.Version, ID: snapshot.ID, Type: snapshot.Type, Timestamp: snapshot.Time, Payload: snapshot.Payload}
	if anonymize, _ := event.Payload["anonymize"].(bool); anonymize {
		rt.mu.Lock()
		service := rt.piiService
		rt.mu.Unlock()
		if service == nil {
			return Event{}, pii.ErrInvalidConfig
		}
		state, recoverErr := service.Recover(ctx, pii.Scope{ProjectID: req.ProjectID, WorkspaceID: req.WorkspaceID, ChatID: req.ChatID}, req.CompletionID)
		if recoverErr != nil {
			if !errors.Is(recoverErr, pii.ErrNotFound) || !explicitZeroDictionaryRevision(event.Payload) {
				return Event{}, recoverErr
			}
			event.Payload["dictionary_delta"] = map[string]string{}
			event.Payload["dictionary_revision"] = int64(0)
		} else {
			event.Payload["dictionary_delta"] = state.Delta
			event.Payload["dictionary_revision"] = state.Revision
		}
	}
	if event.V == protocol.Legacy {
		validation := event
		validation.ChatID = req.ChatID
		validation.TurnID = &req.CompletionID
		validation.Seq = 1
		if !protocol.LegacyEvent(validation) {
			return Event{}, protocol.ErrInvalidSnapshot
		}
	}
	return event, nil
}
