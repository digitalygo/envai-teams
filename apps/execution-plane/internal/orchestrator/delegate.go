package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"golang.org/x/sync/errgroup"
)

type delegateArgs struct {
	Description    string `json:"description"`
	Prompt         string `json:"prompt"`
	SubagentType   string `json:"subagent_type"`
	TaskID         string `json:"task_id"`
	Background     bool   `json:"background"`
	Scheduling     string `json:"scheduling,omitempty"`
	providerPrompt bool
}

func parseDelegateArgs(raw string) (delegateArgs, error) {
	m, err := ParseToolArguments(raw)
	if err != nil {
		return delegateArgs{}, err
	}
	b, err := json.Marshal(m)
	if err != nil {
		return delegateArgs{}, err
	}
	var a delegateArgs
	if err := json.Unmarshal(b, &a); err != nil {
		return delegateArgs{}, err
	}
	return a, nil
}

type toolResult struct {
	content                  string
	isError                  bool
	fatal                    bool
	verifiedClientResult     bool
	closedSignedClientResult bool
}

func delegationDepthGuard(depth, limit int) error {
	return subagent.CheckDepth(depth, limit)
}

func (st *turnState) foregroundOnlyBoundTurn() bool {
	return st.req.LocalDelegation != nil || st.req.LocalOperation != nil
}

func foregroundOnlyDelegationResult() toolResult {
	return toolResult{content: StructuredToolError("client_inference_unavailable", ErrClientInferenceUnavailable.Error()), isError: true}
}

func depthFailureResult(err error, background bool) toolResult {
	if background {
		return toolResult{content: StructuredToolError("depth_limit", err.Error()), isError: true}
	}
	return toolResult{content: ForegroundErrorToolResult("", "failed", err.Error()), isError: true}
}

func ForegroundLimitError() string {
	return StructuredToolError("task_rejected",
		fmt.Sprintf("foreground delegation limit reached (%d) per turn", maxForegroundDelegationsPerTurn))
}

