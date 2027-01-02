package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/fakesystem"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

const numericToolRefusalLimitation = "I could not complete part of the request because a numeric argument did not pass privacy validation. The refused tool request was not executed."
const numericToolRefusalHint = "A later tool proposal failed numeric privacy validation and was not executed. You have no tools for this final response. Explain the limitation honestly in the user's language. Use only independently verified information already present in the protected history. Do not retry, omit a required filter, restate or encode the rejected value, invent missing evidence, or claim the requested operation completed."

const numericToolReplanHint = "Your previous tool proposal could not be sent because a numeric argument did not pass privacy validation. It was not executed. Use an approach without that number only if it preserves what the user asked for. Do not silently drop a necessary filter, broaden the request, approximate the result, or re-encode or restate the rejected value. If no equivalent safe approach is available, tell the user you could not apply the requested numeric argument."

const liveShapeToolReplanHint = "Your previous proposed tool arguments did not match the authorized tool schema and were not executed. Build a fresh request from the offered schema and the user inputs and verified evidence already available. Preserve every necessary filter and identifier exactly; do not broaden the request, guess, approximate, reconstruct or re-encode rejected values. If an equivalent schema-valid request is not available, explain the limitation."

const delegateReferenceReplanHint = "Your previous proposed delegation contained an invalid protected reference and the entire proposal was not executed. Build a fresh request using only exact existing protected references already provided in verified context. Do not invent or reconstruct any token, remove required evidence, guess or repeat prior completed actions. If you cannot safely delegate, explain the limitation or use equivalent authorized tools."

type turnState struct {
	skillCatalog                   []skillSummary
	usedNumericToolReplan          bool
	usedShapeToolReplan            bool
	usedDelegateReferenceReplan    bool
	pendingDelegateReferenceReplan bool
	pendingShapeToolReplan         bool
	pendingNumericToolReplan       bool
	numericToolReplanVerified      bool
	pendingNumericToolRefusal      bool
	rt                             *Runtime
	ctx                            context.Context
	provider                       Provider
	req                            CompletionRequest
	team                           TeamDefinition
	sink                           EventSink

	parent           *Completion
	lifecycle        *turnLifecycle
	cancel           context.CancelFunc
	history          []Message
	model            string
	compaction       CompactionConfig
	perms            PermissionSet
	fs               fakesystem.Filesystem
	depth            int
	turns            int
	turnID           string
	parentInstanceID string
	finalText        string

	// lastPromptTokens is the provider-reported prompt tokens of the last
	// parent completion; lastHistoryLen is len(history) at that completion.
	// Together they seed the compaction token estimate at turn boundaries.
	lastPromptTokens int
	lastHistoryLen   int
	// lastCompactTokens is the estimated tokens at the last compaction
	// attempt: the trigger skips while the estimate does not grow, so a
	// failed compaction is retried at the next boundary only once new
	// messages arrive.
	lastCompactTokens int

	bg            *bgScheduler
	inject        chan backgroundNotification
	deliveryInbox *DeliveryInbox

	billingNoticeMu  sync.Mutex
	billingNoticeIDs map[string]struct{}

	// clientTools is the per-turn broker of pending client tool calls
	// (CompletionRequest.ClientTools, created by the chat at StartTurn).
	clientTools *clienttools.Broker
	// clientDefs is the user client tool registry, loaded once per
	// turn; parentClientTools is the orchestrator's resolved intersection
	// with its external_tools_enabled names (authorized order) and
	// parentClientToolByName its name lookup for dispatch.
	clientDefs             []clienttools.Definition
	parentClientTools      []clienttools.Definition
	parentClientToolByName map[string]clienttools.Definition
}

func (st *turnState) appendHistory(messages ...Message) {
	st.history = append(st.history, messages...)
	st.recordHistory(messages)
}

func (st *turnState) recordHistory(messages []Message) {
	if st.req.HistoryAppend != nil && len(messages) > 0 {
		st.req.HistoryAppend(messages)
	}
}

