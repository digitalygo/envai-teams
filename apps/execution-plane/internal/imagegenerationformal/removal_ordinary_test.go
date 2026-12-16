package imagegenerationformal

import "testing"

func TestRemovalOrdinaryFixedPoints(t *testing.T) {
	t.Run("ordinary", func(t *testing.T) {
		fixedPoint(t, explore(ordinaryRemoval{}, ordinaryInputs, ordinaryStep, ordinaryCheck), 270, 20, 10)
	})
	t.Run("ordinaryS3", func(t *testing.T) {
		fixedPoint(t, explore(removal{ordinaryS3: true}, ordinaryS3Inputs, removalStep, removalCheck), 1310, 23, 13)
	})
	t.Run("coveredExpiry", func(t *testing.T) {
		fixedPoint(t, explore(removal{}, append(removalInputs, "expireLease"), removalStep, removalCheck), 1460, 23, 13)
	})
	t.Run("cleanupExpiry", func(t *testing.T) {
		root := removalScope{covered: own, pending: foreign}
		fixedPoint(t, explore(root, append(scopeInputs, "expireCleanup"), scopeStep, scopeCheck), 608, 18, 11)
	})
}

func TestRemovalExpiredCleanupCounterexample(t *testing.T) {
	mutant := func(s removalScope, input string) (removalScope, bool) {
		n, reported := scopeStep(s, input)
		if input == "completeFirst" && s.released && s.attempt == 1 && s.clear(original) {
			n.done |= original
		}
		return n, reported
	}
	root := removalScope{covered: own, pending: foreign}
	removalTrace(t, explore(root, append(scopeInputs, "expireCleanup"), mutant, scopeCheck), "scopedLease")
}

func TestRemovalOrdinaryCounterexamples(t *testing.T) {
	for _, tc := range []struct{ fault, rule string }{
		{"waitForChild", "oneCharge"}, {"waitForStorage", "oneCharge"}, {"leakDebit", "purgeRollback"},
		{"loseJournal", "preserveEachObligation"}, {"waitForTenantProof", "preserveEachObligation"},
		{"enrollAtCut", "noOrdinaryEnrollment"}, {"inferFromForeign", "noOrdinaryEnrollment"},
		{"emptyAfterOverrun", "noOrdinaryCompletion"}, {"trustOldChild", "noOrdinaryCompletion"},
		{"skipMissingChild", "ownPendingReason"}, {"ignoreOwnChild", "ownPendingReason"},
		{"globalWait", "independentForeignReclaim"}, {"restoreAccess", "ordinaryCut"}, {"earlyExpiry", "immutableDeadline"},
	} {
		t.Run(tc.fault, func(t *testing.T) {
			mutant := func(s ordinaryRemoval, input string) (ordinaryRemoval, ordinaryEffect) {
				n, effect := ordinaryStep(s, input)
				switch {
				case tc.fault == "waitForChild" && input == "cleanup" && effect.debit && !s.workspaceDone,
					tc.fault == "waitForStorage" && input == "cleanup" && effect.debit && s.workspaceDone && s.output == unknown:
					return s, ordinaryEffect{}
				case tc.fault == "leakDebit" && input == "rollbackCleanup" && s.cut && s.graph && s.generationDue:
					effect.debit = true
				case tc.fault == "loseJournal" && input == "scheduler" && effect.debit && !s.cut && s.output == unknown:
					n.output = closed
				case tc.fault == "waitForTenantProof" && input == "confirmOutput" && s.output == terminal && !s.graph && s.overrun:
					n.output = terminal
				case tc.fault == "enrollAtCut" && input == "cut" && s.output == terminal:
					n.linked = true
				case tc.fault == "inferFromForeign" && input == "confirmForeign":
					n.covered = true
				case tc.fault == "emptyAfterOverrun" && input == "attemptProject" && effect.pending == "unconfirmed" && s.output == closed && s.foreignGone && s.overrun:
					n.completed = true
				case tc.fault == "trustOldChild" && input == "oldCompletedChild" && effect.pending == "unconfirmed":
					n.companyDone = true
				case tc.fault == "skipMissingChild" && input == "missingChild" && s.companyCut && s.workspaceDone,
					tc.fault == "ignoreOwnChild" && input == "completeCompany" && s.companyCut && s.overrun && s.output == closed:
					effect.pending = "unconfirmed"
				case tc.fault == "globalWait" && input == "confirmForeign" && s.output == unknown:
					n.foreignGone = false
				case tc.fault == "restoreAccess" && input == "overrun" && s.cut:
					n.cut = false
				case tc.fault == "earlyExpiry" && input == "cut" && s.graph:
					n.generationDue = true
				}
				return n, effect
			}
			removalTrace(t, explore(ordinaryRemoval{}, ordinaryInputs, mutant, ordinaryCheck), tc.rule)
		})
	}
}

