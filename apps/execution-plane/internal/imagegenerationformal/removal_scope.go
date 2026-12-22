package imagegenerationformal

const (
	original uint8 = 1 << iota
	replacement
	foreign
	own = original | replacement
)

type removalScope struct {
	covered, pending, done                       uint8
	firstCut, recreated, companyCut, companyDone bool
	orphanGone, isolated, released               bool
	attempt                                      uint8
}

var scopeInputs = []string{
	"reserveFirst", "cutFirst", "recreate", "reserveNew", "cutCompany", "closeFirst", "closeNew", "closeForeign", "reclaimLegacy",
	"claimFirst", "replaceLease", "completeFirst", "completeRetry", "completeNew", "completeCompany", "missingChild", "restoreWithoutContinuity",
}

func scopeStep(s removalScope, input string) (removalScope, bool) {
	switch input {
	case "reserveFirst":
		if !s.firstCut && !s.isolated && s.covered&original != 0 {
			s.pending |= original
		}
	case "cutFirst":
		s.firstCut = true
	case "recreate":
		if s.firstCut && !s.companyCut && !s.isolated {
			s.recreated = true
		}
	case "reserveNew":
		if s.recreated && !s.companyCut && !s.isolated && s.covered&replacement != 0 {
			s.pending |= replacement
		}
	case "cutCompany":
		if s.recreated {
			s.companyCut = true
		}
	case "closeFirst":
		s.pending &^= original
	case "closeNew":
		s.pending &^= replacement
	case "closeForeign":
		s.pending &^= foreign
	case "reclaimLegacy":
		s.orphanGone = true
	case "restoreWithoutContinuity":
		s.isolated = true
	case "claimFirst", "replaceLease":
		if s.firstCut && s.done&original == 0 && ((input == "claimFirst" && s.attempt == 0) || (input == "replaceLease" && s.attempt == 1)) {
			s.attempt++
			s.released = false
		}
	case "expireCleanup":
		if s.attempt != 0 {
			s.released = true
		}
	case "completeFirst", "completeRetry":
		if (input == "completeFirst" && s.attempt == 1) || (input == "completeRetry" && s.attempt == 2) {
			if s.released {
				break
			}
			s.released = true
			if s.clear(original) {
				s.done |= original
			}
		}
	case "completeNew":
		if s.companyCut && s.clear(replacement) {
			s.done |= replacement
		}
	case "completeCompany", "missingChild":
		if s.companyCut && input != "missingChild" && s.done == own && s.clear(own) {
			s.companyDone = true
		}
	}
	return s, s.companyDone
}

func (s removalScope) clear(ids uint8) bool {
	return !s.isolated && s.covered&ids == ids && s.pending&ids == 0
}

func scopeCheck(s removalScope, input string, n removalScope, reported bool) string {
	if input == "expireCleanup" && s.attempt != 0 && !n.released {
		return "scopedLease"
	}
	if n.covered != s.covered || (input == "reclaimLegacy" && n.pending != s.pending) {
		return "noRetroclassification"
	}
	if s.isolated && (n.done != s.done || n.companyDone != s.companyDone || n.pending&^s.pending != 0 || s.recreated != n.recreated) {
		return "restoreIsolation"
	}
	if input == "recreate" && (n.pending != s.pending || n.done != s.done || !s.recreated && n.done&replacement != 0) {
		return "distinctIdentity"
	}
	for _, object := range []struct {
		id    uint8
		close string
	}{{original, "closeFirst"}, {replacement, "closeNew"}, {foreign, "closeForeign"}} {
		if s.pending&object.id != 0 && (n.pending&object.id == 0) != (input == object.close) {
			return "onlyOwnConfirmation"
		}
	}
	if n.done&^n.covered != 0 || n.done&n.pending != 0 {
		return "positiveCoverage"
	}
	for _, id := range []uint8{original, replacement} {
		current := s.firstCut && !s.released && ((input == "completeFirst" && s.attempt == 1) || (input == "completeRetry" && s.attempt == 2))
		if id == replacement {
			current = s.recreated && s.companyCut && input == "completeNew"
		}
		expect := s.done&id != 0 || (current && !s.isolated && s.covered&id != 0 && s.pending&id == 0)
		if (n.done&id != 0) != expect {
			return "scopedLease"
		}
	}
	ready := input == "completeCompany" && s.companyCut && !s.isolated && s.done&original != 0 && s.done&replacement != 0 && s.covered == own && s.pending&own == 0
	if reported != n.companyDone || n.companyDone != (s.companyDone || ready) {
		return "exactChildren"
	}
	return ""
}
