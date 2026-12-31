package chat

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

var (
	ErrDeliveryInboxFull  = orchestrator.ErrDeliveryInboxFull
	ErrDeliveryCancelled  = errors.New("chat: active turn is cancelling")
	ErrCronTargetNotFresh = errors.New("chat: cron target is not fresh")
)

type DeliveryMode string

const (
	DeliveryModeNewTurn  DeliveryMode = "new_turn"
	DeliveryModeInjected DeliveryMode = "injected"
)

type AdmissionCallback func(context.Context, string, DeliveryMode, *orchestrator.Event) error

type DeliveryAdmission struct {
	ProjectID         string
	ExecutionAPIKeyID string
}

type deliveryAdmissionKey struct{}

func DeliveryAdmissionFromContext(ctx context.Context) (DeliveryAdmission, bool) {
	admission, ok := ctx.Value(deliveryAdmissionKey{}).(DeliveryAdmission)
	return admission, ok
}

func withDeliveryAdmission(ctx context.Context, admission DeliveryAdmission) context.Context {
	return context.WithValue(ctx, deliveryAdmissionKey{}, admission)
}

type DeliveryOptions struct {
	Event        *orchestrator.Event
	Admission    AdmissionCallback
	Source       string
	RequireFresh bool
}

func isReservedDeliveryEvent(eventType string) bool {
	switch eventType {
	case orchestrator.EventTurnStarted, orchestrator.EventTurnCompleted, orchestrator.EventTurnCancelled, orchestrator.EventTurnFailed, orchestrator.EventTurnAnonymizationStarted, orchestrator.EventTurnAnonymizationFinished, orchestrator.EventPing:
		return true
	default:
		return false
	}
}

func cloneDeliveryEvent(event *orchestrator.Event) *orchestrator.Event {
	if event == nil {
		return nil
	}
	cloned := cloneEvent(*event)
	if cloned.Payload == nil {
		cloned.Payload = make(map[string]any)
	} else {
		delete(cloned.Payload, "dispatch_mode")
	}
	return &cloned
}

func normalizeDeliveryEvent(event orchestrator.Event, turnID string) orchestrator.Event {
	event = cloneEvent(event)
	if event.ID == "" {
		event.ID = orchestrator.NewEventID()
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = time.Now().UTC()
	}
	if _, ok := event.Payload["turn_id"]; ok {
		event.Payload["turn_id"] = turnID
	}
	return event
}

