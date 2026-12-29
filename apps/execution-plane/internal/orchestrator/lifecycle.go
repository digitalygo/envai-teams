package orchestrator

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/completions"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

const FinalizationGrace = 5 * time.Second

type turnOutcome struct {
	status  string
	reason  string
	code    string
	message string
}

func completedOutcome() turnOutcome {
	return turnOutcome{status: StatusSucceeded, reason: FinishStop}
}

func cancelledOutcome() turnOutcome {
	return turnOutcome{status: StatusCanceled, reason: FinishCanceled}
}

func interruptedOutcome() turnOutcome {
	return turnOutcome{status: StatusFailed, reason: FinishError, code: "interrupted", message: "turn interrupted by gateway shutdown"}
}

type codedError struct {
	code string
	err  error
}

func (e *codedError) Error() string { return e.err.Error() }

func (e *codedError) Unwrap() error { return e.err }

type agentLifecycle struct {
	ref    AgentRef
	child  *childTask
	closed bool
}

type turnLifecycle struct {
	costs            providerCostState
	totalCostUnknown bool
	sink             EventSink
	ctx              context.Context
	deliveryInbox    *DeliveryInbox

	emitMu sync.Mutex
	mu     sync.Mutex

	turnID string
	parent Completion

	order              []string
	agents             map[string]*agentLifecycle
	rootStarted        bool
	rootRef            AgentRef
	rootUsage          Usage
	totalUsage         Usage
	closed             bool
	interrupted        *turnOutcome
	intent             *turnOutcome
	result             Completion
	privacyTurn        *pii.Turn
	dictionaryRevision int64
	doneCh             chan struct{}
	grace              time.Duration
	onFinalized        func(Completion)
	beforeTerminal     func(*Completion)
	persistTerminal    func(*Completion, Event) error
	prepareTerminal    func(Event) Event
}

func newTurnLifecycle(ctx context.Context, sink EventSink, parent *Completion) *turnLifecycle {
	return &turnLifecycle{
		sink:               sink,
		ctx:                ctx,
		turnID:             parent.ID,
		parent:             *parent,
		dictionaryRevision: parent.DictionaryRevision,
		agents:             make(map[string]*agentLifecycle),
		doneCh:             make(chan struct{}),
		grace:              FinalizationGrace,
	}
}

func (f *turnLifecycle) done() <-chan struct{} { return f.doneCh }

func (f *turnLifecycle) requestInterrupt(out turnOutcome) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.interrupted = &out
}

func (f *turnLifecycle) latchIntent(out turnOutcome) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed || f.intent != nil {
		return
	}
	f.intent = &out
}

func (f *turnLifecycle) isClosed() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closed
}

func (f *turnLifecycle) resultSnapshot() Completion {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.result
}

func (f *turnLifecycle) updateParent(apply func(*Completion)) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return false
	}
	apply(&f.parent)
	return true
}

func (f *turnLifecycle) setPrivacyState(turn *pii.Turn, revision int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.privacyTurn = turn
	f.dictionaryRevision = revision
}

func (f *turnLifecycle) privacyState() (*pii.Turn, int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.privacyTurn, f.dictionaryRevision
}

func (f *turnLifecycle) refreshPrivacyRevision(p *Completion) {
	privacyTurn, revision := f.privacyState()
	if privacyTurn != nil {
		p.DictionaryRevision = privacyTurn.Revision()
	} else {
		p.DictionaryRevision = revision
	}
	f.mu.Lock()
	f.result = *p
	f.mu.Unlock()
}

func (f *turnLifecycle) eventDisplayText(t string, agent *AgentRef, payload map[string]any, approved bool) error {
	f.emitMu.Lock()
	defer f.emitMu.Unlock()
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return nil
	}
	if agent != nil {
		if a, ok := f.agents[agent.InstanceID]; ok && a.closed {
			f.mu.Unlock()
			return nil
		}
	}
	f.mu.Unlock()
	event := NewEvent(t, agent, payload)
	event.displayTextProvenance = approved
	event.providerOutput = true
	return f.sink.Emit(f.ctx, event)
}

