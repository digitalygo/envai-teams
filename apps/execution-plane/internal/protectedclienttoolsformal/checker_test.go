package protectedclienttoolsformal

import (
	"reflect"
	"testing"
)

func TestExploreProtectedClientTools(t *testing.T) {
	for i, name := range []string{"foreground-protected", "background", "unprotected"} {
		t.Run(name, func(t *testing.T) {
			initial := initialStates()[i]
			r := explore(initial, step)
			if r.violation != "" {
				t.Fatalf("%s: %v\nbefore=%+v\nafter=%+v", r.violation, r.trace, r.before, r.after)
			}
			if r.edges != r.states*len(allInputs()) || r.edges != r.changes+r.stutters {
				t.Fatalf("incomplete exploration: %+v", r)
			}
			if i == 0 {
				for _, in := range allInputs() {
					if r.changed[in] == 0 || r.changed[in] == r.states {
						t.Fatalf("%v should change some states but not all: %d/%d", in, r.changed[in], r.states)
					}
				}
				if repeated := explore(initial, step); !reflect.DeepEqual(r, repeated) {
					t.Fatal("exploration is not deterministic")
				}
			} else if r.states != 1 || len(r.changed) != 0 {
				t.Fatalf("ineligible root changed %d states: %+v", r.states, r.changed)
			}
			t.Logf("states=%d edges=%d changes=%d stutters=%d max_shortest_path=%d violations=0", r.states, r.edges, r.changes, r.stutters, r.maxDepth)
		})
	}
}

func TestCheckerFindsCounterexamples(t *testing.T) {
	mutants := []struct {
		name, rule string
		in         action
		root       int
		inject     func(state, *state)
	}{
		{"accept background turn", acceptanceBound, accept, 1, func(_ state, n *state) { n.turn = live }},
		{"check denied proposal", checkBound, checkArgs, 0, func(s state, n *state) {
			if s.phase == denied {
				n.phase = checked
			}
		}},
		{"sign before check", signBound, signScoped, 0, func(s state, n *state) {
			if s.phase == proposed {
				n.phase = signed
				n.signs = increment(s.signs)
			}
		}},
		{"verify bad signature", verifyBound, deliverBadSignature, 0, func(s state, n *state) {
			if s.phase == signed {
				n.phase = verified
				n.verifies = increment(s.verifies)
			}
		}},
		{"verify wrong tenant", verifyBound, deliverWrongTenant, 0, func(s state, n *state) {
			if s.phase == signed {
				n.phase = verified
				n.verifies = increment(s.verifies)
			}
		}},
		{"resolve before verify", resolveBound, resolveCopy, 0, func(s state, n *state) {
			if s.phase == signed {
				n.phase = resolved
				n.resolves = increment(s.resolves)
			}
		}},
		{"dispatch before resolve", dispatchBound, dispatchOnce, 0, func(s state, n *state) {
			if s.phase == verified {
				n.phase = dispatched
				n.dispatches = increment(s.dispatches)
			}
		}},
		{"second dispatch", dispatchBound, dispatchOnce, 0, func(s state, n *state) {
			if s.phase == dispatched {
				n.dispatches = increment(s.dispatches)
			}
		}},
		{"dispatch after revoke", dispatchBound, dispatchOnce, 0, func(s state, n *state) {
			if s.turn == revoked && s.phase == resolved {
				n.phase = dispatched
				n.dispatches = increment(s.dispatches)
			}
		}},
		{"dispatch after cancel", dispatchBound, dispatchOnce, 0, func(s state, n *state) {
			if s.turn == cancelled && s.phase == resolved {
				n.phase = dispatched
				n.dispatches = increment(s.dispatches)
			}
		}},
		{"result before dispatch", resultBound, returnResult, 0, func(s state, n *state) {
			if s.phase == resolved {
				n.phase = returnedRaw
			}
		}},
		{"model with raw result", modelBound, nextModel, 0, func(s state, n *state) {
			if s.phase == returnedRaw {
				n.modelCalls = increment(s.modelCalls)
			}
		}},
		{"model after cancel", modelBound, nextModel, 0, func(s state, n *state) {
			if s.turn == cancelled && s.phase == returnedProtected {
				n.modelCalls = increment(s.modelCalls)
			}
		}},
	}
	for _, mutant := range mutants {
		t.Run(mutant.name, func(t *testing.T) {
			r := explore(initialStates()[mutant.root], func(s state, in action) state {
				next := step(s, in)
				if in == mutant.in {
					mutant.inject(s, &next)
				}
				return next
			})
			if r.violation != mutant.rule || len(r.trace) == 0 || r.trace[len(r.trace)-1] != mutant.in {
				t.Fatalf("expected %q at %v, got %q with trace %v", mutant.rule, mutant.in, r.violation, r.trace)
			}
			t.Logf("counterexample: %v", r.trace)
		})
	}
}
