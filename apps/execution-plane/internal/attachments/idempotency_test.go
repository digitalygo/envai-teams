package attachments

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestPrepareIdempotentReplayPreservesModeAndSeed(t *testing.T) {
	type requestRecord struct {
		request Request
	}
	var mu sync.Mutex
	requests := make([]requestRecord, 0, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request Request
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		requests = append(requests, requestRecord{request: request})
		count := len(requests)
		conflict := count > 1 && (request.Anonymize != requests[0].request.Anonymize || request.Dictionary["[EMAIL_1]"] != requests[0].request.Dictionary["[EMAIL_1]"] || request.Key != requests[0].request.Key)
		mu.Unlock()
		if conflict {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":{"code":"idempotency_conflict"}}`))
			return
		}
		prepared := Prepared{ProjectID: "prj_test", APIKeyID: "key_test", InputID: "input_1", TurnID: "turn_1", Message: request.Message, Input: "Read [EMAIL_1]", Manifest: []Manifest{{ID: "file_1", Name: "source.txt", Revision: 1, SHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}}, Anonymize: true, Accepted: count > 1}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": prepared})
	}))
	defer server.Close()
	client := NewClient(server.URL, "fixture-token")
	request := Request{ProjectID: "prj_test", APIKeyID: "key_test", Message: "Read alice@example.test", IDs: []string{"file_1"}, Key: "idem-1", Anonymize: true, Dictionary: map[string]string{"[EMAIL_1]": "alice@example.test"}}
	first, err := client.Prepare(context.Background(), request)
	if err != nil || first.TurnID != "turn_1" || first.Accepted || !first.Anonymize {
		t.Fatalf("first preparation = %+v error=%v", first, err)
	}
	second, err := client.Prepare(context.Background(), request)
	if err != nil || second.InputID != first.InputID || second.TurnID != first.TurnID || !second.Accepted || !second.Anonymize {
		t.Fatalf("replayed preparation = %+v error=%v", second, err)
	}
	mu.Lock()
	recorded := append([]requestRecord(nil), requests...)
	mu.Unlock()
	if len(recorded) != 2 || !recorded[0].request.Anonymize || !recorded[1].request.Anonymize || recorded[0].request.Dictionary["[EMAIL_1]"] != "alice@example.test" || recorded[1].request.Dictionary["[EMAIL_1]"] != "alice@example.test" || recorded[0].request.Key != "idem-1" || recorded[1].request.Key != "idem-1" {
		t.Fatalf("replay did not preserve mode and seed: %+v", recorded)
	}
	conflicting := request
	conflicting.Dictionary = map[string]string{"[EMAIL_1]": "mallory@example.test"}
	if _, err = client.Prepare(context.Background(), conflicting); err == nil {
		t.Fatal("conflicting seed replay was accepted")
	}
}
