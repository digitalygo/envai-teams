package imagegen

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testGeneration = "igr_01234567890123456789012345"
const testArtifact = "art_01234567890123456789012345"

var testExpiry = time.Now().Add(time.Hour).UTC().Truncate(time.Second)

func testRequest() Request {
	return Request{Model: "google/nano-banana-2", Prompt: "a tree", ProjectID: "p", APIKeyID: "k", TurnID: "t", AgentInstanceID: "a", CallID: "c"}
}

func fixture(status string) string {
	return fmt.Sprintf(`{"data":{"id":%q,"status":%q,"expires_at":%q,"files":[{"artifact_id":%q,"mime_type":"image/png","size":10,"download_url":"https://private.example/secret"}],"result":{"prompt":"secret"},"cost_usd":42}}`, testGeneration, status, testExpiry.Format(time.RFC3339), testArtifact)
}

func serverClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return NewClient(Config{ControlPlaneBaseURL: server.URL, WebhookURL: "https://callback.example/images", PollInterval: time.Millisecond, Timeout: time.Second}, server.Client())
}

func TestGeneratePollsAuthoritativeStatus(t *testing.T) {
	gets := 0
	var keys []string
	c := serverClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Error("missing bearer")
		}
		if r.Method == http.MethodPost {
			keys = append(keys, r.Header.Get("Idempotency-Key"))
			var data map[string]any
			if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
				t.Fatal(err)
			}
			if data["webhook_url"] != "https://callback.example/images" || data["ProjectID"] != nil {
				t.Errorf("unexpected payload: %v", data)
			}
			w.WriteHeader(202)
			_, _ = fmt.Fprint(w, fixture("accepted"))
			return
		}
		if r.URL.Path != "/api/v1/images/generations/"+testGeneration {
			t.Error(r.URL.Path)
		}
		gets++
		status := "succeeded"
		if gets == 1 {
			status = "processing"
		}
		_, _ = fmt.Fprint(w, fixture(status))
	})
	for i := 0; i < 2; i++ {
		result, err := c.Generate(context.Background(), "secret", testRequest())
		if err != nil || result.GenerationID != testGeneration || len(result.Artifacts) != 1 {
			t.Fatalf("%+v %v", result, err)
		}
		if result.CostUSD != nil {
			t.Fatal("image billing must not be charged to turn")
		}
		data, _ := json.Marshal(result)
		if strings.Contains(string(data), "secret") || strings.Contains(string(data), "download_url") {
			t.Fatal("private payload leaked")
		}
	}
	if len(keys) != 2 || len(keys[0]) != 64 || keys[0] != keys[1] {
		t.Fatal(keys)
	}
	req := testRequest()
	req.CallID = "different"
	if _, err := c.Generate(context.Background(), "secret", req); err != nil {
		t.Fatal(err)
	}
	if keys[2] == keys[0] {
		t.Fatal("tool calls share idempotency key")
	}
}

func TestGenerateValidationAndConfiguration(t *testing.T) {
	configs := []Config{{}, {ControlPlaneBaseURL: "https://cp", WebhookURL: "http://hook"}, {ControlPlaneBaseURL: "https://u:p@cp", WebhookURL: "https://hook"}, {ControlPlaneBaseURL: "https://cp?q=1", WebhookURL: "https://hook"}}
	for _, config := range configs {
		if _, err := NewClient(config, nil).Generate(context.Background(), "x", testRequest()); !errors.Is(err, ErrUnavailable) {
			t.Fatal(err)
		}
	}
	var c *Client
	if _, err := c.Generate(context.Background(), "", Request{}); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	c = serverClient(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected HTTP") })
	for _, field := range []string{"bearer", "model", "prompt", "project", "key", "turn", "agent", "call"} {
		req := testRequest()
		bearer := "x"
		switch field {
		case "bearer":
			bearer = ""
		case "model":
			req.Model = " "
		case "prompt":
			req.Prompt = " "
		case "project":
			req.ProjectID = ""
		case "key":
			req.APIKeyID = ""
		case "turn":
			req.TurnID = ""
		case "agent":
			req.AgentInstanceID = ""
		case "call":
			req.CallID = ""
		}
		if _, err := c.Generate(context.Background(), bearer, req); !errors.Is(err, ErrRequest) {
			t.Fatalf("%s: %v", field, err)
		}
	}
}

func TestGenerateFailureStates(t *testing.T) {
	for _, status := range []string{"failed", "cancelled", "invented"} {
		t.Run(status, func(t *testing.T) {
			c := serverClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					w.WriteHeader(202)
					_, _ = fmt.Fprint(w, fixture("accepted"))
					return
				}
				_, _ = fmt.Fprint(w, fixture(status))
			})
			_, err := c.Generate(context.Background(), "x", testRequest())
			if err == nil {
				t.Fatal("expected failure")
			}
		})
	}
	c := serverClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(202)
		}
		_, _ = fmt.Fprint(w, fixture("queued"))
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Generate(ctx, "x", testRequest()); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	c.config.Timeout = 5 * time.Millisecond
	c.config.PollInterval = time.Second
	if _, err := c.Generate(context.Background(), "x", testRequest()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestStatusValidation(t *testing.T) {
	for _, mutation := range []string{"expired", "id", "artifact", "size", "mime", "duplicate", "empty", "pending", "ok"} {
		t.Run(mutation, func(t *testing.T) {
			body := fixture("succeeded")
			switch mutation {
			case "expired":
				body = strings.ReplaceAll(body, testExpiry.Format(time.RFC3339), time.Now().Add(-time.Hour).Format(time.RFC3339))
			case "id":
				body = strings.ReplaceAll(body, testGeneration, "wrong")
			case "artifact":
				body = strings.ReplaceAll(body, testArtifact, "wrong")
			case "size":
				body = strings.ReplaceAll(body, `"size":10`, `"size":-1`)
			case "mime":
				body = strings.ReplaceAll(body, `"mime_type":"image/png"`, `"mime_type":""`)
			case "duplicate":
				var data map[string]any
				if err := json.Unmarshal([]byte(body), &data); err != nil {
					t.Fatal(err)
				}
				v := data["data"].(map[string]any)
				files := v["files"].([]any)
				v["files"] = append(files, files[0])
				encoded, _ := json.Marshal(data)
				body = string(encoded)
			case "empty":
				body = strings.ReplaceAll(body, `"files":`, `"ignored_files":`)
			case "pending":
				body = fixture("processing")
			}
			c := serverClient(t, func(w http.ResponseWriter, r *http.Request) { _, _ = fmt.Fprint(w, body) })
			result, _, err := c.status(context.Background(), "x", testGeneration)
			if mutation == "ok" || mutation == "empty" || mutation == "pending" {
				if err != nil {
					t.Fatal(err)
				}
				if result.GenerationID != testGeneration {
					t.Fatal(result)
				}
			} else if err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestHTTPFailuresAreSanitized(t *testing.T) {
	for _, code := range []int{301, 401, 403, 404, 409, 422, 500, 200} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			c := serverClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Location", "https://secret.example")
				w.WriteHeader(code)
				_, _ = fmt.Fprint(w, "secret-provider-payload")
			})
			_, err := c.Generate(context.Background(), "secret-bearer", testRequest())
			if err == nil || strings.Contains(err.Error(), "secret") {
				t.Fatal(err)
			}
		})
	}
	for _, body := range []string{"invalid-json", strings.Repeat("x", (2<<20)+1), `{"data":{"id":"bad"}}`} {
		c := serverClient(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(202); _, _ = fmt.Fprint(w, body) })
		if _, err := c.Generate(context.Background(), "x", testRequest()); err == nil {
			t.Fatal("expected error")
		}
	}
	c := NewClient(Config{ControlPlaneBaseURL: "http://127.0.0.1:1", WebhookURL: "https://callback.example"}, nil)
	if _, err := c.Generate(context.Background(), "secret", testRequest()); !errors.Is(err, ErrRequest) || strings.Contains(err.Error(), "127.") {
		t.Fatal(err)
	}
}

