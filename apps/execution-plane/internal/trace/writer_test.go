package trace

import (
	"context"
	"encoding/json"
	"regexp"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pashagolub/pgxmock/v4"
)

// TestSanitizeDropsContentAndKeepsMetadata verifies the payload whitelist:
// every content-bearing key is absent from the sanitized payload, at the top
// level and nested, while the metadata fields survive with their values.
func TestSanitizeDropsContentAndKeepsMetadata(t *testing.T) {
	t.Parallel()

	payload := map[string]any{
		"text":                     "final answer",
		"delta":                    "partial",
		"input":                    "user input",
		"output":                   "output",
		"result":                   "tool result",
		"arguments":                `{"path":"/x"}`,
		"args":                     `{"code":"x"}`,
		"plan":                     "the plan",
		"summary":                  "task summary",
		"new_context":              "compacted summary text",
		"content":                  "file content",
		"usage":                    map[string]any{"input_tokens": 5, "output_tokens": 3, "cost_usd": 0.0001, "tool_calls": 1, "summary": "leak"},
		"cost":                     0.0001,
		"cost_usd":                 0.0001,
		"finish_reason":            "stop",
		"code":                     "provider_error",
		"call_id":                  "call_1",
		"tool_name":                "delegate_task",
		"kind":                     "server",
		"status":                   "completed",
		"duration_ms":              int64(1200),
		"duration":                 2.5,
		"reason":                   "user_cancelled",
		"model":                    "openai/gpt-5",
		"name":                     "researcher",
		"role":                     "orchestrator",
		"mode":                     "foreground",
		"title":                    "task title",
		"parent_id":                "ag_p",
		"instance_id":              "ag_i",
		"child_instance_id":        "ag_c",
		"artifact_id":              "art_1",
		"media_type":               "image/png",
		"size":                     1024,
		"not_whitelisted_metadata": "dropped",
	}

	got := Sanitize(payload)

	// Content-bearing keys never survive, at any depth.
	excluded := []string{"text", "delta", "input", "output", "result", "arguments", "args", "plan", "summary", "new_context", "content"}
	assertNoKeys(t, got, excluded)

	// Metadata survives.
	for _, k := range []string{
		"usage", "cost", "cost_usd", "finish_reason", "code", "call_id",
		"tool_name", "kind", "status", "duration_ms", "duration", "reason",
		"model", "name", "role", "mode", "title", "parent_id", "instance_id",
		"child_instance_id", "artifact_id", "media_type", "size",
	} {
		if _, ok := got[k]; !ok {
			t.Errorf("Sanitize() dropped metadata key %q", k)
		}
	}
	// Non-whitelisted top-level keys are dropped.
	if _, ok := got["not_whitelisted_metadata"]; ok {
		t.Error("Sanitize() kept a non-whitelisted top-level key")
	}
	// Nested content under a kept key is removed while numbers survive.
	usage, ok := got["usage"].(map[string]any)
	if !ok {
		t.Fatal("Sanitize() dropped the usage object")
	}
	if usage["input_tokens"] != 5 || usage["cost_usd"] != 0.0001 {
		t.Errorf("usage = %+v, want numbers intact", usage)
	}
	for _, k := range excluded {
		if _, ok := usage[k]; ok {
			t.Errorf("excluded key %q survived inside usage", k)
		}
	}
}

func TestSanitizeReasoningEfforts(t *testing.T) {
	t.Parallel()
	for _, effort := range []string{"default", "none", "minimal", "low", "medium", "high", "xhigh", "max"} {
		got := Sanitize(map[string]any{"reasoning_effort": effort, "requested_reasoning_effort": effort, "input": "private"})
		if got["reasoning_effort"] != effort || got["requested_reasoning_effort"] != effort || len(got) != 2 {
			t.Errorf("valid reasoning effort lost: %q, got %v", effort, got)
		}
	}
	for _, effort := range []any{nil, "", "MAX", "private prompt", 42, true, map[string]any{"secret": "private"}, []any{"max"}} {
		got := Sanitize(map[string]any{"reasoning_effort": effort, "requested_reasoning_effort": effort})
		if len(got) != 0 {
			t.Errorf("invalid effort exposed: %v", got)
		}
	}
	if got := Sanitize(map[string]any{"usage": map[string]any{"reasoning_effort": map[string]any{"secret": "private"}}}); len(got["usage"].(map[string]any)) != 0 {
		t.Errorf("invalid nested effort exposed: %v", got)
	}
}

