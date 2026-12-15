package imagegenerationformal

var fallbackInputs = []string{
	"pin", "legacy", "invalid", "terminal", "freeze", "settle", "expire", "loseKey", "lateFirst", "lateSecond",
	"unfinished", "notSubmitted", "certain", "ambiguous", "rejectedPrice", "unpricedSuccess", "pricedFailure", "pricedSuccess", "pricedZero",
}

type fallback struct {
	policy                     string
	attempts                   [2]string
	terminal, expired, keyLost bool
	frozen, late               uint8
	known                      bool
	amount                     int
}

func fallbackStep(s fallback, input string) (fallback, bool) {
	if s.policy == "" {
		switch input {
		case "pin", "legacy", "invalid":
			s.policy = input
		}
		return s, false
	}
	if s.expired {
		return s, false
	}
	switch input {
	case "expire":
		s.expired = true
	case "loseKey":
		s.keyLost = true
	case "terminal":
		s.terminal = true
	case "freeze":
		if s.policy == "pin" && s.terminal && !s.keyLost && s.frozen == 0 {
			var mask uint8
			for i, outcome := range s.attempts {
				switch outcome {
				case "certain":
					mask |= 1 << i
				case "pricedFailure", "pricedSuccess", "pricedZero", "notSubmitted":
				default:
					return s, false
				}
			}
			s.frozen = mask
		}
	case "lateFirst":
		s.late |= s.frozen & 1
	case "lateSecond":
		s.late |= s.frozen & 2
	case "settle":
		if s.frozen != 0 {
			s.known, s.amount = true, 0
			for i, outcome := range s.attempts {
				if s.frozen&(1<<i) != 0 || outcome == "notSubmitted" {
					continue
				}
				s.amount += supplierPrice(outcome, s.late&(1<<i) != 0)
			}
			return s, true
		}
	case "unfinished", "notSubmitted", "certain", "ambiguous", "rejectedPrice", "unpricedSuccess", "pricedFailure", "pricedSuccess", "pricedZero":
		if !s.terminal {
			for i, outcome := range s.attempts {
				if outcome == "" {
					s.attempts[i] = input
					break
				}
			}
		}
	}
	return s, false
}

func supplierPrice(outcome string, late bool) int {
	switch {
	case late:
		return 7
	case outcome == "pricedFailure":
		return 2
	case outcome == "pricedSuccess":
		return 3
	case outcome == "pricedZero":
		return 0
	default:
		return -1
	}
}

func checkFallback(before fallback, input string, after fallback, resolved bool) string {
	if before.policy != "" && before.policy != after.policy || after.policy == "pin" && before.policy == "" && input != "pin" {
		return "serverPinOnlyAtAcceptance"
	}
	if before.expired && after != before || before.terminal && (!after.terminal || before.attempts != after.attempts) {
		return "closedEvidence"
	}
	if before.frozen != 0 && before.frozen != after.frozen {
		return "immutableAbsorbedSet"
	}
	eligible := before.policy == "pin" && before.terminal && !before.expired && !before.keyLost
	var required uint8
	verified := 0
	for i, outcome := range before.attempts {
		switch outcome {
		case "certain":
			required |= 1 << i
		case "pricedFailure":
			verified += 2
		case "pricedSuccess":
			verified += 3
		case "notSubmitted", "pricedZero":
		default:
			eligible = false
		}
	}
	if before.frozen == 0 {
		if !eligible || input != "freeze" {
			required = 0
		}
		if after.frozen != required {
			return "exactEligibleFailures"
		}
	}
	expectedLate := before.late
	if !before.expired && input == "lateFirst" {
		expectedLate |= before.frozen & 1
	}
	if !before.expired && input == "lateSecond" {
		expectedLate |= before.frozen & 2
	}
	if after.late != expectedLate {
		return "lateSupplierEvidence"
	}
	if resolved != (input == "settle" && before.frozen != 0 && !before.expired) || after.known != (before.known || resolved) {
		return "freezeBeforeKnown"
	}
	if after.known && after.amount != verified || !after.known && after.amount != 0 {
		return "verifiedSumWithoutRetrocharge"
	}
	return ""
}
