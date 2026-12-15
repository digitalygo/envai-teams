package imagegenerationformal

import "testing"

func TestChargeFixedPoint(t *testing.T) {
	fixedPoint(t, explore(charge{}, chargeInputs, chargeStep, checkCharge), 6659, 20, 12)
}

func TestChargeCounterexamples(t *testing.T) {
	for _, tc := range []struct{ fault, rule string }{
		{"preferPoll", "resolveBeforeFreeze"},
		{"preferCallback", "resolveBeforeFreeze"},
		{"currencyParity", "resolveBeforeFreeze"},
		{"doubleConcordance", "resolveBeforeFreeze"},
		{"absorbUnreadableQuote", "resolveBeforeFreeze"},
		{"rejectIndependent", "resolveBeforeFreeze"},
		{"blockDuplicate", "liveChargeIntegrity"},
		{"blockUnrelated", "liveChargeIntegrity"},
		{"reopen", "liveChargeIntegrity"},
		{"postTwice", "liveChargeIntegrity"},
		{"lateFreeze", "closedAtExpiry"},
		{"recoverAtCleanup", "deleteWithoutRecovery"},
		{"maskDebit", "retainUnknownHold"},
		{"releaseUnknown", "retainUnknownHold"},
		{"changeCurrency", "exactAttestedDebit"},
		{"reprice", "exactAttestedDebit"},
		{"loseZero", "exactAttestedDebit"},
		{"leakPurgeDebit", "atomicRollback"},
		{"loseCleanupGraph", "atomicRollback"},
		{"repeatAtCleanup", "noRepost"},
		{"repeatAfterDeletion", "inertReplay"},
	} {
		t.Run(tc.fault, func(t *testing.T) {
			mutant := func(s charge, input string) (charge, posting) {
				next, out := chargeStep(s, input)
				resolving := out.recoverEvidence
				switch {
				case tc.fault == "preferPoll" && resolving && s.facts == callbackZero|pollTwo:
					next.frozen = price{2, "USD"}
				case tc.fault == "preferCallback" && resolving && s.facts == callbackZero|pollTwo:
					next.frozen = price{0, "USD"}
				case tc.fault == "currencyParity" && resolving && s.kind == "ordinaryEUR" && s.facts == callbackTwo:
					next.frozen = price{2, "EUR"}
				case tc.fault == "doubleConcordance" && resolving && s.facts == callbackTwo|pollTwo:
					next.frozen.units *= 2
				case tc.fault == "absorbUnreadableQuote" && resolving && s.kind == "fallback" && s.facts == opaqueCallback|provisional:
					next.absorbed = true
				case tc.fault == "rejectIndependent" && resolving && s.facts == opaqueCallback|pollTwo:
					next.frozen = price{}
				case tc.fault == "blockDuplicate" && input == "callback2" && s.facts == callbackTwo && !s.expired,
					tc.fault == "blockUnrelated" && input == "unrelated" && s.facts == pollTwo && !s.expired:
					next.facts |= rejected
				case tc.fault == "reopen" && input == "freeze" && !s.expired && s.frozen.currency != "" && s.facts&rejected != 0:
					next.frozen = price{}
				case tc.fault == "postTwice" && input == "post" && !s.expired && s.posted:
					out.debit = s.frozen
				case tc.fault == "lateFreeze" && input == "freeze" && s.expired && s.facts == pollTwo:
					out.recoverEvidence = true
				case tc.fault == "recoverAtCleanup" && input == "cleanup" && s.expired && !s.deleted:
					out.recoverEvidence = true
				case tc.fault == "maskDebit" && input == "purge" && s.kind == "legacyMask":
					out.debit = price{3, "EUR"}
				case tc.fault == "releaseUnknown" && input == "cleanup" && out.unknown:
					out.release = true
				case tc.fault == "changeCurrency" && input == "cleanup" && out.debit.currency == "USD":
					out.debit.currency = "EUR"
				case tc.fault == "reprice" && input == "purge" && out.release && s.facts == callbackTwo|pollZero:
					out.debit.units++
				case tc.fault == "loseZero" && input == "purge" && out.debit == (price{0, "USD"}):
					out = posting{unknown: true}
				case tc.fault == "leakPurgeDebit" && input == "rollbackPurge" && s.expired && s.frozen.units > 0:
					out.debit = s.frozen
				case tc.fault == "loseCleanupGraph" && input == "rollbackCleanup" && s.expired && !s.deleted:
					next.deleted = true
				case tc.fault == "repeatAtCleanup" && input == "cleanup" && s.expired && s.posted:
					out.debit = s.frozen
				case tc.fault == "repeatAfterDeletion" && input == "purge" && s.deleted:
					out.release = true
				}
				return next, out
			}
			got := explore(charge{}, chargeInputs, mutant, checkCharge)
			if got.violation != tc.rule || len(got.trace) == 0 {
				t.Fatalf("unexpected counterexample: %+v", got)
			}
			t.Logf("%s: %v", got.violation, got.trace)
		})
	}
}