func (f *turnLifecycle) event(t string, agent *AgentRef, payload map[string]any) error {
	f.emitMu.Lock()
	defer f.emitMu.Unlock()
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return nil
	}
	if agent != nil {
		if a, ok := f.agents[agent.InstanceID]; ok && a.closed {
			f.mu.Unlock()
			return nil
		}
	}
	f.mu.Unlock()
	return f.sink.Emit(f.ctx, NewEvent(t, agent, payload))
}

func (f *turnLifecycle) emitRaw(e Event) error {
	f.emitMu.Lock()
	defer f.emitMu.Unlock()
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return nil
	}
	f.mu.Unlock()
	return f.sink.Emit(f.ctx, e)
}

func (f *turnLifecycle) emitLocked(t string, agent *AgentRef, payload map[string]any) {
	f.emitOutputLocked(t, agent, payload, false)
}

func (f *turnLifecycle) emitOutputLocked(t string, agent *AgentRef, payload map[string]any, providerOutput bool) {
	event := NewEvent(t, agent, payload)
	event.providerOutput = providerOutput
	_ = f.sink.Emit(f.ctx, event)
}

func (f *turnLifecycle) startRoot(ref AgentRef, payload map[string]any) (bool, error) {
	f.emitMu.Lock()
	defer f.emitMu.Unlock()
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return false, nil
	}
	f.mu.Unlock()
	if err := f.sink.Emit(f.ctx, NewEvent(EventAgentStarted, &ref, payload)); err != nil {
		return false, err
	}
	f.mu.Lock()
	f.rootStarted = true
	f.rootRef = ref
	if _, ok := f.agents[ref.InstanceID]; !ok {
		f.order = append(f.order, ref.InstanceID)
		f.agents[ref.InstanceID] = &agentLifecycle{ref: ref}
	}
	f.mu.Unlock()
	return true, nil
}

func (f *turnLifecycle) startChild(child *childTask, payload map[string]any) (bool, error) {
	f.emitMu.Lock()
	defer f.emitMu.Unlock()
	id := child.completion.InstanceID
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return false, nil
	}
	if _, ok := f.agents[id]; ok {
		f.mu.Unlock()
		return false, nil
	}
	f.mu.Unlock()
	if err := f.sink.Emit(f.ctx, NewEvent(EventAgentStarted, child.agent, payload)); err != nil {
		return false, err
	}
	f.mu.Lock()
	f.order = append(f.order, id)
	f.agents[id] = &agentLifecycle{ref: *child.agent, child: child}
	f.mu.Unlock()
	return true, nil
}

func (f *turnLifecycle) addUsage(promptTokens, completionTokens int, costUSD float64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return
	}
	f.rootUsage.PromptTokens += promptTokens
	f.rootUsage.CompletionTokens += completionTokens
	f.rootUsage.CostUSD += costUSD
	f.totalUsage.PromptTokens += promptTokens
	f.totalUsage.CompletionTokens += completionTokens
	f.totalUsage.CostUSD += costUSD
}

func (f *turnLifecycle) addRootToolCall() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return
	}
	f.rootUsage.ToolCalls++
	f.totalUsage.ToolCalls++
}

func (f *turnLifecycle) aggregateChildLocked(child *childTask, usage Usage) {
	f.totalUsage.PromptTokens += usage.PromptTokens
	f.totalUsage.CompletionTokens += usage.CompletionTokens
	f.totalUsage.SpriteCPUMs += usage.SpriteCPUMs
	f.totalUsage.SpriteRAMGBMs += usage.SpriteRAMGBMs
	f.totalUsage.ToolCalls += usage.ToolCalls
	f.totalUsage.CostUSD += usage.CostUSD
	f.totalCostUnknown = f.totalCostUnknown || child.completion.CostUnknown
	model := child.completion.Model
	if model == "" {
		return
	}
	for _, m := range f.parent.SubagentModels {
		if m == model {
			return
		}
	}
	f.parent.SubagentModels = append(f.parent.SubagentModels, model)
}

