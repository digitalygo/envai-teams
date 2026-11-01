package decisions

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

func TestRequestChoiceLimitAccepts255AndRejects256BeforeHTTP(t *testing.T) {
	criteria := make(map[string]string, MaxChoices)
	for index := 0; index < MaxChoices; index++ {
		choice := "category_" + strconv.Itoa(index)
		criteria[choice] = choice
	}
	request := Request{State: "complete source", Questions: map[string]Question{"source": {Type: "choice", Instructions: "Choose", Criteria: criteria}}}
	if err := request.Validate(); err != nil {
		t.Fatalf("255 choices rejected: %v", err)
	}

	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		calls++
	}))
	defer server.Close()
	criteria["category_255"] = "category_255"
	if err := request.Validate(); err == nil {
		t.Fatal("256 choices accepted")
	}
	if _, err := NewClient("fixture-key", server.URL, "fixture-account", "", nil).Decide(context.Background(), request); err == nil {
		t.Fatal("invalid choice request reached provider")
	}
	if calls != 0 {
		t.Fatalf("HTTP calls=%d, want 0", calls)
	}
}
