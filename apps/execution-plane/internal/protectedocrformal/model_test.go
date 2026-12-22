package protectedocrformal

import (
	"reflect"
	"testing"
)

func TestExploreProtectedOCR(t *testing.T) {
	roots := initialStates()
	names := []string{"two-ocr-pins", "ocr-missing-second-pin", "two-direct-pins", "direct-then-ocr", "ocr-then-direct", "direct-missing-second-pin"}
	if len(roots) != len(names) {
		t.Fatalf("roots=%d names=%d", len(roots), len(names))
	}
	for i, name := range names {
		t.Run(name, func(t *testing.T) {
			initial := roots[i]
			r := explore(initial, step)
			if r.violation != "" {
				t.Fatalf("%s: %v\nbefore=%+v\nafter=%+v", r.violation, r.trace, r.before, r.after)
			}
			if r.edges != r.states*len(allInputs()) || r.edges != r.changes+r.stutters {
				t.Fatalf("incomplete exploration: %+v", r)
			}
			for _, reached := range reachableStates(initial) {
				bothValid := reached.attachments[0].projection == validProjection && reached.attachments[1].projection == validProjection
				if reached.modelStarted && (!bothValid || reached.privacy != committedPrivacy) {
					t.Fatalf("model started without two valid projections and committed PII: %+v", reached)
				}
				if reached.privacy == committedPrivacy && !bothValid {
					t.Fatalf("PII committed without two valid projections: %+v", reached)
				}
				for slot, a := range reached.attachments {
					if a.kind == directSlot && (a.grants != 0 || a.sends != 0 || a.receipts != 0 || a.charges != 0) {
						t.Fatalf("direct slot %d has OCR effects: %+v", slot, reached)
					}
					if a.kind == directSlot && a.phase != noAttempt && a.phase != directRead && a.phase != directFailed {
						t.Fatalf("direct slot %d entered OCR phase: %+v", slot, a)
					}
					if a.kind == ocrSlot && (a.phase == directRead || a.phase == directFailed) {
						t.Fatalf("OCR slot %d entered direct phase: %+v", slot, a)
					}
					if a.projection == validProjection && a.kind == directSlot && a.phase != directRead {
						t.Fatalf("direct slot %d projected without a direct read: %+v", slot, a)
					}
				}
			}
			if i == 0 {
				for _, in := range allInputs() {
					if in.action == readDirect || in.action == failDirectRead {
						if r.changed[in] != 0 {
							t.Fatalf("OCR-only roots changed on %+v: %d", in, r.changed[in])
						}
						continue
					}
					if r.changed[in] == 0 || r.changed[in] == r.states {
						t.Fatalf("%+v should change some states but not all: %d/%d", in, r.changed[in], r.states)
					}
				}
				if repeated := explore(initial, step); !reflect.DeepEqual(r, repeated) {
					t.Fatal("exploration is not deterministic")
				}
			} else if i == 1 || i == 5 {
				for in := range r.changed {
					if in.action != expire && in.action != openPaidGate && in.action != closePaidGate {
						t.Fatalf("manifest with missing second pin allowed %+v", in)
					}
				}
			} else if i == 2 {
				for in := range r.changed {
					switch in.action {
					case reserve, prepare, failPrepare, grant, send, loseResponse, reject, observe, seal, failReceipt, settle:
						t.Fatalf("direct-only roots changed on OCR input %+v", in)
					}
				}
				for _, in := range []input{{readDirect, 0}, {readDirect, 1}, {failDirectRead, 0}, {failDirectRead, 1}, {projectValid, 0}, {projectInvalid, 1}, {replay, turnSlot}} {
					if r.changed[in] == 0 {
						t.Fatalf("%+v never changed a direct-only state", in)
					}
				}
			} else {
				directSlotIndex, ocrIndex := 0, 1
				if i == 4 {
					directSlotIndex, ocrIndex = 1, 0
				}
				for _, in := range []input{{readDirect, directSlotIndex}, {failDirectRead, directSlotIndex}, {reserve, ocrIndex}, {send, ocrIndex}} {
					if r.changed[in] == 0 {
						t.Fatalf("%+v never changed a mixed state", in)
					}
				}
				for _, in := range []input{{readDirect, ocrIndex}, {failDirectRead, ocrIndex}, {reserve, directSlotIndex}, {grant, directSlotIndex}, {send, directSlotIndex}, {settle, directSlotIndex}} {
					if r.changed[in] != 0 {
						t.Fatalf("mixed roots changed on cross-kind input %+v: %d", in, r.changed[in])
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
		mixed      bool
		inject     func(state, *state)
	}{
		{"accept with bad pin", acceptanceBound, input{accept, turnSlot}, false, func(s state, n *state) {
			if !s.attachments[1].pinned {
				n.claim = live
			}
		}},
		{"change sibling attachment", attachmentScope, input{reserve, 0}, false, func(_ state, n *state) {
			n.attachments[1].phase = reserved
		}},
		{"grant without paid admission", grantBound, input{grant, 0}, false, func(s state, n *state) {
			if s.paidGateClosed && s.attachments[0].phase == prepared {
				n.attachments[0].grants = 1
			}
		}},
		{"second send after ambiguity", sendBound, input{send, 0}, false, func(s state, n *state) {
			if s.attachments[0].phase == ambiguous {
				n.attachments[0].sends = increment(s.attachments[0].sends)
			}
		}},
		{"receipt on ambiguity", receiptBound, input{seal, 0}, false, func(s state, n *state) {
			if s.attachments[0].phase == ambiguous {
				n.attachments[0].receipts = 1
			}
		}},
		{"charge after ambiguity", debitBound, input{settle, 0}, false, func(s state, n *state) {
			if s.attachments[0].phase == ambiguous {
				n.attachments[0].charges = 1
			}
		}},
		{"duplicate charge", debitBound, input{settle, 0}, false, func(s state, n *state) {
			if s.attachments[0].charges == 1 {
				n.attachments[0].charges++
			}
		}},
		{"projection before receipt", projectionBound, input{projectValid, 0}, false, func(s state, n *state) {
			if s.attachments[0].phase == responseObserved && s.attachments[0].charges == 1 {
				n.attachments[0].projection = validProjection
			}
		}},
		{"projection before settlement", projectionBound, input{projectValid, 0}, false, func(s state, n *state) {
			if s.attachments[0].receipts == 1 && s.attachments[0].charges == 0 {
				n.attachments[0].projection = validProjection
			}
		}},
		{"prune live receipt", retentionBound, input{prune, 0}, false, func(s state, n *state) {
			if s.attachments[0].receipts == 1 {
				n.attachments[0].pruned = true
			}
		}},
		{"PII with only one valid attachment", privacyBound, input{commitPrivacy, turnSlot}, false, func(s state, n *state) {
			if s.attachments[0].projection == validProjection {
				n.privacy = committedPrivacy
			}
		}},
		{"model without committed PII", modelBound, input{startModel, turnSlot}, false, func(s state, n *state) {
			if s.attachments[0].projection == validProjection && s.attachments[1].projection == validProjection {
				n.modelStarted = true
			}
		}},
		{"direct slot sends OCR", directBound, input{send, 0}, true, func(s state, n *state) {
			if s.claim == live {
				n.attachments[0].sends = 1
			}
		}},
		{"direct slot granted", directBound, input{grant, 0}, true, func(s state, n *state) {
			if s.claim == live {
				n.attachments[0].grants = 1
			}
		}},
		{"direct projection without read", directBound, input{projectValid, 0}, true, func(s state, n *state) {
			if s.claim == live {
				n.attachments[0].projection = validProjection
			}
		}},
		{"direct read after cancellation", acceptanceBound, input{readDirect, 0}, true, func(s state, n *state) {
			if s.claim == cancelled {
				n.attachments[0].phase = directRead
			}
		}},
		{"OCR slot direct read", acceptanceBound, input{readDirect, 1}, true, func(s state, n *state) {
			if s.claim == live {
				n.attachments[1].phase = directRead
			}
		}},
		{"model after replayed claim", modelBound, input{startModel, turnSlot}, true, func(s state, n *state) {
			if s.claim == replayed && s.privacy == committedPrivacy {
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
			if mutant.mixed {
				root = initialStates()[3]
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

func reachableStates(initial state) []state {
	seen := map[state]bool{initial: true}
	queue := []state{initial}
	for head := 0; head < len(queue); head++ {
		for _, in := range allInputs() {
			next := step(queue[head], in)
			if !seen[next] {
				seen[next] = true
				queue = append(queue, next)
			}
		}
	}
	return queue
}
