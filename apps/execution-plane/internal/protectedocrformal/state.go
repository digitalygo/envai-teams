package protectedocrformal

type claim uint8

const (
	unaccepted claim = iota
	live
	cancelled
	leaseLost
	replayed
)

type phase uint8

const (
	noAttempt phase = iota
	reserved
	prepared
	denied
	granted
	inFlight
	ambiguous
	providerRejected
	responseObserved
	receiptUnavailable
	completed
	directRead
	directFailed
)

type slotKind uint8

const (
	ocrSlot slotKind = iota
	directSlot
)

type projection uint8

const (
	noProjection projection = iota
	invalidProjection
	validProjection
)

type privacy uint8

const (
	pendingPrivacy privacy = iota
	failedPrivacy
	committedPrivacy
)

type attachment struct {
	kind                             slotKind
	pinned, expired, pruned          bool
	phase                            phase
	projection                       projection
	grants, sends, receipts, charges uint8
}

type state struct {
	claim          claim
	paidGateClosed bool
	attachments    [2]attachment
	privacy        privacy
	modelStarted   bool
}

func initialStates() []state {
	ocrPinned := attachment{pinned: true}
	directPinned := attachment{kind: directSlot, pinned: true}
	return []state{
		{attachments: [2]attachment{ocrPinned, ocrPinned}},
		{attachments: [2]attachment{ocrPinned, {}}},
		{attachments: [2]attachment{directPinned, directPinned}},
		{attachments: [2]attachment{directPinned, ocrPinned}},
		{attachments: [2]attachment{ocrPinned, directPinned}},
		{attachments: [2]attachment{directPinned, {kind: ocrSlot}}},
	}
}

func increment(count uint8) uint8 {
	return min(2, count+1)
}
