package openroutersettlementformal

import "testing"

var historical = state{1, evidence{3, 2}, ledger{postedID: 1, amount: 2, netDebit: 2, movements: 1, releases: 1}}

func TestExploreOpenRouterSettlement(t *testing.T) {
	for _, tc := range []struct {
		name            string
		root            state
		states, changes int
	}{
		{"held", state{}, 591, 5627},
		{"historical", historical, 175, 996},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := explore(tc.root, step)
			if r.failure != "" {
				t.Fatalf("%s: %+v before=%+v after=%+v", r.failure, r.trace, r.before, r.after)
			}
			t.Logf("states=%d edges=%d changes=%d stutters=%d", r.states, r.edges, r.changes, r.edges-r.changes)
			if r.states != tc.states || r.changes != tc.changes || r.edges != r.states*24 {
				t.Fatal("incomplete exploration")
			}
		})
	}
}

func TestCounterexamples(t *testing.T) {
	for _, tc := range []struct {
		name   string
		root   state
		mutate func(state, action, *state)
		length int
	}{
		{"observe debits", state{}, func(s state, a action, next *state) {
			if a.observe {
				next.netDebit++
			}
		}, 1},
		{"rewrite evidence", historical, func(s state, a action, next *state) {
			if !a.observe {
				next.latest.supplier = 0
			}
		}, 1},
		{"outside price domain", state{latestID: 1, latest: evidence{4, 2}}, func(state, action, *state) {}, 1},
		{"release twice", historical, func(s state, a action, next *state) {
			if !a.observe && a.declared == s.latestID {
				next.releases++
			}
		}, 1},
		{"full second debit", historical, func(s state, a action, next *state) {
			if next.postedID > s.postedID && next.amount > 0 {
				next.netDebit += s.amount
			}
		}, 2},
		{"catalog overrides free", state{}, func(s state, a action, next *state) {
			if next.postedID > s.postedID && s.latest == (evidence{0, 2}) {
				next.amount = 2
			}
		}, 2},
		{"unpriced treated as incomplete", state{}, func(s state, a action, next *state) {
			if next.pendingReason == unpriced {
				next.pendingReason = incomplete
			}
		}, 2},
		{"zero movement", state{}, func(s state, a action, next *state) {
			if next.postedID > s.postedID && next.amount == s.amount {
				next.movements++
			}
		}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := explore(tc.root, func(s state, a action) state {
				next := step(s, a)
				tc.mutate(s, a, &next)
				return next
			})
			if r.failure == "" || len(r.trace) != tc.length {
				t.Fatalf("expected shortest counterexample of length %d, got %+v", tc.length, r)
			}
		})
	}
}
