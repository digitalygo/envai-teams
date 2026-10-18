package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

var ErrPrivacyUnavailable = errors.New("chat: privacy service unavailable")

func (c *Chat) startAnonymizedTurn(ctx context.Context, message string, dictionary map[string]string, prepared *attachments.Prepared) error {
	input := message
	displayInput := message
	inputID := ""
	turnID := orchestrator.NewCompletionID()
	var manifest []attachments.Manifest
	if prepared != nil {
		input = prepared.Input
		displayInput = prepared.Message
		inputID = prepared.InputID
		turnID = prepared.TurnID
		manifest = prepared.Manifest
	}
	if strings.TrimSpace(input) == "" {
		return ErrInvalidMessage
	}
	service := c.manager.cfg.PIIService
	if service == nil {
		return ErrPrivacyUnavailable
	}

	c.mu.Lock()
	if c.turnInProgress {
		if prepared != nil && c.currentTurnID == prepared.TurnID {
			c.mu.Unlock()
			return nil
		}
		c.mu.Unlock()
		return ErrTurnInProgress
	}
	if c.manager.isDraining() {
		c.mu.Unlock()
		return ErrDraining
	}
	if err := ctx.Err(); err != nil {
		c.mu.Unlock()
		return err
	}
	history := append(append([]orchestrator.Message(nil), c.history...), orchestrator.Message{Role: "user", Content: input, Attachment: len(manifest) > 0})
	turnInstanceID := orchestrator.NewInstanceID()
	turnCtx, turnCancel := context.WithCancel(context.Background())
	c.turnInProgress = true
	c.terminalDone = false
	c.turnStarted = false
	c.currentTurnID = turnID
	c.turnStart = time.Now()
	c.turnCancel = turnCancel
	c.turnContext = turnCtx
	c.privacyEnabled = true
	c.privacyTurn = nil
	c.privacyDelta = map[string]string{}
	c.privacyRevision = 0
	c.privacyInitialDeltaEmitted = false
	c.broker = clienttools.NewBroker(c.signer, turnID)
	c.lastActivity = time.Now()
	broker := c.broker
	c.mu.Unlock()

	claim, err := c.manager.rt.AcceptTurn(ctx, orchestrator.CompletionRequest{
		ProtocolVersion: 3,
		UserID:          c.userID,
		WorkspaceID:     c.workspaceID,
		ChatID:          c.chatID,
		TeamID:          c.teamID,
		CompletionID:    turnID,
		InputID:         inputID,
		Anonymize:       true,
	})
	if err != nil {
		c.releasePrivacyReservation(turnID, turnCancel, broker)
		return err
	}
	if claim != nil && claim.Replayed {
		c.releasePrivacyReservation(turnID, turnCancel, broker)
		return nil
	}

	go func() {
		leaseDone := make(chan struct{})
		leaseStopped := make(chan struct{})
		leaseLost := make(chan error, 1)
		if claim != nil {
			go func() {
				defer close(leaseStopped)
				ticker := time.NewTicker(20 * time.Second)
				defer ticker.Stop()
				for {
					select {
					case <-leaseDone:
						return
					case <-turnCtx.Done():
						return
					case <-ticker.C:
						renewCtx, renewCancel := context.WithTimeout(context.Background(), 10*time.Second)
						err := c.manager.rt.RenewClaim(renewCtx, claim)
						renewCancel()
						if err != nil {
							select {
							case leaseLost <- err:
							default:
							}
							turnCancel()
							return
						}
					}
				}
			}()
		} else {
			close(leaseStopped)
		}
		defer func() {
			close(leaseDone)
			<-leaseStopped
		}()
		var privacyTurn *pii.Turn
		preflightErr := error(nil)
		if claim == nil {
			preflightErr = pii.ErrInvalidClaim
		} else {
			privacyTurn, preflightErr = service.Begin(turnCtx, pii.Scope{UserID: c.userID, WorkspaceID: c.workspaceID, ChatID: c.chatID}, pii.Claim{TurnID: turnID, Token: claim.Token, Fence: claim.Fence}, dictionary)
		}
		if preflightErr == nil {
			privacyTurn.SetObserver(c.privacyObserver(turnID))
		}
		protectedHistory := []orchestrator.Message(nil)
		protectedDisplay := ""
		protectedManifest := []attachments.Manifest(nil)
		if preflightErr == nil {
			preflightErr = validateInitialPrivacyReferences(privacyTurn, history, displayInput, manifest)
		}
		if preflightErr == nil {
			protectedHistory, preflightErr = protectHistory(turnCtx, privacyTurn, history)
		}
		if preflightErr == nil {
			protectedDisplay, preflightErr = protectText(turnCtx, privacyTurn, displayInput)
		}
		if preflightErr == nil {
			protectedManifest, preflightErr = protectManifest(turnCtx, privacyTurn, manifest)
		}
		if preflightErr == nil {
			strict := false
			for _, entry := range protectedHistory {
				strict = strict || entry.Attachment
			}
			if strict {
				preflightErr = c.manager.rt.ValidateAttachmentContext(turnCtx, c.userID, c.workspaceID, c.chatID, c.model, protectedHistory)
				if preflightErr != nil {
					preflightErr = fmt.Errorf("%w: %v", ErrAttachmentContext, preflightErr)
				}
			}
		}
		if preflightErr == nil {
			if err := turnCtx.Err(); err != nil {
				preflightErr = err
			}
		}
		select {
		case leaseErr := <-leaseLost:
			if preflightErr == nil {
				preflightErr = leaseErr
			}
		default:
		}

		if preflightErr == nil {
			c.mu.Lock()
			if c.currentTurnID != turnID || !c.turnInProgress {
				c.mu.Unlock()
				turnCancel()
				return
			}
			c.privacyTurn = privacyTurn
			c.privacyRevision = privacyTurn.Revision()
			c.history = protectedHistory
			snapshot := c.snapshotContextLocked()
			c.mu.Unlock()
			c.persistContext(snapshot)
		} else {
			c.mu.Lock()
			if c.currentTurnID == turnID {
				c.privacyTurn = privacyTurn
				if privacyTurn != nil {
					c.privacyRevision = privacyTurn.Revision()
				}
			}
			c.mu.Unlock()
		}

		request := orchestrator.CompletionRequest{
			ProtocolVersion:    3,
			PrepareTerminal:    c.prepareTerminal,
			Claim:              claim,
			UserID:             c.userID,
			WorkspaceID:        c.workspaceID,
			ChatID:             c.chatID,
			TeamID:             c.teamID,
			CompletionID:       turnID,
			InstanceID:         turnInstanceID,
			RequestedModel:     c.model,
			Filesystem:         c.fs,
			Messages:           protectedHistory,
			PromptTokensHint:   c.lastTurnPromptTokens,
			HintHistoryLen:     c.lastTurnHistoryLen,
			ClientTools:        broker,
			InputID:            inputID,
			Anonymize:          true,
			PrivacyTurn:        privacyTurn,
			PreflightError:     preflightErr,
			DictionaryRevision: c.privacyRevision,
		}
		if preflightErr == nil {
			request.DisplayInput = protectedDisplay
			request.Attachments = protectedManifest
			request.ContextSnapshot, err = encodeContext(protectedHistory)
			if err != nil {
				request.PreflightError = err
				request.Messages = nil
				request.DisplayInput = ""
				request.Attachments = nil
			}
		}
		c.launchProtectedTurn(turnCtx, turnCancel, request, turnID, turnInstanceID)
	}()
	return nil
}