func (c *Chat) DeliverSynthetic(ctx context.Context, message string, options DeliveryOptions) (string, bool, error) {
	if options.Source != "" && options.Source != "cron" {
		return "", false, ErrInvalidDeliverySource
	}
	if strings.TrimSpace(message) == "" {
		return "", false, ErrInvalidMessage
	}
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	options.Event = cloneDeliveryEvent(options.Event)

	c.deliveryMu.Lock()
	defer c.deliveryMu.Unlock()

	if options.RequireFresh {
		c.mu.Lock()
		invalidated := c.invalidated
		fresh := !c.turnInProgress && len(c.history) == 0
		c.mu.Unlock()
		if invalidated {
			return "", false, ErrChatNotFound
		}
		if !fresh {
			return "", false, ErrCronTargetNotFresh
		}
	}

	for {
		if c.manager.isDraining() {
			return "", false, ErrDraining
		}

		c.mu.Lock()
		if c.currentContextSummary {
			c.mu.Unlock()
			return "", false, ErrContextImportConflict
		}
		if c.turnInProgress && c.turnHasLiveRelay {
			c.mu.Unlock()
			return "", false, fmt.Errorf("%w: synthetic delivery is not allowed on a bound client inference turn", ErrClientInferenceUnavailable)
		}
		if c.turnInProgress && c.turnLocalDelegation {
			c.mu.Unlock()
			return "", false, fmt.Errorf("%w: synthetic delivery is not allowed on a local delegation turn", ErrLocalDelegationUnavailable)
		}
		if !c.turnInProgress {
			if err := ctx.Err(); err != nil {
				c.mu.Unlock()
				return "", false, err
			}
			turnID := orchestrator.NewCompletionID()
			// A previous certified protected context must not turn a raw public
			// delivery into an unprotected new turn merely because it was idle.
			anonymize := c.lastCertifiedTurn != ""
			c.lastActivity = time.Now()
			c.mu.Unlock()
			if err := c.startAcceptedTurn(ctx, message, turnStartOptions{admission: options.Admission, initialEvent: options.Event, turnID: turnID, admitted: true, source: options.Source, anonymize: anonymize}); err != nil {
				return "", false, err
			}
			if c.manager.isDraining() {
				c.interruptActiveTurn()
			}
			return turnID, false, nil
		}

		turnID := c.currentTurnID
		executionAPIKeyID := c.currentTurnAPIKeyID
		inbox := c.deliveryInbox
		turnCtx := c.turnCtx
		done := c.turnDone
		if c.turnHasLiveRelay {
			c.mu.Unlock()
			return "", false, fmt.Errorf("%w: synthetic delivery is not allowed on a bound client inference turn", ErrClientInferenceUnavailable)
		}
		if c.turnLocalDelegation {
			c.mu.Unlock()
			return "", false, fmt.Errorf("%w: synthetic delivery is not allowed on a local delegation turn", ErrLocalDelegationUnavailable)
		}
		privacyEnabled := c.privacyEnabled
		privacyTurn := c.privacyTurn
		c.mu.Unlock()

		if c.manager.isDraining() {
			return "", false, ErrDraining
		}
		if turnCtx.Err() != nil {
			return "", false, ErrDeliveryCancelled
		}
		admitMessage := message
		admitEvent := options.Event
		if privacyEnabled {
			if privacyTurn == nil {
				return "", false, pii.ErrClaim
			}
			protectedMessage, protectErr := protectText(turnCtx, privacyTurn, admitMessage)
			if protectErr != nil {
				return "", false, protectErr
			}
			admitMessage = protectedMessage
			if admitEvent != nil {
				protectedEvent, eventErr := orchestrator.ProtectEvent(turnCtx, privacyTurn, *admitEvent)
				if eventErr != nil {
					return "", false, eventErr
				}
				admitEvent = &protectedEvent
			}
		}
		admissionCtx, cancel := context.WithCancel(ctx)
		stop := context.AfterFunc(turnCtx, cancel)
		var snap contextSnapshot
		input := orchestrator.SyntheticInput{Content: admitMessage, Event: admitEvent}
		if privacyEnabled {
			orchestrator.MarkProtectedSyntheticInput(&input)
		}
		err := inbox.Admit(admissionCtx, input, func(admitCtx context.Context) error {
			if options.Admission == nil {
				return nil
			}
			trustedAdmissionCtx := withDeliveryAdmission(admitCtx, DeliveryAdmission{ProjectID: c.projectID, ExecutionAPIKeyID: executionAPIKeyID})
			return options.Admission(trustedAdmissionCtx, turnID, DeliveryModeInjected, admitEvent)
		}, func(accepted orchestrator.SyntheticInput) {
			c.mu.Lock()
			message := orchestrator.Message{Role: "user", Content: accepted.Content}
			if privacyEnabled {
				marked := []orchestrator.Message{message}
				orchestrator.MarkProtectedHistory(marked)
				message = marked[0]
			}
			c.history = append(c.history, message)
			c.turnDeliveryMessages = append(c.turnDeliveryMessages, message)
			if accepted.Event != nil && !isReservedDeliveryEvent(accepted.Event.Type) {
				event := normalizeDeliveryEvent(*accepted.Event, turnID)
				if c.turnStarted {
					c.appendEventLocked(event, turnID)
				} else {
					c.pendingDeliveryEvents = append(c.pendingDeliveryEvents, event)
				}
			}
			c.lastActivity = time.Now()
			snap = c.snapshotContextLocked()
			c.mu.Unlock()
		})
		stop()
		cancel()
		if err == nil {
			c.persistContext(snap)
			return turnID, true, nil
		}
		if errors.Is(err, context.Canceled) && (ctx.Err() != nil || turnCtx.Err() != nil) {
			if c.manager.isDraining() {
				return "", false, ErrDraining
			}
			if turnCtx.Err() != nil {
				return "", false, ErrDeliveryCancelled
			}
			return "", false, ctx.Err()
		}
		if !errors.Is(err, orchestrator.ErrDeliveryInboxClosed) {
			return "", false, err
		}
		if c.manager.isDraining() {
			return "", false, ErrDraining
		}
		if turnCtx.Err() != nil {
			return "", false, ErrDeliveryCancelled
		}
		select {
		case <-done:
		case <-ctx.Done():
			return "", false, ctx.Err()
		}
	}
}

func (c *Chat) HasAcceptedCronDelivery(occurrenceID, turnID, dispatchMode string) bool {
	c.deliveryMu.Lock()
	defer c.deliveryMu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.invalidated {
		return false
	}
	matches := func(event orchestrator.Event) bool {
		return event.Type == orchestrator.EventChatCronWakeup && event.Payload["occurrence_id"] == occurrenceID && event.Payload["dispatch_mode"] == dispatchMode
	}
	for _, event := range c.events {
		if event.TurnID != nil && *event.TurnID == turnID && matches(event) {
			return true
		}
	}
	if c.currentTurnID == turnID && c.knownTurns[turnID] {
		for _, event := range c.pendingDeliveryEvents {
			if matches(event) {
				return true
			}
		}
	}
	return false
}
