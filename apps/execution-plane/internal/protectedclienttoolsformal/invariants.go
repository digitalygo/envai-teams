package protectedclienttoolsformal

const (
	acceptanceBound = "foreground protected acceptance and terminal turn"
	proposalBound   = "proposal only for a live foreground protected turn"
	checkBound      = "argument check only from a known proposal"
	signBound       = "one scoped signature from checked arguments"
	verifyBound     = "receiver verification only for a signed live request"
	resolveBound    = "placeholder resolution only after verification"
	dispatchBound   = "one dispatch only after verified resolution under a live turn"
	resultBound     = "result or safe error only from its producing phase"
	modelBound      = "next model only after protected egress under a live turn"
)

func checkEdge(before state, a action, after state) string {
	if after.foreground != before.foreground || after.protected != before.protected {
		return acceptanceBound
	}
	if after.turn != before.turn {
		accepted := before.turn == idle && after.turn == live && a == accept && before.foreground && before.protected
		cancelled := before.turn == live && after.turn == cancelled && a == cancelTurn
		revoked := before.turn == live && after.turn == revoked && a == revoke
		if !accepted && !cancelled && !revoked {
			return acceptanceBound
		}
		if after.phase != before.phase || after.signs != before.signs || after.verifies != before.verifies || after.resolves != before.resolves || after.dispatches != before.dispatches || after.modelCalls != before.modelCalls {
			return acceptanceBound
		}
	}
	if after.signs != before.signs {
		if a != signScoped || before.turn != live || before.phase != checked || after.phase != signed || before.signs != 0 || after.signs != 1 {
			return signBound
		}
	}
	if after.verifies != before.verifies {
		if a != deliverGood || before.turn != live || before.phase != signed || after.phase != verified || before.verifies != 0 || after.verifies != 1 {
			return verifyBound
		}
	}
	if after.resolves != before.resolves {
		if a != resolveCopy || before.turn != live || before.phase != verified || after.phase != resolved || before.resolves != 0 || after.resolves != 1 {
			return resolveBound
		}
	}
	if after.dispatches != before.dispatches {
		if a != dispatchOnce || before.turn != live || before.phase != resolved || after.phase != dispatched || before.dispatches != 0 || after.dispatches != 1 {
			return dispatchBound
		}
	}
	if after.modelCalls != before.modelCalls {
		if a != nextModel || before.turn != live || before.phase != after.phase || (before.phase != returnedProtected && before.phase != errorProtected) || before.modelCalls != 0 || after.modelCalls != 1 {
			return modelBound
		}
	}
	if after.phase != before.phase {
		if rule := phaseBound(before, a, after); rule != "" {
			return rule
		}
	}
	return ""
}

func phaseBound(before state, a action, after state) string {
	switch before.phase {
	case noCall:
		if after.phase == proposed && a == proposeValid && before.turn == live {
			return ""
		}
		if after.phase == denied && (a == proposeUnknownField || a == proposeUnknownDict) && before.turn == live {
			return ""
		}
		return proposalBound
	case proposed:
		if after.phase == checked && a == checkArgs && before.turn == live {
			return ""
		}
		return checkBound
	case checked:
		if after.phase == signed {
			return ""
		}
		return signBound
	case signed:
		if after.phase == verified && a == deliverGood && before.turn == live {
			return ""
		}
		if after.phase == rejected && (a == deliverBadSignature || a == deliverWrongTenant || a == deliverUnknownDict) && before.turn == live {
			return ""
		}
		return verifyBound
	case verified:
		if after.phase == resolved && a == resolveCopy && before.turn == live {
			return ""
		}
		return resolveBound
	case resolved:
		if after.phase == dispatched && a == dispatchOnce && before.turn == live {
			return ""
		}
		if a == returnResult {
			return resultBound
		}
		return dispatchBound
	case dispatched:
		if after.phase == returnedRaw && a == returnResult && before.dispatches == 1 && after.dispatches == 1 {
			return ""
		}
		return resultBound
	case returnedRaw:
		if after.phase == returnedProtected && a == protectResult {
			return ""
		}
		return resultBound
	case denied, rejected:
		if after.phase == errorReady && a == returnError && before.dispatches == 0 && after.dispatches == 0 {
			return ""
		}
		if a == checkArgs {
			return checkBound
		}
		return resultBound
	case errorReady:
		if after.phase == errorProtected && a == protectError {
			return ""
		}
		return resultBound
	default:
		return resultBound
	}
}
