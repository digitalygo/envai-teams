package usage

import (
	"context"
	"crypto/rand"

	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
)

type Scope struct {
	FileID           string
	LogicalRequestID string
	FileAttemptID    string
	AttemptFence     int64
	ClaimToken       string
	ClaimFence       int64
	ChatID           string
	ProjectID        string
	APIKeyID         string
	WorkspaceID      string
	OriginType       string
	OriginID         string
	Phase            string
	Purpose          string
	AgentID          string
}

type scopeKey struct{}

type routeMetadataKey struct{}

type RouteMetadata struct {
	ProviderKey   string `json:"route_provider,omitempty"`
	UpstreamModel string `json:"upstream_model,omitempty"`
}

func WithScope(ctx context.Context, scope Scope) context.Context {
	return context.WithValue(ctx, scopeKey{}, scope)
}
func FromContext(ctx context.Context) (Scope, bool) {
	scope, ok := ctx.Value(scopeKey{}).(Scope)
	return scope, ok
}
func WithRouteMetadata(ctx context.Context, metadata RouteMetadata) context.Context {
	return context.WithValue(ctx, routeMetadataKey{}, metadata)
}
func routeMetadataFromContext(ctx context.Context) RouteMetadata {
	metadata, _ := ctx.Value(routeMetadataKey{}).(RouteMetadata)
	return metadata
}
func WithPurpose(ctx context.Context, purpose, agent string) context.Context {
	scope, _ := FromContext(ctx)
	scope.Purpose, scope.AgentID = purpose, agent
	return WithScope(ctx, scope)
}

func WithOperation(ctx context.Context, operation string) context.Context {
	scope, ok := FromContext(ctx)
	if !ok {
		return ctx
	}
	scope.Purpose = operation
	return WithScope(ctx, scope)
}

type Intent struct {
	ID               string
	OwnerToken       string
	AttemptID        string
	LogicalRequestID string
	Scope            Scope
	Provider         string
	Account          string
	Model            string
	RouteProvider    string `json:"route_provider,omitempty"`
	UpstreamModel    string `json:"upstream_model,omitempty"`
	ReasoningEffort  string `json:"reasoning_effort,omitempty"`
	StartedAt        time.Time
}

type Observation struct {
	Status                        string         `json:"status"`
	RequestID                     string         `json:"request_id,omitempty"`
	Model                         string         `json:"model,omitempty"`
	ServingProvider               string         `json:"serving_provider,omitempty"`
	InputTokens                   *int           `json:"input_tokens,omitempty"`
	OutputTokens                  *int           `json:"output_tokens,omitempty"`
	Cost                          *string        `json:"cost,omitempty"`
	Currency                      string         `json:"currency,omitempty"`
	ErrorCode                     string         `json:"error_code,omitempty"`
	Units                         map[string]any `json:"units,omitempty"`
	BillingDeniedBeforeSubmission bool           `json:"billing_denied_before_submission,omitempty"`
	FinishedAt                    time.Time      `json:"finished_at"`
}

type Recorder interface {
	Begin(context.Context, Intent) error
	Finish(context.Context, Intent, Observation) error
}

var ErrUntracked = errors.New("usage: durable invocation could not be recorded")
var ErrObservationConflict = errors.New("usage: observation conflict")
var ErrPending = errors.New("usage: provider outcome recorded as pending reconciliation")
var ErrNoCallConflict = errors.New("usage: no-call completion contradicts an observed provider call")

const (
	StatusNoCall           = "cancelled"
	ErrorCodeNotSubmitted  = "provider_not_submitted"
	ErrorCodeBillingDenied = "billing_denied"
)

func NoCallObservation() Observation {
	return Observation{Status: StatusNoCall, ErrorCode: ErrorCodeNotSubmitted, FinishedAt: time.Now().UTC()}
}