func (st *turnState) emitDisplayTextWithProducer(producerCtx context.Context, t string, agent *AgentRef, payload map[string]any) error {
	approved := st.displayPrivacyApproved() && displayApprovedForTurn(producerCtx, st.req.PrivacyTurn)
	if st.lifecycle != nil {
		if err := st.lifecycle.eventDisplayText(t, agent, payload, approved); err != nil {
			return fmt.Errorf("orchestrator: emit %s: %w", t, err)
		}
		return nil
	}
	event := NewEvent(t, agent, payload)
	event.displayTextProvenance = approved
	event.providerOutput = true
	if err := st.sink.Emit(st.ctx, event); err != nil {
		return fmt.Errorf("orchestrator: emit %s: %w", t, err)
	}
	return nil
}

func (st *turnState) emit(t string, agent *AgentRef, payload map[string]any) error {
	if st.lifecycle != nil {
		if err := st.lifecycle.event(t, agent, payload); err != nil {
			return fmt.Errorf("orchestrator: emit %s: %w", t, err)
		}
		return nil
	}
	if err := st.sink.Emit(st.ctx, NewEvent(t, agent, payload)); err != nil {
		return fmt.Errorf("orchestrator: emit %s: %w", t, err)
	}
	return nil
}

func (rt *Runtime) executeParentLoop(st *turnState) error {
	var delegateFPs []string
	var delegateWarnings int
	for {
		if err := st.ctx.Err(); err != nil {
			return errTurnCancelled
		}
		if _, err := st.drainDeliveryInputs(); err != nil {
			return err
		}
		if st.turns >= maxParentIterations {
			return errMaxIterations
		}
		st.turns++
		refusalOnly := st.pendingNumericToolRefusal

		// Token-based compaction trigger, evaluated at every turn boundary
		// before the parent messages are built. On trigger the runtime emits
		// agent.context.compacting, produces the compact and rewrites the
		// working history as [system(compact)] + messages from the last user
		// message onward; the chat layer mirrors the rewrite and the
		// persisted context when it intercepts agent.context.compacted.
		if !refusalOnly {
			if err := rt.maybeCompact(st); err != nil {
				return err
			}
		}
		if st.ctx.Err() != nil || st.lifecycle.isClosed() {
			return errTurnCancelled
		}

		msgs := rt.buildParentMessages(st)
		if st.pendingNumericToolReplan {
			hint := numericToolReplanHint
			if name := st.wikiLookupName(); name != "" {
				hint += " If the user explicitly asked for workspace Wiki content, use foreground delegate_task with subagent_type " + name + " instead of retrying an application document-listing tool. This is a different authorized lookup path; keep all user constraints."
			}
			msgs = append(msgs, Message{Role: "system", Content: hint, piiPrepared: true})
			st.pendingNumericToolReplan = false
		}
		if st.pendingShapeToolReplan {
			msgs = append(msgs, Message{Role: "system", Content: liveShapeToolReplanHint, piiPrepared: true})
			st.pendingShapeToolReplan = false
		}
		if st.pendingDelegateReferenceReplan {
			msgs = append(msgs, Message{Role: "system", Content: delegateReferenceReplanHint, piiPrepared: true})
			st.pendingDelegateReferenceReplan = false
		}
		tools := make([]Tool, 0, 2)
		if names := invocableNames(st.team); len(names) > 0 {
			tools = append(tools, DelegateTaskTool(names, strings.Join(invocableDescriptions(st.team), ", ")))
		}
		if chatTitleEnabled(st.team.Orchestrator) {
			tools = append(tools, SetChatTitleTool())
		}
		if st.perms["generate_image"] {
			tools = append(tools, generateImageTool())
		}
		if st.perms["register_artifact"] {
			tools = append(tools, registerArtifactTool())
		}
		if nativeToolEnabled(st.team.Orchestrator) && st.perms[cronToolName] {
			tools = append(tools, CronTool())
		}
		workspacePerms := st.parentWorkspacePermissions()
		if st.fs != nil {
			tools = append(tools, workspaceFileTools(workspacePerms)...)
		}
		if workspacePerms.Allowed("read") {
			tools = append(tools, skillReadTool())
		}
		tools = append(tools, st.parentUtilityTools()...)
		if st.exposeClientTools() {
			for _, def := range st.parentClientTools {
				if st.permitsRelayClientTool(def.Name) {
					tools = append(tools, clientToolToTool(def))
				}
			}
		}

		if st.req.ContextSummary {
			if len(tools) > 0 || st.turns != 1 {
				return &codedError{code: "context_import_policy", err: fmt.Errorf("client summary cannot execute tools or continue")}
			}
			if err := rt.checkSummaryBudget(st.ctx, st.model, msgs, st.req.MaxOutputTokens); err != nil {
				return err
			}
		}

		if refusalOnly {
			msgs = append(msgs, Message{Role: "system", Content: numericToolRefusalHint, piiPrepared: true})
			tools = nil
		}

		if hasAttachmentContext(st.history) && !st.isPlanTurn() {
			if err := rt.checkAttachmentProviderInput(st.ctx, st.model, msgs, tools); err != nil {
				return err
			}
		}
		var res ProviderResponse
		var err error
		var streamed string
		provider := st.rootProvider()
		finishCost := usage.BeginCost(st.ctx)
		providerCtx := st.ctx
		if st.req.PrivacyTurn != nil {
			providerCtx = withScopedDisplayPrivacy(st.ctx, st.req.ProjectID)
		}
		if !st.isPlanTurn() {
			providerCtx, err = parentReasoningContext(providerCtx, st.team.Orchestrator, st.req.ReasoningEffort)
			if err != nil {
				finishCost(providerCostObservation(ProviderResponse{}, err))
				return err
			}
		}
		if st.req.MaxOutputTokens > 0 {
			// A continuation may encounter a newly refreshed catalogue. Never
			// silently exceed a newly lowered limit or drop the pinned cap.
			if err := rt.ValidateRootMaxOutputTokens(providerCtx, st.model, st.req.MaxOutputTokens); err != nil {
				finishCost(providerCostObservation(ProviderResponse{}, err))
				return &codedError{code: "unsupported_max_output_tokens", err: err}
			}
			providerCtx = withMaxOutputTokens(providerCtx, st.req.MaxOutputTokens)
		}
		if sp, ok := provider.(StreamingProvider); ok {
			res, err = sp.ChatStream(providerCtx, st.model, msgs, tools, func(delta string) error {
				// The final refusal is emitted only after the complete response is
				// validated, so a tool proposal cannot leak a partial answer.
				if refusalOnly {
					return nil
				}
				streamed += delta
				return st.emitDisplayTextWithProducer(providerCtx, EventAgentTextDelta, orchestratorRef(st.team, st.parentInstanceID), map[string]any{"delta": delta})
			})
		} else {
			res, err = provider.Chat(providerCtx, st.model, msgs, tools)
		}
		finishCost(providerCostObservation(res, err))
		if res.Model != "" {
			st.lifecycle.updateParent(func(completion *Completion) { completion.ReportedModel = res.Model })
		}
		st.lifecycle.addUsage(res.PromptTokens, res.CompletionTokens, res.CostUSD)
		if err != nil {
			if st.ctx.Err() != nil {
				return errTurnCancelled
			}
			// The privacy wrapper rejected the full proposal before dispatch
			// or display. Only a fixed hint, never rejected model arguments,
			// is sent to one fresh authorized inference.
			var rejected *rejectedDelegateReference
			if errors.As(err, &rejected) && st.req.PrivacyTurn != nil &&
				!st.usedDelegateReferenceReplan && !st.usedShapeToolReplan && !st.usedNumericToolReplan &&
				!refusalOnly && !st.isPlanTurn() && !st.req.ContextSummary && !st.foregroundOnlyBoundTurn() &&
				streamed == "" && st.turns < maxParentIterations && !st.lifecycle.isClosed() &&
				st.reauthorizeAdmission() == nil {
				if noticeErr := st.emitBillingSettlement(res.SettlementNotices); noticeErr != nil {
					return noticeErr
				}
				st.usedDelegateReferenceReplan = true
				st.pendingDelegateReferenceReplan = true
				continue
			}
			if noticeErr := st.emitBillingFailure(err); noticeErr != nil {
				return noticeErr
			}
			return mapBillingError(err)
		}
		if err := st.emitBillingSettlement(res.SettlementNotices); err != nil {
			return err
		}
		if st.req.MaxOutputTokens > 0 && res.outputCapIncomplete {
			return &codedError{code: "max_output_tokens_incomplete", err: ErrMaxOutputTokensIncomplete}
		}
		if st.ctx.Err() != nil {
			return errTurnCancelled
		}
		st.lastPromptTokens = res.PromptTokens
		st.lastHistoryLen = len(st.history)

		if refusalOnly {
			content := numericToolRefusalLimitation
			if len(res.Message.ToolCalls) == 0 && strings.TrimSpace(res.Message.Content) != "" {
				content += "\n\n" + res.Message.Content
			}
			st.history = append(st.history, Message{Role: "assistant", Content: content, providerText: st.req.PrivacyTurn != nil, protectedHistory: st.req.PrivacyTurn != nil})
			st.finalText = content
			return st.emitDisplayTextWithProducer(st.foregroundDisplayProducerContext(), EventAgentTextDelta, orchestratorRef(st.team, st.parentInstanceID), map[string]any{"delta": content})
		}

		if len(res.Message.ToolCalls) > 0 {
			if st.req.ContextSummary {
				return &codedError{code: "context_import_policy", err: fmt.Errorf("client summary cannot execute tool calls")}
			}
			looped := false
			for _, tc := range res.Message.ToolCalls {
				if tc.Name != "delegate_task" {
					continue
				}
				fp := toolFingerprint(tc.Name, tc.Arguments)
				delegateFPs = append(delegateFPs, fp)
				if hasRepeatedPattern(delegateFPs, 3) {
					delegateWarnings++
					if delegateWarnings >= loopEscalateAfter {
						return fmt.Errorf("%w: delegate_task", errToolLoop)
					}
					st.appendHistory(Message{Role: "user", Content: loopWarningMessage})
					delegateFPs = nil
					looped = true
					break
				}
			}
			if looped {
				continue
			}
			assistantCall := Message{Role: "assistant", Content: "", providerText: st.req.PrivacyTurn != nil, ToolCalls: append([]ToolCall(nil), res.Message.ToolCalls...)}
			results, execErr := rt.executeParentTools(st, res.Message.ToolCalls, tools)
			if st.pendingNumericToolReplan || st.pendingShapeToolReplan || st.pendingNumericToolRefusal {
				continue
			}
			if len(results) == 0 && execErr != nil {
				return execErr
			}
			// Only broker-accepted scoped responses close current numeric calls.
			// Close before protecting their already-completed evidence, since
			// the result itself may extend the authoritative dictionary.
			for i, result := range results {
				closeSignedNumericCall(st.req.PrivacyTurn, &assistantCall.ToolCalls[i], result.closedSignedClientResult)
			}
			added := make([]Message, 0, 1+len(results))
			added = append(added, assistantCall)
			for i, result := range results {
				message := approvedToolResultMessage(res.Message.ToolCalls[i], result.content)
				if st.req.PrivacyTurn != nil {
					protected, protectErr := protectParentToolHistoryMessage(withScopedDisplayPrivacy(st.ctx, st.req.ProjectID), st.req.PrivacyTurn, message)
					if protectErr != nil {
						st.failPrivacy()
						return PrivacyBoundaryError(protectErr)
					}
					message = protected
				}
				added = append(added, message)
			}
			if st.req.PrivacyTurn != nil {
				protectedCall, protectErr := protectParentToolHistoryMessage(withScopedDisplayPrivacy(st.ctx, st.req.ProjectID), st.req.PrivacyTurn, assistantCall)
				if protectErr != nil {
					st.failPrivacy()
					return PrivacyBoundaryError(protectErr)
				}
				added[0] = protectedCall
			}
			st.appendHistory(added...)
			if execErr != nil {
				return execErr
			}
			if st.usedNumericToolReplan {
				for _, result := range results {
					if result.verifiedClientResult {
						st.numericToolReplanVerified = true
					}
				}
			}
			continue
		}

		content := res.Message.Content
		if streamed != "" && !st.req.Anonymize {
			content = streamed
		}
		st.history = append(st.history, Message{Role: "assistant", Content: content, providerText: st.req.PrivacyTurn != nil, protectedHistory: st.req.PrivacyTurn != nil})
		if content == "" {
			continue
		}
		if streamed == "" {
			if err := st.emitDisplayTextWithProducer(st.foregroundDisplayProducerContext(), EventAgentTextDelta, orchestratorRef(st.team, st.parentInstanceID), map[string]any{"delta": content}); err != nil {
				return err
			}
		}
		n, err := st.drainDeliveryInputs()
		if err != nil {
			return err
		}
		if n > 0 {
			st.finalText = ""
			continue
		}
		if st.bg.expected() == 0 {
			st.finalText = content
		}
		return nil
	}
}

