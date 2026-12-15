package protectedocrformal

type action string

const (
	accept         action = "accept"
	reserve        action = "reserve"
	prepare        action = "prepare"
	failPrepare    action = "fail prepare"
	grant          action = "grant or deny admission"
	send           action = "send OCR"
	loseResponse   action = "ambiguous response"
	reject         action = "definitive provider rejection"
	observe        action = "observe response"
	seal           action = "complete with encrypted receipt"
	failReceipt    action = "receipt unavailable"
	settle         action = "settle debit"
	projectValid   action = "return valid projection"
	projectInvalid action = "reject invalid projection"
	expire         action = "expire"
	prune          action = "prune ciphertext"
	cancel         action = "cancel turn"
	loseLease      action = "lose claim lease"
	closePaidGate  action = "close paid gate"
	openPaidGate   action = "open paid gate"
	commitPrivacy  action = "commit successful PII preflight"
	failPrivacy    action = "fail PII preflight"
	startModel     action = "start first model call"
	readDirect     action = "read valid direct text"
	failDirectRead action = "fail direct text read"
	replay         action = "present replayed claim"
)

const turnSlot = -1

type input struct {
	action action
	slot   int
}

func allInputs() []input {
	var inputs []input
	for _, a := range []action{accept, cancel, loseLease, replay, closePaidGate, openPaidGate, commitPrivacy, failPrivacy, startModel} {
		inputs = append(inputs, input{a, turnSlot})
	}
	for _, a := range []action{reserve, prepare, failPrepare, grant, send, loseResponse, reject, observe, seal, failReceipt, settle, projectValid, projectInvalid, readDirect, failDirectRead, expire, prune} {
		inputs = append(inputs, input{a, 0}, input{a, 1})
	}
	return inputs
}

func step(s state, in input) state {
	if in.slot == turnSlot {
		return stepTurn(s, in.action)
	}
	if in.slot < 0 || in.slot >= len(s.attachments) {
		return s
	}
	a := &s.attachments[in.slot]
	canPrepare := s.claim == live && a.kind == ocrSlot && a.pinned && !a.expired
	switch in.action {
	case readDirect, failDirectRead:
		if s.claim == live && a.kind == directSlot && a.pinned && !a.expired && a.phase == noAttempt {
			a.phase = directRead
			if in.action == failDirectRead {
				a.phase = directFailed
			}
		}
	case reserve:
		if canPrepare && a.phase == noAttempt {
			a.phase = reserved
		}
	case prepare, failPrepare:
		if canPrepare && a.phase == reserved {
			a.phase = prepared
			if in.action == failPrepare {
				a.phase = denied
			}
		}
	case grant:
		if canPrepare && a.phase == prepared {
			if s.paidGateClosed {
				a.phase = denied
			} else {
				a.phase = granted
				a.grants = increment(a.grants)
			}
		}
	case send:
		if a.phase == granted {
			a.phase = inFlight
			a.sends = increment(a.sends)
		}
	case loseResponse, reject, observe:
		if a.phase == inFlight {
			switch in.action {
			case loseResponse:
				a.phase = ambiguous
			case reject:
				a.phase = providerRejected
			default:
				a.phase = responseObserved
			}
		}
	case seal:
		if !a.expired && a.phase == responseObserved {
			a.phase = completed
			a.receipts = increment(a.receipts)
		}
	case failReceipt:
		if a.phase == responseObserved && a.charges == 1 {
			a.phase = receiptUnavailable
		}
	case settle:
		if (a.phase == responseObserved || a.phase == completed) && a.charges == 0 {
			a.charges = increment(a.charges)
		}
	case projectValid, projectInvalid:
		projectable := s.claim == live && !a.expired && !a.pruned && a.projection == noProjection && ((a.kind == ocrSlot && a.phase == completed && a.receipts == 1 && a.charges == 1) || (a.kind == directSlot && a.phase == directRead))
		if projectable {
			a.projection = validProjection
			if in.action == projectInvalid {
				a.projection = invalidProjection
			}
		}
	case expire:
		a.expired = true
	case prune:
		if a.expired && a.phase == completed {
			a.pruned = true
		}
	}
	return s
}

func stepTurn(s state, a action) state {
	switch a {
	case accept:
		if s.claim == unaccepted && s.attachments[0].pinned && s.attachments[1].pinned && !s.attachments[0].expired && !s.attachments[1].expired {
			s.claim = live
		}
	case cancel, loseLease:
		if s.claim == live {
			s.claim = cancelled
			if a == loseLease {
				s.claim = leaseLost
			}
		}
	case replay:
		if s.claim == live {
			s.claim = replayed
		}
	case closePaidGate:
		s.paidGateClosed = true
	case openPaidGate:
		s.paidGateClosed = false
	case commitPrivacy:
		if s.claim == live && s.privacy == pendingPrivacy && s.attachments[0].projection == validProjection && s.attachments[1].projection == validProjection {
			s.privacy = committedPrivacy
		}
	case failPrivacy:
		if s.claim == live && s.privacy == pendingPrivacy {
			s.privacy = failedPrivacy
		}
	case startModel:
		if s.claim == live && s.privacy == committedPrivacy {
			s.modelStarted = true
		}
	}
	return s
}