func (rt *Runtime) executeParentTools(st *turnState, calls []ToolCall, offered ...[]Tool) ([]toolResult, error) {
	results := make([]toolResult, len(calls))
	if st.ctx.Err() != nil || st.lifecycle.isClosed() {
		for i := range results {
			results[i] = toolResult{content: StructuredToolError("task_rejected", "turn is no longer active"), isError: true}
		}
		return results, nil
	}
	outbound, err := prepareToolDispatch(st.foregroundDisplayProducerContext(), st.req.PrivacyTurn, calls)
	if err != nil {
		var invalidShape *rejectedLiveNumericShape
		if errors.As(err, &invalidShape) && !st.usedNumericToolReplan && !st.usedShapeToolReplan && st.turns < maxParentIterations && st.ctx.Err() == nil {
			if _, allowed := st.parentClientToolByName[invalidShape.toolName]; allowed && st.permitsRelayClientTool(invalidShape.toolName) && st.reauthorizeAdmission() == nil {
				st.usedShapeToolReplan = true
				st.pendingShapeToolReplan = true
				return nil, nil
			}
		}
		var rejected *rewrittenNumericToolArgument
		if errors.As(err, &rejected) && !st.usedShapeToolReplan && st.turns < maxParentIterations && st.ctx.Err() == nil {
			if _, allowed := st.parentClientToolByName[rejected.toolName]; allowed && st.permitsRelayClientTool(rejected.toolName) {
				if !st.usedNumericToolReplan {
					st.usedNumericToolReplan = true
					st.pendingNumericToolReplan = true
					return nil, nil
				}
				// Only recover from a later rewritten-number refusal when a verified
				// client result already survived the first replan. No part of the
				// rejected batch has executed, and the next inference has no tools.
				if st.numericToolReplanVerified && len(offered) == 1 &&
					st.offeredNumericRefusalClientTool(rejected.toolName, offered[0]) &&
					!st.hasLiveRelay() && !st.foregroundOnlyBoundTurn() &&
					st.bg != nil && st.bg.expected() == 0 && st.reauthorizeAdmission() == nil {
					inputs, sealed := st.deliveryInbox.SealIfEmpty()
					if appendErr := st.appendDeliveryInputs(inputs); appendErr != nil {
						return nil, appendErr
					}
					if sealed {
						st.pendingNumericToolRefusal = true
						return nil, nil
					}
				}
			}
		}
		st.failPrivacy()
		return nil, err
	}
	var fg []int
	fgArgs := make([]delegateArgs, len(calls))
	accepted := 0

	for i, tc := range outbound {
		if err := st.reauthorizeAdmission(); err != nil {
			results[i] = toolResult{content: StructuredToolError("authorization_revoked", "project key is no longer active"), isError: true}
			continue
		}
		if st.req.ClientTurnContext != nil {
			if def, ok := st.parentClientToolByName[tc.Name]; ok {
				results[i] = rt.executeParentClientTool(st, tc, def)
				st.lifecycle.addRootToolCall()
			} else {
				results[i] = toolResult{content: StructuredToolError("permission_denied", "tool is not declared for this turn"), isError: true}
			}
			continue
		}
		switch tc.Name {
		case "delegate_task":
			a, err := parseDelegateArgs(tc.Arguments)
			if err != nil {
				results[i] = toolResult{content: StructuredToolError("invalid_args", ErrInvalidArgsMessage), isError: true}
				continue
			}
			if turn := st.req.PrivacyTurn; turn != nil {
				startedAt := time.Now()
				a.providerPrompt = tc.piiArgumentsPrepared && tc.clientCorrelation.valid(turn, tc.ID)
				if a.providerPrompt {
					if err := ValidateProviderText(turn, a.Description); err != nil {
						logBoundToolPrivacyFailure(st.ctx, turn, "delegate_task", "delegate_description", err, time.Since(startedAt))
						st.failPrivacy()
						return nil, PrivacyBoundaryError(err)
					}
					if err := ValidateProviderText(turn, a.Prompt); err != nil {
						logBoundToolPrivacyFailure(st.ctx, turn, "delegate_task", "delegate_prompt", err, time.Since(startedAt))
						st.failPrivacy()
						return nil, PrivacyBoundaryError(err)
					}
				}
				a.SubagentType, err = st.req.PrivacyTurn.ResolveLocal(a.SubagentType)
				if err != nil {
					logBoundToolPrivacyFailure(st.ctx, turn, "delegate_task", "delegate_type", err, time.Since(startedAt))
					st.failPrivacy()
					return nil, PrivacyBoundaryError(err)
				}
			}
			if a.TaskID != "" {
				if st.foregroundOnlyBoundTurn() {
					results[i] = foregroundOnlyDelegationResult()
					continue
				}
				if ok, text := st.updateActiveTask(a.TaskID, a.Prompt, a.providerPrompt); ok {
					results[i] = toolResult{content: text, isError: false}
					continue
				}
				results[i] = toolResult{content: TaskNotActiveError(), isError: true}
				continue
			}
			if err := delegationDepthGuard(st.depth, rt.cfg.SubagentDepth); err != nil {
				results[i] = depthFailureResult(err, a.Background)
				continue
			}
			if a.Background && a.SubagentType == st.wikiLookupName() {
				results[i] = toolResult{content: StructuredToolError("invalid_args", "Wiki lookup requires foreground delegation"), isError: true}
				continue
			}
			if a.Background {
				results[i] = rt.startBackgroundDelegate(st, a)
				continue
			}
			if accepted >= maxForegroundDelegationsPerTurn {
				results[i] = toolResult{content: ForegroundLimitError(), isError: true}
				continue
			}
			accepted++
			fg = append(fg, i)
			fgArgs[i] = a
		case setChatTitleToolName:
			results[i] = rt.executeParentSetChatTitle(st, tc)
		case "generate_image":
			results[i] = rt.executeParentImageTool(st, tc)
			st.lifecycle.addRootToolCall()
		case "register_artifact":
			results[i] = rt.executeParentRegisterArtifactTool(st, tc)
			st.lifecycle.addRootToolCall()
		case deleteArtifactToolName:
			if def, ok := st.parentClientToolByName[tc.Name]; ok {
				if !st.permitsRelayClientTool(tc.Name) {
					results[i] = toolResult{content: StructuredToolError("client_inference_unavailable", ErrClientInferenceUnavailable.Error()), isError: true}
					continue
				}
				results[i] = rt.executeParentClientTool(st, tc, def)
				st.lifecycle.addRootToolCall()
				continue
			}
			results[i] = toolResult{content: StructuredToolError("permission_denied", deleteArtifactToolName+" is not permitted for this agent"), isError: true}
			st.lifecycle.addRootToolCall()
		case "execute", "exa_search", "exa_contents", "calculator", "convert_units":
			result, err := rt.executeParentUtilityTool(st, tc)
			if err != nil {
				return nil, err
			}
			results[i] = result
		case cronToolName:
			results[i] = rt.executeCronTool(st.ctx, st, orchestratorRef(st.team, st.parentInstanceID), st.team.Orchestrator, st.perms, tc)
			st.lifecycle.addRootToolCall()
		case skillReadToolName, "read", "list", "stat", "write", deleteWorkspaceFileToolName:
			results[i] = rt.executeParentWorkspaceTool(st, tc)
			st.lifecycle.addRootToolCall()
		default:
			// Client tools authorized for the orchestrator are delegated to
			// the per-turn broker, never to the built-in executor; the
			// broker signs the request, emits agent.tool.request and blocks
			// the branch until the client posts tool-output (or the timeout
			// fires, or the turn is cancelled). The provider call id of the
			// tool call stays the message binding: the loop pairs each
			// result with the matching ToolCall.ID.
			if def, ok := st.parentClientToolByName[tc.Name]; ok {
				if !st.permitsRelayClientTool(tc.Name) {
					results[i] = toolResult{content: StructuredToolError("client_inference_unavailable", ErrClientInferenceUnavailable.Error()), isError: true}
					continue
				}
				results[i] = rt.executeParentClientTool(st, tc, def)
				st.lifecycle.addRootToolCall()
				continue
			}
			results[i] = toolResult{content: StructuredToolError("unknown_tool", "unknown tool: "+tc.Name), isError: true}
		}
	}

	if len(fg) > 0 {
		g, gctx := errgroup.WithContext(st.ctx)
		for _, i := range fg {
			i := i
			a := fgArgs[i]
			g.Go(func() error {
				results[i] = rt.executeForegroundDelegate(gctx, st, a)
				return nil
			})
		}
		_ = g.Wait()
	}
	for _, r := range results {
		if r.fatal {
			return results, errToolLoop
		}
	}
	return results, nil
}