func (rt *Runtime) buildParentMessages(st *turnState) []Message {
	if st.req.ClientTurnContext != nil {
		return append([]Message{{Role: "system", Content: st.req.ClientTurnContext.SystemPrompt}}, cloneMessages(st.history)...)
	}
	systemPrompt := OrchestratorPrompt(st.team.Orchestrator, invocableDescriptions(st.team))
	if name := st.wikiLookupName(); name != "" {
		if protectedWikiReads(st.team.Orchestrator) {
			systemPrompt += "\nFor Wiki requests, use authorized application tools to obtain authoritative opaque file IDs or citation paths if needed, then delegate to " + name + " with those references and request protected document excerpts and citation paths. Never use generic read(path) for protected Wiki content."
		} else {
			systemPrompt += "\nWhen the user explicitly asks for workspace Wiki content, go straight to foreground delegate_task with subagent_type " + name + ", even if application document-listing or search tools are also exposed. Application listings are not the workspace Wiki; do not call them first or use them as a substitute for Wiki evidence. Ask the Wiki lookup for exact /wiki/raw or /wiki/artifacts paths and use read(path) to inspect them before relying on them. This preference does not change routing for questions about non-Wiki application data."
		}
	}
	workspacePerms := st.parentWorkspacePermissions()
	systemPrompt += skillCatalogPrompt(workspacePerms.Allowed("read"), st.skillCatalog)
	if st.fs != nil && workspacePerms.Allowed("read") && workspacePerms.Allowed("write") && st.parentCanWriteSkills() {
		systemPrompt += "\nFor a request to create, revise, or remove a workspace skill, use skill_read with the title create_skills first and carry out the permitted workspace operations directly."
	}
	out := make([]Message, 0, len(st.history)+1)
	out = append(out, Message{Role: "system", Content: systemPrompt})
	out = append(out, cloneMessages(st.history)...)
	return out
}

