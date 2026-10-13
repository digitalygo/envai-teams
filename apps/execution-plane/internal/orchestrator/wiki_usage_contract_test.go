package orchestrator

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

type lateUsageReporter struct {
	mu                  sync.Mutex
	scope               usage.Scope
	active, invocations int
	closing             bool
	purposes            []string
	revision            int64
}

func (r *lateUsageReporter) OpenScope(_ context.Context, s usage.Scope) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.scope = s
	r.revision++
	return nil
}
func (r *lateUsageReporter) CloseScope(context.Context, usage.Scope) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closing = true
	r.revision++
	return nil
}
func (r *lateUsageReporter) Summary(context.Context, usage.Scope) (usage.Summary, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := usage.Summary{Status: "complete", Basis: "reported", ScopeStatus: "closed", Revision: r.revision, AsOf: time.Now().UTC(), InvocationCount: r.invocations, Totals: []usage.Money{{Currency: "USD", Amount: "0.01000000"}}, PricedSubtotals: []usage.Money{{Currency: "USD", Amount: "0.01000000"}}}
	if r.active > 0 {
		s.Status = "pending"
		s.ScopeStatus = "open"
		s.Totals = nil
		s.PricedSubtotals = []usage.Money{}
		s.PendingInvocationCount = r.active
	}
	return s, nil
}
func (r *lateUsageReporter) start(t *testing.T, ctx context.Context) {
	t.Helper()
	scope, ok := usage.FromContext(ctx)
	r.mu.Lock()
	defer r.mu.Unlock()
	if !ok || r.closing || scope.ChatID != r.scope.ChatID || scope.OriginID != r.scope.OriginID {
		t.Error("provider attempt lost live turn attribution")
	}
	r.active++
	r.invocations++
	r.purposes = append(r.purposes, scope.Purpose)
	r.revision++
}
func (r *lateUsageReporter) finish() { r.mu.Lock(); defer r.mu.Unlock(); r.active--; r.revision++ }

func TestUsageScopeRemainsOpenForLateTitleAndCompaction(t *testing.T) {
	for _, purpose := range []string{"title", "compaction"} {
		t.Run(purpose, func(t *testing.T) {
			reporter := &lateUsageReporter{}
			started, release := make(chan struct{}), make(chan struct{})
			handler := func(ctx context.Context, _ providerCall) (ProviderResponse, error) {
				reporter.start(t, ctx)
				close(started)
				<-release
				reporter.finish()
				return ProviderResponse{Message: AssistantMessage{Content: "late result"}, PromptTokens: 5, CompletionTokens: 2, CostUSD: 0.01}, nil
			}
			var rt *Runtime
			var provider *fakeProvider
			request := testRequest("cht_01J5ABCDEFGHJKMNPQRSTVWXYZ", testUser("hello"))
			if purpose == "title" {
				provider = newFakeProvider([]providerHandler{respondUsage("must not run", 1, 1)}, nil)
				provider.titleHandlers = []providerHandler{handler}
				rt = newTitleRuntime(&fakeTitleStore{}, provider)
			} else {
				rt, provider, _ = newCompactRuntime(t, 180, 0.5, handler)
				request.Messages = []Message{longMessage("user", "a", 120), longMessage("assistant", "b", 120), longMessage("user", "c", 120)}
			}
			rt.SetUsageReporter(reporter)
			rt.finalizationGrace = 10 * time.Millisecond
			buffer := &EventBuffer{}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			completed := make(chan Completion, 1)
			go func() { result, _ := rt.ExecuteTurn(ctx, request, buffer); completed <- result }()
			select {
			case <-started:
			case <-time.After(3 * time.Second):
				t.Fatal("provider did not start")
			}
			cancel()
			deadline := time.Now().Add(3 * time.Second)
			var terminal Event
			for time.Now().Before(deadline) {
				if event, ok := lastEventOfType(buffer.Events(), EventTurnCancelled); ok {
					terminal = event
					break
				}
				time.Sleep(time.Millisecond)
			}
			if terminal.Type == "" {
				close(release)
				t.Fatal("functional terminal waited on late result")
			}
			snapshot, err := reporter.Summary(context.Background(), usage.Scope{})
			if err != nil || snapshot.Status != "pending" || snapshot.ScopeStatus != "open" || terminal.Payload["cost"] != nil {
				close(release)
				t.Fatal(snapshot, err, terminal.Payload)
			}
			for _, event := range eventsOfType(buffer.Events(), EventAgentDone) {
				if event.Agent.ParentID == "" && event.Payload["usage"].(map[string]any)["cost_usd"] != nil {
					t.Fatal("inflight own-agent cost became zero", event.Payload)
				}
			}
			close(release)
			select {
			case result := <-completed:
				if result.Status != StatusCanceled || !result.CostUnknown {
					t.Fatal(result.Status, result.CostUnknown)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("late result never settled")
			}
			settled, _ := reporter.Summary(context.Background(), usage.Scope{})
			if settled.Status != "complete" || settled.ScopeStatus != "closed" || settled.Revision <= snapshot.Revision || settled.InvocationCount != 1 {
				t.Fatal(settled)
			}
			reporter.mu.Lock()
			purposes := append([]string(nil), reporter.purposes...)
			reporter.mu.Unlock()
			if len(purposes) != 1 || purposes[0] != purpose || provider.CallCount() != 1 || len(eventsOfType(buffer.Events(), EventTurnCancelled)) != 1 {
				t.Fatal(purposes, provider.CallCount())
			}
		})
	}
}
