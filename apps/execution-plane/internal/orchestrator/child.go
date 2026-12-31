package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/billing"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
)

func (rt *Runtime) executeChild(ctx context.Context, team TeamDefinition, member Member, derived subagent.PermissionSet, prompt, parentModel string, child *childTask) (string, error) {
	if _, present, malformed := planModelSignal(member.Agent); present {
		if malformed {
			return "", fmt.Errorf("%w: malformed %s", ErrClientInferenceUnavailable, PlanModelConfigKey)
		}
		if child.clientProvider == nil || isNilStreamingProvider(child.clientProvider) {
			return "", fmt.Errorf("%w: no live client inference channel", ErrClientInferenceUnavailable)
		}
	}
	if err := child.st.reauthorizeAdmission(); err != nil {
		return "", err
	}
	if child.clientProvider == nil {
		reasoningCtx, err := agentReasoningContext(ctx, member.Agent)
		if err != nil {
			return "", err
		}
		ctx = reasoningCtx
	}
	ctx = WithProviderIdentity(ctx, ProviderIdentity{AgentName: member.Agent.Name, InstanceID: child.completion.InstanceID, TaskPrompt: prompt})
	ctx = usage.WithPurpose(ctx, "subagent", member.Agent.ID)
	ctx = usage.WithCostObserver(ctx, &child.costs)
	c := child.completion
	if c.Model == "" {
		c.Model = parentModel
	}
	// The code executor is resolved once per child and used for both tool
	// building and tool execution, so every execute call of this session
	// shares the same Sprite sandbox.
	var ce CodeExecutor
	if !member.wikiLookup {
		ce = rt.CodeExecutor()
	}
	sessionActive := false
	var sessionIntent usage.Intent
	var sessionReservation billing.Reservation
	if sc, ok := ce.(SessionCodeExecutor); ok {
		var sessionErr error
		sessionIntent, sessionReservation, sessionErr = rt.reserveSpriteSession(ctx)
		if sessionErr != nil {
			return "", mapBillingError(sessionErr)
		}
		if ctx.Err() != nil {
			return "", errors.Join(errChildCancelled, rt.releaseNotSubmittedSpriteSession(context.WithoutCancel(ctx), sessionIntent, sessionReservation.ReservationID))
		}
		runCtx := ctx
		spriteGrace := 5 * time.Second
		if window, bounded := sessionReservation.ToolLimits.ExecutionWindow(); bounded {
			var runCancel context.CancelFunc
			runCtx, runCancel = context.WithTimeout(ctx, window)
			defer runCancel()
			spriteGrace = time.Duration(sessionReservation.ToolLimits.CleanupGraceMS) * time.Millisecond
		}
		ctx = runCtx
		sess, startErr := sc.StartSession(ctx)
		if startErr != nil {
			rt.recordUnknownSpriteSessionOutcome(context.WithoutCancel(ctx), sessionIntent, sessionReservation.ReservationID)
		} else {
			ce = sess
			sessionActive = true
			defer func() {
				closeCtx, cancel := context.WithTimeout(context.Background(), spriteGrace)
				defer cancel()
				if closeErr := sess.Close(closeCtx); closeErr != nil {
					rt.recordUnknownSpriteSessionOutcome(context.WithoutCancel(ctx), sessionIntent, sessionReservation.ReservationID)
					return
				}
				powered := sess.PoweredMS()
				child.addSpriteUsage(powered, powered*512/1024)
				rt.settleSpriteSession(context.WithoutCancel(ctx), sessionIntent, sessionReservation.ReservationID, powered, powered*512/1024)
			}()
		}
		// A StartSession error falls back to the shared executor: the child
		// keeps working with one-shot ephemeral Sprites, so a session-open
		// failure never blocks the task.
	}
	// A parsed parent model proposal is already protected context. Direct
	// internal/external callers have no provenance and still pass through PII.
	if turn := child.st.req.PrivacyTurn; turn != nil {
		var err error
		if child.providerPrompt {
			err = ValidateProviderText(turn, prompt)
		} else {
			prompt, err = protectText(ctx, turn, prompt)
		}
		if err != nil {
			child.st.failPrivacy()
			return "", PrivacyBoundaryError(err)
		}
	}
	hasAttachments := false
	childFiles := make([]Message, 0)
	for _, message := range child.st.req.Messages {
		if member.wikiLookup {
			break
		}
		if message.Attachment && len(message.Files) == 0 {
			hasAttachments = true
			attachment := message
			if turn := child.st.req.PrivacyTurn; turn != nil {
				var err error
				attachment, err = ProtectMessage(ctx, turn, message)
				if err != nil {
					child.st.failPrivacy()
					return "", PrivacyBoundaryError(err)
				}
			}
			prompt += "\n\nAttached source context:\n" + attachment.Content
		}
		if len(message.Files) > 0 {
			hasAttachments = true
			childFiles = append(childFiles, message)
		}
	}
	if child.st.req.PrivacyTurn != nil && len(nativeFiles(childFiles)) > 0 {
		child.st.failPrivacy()
		return "", PrivacyBoundaryError(pii.ErrUnsupportedJSON)
	}
	if hasAttachments && child.clientProvider != nil {
		return "", fmt.Errorf("%w: native file attachments are not supported on the plan route", ErrClientInferenceUnavailable)
	}
	if hasAttachments {
		window, err := rt.attachmentWindow(ctx, c.Model)
		if err != nil {
			return "", err
		}
		if estimateTextTokens(prompt)+attachmentAdmissionReserveTokens > window {
			return "", errors.New("attachment_context_limit_exceeded")
		}
	}
	history := []Message{
		{Role: "system", Content: SubagentPrompt(member.Agent, member.Role, derived) + skillCatalogPrompt(derived.Allowed("read"), child.st.skillCatalog)},
		{Role: "user", Content: prompt, Files: nativeFiles(childFiles), providerText: child.st.req.PrivacyTurn != nil},
	}

	var childClientTools []clienttools.Definition
	if child.st.exposeClientTools() {
		resolved, warnings := resolveClientTools(member.Agent.ExternalToolsEnabled, child.st.clientDefs)
		for _, def := range resolved {
			if child.st.permitsRelayClientTool(def.Name) {
				childClientTools = append(childClientTools, def)
			}
		}
		logClientToolWarnings(member.Agent.Name, warnings)
	}
	childClientToolByName := make(map[string]clienttools.Definition, len(childClientTools))
	for _, def := range childClientTools {
		childClientToolByName[def.Name] = def
	}

	iter := 0
	usedNumericToolReplan := false
	pendingNumericToolReplan := false
	pendingShapeToolReplan := false
	var toolFPs []string
	var loopWarnings int
	tools := buildSubagentTools(child.st.fs, ce, derived, member.Agent, childClientTools)
	if rt.wikiService() != nil && derived.Allowed("read") {
		for _, tool := range WikiToolsForAgent("retrieval", member.Agent) {
			if (tool.Name == "wiki_create_artifact" || tool.Name == "wiki_update_artifact" || tool.Name == "wiki_request_artifact_reference") && (!derived.Allowed("write") || !member.Agent.CanWriteKnowledge) {
				continue
			}
			tools = append(tools, tool)
		}
	}
	if member.wikiLookup {
		history[0].Content = member.Agent.SystemPrompt
		tools = wikiLookupToolsForAgent(member.Agent)
	}
	allowedTools := map[string]bool{}
	for _, tool := range tools {
		allowedTools[tool.Name] = true
	}
	for {
		if err := ctx.Err(); err != nil {
			return "", errChildCancelled
		}
		history = dedupToolHistory(history, maxDedupToolResults)
		history = purgeOldToolErrors(history, minErrorPurgeFollow)
		if ups := child.drainUpdates(); len(ups) > 0 {
			history = appendContextUpdateMessages(history, ups, child.st.req.PrivacyTurn != nil)
		}

		if iter >= maxChildIterations {
			return "", fmt.Errorf("child exceeded %d iterations", maxChildIterations)
		}
		iter++

		providerHistory := history
		if pendingNumericToolReplan {
			// The rejected proposal is not persisted or sent back to inference.
			// As for the parent, only a fixed system-owned hint crosses the boundary.
			providerHistory = append(append([]Message(nil), history...), Message{Role: "system", Content: numericToolReplanHint, piiPrepared: true})
			pendingNumericToolReplan = false
		}
		if pendingShapeToolReplan {
			providerHistory = append(append([]Message(nil), history...), Message{Role: "system", Content: liveShapeToolReplanHint, piiPrepared: true})
			pendingShapeToolReplan = false
		}
		if hasAttachments && child.clientProvider == nil {
			if err := rt.checkAttachmentProviderInput(ctx, c.Model, providerHistory, tools); err != nil {
				return "", err
			}
		}
		var res ProviderResponse
		var err error
		var streamed string
		provider := child.st.provider
		if child.clientProvider != nil {
			provider = child.clientProvider
			if child.st.req.PrivacyTurn != nil {
				provider = wrapPrivacyProvider(provider, child.st.req.PrivacyTurn)
			}
		}
		finishCost := usage.BeginCost(ctx)
		if sp, ok := provider.(StreamingProvider); ok {
			res, err = sp.ChatStream(ctx, c.Model, providerHistory, tools, func(delta string) error {
				streamed += delta
				return child.st.emitDisplayTextWithProducer(ctx, EventAgentTextDelta, child.agent, map[string]any{"delta": delta})
			})
		} else {
			res, err = provider.Chat(ctx, c.Model, providerHistory, tools)
		}
		finishCost(providerCostObservation(res, err))
		child.addProviderUsage(res.PromptTokens, res.CompletionTokens, res.CostUSD)
		if err != nil {
			if errors.Is(err, ErrPrivacyBoundary) {
				child.st.failPrivacy()
				return "", err
			}
			if ctx.Err() != nil {
				return "", errChildCancelled
			}
			if noticeErr := child.st.emitBillingFailure(err); noticeErr != nil {
				return "", noticeErr
			}
			return "", err
		}
		if err := child.st.emitBillingSettlement(res.SettlementNotices); err != nil {
			return "", err
		}
		if ctx.Err() != nil {
			return "", errChildCancelled
		}
		content := res.Message.Content
		if streamed != "" && !child.st.req.Anonymize {
			content = streamed
		}
		assistantIndex := len(history)
		history = append(history, Message{Role: "assistant", Content: content, providerText: child.st.req.PrivacyTurn != nil, ToolCalls: append([]ToolCall(nil), res.Message.ToolCalls...)})

		if ups := child.drainUpdates(); len(ups) > 0 {
			history = appendContextUpdateMessages(history, ups, child.st.req.PrivacyTurn != nil)
			continue
		}

		if len(res.Message.ToolCalls) > 0 {
			outboundCalls, protectErr := prepareToolDispatch(ctx, child.st.req.PrivacyTurn, res.Message.ToolCalls)
			if protectErr != nil {
				var invalidShape *rejectedLiveNumericShape
				if errors.As(protectErr, &invalidShape) && !usedNumericToolReplan && iter < maxChildIterations && ctx.Err() == nil {
					if _, offered := childClientToolByName[invalidShape.toolName]; offered && allowedTools[invalidShape.toolName] && child.st.permitsRelayClientTool(invalidShape.toolName) && child.st.reauthorizeAdmission() == nil {
						history = history[:len(history)-1]
						usedNumericToolReplan = true
						pendingShapeToolReplan = true
						continue
					}
				}
				var rejected *rewrittenNumericToolArgument
				if errors.As(protectErr, &rejected) && !usedNumericToolReplan && iter < maxChildIterations && ctx.Err() == nil {
					if _, offered := childClientToolByName[rejected.toolName]; offered && allowedTools[rejected.toolName] && child.st.permitsRelayClientTool(rejected.toolName) {
						// prepareToolDispatch validates the complete batch before execution.
						// Discard the whole assistant proposal, including its call IDs and arguments.
						history = history[:len(history)-1]
						usedNumericToolReplan = true
						pendingNumericToolReplan = true
						continue
					}
				}
				child.st.failPrivacy()
				return "", protectErr
			}
			for i, tc := range outboundCalls {
				originalCall := res.Message.ToolCalls[i]
				if err := child.st.reauthorizeAdmission(); err != nil {
					return "", err
				}
				if !allowedTools[tc.Name] {
					if tc.Name == cronToolName {
						result := rt.executeCronTool(ctx, child.st, child.agent, child.member.Agent, PermissionSet(child.derived), tc)
						child.addToolCall()
						history = append(history, approvedToolResultMessage(originalCall, result.content))
					} else {
						history = append(history, approvedToolResultMessage(originalCall, StructuredToolError("forbidden_tool", "tool is not authorized")))
					}
					continue
				}
				fp := toolFingerprint(tc.Name, tc.Arguments)
				toolFPs = append(toolFPs, fp)
				if hasRepeatedPattern(toolFPs, 3) {
					loopWarnings++
					if loopWarnings >= loopEscalateAfter {
						return "", fmt.Errorf("%w: %s", errToolLoop, tc.Name)
					}
					history = append(history, Message{Role: "user", Content: loopWarningMessage})
					toolFPs = nil
					break
				}
				toolCall := tc
				internalResolved := false
				if tc.Name == "write" && child.derived.Allowed("write") {
					if _, shadowed := childClientToolByName[tc.Name]; !shadowed {
						if child.st.req.PrivacyTurn != nil {
							resolved, resolveErr := resolveLocalToolReferences(child.st.req.PrivacyTurn, tc)
							if resolveErr != nil {
								child.st.failPrivacy()
								return "", PrivacyBoundaryError(resolveErr)
							}
							toolCall = resolved
							internalResolved = true
						}
						if isArtifactWriteCall(toolCall) {
							output, _, err := rt.executeChildArtifactWriteTool(ctx, child, tc, toolCall)
							if err != nil {
								return "", err
							}
							child.addToolCall()
							history = append(history, approvedToolResultMessage(originalCall, output))
							continue
						}
					}
				}
				if tc.Name == "generate_image" || tc.Name == "register_artifact" {
					var output string
					var err error
					if tc.Name == "generate_image" {
						output, _, err = rt.executeChildImageTool(ctx, child, tc)
					} else {
						output, _, err = rt.executeChildRegisterArtifactTool(ctx, child, tc)
					}
					if err != nil {
						return "", err
					}
					child.addToolCall()
					history = append(history, approvedToolResultMessage(originalCall, output))
					continue
				}
				if tc.Name == cronToolName {
					result := rt.executeCronTool(ctx, child.st, child.agent, child.member.Agent, PermissionSet(child.derived), tc)
					child.addToolCall()
					history = append(history, approvedToolResultMessage(originalCall, result.content))
					continue
				}
				// Client tools are delegated to the per-turn broker (the
				// static switch below never sees them): the broker signs the
				// request, emits agent.tool.request and agent.tool.result and
				// no agent.tool.start/complete pair is ever produced (DRC
				// client tools §events on the stream).
				if def, ok := childClientToolByName[tc.Name]; ok {
					output, _, resolved, err := rt.executeChildClientTool(ctx, child, tc, def)
					if err != nil {
						return "", err
					}
					child.addToolCall()
					history = append(history, approvedToolResultMessage(originalCall, output))
					closeSignedNumericCall(child.st.req.PrivacyTurn, &history[assistantIndex].ToolCalls[i], resolved)
					continue
				}
				if child.st.req.PrivacyTurn != nil && !internalResolved {
					resolved, resolveErr := resolveLocalToolReferences(child.st.req.PrivacyTurn, tc)
					if resolveErr != nil {
						child.st.failPrivacy()
						return "", PrivacyBoundaryError(resolveErr)
					}
					toolCall = resolved
				}
				if isArtifactDeleteCall(toolCall) {
					output, _, err := runDeleteArtifactToTarget(ctx, child.st, child.agent, tc, toolCall, deleteArtifactAllowed(child.derived, member.Agent))
					if err != nil {
						return "", err
					}
					child.addToolCall()
					history = append(history, approvedToolResultMessage(originalCall, output))
					continue
				}
				callID := NewCallID()
				if err := child.st.emit(EventAgentToolStart, child.agent, map[string]any{
					"call_id":   callID,
					"tool_name": tc.Name,
					"kind":      kindForTool(tc.Name),
					"args":      parsedArgsOrEmpty(tc.Arguments),
				}); err != nil {
					return "", err
				}
				toolStarted := time.Now()
				toolCosts := &providerCostState{}
				toolCtx := usage.AddCostObserver(ctx, toolCosts)
				var content string
				var isError bool
				var usage map[string]any
				wikiToolExecuted := rt.wikiService() != nil && wiki.Allowed("retrieval", canonicalWikiTool(tc.Name))
				if blockedProtectedWikiPath(member.Agent, toolCall) {
					content, isError = StructuredToolError("protected_wiki_required", "use the approved protected Wiki read tool"), true
				} else if wikiToolExecuted {
					content, isError = rt.executeWikiTool(toolCtx, child.st, toolCall)
				} else {
					content, _, isError, usage = rt.executeAgentTool(ctx, child.st.fs, ce, toolCall, member.Agent.CanWriteSkills)
				}
				if ctx.Err() != nil {
					return "", errChildCancelled
				}
				cost, unknown, _ := toolCosts.freeze()
				if usage == nil {
					usage = map[string]any{}
				}
				usage["cost_usd"] = cost
				if unknown {
					usage["cost_usd"] = nil
				}
				child.addToolCall()
				if usage != nil && !sessionActive {
					// The per-exec sprite_ms/sprite_ram_gb_ms are informational
					// per-call data and stay in the agent.tool.complete payload;
					// in session mode billing instead counts the sandbox's
					// powered-on wall time, accumulated once at Close above.
					// The ephemeral fallback path keeps this per-exec summing.
					var spriteMS, spriteRAMGBMs int64
					if v, ok := usage["sprite_ms"].(int64); ok {
						spriteMS = v
					}
					if v, ok := usage["sprite_ram_gb_ms"].(int64); ok {
						spriteRAMGBMs = v
					}
					child.addSpriteUsage(spriteMS, spriteRAMGBMs)
				}
				if !wikiToolExecuted {
					content, isError = projectServerToolOutput(ctx, child.st, originalCall, content, isError)
				}
				toolMessage := approvedToolResultMessage(originalCall, content)
				toolMessage.PIIPreparedToolResult = true
				history = append(history, toolMessage)
				payload := map[string]any{
					"call_id":  callID,
					"result":   content,
					"is_error": isError,
					"usage":    toolCompleteUsage(usage, time.Since(toolStarted)),
				}
				event := NewEvent(EventAgentToolComplete, child.agent, payload)
				event.preparedToolMetadata = toolMessage.PIIPreparedToolResult
				emit := func(e Event) error { return child.st.sink.Emit(ctx, e) }
				if child.st.lifecycle != nil {
					emit = child.st.lifecycle.emitRaw
				}
				if err := emit(event); err != nil {
					return "", err
				}
			}
			continue
		}

		if content != "" {

			if streamed == "" {
				if err := child.st.emitDisplayTextWithProducer(ctx, EventAgentTextDelta, child.agent, map[string]any{"delta": content}); err != nil {
					return "", err
				}
			}
			if err := child.st.emitDisplayTextWithProducer(ctx, EventAgentTextDone, child.agent, map[string]any{"text": content}); err != nil {
				return "", err
			}
			if child.st.req.PrivacyTurn != nil {
				if err := ValidateProviderText(child.st.req.PrivacyTurn, content); err != nil {
					child.st.failPrivacy()
					return "", PrivacyBoundaryError(err)
				}
			}
			return content, nil
		}
	}
}