func invocableNames(team TeamDefinition) []string {
	subs := team.Subagents()
	names := make([]string, 0, len(subs))
	for _, m := range subs {
		names = append(names, m.Agent.Name)
	}
	return names
}

func invocableDescriptions(team TeamDefinition) []string {
	subs := team.Subagents()
	out := make([]string, 0, len(subs))
	for _, m := range subs {
		out = append(out, m.Agent.Name+" ("+m.CapabilityHint()+")")
	}
	return out
}

// resolveClientTools intersects an agent's authorized client tool names
// (agent_definition.external_tools_enabled, converted to the resolver's
// authorized order and reporting the dropped names as warnings (DRC client
// tools §permission model).
func resolveClientTools(authorized []ToolSpec, registered []clienttools.Definition) ([]clienttools.Definition, []clienttools.Warning) {
	auth := make([]clienttools.AuthorizedTool, 0, len(authorized))
	for _, spec := range authorized {
		if reservedTool(spec.Name) {
			continue
		}
		auth = append(auth, clienttools.AuthorizedTool{Name: spec.Name})
	}
	known := make([]clienttools.Definition, 0, len(registered))
	for _, def := range registered {
		if reservedTool(def.Name) {
			continue
		}
		known = append(known, def)
	}
	return clienttools.Resolve(auth, known)
}

// logClientToolWarnings logs the authorized-but-unregistered client tool
// names of one agent: the directive requires the drop to be logged, the
// agent must not see the tool.
func logClientToolWarnings(agentName string, warnings []clienttools.Warning) {
	for _, w := range warnings {
		log.Printf("orchestrator: client tool %q for agent %s is not registered for the user (%s); the agent will not see it", w.Name, agentName, w.Reason)
	}
}

// parentClientToolEmit returns the EmitFunc the broker uses to attribute
// agent.tool.request/result events to the orchestrator of the turn.
func parentClientToolEmit(st *turnState) clienttools.EmitFunc {
	return func(eventType string, payload map[string]any) error {
		return st.emit(eventType, orchestratorRef(st.team, st.parentInstanceID), payload)
	}
}

func estimateBytes(h []Message) int {
	n := 0
	for _, m := range h {
		n += len(m.Role) + len(m.Content) + len(m.ToolCallID) + 32
		for _, call := range m.ToolCalls {
			n += len(call.ID) + len(call.Name) + len(call.Arguments)
		}
	}
	return n
}