// executeParentClientTool runs one client tool call of the orchestrator
// through the per-turn broker: the broker signs the request, emits
// agent.tool.request, waits for the client output (or the deadline) and
// returns the tool message content the loop appends as role=tool. A nil
// broker or a registry not configured answers a structured error; a broken
// request emission fails the turn (the stream is unusable anyway).
// Check the tools actually offered on this inference, not just a registry
// entry. A shadowed or duplicate built-in name is not an eligible client tool.
func (st *turnState) offeredNumericRefusalClientTool(name string, offered []Tool) bool {
	if _, registered := st.parentClientToolByName[name]; !registered || !st.exposeClientTools() || !st.permitsRelayClientTool(name) {
		return false
	}
	found := false
	for _, tool := range offered {
		if tool.Name != name {
			continue
		}
		if found || tool.Kind != ToolKindClient {
			return false
		}
		found = true
	}
	return found
}

func (rt *Runtime) executeParentClientTool(st *turnState, tc ToolCall, def clienttools.Definition) toolResult {
	if st.clientTools == nil {
		return toolResult{content: StructuredToolError("client_tools_error", "client tools are not configured for this chat"), isError: true}
	}
	def = bindClientToolPIIPolicy(def, tc, st.req.PrivacyTurn)
	output, isError, resolved, err := st.clientTools.RequestWithResolution(st.ctx, def, json.RawMessage(tc.Arguments), parentClientToolEmit(st))
	if err != nil {
		return toolResult{content: StructuredToolError("client_tools_error", sanitizeError(err)), isError: true}
	}
	return toolResult{content: output, isError: isError, verifiedClientResult: !isError && strings.TrimSpace(output) != "", closedSignedClientResult: resolved}
}

