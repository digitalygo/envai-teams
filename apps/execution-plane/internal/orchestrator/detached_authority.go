package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
)

type detachedJournal interface {
	AcceptTask(context.Context, completions.Record) (completions.Claim, error)
	Renew(context.Context, completions.Claim) error
	RevokeTaskAuthority(context.Context, completions.Claim) error
	Finish(context.Context, completions.Terminal) error
}

type detachedAuthority struct {
	journal    detachedJournal
	claim      completions.Claim
	userID     string
	once       sync.Once
	revokeOnce sync.Once
	revokeErr  error
	done       chan struct{}
	err        error
}

func (rt *Runtime) prepareDetachedAuthority(st *turnState, child *childTask) (*detachedAuthority, error) {
	if rt.taskJournal == nil {
		if rt.wikiService() != nil {
			return nil, errors.New("detached wiki authority requires the execution journal")
		}
		return nil, nil
	}
	child.completion.ProtocolVersion = st.req.ProtocolVersion
	claim, err := rt.taskJournal.AcceptTask(st.ctx, RecordFromCompletion(*child.completion, st.req.UserID))
	if err != nil {
		return nil, err
	}
	st.req.Claim = &claim
	st.req.InputID = ""
	st.req.ContextSnapshot = nil
	authority := &detachedAuthority{journal: rt.taskJournal, claim: claim, userID: st.req.UserID, done: make(chan struct{})}
	scope, _ := usage.FromContext(st.ctx)
	scope.ClaimToken, scope.ClaimFence = claim.Token, claim.Fence
	st.ctx = usage.WithScope(st.ctx, scope)
	if filesystem, ok := st.fs.(*wiki.Filesystem); ok {
		rebound := *filesystem
		rebound.Actor = st.wikiActor()
		st.fs = &rebound
	}
	return authority, nil
}

func (a *detachedAuthority) finish(ctx context.Context, completion Completion) error {
	a.once.Do(func() {
		defer close(a.done)
		kind := "task.completed"
		if completion.Status == StatusCanceled {
			kind = "task.cancelled"
		} else if completion.Status != StatusSucceeded {
			kind = "task.failed"
		}
		event := NewEvent(kind, nil, map[string]any{"task_id": completion.ID, "status": completion.Status, "usage": usageMap(&completion, completion.Usage)})
		payload, _ := json.Marshal(map[string]any{"v": event.V, "accepted_protocol_version": completion.ProtocolVersion, "event_id": event.ID, "event_type": kind, "occurred_at": event.Timestamp, "data": event.Payload})
		commitCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		a.err = a.journal.Finish(commitCtx, completions.Terminal{Claim: a.claim, Record: RecordFromCompletion(completion, a.userID), EventType: kind, Payload: payload})
	})
	<-a.done
	return a.err
}

func (rt *Runtime) watchDetachedAuthority(st *turnState, authority *detachedAuthority, cancel context.CancelFunc) {
	go func() {
		interval := rt.journalInterval
		if interval <= 0 {
			interval = 20 * time.Second
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-authority.done:
				return
			case <-st.ctx.Done():
				_ = authority.revoke(st.ctx)
				return
			case <-ticker.C:
				renewCtx, renewCancel := context.WithTimeout(context.Background(), 10*time.Second)
				err := authority.journal.Renew(renewCtx, authority.claim)
				renewCancel()
				if err != nil {
					cancel()
				}
			}
		}
	}()
}

func (a *detachedAuthority) revoke(ctx context.Context) error {
	a.revokeOnce.Do(func() {
		revokeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		a.revokeErr = a.journal.RevokeTaskAuthority(revokeCtx, a.claim)
	})
	return a.revokeErr
}
