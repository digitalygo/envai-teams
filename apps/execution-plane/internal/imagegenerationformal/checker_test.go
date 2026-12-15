package imagegenerationformal

import "testing"

func fixedPoint[S comparable](t *testing.T, got exploration[S], states, inputs, depth int) {
	t.Helper()
	t.Logf("states=%d edges=%d stutters=%d maxDepth=%d", got.states, got.edges, got.stutters, got.depth)
	if got.violation != "" {
		t.Fatalf("%s: %v: %+v -> %+v", got.violation, got.trace, got.before, got.after)
	}
	if got.states != states || got.edges != states*inputs || got.depth != depth {
		t.Fatal("unexpected reachable graph")
	}
}

func TestFallbackFixedPoint(t *testing.T) {
	fixedPoint(t, explore(fallback{}, fallbackInputs, fallbackStep, checkFallback), 2345, 19, 10)
}

func TestWebhookFixedPoint(t *testing.T) {
	fixedPoint(t, explore(webhook{}, webhookInputs, webhookStep, checkWebhook), 62, 18, 6)
}

func TestFallbackCounterexamples(t *testing.T) {
	for _, rule := range []string{"serverPinOnlyAtAcceptance", "exactEligibleFailures", "freezeBeforeKnown", "immutableAbsorbedSet", "verifiedSumWithoutRetrocharge"} {
		t.Run(rule, func(t *testing.T) {
			mutant := func(s fallback, input string) (fallback, bool) {
				next, known := fallbackStep(s, input)
				switch {
				case rule == "serverPinOnlyAtAcceptance" && s.policy == "legacy" && input == "pin":
					next.policy = "pin"
				case rule == "exactEligibleFailures" && input == "freeze" && s.terminal && s.attempts == [2]string{"certain", "rejectedPrice"}:
					next.frozen = 3
				case rule == "freezeBeforeKnown" && input == "settle" && s.terminal && s.frozen == 0:
					next.known, known = true, true
				case rule == "immutableAbsorbedSet" && s.late != 0 && input == "freeze":
					next.frozen = 0
				case rule == "verifiedSumWithoutRetrocharge" && known && s.late != 0:
					next.amount += 7
				}
				return next, known
			}
			got := explore(fallback{}, fallbackInputs, mutant, checkFallback)
			if got.violation != rule || len(got.trace) == 0 {
				t.Fatalf("unexpected counterexample: %+v", got)
			}
		})
	}
}

func TestWebhookCounterexamples(t *testing.T) {
	for _, rule := range []string{"authenticateFirst", "safeIgnore", "noUndurableSuccess", "commitBeforeDispatch", "liveDuplicateIsInert", "exclusiveLeaseAndReclaim", "oneTerminalWinner", "immutableDeadline", "expiredAfterCommit", "noExpiredEffects", "boundedActiveRecovery"} {
		t.Run(rule, func(t *testing.T) {
			mutant := func(s webhook, input string) (webhook, effects) {
				next, out := webhookStep(s, input)
				switch {
				case rule == "authenticateFirst" && input == "unauthenticated", rule == "noUndurableSuccess" && input == "noQueue":
					out.reply = "ok"
				case rule == "safeIgnore" && input == "unmatched", rule == "liveDuplicateIsInert" && input == "callback" && s.event == "processing":
					next.event = "failed"
				case rule == "commitBeforeDispatch" && input == "callback" && next.pending:
					out.dispatched = true
				case rule == "exclusiveLeaseAndReclaim" && input == "claim" && s.event == "processing":
					out.claimed = true
				case rule == "oneTerminalWinner" && input == "poll" && s.winner == "worker":
					next.finalizations++
				case rule == "immutableDeadline" && s.pending && input == "expire":
					next.expired = false
				case rule == "expiredAfterCommit" && s.pending && s.expired && input == "dispatch":
					out.dispatched, next.job = true, true
				case rule == "noExpiredEffects" && input == "recover" && s.expired, rule == "boundedActiveRecovery" && input == "batchFull" && s.event == "failed":
					out.dispatched, next.job = true, true
				}
				return next, out
			}
			got := explore(webhook{}, webhookInputs, mutant, checkWebhook)
			if got.violation != rule || len(got.trace) == 0 {
				t.Fatalf("unexpected counterexample: %+v", got)
			}
		})
	}
}