func (rt *Runtime) executeForegroundDelegate(ctx context.Context, st *turnState, a delegateArgs) toolResult {
	return rt.executeForegroundDelegatePinned(ctx, st, a, "", false)
}

func (rt *Runtime) executeForegroundDelegatePinned(ctx context.Context, st *turnState, a delegateArgs, pinnedModel string, usePinnedModel bool) toolResult {
	if err := st.reauthorizeAdmission(); err != nil {
		return toolResult{content: StructuredToolError("authorization_revoked", "project key is no longer active"), isError: true}
	}
	if gate := rt.foregroundGate(st); gate != nil {
		select {
		case gate <- struct{}{}:
			defer func() { <-gate }()
		case <-ctx.Done():
			return toolResult{content: ForegroundLimitError(), isError: true}
		}
	}
	member, ok := st.subagentByType(a.SubagentType)
	if !ok {
		return toolResult{content: ForegroundErrorToolResult("", "failed", UnknownAgentError(a.SubagentType)), isError: true}
	}
	derived := st.derivePermissions(member)
	planModel, hasPlan, malformed := planModelSignal(member.Agent)
	if malformed {
		return toolResult{content: StructuredToolError("client_inference_unavailable", fmt.Sprintf("%s: malformed %s", ErrClientInferenceUnavailable, PlanModelConfigKey)), isError: true}
	}
	var clientProvider StreamingProvider
	var childModel string
	localDelegation := false
	projectChild := false
	switch {
	case usePinnedModel:
		if hasPlan || pinnedModel == "" {
			return toolResult{content: StructuredToolError("client_inference_unavailable", ErrClientInferenceUnavailable.Error()), isError: true}
		}
		childModel = pinnedModel
	case st.req.LocalDelegation != nil:
		declaredModel, declared := st.req.LocalDelegation.Members[a.SubagentType]
		if rt.resolver == nil {
			return toolResult{content: StructuredToolError("client_inference_unavailable", ErrClientInferenceUnavailable.Error()), isError: true}
		}
		freshTeam, err := rt.resolver.ResolveTeam(ctx, st.req.ProjectID, st.req.WorkspaceID, st.req.ChatID)
		if err != nil {
			return toolResult{content: StructuredToolError("client_inference_unavailable", ErrClientInferenceUnavailable.Error()), isError: true}
		}
		if st.req.LocalDelegation.TeamID != "" && freshTeam.ID != st.req.LocalDelegation.TeamID {
			return toolResult{content: StructuredToolError("client_inference_unavailable", ErrClientInferenceUnavailable.Error()), isError: true}
		}
		freshMember, found := subagentByName(freshTeam, a.SubagentType)
		if !found {
			return toolResult{content: StructuredToolError("client_inference_unavailable", ErrClientInferenceUnavailable.Error()), isError: true}
		}
		freshPlanModel, freshHasPlan, freshMalformed := planModelSignal(freshMember.Agent)
		if declared {
			if freshMalformed || !freshHasPlan || freshPlanModel != declaredModel {
				return toolResult{content: StructuredToolError("client_inference_unavailable", ErrClientInferenceUnavailable.Error()), isError: true}
			}
			if st.req.LocalDelegation.Pins != nil {
				pin, pinned := st.req.LocalDelegation.Pins[a.SubagentType]
				freshPin, pinOK := NewLocalDelegationMemberPin(freshMember)
				if !pinned || !pinOK || freshPin != pin {
					return toolResult{content: StructuredToolError("client_inference_unavailable", ErrClientInferenceUnavailable.Error()), isError: true}
				}
			}
			if len(a.Prompt) == 0 || len(a.Prompt) > MaxLocalDelegationTaskBytes {
				return toolResult{content: ForegroundErrorToolResult("", "failed", LocalDelegationFailedReceipt), isError: true}
			}
			member = freshMember
			derived = st.derivePermissions(member)
			localDelegation = true
			childModel = declaredModel
		} else {
			if freshMalformed || freshHasPlan {
				return toolResult{content: StructuredToolError("client_inference_unavailable", ErrClientInferenceUnavailable.Error()), isError: true}
			}
			member = freshMember
			derived = st.derivePermissions(member)
			projectChild = true
		}
	case member.wikiLookup && st.isPlanTurn():
		clientProvider = st.planChildProvider()
		if clientProvider == nil {
			return toolResult{content: StructuredToolError("client_inference_unavailable", ErrClientInferenceUnavailable.Error()), isError: true}
		}
		childModel = st.model
	case hasPlan:
		clientProvider = st.planChildProvider()
		if clientProvider == nil {
			return toolResult{content: StructuredToolError("client_inference_unavailable", ErrClientInferenceUnavailable.Error()), isError: true}
		}
		childModel = planModel
	default:
		projectChild = true
	}
	if projectChild && !localDelegation {
		parentEffective := st.model
		if st.isPlanTurn() {
			parentEffective = ""
		}
		resolved, err := rt.resolver.ResolveMemberModel(ctx, member.Agent, parentEffective)
		if err != nil {
			return toolResult{content: ForegroundErrorToolResult("", "failed", sanitizeError(err)), isError: true}
		}
		childModel = resolved
	}
	child := rt.newChildTask(st, member, derived, a, childModel)
	child.clientProvider = clientProvider
	child.localDelegation = localDelegation
	childCtx, cancel := context.WithCancel(st.ctx)
	if st.req.PrivacyTurn != nil {
		childCtx = withScopedDisplayPrivacy(childCtx, st.req.ProjectID)
	}
	child.ctx, child.cancel = childCtx, cancel
	if !rt.registerChild(child) {
		cancel()
		return toolResult{content: StructuredToolError("task_rejected", "turn is no longer active"), isError: true}
	}
	defer rt.unregisterChild(child.id)
	defer cancel()

	emitDelegated := st.emit
	if a.providerPrompt {
		emitDelegated = func(t string, agent *AgentRef, payload map[string]any) error {
			return st.emitDisplayTextWithProducer(st.ctx, t, agent, payload)
		}
	}
	if err := emitDelegated(EventAgentDelegated, orchestratorRef(st.team, st.parentInstanceID), map[string]any{
		"child_instance_id": childInstanceID(child),
		"child_name":        member.Agent.Name,
		"mode":              "foreground",
		"title":             a.Description,
		"task":              a.Prompt,
	}); err != nil {
		return toolResult{content: ForegroundErrorToolResult("", "failed", sanitizeError(err)), isError: true}
	}
	admitted, err := st.lifecycle.startChild(child, map[string]any{
		"name":      child.agent.Name,
		"role":      child.agent.Role,
		"model":     child.completion.Model,
		"parent_id": st.parentInstanceID,
	})
	if err != nil {
		return toolResult{content: ForegroundErrorToolResult("", "failed", sanitizeError(err)), isError: true}
	}
	if !admitted {
		return toolResult{content: StructuredToolError("task_rejected", "turn is no longer active"), isError: true}
	}

	var out string
	var taskErr error
	if localDelegation {
		out, taskErr = rt.executeLocalDelegationChild(childCtx, st, child, member, a)
		if taskErr == nil && st.req.PrivacyTurn != nil && strings.TrimSpace(out) != "" {
			if err := ValidateProviderText(st.req.PrivacyTurn, out); err != nil {
				taskErr = PrivacyBoundaryError(err)
			}
		}
	} else {
		parentModel := st.model
		if usePinnedModel {
			parentModel = childModel
		}
		out, taskErr = rt.executeChild(childCtx, st.team, member, derived, a.Prompt, parentModel, child)
	}
	summary := out
	switch {
	case taskErr == nil:
		if localDelegation && st.req.LocalDelegation.ShareFinalResult {
			summary = "local task completed; result returned to the requesting orchestrator"
		}
	case errors.Is(taskErr, errChildCancelled):
		summary = "task cancelled"
	default:
		summary = sanitizeError(taskErr)
	}
	st.lifecycle.finishChild(child, taskErr, summary)
	switch {
	case taskErr == nil:
		return toolResult{content: ForegroundToolResult(child.id, "completed", out), isError: false}
	case errors.Is(taskErr, ErrPrivacyBoundary):
		st.failPrivacy()
		return toolResult{content: ForegroundErrorToolResult(child.id, "failed", "privacy protection failed"), isError: true}
	case errors.Is(taskErr, errChildCancelled):
		return toolResult{content: ForegroundErrorToolResult(child.id, "failed", "task cancelled"), isError: true}
	case errors.Is(taskErr, errToolLoop):
		return toolResult{content: ForegroundErrorToolResult(child.id, "failed", sanitizeError(taskErr)), isError: true, fatal: true}
	default:
		return toolResult{content: ForegroundErrorToolResult(child.id, "failed", sanitizeError(taskErr)), isError: true}
	}
}

