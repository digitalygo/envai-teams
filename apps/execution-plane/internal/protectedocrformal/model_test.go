package protectedocrformal

import (
	"reflect"
	"testing"
)

func TestExploreProtectedOCR(t *testing.T) {
	for i, name := range []string{"two-pins", "missing-second-pin"} {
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
						t.Fatalf("%+v should change some states but not all: %d/%d", in, r.changed[in], r.states)
					}
				}
				if repeated := explore(initial, step); !reflect.DeepEqual(r, repeated) {
					t.Fatal("exploration is not deterministic")
				}
			} else {
				for in := range r.changed {
					if in.action != expire && in.action != openPaidGate && in.action != closePaidGate {
						t.Fatalf("manifest with missing second pin allowed %+v", in)
					}
				}
			}
			t.Logf("states=%d edges=%d changes=%d stutters=%d max_shortest_path=%d violations=0", r.states, r.edges, r.changes, r.stutters, r.maxDepth)
		})
	}
}

func TestCheckerFindsCounterexamples(t *testing.T) {
	mutants := []struct {
		name, rule string
		in         input
		inject     func(state, *state)
	}{
		{"accept with bad pin", acceptanceBound, input{accept, turnSlot}, func(s state, n *state) {
			if !s.attachments[1].pinned {
				n.claim = live
			}
		}},
		{"change sibling attachment", attachmentScope, input{reserve, 0}, func(_ state, n *state) {
			n.attachments[1].phase = reserved
		}},
		{"grant without paid admission", grantBound, input{grant, 0}, func(s state, n *state) {
			if s.paidGateClosed && s.attachments[0].phase == prepared {
				n.attachments[0].grants = 1
			}
		}},
		{"second send after ambiguity", sendBound, input{send, 0}, func(s state, n *state) {
			if s.attachments[0].phase == ambiguous {
				n.attachments[0].sends = increment(s.attachments[0].sends)
			}
		}},
		{"receipt on ambiguity", receiptBound, input{seal, 0}, func(s state, n *state) {
			if s.attachments[0].phase == ambiguous {
				n.attachments[0].receipts = 1
			}
		}},
		{"charge after ambiguity", debitBound, input{settle, 0}, func(s state, n *state) {
			if s.attachments[0].phase == ambiguous {
				n.attachments[0].charges = 1
			}
		}},
		{"duplicate charge", debitBound, input{settle, 0}, func(s state, n *state) {
			if s.attachments[0].charges == 1 {
				n.attachments[0].charges++
			}
		}},
		{"projection before receipt", projectionBound, input{projectValid, 0}, func(s state, n *state) {
			if s.attachments[0].phase == responseObserved && s.attachments[0].charges == 1 {
				n.attachments[0].projection = validProjection
			}
		}},
		{"projection before settlement", projectionBound, input{projectValid, 0}, func(s state, n *state) {
			if s.attachments[0].receipts == 1 && s.attachments[0].charges == 0 {
				n.attachments[0].projection = validProjection
			}
		}},
		{"prune live receipt", retentionBound, input{prune, 0}, func(s state, n *state) {
			if s.attachments[0].receipts == 1 {
				n.attachments[0].pruned = true
			}
		}},
		{"PII with only one valid attachment", privacyBound, input{commitPrivacy, turnSlot}, func(s state, n *state) {
			if s.attachments[0].projection == validProjection {
				n.privacy = committedPrivacy
			}
		}},
		{"model without committed PII", modelBound, input{startModel, turnSlot}, func(s state, n *state) {
			if s.attachments[0].projection == validProjection && s.attachments[1].projection == validProjection {
				n.modelStarted = true
			}
		}},
	}
	for _, mutant := range mutants {
		t.Run(mutant.name, func(t *testing.T) {
			root := initialStates()[0]
			if mutant.rule == acceptanceBound {
				root = initialStates()[1]
			}
			r := explore(root, func(s state, in input) state {
				next := step(s, in)
				if in == mutant.in {
					mutant.inject(s, &next)
				}
				return next
			})
			if r.violation != mutant.rule || len(r.trace) == 0 || r.trace[len(r.trace)-1] != mutant.in {
				t.Fatalf("expected %q at %+v, got %q with trace %+v", mutant.rule, mutant.in, r.violation, r.trace)
			}
			t.Logf("counterexample: %v", r.trace)
		})
	}
}
