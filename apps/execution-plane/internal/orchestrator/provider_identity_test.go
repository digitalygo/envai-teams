package orchestrator

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/usage"
)

func TestProviderIdentityContextAndLatestInput(t *testing.T) {
	t.Parallel()
	if _, ok := ProviderIdentityFromContext(context.Background()); ok {
		t.Fatal("unexpected identity")
	}
	identity := ProviderIdentity{AgentName: "coordinator", InstanceID: "agent-1", TaskPrompt: "current"}
	ctx := WithProviderIdentity(context.Background(), identity)
	if got, ok := ProviderIdentityFromContext(ctx); !ok || got != identity {
		t.Fatalf("identity = %+v, %v", got, ok)
	}
	for _, test := range []struct {
		name     string
		messages []Message
		want     string
	}{
		{name: "none"},
		{name: "only assistant", messages: []Message{{Role: "assistant", Content: "reply"}}},
		{name: "latest user", messages: []Message{{Role: "user", Content: "old"}, {Role: "assistant", Content: "reply"}, {Role: "user", Content: "current"}}, want: "current"},
		{name: "attachment context", messages: []Message{{Role: "user", Content: "current"}, {Role: "user", Content: "attachment", Attachment: true}}, want: "current"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := latestUserPrompt(test.messages); got != test.want {
				t.Fatalf("latest input = %q, want %q", got, test.want)
			}
		})
	}
}

func TestProviderIdentitySeparatesParallelChildrenAndAuxiliaryCalls(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	identities := map[string][]ProviderIdentity{}
	children := make(chan struct{}, 2)
	release := make(chan struct{})
	record := func(ctx context.Context) {
		identity, ok := ProviderIdentityFromContext(ctx)
		if !ok || identity.InstanceID == "" {
			t.Error("provider identity missing")
		}
		scope, ok := usage.FromContext(ctx)
		if !ok || scope.ChatID != "cht_identity" || scope.OriginID == "" || scope.ProjectID != "prj_01ARZ3NDEKTSV4RRFFQ69G5FAV" || scope.APIKeyID != "key_01ARZ3NDEKTSV4RRFFQ69G5FAV" {
			t.Errorf("project key usage scope missing: %+v", scope)
		}
		mu.Lock()
		identities[scope.Purpose] = append(identities[scope.Purpose], identity)
		mu.Unlock()
	}
	wrap := func(next providerHandler) providerHandler {
		return func(ctx context.Context, call providerCall) (ProviderResponse, error) {
			record(ctx)
			return next(ctx, call)
		}
	}
	child := wrap(func(ctx context.Context, call providerCall) (ProviderResponse, error) {
		children <- struct{}{}
		select {
		case <-release:
			return respond("found")(ctx, call)
		case <-ctx.Done():
			return ProviderResponse{}, ctx.Err()
		}
	})
	provider := newFakeProvider([]providerHandler{
		wrap(respond("", delegateCall("left", "Left", "left prompt", "researcher", "", false), delegateCall("right", "Right", "right prompt", "researcher", "", false))),
		wrap(respond("finished")),
	}, []providerHandler{child, child})
	provider.titleHandlers = []providerHandler{wrap(respond("Identity test"))}
	runtime := newTitleRuntime(&fakeTitleStore{}, provider)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := runtime.ExecuteTurn(ctx, testRequest("cht_identity", testUser("previous"), Message{Role: "assistant", Content: "previous reply"}, testUser("current input")), &EventBuffer{})
		done <- err
	}()
	for i := 0; i < 2; i++ {
		select {
		case <-children:
		case <-ctx.Done():
			t.Fatal("parallel children did not start")
		}
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	parent, title, childIDs := identities["orchestrator"], identities["title"], identities["subagent"]
	if len(parent) != 2 || len(title) != 1 || len(childIDs) != 2 {
		t.Fatalf("calls = %+v", identities)
	}
	if parent[0] != parent[1] || parent[0] != title[0] || parent[0].TaskPrompt != "current input" || parent[0].AgentName != "orchestrator" {
		t.Fatalf("parent identity not stable: %+v", identities)
	}
	if childIDs[0].InstanceID == childIDs[1].InstanceID || childIDs[0].InstanceID == parent[0].InstanceID || childIDs[0].AgentName != "researcher" || childIDs[1].AgentName != "researcher" {
		t.Fatalf("child identities collide: %+v", childIDs)
	}
	prompts := map[string]bool{childIDs[0].TaskPrompt: true, childIDs[1].TaskPrompt: true}
	if !prompts["left prompt"] || !prompts["right prompt"] {
		t.Fatalf("child prompts = %+v", prompts)
	}
}

func TestProviderIdentitySurvivesCompactionBeforeRootCall(t *testing.T) {
	t.Parallel()
	current := longMessage("user", "c", 120)
	var compactIdentity, rootIdentity ProviderIdentity
	runtime, provider, events := newCompactRuntime(t, 180, .5, func(ctx context.Context, call providerCall) (ProviderResponse, error) {
		var ok bool
		compactIdentity, ok = ProviderIdentityFromContext(ctx)
		scope, scoped := usage.FromContext(ctx)
		if !ok || !scoped || scope.Purpose != "compaction" {
			t.Errorf("compaction context = %+v, %+v", compactIdentity, scope)
		}
		return respond("compact summary")(ctx, call)
	})
	provider.parentHandlers = []providerHandler{func(ctx context.Context, call providerCall) (ProviderResponse, error) {
		rootIdentity, _ = ProviderIdentityFromContext(ctx)
		return respond("final answer")(ctx, call)
	}}
	if _, err := runtime.ExecuteTurn(testCtx(t), testRequest("cht_compact_identity", longMessage("user", "a", 120), longMessage("assistant", "b", 120), current), events); err != nil {
		t.Fatal(err)
	}
	if compactIdentity.InstanceID == "" || compactIdentity != rootIdentity || compactIdentity.TaskPrompt != current.Content {
		t.Fatalf("compaction identity = %+v, root identity = %+v", compactIdentity, rootIdentity)
	}
}