func (c *Chat) releasePrivacyReservation(turnID string, cancel context.CancelFunc, broker *clienttools.Broker) {
	c.mu.Lock()
	if c.currentTurnID == turnID && c.turnInProgress && !c.turnStarted {
		c.turnInProgress = false
		c.turnCancel = nil
		c.turnContext = nil
		c.turnStart = time.Time{}
		c.privacyEnabled = false
		c.privacyTurn = nil
		c.privacyDelta = nil
		c.privacyRevision = 0
		c.privacyInitialDeltaEmitted = false
		c.broker = nil
	}
	c.mu.Unlock()
	if broker != nil {
		cancelBroker(broker)
	}
	if cancel != nil {
		cancel()
	}
}

func (c *Chat) privacyObserver(turnID string) pii.Observer {
	return func(delta map[string]string, revision int64) error {
		c.mu.Lock()
		if c.currentTurnID != turnID || !c.turnInProgress || c.terminalDone {
			c.mu.Unlock()
			return pii.ErrClaim
		}
		if !c.privacyInitialDeltaEmitted {
			for key, value := range delta {
				c.privacyDelta[key] = value
			}
			c.privacyRevision = revision
			c.mu.Unlock()
			return nil
		}
		c.mu.Unlock()
		return c.appendPrivacyDelta(turnID, delta, revision)
	}
}

func (c *Chat) appendPrivacyDelta(turnID string, delta map[string]string, revision int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.currentTurnID != turnID || !c.turnInProgress || c.terminalDone || !c.privacyEnabled {
		return pii.ErrClaim
	}
	c.privacyRevision = revision
	c.appendEventLocked(orchestrator.NewEvent(orchestrator.EventTurnDictionaryDelta, nil, map[string]any{
		"turn_id":             turnID,
		"dictionary_delta":    cloneStringMap(delta),
		"dictionary_revision": revision,
	}), turnID)
	return nil
}

func validateInitialPrivacyReferences(turn *pii.Turn, history []orchestrator.Message, displayInput string, manifest []attachments.Manifest) error {
	dictionary := turn.Dictionary()
	validate := func(text string) error {
		return pii.ValidatePlaceholderReferences(text, dictionary)
	}
	for _, message := range history {
		if err := validate(message.Content); err != nil {
			return err
		}
		for _, call := range message.ToolCalls {
			if err := validate(call.Arguments); err != nil {
				return err
			}
		}
	}
	if err := validate(displayInput); err != nil {
		return err
	}
	for _, attachment := range manifest {
		if err := validate(attachment.Name); err != nil {
			return err
		}
		if attachment.Conversion != nil {
			encoded, err := json.Marshal(attachment.Conversion)
			if err != nil {
				return pii.ErrUnsupportedJSON
			}
			if err = validate(string(encoded)); err != nil {
				return err
			}
		}
	}
	return nil
}

