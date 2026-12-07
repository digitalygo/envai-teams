package protectedocrformal

import "testing"

type scenario struct {
	t *testing.T
	s state
}

func (s *scenario) apply(slot int, actions ...action) {
	s.t.Helper()
	for _, a := range actions {
		next := step(s.s, input{a, slot})
		if next == s.s {
			s.t.Fatalf("%s[%d] did not change %+v", a, slot, s.s)
		}
		s.s = next
	}
}

func (s *scenario) unchanged(slot int, actions ...action) {
	s.t.Helper()
	for _, a := range actions {
		if next := step(s.s, input{a, slot}); next != s.s {
			s.t.Fatalf("%s[%d] unexpectedly changed %+v to %+v", a, slot, s.s, next)
		}
	}
}

func acceptedScenario(t *testing.T) *scenario {
	t.Helper()
	s := &scenario{t: t, s: initialStates()[0]}
	s.unchanged(0, reserve, prepare, grant, send, projectValid)
	s.apply(turnSlot, accept)
	s.unchanged(turnSlot, accept)
	return s
}

func TestReplayAfterSuccessAndTwoAttachmentGate(t *testing.T) {
	s := acceptedScenario(t)
	s.apply(0, reserve, prepare, grant, send, observe)
	s.unchanged(0, projectValid)
	s.apply(0, seal)
	s.unchanged(0, projectValid)
	s.apply(0, settle, projectValid)
	s.unchanged(0, reserve, prepare, grant, send, observe, seal, settle, projectValid)
	s.unchanged(turnSlot, commitPrivacy, startModel)
	s.apply(1, reserve, prepare, grant, send, observe, seal, settle, projectValid)
	s.unchanged(turnSlot, startModel)
	s.apply(turnSlot, commitPrivacy, startModel)
	s.unchanged(turnSlot, commitPrivacy, startModel)
	for i, a := range s.s.attachments {
		if a.grants != 1 || a.sends != 1 || a.receipts != 1 || a.charges != 1 || a.projection != validProjection {
			t.Fatalf("attachment %d: %+v", i, a)
		}
	}
}

func TestFailuresCannotReplayOrStartModel(t *testing.T) {
	t.Run("local admission denial survives reopened gate", func(t *testing.T) {
		s := acceptedScenario(t)
		s.apply(0, reserve, prepare)
		s.apply(turnSlot, closePaidGate)
		s.apply(0, grant)
		s.apply(turnSlot, openPaidGate)
		s.unchanged(0, reserve, prepare, grant, send, settle)
	})
	t.Run("invalid preparation cannot grant", func(t *testing.T) {
		s := acceptedScenario(t)
		s.apply(0, reserve, failPrepare)
		s.unchanged(0, prepare, grant, send, settle)
	})
	for _, outcome := range []action{loseResponse, reject} {
		t.Run(string(outcome), func(t *testing.T) {
			s := acceptedScenario(t)
			s.apply(0, reserve, prepare, grant, send, outcome)
			s.unchanged(0, reserve, prepare, grant, send, observe, seal, settle, projectValid)
			s.apply(0, expire)
			s.unchanged(0, send, prune, settle)
			if s.s.attachments[0].sends != 1 || s.s.attachments[0].charges != 0 {
				t.Fatalf("unexpected effects: %+v", s.s.attachments[0])
			}
		})
	}
	t.Run("invalid second projection still owes for observed work", func(t *testing.T) {
		s := acceptedScenario(t)
		s.apply(0, reserve, prepare, grant, send, observe, seal, settle, projectValid)
		s.apply(1, reserve, prepare, grant, send, observe, seal, settle, projectInvalid)
		s.unchanged(1, projectValid, send, settle)
		s.unchanged(turnSlot, commitPrivacy, startModel)
	})
	t.Run("failed PII cannot publish to model", func(t *testing.T) {
		s := acceptedScenario(t)
		for i := range s.s.attachments {
			s.apply(i, reserve, prepare, grant, send, observe, seal, settle, projectValid)
		}
		s.apply(turnSlot, failPrivacy)
		s.unchanged(turnSlot, commitPrivacy, startModel)
	})
}

func TestCancellationLeaseAndExpiryInterleavings(t *testing.T) {
	for _, stop := range []action{cancel, loseLease} {
		t.Run(string(stop)+" permits late accounting but not disclosure", func(t *testing.T) {
			s := acceptedScenario(t)
			s.apply(0, reserve, prepare, grant)
			s.apply(turnSlot, stop, closePaidGate)
			s.apply(0, send, observe, expire, settle)
			s.unchanged(0, seal, prune)
			s.unchanged(0, grant, send, seal, settle, projectValid)
			s.unchanged(1, reserve, prepare, grant, send)
			s.unchanged(turnSlot, accept, commitPrivacy, startModel)
		})
		t.Run(string(stop)+" after PII blocks first model call", func(t *testing.T) {
			s := acceptedScenario(t)
			for i := range s.s.attachments {
				s.apply(i, reserve, prepare, grant, send, observe, seal, settle, projectValid)
			}
			s.apply(turnSlot, commitPrivacy, stop)
			s.unchanged(turnSlot, startModel)
		})
	}
	t.Run("failed receipt capture does not undo settlement", func(t *testing.T) {
		s := acceptedScenario(t)
		s.apply(0, reserve, prepare, grant, send, observe, settle, failReceipt)
		s.unchanged(0, seal, settle, projectValid, send)
	})
	t.Run("prune blocks projection but not known settlement", func(t *testing.T) {
		s := acceptedScenario(t)
		s.apply(0, reserve, prepare, grant, send, observe, seal, expire, prune, settle)
		s.unchanged(0, seal, settle, projectValid, send)
	})
	t.Run("valid copied text stays valid after receipt expiry", func(t *testing.T) {
		s := acceptedScenario(t)
		s.apply(0, reserve, prepare, grant, send, observe, seal, settle, projectValid, expire, prune)
		s.apply(1, reserve, prepare, grant, send, observe, seal, settle, projectValid)
		s.apply(turnSlot, commitPrivacy, startModel)
	})
}

func TestUnsupportedInputLeavesStateUnchanged(t *testing.T) {
	s := acceptedScenario(t)
	s.unchanged(2, reserve)
	s.unchanged(-2, expire)
	s.unchanged(turnSlot, reserve)
}