// assertNoKeys walks the value tree and fails when any excluded key exists.
func assertNoKeys(t *testing.T, v any, excluded []string) {
	t.Helper()
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			for _, e := range excluded {
				if k == e {
					t.Errorf("excluded key %q survived sanitization", k)
				}
			}
			assertNoKeys(t, val, excluded)
		}
	case []any:
		for _, val := range x {
			assertNoKeys(t, val, excluded)
		}
	}
}

// TestSanitizeNilAndEmpty verifies nil and empty payloads stay safe.
func TestSanitizeNilAndEmpty(t *testing.T) {
	t.Parallel()
	if got := Sanitize(nil); len(got) != 0 {
		t.Errorf("Sanitize(nil) = %+v, want empty", got)
	}
	if got := Sanitize(map[string]any{}); len(got) != 0 {
		t.Errorf("Sanitize(empty) = %+v, want empty", got)
	}
}

// TestSanitizeClientToolEvents verifies the metadata-only view of the
// agent.tool.request/result payloads: data.args, data.output and
// signature.sig are stripped (alg and kid survive) and the input payload is
// never mutated, so the buffer event used by SSE/replay stays intact.
func TestSanitizeClientToolEvents(t *testing.T) {
	t.Parallel()

	request := map[string]any{
		"call_id":   "tc_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		"tool_name": "send_email",
		"kind":      "client",
		"args":      map[string]any{"to": "user@example.com", "body": "secret body"},
		"signature": map[string]any{
			"alg": "EdDSA",
			"kid": "sig_01ARZ3NDEKTSV4RRFFQ69G5FAV",
			"sig": "c2lnbmF0dXJlLXBhcnQ",
		},
	}
	requestCopy := cloneForSanitizeTest(request)
	got := Sanitize(request)

	// The sanitizer never mutates the input (the buffer event stays intact).
	if !payloadsEqual(request, requestCopy) {
		t.Error("Sanitize() mutated its input payload")
	}
	if got["args"] != nil {
		t.Errorf("Sanitize() kept args: %v", got["args"])
	}
	if got["output"] != nil {
		t.Errorf("Sanitize() kept output: %v", got["output"])
	}
	sig, ok := got["signature"].(map[string]any)
	if !ok {
		t.Fatalf("Sanitize() dropped the signature block: %v", got)
	}
	if sig["alg"] != "EdDSA" || sig["kid"] != "sig_01ARZ3NDEKTSV4RRFFQ69G5FAV" {
		t.Errorf("signature = %v, want alg/kid kept", sig)
	}
	if sig["sig"] != nil {
		t.Errorf("Sanitize() kept signature.sig: %v", sig["sig"])
	}

	result := map[string]any{
		"call_id":  "tc_01ARZ3NDEKTSV4RRFFQ69G5FAV",
		"output":   `{"sent":true}`,
		"is_error": false,
	}
	gotResult := Sanitize(result)
	if gotResult["output"] != nil {
		t.Errorf("Sanitize() kept result output: %v", gotResult["output"])
	}
	if gotResult["is_error"] != false {
		t.Errorf("Sanitize() dropped/mutated is_error: %v", gotResult["is_error"])
	}
}

// cloneForSanitizeTest deep-copies a payload for the no-mutation assertion.
func cloneForSanitizeTest(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		switch t := v.(type) {
		case map[string]any:
			out[k] = cloneForSanitizeTest(t)
		case []any:
			cp := make([]any, len(t))
			copy(cp, t)
			out[k] = cp
		default:
			out[k] = v
		}
	}
	return out
}

// payloadsEqual compares two payload trees deeply.
func payloadsEqual(a, b map[string]any) bool {
	if len(a) != len(b) {
		return false
	}
	for k, va := range a {
		vb, ok := b[k]
		if !ok {
			return false
		}
		switch ta := va.(type) {
		case map[string]any:
			tb, ok := vb.(map[string]any)
			if !ok || !payloadsEqual(ta, tb) {
				return false
			}
		case []any:
			tb, ok := vb.([]any)
			if !ok || len(ta) != len(tb) {
				return false
			}
			for i := range ta {
				if ta[i] != tb[i] {
					return false
				}
			}
		default:
			if va != vb {
				return false
			}
		}
	}
	return true
}

