package main

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

type testCloser struct {
	err    error
	called bool
}

func (c *testCloser) Close() error {
	c.called = true
	return c.err
}

func TestNewLabServerUsesBoundedTimeouts(t *testing.T) {
	srv := newLabServer("127.0.0.1:0", http.NewServeMux())
	if srv.ReadHeaderTimeout <= 0 || srv.ReadTimeout <= 0 || srv.WriteTimeout <= 0 || srv.IdleTimeout <= 0 {
		t.Fatalf("server timeouts must all be bounded: %+v", srv)
	}
}

func TestShutdownLabServerClosesLabAndSurfacesError(t *testing.T) {
	want := errors.New("close failed")
	closer := &testCloser{err: want}
	srv := newLabServer("127.0.0.1:0", http.NewServeMux())
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	err := shutdownLabServer(ctx, srv, closer)
	if !closer.called {
		t.Fatal("lab closer was not called")
	}
	if !errors.Is(err, want) {
		t.Fatalf("shutdown error = %v, want wrapped %v", err, want)
	}
}
