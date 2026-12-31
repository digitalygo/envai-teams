package chat

import (
	"context"
	"crypto/sha256"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

type TaskSnapshot struct {
	ResultTurnID  string `json:"result_turn_id,omitempty"`
	TaskID        string `json:"task_id"`
	OriginTurnID  string `json:"origin_turn_id"`
	ParentTaskID  string `json:"parent_task_id,omitempty"`
	TargetChatID  string `json:"target_chat_id,omitempty"`
	Status        string `json:"status"`
	Output        string `json:"output,omitempty"`
	Error         string `json:"error,omitempty"`
	DeliveryError string `json:"delivery_error,omitempty"`
}

type taskRecord struct {
	executionCtx            context.Context
	privacyEnabled          bool
	privacyTurn             *pii.Turn
	validatedProviderResult bool
	actorAPIKeyID           string
	pendingActorAPIKeyID    string
	suppressNotification    bool
	description             string
	agentName               string
	job                     *delegatedJob
	settled                 bool
	TaskSnapshot
	broker            *clienttools.Broker
	cancel            context.CancelFunc
	cancelWithActor   func(string)
	turnProofRequired bool
	turnProofHash     [sha256.Size]byte
	turnProofBound    bool
}

func (c *Chat) startDetached(ctx context.Context, task orchestrator.DetachedTask) (orchestrator.DetachedExecution, error) {
	if err := ctx.Err(); err != nil {
		return orchestrator.DetachedExecution{}, err
	}
	ctxPrivacyTurn, hasCtxPrivacy := pii.TurnFromContext(ctx)
	taskCtx, cancel := context.WithCancel(auth.CopyReauthorization(ctx, c.lifecycleCtx))
	executionCtx := auth.CopyReauthorization(ctx, c.lifecycleCtx)
	broker := clienttools.NewBroker(c.signer, task.TaskID)
	c.mu.Lock()
	job := c.turnJobs[task.OriginTurnID]
	if job != nil && (job.terminal || !job.running || job.turnID != task.OriginTurnID) {
		c.mu.Unlock()
		cancel()
		return orchestrator.DetachedExecution{}, context.Canceled
	}
	if len(c.tasks) >= 10000 {
		c.mu.Unlock()
		cancel()
		return orchestrator.DetachedExecution{}, ErrDeliveryFull
	}
	if c.manager.isDraining() || c.invalidated {
		c.mu.Unlock()
		cancel()
		return orchestrator.DetachedExecution{}, ErrDraining
	}
	var privacyEnabled bool
	var privacyTurn *pii.Turn
	if c.privacyEnabled && c.currentTurnID == task.OriginTurnID {
		privacyEnabled = true
		privacyTurn = c.privacyTurn
	} else if hasCtxPrivacy && ctxPrivacyTurn != nil {
		privacyEnabled = true
		privacyTurn = ctxPrivacyTurn
	}
	if privacyEnabled && privacyTurn == nil {
		c.mu.Unlock()
		cancel()
		return orchestrator.DetachedExecution{}, ErrPrivacyUnavailable
	}
	if privacyTurn != nil {
		taskCtx = pii.WithTurn(taskCtx, privacyTurn)
		executionCtx = pii.WithTurn(executionCtx, privacyTurn)
		taskCtx = orchestrator.WithoutForegroundPrivacyApproval(taskCtx)
		executionCtx = orchestrator.WithoutForegroundPrivacyApproval(executionCtx)
	}
	if c.tasks == nil {
		c.tasks = make(map[string]*taskRecord)
	}
	proofRequired, proofHash, proofBound := c.turnProofSnapshotLocked(task.OriginTurnID)
	c.tasks[task.TaskID] = &taskRecord{executionCtx: executionCtx, privacyEnabled: privacyEnabled, privacyTurn: privacyTurn, TaskSnapshot: TaskSnapshot{TaskID: task.TaskID, OriginTurnID: task.OriginTurnID, ParentTaskID: task.ParentTaskID, Status: "running"}, broker: broker, cancel: cancel, job: job, description: task.Description, agentName: task.AgentName, turnProofRequired: proofRequired, turnProofHash: proofHash, turnProofBound: proofBound}
	if job != nil {
		job.pending[task.TaskID] = true
	}
	c.appendEventLocked(orchestrator.NewEvent("task.started", nil, map[string]any{"task_id": task.TaskID, "origin_turn_id": task.OriginTurnID}), "")
	c.mu.Unlock()
	sink := orchestrator.EventSinkFunc(func(emitCtx context.Context, e orchestrator.Event) error {
		c.mu.Lock()
		taskRec := c.tasks[task.TaskID]
		if taskRec == nil || taskRec.Status != "running" || c.invalidated {
			c.mu.Unlock()
			return nil
		}
		taskPrivacyEnabled := taskRec.privacyEnabled
		taskPrivacyTurn := taskRec.privacyTurn
		protectCtx := emitCtx
		if protectCtx == nil {
			protectCtx = taskRec.executionCtx
		}
		c.mu.Unlock()
		if taskPrivacyEnabled {
			if taskPrivacyTurn == nil {
				return ErrPrivacyUnavailable
			}
			if e.Type == orchestrator.EventTurnDictionaryDelta {
				return nil
			}
			if protectCtx == nil {
				protectCtx = context.Background()
			}
			protected, err := orchestrator.ProtectEvent(protectCtx, taskPrivacyTurn, e)
			if err != nil {
				return err
			}
			e = protected
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		taskRec = c.tasks[task.TaskID]
		if taskRec == nil || taskRec.Status != "running" || c.invalidated {
			return nil
		}
		c.appendEventLocked(orchestrator.NewEvent("task.event", e.Agent, map[string]any{"task_id": task.TaskID, "origin_turn_id": task.OriginTurnID, "event_type": e.Type, "event_payload": e.Payload}), "")
		return nil
	})
	return orchestrator.DetachedExecution{Context: taskCtx, Broker: broker, Sink: sink, Finish: func(result orchestrator.DetachedResult) {
		cancel()
		cancelBroker(broker)
		status := "completed"
		if result.Completion.Status == orchestrator.StatusCanceled {
			status = "cancelled"
		} else if result.Completion.Status != orchestrator.StatusSucceeded {
			status = "failed"
		}
		c.finishTask(task.TaskID, status, result.Output, result.Error)
	}}, nil
}

func (c *Chat) finishTask(taskID, status, output, message string) {
	c.finishTaskResult(taskID, status, output, message, "")
}

func (c *Chat) finishTaskResult(taskID, status, output, message, resultTurnID string) {
	c.mu.Lock()
	task := c.tasks[taskID]
	if task == nil || task.settled {
		c.mu.Unlock()
		return
	}
	if task.Status == "cancelled" {
		status = "cancelled"
	}
	privacyEnabled := task.privacyEnabled
	privacyTurn := task.privacyTurn
	description := task.description
	agentName := task.agentName
	c.mu.Unlock()
	if privacyEnabled {
		var validationErr error
		if privacyTurn == nil {
			validationErr = ErrPrivacyUnavailable
		}
		// These values are produced by an admitted runtime task, not by an
		// arbitrary public delivery. Do not send its model response back to PII.
		for _, text := range []string{output, message, description, agentName} {
			if validationErr == nil && text != "" {
				validationErr = orchestrator.ValidateProviderText(privacyTurn, text)
			}
		}
		if validationErr != nil {
			output = ""
			message = "privacy protection failed"
			description = ""
			agentName = ""
			if status != "cancelled" {
				status = "failed"
			}
		}
	}

	c.mu.Lock()
	task = c.tasks[taskID]
	if task == nil || task.settled {
		c.mu.Unlock()
		return
	}
	if task.Status == "cancelled" {
		status = "cancelled"
	}
	task.settled = true
	// A successful validation or a fixed runtime failure message is safe
	// to carry forward as model-result data, never as public ingress.
	task.validatedProviderResult = privacyEnabled && privacyTurn != nil
	task.Status, task.Output, task.Error, task.ResultTurnID = status, output, message, resultTurnID
	origin := task.OriginTurnID
	c.appendEventLocked(orchestrator.NewEvent("task."+status, nil, map[string]any{"task_id": taskID, "origin_turn_id": origin, "status": status, "output": output, "error": message, "result_turn_id": resultTurnID}), "")
	c.lastActivity = time.Now()
	job := task.job
	suppressNotification := task.suppressNotification
	if job != nil {
		delete(job.pending, taskID)
		job.results = append(job.results, jobChildResult{Delivery: Delivery{EventID: "result_" + taskID, OriginTurnID: origin, TaskID: taskID, Status: status, Output: output}, Error: message, Description: description, AgentName: agentName})
	}
	c.mu.Unlock()
	if job != nil {
		c.advanceJob(job)
		return
	}
	if status != "cancelled" && !suppressNotification {
		if output == "" && message != "" {
			output = message
		}
		_, err := c.deliver(context.Background(), Delivery{EventID: "result_" + taskID, OriginTurnID: origin, TaskID: taskID, Status: status, Output: output}, true)
		if err != nil {
			c.mu.Lock()
			task.DeliveryError = err.Error()
			c.mu.Unlock()
		}
	}
}

func (c *Chat) Task(taskID string) (TaskSnapshot, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	task, ok := c.tasks[taskID]
	if !ok {
		return TaskSnapshot{}, false
	}
	return task.TaskSnapshot, true
}

func (c *Chat) CancelTask(taskID string, subtree bool) bool {
	ok, _ := c.CancelTaskWithActor(taskID, subtree, "")
	return ok
}
func (c *Chat) CancelTaskWithActor(taskID string, subtree bool, actorAPIKeyID string) (bool, error) {
	c.deliveryMu.Lock()
	c.mu.Lock()
	task, ok := c.tasks[taskID]
	if !ok {
		c.mu.Unlock()
		c.deliveryMu.Unlock()
		return false, nil
	}
	var cancels []context.CancelFunc
	var descendants []TaskSnapshot
	for id, candidate := range c.tasks {
		if id == taskID || (subtree && candidate.ParentTaskID == taskID) {
			descendants = append(descendants, candidate.TaskSnapshot)
			candidate.actorAPIKeyID = actorAPIKeyID
			previousStatus := candidate.Status
			candidate.Status = "cancelled"
			if previousStatus == "running" {
				if candidate.cancelWithActor != nil {
					taskCancel := candidate.cancelWithActor
					cancels = append(cancels, func() { taskCancel(actorAPIKeyID) })
				} else if candidate.cancel != nil {
					cancels = append(cancels, candidate.cancel)
				}
			}
		}
	}
	queued := c.deliveryQueue[:0]
	for _, id := range c.deliveryQueue {
		record := c.deliveries[id]
		cancelled := false
		for _, descendant := range descendants {
			if record.delivery.TaskID == descendant.TaskID {
				cancelled = true
				break
			}
		}
		if cancelled {
			record.receipt.Status = "cancelled"
			record.dictionary = nil
		} else {
			queued = append(queued, id)
		}
	}
	c.deliveryQueue = queued
	_ = task
	c.mu.Unlock()
	c.deliveryMu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	if subtree {
		for _, descendant := range descendants {
			if descendant.TargetChatID == "" {
				continue
			}
			target, exists := c.manager.Get(descendant.TargetChatID)
			if !exists {
				continue
			}
			target.cancelDelegatedJobWithActor(descendant.TaskID, true, actorAPIKeyID)
			target.mu.Lock()
			ids := []string{}
			for id, nested := range target.tasks {
				if nested.OriginTurnID == descendant.TaskID {
					ids = append(ids, id)
				}
			}
			target.mu.Unlock()
			for _, id := range ids {
				_, _ = target.CancelTaskWithActor(id, true, actorAPIKeyID)
			}
		}
	}
	return true, nil
}

func (c *Chat) interruptDetachedTasks() {
	c.mu.Lock()
	var cancels []context.CancelFunc
	for _, task := range c.tasks {
		if task.Status == "running" && task.cancel != nil {
			cancels = append(cancels, task.cancel)
		}
	}
	c.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}
