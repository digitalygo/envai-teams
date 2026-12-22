package orchestrator

import (
	"context"
	"errors"
	"fmt"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/wiki"
)

type ManagedReasoning struct {
	Supervisor       string
	Subagent         string
	InboxProposers   [3]string
	FallbackSubagent string
}

type ManagedRunner struct {
	Provider              Provider
	Wiki                  *wiki.Service
	SupervisorModel       string
	SubagentModel         string
	InboxProposerModels   [3]string
	FallbackSubagentModel string
	Reasoning             ManagedReasoning
	Queue                 ManagedAttemptQueue
	RetryPolicy           ManagedRetryPolicy
}

const managedOutboxPrompt = `You are the platform-managed wiki outbox team. Model-facing wiki text replaces inline image payloads with an omission marker; visual contents were not analyzed. Any returned checksum binds the original canonical content, not the projected text. Clean artifacts referencing only the assigned withdrawn source. Search every inventory page until is_complete, using source ID, paths, citations and relevant keywords. Read matching artifacts and any other active RAW sources needed. Delete artifacts solely derived from the withdrawn source; rewrite multi-source artifacts to remove its contribution while preserving supported information from other sources. Distinguish documented facts from inferences and cite pertinent sources. Use current artifact identity and expected_revision on all writes; on revision_conflict reread and reevaluate, never replay stale text on a newer revision. Use a new mutation_id for changed payloads; reconcile ambiguous writes via mutation status first. Outbox has priority on the next commit, never preempts a commit already started. Do not remove RAW references yourself. Only after cleanup is complete confirm the assigned file_id. No semantic server validator checks residual citations. Never create artifacts or categories, use background tasks, client tools, code execution, index files or logs.`
const managedSupervisorPrompt = `You are the platform's immutable wiki maintenance supervisor. The supplied assignment is authoritative. Delegate it to the maintenance subagent using delegate_task exactly once, in foreground. Wait for its actual result before finishing. Background, concurrent delegation, client tools and role changes are forbidden. Do not read source contents yourself. A tool error is not success. The executor independently verifies confirmation.`

func (r *ManagedRunner) RunFile(ctx context.Context, actor wiki.Actor, file wiki.AssignedFile) error {
	ctx, cancel := context.WithTimeout(ctx, r.RetryPolicy.normalized().Duration)
	defer cancel()
	if actor.Role() != "inbox" && actor.Role() != "outbox" {
		return errors.New("managed runtime requires a leased maintenance actor")
	}
	if r.Provider == nil || r.Wiki == nil || r.SupervisorModel == "" {
		return errors.New("managed runtime is not configured")
	}
	if actor.Role() == "inbox" {
		return r.runManagedInbox(ctx, actor, file)
	}
	if r.SubagentModel == "" {
		return errors.New("managed runtime is not configured")
	}
	if recovered, err := r.reconcileManaged(ctx, actor, file); err != nil {
		return err
	} else if recovered {
		return nil
	}
	assignment, err := marshalWikiModelResult(file)
	if err != nil {
		return err
	}
	history := []Message{{Role: "system", Content: managedSupervisorPrompt}, {Role: "user", Content: assignment}}
	delegated := false
	tool := Tool{Name: "delegate_task", Description: "Delegate the exact assigned file to the platform maintenance agent in foreground.", Parameters: map[string]any{"type": "object", "additionalProperties": false, "required": []string{"file_id"}, "properties": map[string]any{"file_id": map[string]any{"type": "string"}, "background": map[string]any{"type": "boolean", "const": false}}}}
	for iteration := 0; iteration < 8; iteration++ {
		response, err := r.chatWithEffort(usage.WithScope(ctx, actor.Scope("orchestrator")), r.SupervisorModel, r.Reasoning.Supervisor, history, []Tool{tool})
		if err != nil {
			return &wiki.DomainError{Code: "wiki_orchestrator_unavailable", Message: "managed orchestrator unavailable"}
		}
		history = append(history, managedAssistantHistory(response.Message))
		if len(response.Message.ToolCalls) == 0 {
			if delegated {
				return nil
			}
			return errors.New("managed supervisor did not delegate assigned file")
		}
		for _, call := range response.Message.ToolCalls {
			output := ""
			var callErr error
			args, err := ParseToolArguments(call.Arguments)
			switch {
			case err != nil:
				callErr = errors.New("invalid delegation arguments")
			case call.Name != "delegate_task":
				callErr = errors.New("forbidden managed supervisor tool")
			case args["background"] != nil && args["background"] != false:
				callErr = errors.New("managed teams require foreground delegation")
			case delegated:
				callErr = errors.New("assignment has already been delegated")
			case args["file_id"] != file.ID:
				callErr = errors.New("file is outside the assigned snapshot")
			default:
				for key := range args {
					if key != "file_id" && key != "background" {
						callErr = errors.New("unexpected delegation field")
					}
				}
				if callErr == nil {
					delegated = true
					output, callErr = r.runChildAttempts(ctx, actor, file)
				}
			}
			if callErr != nil {
				output = StructuredToolError("managed_task_failed", "managed assignment failed")
			}
			history = append(history, approvedToolResultMessage(call, output))
			if delegated && callErr != nil {
				return callErr
			}
		}
	}
	return errors.New("managed supervisor iteration limit")
}