func (rt *Runtime) startBackgroundDelegate(st *turnState, a delegateArgs) toolResult {
	if st.foregroundOnlyBoundTurn() {
		return foregroundOnlyDelegationResult()
	}
	if err := st.reauthorizeAdmission(); err != nil {
		return toolResult{content: StructuredToolError("authorization_revoked", "project key is no longer active"), isError: true}
	}
	if st.req.DetachedTasks != nil {
		return rt.startDetachedDelegate(st, a)
	}
	member, ok := st.subagentByType(a.SubagentType)
	if !ok {
		return toolResult{content: StructuredToolError("unknown_agent", "unknown agent type: "+a.SubagentType), isError: true}
	}
	if _, present, malformed := planModelSignal(member.Agent); present {
		if malformed {
			return toolResult{content: StructuredToolError("client_inference_unavailable", fmt.Sprintf("%s: malformed %s", ErrClientInferenceUnavailable, PlanModelConfigKey)), isError: true}
		}
		return toolResult{content: StructuredToolError("client_inference_unavailable", ErrClientInferenceUnavailable.Error()), isError: true}
	}
	derived := st.derivePermissions(member)
	parentEffective := st.model
	if st.isPlanTurn() {
		parentEffective = ""
	}
	childModel, err := rt.resolver.ResolveMemberModel(st.ctx, member.Agent, parentEffective)
	if err != nil {
		return toolResult{content: StructuredToolError("model_resolution_failed", sanitizeError(err)), isError: true}
	}
	child := rt.newChildTask(st, member, derived, a, childModel)
	childCtx, cancel := context.WithCancel(st.ctx)
	child.ctx, child.cancel = childCtx, cancel
	if !rt.registerChild(child) {
		cancel()
		return toolResult{content: StructuredToolError("task_rejected", "turn is no longer active"), isError: true}
	}

	emitDelegated := st.emit
	if a.providerPrompt {
		emitDelegated = func(t string, agent *AgentRef, payload map[string]any) error {
			return st.emitDisplayTextWithProducer(st.ctx, t, agent, payload)
		}
	}
	if err := emitDelegated(EventAgentDelegated, orchestratorRef(st.team, st.parentInstanceID), map[string]any{
		"child_instance_id": childInstanceID(child),
		"child_name":        member.Agent.Name,
		"mode":              "background",
		"title":             a.Description,
		"task":              a.Prompt,
	}); err != nil {
		cancel()
		rt.unregisterChild(child.id)
		return toolResult{content: StructuredToolError("task_rejected", sanitizeError(err)), isError: true}
	}
	admitted, err := st.lifecycle.startChild(child, map[string]any{
		"name":      child.agent.Name,
		"role":      child.agent.Role,
		"model":     child.completion.Model,
		"parent_id": st.parentInstanceID,
	})
	if err != nil {
		cancel()
		rt.unregisterChild(child.id)
		return toolResult{content: StructuredToolError("task_rejected", sanitizeError(err)), isError: true}
	}
	if !admitted {
		cancel()
		rt.unregisterChild(child.id)
		return toolResult{content: StructuredToolError("task_rejected", "turn is no longer active"), isError: true}
	}

	switch st.bg.submit(child) {
	case bgRunning, bgQueued:
		return toolResult{content: BackgroundRunningToolResult(child.id), isError: false}
	default:
		cancel()
		rt.unregisterChild(child.id)
		summary := "background capacity reached"
		taskErr := errors.New(summary)
		if st.ctx.Err() != nil {
			summary = "task cancelled"
			taskErr = errChildCancelled
		}
		st.lifecycle.finishChild(child, taskErr, summary)
		return toolResult{content: BackgroundCapacityError(), isError: true}
	}
}

