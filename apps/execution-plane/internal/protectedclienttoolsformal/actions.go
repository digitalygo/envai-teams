package protectedclienttoolsformal

type action string

const (
	accept              action = "accept turn"
	proposeValid        action = "propose known field and dictionary"
	proposeUnknownField action = "propose unknown field"
	proposeUnknownDict  action = "propose unknown dictionary placeholder"
	checkArgs           action = "check proposed arguments"
	signScoped          action = "broker signs scoped request"
	deliverGood         action = "receiver verifies signature and tenant"
	deliverBadSignature action = "receiver sees bad signature"
	deliverWrongTenant  action = "receiver sees wrong tenant"
	deliverUnknownDict  action = "receiver sees unknown dictionary placeholder"
	resolveCopy         action = "receiver resolves placeholder copy"
	dispatchOnce        action = "receiver dispatches once"
	returnResult        action = "return receiver result"
	protectResult       action = "protect receiver result"
	returnError         action = "return safe error result"
	protectError        action = "protect safe error result"
	nextModel           action = "start next model call"
	cancelTurn          action = "cancel turn"
	revoke              action = "revoke tenant authorization"
)

func allInputs() []action {
	return []action{
		accept,
		proposeValid, proposeUnknownField, proposeUnknownDict,
		checkArgs, signScoped,
		deliverGood, deliverBadSignature, deliverWrongTenant, deliverUnknownDict,
		resolveCopy, dispatchOnce,
		returnResult, protectResult, returnError, protectError,
		nextModel, cancelTurn, revoke,
	}
}

func step(s state, a action) state {
	switch a {
	case accept:
		if s.turn == idle && s.foreground && s.protected {
			s.turn = live
		}
	case cancelTurn:
		if s.turn == live {
			s.turn = cancelled
		}
	case revoke:
		if s.turn == live {
			s.turn = revoked
		}
	case proposeValid:
		if s.turn == live && s.phase == noCall {
			s.phase = proposed
		}
	case proposeUnknownField, proposeUnknownDict:
		if s.turn == live && s.phase == noCall {
			s.phase = denied
		}
	case checkArgs:
		if s.turn == live && s.phase == proposed {
			s.phase = checked
		}
	case signScoped:
		if s.turn == live && s.phase == checked && s.signs == 0 {
			s.phase = signed
			s.signs = increment(s.signs)
		}
	case deliverGood:
		if s.turn == live && s.phase == signed && s.verifies == 0 {
			s.phase = verified
			s.verifies = increment(s.verifies)
		}
	case deliverBadSignature, deliverWrongTenant, deliverUnknownDict:
		if s.turn == live && s.phase == signed {
			s.phase = rejected
		}
	case resolveCopy:
		if s.turn == live && s.phase == verified && s.resolves == 0 {
			s.phase = resolved
			s.resolves = increment(s.resolves)
		}
	case dispatchOnce:
		if s.turn == live && s.phase == resolved && s.dispatches == 0 {
			s.phase = dispatched
			s.dispatches = increment(s.dispatches)
		}
	case returnResult:
		if s.phase == dispatched && s.dispatches == 1 {
			s.phase = returnedRaw
		}
	case protectResult:
		if s.phase == returnedRaw {
			s.phase = returnedProtected
		}
	case returnError:
		if (s.phase == denied || s.phase == rejected) && s.dispatches == 0 {
			s.phase = errorReady
		}
	case protectError:
		if s.phase == errorReady {
			s.phase = errorProtected
		}
	case nextModel:
		if s.turn == live && (s.phase == returnedProtected || s.phase == errorProtected) && s.modelCalls == 0 {
			s.modelCalls = increment(s.modelCalls)
		}
	}
	return s
}
