package openroutersettlementformal

const (
	unavailable = -1
	incomplete  = -2
	unpriced    = -3
	lastID      = 3
)

type evidence struct {
	supplier, catalog int
}

type ledger struct {
	postedID, amount, netDebit, movements, releases int
	pendingReason                                   int
}

type state struct {
	latestID int
	latest   evidence
	ledger
}

type action struct {
	observe  bool
	incoming evidence
	declared int
}

func inputs() []action {
	var actions []action
	for id := 0; id <= lastID; id++ {
		actions = append(actions, action{declared: id})
	}
	for _, supplier := range []int{unavailable, 0, 1, 2, 3} {
		for _, catalog := range []int{incomplete, unpriced, 0, 2} {
			actions = append(actions, action{observe: true, incoming: evidence{supplier, catalog}})
		}
	}
	return actions
}

func step(s state, a action) state {
	if a.observe {
		if s.latestID < lastID {
			s.latestID++
			s.latest = a.incoming
		}
		return s
	}
	if a.declared != 0 && a.declared != s.latestID {
		return s
	}
	if s.latestID == 0 {
		s.pendingReason = incomplete
		return s
	}
	if s.postedID == s.latestID {
		return s
	}
	charge := s.latest.supplier
	if charge != 0 && s.latest.catalog >= 0 {
		charge = max(charge, s.latest.catalog)
	}
	if charge < 0 {
		if s.postedID == 0 {
			s.pendingReason = s.latest.catalog
		}
		return s
	}
	if s.postedID == 0 {
		s.releases++
	}
	if delta := charge - s.amount; delta != 0 {
		s.movements++
		s.netDebit += delta
	}
	s.amount = charge
	s.postedID = s.latestID
	s.pendingReason = 0
	return s
}