func TestGenerateDoesNotAcceptResultImageURLs(t *testing.T) {
	c := serverClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.WriteHeader(202)
			_, _ = fmt.Fprint(w, fixture("accepted"))
			return
		}
		_, _ = fmt.Fprintf(w, `{"data":{"id":%q,"status":"succeeded","expires_at":%q,"result":{"images":[{"url":"https://example.invalid/secret"}]}}}`, testGeneration, testExpiry.Format(time.RFC3339))
	})
	if _, err := c.Generate(context.Background(), "x", testRequest()); !errors.Is(err, ErrRequest) {
		t.Fatal(err)
	}
}

func TestAcceptedErrorsPreserveSafeReference(t *testing.T) {
	for _, kind := range []string{"http", "malformed", "failed", "cancelled", "unknown", "empty", "extended", "timeout"} {
		t.Run(kind, func(t *testing.T) {
			c := serverClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					w.WriteHeader(202)
					_, _ = fmt.Fprint(w, fixture("accepted"))
					return
				}
				switch kind {
				case "http":
					w.WriteHeader(503)
					_, _ = fmt.Fprint(w, "secret-provider-error")
				case "malformed":
					_, _ = fmt.Fprint(w, "not json")
				case "extended":
					_, _ = fmt.Fprint(w, strings.ReplaceAll(fixture("succeeded"), testExpiry.Format(time.RFC3339), testExpiry.Add(time.Hour).Format(time.RFC3339)))
				case "empty":
					_, _ = fmt.Fprint(w, strings.ReplaceAll(fixture("succeeded"), `"files":`, `"ignored":`))
				case "timeout":
					_, _ = fmt.Fprint(w, fixture("processing"))
				default:
					_, _ = fmt.Fprint(w, fixture(kind))
				}
			})
			if kind == "timeout" {
				c.config.Timeout = 5 * time.Millisecond
				c.config.PollInterval = time.Second
			}
			_, err := c.Generate(context.Background(), "x", testRequest())
			var accepted *AcceptedError
			if !errors.As(err, &accepted) || accepted.GenerationID != testGeneration || !accepted.ExpiresAt.Equal(testExpiry) {
				t.Fatalf("reference missing: %v", err)
			}
			if strings.Contains(err.Error(), "secret") {
				t.Fatal("error leaked provider payload")
			}
			if kind == "failed" || kind == "cancelled" {
				if !errors.Is(err, ErrFailed) {
					t.Fatal("terminal failure lost")
				}
			}
			if kind == "timeout" && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatal("timeout cause lost")
			}
		})
	}
}

func TestIdentifiersMatchControlPlaneULIDs(t *testing.T) {
	for _, id := range []string{"igr_81234567890123456789012345", "igr_0123456789012345678901234i", "igr_0123456789012345678901234o", "igr_0123456789012345678901234u"} {
		if generationID.MatchString(id) {
			t.Fatal(id)
		}
	}
	if !generationID.MatchString(testGeneration) || !artifactID.MatchString(testArtifact) {
		t.Fatal("valid ID rejected")
	}
}