func appendContextUpdateMessages(history []Message, ups []string, protected ...bool) []Message {
	for _, u := range ups {
		history = append(history, Message{Role: "user", Content: ContextUpdateData(u), providerText: len(protected) > 0 && protected[0]})
	}
	return history
}

func toolCompleteUsage(extra map[string]any, elapsed time.Duration) map[string]any {
	out := UsageObject(Usage{}, 0, elapsed.Milliseconds())
	for _, key := range []string{"sprite_ms", "sprite_ram_gb_ms", "cost_usd"} {
		if v, ok := extra[key]; ok {
			out[key] = v
		}
	}
	return out
}

// executeChildClientTool runs one client tool call of a subagent through the
// per-turn broker: the broker signs the request, emits agent.tool.request
// attributed to the child, waits for the client output (or the deadline) and
// returns the role=tool content. A nil broker answers a structured error; a
// cancelled child context is mapped to errChildCancelled like every other
// child cancellation so the delegate handler reports the branch as
// cancelled.
func (rt *Runtime) executeChildClientTool(ctx context.Context, child *childTask, tc ToolCall, def clienttools.Definition) (string, bool, bool, error) {
	if child.st.clientTools == nil {
		return StructuredToolError("client_tools_error", "client tools are not configured for this chat"), true, false, nil
	}
	emit := func(eventType string, payload map[string]any) error {
		return child.st.emit(eventType, child.agent, payload)
	}
	def = bindClientToolPIIPolicy(def, tc, child.st.req.PrivacyTurn)
	output, isError, resolved, err := child.st.clientTools.RequestWithResolution(ctx, def, json.RawMessage(tc.Arguments), emit)
	if err != nil {
		if ctx.Err() != nil {
			return "", false, false, errChildCancelled
		}
		return StructuredToolError("client_tools_error", sanitizeError(err)), true, false, nil
	}
	return output, isError, resolved, nil
}