func protectHistory(ctx context.Context, turn *pii.Turn, history []orchestrator.Message) ([]orchestrator.Message, error) {
	protected := make([]orchestrator.Message, len(history))
	for index, message := range history {
		protectedMessage, err := orchestrator.ProtectMessage(ctx, turn, message)
		if err != nil {
			return nil, err
		}
		protected[index] = protectedMessage
	}
	return protected, nil
}

func protectText(ctx context.Context, turn *pii.Turn, text string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return text, nil
	}
	if pii.ContainsDataURI(text) {
		return "", pii.ErrUnsupportedJSON
	}
	if len(text) >= 128 && base64Payload(text) {
		return "", pii.ErrUnsupportedJSON
	}
	return turn.Text(ctx, text)
}

func base64Payload(text string) bool {
	for _, character := range text {
		if (character >= 'A' && character <= 'Z') || (character >= 'a' && character <= 'z') || (character >= '0' && character <= '9') || character == '+' || character == '/' || character == '-' || character == '_' || character == '=' {
			continue
		}
		return false
	}
	return true
}

func protectManifest(ctx context.Context, turn *pii.Turn, manifest []attachments.Manifest) ([]attachments.Manifest, error) {
	protected := append([]attachments.Manifest(nil), manifest...)
	for index, item := range protected {
		name, err := protectText(ctx, turn, item.Name)
		if err != nil {
			return nil, err
		}
		item.Name = name
		if item.Conversion != nil {
			value, err := turn.AnonymizeJSON(ctx, item.Conversion)
			if err != nil {
				return nil, err
			}
			conversion, ok := value.(map[string]any)
			if !ok {
				return nil, pii.ErrUnsupportedJSON
			}
			item.Conversion = conversion
		}
		protected[index] = item
	}
	return protected, nil
}

func cloneStringMap(source map[string]string) map[string]string {
	result := make(map[string]string, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func (c *Chat) launchProtectedTurn(turnCtx context.Context, turnCancel context.CancelFunc, req orchestrator.CompletionRequest, turnID, turnInstanceID string) {
	go func() {
		var finalText string
		sink := orchestrator.EventSinkFunc(func(_ context.Context, event orchestrator.Event) error {
			switch event.Type {
			case orchestrator.EventTurnCompleted:
				c.appendTerminalTurn(event, finalText, true, turnID)
			case orchestrator.EventTurnCancelled, orchestrator.EventTurnFailed:
				c.appendTerminalEvent(event, turnID)
			case orchestrator.EventAgentContextCompacted:
				protected, err := c.protectPrivacyEvent(event, turnID)
				if err != nil {
					return err
				}
				c.applyCompacted(protected, turnID)
			default:
				protected, err := c.protectPrivacyEvent(event, turnID)
				if err != nil {
					return err
				}
				if err = c.appendEventForTurn(protected, turnID); err != nil {
					return err
				}
				event = protected
			}
			if event.Type == orchestrator.EventAgentTextDone && event.Agent != nil && event.Agent.InstanceID == turnInstanceID {
				if text, _ := event.Payload["text"].(string); text != "" {
					finalText = text
				}
			}
			return nil
		})
		_, _ = c.manager.rt.ExecuteTurn(turnCtx, req, sink)
		if c.manager.rt.HasJournal() {
			c.recoverTerminal(req, finalText)
		} else {
			c.closeTurnWithoutRuntimeTerminal(turnID, "internal_error", "turn ended without a terminal event")
		}
		turnCancel()
	}()
}

func (c *Chat) protectPrivacyEvent(event orchestrator.Event, turnID string) (orchestrator.Event, error) {
	c.mu.Lock()
	turn := c.privacyTurn
	ctx := c.turnContext
	enabled := c.currentTurnID == turnID && c.privacyEnabled
	c.mu.Unlock()
	if !enabled || turn == nil || event.Type == orchestrator.EventTurnStarted || event.Type == orchestrator.EventTurnDictionaryDelta {
		return event, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return orchestrator.ProtectEvent(ctx, turn, event)
}

func (c *Chat) addPrivacyTerminalLocked(event *orchestrator.Event) {
	if !c.privacyEnabled {
		return
	}
	event.Payload["anonymize"] = true
	delta := map[string]string{}
	revision := c.privacyRevision
	if c.privacyTurn != nil {
		snapshot := c.privacyTurn.Snapshot()
		delta = snapshot.Delta
		revision = snapshot.Revision
	}
	event.Payload["dictionary_revision"] = revision
	event.Payload["dictionary_delta"] = delta
}

func (c *Chat) resetPrivacyLocked() {
	c.privacyEnabled = false
	c.privacyTurn = nil
	c.privacyDelta = nil
	c.privacyRevision = 0
	c.privacyInitialDeltaEmitted = false
}