type childTask struct {
	clientProvider  StreamingProvider
	localDelegation bool
	detached        *DetachedTask
	costs           providerCostState
	id              string
	description     string
	role            string
	agent           *AgentRef
	completion      *Completion
	member          Member
	derived         subagent.PermissionSet
	prompt          string
	providerPrompt  bool
	st              *turnState
	ctx             context.Context
	cancel          context.CancelFunc

	mu      sync.Mutex
	sealed  bool
	updates []string
}

func (c *childTask) settle(status, reason string) Usage {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sealed {
		return c.completion.Usage
	}
	c.sealed = true
	c.completion.FinishedAt = time.Now().UTC()
	c.completion.Status = status
	c.completion.FinishReason = reason
	amount, unknown, observed := c.costs.freeze()
	if observed {
		c.completion.Usage.CostUSD = amount
	}
	c.completion.CostUnknown = unknown
	c.completion.CostUSD = pricedCost(c.completion.Usage)
	return c.completion.Usage
}

func (c *childTask) addProviderUsage(promptTokens, completionTokens int, costUSD float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sealed {
		return
	}
	c.completion.Usage.PromptTokens += promptTokens
	c.completion.Usage.CompletionTokens += completionTokens
	c.completion.Usage.CostUSD += costUSD
}

func (c *childTask) addSpriteUsage(spriteMS, spriteRAMGBMs int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sealed {
		return
	}
	c.completion.Usage.SpriteCPUMs += spriteMS
	c.completion.Usage.SpriteRAMGBMs += spriteRAMGBMs
}

