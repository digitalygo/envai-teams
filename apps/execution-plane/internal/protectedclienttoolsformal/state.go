package protectedclienttoolsformal

type turnStatus uint8

const (
	idle turnStatus = iota
	live
	cancelled
	revoked
)

type phase uint8

const (
	noCall phase = iota
	proposed
	denied
	checked
	signed
	rejected
	verified
	resolved
	dispatched
	returnedRaw
	returnedProtected
	errorReady
	errorProtected
)

type state struct {
	foreground bool
	protected  bool
	turn       turnStatus
	phase      phase
	signs      uint8
	verifies   uint8
	resolves   uint8
	dispatches uint8
	modelCalls uint8
}

func initialStates() [3]state {
	return [3]state{
		{foreground: true, protected: true},
		{foreground: false, protected: true},
		{foreground: true, protected: false},
	}
}

func increment(count uint8) uint8 {
	return min(2, count+1)
}
