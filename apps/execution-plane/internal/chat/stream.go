package chat

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/protocol"
)

var ErrIncompatibleReplay = errors.New("chat: replay requires a compatible contract")

const (
	streamReauthorizationInterval = 4 * time.Second
	streamReauthorizationTimeout  = time.Second
	streamWriteTimeout            = time.Second
)

type targetReauthorizationContextKey struct{}

func WithTargetReauthorization(ctx context.Context, reauthorize func(context.Context) error) context.Context {
	return context.WithValue(ctx, targetReauthorizationContextKey{}, reauthorize)
}

func reauthorizeTarget(ctx context.Context) error {
	reauthorize, ok := ctx.Value(targetReauthorizationContextKey{}).(func(context.Context) error)
	if !ok {
		return nil
	}
	return reauthorize(ctx)
}

func (c *Chat) Stream(w http.ResponseWriter, r *http.Request, after int64) {
	_ = c.StreamVersion(w, r, after, protocol.Current)
}

func (c *Chat) streamSnapshot(after int64, version int) ([]orchestrator.Event, <-chan orchestrator.Event, func(), error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.invalidated {
		return nil, nil, nil, ErrChatNotFound
	}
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
	return c.streamVersion(w, r, after, version, streamReauthorizationInterval)
}

func (c *Chat) streamVersion(w http.ResponseWriter, r *http.Request, after int64, version int, reauthorizationInterval time.Duration) error {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return nil
	}
	events, subscriber, cancelSubscriber, err := c.streamSnapshot(after, version)
	if err != nil {
		return err
	}
	defer cancelSubscriber()
	streamContext, cancelStream := context.WithCancel(r.Context())
	controller := http.NewResponseController(w)
	cancellationDeadlineDone := make(chan struct{})
	stopCancellationDeadline := context.AfterFunc(r.Context(), func() {
		defer close(cancellationDeadlineDone)
		_ = controller.SetWriteDeadline(time.Now())
	})
	defer func() {
		cancelStream()
		if !stopCancellationDeadline() {
			<-cancellationDeadlineDone
		}
	}()
	if reauthorizationInterval <= 0 {
		reauthorizationInterval = streamReauthorizationInterval
	}
	protocol.Acknowledge(w, version)
	nativeTasks := protocol.NativeTasksRequested(r, version)
	protocol.AcknowledgeExtensions(w, nativeTasks)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	if err := setStreamWriteDeadline(controller, streamContext); err != nil {
		return err
	}
	if err := flushStream(controller, flusher); err != nil {
		return err
	}
	reauthorizationDone := make(chan struct{})
	go func() {
		defer close(reauthorizationDone)
		ticker := time.NewTicker(reauthorizationInterval)
		defer ticker.Stop()
		for {
			select {
			case <-streamContext.Done():
				return
			case <-ticker.C:
				reauthorizationContext, cancel := context.WithTimeout(streamContext, streamReauthorizationTimeout)
				reauthorizationErr := error(nil)
				if auth.HasReauthorization(streamContext) {
					reauthorizationErr = auth.Reauthorize(reauthorizationContext)
				}
				if reauthorizationErr == nil {
					reauthorizationErr = reauthorizeTarget(reauthorizationContext)
				}
				cancel()
				if reauthorizationErr != nil {
					cancelStream()
					_ = controller.SetWriteDeadline(time.Now())
					return
				}
			}
		}
	}()
	defer func() {
		cancelStream()
		<-reauthorizationDone
	}()
	writeEvent := func(event orchestrator.Event, replay bool) error {
		if !replay && streamContext.Err() != nil {
			return streamContext.Err()
		}
		event = projectEvent(event, nativeTasks)
		body, err := json.Marshal(event)
		if err != nil {
			return err
		}
		frame := make([]byte, 0, len(body)+8)
		frame = append(frame, "data: "...)
		frame = append(frame, body...)
		frame = append(frame, '\n', '\n')
		if err := setStreamWriteDeadline(controller, streamContext); err != nil {
			return err
		}
		written, err := w.Write(frame)
		if err != nil {
			return err
		}
		if written != len(frame) {
			return io.ErrShortWrite
		}
		return flushStream(controller, flusher)
	}
	for _, event := range events {
		if err := writeEvent(event, true); err != nil {
			if streamContext.Err() != nil {
				return nil
			}
			return err
		}
	}
	if subscriber == nil {
		return nil
	}
	if err := writeEvent(c.heartbeatPing(), false); err != nil {
		if streamContext.Err() != nil {
			return nil
		}
		return err
	}
	heartbeatTicker := time.NewTicker(c.cfg.HeartbeatInterval)
	defer heartbeatTicker.Stop()
	for {
		select {
		case event, open := <-subscriber:
			if !open {
				return nil
			}
			if err := writeEvent(event, false); err != nil {
				if streamContext.Err() != nil {
					return nil
				}
				return err
			}
		case <-heartbeatTicker.C:
			if err := writeEvent(c.heartbeatPing(), false); err != nil {
				if streamContext.Err() != nil {
					return nil
				}
				return err
			}
		case <-streamContext.Done():
			return nil
		}
	}
}

func setStreamWriteDeadline(controller *http.ResponseController, ctx context.Context) error {
	deadline := time.Now().Add(streamWriteTimeout)
	if ctx.Err() != nil {
		deadline = time.Now()
	}
	err := controller.SetWriteDeadline(deadline)
	if errors.Is(err, http.ErrNotSupported) {
		return nil
	}
	return err
}

func flushStream(controller *http.ResponseController, flusher http.Flusher) error {
	err := controller.Flush()
	if errors.Is(err, http.ErrNotSupported) {
		flusher.Flush()
		return nil
	}
	return err
}