func (c *childTask) addToolCall() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sealed {
		return
	}
	c.completion.Usage.ToolCalls++
}

func (c *childTask) deliverUpdate(text string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.sealed {
		return errChildSettled
	}
	if len(c.updates) >= maxChildUpdateBuffer {
		return errUpdateBufferFull
	}
	c.updates = append(c.updates, text)
	return nil
}

func (c *childTask) drainUpdates() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.updates) == 0 {
		return nil
	}
	out := c.updates
	c.updates = nil
	return out
}

func (rt *Runtime) newChildTask(st *turnState, member Member, derived subagent.PermissionSet, a delegateArgs, model string) *childTask {
	role := member.Role
	if role == "" {
		role = "leaf"
	}
	c := &Completion{
		ID:                 NewCompletionID(),
		InstanceID:         NewInstanceID(),
		ProjectID:          st.req.ProjectID,
		APIKeyID:           st.req.APIKeyID,
		WorkspaceID:        st.req.WorkspaceID,
		ChatID:             st.req.ChatID,
		TeamID:             st.team.ID,
		ParentCompletionID: st.parent.ID,
		AgentID:            member.Agent.ID,
		AgentName:          member.Agent.Name,
		AgentRole:          role,
		Model:              model,
		Status:             StatusRunning,
		StartedAt:          time.Now().UTC(),
	}
	return &childTask{
		id:             c.ID,
		description:    a.Description,
		role:           role,
		agent:          &AgentRef{InstanceID: c.InstanceID, Name: member.Agent.Name, Role: role, ParentID: st.parentInstanceID},
		completion:     c,
		member:         member,
		derived:        derived,
		prompt:         a.Prompt,
		providerPrompt: a.providerPrompt,
		st:             st,
	}
}