// TestInsertSanitized verifies PGWriter.Insert writes the envelope columns
// and the sanitized metadata JSON, and that the persisted data never
// contains content-bearing keys. The id is generated by the writer, so the
// argument is matched with AnyArg.
func TestInsertSanitized(t *testing.T) {
	t.Parallel()

	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}
	w := NewPGWriter(mock)

	ts := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)
	// id is required: the chat reuses the event's evt_ id as the row id.
	id := "evt_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	turnID := "cmpl_01ARZ3NDEKTSV4RRFFQ69G5FAV"
	payload := map[string]any{
		"text":    "final answer",
		"delta":   "partial",
		"result":  "tool result",
		"summary": "subagent summary",
		"usage":   map[string]any{"input_tokens": 5, "output_tokens": 3, "cost_usd": 0.0001},
		"cost":    0.0001,
		"status":  "completed",
	}
	rec := Record{
		ID:            id,
		ProjectID:     "prj_1",
		APIKeyID:      "key_1",
		ActorAPIKeyID: "key_actor",
		ChatID:        "cht_1",
		WorkspaceID:   "wsp_1",
		Seq:           7,
		TurnID:        &turnID,
		Type:          "turn.completed",
		Ts:            ts,
		Agent:         json.RawMessage(`{"instance_id":"ag_1","name":"orchestrator","role":"orchestrator","parent_id":null}`),
		Data:          Sanitize(payload),
	}

	mock.ExpectExec(regexp.QuoteMeta(insertEvent)).
		WithArgs(
			id, "prj_1", "key_1", "key_actor", "cht_1", "wsp_1", int64(7), &turnID,
			"turn.completed", ts, json.RawMessage(`{"instance_id":"ag_1","name":"orchestrator","role":"orchestrator","parent_id":null}`),
			[]byte(`{"cost":0.0001,"status":"completed","usage":{"cost_usd":0.0001,"input_tokens":5,"output_tokens":3}}`),
		).
		WillReturnResult(pgconn.NewCommandTag("INSERT 0 1"))

	if err := w.Insert(context.Background(), rec); err != nil {
		t.Fatalf("Insert() error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db calls: %v", err)
	}
}

// TestInsertWritesEmptyDataObject verifies a payload with no metadata fields
// persists as an empty JSON object, never as JSON null, and a nil agent is
// written as SQL NULL.
func TestInsertWritesEmptyDataObject(t *testing.T) {
	t.Parallel()

	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}
	w := NewPGWriter(mock)

	rec := Record{
		ID:          "evt_x",
		ProjectID:   "prj_1",
		APIKeyID:    "key_1",
		ChatID:      "cht_1",
		WorkspaceID: "wsp_1",
		Seq:         1,
		Type:        "agent.text.delta",
		Ts:          time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC),
		Data:        Sanitize(map[string]any{"delta": "partial text"}),
	}

	mock.ExpectExec(regexp.QuoteMeta(insertEvent)).
		WithArgs(
			"evt_x", "prj_1", "key_1", "", "cht_1", "wsp_1", int64(1), (*string)(nil),
			"agent.text.delta", rec.Ts, nil, []byte(`{}`),
		).
		WillReturnResult(pgconn.NewCommandTag("INSERT 0 1"))

	if err := w.Insert(context.Background(), rec); err != nil {
		t.Fatalf("Insert() error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db calls: %v", err)
	}
}

// TestInsertDBError propagates the database error so the async writer can
// drop and count it.
func TestInsertDBError(t *testing.T) {
	t.Parallel()

	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}
	w := NewPGWriter(mock)

	rec := Record{ID: "evt_x", ProjectID: "prj_1", APIKeyID: "key_1", ChatID: "c", WorkspaceID: "w", Seq: 2, Type: "ping", Ts: time.Now(), Data: map[string]any{}}
	mock.ExpectExec(regexp.QuoteMeta(insertEvent)).
		WithArgs("evt_x", "prj_1", "key_1", "", "c", "w", int64(2), (*string)(nil), "ping", rec.Ts, nil, []byte(`{}`)).
		WillReturnError(context.DeadlineExceeded)

	if err := w.Insert(context.Background(), rec); err == nil {
		t.Fatal("Insert() error = nil, want a propagated db error")
	}
}

// TestInsertRequiresID verifies a record without an id is rejected before
// any SQL is issued (the chat layer always provides the event id).
func TestInsertRequiresID(t *testing.T) {
	t.Parallel()

	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}
	w := NewPGWriter(mock)
	rec := Record{ChatID: "c", WorkspaceID: "w", Seq: 1, Type: "x", Ts: time.Now(), Data: map[string]any{}}
	if err := w.Insert(context.Background(), rec); err == nil {
		t.Fatal("Insert() with empty id error = nil, want an error")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db calls: %v", err)
	}
}

func TestInsertRequiresProjectKeyAttribution(t *testing.T) {
	t.Parallel()
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatalf("pgxmock.NewPool() error = %v", err)
	}
	writer := NewPGWriter(mock)
	if err := writer.Insert(context.Background(), Record{ID: "evt_test"}); err == nil {
		t.Fatal("Insert() without project/key attribution succeeded")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unexpected db calls: %v", err)
	}
}
