package protectedclienttoolsformal

import "testing"

type scenario struct {
	t *testing.T
	s state
}

func (s *scenario) apply(actions ...action) {
	s.t.Helper()
	for _, a := range actions {
		next := step(s.s, a)
		if next == s.s {
			s.t.Fatalf("%s did not change %+v", a, s.s)
		}
		s.s = next
	}
}

func (s *scenario) unchanged(actions ...action) {
	s.t.Helper()
	for _, a := range actions {
		if next := step(s.s, a); next != s.s {
			s.t.Fatalf("%s unexpectedly changed %+v to %+v", a, s.s, next)
		}
	}
}

func acceptedScenario(t *testing.T) *scenario {
	t.Helper()
	s := &scenario{t: t, s: initialStates()[0]}
	s.unchanged(proposeValid, signScoped, deliverGood, dispatchOnce, nextModel)
	s.apply(accept)
	s.unchanged(accept)
	return s
}

func signedScenario(t *testing.T) *scenario {
	t.Helper()
	s := acceptedScenario(t)
	s.apply(proposeValid, checkArgs, signScoped)
	return s
}

func dispatchedScenario(t *testing.T) *scenario {
	t.Helper()
	s := signedScenario(t)
	s.apply(deliverGood, resolveCopy, dispatchOnce)
	return s
}

func TestHappyPathDispatchesOnceAndProtectsNextModel(t *testing.T) {
	s := dispatchedScenario(t)
	s.unchanged(deliverGood, resolveCopy, dispatchOnce, returnError, nextModel)
	s.apply(returnResult)
	s.unchanged(nextModel, dispatchOnce)
	s.apply(protectResult, nextModel)
	s.unchanged(proposeValid, checkArgs, signScoped, deliverGood, resolveCopy, dispatchOnce, returnResult, protectResult, nextModel)
	if s.s.signs != 1 || s.s.verifies != 1 || s.s.resolves != 1 || s.s.dispatches != 1 || s.s.modelCalls != 1 {
		t.Fatalf("unexpected effects: %+v", s.s)
	}
}

func TestReceiverRejectionDispatchesNeverButSafeErrorReachesModel(t *testing.T) {
	for _, bad := range []action{deliverBadSignature, deliverWrongTenant, deliverUnknownDict} {
		t.Run(string(bad), func(t *testing.T) {
			s := signedScenario(t)
			s.apply(bad)
			behavioral := []action{checkArgs, signScoped, deliverGood, resolveCopy, dispatchOnce, returnResult, protectResult, nextModel}
			s.unchanged(behavioral...)
			s.apply(returnError)
			s.unchanged(nextModel, dispatchOnce)
			s.apply(protectError, nextModel)
			s.unchanged(nextModel, dispatchOnce, returnError)
			if s.s.dispatches != 0 || s.s.resolves != 0 || s.s.modelCalls != 1 {
				t.Fatalf("unexpected effects: %+v", s.s)
			}
		})
	}
}

func TestUnknownProposalIsDeniedBeforeSigning(t *testing.T) {
	for _, bad := range []action{proposeUnknownField, proposeUnknownDict} {
		t.Run(string(bad), func(t *testing.T) {
			s := acceptedScenario(t)
			s.apply(bad)
			s.unchanged(checkArgs, signScoped, deliverGood, resolveCopy, dispatchOnce, returnResult, protectResult, nextModel)
			s.apply(returnError, protectError, nextModel)
			if s.s.signs != 0 || s.s.dispatches != 0 || s.s.modelCalls != 1 {
				t.Fatalf("unexpected effects: %+v", s.s)
			}
		})
	}
}

func TestCancelAndRevokeBlockEveryStageBeforeDispatch(t *testing.T) {
	stopped := []struct {
		name  string
		setup func(t *testing.T) *scenario
		steps []action
	}{
		{"after check", func(t *testing.T) *scenario {
			s := acceptedScenario(t)
			s.apply(proposeValid, checkArgs)
			return s
		}, []action{signScoped, deliverGood, resolveCopy, dispatchOnce, nextModel}},
		{"after sign", signedScenario, []action{deliverGood, deliverBadSignature, deliverWrongTenant, resolveCopy, dispatchOnce, nextModel}},
		{"after verify", func(t *testing.T) *scenario {
			s := signedScenario(t)
			s.apply(deliverGood)
			return s
		}, []action{resolveCopy, dispatchOnce, nextModel}},
		{"after resolve", func(t *testing.T) *scenario {
			s := signedScenario(t)
			s.apply(deliverGood, resolveCopy)
			return s
		}, []action{resolveCopy, dispatchOnce, nextModel}},
	}
	for _, tc := range stopped {
		for _, stop := range []action{cancelTurn, revoke} {
			t.Run(tc.name+"/"+string(stop), func(t *testing.T) {
				s := tc.setup(t)
				s.apply(stop)
				s.unchanged(tc.steps...)
				s.unchanged(accept, cancelTurn, revoke)
				if s.s.dispatches != 0 || s.s.modelCalls != 0 {
					t.Fatalf("unexpected effects: %+v", s.s)
				}
			})
		}
	}
}

func TestStopAfterDispatchAllowsProtectedResultButNotNextModel(t *testing.T) {
	for _, stop := range []action{cancelTurn, revoke} {
		t.Run(string(stop), func(t *testing.T) {
			s := dispatchedScenario(t)
			s.apply(stop)
			s.unchanged(dispatchOnce, nextModel)
			s.apply(returnResult, protectResult)
			s.unchanged(nextModel, dispatchOnce)
			if s.s.dispatches != 1 || s.s.modelCalls != 0 {
				t.Fatalf("unexpected effects: %+v", s.s)
			}
		})
	}
}

func TestNonForegroundOrUnprotectedRootsCannotStart(t *testing.T) {
	states := initialStates()
	for i := 1; i < len(states); i++ {
		s := &scenario{t: t, s: states[i]}
		s.unchanged(allInputs()...)
		if s.s.dispatches != 0 || s.s.modelCalls != 0 {
			t.Fatalf("root %d changed effects: %+v", i, s.s)
		}
	}
}