// childInstanceID returns the ATP instance id of a child agent.
func childInstanceID(child *childTask) string {
	return child.completion.InstanceID
}

func (rt *Runtime) registerChild(child *childTask) bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if child.st.lifecycle.isClosed() {
		return false
	}
	rt.children[child.id] = child
	return true
}

func (rt *Runtime) unregisterChild(id string) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	delete(rt.children, id)
}

func (rt *Runtime) lookupChild(id string) (*childTask, bool) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	c, ok := rt.children[id]
	return c, ok
}

func (rt *Runtime) foregroundGate(st *turnState) chan struct{} {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if ar, ok := rt.active[st.req.ChatID]; ok && ar.turnID == st.turnID {
		return ar.fg
	}
	return nil
}

func (st *turnState) subagentByType(name string) (Member, bool) {
	for _, m := range st.team.Subagents() {
		if m.Agent.Name == name {
			return m, true
		}
	}
	return Member{}, false
}

func (st *turnState) derivePermissions(member Member) subagent.PermissionSet {
	if member.wikiLookup {
		return subagent.PermissionSet{"read": true}
	}
	child := childPermissions(member.Agent)
	if len(member.Agent.Permissions) == 0 {
		child = PermissionSet(subagent.ExplorePermissionSet())
		for _, name := range []string{"generate_image", "register_artifact"} {
			if assignedNativeTool(member.Agent, name) {
				child[name] = true
			}
		}
		if nativeToolEnabled(member.Agent) {
			child[cronToolName] = true
		}
	}
	derived := subagent.DeriveSubagentPermission(subagent.PermissionSet(st.perms), subagent.PermissionSet(child), st.rt.primaryTools...)
	for _, name := range []string{deleteArtifactToolName, deleteWorkspaceFileToolName} {
		if v, ok := st.perms[name]; ok && !v {
			derived[name] = false
		}
		if v, ok := member.Agent.Permissions[name]; ok && !v {
			derived[name] = false
		}
	}
	return derived
}

func (st *turnState) updateActiveTask(taskID, prompt string, providerOrigin ...bool) (bool, string) {
	if !ValidCompletionID(taskID) {
		return false, ""
	}
	child, ok := st.rt.lookupChild(taskID)
	if ok && child.localDelegation {
		return false, ""
	}
	if !ok || (child.st != st && (child.detached == nil || child.st.req.ProjectID != st.req.ProjectID || child.st.req.WorkspaceID != st.req.WorkspaceID || child.st.req.ChatID != st.req.ChatID)) {
		return false, ""
	}
	if turn := child.st.req.PrivacyTurn; turn != nil {
		var err error
		if len(providerOrigin) > 0 && providerOrigin[0] {
			err = ValidateProviderText(turn, prompt)
		} else {
			prompt, err = protectText(child.ctx, turn, prompt)
		}
		if err != nil {
			return true, StructuredToolError("pii_protection_failed", "privacy protection failed")
		}
	}
	if err := child.deliverUpdate(prompt); err != nil {
		if errors.Is(err, errUpdateBufferFull) {
			return true, StructuredToolError("context_update_buffer_full", "task context update buffer is full")
		}
		if errors.Is(err, errChildSettled) {
			return true, TaskNotActiveError()
		}
		return true, StructuredToolError("task_persistence", "context update could not be persisted")
	}
	return true, BackgroundTaskUpdated()
}
