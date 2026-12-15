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

func TestFallbackPurge(t *testing.T) {
	for _, tc := range []struct {
		name, other string
		live        []string
		want        fallbackEffects
	}{
		{"first charge", "pricedSuccess", []string{"freeze"}, fallbackEffects{resolved: true, debit: 3}},
		{"late absorbed price", "pricedFailure", []string{"freeze", "lateFirst", "loseKey"}, fallbackEffects{resolved: true, debit: 2}},
		{"known zero", "certain", []string{"freeze", "lateSecond"}, fallbackEffects{resolved: true}},
		{"already accounted", "pricedSuccess", []string{"freeze", "settle", "settle"}, fallbackEffects{}},
		{"missed freeze", "pricedSuccess", nil, fallbackEffects{unknownHold: true}},
		{"ambiguous", "ambiguous", []string{"freeze"}, fallbackEffects{unknownHold: true}},
		{"lost before freeze", "pricedSuccess", []string{"loseKey", "freeze"}, fallbackEffects{unknownHold: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var state fallback
			for _, input := range []string{"pin", "certain", tc.other, "terminal"} {
				state, _ = fallbackStep(state, input)
			}
			if next, out := fallbackStep(state, "read"); next != state || !out.read {
				t.Fatal("expected live status")
			}
			for _, input := range tc.live {
				next, out := fallbackStep(state, input)
				if input == "settle" && (!out.resolved || out.debit != 3-state.amount) {
					t.Fatalf("unexpected live settlement: %+v", out)
				}
				state = next
			}
			state, _ = fallbackStep(state, "expire")
			for _, input := range []string{"read", "settle", "freeze", "lateFirst", "terminal"} {
				if next, out := fallbackStep(state, input); next != state || out != (fallbackEffects{}) {
					t.Fatalf("%s after expiry: %+v %+v", input, next, out)
				}
			}
			deleted, out := fallbackStep(state, "purge")
			if deleted != (fallback{expired: true, purged: true}) || out != tc.want {
				t.Fatalf("unexpected purge: %+v %+v", deleted, out)
			}
			for _, input := range fallbackInputs {
				if next, out := fallbackStep(deleted, input); next != deleted || out != (fallbackEffects{}) {
					t.Fatalf("%s after deletion: %+v %+v", input, next, out)
				}
			}
		})
	}
}

func TestExpiryBeforeDispatchRecheck(t *testing.T) {
	committed, out := webhookStep(webhook{}, "callback")
	if committed != (webhook{event: "queued", pending: true}) || out != (effects{}) {
		t.Fatalf("unexpected commit: %+v %+v", committed, out)
	}
	expired, out := webhookStep(committed, "expire")
	if expired != (webhook{event: "queued", pending: true, expired: true}) || out != (effects{}) {
		t.Fatalf("unexpected expiry: %+v %+v", expired, out)
	}
	for _, input := range []string{"dispatch", "dispatchError"} {
		after, out := webhookStep(expired, input)
		if after != (webhook{event: "queued", expired: true}) || out != (effects{reply: "ok"}) {
			t.Fatalf("%s after expiry: %+v %+v", input, after, out)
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
