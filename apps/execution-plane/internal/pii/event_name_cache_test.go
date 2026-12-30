package pii

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
)

func TestEventNameCacheScopedToSuccessfulExactRevision(t *testing.T) {
	ctx := context.Background()
	calls := 0
	fail := false
	svc, err := NewService(AnalyzerFunc(func(_ context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
		calls++
		if fail {
			return "", nil, ErrUnavailable
		}
		if text == "Alice Smith" {
			if dictionary["[FULLNAME_1]"] == text {
				return "[FULLNAME_1]", map[string]string{}, nil
			}
			return "[FULLNAME_1]", map[string]string{"[FULLNAME_1]": text}, nil
		}
		if text == "a@example.com" {
			return "[EMAIL_1]", map[string]string{"[EMAIL_1]": text}, nil
		}
		return text, map[string]string{}, nil
	}), newMemoryStore())
	if err != nil {
		t.Fatal(err)
	}
	scope := Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}
	claim := Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}
	turn, err := svc.Begin(ctx, scope, claim, nil)
	if err != nil {
		t.Fatal(err)
	}
	check := func(expectedCalls int) {
		t.Helper()
		result, e := turn.TextForEventAgentName(ctx, "Alice Smith")
		if e != nil || result != "[FULLNAME_1]" || calls != expectedCalls {
			t.Fatalf("unexpected result or analysis count %d want %d err=%v", calls, expectedCalls, e)
		}
	}
	check(1)
	check(1)
	if _, err = turn.Text(ctx, "Alice Smith"); err != nil || calls != 2 {
		t.Fatal("ordinary Text must not use event cache", err)
	}
	if _, err = turn.Text(ctx, "a@example.com"); err != nil || calls != 3 {
		t.Fatal(err)
	}
	fail = true
	if value, e := turn.TextForEventAgentName(ctx, "Alice Smith"); value != "" || !errors.Is(e, ErrUnavailable) || calls != 4 {
		t.Fatal("advanced revision reused old analysis")
	}
	fail = false
	check(5)
	check(5)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if value, e := turn.TextForEventAgentName(cancelled, "Alice Smith"); value != "" || !errors.Is(e, context.Canceled) || calls != 5 {
		t.Fatal("cancelled cache hit passed")
	}
	claim.TurnID = "cmpl_2"
	claim.Token = "claim_2"
	claim.Fence = 2
	turn, err = svc.Begin(ctx, scope, claim, nil)
	if err != nil {
		t.Fatal(err)
	}
	check(6)
	check(6)
}

func TestEventNameCacheConcurrentRevisionAdvance(t *testing.T) {
	ctx := context.Background()
	calls := 0
	svc, err := NewService(AnalyzerFunc(func(_ context.Context, text string, dictionary map[string]string) (string, map[string]string, error) {
		calls++
		if text == "Alice Smith" {
			if dictionary["[FULLNAME_1]"] == text {
				return "[FULLNAME_1]", map[string]string{}, nil
			}
			return "[FULLNAME_1]", map[string]string{"[FULLNAME_1]": text}, nil
		}
		key := fmt.Sprintf("[EMAIL_%d]", len(dictionary))
		return key, map[string]string{key: text}, nil
	}), newMemoryStore())
	if err != nil {
		t.Fatal(err)
	}
	turn, err := svc.Begin(ctx, Scope{ProjectID: "prj_1", WorkspaceID: "wsp_1", ChatID: "cht_1"}, Claim{TurnID: "cmpl_1", APIKeyID: "key_1", Token: "claim_1", Fence: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 64 {
		wg.Go(func() {
			v, e := turn.TextForEventAgentName(ctx, "Alice Smith")
			if e != nil || v != "[FULLNAME_1]" {
				t.Errorf("name miss: %v", e)
			}
		})
	}
	wg.Wait()
	if calls != 1 {
		t.Fatalf("concurrent same name called %d times", calls)
	}
	for i := range 16 {
		wg.Go(func() {
			if _, e := turn.Text(ctx, fmt.Sprintf("test%d@example.com", i)); e != nil {
				t.Errorf("append failed: %v", e)
			}
		})
		for range 8 {
			wg.Go(func() {
				v, e := turn.TextForEventAgentName(ctx, "Alice Smith")
				if e != nil || v != "[FULLNAME_1]" {
					t.Errorf("name miss: %v", e)
				}
			})
		}
	}
	wg.Wait()
	if _, err = turn.TextForEventAgentName(ctx, "Alice Smith"); err != nil {
		t.Fatal(err)
	}
	if calls > 33 || len(turn.Dictionary()) != 17 {
		t.Fatalf("revision-bound analyses=%d dictionary entries=%d", calls, len(turn.Dictionary()))
	}
}
