package chat

import (
	"context"
	"strings"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

type Delegation struct {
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
	input   Delegation
	receipt DelegationReceipt
}

func (m *Manager) Delegate(ctx context.Context, userID, workspaceID, originChatID string, d Delegation) (DelegationReceipt, error) {
	if d.EventID == "" || d.OriginTurnID == "" || d.TargetChatID == originChatID || strings.TrimSpace(d.Prompt) == "" {
		return DelegationReceipt{}, ErrInvalidDelegation
	}
	origin, err := m.GetOrCreate(ctx, userID, workspaceID, originChatID)
	if err != nil {
		return DelegationReceipt{}, err
	}
	target, err := m.GetOrCreate(ctx, userID, workspaceID, d.TargetChatID)
	if err != nil {
		return DelegationReceipt{}, err
	}
	origin.deliveryMu.Lock()
	defer origin.deliveryMu.Unlock()
	origin.mu.Lock()
	if previous, ok := origin.delegations[d.EventID]; ok {
		origin.mu.Unlock()
		if previous.input != d {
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
	taskID := orchestrator.NewCompletionID()
	receipt := DelegationReceipt{TaskID: taskID, TargetChatID: d.TargetChatID, TurnID: taskID}
	if origin.tasks == nil {
		origin.tasks = make(map[string]*taskRecord)
	}
	origin.tasks[taskID] = &taskRecord{TaskSnapshot: TaskSnapshot{TaskID: taskID, OriginTurnID: d.OriginTurnID, TargetChatID: d.TargetChatID, Status: "running"}, cancel: func() {
		target.mu.Lock()
		defer target.mu.Unlock()
		if target.currentTurnID == taskID && target.turnCancel != nil {
			target.turnCancel()
		}
	}}
	origin.mu.Unlock()
	err = target.startTurnWithOptions(ctx, d.Prompt, nil, turnOptions{turnID: taskID, role: "system", finish: func(_ string, output, eventType string) {
		status := "failed"
		switch eventType {
		case orchestrator.EventTurnCompleted:
			status = "completed"
		case orchestrator.EventTurnCancelled:
			status = "cancelled"
		}
		origin.finishTask(taskID, status, output, "")
	}})
	origin.mu.Lock()
	defer origin.mu.Unlock()
	if err != nil {
		delete(origin.tasks, taskID)
		return DelegationReceipt{}, err
	}
	if origin.delegations == nil {
		origin.delegations = make(map[string]delegationRecord)
	}
	origin.delegations[d.EventID] = delegationRecord{input: d, receipt: receipt}
	return receipt, nil
}
