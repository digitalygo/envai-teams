package chat

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/subagent"
)

type strictChatResolver struct {
	fakeResolver
	mu        sync.Mutex
	available bool
}

func (r *strictChatResolver) ModelAvailable(context.Context, string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.available, nil
}
func (r *strictChatResolver) setAvailable(value bool) {
	r.mu.Lock()
	r.available = value
	r.mu.Unlock()
}

type strictChatProvider struct {
	provider   orchestrator.Provider
	mu         sync.Mutex
	rootModels []string
}

func (p *strictChatProvider) Chat(ctx context.Context, model string, messages []orchestrator.Message, tools []orchestrator.Tool) (orchestrator.ProviderResponse, error) {
	for _, tool := range tools {
		if tool.Name == "set_chat_title" {
			p.mu.Lock()
			p.rootModels = append(p.rootModels, model)
			p.mu.Unlock()
			break
		}
	}
	return p.provider.Chat(ctx, model, messages, tools)
}

func (p *strictChatProvider) models() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.rootModels...)
}

func newStrictChatManager(t *testing.T, p orchestrator.Provider, available bool) (*Manager, *strictChatResolver, *strictChatProvider) {
	t.Helper()
	team := testTeam()
	team.Orchestrator.Model = "configured-ceo"
	team.Members = []orchestrator.Member{{Agent: orchestrator.AgentDefinition{ID: "researcher", Name: "researcher", Mode: orchestrator.ModeSubagent}, Role: "leaf"}}
	resolver := &strictChatResolver{fakeResolver: fakeResolver{team: team, model: "legacy-fallback"}, available: available}
	provider := &strictChatProvider{provider: p}
	rt := orchestrator.NewRuntime(resolver, provider, subagent.Config{SubagentDepth: 1})
	return NewManager(rt, resolver, Config{}), resolver, provider
}

func TestStrictModelRejectsUnavailableBeforeChatAdmission(t *testing.T) {
	p := newOKProvider()
	m, _, recording := newStrictChatManager(t, p, false)
	c := getTestChat(t, m)
	for _, prepared := range []bool{false, true} {
		var err error
		if prepared {
			err = c.StartPreparedTurnWithModelPolicy(testAuthContext(), attachments.Prepared{ProjectID: testProjectID, APIKeyID: testAPIKeyID, Input: "prepared request", TurnID: "prepared_turn"}, true)
		} else {
			err = c.StartTurnWithModelPolicy(testAuthContext(), "strict request", true)
		}
		if !errors.Is(err, orchestrator.ErrStrictModelUnavailable) {
			t.Fatalf("prepared=%v error=%v", prepared, err)
		}
	}
	c.mu.Lock()
	history, turns := len(c.history), len(c.knownTurns)
	c.mu.Unlock()
	if history != 0 || turns != 0 || c.TurnInProgress() || len(c.Replay(0)) != 0 || len(recording.models()) != 0 {
		t.Fatalf("strict rejection admitted work: history=%d turns=%d provider=%v", history, turns, recording.models())
	}
	if err := c.StartTurn(testAuthContext(), "legacy request"); err != nil {
		t.Fatal(err)
	}
	waitNative(t, func() bool { return !c.TurnInProgress() })
	models := recording.models()
	if len(models) != 1 || models[0] != "legacy-fallback" {
		t.Fatalf("legacy fallback changed: %v", models)
	}
}

func TestStrictModelSelectsConfiguredModelInsteadOfCachedFallback(t *testing.T) {
	p := newOKProvider()
	m, _, recording := newStrictChatManager(t, p, true)
	c := getTestChat(t, m)
	if c.model != "legacy-fallback" {
		t.Fatalf("fixture does not exercise cached fallback: %q", c.model)
	}
	if err := c.StartPreparedTurnWithModelPolicy(testAuthContext(), attachments.Prepared{ProjectID: testProjectID, APIKeyID: testAPIKeyID, Input: "prepared strict request", TurnID: "prepared_turn"}, true); err != nil {
		t.Fatal(err)
	}
	waitNative(t, func() bool { return !c.TurnInProgress() })
	models := recording.models()
	if len(models) != 1 || models[0] != "configured-ceo" {
		t.Fatalf("strict selected wrong model: %v", models)
	}
}

