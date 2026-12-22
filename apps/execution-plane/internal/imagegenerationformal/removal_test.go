package imagegenerationformal

import "testing"

func TestRemovalFixedPoints(t *testing.T) {
	t.Run("writer", func(t *testing.T) {
		got := explore(removal{}, removalInputs, removalStep, removalCheck)
		fixedPoint(t, got, 836, 22, 12)
	})
	t.Run("project", func(t *testing.T) {
		got := explore(removalProject{}, projectInputs, projectStep, projectCheck)
		fixedPoint(t, got, 466, 21, 12)
	})
	for _, tc := range []struct {
		name          string
		mask          uint8
		states, depth int
	}{
		{"historical", 0, 128, 9}, {"originalOnly", original, 304, 10},
		{"replacementOnly", replacement, 248, 10}, {"both", own, 608, 11},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := removalScope{covered: tc.mask, pending: foreign}
			got := explore(root, scopeInputs, scopeStep, scopeCheck)
			fixedPoint(t, got, tc.states, 17, tc.depth)
		})
	}
}

func removalTrace[S comparable](t *testing.T, got exploration[S], rule string) {
	t.Helper()
	if got.violation != rule || len(got.trace) == 0 {
		t.Fatalf("want %s, got %s: %v", rule, got.violation, got.trace)
	}
	t.Logf("%s: %v", rule, got.trace)
}

func TestRemovalWriterCounterexamples(t *testing.T) {
	for _, tc := range []struct{ fault, rule string }{
		{"linkAtIntent", "atomicPair"}, {"authorizeAfterCut", "admissionFence"}, {"dispatchTwice", "authorizedSinglePut"},
		{"timeoutAsReply", "replyNotObservation"}, {"prematureAbsence", "confirmedClosure"}, {"deleteOnly", "confirmedClosure"},
		{"replyAfterObservation", "confirmedClosure"}, {"dropBeforeCommit", "noPartialCommit"}, {"staleClaim", "reclaimToken"},
		{"overrunAsTTL", "noPartialCommit"}, {"reopen", "noRecreation"}, {"earlyClaim", "noEarlyClaim"},
		{"lateArrival", "confirmedClosure"},
	} {
		t.Run(tc.fault, func(t *testing.T) {
			mutant := func(s removal, input string) (removal, bool) {
				n, put := removalStep(s, input)
				switch {
				case tc.fault == "earlyClaim" && s.linked && input == "claim" && !s.expired && !s.parentGone:
					n.lease = 1
				case tc.fault == "linkAtIntent" && n.writer == reserved && !s.cut:
					n.linked = false
				case tc.fault == "authorizeAfterCut" && input == "authorize" && s.cut && s.writer == reserved:
					n.writer = unknown
				case tc.fault == "dispatchTwice" && input == "dispatch" && s.dispatched:
					put = true
				case tc.fault == "timeoutAsReply" && input == "timeout" && s.dispatched && s.writer == unknown:
					n.writer = terminal
				case tc.fault == "lateArrival" && input == "finishFirst" && s.observation == "deletedAbsent" && s.interrupted && s.present && s.lease == 1,
					tc.fault == "prematureAbsence" && input == "finishFirst" && s.observation == "deletedAbsent" && s.interrupted && s.dispatched && !s.arrived && s.lease == 1,
					tc.fault == "deleteOnly" && input == "finishFirst" && s.observation == "stillPresent" && s.snapshot == terminal && s.lease == 1,
					tc.fault == "replyAfterObservation" && input == "finishFirst" && s.observation == "deletedAbsent" && s.snapshot == unknown && s.writer == terminal && s.lease == 1,
					tc.fault == "dropBeforeCommit" && input == "rollback" && s.observation == "deletedAbsent" && s.snapshot == terminal,
					tc.fault == "staleClaim" && input == "finishFirst" && s.lease == 2 && s.writer == reserved,
					tc.fault == "overrunAsTTL" && input == "overrun" && s.cut && s.writer == unknown:
					n.writer, n.linked = closed, false
				case tc.fault == "reopen" && input == "compensate" && s.writer == closed:
					n.writer, n.linked = reserved, true
				}
				return n, put
			}
			removalTrace(t, explore(removal{}, removalInputs, mutant, removalCheck), tc.rule)
		})
	}
}

