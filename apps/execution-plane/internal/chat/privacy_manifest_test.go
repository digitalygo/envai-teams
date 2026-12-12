package chat

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

func TestAnonymizedAttachmentManifestAllowsAndSanitizesKnownConversionMetadata(t *testing.T) {
	provider := &chatPrivacyProvider{}
	_, currentChat, capture, _ := newPrivacyChat(t, provider, "success", nil)
	prepared := attachments.Prepared{
		ProjectID: testProjectID,
		APIKeyID:  testAPIKeyID,
		InputID:   "input_valid_conversion",
		TurnID:    "cmpl_validconversion",
		Message:   "Summarize attachments",
		Input:     "Summarize attachments",
		Manifest: []attachments.Manifest{
			{
				ID:       "file_text",
				Name:     "report.txt",
				Revision: 1,
				SHA256:   strings.Repeat("a", 64),
				Bytes:    128,
				Conversion: map[string]any{
					"converter":            "native_text",
					"version":              1,
					"encoding":             "utf-8",
					"bom_removed_bytes":    float64(3),
					"newline_policy":       "preserved",
					"complete":             true,
					"extracted_text":       "Contact alice@example.test",
					"resolved_model":       nil,
					"column_counts":        []any{float64(2), float64(3)},
					"source_audio_codecs":  []string{"flac"},
					"language_probability": 0.98,
				},
			},
			{
				ID:       "file_ocr",
				Name:     "scan.pdf",
				Revision: 2,
				SHA256:   strings.Repeat("b", 64),
				Bytes:    512,
				Conversion: map[string]any{
					"converter":                "mistral_ocr",
					"version":                  "1",
					"complete":                 true,
					"requested_model":          "mistral-ocr-4-1",
					"resolved_model":           "mistral-ocr-4-1",
					"pages":                    4,
					"images_embedded":          1,
					"image_policy":             "embedded_data_uri",
					"first_page_index":         0,
					"source_audio_channels":    []any{float64(1), nil},
					"source_audio_start_times": []any{"0.0", 1.5},
				},
			},
		},
	}

	if err := currentChat.StartAnonymizedTurn(testAuthContext(), prepared.Message, nil, &prepared); err != nil {
		t.Fatalf("StartAnonymizedTurn() error = %v", err)
	}
	started := waitForEventType(t, currentChat, orchestrator.EventTurnStarted)
	waitForEventType(t, currentChat, orchestrator.EventTurnCompleted)

	if capture.calls == 0 {
		t.Fatal("provider did not receive the valid protected attachment turn")
	}
	encoded, err := json.Marshal(started.Payload["attachments"])
	if err != nil {
		t.Fatalf("json.Marshal(attachments) error = %v", err)
	}
	wire := string(encoded)
	if strings.Contains(wire, "alice@example.test") {
		t.Fatalf("turn.started.attachments leaked raw PII: %s", wire)
	}
	if !strings.Contains(wire, `"converter":"native_text"`) || !strings.Contains(wire, `"converter":"mistral_ocr"`) {
		t.Fatalf("turn.started.attachments lost required conversion metadata: %s", wire)
	}
}

func TestAnonymizedAttachmentManifestRejectsUnsafeConversionMetadata(t *testing.T) {
	cases := []struct {
		name       string
		conversion map[string]any
	}{
		{
			name:       "arbitrary key",
			conversion: map[string]any{"arbitrary_key": "value"},
		},
		{
			name:       "pii in arbitrary key",
			conversion: map[string]any{"alice@example.test": "ok"},
		},
		{
			name:       "nested arbitrary object",
			conversion: map[string]any{"nested": map[string]any{"secret": "alice@example.test"}},
		},
		{
			name:       "data uri in allowed string",
			conversion: map[string]any{"extracted_text": "data:text/plain;base64,SGVsbG8="},
		},
		{
			name:       "long base64 payload in allowed string",
			conversion: map[string]any{"extracted_text": strings.Repeat("QUJD", 32)},
		},
		{
			name:       "invalid utf8 in allowed string",
			conversion: map[string]any{"converter": string([]byte{0xff})},
		},
		{
			name:       "unsafe long integer",
			conversion: map[string]any{"pages": int64(4111111111111111)},
		},
		{
			name:       "unsafe scientific float",
			conversion: map[string]any{"pages": 1e15},
		},
		{
			name:       "unsafe json number",
			conversion: map[string]any{"pages": json.Number("5551234567")},
		},
		{
			name:       "nan probability",
			conversion: map[string]any{"language_probability": math.NaN()},
		},
		{
			name:       "inf probability",
			conversion: map[string]any{"language_probability": math.Inf(1)},
		},
		{
			name:       "negative integer field",
			conversion: map[string]any{"pages": -1},
		},
		{
			name:       "fractional float in integer field",
			conversion: map[string]any{"pages": 1.5},
		},
		{
			name:       "unsafe number inside column_counts",
			conversion: map[string]any{"column_counts": []int{3, 4111111111111111}},
		},
		{
			name:       "wrong type for string field",
			conversion: map[string]any{"converter": map[string]any{"name": "native_text"}},
		},
		{
			name:       "wrong type for bool field",
			conversion: map[string]any{"complete": "true"},
		},
		{
			name:       "wrong type for integer field",
			conversion: map[string]any{"pages": "4"},
		},
		{
			name:       "wrong element type in string slice",
			conversion: map[string]any{"source_audio_codecs": []any{map[string]any{"bad": 1}}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			provider := &chatPrivacyProvider{}
			_, currentChat, capture, _ := newPrivacyChat(t, provider, "success", nil)
			prepared := attachments.Prepared{
				ProjectID: testProjectID,
				APIKeyID:  testAPIKeyID,
				InputID:   "input_bad_conversion",
				TurnID:    "cmpl_badconversion",
				Message:   "Read the attachment",
				Input:     "Read the attachment",
				Manifest: []attachments.Manifest{{
					ID:         "file_1",
					Name:       "doc.txt",
					Revision:   1,
					SHA256:     strings.Repeat("a", 64),
					Bytes:      64,
					Conversion: tc.conversion,
				}},
			}

			if err := currentChat.StartAnonymizedTurn(testAuthContext(), prepared.Message, nil, &prepared); err != nil {
				t.Fatalf("StartAnonymizedTurn() error = %v", err)
			}
			terminal := waitForEventType(t, currentChat, orchestrator.EventTurnFailed)
			started := waitForEventType(t, currentChat, orchestrator.EventTurnStarted)

			if terminal.Payload["code"] != "pii_preflight_failed" {
				t.Fatalf("terminal code = %v, want pii_preflight_failed", terminal.Payload["code"])
			}
			if started.Payload["input"] != "" {
				t.Fatalf("turn.started input = %v, want empty on failed preflight", started.Payload["input"])
			}
			if _, hasAttachments := started.Payload["attachments"]; hasAttachments {
				t.Fatalf("turn.started emitted attachments on failed preflight: %+v", started.Payload["attachments"])
			}
			if capture.calls != 0 {
				t.Fatalf("provider calls = %d, want 0", capture.calls)
			}
		})
	}
}

