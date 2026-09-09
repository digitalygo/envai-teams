package chat

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/digitalygo/1-1-5-envai-aaas/apps/execution-plane/internal/orchestrator"
)

// Stream serves the Agent Team Protocol SSE stream of the chat: it replays
// the buffered events with Seq > after, then forwards live events and
// heartbeats until the client disconnects.
func (c *Chat) Stream(w http.ResponseWriter, r *http.Request, after int64) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	writeEvent := func(e orchestrator.Event) {
		b, err := json.Marshal(e)
		if err != nil {
			return
		}
		_, _ = w.Write([]byte("data: "))
		_, _ = w.Write(b)
		_, _ = w.Write([]byte("\n\n"))
		flusher.Flush()
	}

	for _, e := range c.Replay(after) {
		writeEvent(e)
	}

	ch, cancel := c.Subscribe()
	defer cancel()

	ticker := time.NewTicker(c.cfg.HeartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case e, ok := <-ch:
			if !ok {
				// The chat closed all subscriber channels.
				return
			}
			writeEvent(e)
		case <-ticker.C:
			// Heartbeat: wire-only keepalive that never enters the replay
			// buffer nor the subscriber fan-out, so pings are never replayed
			// nor evict buffered events.
			writeEvent(c.heartbeatPing())
		case <-r.Context().Done():
			return
		}
	}
}
