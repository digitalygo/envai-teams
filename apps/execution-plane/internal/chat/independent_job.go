package chat

import (
	"context"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"strings"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

type JobInput struct {
	RequestID   string `json:"request_id"`
	Prompt      string `json:"prompt"`
	StrictModel bool   `json:"strict_model,omitempty"`
}

type JobReceipt struct {
	TaskID string `json:"task_id"`
	TurnID string `json:"turn_id"`
}

type jobAdmission struct {
	executionCtx context.Context
	input        JobInput
	receipt      JobReceipt
}

func (c *Chat) StartJob(ctx context.Context, input JobInput) (JobReceipt, error) {
	if strings.TrimSpace(input.RequestID) == "" || len(input.RequestID) > 128 || strings.TrimSpace(input.Prompt) == "" {
		return JobReceipt{}, ErrInvalidDelegation
	}
	c.deliveryMu.Lock()
	defer c.deliveryMu.Unlock()
	c.mu.Lock()
	if previous, exists := c.jobAdmissions[input.RequestID]; exists {
		c.mu.Unlock()
		if previous.input != input {
			return JobReceipt{}, ErrDeliveryConflict
		}
		return previous.receipt, nil
	}
	if len(c.jobs) >= 10000 || len(c.tasks) >= 10000 {
		c.mu.Unlock()
		return JobReceipt{}, ErrDeliveryFull
	}
	id := orchestrator.NewCompletionID()
	job := &delegatedJob{executionCtx: auth.CopyReauthorization(ctx, context.WithoutCancel(ctx)), id: id, origin: c, initialTurnID: id, prompt: input.Prompt, running: true, pending: make(map[string]bool), strictModel: input.StrictModel}
	if c.jobs == nil {
		c.jobs = make(map[string]*delegatedJob)
	}
	if c.tasks == nil {
		c.tasks = make(map[string]*taskRecord)
	}
	c.jobs[id] = job
	c.tasks[id] = &taskRecord{executionCtx: auth.CopyReauthorization(ctx, context.WithoutCancel(ctx)), TaskSnapshot: TaskSnapshot{TaskID: id, TargetChatID: c.chatID, Status: "running"}, description: input.Prompt, suppressNotification: true, cancelWithActor: func(actor string) { c.cancelDelegatedJobWithActor(id, false, actor) }, cancel: func() { c.cancelDelegatedJob(id, false) }}
	c.mu.Unlock()
	err := c.startTurnWithOptions(ctx, input.Prompt, nil, turnOptions{turnID: id, role: "system", strictModel: input.StrictModel, job: job, finish: func(turnID, output, eventType string) { c.finishJobTurn(job, turnID, output, eventType) }})
	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		delete(c.jobs, id)
		delete(c.tasks, id)
		return JobReceipt{}, err
	}
	receipt := JobReceipt{TaskID: id, TurnID: id}
	if c.jobAdmissions == nil {
		c.jobAdmissions = make(map[string]jobAdmission)
	}
	c.jobAdmissions[input.RequestID] = jobAdmission{executionCtx: ctx, input: input, receipt: receipt}
	return receipt, nil
}
