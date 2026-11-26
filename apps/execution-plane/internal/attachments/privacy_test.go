package attachments

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPrepareForwardsAndConfirmsPrivacyPolicy(t *testing.T) {
	dictionary := map[string]string{"[EMAIL_1]": "alice@example.test"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request Request
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		if !request.Anonymize || request.Dictionary["[EMAIL_1]"] != "alice@example.test" {
			t.Fatalf("privacy request not forwarded: %+v", request)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": Prepared{ProjectID: "prj_test", APIKeyID: "key_test", InputID: "input", TurnID: "turn", Message: "Read", Input: "Read [EMAIL_1]", Anonymize: true}})
	}))
	defer server.Close()
	prepared, err := NewClient(server.URL, "fixture-token").Prepare(context.Background(), Request{ProjectID: "prj_test", APIKeyID: "key_test", Message: "Read", Key: "key", Anonymize: true, Dictionary: dictionary})
	if err != nil || !prepared.Anonymize {
		t.Fatalf("prepared=%+v error=%v", prepared, err)
	}

	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": Prepared{ProjectID: "prj_test", APIKeyID: "key_test", InputID: "input", TurnID: "turn", Message: "Read", Input: "Read", Anonymize: false}})
	})
	if _, err = NewClient(server.URL, "fixture-token").Prepare(context.Background(), Request{ProjectID: "prj_test", APIKeyID: "key_test", Message: "Read", Key: "key", Anonymize: true, Dictionary: dictionary}); err == nil {
		t.Fatal("unconfirmed privacy policy accepted")
	}

	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": Prepared{ProjectID: "prj_test", APIKeyID: "key_test", InputID: "input", TurnID: "turn", Message: "Read", Input: "Read", Anonymize: true}})
	})
	if _, err = NewClient(server.URL, "fixture-token").Prepare(context.Background(), Request{ProjectID: "prj_test", APIKeyID: "key_test", Message: "Read", Key: "key", Anonymize: false}); err == nil {
		t.Fatal("unexpected privacy policy upgrade accepted")
	}
}

func TestPrepareRejectsProtectedNativeAttachmentsAndKeepsUnprotected(t *testing.T) {
	manifest := []Manifest{{ID: "file_1", Name: "doc.pdf", MIME: "application/pdf", Mode: "native", Revision: 1, SHA256: strings.Repeat("a", 64), Bytes: 10}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request Request
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": Prepared{
			ProjectID: request.ProjectID,
			APIKeyID:  request.APIKeyID,
			InputID:   "input_1",
			TurnID:    "turn_1",
			Message:   request.Message,
			Input:     "Read attached",
			Manifest:  manifest,
			Anonymize: request.Anonymize,
		}})
	}))
	defer server.Close()
	client := NewClient(server.URL, "fixture-token")

	_, err := client.Prepare(context.Background(), Request{ProjectID: "prj_test", APIKeyID: "key_test", Message: "Read", IDs: []string{"file_1"}, Key: "k1", Anonymize: true})
	var failure *Error
	if !errors.As(err, &failure) || failure.Status != 422 || failure.Code != "attachment_native_anonymize_unsupported" {
		t.Fatalf("protected native attachment error = %v", err)
	}

	prepared, err := client.Prepare(context.Background(), Request{ProjectID: "prj_test", APIKeyID: "key_test", Message: "Read", IDs: []string{"file_1"}, Key: "k2", Anonymize: false})
	if err != nil {
		t.Fatalf("unprotected native attachment error = %v", err)
	}
	files := NativeFiles(prepared.ProjectID, prepared.APIKeyID, "wsp_1", "cht_1", prepared.InputID, prepared.Manifest)
	if len(files) != 1 || files[0].AttachmentID != "file_1" {
		t.Fatalf("unprotected native files = %+v", files)
	}
}
