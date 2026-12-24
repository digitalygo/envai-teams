package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"sync"
	"time"
)

const defaultOpenRouterEventTimeout = 120 * time.Second

var (
	errOpenRouterFirstEventTimeout = fmt.Errorf("provider: first event timeout: %w", context.DeadlineExceeded)
	errOpenRouterIdleTimeout       = fmt.Errorf("provider: stream event idle timeout: %w", context.DeadlineExceeded)
)

type openRouterTimeouts struct {
	firstEvent time.Duration
	idle       time.Duration
}

func openRouterTimeoutsFromEnv() openRouterTimeouts {
	return openRouterTimeouts{
		firstEvent: openRouterTimeoutFromEnv("OPENROUTER_FIRST_EVENT_TIMEOUT_SECONDS"),
		idle:       openRouterTimeoutFromEnv("OPENROUTER_EVENT_IDLE_TIMEOUT_SECONDS"),
	}
}

func openRouterTimeoutFromEnv(name string) time.Duration {
	seconds, err := strconv.ParseInt(os.Getenv(name), 10, 64)
	if err != nil || seconds <= 0 || seconds > int64((1<<63-1)/time.Second) {
		return defaultOpenRouterEventTimeout
	}
	return time.Duration(seconds) * time.Second
}

type openRouterStreamWatchdog struct {
	ctx      context.Context
	cancel   context.CancelCauseFunc
	mu       sync.Mutex
	timer    *time.Timer
	deadline time.Time
	idle     time.Duration
	reason   error
	closed   bool
}

func newOpenRouterStreamWatchdog(parent context.Context, timeouts openRouterTimeouts) *openRouterStreamWatchdog {
	ctx, cancel := context.WithCancelCause(parent)
	w := &openRouterStreamWatchdog{
		ctx:      ctx,
		cancel:   cancel,
		deadline: time.Now().Add(timeouts.firstEvent),
		idle:     timeouts.idle,
		reason:   errOpenRouterFirstEventTimeout,
	}
	w.timer = time.AfterFunc(time.Until(w.deadline), w.expire)
	return w
}

func (w *openRouterStreamWatchdog) expire() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.closed && !time.Now().Before(w.deadline) {
		w.closed = true
		w.cancel(w.reason)
	}
}

func (w *openRouterStreamWatchdog) event() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.ctx.Err(); err != nil {
		if timeoutErr := w.timeoutError(); timeoutErr != nil {
			return timeoutErr
		}
		if errors.Is(err, context.Canceled) {
			return ErrProviderContextCancelled
		}
		return err
	}
	if !time.Now().Before(w.deadline) {
		w.closed = true
		w.cancel(w.reason)
		return w.reason
	}
	w.reason = errOpenRouterIdleTimeout
	w.deadline = time.Now().Add(w.idle)
	w.timer.Reset(time.Until(w.deadline))
	return nil
}

func (w *openRouterStreamWatchdog) timeoutError() error {
	cause := context.Cause(w.ctx)
	if errors.Is(cause, errOpenRouterFirstEventTimeout) || errors.Is(cause, errOpenRouterIdleTimeout) {
		return cause
	}
	return nil
}

func (w *openRouterStreamWatchdog) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closed = true
	w.timer.Stop()
	w.cancel(nil)
}
