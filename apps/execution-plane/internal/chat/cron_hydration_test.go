package chat

import (
	"context"
	"errors"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/chatcontext"
)

func TestGetOrCreateForCronAllowsMissingContext(t *testing.T) {
	store := newFakeContextStore()
	config := DefaultConfig()
	config.ContextStore = store
	manager, _ := newTestManager(t, newOKProvider(), config)
	live, err := manager.GetOrCreateForCron(context.Background(), testProjectID, testWSPID, testChatID)
	if err != nil {
		t.Fatalf("GetOrCreateForCron() error = %v", err)
	}
	if live == nil || live.TurnInProgress() {
		t.Fatalf("fresh cron chat = %+v", live)
	}
}

func TestGetOrCreateForCronRequiresContextStore(t *testing.T) {
	manager, _ := newTestManager(t, newOKProvider(), DefaultConfig())
	if live, err := manager.GetOrCreateForCron(context.Background(), testProjectID, testWSPID, testChatID); err == nil || live != nil {
		t.Fatalf("GetOrCreateForCron() = %v, %v, want context-store error", live, err)
	}
	if _, ok := manager.Get(testChatID); ok {
		t.Fatal("cron chat without a context store was cached")
	}
}

func TestGetOrCreateForCronFailsClosedOnLoadAndDecodeErrors(t *testing.T) {
	for _, test := range []struct {
		name  string
		setup func(*fakeContextStore)
	}{
		{name: "load error", setup: func(store *fakeContextStore) { store.loadErr = errors.New("database unavailable") }},
		{name: "decode error", setup: func(store *fakeContextStore) {
			store.rows[contextScopeKey(testProjectID, testWSPID, testChatID)] = chatcontext.Row{Found: true, Context: []byte("{")}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := newFakeContextStore()
			test.setup(store)
			config := DefaultConfig()
			config.ContextStore = store
			manager, _ := newTestManager(t, newOKProvider(), config)
			live, err := manager.GetOrCreateForCron(context.Background(), testProjectID, testWSPID, testChatID)
			if err == nil || live != nil {
				t.Fatalf("GetOrCreateForCron() = %v, %v, want hydration error", live, err)
			}
			if _, ok := manager.Get(testChatID); ok {
				t.Fatal("failed strict hydration cached a fresh chat")
			}
		})
	}
}

func TestCronHydrationRejectsCachedDegradedNormalChat(t *testing.T) {
	store := newFakeContextStore()
	store.loadErr = errors.New("database unavailable")
	config := DefaultConfig()
	config.ContextStore = store
	manager, _ := newTestManager(t, newOKProvider(), config)
	live, err := manager.GetOrCreate(context.Background(), testProjectID, testWSPID, testChatID)
	if err != nil || live == nil {
		t.Fatalf("normal GetOrCreate() = %v, %v, want cached chat", live, err)
	}
	if live.TurnInProgress() || len(live.Replay(0)) != 0 {
		t.Fatal("normal user semantics changed after hydration failure")
	}
	if cronChat, err := manager.GetOrCreateForCron(context.Background(), testProjectID, testWSPID, testChatID); err == nil || cronChat != nil {
		t.Fatalf("strict cron hydration = %v, %v, want cached hydration error", cronChat, err)
	}
}
