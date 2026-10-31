package chat

import (
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
)

var ErrIncompatibleReplay = errors.New("chat: replay requires a compatible contract")

func (c *Chat) Stream(w http.ResponseWriter, r *http.Request, after int64) {
	_ = c.StreamVersion(w, r, after, protocol.Current)
}

func (c *Chat) streamSnapshot(after int64, version int) ([]orchestrator.Event, <-chan orchestrator.Event, func(), error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if version != protocol.Legacy && version != protocol.Current {
		return nil, nil, nil, ErrIncompatibleReplay
	}
	events := make([]orchestrator.Event, 0, len(c.events))
	for _, event := range c.events {
		if event.Seq <= after {
			continue
		}
		if (event.V != protocol.Legacy && event.V != protocol.Current) || (version == protocol.Legacy && event.V != protocol.Legacy) || (event.V == protocol.Legacy && !protocol.LegacyEvent(event)) {
			return nil, nil, nil, ErrIncompatibleReplay
		}
		events = append(events, cloneEvent(event))
	}
	if version == protocol.Legacy {
		return events, nil, func() {}, nil
	}
	subscriber := make(chan orchestrator.Event, subscriberBuffer)
	c.subscribers[subscriber] = struct{}{}
	var once sync.Once
	cancel := func() {
		once.Do(func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			if _, exists := c.subscribers[subscriber]; exists {
				delete(c.subscribers, subscriber)
				close(subscriber)
			}
		})
	}
	return events, subscriber, cancel, nil
}

func (c *Chat) StreamVersion(w http.ResponseWriter, r *http.Request, after int64, version int) error {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return nil
	}
	events, subscriber, cancel, err := c.streamSnapshot(after, version)
	if err != nil {
		return err
	}
	defer cancel()
	protocol.Acknowledge(w, version)
	nativeTasks := protocol.NativeTasksRequested(r, version)
	protocol.AcknowledgeExtensions(w, nativeTasks)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()
	writeEvent := func(e orchestrator.Event) {
		e = projectEvent(e, nativeTasks)
		b, err := json.Marshal(e)
		if err != nil {
			return
		}
		_, _ = w.Write([]byte("data: "))
		_, _ = w.Write(b)
		_, _ = w.Write([]byte("\n\n"))
		flusher.Flush()
	}
	for _, event := range events {
		writeEvent(event)
	}
	if subscriber == nil {
		return nil
	}
	ticker := time.NewTicker(c.cfg.HeartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case event, open := <-subscriber:
			if !open {
				return nil
			}
			writeEvent(event)
		case <-ticker.C:
			writeEvent(c.heartbeatPing())
		case <-r.Context().Done():
			return nil
		}
	}
}
