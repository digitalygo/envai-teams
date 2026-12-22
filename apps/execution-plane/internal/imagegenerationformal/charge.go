package imagegenerationformal

var chargeInputs = []string{
	"ordinary", "fallback", "ordinaryEUR", "legacyMask",
	"callback0", "callback2", "poll0", "poll2", "opaqueCallback", "opaquePoll", "rejected", "unrelated", "quote",
	"freeze", "post", "expire", "purge", "cleanup", "rollbackPurge", "rollbackCleanup",
}

type price struct {
	units    int
	currency string
}

type evidence uint8

const (
	callbackZero evidence = 1 << iota
	callbackTwo
	pollZero
	pollTwo
	opaqueCallback
	opaquePoll
	rejected
	provisional
)

var observations = map[string]evidence{
	"callback0": callbackZero, "callback2": callbackTwo, "poll0": pollZero, "poll2": pollTwo,
	"opaqueCallback": opaqueCallback, "opaquePoll": opaquePoll, "rejected": rejected, "quote": provisional,
}

type charge struct {
	kind                               string
	facts                              evidence
	frozen                             price
	absorbed, posted, expired, deleted bool
}

type posting struct {
	debit                             price
	release, unknown, recoverEvidence bool
}

func (s charge) resolve() (price, bool) {
	f := s.facts
	if f&rejected != 0 || f&opaqueCallback != 0 && f&(pollZero|pollTwo) == 0 || f&opaquePoll != 0 && f&(callbackZero|callbackTwo) == 0 {
		return price{}, false
	}
	var p price
	if s.kind == "ordinaryEUR" {
		p = price{2, "EUR"}
	}
	for _, source := range []evidence{callbackZero, callbackTwo, pollZero, pollTwo} {
		if f&source == 0 {
			continue
		}
		candidate := price{0, "USD"}
		if source == callbackTwo || source == pollTwo {
			candidate.units = 2
		}
		if p.currency != "" && candidate != p {
			return price{}, false
		}
		p = candidate
	}
	if s.kind == "fallback" {
		if p.currency == "" {
			return price{3, "USD"}, true
		}
		p.units += 3
	}
	return p, false
}

func chargeStep(s charge, input string) (charge, posting) {
	var out posting
	if s.deleted {
		return s, out
	}
	if s.kind == "" {
		switch input {
		case "ordinary", "ordinaryEUR", "fallback", "legacyMask":
			s.kind = input
			s.expired = input == "legacyMask"
		}
		return s, out
	}
	if s.expired {
		switch input {
		case "purge", "cleanup", "rollbackPurge", "rollbackCleanup":
			if !s.posted {
				if s.frozen.currency != "" {
					out.debit, out.release = s.frozen, true
				} else {
					out.unknown = true
				}
			}
			if input == "rollbackPurge" || input == "rollbackCleanup" {
				return s, posting{}
			}
			return charge{expired: true, deleted: true}, out
		}
		return s, out
	}
	switch input {
	case "expire":
		s.expired = true
	case "freeze":
		if s.frozen.currency == "" {
			out.recoverEvidence = true
			s.frozen, s.absorbed = s.resolve()
		}
	case "post":
		if !s.posted && s.frozen.currency != "" {
			s.posted = true
			out.debit, out.release = s.frozen, true
		}
	default:
		s.facts |= observations[input]
	}
	return s, out
}

func expectedCharge(s charge) (price, bool) {
	callback, poll := s.facts&(callbackZero|callbackTwo), s.facts&(pollZero|pollTwo)
	if s.facts&rejected != 0 || callback == 0 && s.facts&opaquePoll != 0 || poll == 0 && s.facts&opaqueCallback != 0 {
		return price{}, false
	}
	zero := s.facts&(callbackZero|pollZero) != 0
	two := s.facts&(callbackTwo|pollTwo) != 0
	switch {
	case zero && two, s.kind == "ordinaryEUR" && (zero || two):
		return price{}, false
	case s.kind == "ordinaryEUR":
		return price{2, "EUR"}, false
	case s.kind == "fallback" && two:
		return price{5, "USD"}, false
	case s.kind == "fallback" && zero:
		return price{3, "USD"}, false
	case s.kind == "fallback":
		return price{3, "USD"}, true
	case zero:
		return price{0, "USD"}, false
	case two:
		return price{2, "USD"}, false
	default:
		return price{}, false
	}
}

func checkCharge(s charge, input string, next charge, out posting) string {
	if s.deleted {
		if next != s || out != (posting{}) {
			return "inertReplay"
		}
		return ""
	}
	if s.expired {
		switch input {
		case "rollbackPurge", "rollbackCleanup":
			if next != s || out != (posting{}) {
				return "atomicRollback"
			}
		case "purge", "cleanup":
			if next != (charge{expired: true, deleted: true}) || out.recoverEvidence {
				return "deleteWithoutRecovery"
			}
			switch {
			case s.posted:
				if out != (posting{}) {
					return "noRepost"
				}
			case s.frozen == (price{}):
				if out != (posting{unknown: true}) {
					return "retainUnknownHold"
				}
			case out != (posting{debit: s.frozen, release: true}):
				return "exactAttestedDebit"
			}
		default:
			if next != s || out != (posting{}) {
				return "closedAtExpiry"
			}
		}
		return ""
	}
	want := s
	var effect posting
	switch {
	case s.kind == "":
		switch input {
		case "ordinary", "ordinaryEUR", "fallback":
			want.kind = input
		case "legacyMask":
			want = charge{kind: input, expired: true}
		}
	case input == "expire":
		want.expired = true
	case input == "freeze" && s.frozen == (price{}):
		want.frozen, want.absorbed = expectedCharge(s)
		effect.recoverEvidence = true
		if next != want || out != effect {
			return "resolveBeforeFreeze"
		}
	case input == "post" && !s.posted && s.frozen != (price{}):
		want.posted = true
		effect = posting{debit: s.frozen, release: true}
	default:
		switch input {
		case "callback0":
			want.facts |= callbackZero
		case "callback2":
			want.facts |= callbackTwo
		case "poll0":
			want.facts |= pollZero
		case "poll2":
			want.facts |= pollTwo
		case "opaqueCallback":
			want.facts |= opaqueCallback
		case "opaquePoll":
			want.facts |= opaquePoll
		case "rejected":
			want.facts |= rejected
		case "quote":
			want.facts |= provisional
		}
	}
	if next != want || out != effect {
		return "liveChargeIntegrity"
	}
	return ""
}
