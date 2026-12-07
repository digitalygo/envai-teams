package protectedocrformal

type claim uint8

const (
	unaccepted claim = iota
	live
	cancelled
	leaseLost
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

func initialStates() [2]state {
	return [2]state{
		{attachments: [2]attachment{{pinned: true}, {pinned: true}}},
		{attachments: [2]attachment{{pinned: true}, {pinned: false}}},
	}
}

func increment(count uint8) uint8 {
	return min(2, count+1)
}
