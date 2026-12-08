package protectedocrformal

const (
	acceptanceBound = "acceptance and immutable pins"
	attachmentScope = "attachment effects stay in their slot"
	grantBound      = "one live prepared paid grant"
	sendBound       = "one send from a grant"
	receiptBound    = "one durable receipt for an observed response"
	debitBound      = "one debit from known provider usage"
	projectionBound = "projection only after receipt and settlement under live claim"
	retentionBound  = "expiry only removes access, not recorded effects"
	privacyBound    = "PII succeeds only with two valid projections and a live claim"
	modelBound      = "first model call requires successful PII and two valid projections"
)

func checkEdge(before state, in input, after state) string {
	if before.claim == unaccepted && after.claim != unaccepted && (in.action != accept || after.claim != live || !before.attachments[0].pinned || !before.attachments[1].pinned || before.attachments[0].expired || before.attachments[1].expired) {
		return acceptanceBound
	}
	if (before.claim == cancelled || before.claim == leaseLost) && after.claim != before.claim {
		return acceptanceBound
	}
	for i, old := range before.attachments {
		a := after.attachments[i]
		if i != in.slot && a != old {
			return attachmentScope
		}
		if a.pinned != old.pinned || (old.phase == noAttempt && a.phase != noAttempt && (in.action != reserve || before.claim != live || !old.pinned || old.expired)) {
			return acceptanceBound
		}
		if old.expired && !a.expired || old.pruned && !a.pruned || (!old.pruned && a.pruned && (in.action != prune || !old.expired || old.receipts != 1)) {
			return retentionBound
		}
		if a.grants != old.grants && (in.action != grant || old.grants != 0 || a.grants != 1 || before.claim != live || !old.pinned || old.expired || old.phase != prepared || before.paidGateClosed) {
			return grantBound
		}
		if a.sends != old.sends && (in.action != send || old.sends != 0 || a.sends != 1 || old.grants != 1 || old.phase != granted) {
			return sendBound
		}
		if a.receipts != old.receipts && (in.action != seal || old.receipts != 0 || a.receipts != 1 || old.expired || old.phase != responseObserved || old.sends != 1) {
			return receiptBound
		}
		if a.phase == responseObserved && old.phase != responseObserved && (in.action != observe || old.phase != inFlight || old.sends != 1) {
			return debitBound
		}
		if a.charges != old.charges && (in.action != settle || old.charges != 0 || a.charges != 1 || old.grants != 1 || old.sends != 1 || (old.phase != responseObserved && old.phase != completed)) {
			return debitBound
		}
		if a.projection != old.projection && (!projectionMatches(in.action, a.projection) || old.projection != noProjection || old.receipts != 1 || old.charges != 1 || old.expired || old.pruned || before.claim != live) {
			return projectionBound
		}
	}
	bothValid := before.attachments[0].projection == validProjection && before.attachments[1].projection == validProjection
	if after.privacy != before.privacy && (before.privacy != pendingPrivacy || before.claim != live ||
		(in.action != failPrivacy || after.privacy != failedPrivacy) && (in.action != commitPrivacy || after.privacy != committedPrivacy || !bothValid)) {
		return privacyBound
	}
	if after.modelStarted != before.modelStarted && (!after.modelStarted || in.action != startModel || before.claim != live || before.privacy != committedPrivacy || !bothValid) {
		return modelBound
	}
	return ""
}

func projectionMatches(a action, p projection) bool {
	return a == projectValid && p == validProjection || a == projectInvalid && p == invalidProjection
}
