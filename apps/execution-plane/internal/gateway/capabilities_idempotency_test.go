package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/attachments"
)

func TestCapabilitiesMessageIdempotencyGating(t *testing.T) {
	preparer := attachmentPrepareFunc(func(_ context.Context, request attachments.Request) (attachments.Prepared, error) {
		return attachments.Prepared{ProjectID: request.ProjectID, APIKeyID: request.APIKeyID, TurnID: "cmpl_stable", Message: request.Message, Input: request.Message, Accepted: true}, nil
	})
	cases := []struct {
		name               string
		api                *api
		target             string
		attachmentsEnabled string
		want               bool
		wantAttachments    bool
	}{
		{name: "v3 message inputs attachments disabled", api: &api{messageInputs: preparer}, target: "/api/v1/atp/v3/capabilities", attachmentsEnabled: "false", want: true, wantAttachments: false},
		{name: "v3 message inputs attachments enabled", api: &api{messageInputs: preparer}, target: "/api/v1/atp/v3/capabilities", attachmentsEnabled: "true", want: true, wantAttachments: true},
		{name: "v3 no resolver", api: &api{}, target: "/api/v1/atp/v3/capabilities", attachmentsEnabled: "false", want: false, wantAttachments: false},
		{name: "v3 attachments only", api: &api{attachments: preparer}, target: "/api/v1/atp/v3/capabilities", attachmentsEnabled: "true", want: false, wantAttachments: true},
		{name: "v2 message inputs", api: &api{messageInputs: preparer}, target: "/api/v1/capabilities", attachmentsEnabled: "false", want: false, wantAttachments: false},
		{name: "v2 no resolver", api: &api{}, target: "/api/v1/capabilities", attachmentsEnabled: "false", want: false, wantAttachments: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CHAT_ATTACHMENTS_ENABLED", tc.attachmentsEnabled)
			t.Setenv("WIKI_ENABLED", "false")
			recorder := httptest.NewRecorder()
			tc.api.capabilities(recorder, v3TestRequest(http.MethodGet, tc.target, nil))
			var response CapabilitiesResponse
			if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			got := slices.Contains(response.Features, "message_idempotency")
			if got != tc.want {
				t.Fatalf("message_idempotency = %v, want %v: %+v", got, tc.want, response)
			}
			gotAttachments := slices.Contains(response.Features, "chat_attachments")
			if gotAttachments != tc.wantAttachments {
				t.Fatalf("chat_attachments = %v, want %v: %+v", gotAttachments, tc.wantAttachments, response)
			}
			count := 0
			for _, feature := range response.Features {
				if feature == "message_idempotency" {
					count++
				}
			}
			if tc.want && count != 1 {
				t.Fatalf("message_idempotency count = %d, want 1", count)
			}
		})
	}
}