func TestUnprotectedAttachmentManifestPreservesConversionMetadata(t *testing.T) {
	provider := &chatPrivacyProvider{}
	_, currentChat, capture, _ := newPrivacyChat(t, provider, "success", nil)
	prepared := attachments.Prepared{
		ProjectID: testProjectID,
		APIKeyID:  testAPIKeyID,
		InputID:   "input_unprotected",
		TurnID:    "cmpl_unprotected",
		Message:   "Read notes",
		Input:     "Read notes",
		Manifest: []attachments.Manifest{{
			ID:         "file_1",
			Name:       "notes.txt",
			Revision:   1,
			SHA256:     strings.Repeat("c", 64),
			Bytes:      32,
			Conversion: map[string]any{"converter": "native_text", "custom_meta": "kept", "count": 2},
		}},
	}

	if err := currentChat.StartPreparedTurn(testAuthContext(), prepared); err != nil {
		t.Fatalf("StartPreparedTurn() error = %v", err)
	}
	started := waitForEventType(t, currentChat, orchestrator.EventTurnStarted)
	waitForEventType(t, currentChat, orchestrator.EventTurnCompleted)

	if capture.calls == 0 {
		t.Fatal("provider did not receive unprotected turn")
	}
	encoded, err := json.Marshal(started.Payload["attachments"])
	if err != nil {
		t.Fatalf("json.Marshal(attachments) error = %v", err)
	}
	if !strings.Contains(string(encoded), `"custom_meta":"kept"`) {
		t.Fatalf("unprotected turn altered conversion metadata: %s", encoded)
	}
}

func TestProtectManifestHandlesNumericAndSliceShapes(t *testing.T) {
	provider := &chatPrivacyProvider{}
	_, currentChat, _, _ := newPrivacyChat(t, provider, "success", nil)
	turnCtx := testAuthContext()
	prepared := attachments.Prepared{
		ProjectID: testProjectID,
		APIKeyID:  testAPIKeyID,
		InputID:   "input_shapes",
		TurnID:    "cmpl_shapes",
		Message:   "Inspect shapes",
		Input:     "Inspect shapes",
		Manifest: []attachments.Manifest{{
			ID:       "file_shapes",
			Name:     "audio.mp3",
			MIME:     "audio/mpeg",
			Revision: 1,
			SHA256:   strings.Repeat("d", 64),
			Bytes:    128,
			Conversion: map[string]any{
				"converter":                "elevenlabs_scribe",
				"version":                  json.Number("1"),
				"pages":                    uint64(2),
				"word_count":               int32(42),
				"images_embedded":          int64(0),
				"language_probability":     float32(0.95),
				"column_counts":            []int{1, 2},
				"source_audio_channels":    []int64{1, 2},
				"source_audio_codecs":      []any{"mp3"},
				"source_audio_start_times": []float64{0.0, 12.5},
			},
		}},
	}

	if err := currentChat.StartAnonymizedTurn(turnCtx, prepared.Message, nil, &prepared); err != nil {
		t.Fatalf("StartAnonymizedTurn() error = %v", err)
	}
	started := waitForEventType(t, currentChat, orchestrator.EventTurnStarted)
	waitForEventType(t, currentChat, orchestrator.EventTurnCompleted)
	if _, ok := started.Payload["attachments"]; !ok {
		t.Fatal("turn.started missing sanitized attachments")
	}
}
