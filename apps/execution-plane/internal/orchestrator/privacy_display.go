package orchestrator

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/pii"
)

type privacyDisplayBinding struct {
	projectID       string
	displayApproved bool
	approvedTools   bool
	denied          bool
}

type privacyDisplayContextKey struct{}

func isApprovedDisplayProject(trustedProjectID string, authorizedProjectID string) bool {
	return trustedProjectID != "" && authorizedProjectID != "" && trustedProjectID == authorizedProjectID
}

func withDisplayPrivacyBinding(ctx context.Context, trustedProjectID string, authorizedProjectID string) context.Context {
	approved := isApprovedDisplayProject(trustedProjectID, authorizedProjectID)
	binding := privacyDisplayBinding{
		projectID:       trustedProjectID,
		displayApproved: approved,
		approvedTools:   approved,
	}
	return context.WithValue(ctx, privacyDisplayContextKey{}, binding)
}

func withForegroundPrivacyApproval(ctx context.Context, trustedProjectID string, authorizedProjectID string) context.Context {
	return withDisplayPrivacyBinding(ctx, trustedProjectID, authorizedProjectID)
}

func withoutForegroundPrivacyApproval(ctx context.Context) context.Context {
	return context.WithValue(ctx, privacyDisplayContextKey{}, privacyDisplayBinding{denied: true})
}

func WithForegroundPrivacyApprovalForProject(ctx context.Context, trustedProjectID string, authorizedProjectID string) context.Context {
	return withForegroundPrivacyApproval(ctx, trustedProjectID, authorizedProjectID)
}

func WithoutForegroundPrivacyApproval(ctx context.Context) context.Context {
	return withoutForegroundPrivacyApproval(ctx)
}

func displayPrivacyBindingFromContext(ctx context.Context) (privacyDisplayBinding, bool) {
	if ctx == nil {
		return privacyDisplayBinding{}, false
	}
	binding, ok := ctx.Value(privacyDisplayContextKey{}).(privacyDisplayBinding)
	if !ok || binding.denied {
		return privacyDisplayBinding{}, false
	}
	return binding, true
}

func displayApprovedForTurn(ctx context.Context, turn *pii.Turn) bool {
	binding, ok := displayPrivacyBindingFromContext(ctx)
	if !ok || !binding.displayApproved || binding.projectID == "" || turn == nil {
		return false
	}
	return binding.projectID == turn.Scope().ProjectID
}

func foregroundPrivacyApproval(ctx context.Context, turn *pii.Turn) bool {
	return displayApprovedForTurn(ctx, turn)
}

func (st *turnState) foregroundDisplayProducerContext() context.Context {
	ctx := st.ctx
	if ctx == nil {
		return context.Background()
	}
	if binding, ok := ctx.Value(privacyDisplayContextKey{}).(privacyDisplayBinding); ok && binding.denied {
		return ctx
	}
	if st.req.PrivacyTurn == nil || st.rt == nil {
		return ctx
	}
	return withDisplayPrivacyBinding(ctx, st.req.ProjectID, st.rt.approvedBudgetMindProject())
}

func (st *turnState) displayPrivacyApproved() bool {
	if st == nil || st.rt == nil || st.req.PrivacyTurn == nil {
		return false
	}
	if st.req.PrivacyTurn.Scope().ProjectID != st.req.ProjectID {
		return false
	}
	return isApprovedDisplayProject(st.req.ProjectID, st.rt.approvedBudgetMindProject())
}

func approvedToolBinding(ctx context.Context, turn *pii.Turn) (privacyDisplayBinding, bool) {
	binding, ok := displayPrivacyBindingFromContext(ctx)
	if !ok || !binding.approvedTools || binding.projectID == "" || turn == nil {
		return privacyDisplayBinding{}, false
	}
	if binding.projectID != turn.Scope().ProjectID {
		return privacyDisplayBinding{}, false
	}
	return binding, true
}

func displayPlaceholderError() error {
	return fmt.Errorf("%w: %w", pii.ErrInvalidResponse, pii.ErrPlaceholder)
}

const maxDisplayStreamBytes = pii.MaxRequestBytes

func displayTextTooLargeError() error {
	return fmt.Errorf("%w: %w", pii.ErrRequestTooLarge, pii.ErrUnsupportedJSON)
}

func validateAssistantDisplayText(value string) error {
	if len(value) > maxDisplayStreamBytes {
		return displayTextTooLargeError()
	}
	if !utf8.ValidString(value) {
		return pii.ErrInvalidText
	}
	if strings.TrimSpace(value) == "" {
		return nil
	}
	if pii.ContainsDataURI(value) {
		return pii.ErrUnsupportedJSON
	}
	if len(value) >= 128 && isBase64Value(value) {
		return pii.ErrUnsupportedJSON
	}
	return nil
}

func validateDisplayFragment(value string) error {
	return validateAssistantDisplayText(value)
}

type displayDeltaBuffer struct {
	downstream    func(string) error
	chunks        []string
	totalBytes    int
	validationErr error
}

func newDisplayDeltaFilter(downstream func(string) error) *displayDeltaBuffer {
	return &displayDeltaBuffer{downstream: downstream}
}

func (f *displayDeltaBuffer) push(delta string) error {
	if f.validationErr != nil {
		return f.validationErr
	}
	if len(delta) > maxDisplayStreamBytes-f.totalBytes {
		f.validationErr = displayTextTooLargeError()
		return f.validationErr
	}
	f.chunks = append(f.chunks, delta)
	f.totalBytes += len(delta)
	return nil
}

func (f *displayDeltaBuffer) joined() string {
	return strings.Join(f.chunks, "")
}

func (f *displayDeltaBuffer) validate() error {
	if f.validationErr != nil {
		return f.validationErr
	}
	if err := validateAssistantDisplayText(f.joined()); err != nil {
		f.validationErr = err
		return err
	}
	return nil
}

func (f *displayDeltaBuffer) flush() error {
	if err := f.validate(); err != nil {
		return err
	}
	joined := f.joined()
	for _, chunk := range f.chunks {
		if chunk == "" {
			continue
		}
		if err := validateDisplayFragment(chunk); err != nil {
			if err := f.downstream(joined); err != nil {
				return err
			}
			f.chunks = nil
			return nil
		}
	}
	for _, chunk := range f.chunks {
		if chunk == "" {
			continue
		}
		if err := f.downstream(chunk); err != nil {
			return err
		}
	}
	f.chunks = nil
	return nil
}