func (f *turnLifecycle) finishChild(child *childTask, taskErr error, summary string) bool {
	f.emitMu.Lock()
	defer f.emitMu.Unlock()
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return false
	}
	id := child.completion.InstanceID
	a, ok := f.agents[id]
	if !ok || a.closed {
		f.mu.Unlock()
		return false
	}
	a.closed = true
	usage := child.settle(agentStatusFor(taskErr), finishReasonFor(taskErr))
	f.aggregateChildLocked(child, usage)
	ref := a.ref
	f.mu.Unlock()
	f.emitOutputLocked(EventAgentDone, &ref, agentDonePayload(child, usage, summary), taskErr == nil)
	return true
}

func (f *turnLifecycle) finalize(out turnOutcome, rootSummary string) Completion {
	frozen, first := f.finalizeOnce(out, rootSummary)
	if first && f.onFinalized != nil {
		f.onFinalized(frozen)
	}
	return frozen
}

func (f *turnLifecycle) finalizeOnce(out turnOutcome, rootSummary string) (Completion, bool) {
	f.deliveryInbox.Close()
	f.emitMu.Lock()
	f.mu.Lock()
	if f.closed {
		result := f.result
		f.mu.Unlock()
		f.emitMu.Unlock()
		return result, false
	}
	switch {
	case f.interrupted != nil:
		out = *f.interrupted
	case f.intent != nil:
		out = *f.intent
	case f.ctx.Err() != nil && out.status == StatusSucceeded:
		out = cancelledOutcome()
	}

	finishedAt := time.Now().UTC()
	type emission struct {
		agent   AgentRef
		payload map[string]any
	}
	var childEmissions []emission
	var cancelledChildren []*childTask
	for _, id := range f.order {
		a := f.agents[id]
		if a == nil || a.closed || a.child == nil {
			continue
		}
		child := a.child
		a.closed = true
		usage := child.settle("cancelled", FinishCanceled)
		f.aggregateChildLocked(child, usage)
		childEmissions = append(childEmissions, emission{agent: a.ref, payload: agentDonePayload(child, usage, "task cancelled")})
		cancelledChildren = append(cancelledChildren, child)
	}

	rootCost, rootCostUnknown, rootObserved := f.costs.freeze()
	if rootObserved {
		f.totalUsage.CostUSD += rootCost - f.rootUsage.CostUSD
		f.rootUsage.CostUSD = rootCost
	}
	parent := f.parent
	parent.CostUnknown = f.totalCostUnknown || rootCostUnknown
	parent.Usage = f.totalUsage
	parent.CostUSD = pricedCost(f.totalUsage)
	parent.Status = out.status
	parent.FinishReason = out.reason
	parent.FinishedAt = finishedAt
	f.result = parent
	f.closed = true

	rootStarted := f.rootStarted
	rootUsage := f.rootUsage
	rootRef := f.rootRef
	f.mu.Unlock()

	if f.beforeTerminal != nil {
		f.beforeTerminal(&parent)
		f.mu.Lock()
		f.result = parent
		f.mu.Unlock()
	}
	for _, e := range childEmissions {
		agent := e.agent
		f.emitLocked(EventAgentDone, &agent, e.payload)
	}
	if rootStarted {
		summary := rootSummary
		if out.status != StatusSucceeded {
			summary = rootFailureSummary(out)
		}
		rootPayload := usagePayload(rootUsage, pricedCost(rootUsage), parent.StartedAt, parent.FinishedAt)
		if rootCostUnknown {
			rootPayload["cost_usd"] = nil
		}
		donePayload := map[string]any{
			"requested_model": parent.Model,
			"status":          agentStatusForOutcome(out),
			"summary":         summary,
			"usage":           rootPayload,
			"duration_ms":     durationMs(parent.StartedAt, parent.FinishedAt),
		}
		if parent.ReportedModel != "" {
			donePayload["model"] = parent.ReportedModel
		}
		if parent.ReasoningEffort != "" {
			donePayload["requested_reasoning_effort"] = parent.ReasoningEffort
		}
		if parent.MaxOutputTokens > 0 {
			donePayload["requested_max_output_tokens"] = parent.MaxOutputTokens
		}
		f.emitOutputLocked(EventAgentDone, &rootRef, donePayload, out.status == StatusSucceeded)
	}
	f.refreshPrivacyRevision(&parent)
	f.emitTerminalLocked(&parent, out)
	for _, child := range cancelledChildren {
		child.cancel()
	}
	close(f.doneCh)
	f.emitMu.Unlock()
	return parent, true
}

