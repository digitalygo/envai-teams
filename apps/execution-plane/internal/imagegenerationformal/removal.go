package imagegenerationformal

type sendPhase uint8

const (
	unused sendPhase = iota
	reserved
	unknown
	terminal
	closed
)

type removal struct {
	writer                                    sendPhase
	ordinaryS3                                bool
	linked, cut, parentGone, expired          bool
	dispatched, arrived, interrupted, present bool
	lease                                     uint8
	released                                  bool
	snapshot                                  sendPhase
	observation                               string
}

var removalInputs = []string{
	"reserve", "reserveRollback", "authorize", "unqualifiedSend", "dispatch", "crash", "timeout", "arrive", "reply",
	"cut", "expire", "compensate", "claim", "replace", "deleteFailed", "stillPresent", "unqualifiedDelete", "deletedAbsent",
	"finishFirst", "finishSecond", "rollback", "overrun",
}

func removalStep(s removal, input string) (removal, bool) {
	switch input {
	case "reserve":
		if !s.cut && !s.expired && s.writer == unused {
			s.writer, s.linked = reserved, !s.ordinaryS3
		}
	case "authorize":
		if !s.cut && !s.expired && !s.parentGone && s.writer == reserved && (s.linked || s.ordinaryS3) {
			s.writer = unknown
		}
	case "dispatch":
		if s.writer == unknown && !s.interrupted && !s.dispatched {
			s.dispatched = true
			return s, true
		}
	case "crash", "timeout":
		if s.writer == unknown && (input == "crash" || s.dispatched) {
			s.interrupted = true
		}
	case "arrive":
		if s.dispatched && !s.arrived {
			s.arrived, s.present = true, true
		}
	case "reply":
		if s.writer == unknown && s.arrived && !s.interrupted {
			s.writer = terminal
		}
	case "cut":
		s.cut = true
	case "expire":
		s.expired = true
	case "compensate":
		if s.writer > unused && s.writer < closed {
			s.parentGone = true
		}
	case "claim", "replace":
		if s.writer > unused && s.writer < closed && (s.parentGone || s.expired) && ((input == "claim" && s.lease == 0) || (input == "replace" && s.lease == 1)) {
			s.lease++
			s.snapshot, s.observation, s.released = s.writer, "", false
			if s.linked && s.writer == reserved {
				s.observation = "neverSent"
			}
		}
	case "expireLease":
		if s.lease != 0 {
			s.released = true
		}
	case "deleteFailed", "stillPresent", "unqualifiedDelete", "deletedAbsent", "deleted", "absent":
		if s.lease != 0 && !s.released && s.observation == "" {
			s.observation = input
			if input == "deletedAbsent" || input == "absent" {
				s.present = false
			}
		}
	case "finishFirst", "finishSecond":
		if (input == "finishFirst" && s.lease == 1) || (input == "finishSecond" && s.lease == 2) {
			if s.released || s.observation == "" {
				break
			}
			confirmed := s.observation == "neverSent" || (s.writer == terminal && s.observation == "deletedAbsent")
			if s.ordinaryS3 {
				confirmed = s.writer != unknown && (s.observation == "deleted" || s.observation == "absent")
			}
			if s.snapshot == s.writer && confirmed {
				s.writer, s.linked = closed, false
			}
			s.released, s.snapshot, s.observation = true, unused, ""
		}
	}
	return s, false
}

func removalCheck(s removal, input string, n removal, put bool) string {
	if n.ordinaryS3 != s.ordinaryS3 || n.linked != (!s.ordinaryS3 && n.writer > unused && n.writer < closed) {
		return "atomicPair"
	}
	if put != (input == "dispatch" && s.writer == unknown && (s.linked || s.ordinaryS3) && !s.interrupted && !s.dispatched) {
		return "authorizedSinglePut"
	}
	if input == "expireLease" && s.lease != 0 && !n.released {
		return "reclaimToken"
	}
	if (input == "nestedPut" || input == "nestedDelete" || input == "rollback" || input == "reserveRollback" || input == "overrun" || input == "unqualifiedSend") && s != n {
		return "noPartialCommit"
	}
	if s.ordinaryS3 && (n.dispatched != (s.dispatched || put) || (input == "authorize" && s.writer == reserved && !s.cut && !s.expired && !s.parentGone && n.writer != unknown)) {
		return "durableSendAuthority"
	}
	if s.ordinaryS3 && input == "reply" && s.writer == unknown && s.arrived && !s.interrupted && n.writer != terminal {
		return "recordSuccess"
	}
	if s.writer == closed && n.writer != closed {
		return "noRecreation"
	}
	if n.writer != s.writer {
		switch n.writer {
		case reserved, unknown:
			reserve := input == "reserve" && s.writer == unused && n.writer == reserved
			authorize := input == "authorize" && s.writer == reserved && n.writer == unknown
			if s.cut || s.expired || s.parentGone || (!reserve && !authorize) {
				return "admissionFence"
			}
		case terminal:
			if input != "reply" || !s.arrived || s.interrupted || s.writer != unknown {
				return "replyNotObservation"
			}
		}
	}
	if n.lease != 0 && !n.expired && !n.parentGone {
		return "noEarlyClaim"
	}
	current := !s.released && ((input == "finishFirst" && s.lease == 1) || (input == "finishSecond" && s.lease == 2))
	if !current && (input == "finishFirst" || input == "finishSecond") && s != n {
		return "reclaimToken"
	}
	never := s.snapshot == reserved && !s.dispatched && s.writer == reserved
	confirmed := s.snapshot == terminal && s.writer == terminal && !s.present && s.observation == "deletedAbsent"
	if s.ordinaryS3 {
		never = false
		confirmed = (s.writer == reserved || s.writer == terminal) && s.snapshot == s.writer && (s.observation == "deleted" || s.observation == "absent")
	}
	if s.ordinaryS3 && current && s.observation != "" && !n.released {
		return "releaseForRetry"
	}
	if (s.writer != unused && n.writer == unused) || (s.writer != closed && n.writer == closed) != (current && (never || confirmed)) {
		return "confirmedClosure"
	}
	return ""
}
