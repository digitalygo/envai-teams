package orchestrator

import (
	"context"
	"errors"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"strconv"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

type DetachedTask struct {
	TaskID       string `json:"task_id"`
	ProjectID    string `json:"-"`
	APIKeyID     string `json:"-"`
	WorkspaceID  string `json:"workspace_id"`
	ChatID       string `json:"chat_id"`
	OriginTurnID string `json:"origin_turn_id"`
	ParentTaskID string `json:"parent_task_id,omitempty"`
	Description  string `json:"description"`
	AgentName    string `json:"agent_name"`
	Scheduling   string `json:"scheduling"`
}

type DetachedHooks struct {
	Start func(context.Context, DetachedTask) (DetachedExecution, error)
}

type DetachedExecution struct {
	Context context.Context
	Sink    EventSink
	Broker  *clienttools.Broker
	Finish  func(DetachedResult)
}

type DetachedResult struct {
	Task       DetachedTask
	Completion Completion
	Output     string
	Error      string
}

func (rt *Runtime) startDetachedDelegate(st *turnState, a delegateArgs) toolResult {
	if st.foregroundOnlyBoundTurn() {
		return foregroundOnlyDelegationResult()
	}
	if a.Scheduling == "" {
		a.Scheduling = "parallel"
	}
	if a.Scheduling != "parallel" && a.Scheduling != "sequential" {
		return toolResult{content: StructuredToolError("invalid_args", "scheduling must be parallel or sequential"), isError: true}
	}
	member, ok := st.subagentByType(a.SubagentType)
	if !ok {
		return toolResult{content: StructuredToolError("unknown_agent", UnknownAgentError(a.SubagentType)), isError: true}
	}
	if _, present, malformed := planModelSignal(member.Agent); present {
		if malformed {
			return toolResult{content: StructuredToolError("client_inference_unavailable", "client inference unavailable: malformed smidja_plan_model"), isError: true}
		}
		return toolResult{content: StructuredToolError("client_inference_unavailable", ErrClientInferenceUnavailable.Error()), isError: true}
	}
	if st.req.DetachedTasks.Start == nil {
		return toolResult{content: StructuredToolError("task_rejected", "detached tasks are not configured"), isError: true}
	}
	if st.req.Anonymize && st.req.PrivacyTurn == nil {
		return toolResult{content: StructuredToolError("task_rejected", "privacy protection failed"), isError: true}
	}
	parentEffective := st.model
	if st.isPlanTurn() {
		parentEffective = ""
	}
	model, err := rt.resolver.ResolveMemberModel(st.ctx, member.Agent, parentEffective)
	if err != nil {
		return toolResult{content: StructuredToolError("model_resolution_failed", sanitizeError(err)), isError: true}
	}
	child := rt.newChildTask(st, member, st.derivePermissions(member), a, model)
	task := DetachedTask{TaskID: child.id, ProjectID: st.req.ProjectID, APIKeyID: st.req.APIKeyID, WorkspaceID: st.req.WorkspaceID, ChatID: st.req.ChatID, OriginTurnID: st.turnID, Description: a.Description, AgentName: member.Agent.Name, Scheduling: a.Scheduling}
	state := &turnState{rt: rt, req: st.req, team: st.team, parent: child.completion, turnID: child.id, parentInstanceID: child.completion.InstanceID, model: st.model, perms: st.perms, fs: st.fs, skillCatalog: st.skillCatalog, depth: st.depth + 1, clientDefs: st.clientDefs, provider: st.provider}
	state.req.CompletionID = child.id
	state.req.Claim = nil
	state.req.PrepareTerminal = nil
	state.req.HistoryAppend = nil
	state.req.ContextChanged = nil
	state.req.DeliveryInbox = nil
	state.req.ClientInference = nil
	state.req.LocalDelegation = nil
	child.st = state
	rt.mu.Lock()
	count := 0
	for _, active := range rt.children {
		if active.detached != nil && active.detached.ChatID == task.ChatID && active.detached.ProjectID == task.ProjectID {
			count++
		}
	}
	if count >= maxRunningBackground+maxQueuedBackground {
		rt.mu.Unlock()
		return toolResult{content: BackgroundCapacityError(), isError: true}
	}
	if rt.detachedSlots == nil {
		rt.detachedSlots = make(map[string]chan struct{})
	}
	slotKey := task.ProjectID + "/" + task.ChatID
	slots := rt.detachedSlots[slotKey]
	if slots == nil {
		slots = make(chan struct{}, maxRunningBackground)
		rt.detachedSlots[slotKey] = slots
	}
	var sequentialSlots chan struct{}
	if a.Scheduling == "sequential" {
		sequentialSlots = rt.detachedSlots[slotKey+"/sequential"]
		if sequentialSlots == nil {
			sequentialSlots = make(chan struct{}, 1)
			rt.detachedSlots[slotKey+"/sequential"] = sequentialSlots
		}
	}
	admissionCtx, admissionCancel := context.WithCancel(context.WithoutCancel(st.ctx))
	child.ctx, child.cancel, child.detached = admissionCtx, admissionCancel, &task
	rt.children[child.id] = child
	rt.mu.Unlock()
	execution, err := st.req.DetachedTasks.Start(st.ctx, task)
	if err != nil {
		admissionCancel()
		rt.unregisterChild(child.id)
		return toolResult{content: StructuredToolError("task_rejected", sanitizeError(err)), isError: true}
	}
	if execution.Context == nil {
		execution.Context = context.WithoutCancel(st.ctx)
	}
	taskCtx, taskCancel := context.WithCancel(auth.CopyReauthorization(st.ctx, execution.Context))
	state.cancel = taskCancel
	stop := context.AfterFunc(admissionCtx, taskCancel)
	scope := usage.Scope{ProjectID: task.ProjectID, APIKeyID: task.APIKeyID, WorkspaceID: task.WorkspaceID, ChatID: task.ChatID, OriginType: "turn", OriginID: task.TaskID, Purpose: "subagent"}
	taskCtx = usage.WithScope(taskCtx, scope)
	if st.req.PrivacyTurn != nil {
		taskCtx = pii.WithTurn(taskCtx, st.req.PrivacyTurn)
		taskCtx = withoutForegroundPrivacyApproval(taskCtx)
	}
	state.ctx, state.sink, state.clientTools = taskCtx, execution.Sink, execution.Broker
	if execution.Sink == nil {
		state.sink = discardDetachedEvents{}
	}
	authority, authorityErr := rt.prepareDetachedAuthority(state, child)
	state.lifecycle = newTurnLifecycle(state.ctx, state.sink, child.completion)
	if authority != nil {
		rt.watchDetachedAuthority(state, authority, taskCancel)
	}
	go func() {
		defer stop()
		defer taskCancel()
		defer admissionCancel()
		defer rt.unregisterChild(child.id)
		if sequentialSlots != nil {
			select {
			case sequentialSlots <- struct{}{}:
				defer func() { <-sequentialSlots }()
			case <-taskCtx.Done():
				rt.executeDetached(child, state, execution, authority, authorityErr)
				return
			}
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		case <-taskCtx.Done():
		}
		rt.executeDetached(child, state, execution, authority, authorityErr)
	}()
	return toolResult{content: BackgroundRunningToolResult(child.id)}
}

type discardDetachedEvents struct{}

func (discardDetachedEvents) Emit(context.Context, Event) error { return nil }

func (rt *Runtime) executeDetached(child *childTask, st *turnState, execution DetachedExecution, authority *detachedAuthority, authorityErr error) {
	taskErr := authorityErr
	if taskErr == nil {
		taskErr = st.ctx.Err()
		if taskErr == nil {
			taskErr = st.reauthorizeAdmission()
		}
	}
	if taskErr == nil {
		_, taskErr = st.lifecycle.startChild(child, map[string]any{"name": child.agent.Name, "role": child.agent.Role, "model": child.completion.Model, "parent_id": child.agent.ParentID})
	}
	var output string
	if taskErr == nil {
		output, taskErr = rt.executeChild(st.ctx, st.team, child.member, child.derived, child.prompt, st.model, child)
	}
	privacyFailed := errors.Is(taskErr, ErrPrivacyBoundary)
	if !privacyFailed {
		st.lifecycle.mu.Lock()
		if st.lifecycle.intent != nil && st.lifecycle.intent.code == "pii_protection_failed" {
			privacyFailed = true
		}
		st.lifecycle.mu.Unlock()
	}
	if privacyFailed {
		if !errors.Is(taskErr, ErrPrivacyBoundary) {
			taskErr = PrivacyBoundaryError(errors.New("privacy protection failed"))
		}
		output = ""
	} else if st.ctx.Err() != nil {
		taskErr = errChildCancelled
		output = ""
	}
	summary := output
	if privacyFailed {
		summary = "privacy protection failed"
	} else if taskErr != nil {
		summary = sanitizeError(taskErr)
	}
	st.lifecycle.finishChild(child, taskErr, summary)
	child.settle(agentStatusFor(taskErr), finishReasonFor(taskErr))
	completion := *child.completion
	completion.Anonymize = st.req.Anonymize
	if st.req.PrivacyTurn != nil {
		completion.DictionaryRevision = st.req.PrivacyTurn.Revision()
	} else {
		completion.DictionaryRevision = st.req.DictionaryRevision
	}
	switch {
	case taskErr == nil:
		completion.Status = StatusSucceeded
	case errors.Is(taskErr, context.Canceled) && !privacyFailed:
		completion.Status = StatusCanceled
	default:
		completion.Status = StatusFailed
	}
	rt.finishDetachedUsage(st.ctx, &completion)
	rt.mu.Lock()
	writer := rt.writer
	rt.mu.Unlock()
	if authority != nil {
		if st.ctx.Err() != nil {
			taskErr = errors.Join(taskErr, authority.revoke(st.ctx))
		}
		if err := authority.finish(st.ctx, completion); err != nil {
			completion.CostUnknown = true
			completion.Status = StatusFailed
			taskErr = errors.Join(taskErr, err)
		}
	} else if writer != nil {
		recordCtx, cancel := context.WithTimeout(context.WithoutCancel(st.ctx), FinalizationGrace)
		_ = writer.Write(recordCtx, RecordFromCompletion(completion))
		cancel()
	}
	if execution.Finish != nil {
		errText := sanitizeError(taskErr)
		if privacyFailed {
			errText = "privacy protection failed"
		}
		execution.Finish(DetachedResult{Task: *child.detached, Completion: completion, Output: output, Error: errText})
	}
}

func (rt *Runtime) finishDetachedUsage(ctx context.Context, completion *Completion) {
	if rt.usageReporter == nil {
		return
	}
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	scope, _ := usage.FromContext(ctx)
	if err := rt.usageReporter.CloseScope(recordCtx, scope); err != nil {
		completion.CostUnknown = true
		return
	}
	summary, err := rt.usageReporter.Summary(recordCtx, scope)
	if err != nil {
		completion.CostUnknown = true
		return
	}
	completion.UsageCost = &summary
	completion.CostUnknown = summary.Status != "complete"
	if !completion.CostUnknown {
		total := float64(0)
		for _, amount := range summary.Totals {
			cost, err := strconv.ParseFloat(amount.Amount, 64)
			if err != nil || amount.Currency != "USD" {
				completion.CostUnknown = true
				return
			}
			total += cost
		}
		completion.CostUSD = total
	}
}

func (rt *Runtime) CancelDetached(projectID, workspaceID, chatID, taskID string) bool {
	rt.mu.Lock()
	child, ok := rt.children[taskID]
	if !ok || child.detached == nil || child.detached.ProjectID != projectID || child.detached.WorkspaceID != workspaceID || child.detached.ChatID != chatID {
		rt.mu.Unlock()
		return false
	}
	cancel := child.cancel
	rt.mu.Unlock()
	cancel()
	return true
}
