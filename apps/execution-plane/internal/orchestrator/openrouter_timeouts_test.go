package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestOpenRouterEventTimeoutsFromEnv(t *testing.T) {
	for _, tc := range []struct {
		name, first, idle   string
		wantFirst, wantIdle time.Duration
	}{
		{"defaults", "", "", 120 * time.Second, 120 * time.Second},
		{"independent", "37", "91", 37 * time.Second, 91 * time.Second},
		{"invalid first", "-1", "45", 120 * time.Second, 45 * time.Second},
		{"invalid idle", "5", "oops", 5 * time.Second, 120 * time.Second},
		{"zero and overflow", "0", "9223372036854775807", 120 * time.Second, 120 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("OPENROUTER_FIRST_EVENT_TIMEOUT_SECONDS", tc.first)
			t.Setenv("OPENROUTER_EVENT_IDLE_TIMEOUT_SECONDS", tc.idle)
			c := NewOpenRouterClient("fixture", "")
			if c.streamTimeouts.firstEvent != tc.wantFirst || c.streamTimeouts.idle != tc.wantIdle || c.httpClient.Timeout != tc.wantFirst {
				t.Fatalf("timeouts = %+v, HTTP timeout = %v", c.streamTimeouts, c.httpClient.Timeout)
			}
		})
	}
}

func timeoutTestClient(t *testing.T, handler http.HandlerFunc, first, idle time.Duration) *OpenRouterClient {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	client := NewOpenRouterClient("fixture", server.URL)
	client.streamTimeouts = openRouterTimeouts{firstEvent: first, idle: idle}
	client.httpClient.Timeout = first
	return client
}

func waitStreamTest(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

func writeStreamTestEvent(w http.ResponseWriter, payload string) {
	_, _ = fmt.Fprintf(w, "data: %s\n\n", payload)
	w.(http.Flusher).Flush()
}

const timeoutTestTextEvent = `{"id":"req_test","choices":[{"index":0,"delta":{"content":"x"}}]}`

func TestOpenRouterStreamFirstEventTimeoutBeforeHeaders(t *testing.T) {
	client := timeoutTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}, 100*time.Millisecond, time.Second)
	_, err := client.ChatStream(context.Background(), "fixture", nil, nil, nil)
	if !errors.Is(err, errOpenRouterFirstEventTimeout) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want first-event deadline", err)
	}
}

func TestOpenRouterStreamKeepaliveDoesNotCountAsEvent(t *testing.T) {
	for _, firstSent := range []bool{false, true} {
		t.Run(fmt.Sprintf("firstSent=%v", firstSent), func(t *testing.T) {
			client := timeoutTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				if firstSent {
					writeStreamTestEvent(w, timeoutTestTextEvent)
				}
				for {
					_, _ = fmt.Fprint(w, ": OPENROUTER PROCESSING\n\n")
					w.(http.Flusher).Flush()
					if !waitStreamTest(r.Context(), 15*time.Millisecond) {
						return
					}
				}
			}, 180*time.Millisecond, 120*time.Millisecond)
			var deltas int
			_, err := client.ChatStream(context.Background(), "fixture", nil, nil, func(string) error { deltas++; return nil })
			if firstSent {
				if !errors.Is(err, errOpenRouterIdleTimeout) || deltas != 1 {
					t.Fatalf("error = %v, deltas = %d, want idle timeout after one delta", err, deltas)
				}
			} else if !errors.Is(err, errOpenRouterFirstEventTimeout) || deltas != 0 {
				t.Fatalf("error = %v, deltas = %d, want first-event timeout", err, deltas)
			}
		})
	}
}

