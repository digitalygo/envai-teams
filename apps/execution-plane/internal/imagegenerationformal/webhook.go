package imagegenerationformal

var webhookInputs = []string{
	"unauthenticated", "unmatched", "callback", "noQueue", "rollback", "conflict", "dispatch", "dispatchError", "interrupt",
	"claim", "fail", "finish", "poll", "mismatchedPoll", "age", "recover", "batchFull", "expire", "supersede",
}

type webhook struct {
	event, winner                     string
	pending, job, expired, superseded bool
	finalizations                     int
}

type effects struct {
	reply               string
	dispatched, claimed bool
}

func webhookStep(s webhook, input string) (webhook, effects) {
	var out effects
	if input == "expire" {
		s.expired = true
		return s, out
	}
	if s.pending {
		switch input {
		case "dispatch", "dispatchError":
			s.pending = false
			if s.expired {
				out.reply = "ok"
			} else if input == "dispatchError" {
				s.event, out.reply = "failed", "retry"
			} else {
				s.job, out.dispatched, out.reply = true, true, "ok"
			}
		case "interrupt":
			s.pending = false
		}
		return s, out
	}
	active := !s.expired && !s.superseded && s.winner == ""
	retryable := s.event == "failed" || s.event == "staleQueued" || s.event == "staleProcessing"
	switch input {
	case "unauthenticated":
		out.reply = "reject"
	case "unmatched":
		out.reply = "ok"
	case "callback", "noQueue", "rollback", "conflict":
		switch {
		case !active:
			out.reply = "ok"
		case input == "conflict" && s.event != "", input == "noQueue" && s.event != "" && !retryable:
			out.reply = "ok"
		case input != "callback":
			out.reply = "retry"
		case s.event == "" || retryable:
			s.event, s.pending = "queued", true
		default:
			out.reply = "ok"
		}
	case "supersede":
		if active {
			s.superseded = true
		}
	case "age":
		if active {
			switch s.event {
			case "queued":
				s.event = "staleQueued"
			case "processing":
				s.event = "staleProcessing"
			}
		}
	case "recover", "batchFull":
		ahead := 49
		if input == "batchFull" {
			ahead = 50
		}
		if active && retryable && ahead < 50 {
			s.job, out.dispatched = true, true
		}
	case "claim":
		if !s.expired && !s.superseded && s.job && (retryable || s.event == "queued") {
			if s.winner != "" {
				s.event = "ignored"
			} else {
				s.event, out.claimed = "processing", true
			}
		}
	case "fail":
		if active && s.event == "processing" {
			s.event = "failed"
		}
	case "finish":
		if active && s.event == "processing" {
			s.winner, s.event = "worker", "accepted"
			s.finalizations++
		}
	case "mismatchedPoll":
		return s, out
	case "poll":
		if active {
			s.winner = "poll"
			s.finalizations++
		}
	}
	return s, out
}

func checkWebhook(before webhook, input string, after webhook, out effects) string {
	if input == "mismatchedPoll" && (before != after || out != (effects{})) {
		return "mismatchedPollIsInert"
	}
	active := !before.expired && !before.superseded && before.winner == ""
	if input == "expire" {
		expected := before
		expected.expired = true
		if after != expected || out != (effects{}) {
			return "immutableDeadline"
		}
		return ""
	}
	if before.expired && before.pending {
		expected := before
		var reply string
		switch input {
		case "dispatch", "dispatchError":
			expected.pending, reply = false, "ok"
		case "interrupt":
			expected.pending = false
		}
		if after != expected || out != (effects{reply: reply}) {
			return "expiredAfterCommit"
		}
		return ""
	}
	if before.expired && (before != after || out.claimed || out.dispatched) {
		return "noExpiredEffects"
	}
	if before.winner != "" && before.winner != after.winner || after.finalizations > 1 || (after.finalizations == 1) != (after.winner != "") {
		return "oneTerminalWinner"
	}
	if active && !before.pending && input == "age" && (before.event == "processing" && after.event != "staleProcessing" || before.event == "queued" && after.event != "staleQueued") {
		return "leaseExpires"
	}
	if active && input == "fail" && before.event == "processing" && after.event != "failed" {
		return "workerFailureRecoverable"
	}
	if before.pending {
		if input != "dispatch" && input != "dispatchError" && input != "interrupt" && (before != after || out != (effects{})) {
			return "awaitDispatchOutcome"
		}
		if input == "dispatch" && (!out.dispatched || out.reply != "ok" || after.pending) {
			return "dispatchThenAcknowledge"
		}
		if input == "dispatchError" && (out.reply != "retry" || after.event != "failed" || after.pending) {
			return "dispatchFailureRecoverable"
		}
		if input == "interrupt" && (after.pending || after.event != "queued" || out.reply != "") {
			return "committedObligationSurvives"
		}
	} else {
		switch input {
		case "unauthenticated":
			if before != after || out != (effects{reply: "reject"}) {
				return "authenticateFirst"
			}
		case "unmatched", "callback", "noQueue", "rollback", "conflict":
			switch {
			case input == "unmatched" || !active:
				if before != after || out != (effects{reply: "ok"}) {
					return "safeIgnore"
				}
			case input == "conflict" && before.event != "", input == "noQueue" && (before.event == "processing" || before.event == "queued"):
				if before != after || out != (effects{reply: "ok"}) {
					return "durableDuplicate"
				}
			case input != "callback":
				if before != after || out != (effects{reply: "retry"}) {
					return "noUndurableSuccess"
				}
			case before.event == "processing" || before.event == "queued":
				if before != after || out != (effects{reply: "ok"}) {
					return "liveDuplicateIsInert"
				}
			default:
				if !after.pending || after.event != "queued" || out.reply != "" {
					return "commitBeforeAck"
				}
			}
		}
	}
	stale := before.event == "staleProcessing" || before.event == "staleQueued"
	recoverable := active && (stale || before.event == "failed")
	recovery := input == "recover" || input == "batchFull"
	if out.dispatched && (before.event == "" || !recovery && (input != "dispatch" || !before.pending)) || after.job != (before.job || out.dispatched) {
		return "commitBeforeDispatch"
	}
	if recovery && out.dispatched != (input == "recover" && recoverable) {
		return "boundedActiveRecovery"
	}
	canClaim := !before.pending && before.job && (recoverable || active && before.event == "queued")
	if out.claimed != (input == "claim" && canClaim) || out.claimed && after.event != "processing" {
		return "exclusiveLeaseAndReclaim"
	}
	if input == "claim" && before.winner == "poll" && before.job && !before.superseded && !before.expired && (stale || before.event == "queued" || before.event == "failed") && after.event != "ignored" {
		return "pollWinnerIgnoresDelivery"
	}
	if input == "claim" && before.event == "processing" && before != after {
		return "liveLeaseIsInert"
	}
	if active && !before.pending && (input == "poll" || input == "finish" && before.event == "processing") {
		if after.finalizations != 1 || (input == "poll") != (after.winner == "poll") {
			return "terminalConvergence"
		}
	} else if before.finalizations != after.finalizations {
		return "noUnclaimedFinalization"
	}
	return ""
}
