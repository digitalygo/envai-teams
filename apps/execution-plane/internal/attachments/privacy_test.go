package attachments

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
		_ = json.NewEncoder(w).Encode(map[string]any{"data": Prepared{InputID: "input", TurnID: "turn", Message: "Read", Input: "Read [EMAIL_1]", Anonymize: true}})
	}))
	defer server.Close()
	prepared, err := NewClient(server.URL, "fixture-token").Prepare(context.Background(), Request{Message: "Read", Key: "key", Anonymize: true, Dictionary: dictionary})
	if err != nil || !prepared.Anonymize {
		t.Fatalf("prepared=%+v error=%v", prepared, err)
	}

	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": Prepared{InputID: "input", TurnID: "turn", Message: "Read", Input: "Read"}})
	})
	if _, err = NewClient(server.URL, "fixture-token").Prepare(context.Background(), Request{Message: "Read", Key: "key", Anonymize: true, Dictionary: dictionary}); err == nil {
		t.Fatal("unconfirmed privacy policy accepted")
	}
}
