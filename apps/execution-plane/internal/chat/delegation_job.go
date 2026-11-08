package chat

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

type jobChildResult struct {
	Delivery
	Error       string `json:"error,omitempty"`
	Description string `json:"description,omitempty"`
	AgentName   string `json:"agent_name,omitempty"`
}

type delegatedJob struct {
	executionCtx   context.Context
	strictModel    bool
	id             string
	origin         *Chat
	initialTurnID  string
	prompt         string
	turnID         string
	running        bool
	queued         bool
	terminal       bool
	generation     int
	pending        map[string]bool
	results        []jobChildResult
	historyResults []jobChildResult
	lastOutput     string
}

func (c *Chat) finishJobTurn(job *delegatedJob, turnID, output, eventType string) {
	c.mu.Lock()
	if job.terminal || !job.running || job.turnID != turnID {
		c.mu.Unlock()
		return
	}
	job.running = false
	job.lastOutput = output
	if eventType == orchestrator.EventTurnCompleted {
		c.mu.Unlock()
		c.advanceJob(job)
		return
	}
	job.terminal = true
	job.queued = false
	c.mu.Unlock()
	if eventType == orchestrator.EventTurnCancelled {
		job.origin.finishTaskResult(job.id, "cancelled", output, "coordinator turn cancelled", turnID)
	} else {
		job.origin.finishTaskResult(job.id, "failed", output, "coordinator turn failed", turnID)
	}
}

func (c *Chat) advanceJob(job *delegatedJob) {
	c.mu.Lock()
	if job.terminal || job.running || job.queued || len(job.pending) > 0 {
		c.mu.Unlock()
		return
	}
	if len(job.results) == 0 {
		output, turnID := job.lastOutput, job.turnID
		job.terminal = true
		c.mu.Unlock()
		job.origin.finishTaskResult(job.id, "completed", output, "", turnID)
		return
	}
	job.generation++
	job.queued = true
	job.historyResults = append(job.historyResults, job.results...)
	results := job.historyResults
	job.results = nil
	payload, _ := json.Marshal(struct {
		TaskID  string           `json:"delegation_task_id"`
		Request string           `json:"request"`
		Results []jobChildResult `json:"results"`
	}{TaskID: job.id, Request: job.prompt, Results: results})
	delivery := Delivery{EventID: fmt.Sprintf("synthesis_%s_%d", job.id, job.generation), OriginTurnID: job.initialTurnID, TaskID: job.id, Status: "completed", Output: string(payload)}
	c.mu.Unlock()
	if _, err := c.deliverForJob(context.Background(), delivery, true, job); err != nil {
		c.completeJob(job, "failed", "", "coordinator synthesis admission failed", "")
	}
}

func (c *Chat) completeJob(job *delegatedJob, status, output, message, turnID string) {
	c.mu.Lock()
	if job.terminal {
		c.mu.Unlock()
		return
	}
	job.terminal = true
	job.queued = false
	c.mu.Unlock()
	job.origin.finishTaskResult(job.id, status, output, message, turnID)
}

func (c *Chat) cancelDelegatedJob(taskID string, subtree bool) bool {
	return c.cancelDelegatedJobWithActor(taskID, subtree, "")
}
func (c *Chat) cancelDelegatedJobWithActor(taskID string, subtree bool, actorAPIKeyID string) bool {
	c.deliveryMu.Lock()
	c.mu.Lock()
	job := c.jobs[taskID]
	if job == nil {
		c.mu.Unlock()
		c.deliveryMu.Unlock()
		return false
	}
	job.terminal = true
	job.queued = false
	turnID := job.turnID
	var cancel context.CancelFunc
	if job.running && c.currentTurnID == turnID {
		cancel = c.turnCancel
		if actorAPIKeyID != "" {
			c.controlActorAPIKeyID = actorAPIKeyID
		}
	}
	queued := c.deliveryQueue[:0]
	for _, id := range c.deliveryQueue {
		record := c.deliveries[id]
		if record.job == job {
			record.receipt.Status = "cancelled"
		} else {
			queued = append(queued, id)
		}
	}
	c.deliveryQueue = queued
	children := []string{}
	if subtree {
		for id, task := range c.tasks {
			if task.job == job {
				children = append(children, id)
			}
		}
	}
	c.mu.Unlock()
	c.deliveryMu.Unlock()
	if cancel != nil {
		cancel()
	}
	job.origin.finishTaskResult(job.id, "cancelled", "", "", turnID)
	for _, id := range children {
		_, _ = c.CancelTaskWithActor(id, true, actorAPIKeyID)
	}
	return true
}
