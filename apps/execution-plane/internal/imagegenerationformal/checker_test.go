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
	fixedPoint(t, explore(fallback{}, fallbackInputs, fallbackStep, checkFallback), 2346, 21, 10)
}

func TestWebhookFixedPoint(t *testing.T) {
	fixedPoint(t, explore(webhook{}, webhookInputs, webhookStep, checkWebhook), 62, 19, 6)
}

func TestFallbackCounterexamples(t *testing.T) {
	for _, rule := range []string{
		"serverPinOnlyAtAcceptance", "exactEligibleFailures", "freezeBeforeKnown", "immutableAbsorbedSet",
		"verifiedSumWithoutRetrocharge", "guardedReads", "noExpiredEffects", "purgeDeletesGraph",
		"noChargeFromUnknown", "accountedOnce", "purgeFrozenCharge", "frozenFinancialFacts",
		"immutableDeadline", "unknownBookkeeping", "closedEvidence", "lateSupplierEvidence", "liveDebitDelta",
	} {
		t.Run(rule, func(t *testing.T) {
			mutant := func(s fallback, input string) (fallback, fallbackEffects) {
				next, out := fallbackStep(s, input)
				switch {
				case rule == "serverPinOnlyAtAcceptance" && s.policy == "legacy" && input == "pin":
					next.policy = "pin"
				case rule == "exactEligibleFailures" && input == "freeze" && s.terminal && s.attempts == [2]string{"certain", "rejectedPrice"}:
					next.frozen = 3
				case rule == "freezeBeforeKnown" && input == "settle" && s.terminal && s.frozen == 0:
					next.known, out.resolved = true, true
				case rule == "immutableAbsorbedSet" && s.late != 0 && input == "freeze":
					next.frozen = 0
				case rule == "verifiedSumWithoutRetrocharge" && out.resolved && s.late != 0 && !s.expired:
					next.amount += 7
				case rule == "guardedReads" && s.expired && input == "purge" && s.frozen != 0:
					out.rawRead = true
				case rule == "noExpiredEffects" && s.expired && input == "freeze" && s.frozen == 0 && s.attempts == [2]string{"certain", "pricedSuccess"} && s.terminal && s.policy == "pin":
					next.frozen = 1
				case rule == "purgeDeletesGraph" && s.expired && input == "purge" && !s.purged:
					next = s
				case rule == "unknownBookkeeping" && input == "ambiguous" && next.unresolved && !s.expired:
					next.unresolved = false
				case rule == "noChargeFromUnknown" && out.unknownHold:
					out.resolved, out.debit = true, 3
				case rule == "accountedOnce" && s.expired && input == "purge" && s.amount > 0:
					out.debit = s.amount
				case rule == "purgeFrozenCharge" && s.expired && out.resolved && s.late != 0:
					out.debit += 7
				case rule == "frozenFinancialFacts" && input == "lateFirst" && s.frozen != 0 && !s.expired:
					next.frozenAmount++
				case rule == "closedEvidence" && input == "expire" && !s.expired && s.frozen != 0:
					next.frozen = 0
				case rule == "lateSupplierEvidence" && input == "lateFirst" && s.frozen == 1 && !s.expired:
					next.late = 0
				case rule == "liveDebitDelta" && input == "settle" && !s.expired && s.amount > 0:
					out.debit = s.amount
				case rule == "immutableDeadline" && s.policy == "pin" && input == "expire" && !s.expired:
					next.expired = false
				}
				return next, out
			}
			got := explore(fallback{}, fallbackInputs, mutant, checkFallback)
			if got.violation != rule || len(got.trace) == 0 {
				t.Fatalf("unexpected counterexample: %+v", got)
			}
		})
	}
}

func TestWebhookCounterexamples(t *testing.T) {
	for _, rule := range []string{"authenticateFirst", "safeIgnore", "noUndurableSuccess", "commitBeforeDispatch", "liveDuplicateIsInert", "exclusiveLeaseAndReclaim", "oneTerminalWinner", "mismatchedPollIsInert", "immutableDeadline", "expiredAfterCommit", "noExpiredEffects", "boundedActiveRecovery"} {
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
				case rule == "mismatchedPollIsInert" && input == "mismatchedPoll":
					return webhookStep(s, "poll")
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
