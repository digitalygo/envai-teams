package openroutersettlementformal

import "slices"

var outcomes = map[int]map[int]int{
	unavailable: {incomplete: incomplete, unpriced: unpriced, 0: 0, 2: 2},
	0:           {incomplete: 0, unpriced: 0, 0: 0, 2: 0},
	1:           {incomplete: 1, unpriced: 1, 0: 1, 2: 2},
	2:           {incomplete: 2, unpriced: 2, 0: 2, 2: 2},
	3:           {incomplete: 3, unpriced: 3, 0: 3, 2: 3},
}

func violation(before state, a action, after state) string {
	if a.observe {
		want := before
		if before.latestID != lastID {
			want = state{before.latestID + 1, a.incoming, before.ledger}
		}
		if after != want {
			return "observation changed accounting or lost authority"
		}
		return ""
	}
	if before.latestID != after.latestID || before.latest != after.latest {
		return "settlement changed evidence"
	}
	mismatch := a.declared > 0 && a.declared != before.latestID
	replay := before.postedID > 0 && before.postedID == before.latestID
	if mismatch || replay {
		if after != before {
			return "mismatch or duplicate changed state"
		}
		return ""
	}
	want, ok := outcomes[before.latest.supplier][before.latest.catalog]
	if !ok {
		return "unclassified evidence"
	}
	if before.latestID == 0 {
		want = incomplete
	}
	if want < 0 {
		expected := before.ledger
		if before.postedID == 0 {
			expected.pendingReason = want
		}
		if after.ledger != expected {
			return "unresolved evidence changed accounting or wrong pending reason"
		}
		return ""
	}
	if after.postedID != before.latestID || after.pendingReason != 0 || after.amount != want {
		return "wrong settlement identity or price"
	}
	if after.netDebit != want || after.releases != 1 {
		return "net debit or hold conservation failed"
	}
	writes := after.movements - before.movements
	if (before.netDebit == want && writes != 0) || (before.netDebit != want && writes != 1) {
		return "wrong movement count"
	}
	return ""
}

type visit struct {
	state  state
	parent int
	via    action
}

type result struct {
	states, edges, changes int
	failure                string
	trace                  []action
	before, after          state
}

func explore(root state, transition func(state, action) state) result {
	actions := inputs()
	seen := map[state]bool{root: true}
	queue := []visit{{state: root, parent: -1}}
	var r result
	for head := 0; head < len(queue); head++ {
		from := queue[head].state
		r.states++
		for _, a := range actions {
			to := transition(from, a)
			r.edges++
			if rule := violation(from, a, to); rule != "" {
				r.failure, r.before, r.after = rule, from, to
				r.trace = []action{a}
				for i := head; queue[i].parent >= 0; i = queue[i].parent {
					r.trace = append(r.trace, queue[i].via)
				}
				slices.Reverse(r.trace)
				return r
			}
			if to != from {
				r.changes++
			}
			if !seen[to] {
				seen[to] = true
				queue = append(queue, visit{to, head, a})
			}
		}
	}
	return r
}