func TestRemovalProjectCounterexamples(t *testing.T) {
	for _, tc := range []struct{ fault, rule string }{
		{"doubleDebit", "oneCharge"}, {"leakDebit", "purgeRollback"}, {"waitForStorage", "independentPurge"},
		{"loseOutput", "preserveEachObligation"}, {"ignoreSecond", "allOwnObjects"}, {"crossBind", "sameProjectBind"},
		{"reserveAfterCut", "cutExcludesAdmissions"}, {"earlyBoundDelete", "preserveEachObligation"},
	} {
		t.Run(tc.fault, func(t *testing.T) {
			mutant := func(s removalProject, input string) (removalProject, bool) {
				n, debit := projectStep(s, input)
				switch {
				case tc.fault == "doubleDebit" && s.charges == 1 && s.cut && input == "cleanup":
					n.charges++
					debit = true
				case tc.fault == "leakDebit" && input == "rollbackCleanup" && s.cut && s.graph && s.generationDue:
					debit = true
				case tc.fault == "waitForStorage" && input == "cleanup" && debit && s.output == unknown:
					n.graph = true
				case tc.fault == "loseOutput" && input == "scheduler" && debit && !s.cut && s.output == unknown:
					n.output = closed
				case tc.fault == "ignoreSecond" && input == "complete" && s.cut && !s.graph && !s.stagingParent && s.stage == closed && s.output == unknown:
					n.completed = true
				case tc.fault == "crossBind" && input == "foreignBind" && s.stage == terminal && !s.cut:
					n.bound = true
				case tc.fault == "reserveAfterCut" && input == "stage" && s.cut && s.stage == unused:
					n.stage = reserved
				case tc.fault == "earlyBoundDelete" && input == "confirmStage" && s.bound && s.stageDue && !s.generationDue:
					n.stage = closed
				}
				return n, debit
			}
			removalTrace(t, explore(removalProject{}, projectInputs, mutant, projectCheck), tc.rule)
		})
	}
}

func TestRemovalScopeCounterexamples(t *testing.T) {
	for _, tc := range []struct{ fault, rule string }{
		{"inferFromEmpty", "positiveCoverage"}, {"retrofit", "noRetroclassification"}, {"ignoreSibling", "exactChildren"},
		{"missingChild", "exactChildren"}, {"globalWait", "exactChildren"}, {"mergeNames", "distinctIdentity"},
		{"staleCleanup", "scopedLease"}, {"trustRestore", "restoreIsolation"}, {"clearSibling", "onlyOwnConfirmation"},
	} {
		t.Run(tc.fault, func(t *testing.T) {
			root := removalScope{covered: own, pending: foreign}
			if tc.fault == "inferFromEmpty" || tc.fault == "retrofit" {
				root.covered = replacement
			}
			mutant := func(s removalScope, input string) (removalScope, bool) {
				n, _ := scopeStep(s, input)
				switch {
				case tc.fault == "inferFromEmpty" && input == "completeFirst" && s.attempt == 1 && !s.isolated && s.orphanGone && s.pending == 0:
					n.done |= original
				case tc.fault == "clearSibling" && input == "closeFirst" && s.pending&own == own:
					n.pending &^= replacement
				case tc.fault == "retrofit" && input == "reclaimLegacy":
					n.covered |= original
				case tc.fault == "ignoreSibling" && input == "completeCompany" && s.companyCut && !s.isolated && s.done == original && s.pending&replacement != 0,
					tc.fault == "missingChild" && input == "missingChild" && s.companyCut && s.done == own && !s.isolated,
					tc.fault == "trustRestore" && input == "completeCompany" && s.companyCut && s.done == own && s.isolated:
					n.companyDone = true
				case tc.fault == "globalWait" && input == "completeCompany" && s.pending&foreign != 0:
					n.companyDone = s.companyDone
				case tc.fault == "mergeNames" && input == "recreate" && !s.recreated && n.recreated && s.pending&original != 0:
					n.pending |= replacement
				case tc.fault == "staleCleanup" && input == "completeFirst" && s.attempt == 2 && !s.isolated && s.pending&original == 0:
					n.done |= original
				}
				return n, n.companyDone
			}
			removalTrace(t, explore(root, scopeInputs, mutant, scopeCheck), tc.rule)
		})
	}
}
