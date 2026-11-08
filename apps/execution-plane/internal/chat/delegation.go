package chat

import (
	"context"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"strings"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

type Delegation struct {
	StrictModel  bool   `json:"strict_model,omitempty"`
	NotifyOrigin *bool  `json:"notify_origin,omitempty"`
	EventID      string `json:"event_id"`
	OriginTurnID string `json:"origin_turn_id"`
	TargetChatID string `json:"target_chat_id"`
	Prompt       string `json:"prompt"`
}

type DelegationReceipt struct {
	TaskID       string `json:"task_id"`
	TargetChatID string `json:"target_chat_id"`
	TurnID       string `json:"turn_id"`
}

type delegationRecord struct {
	executionCtx context.Context
	input        Delegation
	receipt      DelegationReceipt
}

func (m *Manager) Delegate(ctx context.Context, projectID, workspaceID, originChatID string, d Delegation) (DelegationReceipt, error) {
	if d.EventID == "" || d.OriginTurnID == "" || d.TargetChatID == originChatID || strings.TrimSpace(d.Prompt) == "" {
		return DelegationReceipt{}, ErrInvalidDelegation
	}
	notify := d.NotifyOrigin == nil || *d.NotifyOrigin
	d.NotifyOrigin = &notify
	origin, err := m.GetOrCreate(ctx, projectID, workspaceID, originChatID)
	if err != nil {
		return DelegationReceipt{}, err
	}
	target, err := m.GetOrCreate(ctx, projectID, workspaceID, d.TargetChatID)
	if err != nil {
		return DelegationReceipt{}, err
	}
	origin.deliveryMu.Lock()
	defer origin.deliveryMu.Unlock()
	origin.mu.Lock()
	if previous, ok := origin.delegations[d.EventID]; ok {
		origin.mu.Unlock()
		if !sameDelegation(previous.input, d) {
			return DelegationReceipt{}, ErrDeliveryConflict
		}
		return previous.receipt, nil
	}
	if !origin.knownTurns[d.OriginTurnID] {
		origin.mu.Unlock()
		return DelegationReceipt{}, ErrInvalidDelegation
	}
	if len(origin.delegations) >= 10000 || len(origin.tasks) >= 10000 {
		origin.mu.Unlock()
		return DelegationReceipt{}, ErrDeliveryFull
	}
	parentJob := origin.turnJobs[d.OriginTurnID]
	if parentJob != nil && (parentJob.terminal || !parentJob.running || parentJob.turnID != d.OriginTurnID || !origin.turnInProgress || origin.currentTurnID != d.OriginTurnID) {
		origin.mu.Unlock()
		return DelegationReceipt{}, ErrInvalidDelegation
	}
	taskID := orchestrator.NewCompletionID()
	job := &delegatedJob{executionCtx: auth.CopyReauthorization(ctx, context.WithoutCancel(ctx)), strictModel: d.StrictModel, id: taskID, origin: origin, initialTurnID: taskID, prompt: d.Prompt, running: true, pending: make(map[string]bool)}
	receipt := DelegationReceipt{TaskID: taskID, TargetChatID: d.TargetChatID, TurnID: taskID}
	if origin.tasks == nil {
		origin.tasks = make(map[string]*taskRecord)
	}
	origin.tasks[taskID] = &taskRecord{executionCtx: auth.CopyReauthorization(ctx, context.WithoutCancel(ctx)), TaskSnapshot: TaskSnapshot{TaskID: taskID, OriginTurnID: d.OriginTurnID, TargetChatID: d.TargetChatID, Status: "running"}, job: parentJob, description: d.Prompt, suppressNotification: !notify, cancelWithActor: func(actor string) { target.cancelDelegatedJobWithActor(taskID, false, actor) }, cancel: func() { target.cancelDelegatedJob(taskID, false) }}
	if parentJob != nil {
		parentJob.pending[taskID] = true
	}
	origin.mu.Unlock()
	target.mu.Lock()
	if target.jobs == nil {
		target.jobs = make(map[string]*delegatedJob)
	}
	if len(target.jobs) >= 10000 {
		err = ErrDeliveryFull
	} else {
		target.jobs[taskID] = job
	}
	target.mu.Unlock()
	if err == nil && !target.deliveryMu.TryLock() {
		err = ErrTurnInProgress
	} else if err == nil {
		err = target.startTurnWithOptions(ctx, d.Prompt, nil, turnOptions{strictModel: d.StrictModel, turnID: taskID, role: "system", job: job, finish: func(turnID, output, eventType string) { target.finishJobTurn(job, turnID, output, eventType) }})
		target.deliveryMu.Unlock()
	}
	origin.mu.Lock()
	if err != nil {
		delete(origin.tasks, taskID)
		if parentJob != nil {
			delete(parentJob.pending, taskID)
		}
		origin.mu.Unlock()
		target.mu.Lock()
		delete(target.jobs, taskID)
		target.mu.Unlock()
		if parentJob != nil {
			origin.advanceJob(parentJob)
		}
		return DelegationReceipt{}, err
	}
	if origin.delegations == nil {
		origin.delegations = make(map[string]delegationRecord)
	}
	origin.delegations[d.EventID] = delegationRecord{executionCtx: ctx, input: d, receipt: receipt}
	origin.mu.Unlock()
	return receipt, nil
}

func sameDelegation(a, b Delegation) bool {
	aNotify := a.NotifyOrigin == nil || *a.NotifyOrigin
	bNotify := b.NotifyOrigin == nil || *b.NotifyOrigin
	return a.EventID == b.EventID && a.OriginTurnID == b.OriginTurnID && a.TargetChatID == b.TargetChatID && a.Prompt == b.Prompt && aNotify == bNotify && a.StrictModel == b.StrictModel
}