func TestRemovalOrdinaryS3Counterexamples(t *testing.T) {
	for _, tc := range []struct{ fault, rule string }{
		{"implicitLink", "atomicPair"}, {"skipAuthority", "durableSendAuthority"}, {"duplicate", "authorizedSinglePut"},
		{"nested", "authorizedSinglePut"}, {"timeoutAsTerminal", "replyNotObservation"}, {"expired", "reclaimToken"},
		{"forgetUnknown", "confirmedClosure"}, {"deleteUnknown", "confirmedClosure"}, {"absenceUnknown", "confirmedClosure"}, {"changedSnapshot", "confirmedClosure"},
		{"absenceReserved", "confirmedClosure"}, {"absenceTerminal", "confirmedClosure"},
		{"requireLink", "confirmedClosure"}, {"stale", "reclaimToken"}, {"lostSuccess", "recordSuccess"}, {"stuckLease", "releaseForRetry"},
	} {
		t.Run(tc.fault, func(t *testing.T) {
			mutant := func(s removal, input string) (removal, bool) {
				n, put := removalStep(s, input)
				switch {
				case tc.fault == "implicitLink" && n.writer == unknown:
					n.linked = true
				case tc.fault == "skipAuthority" && input == "authorize":
					n = s
				case tc.fault == "duplicate" && s.dispatched && input == "dispatch",
					tc.fault == "nested" && input == "nestedPut" && s.writer == reserved:
					put = true
				case tc.fault == "timeoutAsTerminal" && input == "timeout" && s.writer == unknown && s.dispatched:
					n.writer = terminal
				case tc.fault == "expired" && input == "finishFirst" && s.lease == 1 && s.released && s.observation == "deleted",
					tc.fault == "stale" && input == "finishFirst" && s.lease == 2 && s.writer == terminal:
					n.writer = closed
				case tc.fault == "forgetUnknown" && s.writer == unknown && s.dispatched && input == "compensate":
					n.writer = unused
				case tc.fault == "lostSuccess" && input == "reply":
					n = s
				case tc.fault == "stuckLease" && input == "finishFirst" && s.lease == 1 && s.writer == unknown && !s.released:
					n = s
				case tc.fault == "requireLink" && s.writer == terminal && n.writer == closed:
					n.writer = terminal
				case input == "finishFirst" && s.lease == 1 && !s.released && s.snapshot == s.writer && s.observation == "absent":
					if (tc.fault == "absenceReserved" && s.writer == reserved) || (tc.fault == "absenceTerminal" && s.writer == terminal) {
						n.writer = closed
					}
				case input == "finishSecond" && s.lease == 2 && !s.released && s.snapshot == unknown:
					if (tc.fault == "deleteUnknown" && s.interrupted && s.dispatched && s.observation == "deleted") ||
						(tc.fault == "absenceUnknown" && s.interrupted && s.arrived && s.observation == "absent") ||
						(tc.fault == "changedSnapshot" && s.writer == terminal && s.observation == "deleted") {
						n.writer = closed
					}
				}
				return n, put
			}
			removalTrace(t, explore(removal{ordinaryS3: true}, ordinaryS3Inputs, mutant, removalCheck), tc.rule)
		})
	}
}
