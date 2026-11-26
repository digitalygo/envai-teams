package usage

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

type memoryRecorder struct {
	Begins    int
	Finishes  int
	FailBegin bool
	Failures  int
	Last      Observation
}

func (r *memoryRecorder) Begin(context.Context, Intent) error {
	r.Begins++
	if r.FailBegin {
		return errors.New("offline")
	}
	return nil
}
func (r *memoryRecorder) Finish(_ context.Context, _ Intent, observation Observation) error {
	r.Finishes++
	r.Last = observation
	if r.Finishes <= r.Failures {
		return errors.New("offline")
	}
	return nil
}
func testScope() Scope {
	return Scope{ProjectID: "prj_test", APIKeyID: "key_test", WorkspaceID: "workspace", OriginType: "turn", OriginID: "turn", Purpose: "orchestrator", ChatID: "chat"}
}
func TestPrepareAndComplete(t *testing.T) {
	ctx := WithScope(context.Background(), testScope())
	recorder := &memoryRecorder{Failures: 2}
	ctx = WithPurpose(ctx, "compaction", "agent")
	scope, ok := FromContext(ctx)
	if !ok || scope.Purpose != "compaction" || scope.ChatID != "chat" || scope.AgentID != "agent" {
		t.Fatal(scope)
	}
	intent, err := Prepare(ctx, recorder, "openrouter", "account", "model", "logical")
	if err != nil || intent.ID == "" || intent.AttemptID == "" || intent.LogicalRequestID != "logical" {
		t.Fatal(intent, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err = Complete(cancelled, recorder, intent, Observation{Status: "completed"}); err != nil {
		t.Fatal(err)
	}
	if recorder.Begins != 1 || recorder.Finishes != 3 || recorder.Last.FinishedAt.IsZero() {
		t.Fatal(recorder)
	}
	recorder.Failures = 10
	if err = Complete(ctx, recorder, intent, Observation{Status: "outcome_unknown"}); !errors.Is(err, ErrPending) {
		t.Fatal(err)
	}
}
func TestPrepareFailsClosed(t *testing.T) {
	for _, scope := range []Scope{{}, {ProjectID: "a", WorkspaceID: "b", OriginType: "arbitrary", OriginID: "c", Purpose: "d"}} {
		if _, err := Prepare(WithScope(context.Background(), scope), &memoryRecorder{}, "p", "a", "m", ""); !errors.Is(err, ErrUntracked) {
			t.Fatal(err)
		}
	}
	if _, err := Prepare(context.Background(), nil, "p", "a", "m", ""); !errors.Is(err, ErrUntracked) {
		t.Fatal(err)
	}
	if _, err := Prepare(WithScope(context.Background(), testScope()), &memoryRecorder{FailBegin: true}, "p", "a", "m", ""); !errors.Is(err, ErrUntracked) {
		t.Fatal(err)
	}
	intent, err := Prepare(WithScope(context.Background(), testScope()), &memoryRecorder{}, "p", "a", "m", "")
	if err != nil || intent.LogicalRequestID != intent.ID {
		t.Fatal(err)
	}
}
func TestDecimalAndIDs(t *testing.T) {
	for _, test := range []struct{ raw, want string }{{"0", "0.000000000000"}, {"0.00000000123", "0.000000001230"}, {"1e-8", "0.000000010000"}, {"12.34", "12.340000000000"}} {
		value, err := Decimal(json.Number(test.raw))
		if err != nil || value == nil || *value != test.want {
			t.Fatalf("%s %v %v", test.raw, value, err)
		}
	}
	if value, err := Decimal(""); err != nil || value != nil {
		t.Fatal(value, err)
	}
	for _, raw := range []string{"-1", "invalid", "NaN"} {
		if _, err := Decimal(json.Number(raw)); err == nil {
			t.Fatal(raw)
		}
	}
	seen := map[string]bool{}
	for n := 0; n < 1000; n++ {
		id := ID("ainv_")
		if len(id) != 31 || seen[id] || id[5] > '7' {
			t.Fatal(id)
		}
		seen[id] = true
	}
	_ = time.Now()
}

func TestClassificationScope(t *testing.T) {
	scope := testScope()
	scope.OriginType = "classification"
	scope.OriginID = "cls_request"
	scope.Purpose = "phase_classification"
	recorder := &memoryRecorder{}
	intent, err := Prepare(WithScope(context.Background(), scope), recorder, "openrouter", "account", "model", "request_1")
	if err != nil {
		t.Fatal(err)
	}
	if intent.Scope.OriginType != "classification" || intent.LogicalRequestID != "request_1" {
		t.Fatal(intent)
	}
}
