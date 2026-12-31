package orchestrator

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
)

const DefaultDeliveryInboxCapacity = 32

var (
	ErrDeliveryInboxFull   = errors.New("orchestrator: delivery inbox full")
	ErrDeliveryInboxClosed = errors.New("orchestrator: delivery inbox closed")
)

type SyntheticInput struct {
	Content   string
	Event     *Event
	protected bool
}

// MarkProtectedSyntheticInput is for authenticated internal callers after
// ingress protection or provider-result validation. Never set from wire fields.
func MarkProtectedSyntheticInput(input *SyntheticInput) {
	input.protected = true
}

type DeliveryInbox struct {
	mu                sync.Mutex
	capacity          int
	inputs            []SyntheticInput
	drainedInputCount atomic.Uint64
	closed            bool
	wake              chan struct{}
	closeCtx          context.Context
	closeCancel       context.CancelFunc
}

func NewDeliveryInbox(capacity int) *DeliveryInbox {
	if capacity <= 0 {
		capacity = DefaultDeliveryInboxCapacity
	}
	closeCtx, closeCancel := context.WithCancel(context.Background())
	return &DeliveryInbox{
		capacity:    capacity,
		inputs:      make([]SyntheticInput, 0, capacity),
		wake:        make(chan struct{}, 1),
		closeCtx:    closeCtx,
		closeCancel: closeCancel,
	}
}

func (q *DeliveryInbox) Admit(ctx context.Context, input SyntheticInput, admission func(context.Context) error, accepted func(SyntheticInput)) error {
	if q == nil {
		return ErrDeliveryInboxClosed
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if q.closed {
		return ErrDeliveryInboxClosed
	}
	if len(q.inputs) >= q.capacity {
		return ErrDeliveryInboxFull
	}
	if admission != nil {
		admissionCtx, cancel := context.WithCancelCause(ctx)
		stop := context.AfterFunc(q.closeCtx, func() { cancel(ErrDeliveryInboxClosed) })
		err := admission(admissionCtx)
		cause := context.Cause(admissionCtx)
		stop()
		cancel(nil)
		if errors.Is(err, context.Canceled) && errors.Is(cause, ErrDeliveryInboxClosed) {
			return ErrDeliveryInboxClosed
		}
		if err != nil {
			return err
		}
	}
	input = cloneSyntheticInput(input)
	q.inputs = append(q.inputs, input)
	if accepted != nil {
		accepted(cloneSyntheticInput(input))
	}
	q.signalLocked()
	return nil
}

func (q *DeliveryInbox) Drain() []SyntheticInput {
	if q == nil {
		return nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.takeInputsLocked()
}

func (q *DeliveryInbox) DrainedInputCount() uint64 {
	if q == nil {
		return 0
	}
	return q.drainedInputCount.Load()
}

func (q *DeliveryInbox) takeInputsLocked() []SyntheticInput {
	inputs := q.inputs
	q.inputs = nil
	q.drainedInputCount.Add(uint64(len(inputs)))
	return inputs
}

func (q *DeliveryInbox) Wake() <-chan struct{} {
	if q == nil {
		return nil
	}
	return q.wake
}

func (q *DeliveryInbox) SealIfEmpty() ([]SyntheticInput, bool) {
	if q == nil {
		return nil, true
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		if len(q.inputs) > 0 {
			return q.takeInputsLocked(), false
		}
		return nil, true
	}
	if len(q.inputs) > 0 {
		return q.takeInputsLocked(), false
	}
	q.closed = true
	q.signalLocked()
	return nil, true
}

func (q *DeliveryInbox) Close() {
	if q == nil {
		return
	}
	q.closeCancel()
	q.mu.Lock()
	if !q.closed {
		q.closed = true
		q.signalLocked()
	}
	q.mu.Unlock()
}

func (q *DeliveryInbox) signalLocked() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (st *turnState) drainDeliveryInputs() (int, error) {
	if st.deliveryInbox == nil {
		return 0, nil
	}
	inputs := st.deliveryInbox.Drain()
	if err := st.appendDeliveryInputs(inputs); err != nil {
		return 0, err
	}
	return len(inputs), nil
}

func (st *turnState) appendDeliveryInputs(inputs []SyntheticInput) error {
	if st.req.ContextSummary && len(inputs) > 0 {
		return errors.New("client summary cannot accept additional input")
	}
	for _, input := range inputs {
		content := input.Content
		if st.req.PrivacyTurn != nil {
			var err error
			if input.protected {
				err = ValidateProviderText(st.req.PrivacyTurn, content)
			} else {
				content, err = protectText(st.ctx, st.req.PrivacyTurn, content)
			}
			if err != nil {
				st.failPrivacy()
				return PrivacyBoundaryError(err)
			}
		}
		st.history = append(st.history, Message{Role: "user", Content: content, protectedHistory: st.req.PrivacyTurn != nil})
	}
	if len(inputs) > 0 {
		st.syncHistory()
	}
	return nil
}

func (st *turnState) syncHistory() {
	if st.req.ContextChanged != nil {
		st.req.ContextChanged(cloneMessages(st.history))
	}
}

func cloneMessages(messages []Message) []Message {
	cloned := append([]Message(nil), messages...)
	for i := range cloned {
		cloned[i].ToolCalls = append([]ToolCall(nil), messages[i].ToolCalls...)
		cloned[i].Files = append([]attachments.NativeFile(nil), messages[i].Files...)
	}
	return cloned
}

func cloneSyntheticInput(input SyntheticInput) SyntheticInput {
	if input.Event != nil {
		event := *input.Event
		if event.Agent != nil {
			agent := *event.Agent
			event.Agent = &agent
		}
		event.TurnID = cloneTurnID(event.TurnID)
		event.Payload = copyEventPayload(event.Payload)
		input.Event = &event
	}
	return input
}