func TestStrictModelNativeWakeRetainsOlderOriginPolicy(t *testing.T) {
	for _, available := range []bool{true, false} {
		t.Run(map[bool]string{true: "available", false: "unavailable"}[available], func(t *testing.T) {
			p := newOKProvider()
			m, resolver, recording := newStrictChatManager(t, p, true)
			c := getTestChat(t, m)
			if err := c.StartTurnWithModelPolicy(testAuthContext(), "strict origin", true); err != nil {
				t.Fatal(err)
			}
			origin := c.TurnID()
			waitNative(t, func() bool { return !c.TurnInProgress() })
			if err := c.StartTurnWithModelPolicy(testAuthContext(), "unrelated legacy", false); err != nil {
				t.Fatal(err)
			}
			waitNative(t, func() bool { return !c.TurnInProgress() })
			resolver.setAvailable(available)
			c.mu.Lock()
			beforeHistory := len(c.history)
			c.mu.Unlock()
			d := Delivery{EventID: "strict_wake", OriginTurnID: origin, TaskID: "workflow", Status: "completed", Output: "full result"}
			if _, err := c.Deliver(testAuthContext(), d); err != nil {
				t.Fatal(err)
			}
			waitNative(t, func() bool {
				c.mu.Lock()
				defer c.mu.Unlock()
				return c.deliveries[d.EventID].receipt.Status != "queued" && !c.turnInProgress
			})
			models := recording.models()
			c.mu.Lock()
			receipt := c.deliveries[d.EventID].receipt
			afterHistory := len(c.history)
			c.mu.Unlock()
			if available {
				if len(models) != 3 || models[2] != "configured-ceo" || receipt.Status != "delivered" {
					t.Fatalf("strict wake lost policy: models=%v receipt=%+v", models, receipt)
				}
			} else {
				if len(models) != 2 || receipt.Status != "failed" || !strings.Contains(receipt.Error, "strict model unavailable") || afterHistory != beforeHistory {
					t.Fatalf("strict unavailable wake inferred or changed history: models=%v receipt=%+v history=%d/%d", models, receipt, beforeHistory, afterHistory)
				}
			}
		})
	}
}

func TestStrictModelDelegationPreflightRollsBackAndDeduplicatesPolicy(t *testing.T) {
	p := newOKProvider()
	m, resolver, recording := newStrictChatManager(t, p, false)
	origin := getTestChat(t, m)
	originTurn := nativeOrigin(t, origin)
	notify := false
	d := Delegation{EventID: "strict_delegation", OriginTurnID: originTurn, TargetChatID: "strict_target", Prompt: "target request", StrictModel: true, NotifyOrigin: &notify}
	if _, err := m.Delegate(testAuthContext(), testProjectID, testWSPID, testChatID, d); !errors.Is(err, orchestrator.ErrStrictModelUnavailable) {
		t.Fatalf("preflight=%v", err)
	}
	target, _ := m.Get(d.TargetChatID)
	origin.mu.Lock()
	tasks := len(origin.tasks)
	origin.mu.Unlock()
	target.mu.Lock()
	history, jobs := len(target.history), len(target.jobs)
	target.mu.Unlock()
	if tasks != 0 || history != 0 || jobs != 0 || len(recording.models()) != 1 {
		t.Fatalf("strict rejection leaked admission: tasks=%d history=%d jobs=%d models=%v", tasks, history, jobs, recording.models())
	}
	resolver.setAvailable(true)
	receipt, err := m.Delegate(testAuthContext(), testProjectID, testWSPID, testChatID, d)
	if err != nil {
		t.Fatal(err)
	}
	waitNative(t, func() bool { task, _ := origin.Task(receipt.TaskID); return task.Status == "completed" })
	duplicate, err := m.Delegate(testAuthContext(), testProjectID, testWSPID, testChatID, d)
	if err != nil || duplicate != receipt {
		t.Fatalf("duplicate=%+v %v", duplicate, err)
	}
	d.StrictModel = false
	if _, err := m.Delegate(testAuthContext(), testProjectID, testWSPID, testChatID, d); !errors.Is(err, ErrDeliveryConflict) {
		t.Fatalf("strict policy change accepted as retry: %v", err)
	}
	models := recording.models()
	if len(models) != 2 || models[1] != "configured-ceo" {
		t.Fatalf("delegation model=%v", models)
	}
}

