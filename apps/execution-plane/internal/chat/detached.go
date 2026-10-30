package chat

import (
	"context"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

type TaskSnapshot struct {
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
	TaskSnapshot
	broker *clienttools.Broker
	cancel context.CancelFunc
}

func (c *Chat) startDetached(ctx context.Context, task orchestrator.DetachedTask) (orchestrator.DetachedExecution, error) {
	if err := ctx.Err(); err != nil {
		return orchestrator.DetachedExecution{}, err
	}
	taskCtx, cancel := context.WithCancel(context.Background())
	broker := clienttools.NewBroker(c.signer, task.TaskID)
	c.mu.Lock()
	if len(c.tasks) >= 10000 {
		c.mu.Unlock()
		cancel()
		return orchestrator.DetachedExecution{}, ErrDeliveryFull
	}
	if c.manager.isDraining() {
		c.mu.Unlock()
		cancel()
		return orchestrator.DetachedExecution{}, ErrDraining
	}
	if c.tasks == nil {
		c.tasks = make(map[string]*taskRecord)
	}
	c.tasks[task.TaskID] = &taskRecord{TaskSnapshot: TaskSnapshot{TaskID: task.TaskID, OriginTurnID: task.OriginTurnID, ParentTaskID: task.ParentTaskID, Status: "running"}, broker: broker, cancel: cancel}
	c.appendEventLocked(orchestrator.NewEvent("task.started", nil, map[string]any{"task_id": task.TaskID, "origin_turn_id": task.OriginTurnID}), "")
	c.mu.Unlock()
	sink := orchestrator.EventSinkFunc(func(_ context.Context, e orchestrator.Event) error {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.tasks[task.TaskID].Status != "running" {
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
	c.mu.Lock()
	task := c.tasks[taskID]
	if task == nil {
		c.mu.Unlock()
		return
	}
	if task.Status == "cancelled" {
		status = "cancelled"
	}
	task.Status, task.Output, task.Error = status, output, message
	origin := task.OriginTurnID
	c.appendEventLocked(orchestrator.NewEvent("task."+status, nil, map[string]any{"task_id": taskID, "origin_turn_id": origin, "status": status, "output": output, "error": message}), "")
	c.lastActivity = time.Now()
	c.mu.Unlock()
	if status != "cancelled" {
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
	c.deliveryMu.Lock()
	c.mu.Lock()
	task, ok := c.tasks[taskID]
	if !ok {
		c.mu.Unlock()
		c.deliveryMu.Unlock()
		return false
	}
	var cancels []context.CancelFunc
	var descendants []TaskSnapshot
	for id, candidate := range c.tasks {
		if id == taskID || (subtree && candidate.ParentTaskID == taskID) {
			descendants = append(descendants, candidate.TaskSnapshot)
			previousStatus := candidate.Status
			candidate.Status = "cancelled"
			if previousStatus == "running" {
				if candidate.cancel != nil {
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
			target.mu.Lock()
			ids := []string{}
			for id, nested := range target.tasks {
				if nested.OriginTurnID == descendant.TaskID {
					ids = append(ids, id)
				}
			}
			target.mu.Unlock()
			for _, id := range ids {
				target.CancelTask(id, true)
			}
		}
	}
	return true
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