func (o Observation) NoCall() bool {
	return o.Status == StatusNoCall && o.ErrorCode == ErrorCodeNotSubmitted && o.withoutProviderEvidence()
}

func (o Observation) withoutProviderEvidence() bool {
	return o.RequestID == "" && o.Model == "" && o.ServingProvider == "" && o.InputTokens == nil && o.OutputTokens == nil &&
		o.Cost == nil && o.Currency == "" && len(o.Units) == 0
}

func ID(prefix string) string {
	var bytes [16]byte
	if _, err := rand.Read(bytes[6:]); err != nil {
		panic(err)
	}
	stamp := uint64(time.Now().UnixMilli())
	for i := 5; i >= 0; i-- {
		bytes[i] = byte(stamp)
		stamp >>= 8
	}
	value := new(big.Int).SetBytes(bytes[:])
	alphabet := "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	out := make([]byte, 26)
	mask := big.NewInt(31)
	for i := 25; i >= 0; i-- {
		digit := new(big.Int).And(value, mask).Int64()
		out[i] = alphabet[digit]
		value.Rsh(value, 5)
	}
	return prefix + string(out)
}

func Prepare(ctx context.Context, recorder Recorder, provider, account, model, logicalID string) (Intent, error) {
	scope, ok := FromContext(ctx)
	if recorder == nil || !ok || scope.ProjectID == "" || scope.APIKeyID == "" || scope.WorkspaceID == "" || scope.OriginID == "" || scope.Purpose == "" {
		return Intent{}, ErrUntracked
	}
	if auth.HasKeyReauthorization(ctx) {
		var authorizationErr error
		if identity, exists := auth.IdentityFromContext(ctx); exists && identity.ProjectID == scope.ProjectID && identity.KeyID == scope.APIKeyID {
			authorizationErr = auth.Reauthorize(ctx)
		} else {
			authorizationErr = auth.ReauthorizeKey(ctx, scope.ProjectID, scope.APIKeyID)
		}
		if authorizationErr != nil {
			return Intent{}, fmt.Errorf("%w: %v", ErrUntracked, authorizationErr)
		}
	}
	if scope.OriginType != "turn" && scope.OriginType != "wiki_operation" && scope.OriginType != "upload" && scope.OriginType != "classification" {
		return Intent{}, ErrUntracked
	}
	route := routeMetadataFromContext(ctx)
	intent := Intent{OwnerToken: ID("owner_"), ID: ID("ainv_"), AttemptID: ID("att_"), LogicalRequestID: logicalID, Scope: scope, Provider: provider, Account: account, Model: model, RouteProvider: route.ProviderKey, UpstreamModel: route.UpstreamModel, StartedAt: time.Now().UTC()}
	if provider == "openrouter" {
		intent.ReasoningEffort = ReasoningEffortFromContext(ctx)
	}
	if intent.LogicalRequestID == "" {
		intent.LogicalRequestID = intent.ID
	}
	if scope.LogicalRequestID != "" {
		intent.LogicalRequestID = scope.LogicalRequestID
	}
	if err := recorder.Begin(ctx, intent); err != nil {
		return Intent{}, fmt.Errorf("%w: %v", ErrUntracked, err)
	}
	return intent, nil
}

func Complete(ctx context.Context, recorder Recorder, intent Intent, observed Observation) error {
	if observed.FinishedAt.IsZero() {
		observed.FinishedAt = time.Now().UTC()
	}
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		if err = recorder.Finish(finishCtx, intent, observed); err == nil {
			return nil
		}
		if finishCtx.Err() != nil {
			break
		}
	}
	return fmt.Errorf("%w: %v", ErrPending, err)
}

func Decimal(raw json.Number) (*string, error) {
	if raw == "" {
		return nil, nil
	}
	value, ok := new(big.Rat).SetString(string(raw))
	if !ok || value.Sign() < 0 {
		return nil, errors.New("usage: invalid provider cost")
	}
	text := value.FloatString(12)
	return &text, nil
}