func TestStrictModelDelegationSynthesisKeepsPolicy(t *testing.T) {
	for _, available := range []bool{true, false} {
		t.Run(map[bool]string{true: "available", false: "unavailable"}[available], func(t *testing.T) {
			p := newDelegationJobProvider()
			m, resolver, recording := newStrictChatManager(t, p, true)
			defer func() { m.BeginDrain(); m.InterruptActiveTurns() }()
			origin := getTestChat(t, m)
			originTurn := nativeOrigin(t, origin)
			notify := false
			receipt, err := m.Delegate(testAuthContext(), testProjectID, testWSPID, testChatID, Delegation{EventID: "strict_job", OriginTurnID: originTurn, TargetChatID: "job_target", Prompt: "job request", StrictModel: true, NotifyOrigin: &notify})
			if err != nil {
				t.Fatal(err)
			}
			target, _ := m.Get("job_target")
			waitNative(t, func() bool { return !target.TurnInProgress() && countJobChildren(target, "running") == 2 })
			resolver.setAvailable(available)
			close(p.release[0])
			close(p.release[1])
			waitNative(t, func() bool { task, _ := origin.Task(receipt.TaskID); return task.Status != "running" })
			task, _ := origin.Task(receipt.TaskID)
			models := recording.models()
			if available {
				if task.Status != "completed" || len(models) != 4 || models[1] != "configured-ceo" || models[2] != "configured-ceo" || models[3] != "configured-ceo" {
					t.Fatalf("synthesis changed strict model: task=%+v models=%v", task, models)
				}
			} else {
				if task.Status != "failed" || !strings.Contains(task.Error, "strict model unavailable") || len(models) != 3 || p.synthesisCount() != 0 {
					t.Fatalf("unavailable synthesis inferred: task=%+v models=%v", task, models)
				}
			}
		})
	}
}

func TestStrictModelPreparedReplayRejectsChangedPolicy(t *testing.T) {
	for _, initialStrict := range []bool{true, false} {
		t.Run(map[bool]string{true: "strict", false: "legacy"}[initialStrict], func(t *testing.T) {
			p := newBlockingProvider()
			m, _, recording := newStrictChatManager(t, p, true)
			c := getTestChat(t, m)
			defer close(p.release)
			input := attachments.Prepared{ProjectID: testProjectID, APIKeyID: testAPIKeyID, Input: "prepared request", TurnID: "same_prepared_turn"}
			if err := c.StartPreparedTurnWithModelPolicy(testAuthContext(), input, initialStrict); err != nil {
				t.Fatal(err)
			}
			waitForCall(t, p, 1)
			if err := c.StartPreparedTurnWithModelPolicy(testAuthContext(), input, initialStrict); err != nil {
				t.Fatalf("same policy replay=%v", err)
			}
			if err := c.StartPreparedTurnWithModelPolicy(testAuthContext(), input, !initialStrict); !errors.Is(err, ErrModelPolicyConflict) {
				t.Fatalf("changed policy replay=%v", err)
			}
			if len(recording.models()) != 1 {
				t.Fatalf("replay called provider: %v", recording.models())
			}
		})
	}
}

func TestExecutionPolicyPreparedReplayRejectsModeChange(t *testing.T) {
	for _, native := range []bool{true, false} {
		t.Run(map[bool]string{true: "native", false: "legacy"}[native], func(t *testing.T) {
			p := newBlockingProvider()
			m, _, recording := newStrictChatManager(t, p, true)
			c := getTestChat(t, m)
			defer close(p.release)
			input := attachments.Prepared{ProjectID: testProjectID, APIKeyID: testAPIKeyID, Input: "prepared request", TurnID: "same_prepared_turn"}
			if err := c.StartPreparedTurnWithExecutionPolicy(testAuthContext(), input, true, native); err != nil {
				t.Fatal(err)
			}
			waitForCall(t, p, 1)
			if err := c.StartPreparedTurnWithExecutionPolicy(testAuthContext(), input, true, native); err != nil {
				t.Fatalf("same policy replay=%v", err)
			}
			if err := c.StartPreparedTurnWithExecutionPolicy(testAuthContext(), input, true, !native); !errors.Is(err, ErrExecutionPolicyConflict) {
				t.Fatalf("changed execution replay=%v", err)
			}
			if len(recording.models()) != 1 {
				t.Fatalf("replay called provider: %v", recording.models())
			}
		})
	}
}

func TestExecutionPolicyStartTurnPreservesStrictModel(t *testing.T) {
	for _, native := range []bool{false, true} {
		p := newOKProvider()
		m, _, recording := newStrictChatManager(t, p, true)
		c := getTestChat(t, m)
		if err := c.StartTurnWithExecutionPolicy(testAuthContext(), "strict request", true, native); err != nil {
			t.Fatal(err)
		}
		turnID := c.TurnID()
		waitNative(t, func() bool { return !c.TurnInProgress() })
		c.mu.Lock()
		storedNative, storedStrict := c.nativeTurns[turnID], c.strictTurns[turnID]
		c.mu.Unlock()
		models := recording.models()
		if storedNative != native || !storedStrict || len(models) != 1 || models[0] != "configured-ceo" {
			t.Fatalf("execution opt-in changed strict policy: native=%t strict=%t models=%v", storedNative, storedStrict, models)
		}
	}
}