func (f *turnLifecycle) emitTerminalLocked(p *Completion, out turnOutcome) {
	eventType := EventTurnCompleted
	payload := map[string]any{"turn_id": f.turnID, "usage": usageMap(p, p.Usage), "cost": legacyCost(p), "finish_reason": out.reason}
	if p.ReasoningEffort != "" {
		payload["reasoning_effort"] = p.ReasoningEffort
	}
	if p.MaxOutputTokens > 0 {
		payload["max_output_tokens"] = p.MaxOutputTokens
	}
	switch out.status {
	case StatusCanceled:
		eventType = EventTurnCancelled
		delete(payload, "finish_reason")
		payload["reason"] = "user_cancelled"
	case StatusFailed:
		eventType = EventTurnFailed
		delete(payload, "finish_reason")
		code := out.code
		if code == "" {
			code = "provider_error"
		}
		payload["code"] = code
		payload["message"] = out.message
		if f.persistTerminal != nil {
			payload["message"] = "turn failed"
		}
	}
	event := NewEvent(eventType, nil, payload)
	if f.prepareTerminal != nil {
		event = f.prepareTerminal(event)
	}
	if p.Anonymize {
		event.Payload["anonymize"] = true
		event.Payload["dictionary_revision"] = p.DictionaryRevision
	}
	if f.persistTerminal != nil {
		if err := f.persistTerminal(p, event); err != nil {
			return
		}
	}
	_ = f.sink.Emit(f.ctx, event)
}

func (f *turnLifecycle) watch() {
	go func() {
		select {
		case <-f.ctx.Done():
			timer := time.NewTimer(f.grace)
			defer timer.Stop()
			select {
			case <-f.doneCh:
			case <-timer.C:
				f.finalize(cancelledOutcome(), "")
			}
		case <-f.doneCh:
		}
	}()
}

func pricedCost(usage Usage) float64 {
	return completions.DefaultPricing().Cost(completions.Usage{
		PromptTokens:     usage.PromptTokens,
		CompletionTokens: usage.CompletionTokens,
		ToolCalls:        usage.ToolCalls,
		SpriteCPUMs:      usage.SpriteCPUMs,
		SpriteRAMGBMs:    usage.SpriteRAMGBMs,
		CostUSD:          usage.CostUSD,
	})
}

func agentDonePayload(child *childTask, usage Usage, summary string) map[string]any {
	return map[string]any{
		"status":      child.completion.Status,
		"summary":     summary,
		"usage":       usageMap(child.completion, usage),
		"duration_ms": durationMs(child.completion.StartedAt, child.completion.FinishedAt),
	}
}

func agentStatusFor(taskErr error) string {
	switch {
	case taskErr == nil:
		return "completed"
	case errors.Is(taskErr, errChildCancelled):
		return "cancelled"
	default:
		return "failed"
	}
}

func finishReasonFor(taskErr error) string {
	switch {
	case taskErr == nil:
		return FinishStop
	case errors.Is(taskErr, errChildCancelled):
		return FinishCanceled
	default:
		return FinishError
	}
}

func agentStatusForOutcome(out turnOutcome) string {
	switch out.status {
	case StatusSucceeded:
		return "completed"
	case StatusCanceled:
		return "cancelled"
	default:
		return "failed"
	}
}

func rootFailureSummary(out turnOutcome) string {
	if out.status == StatusCanceled {
		return "turn cancelled"
	}
	if out.message != "" {
		return out.message
	}
	return "turn failed"
}