func TestOpenRouterStreamHasNoTotalDeadlineWithEvents(t *testing.T) {
	client := timeoutTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, payload := range []string{
			`{"choices":[{"delta":{"role":"assistant"}}]}`,
			`{"choices":[{"delta":{"reasoning":"thinking"}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","function":{"name":"lookup","arguments":"{}"}}]}}]}`,
			timeoutTestTextEvent,
			`{"choices":[],"usage":{"prompt_tokens":8,"completion_tokens":2}}`,
			"[DONE]",
		} {
			if !waitStreamTest(r.Context(), 80*time.Millisecond) {
				return
			}
			writeStreamTestEvent(w, payload)
		}
	}, 250*time.Millisecond, 200*time.Millisecond)
	start := time.Now()
	var text string
	out, err := client.ChatStream(context.Background(), "fixture", nil, nil, func(delta string) error { text += delta; return nil })
	if err != nil || out.Message.Content != "x" || text != "x" || len(out.Message.ToolCalls) != 1 || out.Message.ToolCalls[0].Name != "lookup" || out.PromptTokens != 8 || out.CompletionTokens != 2 {
		t.Fatalf("response = %+v, deltas = %q, err = %v", out, text, err)
	}
	if time.Since(start) <= client.streamTimeouts.firstEvent+client.streamTimeouts.idle || client.httpClient.Timeout != client.streamTimeouts.firstEvent {
		t.Fatal("test must exceed both timeout budgets without mutating the shared HTTP client")
	}
}

func TestOpenRouterStreamRetainsParentCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := timeoutTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		writeStreamTestEvent(w, timeoutTestTextEvent)
		<-r.Context().Done()
	}, time.Second, time.Second)
	_, err := client.ChatStream(ctx, "fixture", nil, nil, func(string) error { cancel(); return nil })
	if !errors.Is(err, ErrProviderContextCancelled) || errors.Is(err, errOpenRouterIdleTimeout) {
		t.Fatalf("error = %v, want parent cancellation", err)
	}
}

func TestOpenRouterNonStreamingRetainsResponseTimeout(t *testing.T) {
	client := timeoutTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}, 100*time.Millisecond, time.Second)
	_, err := client.Chat(context.Background(), "fixture", nil, nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want non-stream deadline", err)
	}
}

func TestOpenRouterWatchdogDoesNotResurrectExpiredStream(t *testing.T) {
	for _, tc := range []struct {
		name          string
		firstReceived bool
		timerFired    bool
		want          error
	}{
		{"first event late", false, false, errOpenRouterFirstEventTimeout},
		{"idle event late", true, false, errOpenRouterIdleTimeout},
		{"timer already fired", true, true, errOpenRouterIdleTimeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newOpenRouterStreamWatchdog(context.Background(), openRouterTimeouts{firstEvent: time.Minute, idle: time.Minute})
			defer w.close()
			if tc.firstReceived {
				if err := w.event(); err != nil {
					t.Fatal(err)
				}
			}
			w.mu.Lock()
			w.deadline = time.Now().Add(-time.Second)
			w.mu.Unlock()
			if tc.timerFired {
				w.expire()
			}
			if err := w.event(); !errors.Is(err, tc.want) || !errors.Is(context.Cause(w.ctx), tc.want) {
				t.Fatalf("event error = %v, cause = %v; want %v", err, context.Cause(w.ctx), tc.want)
			}
		})
	}
}

func TestOpenRouterWatchdogDoesNotOverrideParentContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	w := newOpenRouterStreamWatchdog(ctx, openRouterTimeouts{firstEvent: time.Minute, idle: time.Minute})
	defer w.close()
	if err := w.event(); !errors.Is(err, ErrProviderContextCancelled) || w.timeoutError() != nil {
		t.Fatalf("event error = %v, timeout = %v", err, w.timeoutError())
	}
	deadlineCtx, deadlineCancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer deadlineCancel()
	w2 := newOpenRouterStreamWatchdog(deadlineCtx, openRouterTimeouts{firstEvent: time.Minute, idle: time.Minute})
	defer w2.close()
	if err := w2.event(); !errors.Is(err, context.DeadlineExceeded) || w2.timeoutError() != nil {
		t.Fatalf("event error = %v, timeout = %v", err, w2.timeoutError())
	}
}
