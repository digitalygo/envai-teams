package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCapabilitiesIncludesRestoreAndFork(t *testing.T) {
	a := &api{}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/capabilities", nil)
	a.capabilities(rec, req)

	var body struct {
		Features []string `json:"features"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode capabilities: %v", err)
	}
	got := make(map[string]bool, len(body.Features))
	for _, f := range body.Features {
		got[f] = true
	}
	if !got["restore"] {
		t.Error("capabilities features missing restore")
	}
	if !got["fork"] {
		t.Error("capabilities features missing fork")
	}
}
