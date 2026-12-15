package imagegenerationformal

var fallbackInputs = []string{
	"pin", "legacy", "invalid", "terminal", "freeze", "settle", "expire", "purge", "read", "loseKey", "lateFirst", "lateSecond",
	"unfinished", "notSubmitted", "certain", "ambiguous", "rejectedPrice", "unpricedSuccess", "pricedFailure", "pricedSuccess", "pricedZero",
}

type fallback struct {
	policy                     string
	attempts                   [2]string
	terminal, expired, keyLost bool
	frozen, late               uint8
	known                      bool
	amount, frozenAmount       int
	purged, unresolved         bool
}

type fallbackEffects struct {
	resolved, read, rawRead, unknownHold bool
	debit                                int
}

func fallbackStep(s fallback, input string) (fallback, fallbackEffects) {
	var out fallbackEffects
	if s.expired {
		if input != "purge" || s.purged {
			return s, out
		}
		if s.frozen != 0 && !s.known {
			out.resolved, out.debit = true, s.frozenAmount
		} else if s.frozen == 0 {
			out.unknownHold = s.unresolved
		}
		return fallback{expired: true, purged: true}, out
	}
	if s.policy == "" {
		switch input {
		case "pin", "legacy", "invalid":
			s.policy, s.unresolved = input, true
		}
		return s, out
	}
	switch input {
	case "read":
		out.read = !s.keyLost
	case "expire":
		s.expired = true
	case "loseKey":
		s.keyLost = true
	case "terminal":
		s.terminal = true
	case "freeze":
		if s.policy == "pin" && s.terminal && !s.keyLost && s.frozen == 0 {
			var mask uint8
			total := 0
			for i, outcome := range s.attempts {
				switch outcome {
				case "certain":
					mask |= 1 << i
				case "pricedFailure", "pricedSuccess", "pricedZero":
					total += supplierPrice(outcome, false)
				case "notSubmitted":
				default:
					return s, out
				}
			}
			if mask != 0 {
				s.frozen, s.frozenAmount, s.unresolved = mask, total, false
			}
		}
	case "lateFirst":
		s.late |= s.frozen & 1
	case "lateSecond":
		s.late |= s.frozen & 2
	case "settle":
		if s.frozen != 0 {
			out.resolved = true
			if !s.known {
				s.known, s.amount = true, s.frozenAmount
				out.debit = s.amount
			}
		}
	case "unfinished", "notSubmitted", "certain", "ambiguous", "rejectedPrice", "unpricedSuccess", "pricedFailure", "pricedSuccess", "pricedZero":
		if !s.terminal {
			for i, outcome := range s.attempts {
				if outcome == "" {
					s.attempts[i] = input
					s.unresolved = unresolvedMedia(s)
					break
				}
			}
		}
	}
	return s, out
}

func unresolvedMedia(s fallback) bool {
	priced := false
	for _, outcome := range s.attempts {
		switch outcome {
		case "pricedZero", "pricedFailure", "pricedSuccess":
			priced = true
		case "certain", "rejectedPrice", "ambiguous", "unpricedSuccess":
			return true
		}
	}
	return !priced || s.policy == "invalid"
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

func checkFallback(before fallback, input string, after fallback, out fallbackEffects) string {
	if out.rawRead || out.read != (input == "read" && before.policy != "" && !before.expired && !before.keyLost) {
		return "guardedReads"
	}
	if before.expired {
		if input != "purge" || before.purged {
			if after != before || out != (fallbackEffects{}) {
				return "noExpiredEffects"
			}
			return ""
		}
		if after != (fallback{expired: true, purged: true}) {
			return "purgeDeletesGraph"
		}
		if before.frozen == 0 {
			if out.resolved || out.debit != 0 || out.unknownHold != before.unresolved {
				return "noChargeFromUnknown"
			}
		} else if before.known {
			if out != (fallbackEffects{}) {
				return "accountedOnce"
			}
		} else if !out.resolved || out.debit != before.frozenAmount || out.unknownHold {
			return "purgeFrozenCharge"
		}
		return ""
	}
	if after.purged || after.expired != (input == "expire" && before.policy != "") || out.unknownHold {
		return "immutableDeadline"
	}
	if after.expired {
		expected := before
		expected.expired = true
		if after != expected {
			return "closedEvidence"
		}
	}
	if before.policy != "" && before.policy != after.policy || after.policy == "pin" && before.policy == "" && input != "pin" {
		return "serverPinOnlyAtAcceptance"
	}
	if before.terminal && (!after.terminal || before.attempts != after.attempts) {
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
	if after.frozen != 0 && after.frozenAmount != verified || after.frozen == 0 && after.frozenAmount != 0 {
		return "frozenFinancialFacts"
	}
	if after.unresolved != (after.policy != "" && after.frozen == 0 && unresolvedMedia(after)) {
		return "unknownBookkeeping"
	}
	expectedLate := before.late
	if input == "lateFirst" {
		expectedLate |= before.frozen & 1
	}
	if input == "lateSecond" {
		expectedLate |= before.frozen & 2
	}
	if after.late != expectedLate {
		return "lateSupplierEvidence"
	}
	if out.resolved != (input == "settle" && before.frozen != 0) || after.known != (before.known || out.resolved) {
		return "freezeBeforeKnown"
	}
	if after.known && after.amount != verified || !after.known && after.amount != 0 {
		return "verifiedSumWithoutRetrocharge"
	}
	if out.debit != after.amount-before.amount {
		return "liveDebitDelta"
	}
	return ""
}
