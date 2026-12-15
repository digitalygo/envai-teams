package pii

import (
	"context"
	"testing"
)

type plainFakeAnalyzer struct{}

func (plainFakeAnalyzer) Analyze(_ context.Context, _ string, _ map[string]string) (string, map[string]string, error) {
	return "", nil, nil
}

type invalidTagAnalyzer struct{}

func (invalidTagAnalyzer) Analyze(_ context.Context, _ string, _ map[string]string) (string, map[string]string, error) {
	return "", nil, nil
}

func (invalidTagAnalyzer) RouteTag() string { return "bogus" }

func TestClientRouteTag(t *testing.T) {
	for _, test := range []struct {
		name string
		url  string
		want string
	}{
		{name: "compose service", url: "http://pii:5005", want: "local"},
		{name: "localhost", url: "http://localhost:5005", want: "local"},
		{name: "loopback ip", url: "http://127.0.0.1:5005", want: "local"},
		{name: "private ip", url: "http://10.0.0.5:5005", want: "local"},
		{name: "verda datacrunch", url: "https://containers.datacrunch.io/envai-pii-test", want: "verda"},
		{name: "verda named host", url: "https://verda.example.test", want: "verda"},
		{name: "other host", url: "https://analyzer.example.test", want: "other"},
		{name: "public ip", url: "http://203.0.113.10:5005", want: "other"},
	} {
		t.Run(test.name, func(t *testing.T) {
			client, err := NewClient(ClientConfig{BaseURL: test.url, Token: "fixture"})
			if err != nil {
				t.Fatal(err)
			}
			if got := client.RouteTag(); got != test.want {
				t.Fatalf("route tag = %q, want %q", got, test.want)
			}
		})
	}
	var nilClient *Client
	if got := nilClient.RouteTag(); got != "other" {
		t.Fatalf("nil client route tag = %q, want other", got)
	}
}

func TestServiceRouteTag(t *testing.T) {
	client, err := NewClient(ClientConfig{BaseURL: "https://containers.datacrunch.io/envai-pii-test", Token: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewService(client, &memoryStore{})
	if err != nil {
		t.Fatal(err)
	}
	if got := service.RouteTag(); got != "verda" {
		t.Fatalf("service route tag = %q, want verda", got)
	}
	var nilService *Service
	if got := nilService.RouteTag(); got != "other" {
		t.Fatalf("nil service route tag = %q, want other", got)
	}
	plainService, err := NewService(plainFakeAnalyzer{}, &memoryStore{})
	if err != nil {
		t.Fatal(err)
	}
	if got := plainService.RouteTag(); got != "other" {
		t.Fatalf("plain analyzer route tag = %q, want other", got)
	}
	invalidService, err := NewService(invalidTagAnalyzer{}, &memoryStore{})
	if err != nil {
		t.Fatal(err)
	}
	if got := invalidService.RouteTag(); got != "other" {
		t.Fatalf("invalid tag route tag = %q, want other", got)
	}
}
