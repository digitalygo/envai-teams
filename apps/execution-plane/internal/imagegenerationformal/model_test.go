package imagegenerationformal

import "testing"

func TestFrozenPrices(t *testing.T) {
	for _, other := range []string{"certain", "pricedZero", "pricedFailure", "pricedSuccess"} {
		amount := map[string]int{"certain": 0, "pricedZero": 0, "pricedFailure": 2, "pricedSuccess": 3}[other]
		var state fallback
		for _, input := range []string{"pin", "certain", other, "terminal", "freeze", "settle", "lateFirst", "freeze", "settle"} {
			state, _ = fallbackStep(state, input)
			if input == "settle" && (!state.known || state.amount != amount) {
				t.Fatalf("%s: expected %d, got %+v", other, amount, state)
			}
		}
		if supplierPrice(state.attempts[0], false) != -1 || supplierPrice(state.attempts[0], state.late&1 != 0) != 7 {
			t.Fatalf("missing change in supplier evidence: %+v", state)
		}
	}
}

func TestInterruptedDispatchAndReclaim(t *testing.T) {
	var state webhook
	claims := 0
	for _, input := range []string{"callback", "interrupt", "age", "recover", "claim", "claim", "age", "claim", "finish", "poll"} {
		var out effects
		state, out = webhookStep(state, input)
		if out.claimed {
			claims++
		}
	}
	if claims != 2 || state.winner != "worker" || state.finalizations != 1 || state.event != "accepted" {
		t.Fatalf("unexpected result: %+v", state)
	}
}
