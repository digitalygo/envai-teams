package orchestrator

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"reflect"
	"strings"
)

const (
	LocalDelegationCompletedStatus = "completed"
	LocalDelegationFailedStatus    = "failed"

	LocalDelegationCompletedReceipt = "local task completed on the originating device; no result content was returned to the server"
	LocalDelegationFailedReceipt    = "local task failed or the originating device is unavailable; no result content was returned to the server"

	MaxLocalDelegationMembers     = 16
	MaxLocalDelegationTaskBytes   = 60000
	MaxLocalDelegationResultBytes = 60000
	maxLocalDelegationAgentBytes  = 128
	maxLocalDelegationModelBytes  = 512
)

var (
	ErrLocalDelegationUnavailable = errors.New("orchestrator: local delegation unavailable")
	errLocalDelegationFailed      = errors.New(LocalDelegationFailedReceipt)
)

type LocalDelegationAssignment struct {
	Agent string
	Model string
	Task  string
}

type LocalDelegationResult struct {
	Status    string
	FinalText string
}

type LocalDelegationCallback interface {
	Assign(ctx context.Context, assignment LocalDelegationAssignment) (LocalDelegationResult, error)
}

type LocalDelegationMemberPin struct {
	AgentID      string
	Agent        string
	Source       string
	Model        string
	ProjectModel string
	Mode         string
}

func NewLocalDelegationMemberPin(member Member) (LocalDelegationMemberPin, bool) {
	model, present, malformed := planModelSignal(member.Agent)
	if !present || malformed {
		return LocalDelegationMemberPin{}, false
	}
	return LocalDelegationMemberPin{
		AgentID:      member.Agent.ID,
		Agent:        member.Agent.Name,
		Source:       LocalSourceClient,
		Model:        model,
		ProjectModel: member.Agent.Model,
		Mode:         member.Agent.Mode,
	}, true
}

type LocalDelegation struct {
	Callback         LocalDelegationCallback
	TeamID           string
	Members          map[string]string
	Pins             map[string]LocalDelegationMemberPin
	TurnProofHash    [sha256.Size]byte
	TurnProofBound   bool
	ShareFinalResult bool
}

func (d *LocalDelegation) Validate() error {
	if d == nil {
		return fmt.Errorf("%w: delegation is required", ErrLocalDelegationUnavailable)
	}
	if d.Callback == nil || isNilCallback(d.Callback) {
		return fmt.Errorf("%w: no live local delegation channel", ErrLocalDelegationUnavailable)
	}
	if len(d.Members) == 0 || len(d.Members) > MaxLocalDelegationMembers {
		return fmt.Errorf("%w: members must declare between 1 and %d client agents", ErrLocalDelegationUnavailable, MaxLocalDelegationMembers)
	}
	if len(d.TeamID) > 256 {
		return fmt.Errorf("%w: team identity is too large", ErrLocalDelegationUnavailable)
	}
	if d.ShareFinalResult && !d.TurnProofBound {
		return fmt.Errorf("%w: final results require a bound turn proof", ErrLocalDelegationUnavailable)
	}
	if d.TurnProofBound && d.TurnProofHash == ([sha256.Size]byte{}) {
		return fmt.Errorf("%w: turn proof hash is required", ErrLocalDelegationUnavailable)
	}
	for agent, model := range d.Members {
		if !validLocalDelegationName(agent, maxLocalDelegationAgentBytes) || !validLocalDelegationName(model, maxLocalDelegationModelBytes) {
			return fmt.Errorf("%w: member agent and model must be bounded non-blank strings", ErrLocalDelegationUnavailable)
		}
	}
	if d.Pins != nil {
		if len(d.Pins) != len(d.Members) {
			return fmt.Errorf("%w: member pins must cover every declared member", ErrLocalDelegationUnavailable)
		}
		for agent, pin := range d.Pins {
			model, declared := d.Members[agent]
			if !declared || pin.Agent != agent || pin.Source != LocalSourceClient || pin.Model != model || len(pin.AgentID) > maxLocalDelegationAgentBytes || len(pin.ProjectModel) > maxLocalDelegationModelBytes || len(pin.Mode) > maxLocalDelegationAgentBytes {
				return fmt.Errorf("%w: member pin does not match the declared member", ErrLocalDelegationUnavailable)
			}
		}
	}
	return nil
}

func validLocalDelegationName(value string, maxBytes int) bool {
	return value != "" && len(value) <= maxBytes && strings.TrimSpace(value) == value
}

func isNilCallback(callback LocalDelegationCallback) bool {
	value := reflect.ValueOf(callback)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

func (rt *Runtime) executeLocalDelegationChild(ctx context.Context, st *turnState, child *childTask, member Member, args delegateArgs) (string, error) {
	delegation := st.req.LocalDelegation
	if delegation == nil || delegation.Validate() != nil {
		return LocalDelegationFailedReceipt, errLocalDelegationFailed
	}
	if len(args.Prompt) == 0 || len(args.Prompt) > MaxLocalDelegationTaskBytes {
		return LocalDelegationFailedReceipt, errLocalDelegationFailed
	}
	result, err := delegation.Callback.Assign(ctx, LocalDelegationAssignment{
		Agent: member.Agent.Name,
		Model: child.completion.Model,
		Task:  args.Prompt,
	})
	if err != nil {
		if ctx.Err() != nil {
			return "", errChildCancelled
		}
		return LocalDelegationFailedReceipt, errLocalDelegationFailed
	}
	if ctx.Err() != nil {
		return "", errChildCancelled
	}
	switch result.Status {
	case LocalDelegationCompletedStatus:
		if delegation.ShareFinalResult {
			if strings.TrimSpace(result.FinalText) == "" || len(result.FinalText) > MaxLocalDelegationResultBytes {
				return LocalDelegationFailedReceipt, errLocalDelegationFailed
			}
			return result.FinalText, nil
		}
		if err := st.emit(EventAgentTextDone, child.agent, map[string]any{"text": LocalDelegationCompletedReceipt}); err != nil {
			return "", err
		}
		return LocalDelegationCompletedReceipt, nil
	case LocalDelegationFailedStatus:
		return LocalDelegationFailedReceipt, errLocalDelegationFailed
	default:
		return LocalDelegationFailedReceipt, errLocalDelegationFailed
	}
}
