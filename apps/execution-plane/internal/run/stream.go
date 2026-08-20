package run

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/digitalygo/envai-api/apps/execution-plane/internal/orchestrator"
)

// Stream serves the Agent Team Protocol SSE stream of the session: it
// replays the buffered events with Seq > after, then forwards live events
// and heartbeats until the client disconnects or the session closes.
func (s *Session) Stream(w http.ResponseWriter, r *http.Request, after int64) {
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

	for _, e := range s.Replay(after) {
		writeEvent(e)
	}

	ch, cancel := s.Subscribe()
	defer cancel()

	ticker := time.NewTicker(s.cfg.HeartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case e, ok := <-ch:
			if !ok {
				// The session closed all subscriber channels.
				return
			}
			writeEvent(e)
		case <-ticker.C:
			// Heartbeat: append assigns a real seq so replay keeps
			// working; the fan-out delivers it to this subscriber and
			// the loop writes it above.
			s.appendEvent(orchestrator.NewEvent(orchestrator.EventPing, nil, map[string]any{}))
		case <-r.Context().Done():
			return
		}
	}
}