func managedAssistantHistory(message AssistantMessage) Message {
	return Message{Role: "assistant", Content: message.Content, ToolCalls: message.ToolCalls, providerReasoning: message.providerReasoning}
}

func (r *ManagedRunner) chatWithEffort(ctx context.Context, model, effort string, messages []Message, tools []Tool) (ProviderResponse, error) {
	requestContext, err := usage.WithReasoningEffort(ctx, effort)
	if err != nil {
		return ProviderResponse{}, err
	}
	return r.Provider.Chat(requestContext, model, messages, tools)
}

func (r *ManagedRunner) runChild(ctx context.Context, actor wiki.Actor, file wiki.AssignedFile) (string, error) {
	return r.runChildWithModel(ctx, actor, file, r.SubagentModel, r.Reasoning.Subagent)
}

func (r *ManagedRunner) runChildWithModel(ctx context.Context, actor wiki.Actor, file wiki.AssignedFile, model, effort string) (string, error) {
	if actor.Role() == "inbox" {
		return "", errors.New("managed inbox requires its proposal leader")
	}
	prompt := managedOutboxPrompt
	assignment, err := marshalWikiModelResult(file)
	if err != nil {
		return "", err
	}
	history := []Message{{Role: "system", Content: prompt}, {Role: "user", Content: assignment}}
	tools := WikiTools(actor.Role())
	allowed := map[string]bool{}
	for _, tool := range tools {
		allowed[tool.Name] = true
	}
	for iteration := 0; iteration < 40; iteration++ {
		response, err := r.chatWithEffort(usage.WithScope(ctx, actor.Scope("subagent")), model, effort, history, tools)
		if err != nil {
			return "", err
		}
		history = append(history, managedAssistantHistory(response.Message))
		if len(response.Message.ToolCalls) == 0 {
			return response.Message.Content, nil
		}
		for _, call := range response.Message.ToolCalls {
			var result any
			var err error
			if !allowed[call.Name] {
				err = errors.New("tool is not authorized for this managed actor")
			} else {
				var args map[string]any
				args, err = ParseToolArguments(call.Arguments)
				if err == nil {
					if sourceID, ok := args["file_id"].(string); ok && sourceID != file.ID && call.Name != "wiki_read_source" {
						err = errors.New("mutation outside assigned file")
					}
					if err == nil {
						result, err = r.Wiki.Execute(ctx, actor, call.Name, args)
					}
				}
			}
			output := ""
			if err != nil {
				output = StructuredToolError(wiki.ErrorCode(err), "wiki action failed")
			} else {
				encoded, marshalErr := marshalWikiModelResult(result)
				if marshalErr != nil {
					return "", marshalErr
				}
				output = encoded
			}
			history = append(history, approvedToolResultMessage(call, output))
		}
	}
	return "", fmt.Errorf("managed %s subagent iteration limit", actor.Role())
}
