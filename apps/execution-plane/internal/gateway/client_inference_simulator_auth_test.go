package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/auth"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/orchestrator"
)

func TestSimulatorConfigRequiresCanonicalProjectAndDigest(t *testing.T) {
	digest := testSimulatorDeviceDigest()
	otherDigest := sha256.Sum256([]byte("other-device"))
	otherHex := hex.EncodeToString(otherDigest[:])
	for _, tc := range []struct {
		name    string
		project string
		digests string
		ok      bool
	}{
		{name: "valid single", project: testSimulatorProjectID, digests: digest, ok: true},
		{name: "valid multiple", project: testSimulatorProjectID, digests: digest + "," + otherHex, ok: true},
		{name: "missing project", project: "", digests: digest},
		{name: "noncanonical project", project: "prj_test", digests: digest},
		{name: "padded project", project: " " + testSimulatorProjectID, digests: digest},
		{name: "lowercase project suffix", project: "prj_01arz3ndektsv4rrffq69g5fav", digests: digest},
		{name: "missing digests", project: testSimulatorProjectID, digests: ""},
		{name: "empty digest entry", project: testSimulatorProjectID, digests: digest + ","},
		{name: "spaced digest entry", project: testSimulatorProjectID, digests: digest + ", " + otherHex},
		{name: "short digest", project: testSimulatorProjectID, digests: digest[:63]},
		{name: "nonhex digest", project: testSimulatorProjectID, digests: strings.Repeat("z", 64)},
		{name: "uppercase digest", project: testSimulatorProjectID, digests: strings.ToUpper(digest)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(clientInferenceSimulationEnv, "true")
			t.Setenv(clientInferenceSimulationProjectEnv, tc.project)
			t.Setenv(clientInferenceSimulationDeviceSHA256Env, tc.digests)
			config, ok := clientInferenceSimulatorConfig()
			if ok != tc.ok {
				t.Fatalf("config ok = %v, want %v (%+v)", ok, tc.ok, config)
			}
			if clientInferenceEnabled() != tc.ok {
				t.Fatalf("enabled = %v, want %v", clientInferenceEnabled(), tc.ok)
			}
		})
	}
	t.Run("disabled", func(t *testing.T) {
		t.Setenv(clientInferenceSimulationEnv, "false")
		t.Setenv(clientInferenceSimulationProjectEnv, testSimulatorProjectID)
		t.Setenv(clientInferenceSimulationDeviceSHA256Env, digest)
		if _, ok := clientInferenceSimulatorConfig(); ok {
			t.Fatal("disabled simulator configured")
		}
	})
}

func TestSimulatorDeviceHeaderValidation(t *testing.T) {
	config, ok := clientInferenceSimulatorConfigPrepared(t)
	if !ok {
		t.Fatal("simulator not configured")
	}
	other := base64.RawURLEncoding.EncodeToString([]byte{31, 30, 29, 28, 27, 26, 25, 24, 23, 22, 21, 20, 19, 18, 17, 16, 15, 14, 13, 12, 11, 10, 9, 8, 7, 6, 5, 4, 3, 2, 1, 0})
	padded := base64.URLEncoding.EncodeToString([]byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31})
	noncanonical := testSimulatorDevice[:42] + "B"
	if testSimulatorDevice[42] == 'B' {
		noncanonical = testSimulatorDevice[:42] + "C"
	}
	for _, tc := range []struct {
		name   string
		values []string
		want   bool
	}{
		{name: "valid", values: []string{testSimulatorDevice}, want: true},
		{name: "missing", values: nil, want: false},
		{name: "empty", values: []string{""}, want: false},
		{name: "wrong device", values: []string{other}, want: false},
		{name: "duplicate", values: []string{testSimulatorDevice, testSimulatorDevice}, want: false},
		{name: "comma joined", values: []string{testSimulatorDevice + "," + testSimulatorDevice}, want: false},
		{name: "padded", values: []string{padded}, want: false},
		{name: "noncanonical trailing bits", values: []string{noncanonical}, want: false},
		{name: "short", values: []string{testSimulatorDevice[:42]}, want: false},
		{name: "long", values: []string{testSimulatorDevice + "A"}, want: false},
		{name: "standard alphabet", values: []string{strings.Repeat("+", 43)}, want: false},
		{name: "whitespace", values: []string{" " + testSimulatorDevice}, want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := &http.Request{Header: http.Header{}}
			if tc.values != nil {
				request.Header[http.CanonicalHeaderKey(clientInferenceSimulatorDeviceHeader)] = tc.values
			}
			if got := simulatorDeviceAuthorized(request, config.digests); got != tc.want {
				t.Fatalf("authorized = %v, want %v", got, tc.want)
			}
		})
	}
}

func clientInferenceSimulatorConfigPrepared(t *testing.T) (clientInferenceSimulatorSettings, bool) {
	t.Helper()
	t.Setenv(clientInferenceSimulationEnv, "true")
	setClientInferenceSimulatorEnv(t)
	return clientInferenceSimulatorConfig()
}

func TestClientInferenceRejectsMissingOrWrongDeviceBeforeTurn(t *testing.T) {
	for _, tc := range []struct {
		name    string
		headers http.Header
	}{
		{name: "missing"},
		{name: "wrong", headers: http.Header{}},
		{name: "duplicate", headers: http.Header{}},
		{name: "padded", headers: http.Header{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(clientInferenceSimulationEnv, "true")
			starter := &clientInferenceFakeStarter{}
			a := newClientInferenceTestAPI(t, &stubModelCatalog{}, starter)
			server := serveClientInference(t, a)
			headers := http.Header{}
			switch tc.name {
			case "wrong":
				headers.Set(clientInferenceSimulatorDeviceHeader, base64.RawURLEncoding.EncodeToString(make([]byte, 32)))
			case "duplicate":
				headers.Add(clientInferenceSimulatorDeviceHeader, testSimulatorDevice)
				headers.Add(clientInferenceSimulatorDeviceHeader, testSimulatorDevice)
			case "padded":
				headers.Set(clientInferenceSimulatorDeviceHeader, testSimulatorDevice+"=")
			}
			_, resp, err := dialClientInferenceRaw(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference", headers)
			if err == nil {
				t.Fatal("unauthorized device accepted websocket upgrade")
			}
			if resp == nil || resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("device status = %v, want 401", resp.StatusCode)
			}
			if len(starter.recorded()) != 0 {
				t.Fatal("unauthorized device started a turn or disclosed content")
			}
		})
	}
}

func TestClientInferenceRejectsIncompleteSimulatorConfig(t *testing.T) {
	for _, tc := range []struct {
		name    string
		project string
		digests string
	}{
		{name: "missing project", project: "", digests: testSimulatorDeviceDigest()},
		{name: "missing digests", project: testSimulatorProjectID, digests: ""},
		{name: "invalid digests", project: testSimulatorProjectID, digests: "not-hex"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(clientInferenceSimulationEnv, "true")
			starter := &clientInferenceFakeStarter{}
			a := newClientInferenceTestAPI(t, &stubModelCatalog{}, starter)
			t.Setenv(clientInferenceSimulationProjectEnv, tc.project)
			t.Setenv(clientInferenceSimulationDeviceSHA256Env, tc.digests)
			server := serveClientInference(t, a)
			t.Setenv(clientInferenceSimulationProjectEnv, tc.project)
			t.Setenv(clientInferenceSimulationDeviceSHA256Env, tc.digests)
			_, resp, err := dialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference", nil)
			if err == nil {
				t.Fatal("incomplete simulator config accepted websocket upgrade")
			}
			if resp == nil || resp.StatusCode != http.StatusNotFound {
				t.Fatalf("incomplete config status = %v, want 404", resp.StatusCode)
			}
			if len(starter.recorded()) != 0 {
				t.Fatal("incomplete config started a turn")
			}
			if hasSimulationFeature(clientInferenceCapabilities(t, a, "/api/v1/atp/v3/capabilities", testSimulatorProjectID)) {
				t.Fatal("incomplete config advertised simulation capability")
			}
		})
	}
}

func TestClientInferenceRejectsNonSimulatorProject(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	starter := &clientInferenceFakeStarter{}
	a := newClientInferenceTestAPI(t, &stubModelCatalog{}, starter)
	server := serveClientInference(t, a)
	t.Setenv(clientInferenceSimulationProjectEnv, "prj_01ARZ3NDEKTSV4RRFFQ69G5FAW")
	_, resp, err := dialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference", nil)
	if err == nil {
		t.Fatal("non-simulator project accepted websocket upgrade")
	}
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-simulator project status = %v, want 403", resp.StatusCode)
	}
	if len(starter.recorded()) != 0 {
		t.Fatal("non-simulator project started a turn")
	}
}

func TestClientInferenceAcceptsSecondConfiguredDeviceDigest(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	starter := &clientInferenceFakeStarter{}
	a := newClientInferenceTestAPI(t, &stubModelCatalog{}, starter)
	secondDevice := base64.RawURLEncoding.EncodeToString([]byte{31, 30, 29, 28, 27, 26, 25, 24, 23, 22, 21, 20, 19, 18, 17, 16, 15, 14, 13, 12, 11, 10, 9, 8, 7, 6, 5, 4, 3, 2, 1, 0})
	secondDigest := sha256.Sum256([]byte(secondDevice))
	t.Setenv(clientInferenceSimulationDeviceSHA256Env, testSimulatorDeviceDigest()+","+hex.EncodeToString(secondDigest[:]))
	server := serveClientInference(t, a)
	t.Setenv(clientInferenceSimulationDeviceSHA256Env, testSimulatorDeviceDigest()+","+hex.EncodeToString(secondDigest[:]))
	headers := http.Header{}
	headers.Set(clientInferenceSimulatorDeviceHeader, secondDevice)
	conn, _, err := dialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference", headers)
	if err != nil {
		t.Fatalf("second digest device dial: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	writeClientInferenceFrame(t, conn, map[string]any{"type": "begin", "mode": "simulation", "message": "hi", "root_source": "project"})
	if frame := readClientInferenceFrame(t, conn); frame["type"] != "accepted" {
		t.Fatalf("frame = %v, want accepted with second digest", frame)
	}
	writeClientInferenceFrame(t, conn, map[string]any{"type": "stop"})
	expectClientInferenceClosed(t, conn)
}

func TestMapClientInferenceAuthError(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		code string
	}{
		{name: "database", err: fmt.Errorf("%w: secret detail", auth.ErrDatabase), code: "auth_unavailable"},
		{name: "revoked", err: auth.ErrKeyRevoked, code: "key_revoked"},
		{name: "expired", err: auth.ErrKeyExpired, code: "key_revoked"},
		{name: "token expired", err: auth.ErrTokenExpired, code: "key_revoked"},
		{name: "chat not found", err: auth.ErrChatNotFound, code: "key_revoked"},
		{name: "invalid claims", err: auth.ErrInvalidClaims, code: "key_revoked"},
		{name: "unknown", err: errors.New("secret detail"), code: "auth_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := mapClientInferenceAuthError(tc.err)
			var authErr *clientInferenceAuthError
			if !errors.As(err, &authErr) || authErr.Code != tc.code {
				t.Fatalf("mapped error = %v, want code %s", err, tc.code)
			}
			if strings.Contains(err.Error(), "secret detail") {
				t.Fatalf("mapped error leaks detail: %v", err)
			}
		})
	}
	if err := mapClientInferenceAuthError(context.Canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled mapped = %v, want context.Canceled", err)
	}
}

func TestClientInferenceAggregateByteBudgetBeforeForwarding(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	starter := &clientInferenceFakeStarter{}
	errCh := make(chan error, 1)
	forwarded := make(chan int, 1)
	starter.run = func(ctx context.Context, provider orchestrator.StreamingProvider) {
		total := 0
		_, err := provider.ChatStream(ctx, "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, func(delta string) error {
			total += len(delta)
			return nil
		})
		forwarded <- total
		errCh <- err
	}
	a := newClientInferenceTestAPI(t, &stubModelCatalog{}, starter)
	server := serveClientInference(t, a)
	conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference")
	writeClientInferenceFrame(t, conn, map[string]any{"type": "begin", "mode": "simulation", "message": "hi", "root_source": "project"})
	if frame := readClientInferenceFrame(t, conn); frame["type"] != "accepted" {
		t.Fatalf("frame = %v, want accepted", frame)
	}
	infer := readClientInferenceFrame(t, conn)
	id, _ := infer["id"].(string)
	first := strings.Repeat("a", clientInferenceMaxAggregateBytes/2+1024)
	second := strings.Repeat("b", clientInferenceMaxAggregateBytes/2+1024)
	writeClientInferenceFrame(t, conn, map[string]any{"type": "delta", "id": id, "delta": first})
	writeClientInferenceFrame(t, conn, map[string]any{"type": "delta", "id": id, "delta": second})
	select {
	case err := <-errCh:
		var providerErr *clientInferenceProviderError
		if !errors.As(err, &providerErr) || providerErr.Code != "malformed_response" {
			t.Fatalf("stream error = %v, want malformed_response", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("provider stream did not return after aggregate overflow")
	}
	select {
	case total := <-forwarded:
		if total != len(first) {
			t.Fatalf("forwarded bytes = %d, want only first delta %d before termination", total, len(first))
		}
	default:
		t.Fatal("forwarded total not reported")
	}
	writeClientInferenceFrame(t, conn, map[string]any{"type": "stop"})
	expectClientInferenceClosed(t, conn)
}

func TestClientInferenceFrameBudgetBeforeForwarding(t *testing.T) {
	broker, _ := newClientInferenceBrokerPair(t)
	call, err := broker.register(context.Background(), "model", nil)
	if err != nil {
		t.Fatal(err)
	}
	receivedCh := make(chan int, 1)
	terminalCh := make(chan *clientInferenceTerminal, 1)
	go func() {
		received := 0
		for {
			event := <-call.events
			if event.terminal != nil {
				receivedCh <- received
				terminalCh <- event.terminal
				return
			}
			received++
		}
	}()
	for i := 0; i < clientInferenceMaxDeltaFrames; i++ {
		if broker.route(clientInferenceClientFrame{Type: "delta", ID: call.id, Delta: "x"}) {
			t.Fatal("delta closed route before budget")
		}
	}
	if broker.route(clientInferenceClientFrame{Type: "delta", ID: call.id, Delta: "x"}) {
		t.Fatal("over-budget delta closed route")
	}
	select {
	case terminal := <-terminalCh:
		if terminal.code != "malformed_response" {
			t.Fatalf("over-budget terminal code = %q, want malformed_response", terminal.code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("over-budget delta was not terminated")
	}
	select {
	case received := <-receivedCh:
		if received != clientInferenceMaxDeltaFrames {
			t.Fatalf("forwarded delta events = %d, want %d before termination", received, clientInferenceMaxDeltaFrames)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("drain goroutine did not report")
	}
	if got := broker.lookup(call.id); got != nil {
		t.Fatal("over-budget call still pending")
	}
}

func TestClientInferenceCallTimeoutUsesCallContext(t *testing.T) {
	broker, client := newClientInferenceBrokerPair(t)
	broker.openGate()
	provider := &clientInferenceProvider{broker: broker, reauthorize: func(context.Context) error { return nil }, callTimeout: 50 * time.Millisecond}
	errCh := make(chan error, 1)
	go func() {
		_, err := provider.ChatStream(context.Background(), "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, nil)
		errCh <- err
	}()
	infer := readClientInferenceFrame(t, client)
	if infer["type"] != "infer" {
		t.Fatalf("frame = %v, want infer", infer)
	}
	id, _ := infer["id"].(string)
	select {
	case err := <-errCh:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("stream error = %v, want context.DeadlineExceeded from callCtx", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("provider stream did not terminate at callCtx deadline")
	}
	cancelFrame := readClientInferenceFrame(t, client)
	if cancelFrame["type"] != "cancel" || cancelFrame["id"] != id {
		t.Fatalf("frame = %v, want cancel for %s on timeout", cancelFrame, id)
	}
}

func TestClientInferenceReauthorizationRemovalMidTurn(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	starter := &clientInferenceFakeStarter{}
	a := newClientInferenceTestAPI(t, &stubModelCatalog{}, starter)
	server, control := serveClientInferenceWithControl(t, a)
	errCh := make(chan error, 1)
	starter.run = func(ctx context.Context, provider orchestrator.StreamingProvider) {
		if _, err := provider.ChatStream(ctx, "vendor/exact", []orchestrator.Message{{Role: "user", Content: "first"}}, nil, nil); err != nil {
			errCh <- err
			return
		}
		control.setErr(auth.ErrKeyRevoked)
		_, err := provider.ChatStream(ctx, "vendor/exact", []orchestrator.Message{{Role: "user", Content: "second"}}, nil, nil)
		errCh <- err
	}
	conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference")
	writeClientInferenceFrame(t, conn, map[string]any{"type": "begin", "mode": "simulation", "message": "hi", "root_source": "project"})
	if frame := readClientInferenceFrame(t, conn); frame["type"] != "accepted" {
		t.Fatalf("frame = %v, want accepted", frame)
	}
	infer := readClientInferenceFrame(t, conn)
	id, _ := infer["id"].(string)
	writeClientInferenceFrame(t, conn, map[string]any{"type": "result", "id": id, "text": "done", "tool_calls": []map[string]any{}, "input_tokens": 1, "output_tokens": 1})
	select {
	case err := <-errCh:
		var authErr *clientInferenceAuthError
		if !errors.As(err, &authErr) || authErr.Code != "key_revoked" {
			t.Fatalf("second infer error = %v, want key_revoked typed error", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("second infer did not return after reauthorization removal")
	}
	expectClientInferenceClosedAllowCancel(t, conn, id)
	if control.callCount() < 3 {
		t.Fatalf("reauthorization calls = %d, want at least authorizedTarget plus two infers", control.callCount())
	}
}

type mutableSimulatorResolver struct {
	mu  sync.Mutex
	err error
}

func (r *mutableSimulatorResolver) ResolveChatTarget(_ context.Context, chatID, projectID string) (auth.ChatTarget, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != nil {
		return auth.ChatTarget{}, r.err
	}
	return simulatorTargetResolver{}.ResolveChatTarget(context.Background(), chatID, projectID)
}

func (r *mutableSimulatorResolver) setErr(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.err = err
}

func TestClientInferenceTargetLivenessRemovalMidTurn(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	starter := &clientInferenceFakeStarter{}
	a := newClientInferenceTestAPI(t, &stubModelCatalog{}, starter)
	resolver := &mutableSimulatorResolver{}
	a.authDB = resolver
	server, _ := serveClientInferenceWithControl(t, a)
	a.authDB = resolver
	errCh := make(chan error, 1)
	starter.run = func(ctx context.Context, provider orchestrator.StreamingProvider) {
		if _, err := provider.ChatStream(ctx, "vendor/exact", []orchestrator.Message{{Role: "user", Content: "first"}}, nil, nil); err != nil {
			errCh <- err
			return
		}
		resolver.setErr(fmt.Errorf("%w: detail", auth.ErrDatabase))
		_, err := provider.ChatStream(ctx, "vendor/exact", []orchestrator.Message{{Role: "user", Content: "second"}}, nil, nil)
		errCh <- err
	}
	conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference")
	writeClientInferenceFrame(t, conn, map[string]any{"type": "begin", "mode": "simulation", "message": "hi", "root_source": "project"})
	if frame := readClientInferenceFrame(t, conn); frame["type"] != "accepted" {
		t.Fatalf("frame = %v, want accepted", frame)
	}
	infer := readClientInferenceFrame(t, conn)
	id, _ := infer["id"].(string)
	writeClientInferenceFrame(t, conn, map[string]any{"type": "result", "id": id, "text": "done", "tool_calls": []map[string]any{}, "input_tokens": 1, "output_tokens": 1})
	select {
	case err := <-errCh:
		var authErr *clientInferenceAuthError
		if !errors.As(err, &authErr) || authErr.Code != "auth_unavailable" {
			t.Fatalf("second infer error = %v, want auth_unavailable typed error", err)
		}
		if strings.Contains(err.Error(), "detail") {
			t.Fatalf("typed error leaks database detail: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("second infer did not return after target liveness removal")
	}
	expectClientInferenceClosedAllowCancel(t, conn, id)
}

func TestClientInferenceProviderNilReauthorizeFailsClosed(t *testing.T) {
	broker, client := newClientInferenceBrokerPair(t)
	broker.openGate()
	provider := &clientInferenceProvider{broker: broker}
	_, err := provider.ChatStream(context.Background(), "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, nil)
	var authErr *clientInferenceAuthError
	if !errors.As(err, &authErr) || authErr.Code != "auth_unavailable" {
		t.Fatalf("nil reauthorize error = %v, want auth_unavailable", err)
	}
	expectClientInferenceClosed(t, client)
}

func TestClientInferenceProviderAggregateDefenseInDepth(t *testing.T) {
	broker, client := newClientInferenceBrokerPair(t)
	broker.openGate()
	provider := &clientInferenceProvider{broker: broker, reauthorize: func(context.Context) error { return nil }}
	errCh := make(chan error, 1)
	forwarded := make(chan int, 1)
	go func() {
		total := 0
		_, err := provider.ChatStream(context.Background(), "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, func(delta string) error { total += len(delta); return nil })
		forwarded <- total
		errCh <- err
	}()
	infer := readClientInferenceFrame(t, client)
	id, _ := infer["id"].(string)
	call := broker.lookup(id)
	if call == nil {
		t.Fatal("call not pending")
	}
	first := strings.Repeat("a", clientInferenceMaxAggregateBytes/2+1024)
	call.events <- clientInferenceCallEvent{delta: first}
	call.events <- clientInferenceCallEvent{delta: strings.Repeat("b", clientInferenceMaxAggregateBytes/2+1024)}
	select {
	case err := <-errCh:
		var providerErr *clientInferenceProviderError
		if !errors.As(err, &providerErr) || providerErr.Code != "malformed_response" {
			t.Fatalf("aggregate defense error = %v, want malformed_response", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("provider did not reject aggregate overflow")
	}
	if total := <-forwarded; total != len(first) {
		t.Fatalf("forwarded = %d, want %d", total, len(first))
	}
}

func TestClientInferenceProviderTerminalTextDefense(t *testing.T) {
	broker, client := newClientInferenceBrokerPair(t)
	broker.openGate()
	provider := &clientInferenceProvider{broker: broker, reauthorize: func(context.Context) error { return nil }}
	errCh := make(chan error, 1)
	go func() {
		_, err := provider.ChatStream(context.Background(), "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, nil)
		errCh <- err
	}()
	infer := readClientInferenceFrame(t, client)
	id, _ := infer["id"].(string)
	call := broker.lookup(id)
	if call == nil {
		t.Fatal("call not pending")
	}
	call.events <- clientInferenceCallEvent{terminal: &clientInferenceTerminal{text: strings.Repeat("x", clientInferenceMaxAggregateBytes+1), inputTokens: 1, outputTokens: 1}}
	select {
	case err := <-errCh:
		var providerErr *clientInferenceProviderError
		if !errors.As(err, &providerErr) || providerErr.Code != "malformed_response" {
			t.Fatalf("terminal text error = %v, want malformed_response", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("provider did not reject oversized terminal text")
	}
}

func TestClientInferenceProviderFrameCountDefense(t *testing.T) {
	broker, client := newClientInferenceBrokerPair(t)
	broker.openGate()
	provider := &clientInferenceProvider{broker: broker, reauthorize: func(context.Context) error { return nil }}
	errCh := make(chan error, 1)
	go func() {
		_, err := provider.ChatStream(context.Background(), "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, nil)
		errCh <- err
	}()
	infer := readClientInferenceFrame(t, client)
	id, _ := infer["id"].(string)
	call := broker.lookup(id)
	if call == nil {
		t.Fatal("call not pending")
	}
	for i := 0; i <= clientInferenceMaxFrames; i++ {
		call.events <- clientInferenceCallEvent{delta: "x"}
	}
	select {
	case err := <-errCh:
		var providerErr *clientInferenceProviderError
		if !errors.As(err, &providerErr) || providerErr.Code != "malformed_response" {
			t.Fatalf("frame count error = %v, want malformed_response", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("provider did not reject frame overflow")
	}
}

func TestClientInferenceBrokerResultAndErrorFrameBudgets(t *testing.T) {
	broker, _ := newClientInferenceBrokerPair(t)
	input := 1
	output := 1
	call, err := broker.register(context.Background(), "model", nil)
	if err != nil {
		t.Fatal(err)
	}
	call.frameCount = clientInferenceMaxFrames
	if broker.route(clientInferenceClientFrame{Type: "result", ID: call.id, Text: "x", InputTokens: &input, OutputTokens: &output}) {
		t.Fatal("over-budget result closed route")
	}
	select {
	case event := <-call.events:
		if event.terminal == nil || event.terminal.code != "malformed_response" {
			t.Fatalf("result budget event = %+v", event)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("over-budget result not terminated")
	}
	call2, err := broker.register(context.Background(), "model", nil)
	if err != nil {
		t.Fatal(err)
	}
	call2.frameCount = clientInferenceMaxFrames
	if broker.route(clientInferenceClientFrame{Type: "error", ID: call2.id, Code: "client_unavailable"}) {
		t.Fatal("over-budget error closed route")
	}
	select {
	case event := <-call2.events:
		if event.terminal == nil || event.terminal.code != "malformed_response" {
			t.Fatalf("error budget event = %+v", event)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("over-budget error not terminated")
	}
	call3, err := broker.register(context.Background(), "model", nil)
	if err != nil {
		t.Fatal(err)
	}
	if broker.route(clientInferenceClientFrame{Type: "result", ID: call3.id, Text: strings.Repeat("x", clientInferenceMaxAggregateBytes+1), InputTokens: &input, OutputTokens: &output}) {
		t.Fatal("oversized result closed route")
	}
	select {
	case event := <-call3.events:
		if event.terminal == nil || event.terminal.code != "malformed_response" {
			t.Fatalf("oversized result event = %+v", event)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("oversized result not terminated")
	}
}

func TestClientInferenceMixedAggregateTerminalBudgetBeforeForwarding(t *testing.T) {
	t.Setenv(clientInferenceSimulationEnv, "true")
	starter := &clientInferenceFakeStarter{}
	errCh := make(chan error, 1)
	forwarded := make(chan int, 1)
	starter.run = func(ctx context.Context, provider orchestrator.StreamingProvider) {
		total := 0
		_, err := provider.ChatStream(ctx, "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, func(delta string) error {
			total += len(delta)
			return nil
		})
		forwarded <- total
		errCh <- err
	}
	a := newClientInferenceTestAPI(t, &stubModelCatalog{}, starter)
	server := serveClientInference(t, a)
	conn := mustDialClientInference(t, server, "/api/v1/atp/v3/chats/cht_1/client-inference")
	writeClientInferenceFrame(t, conn, map[string]any{"type": "begin", "mode": "simulation", "message": "hi", "root_source": "project"})
	if frame := readClientInferenceFrame(t, conn); frame["type"] != "accepted" {
		t.Fatalf("frame = %v, want accepted", frame)
	}
	infer := readClientInferenceFrame(t, conn)
	id, _ := infer["id"].(string)
	delta := strings.Repeat("a", clientInferenceMaxAggregateBytes/2+1024)
	terminal := strings.Repeat("b", clientInferenceMaxAggregateBytes/2+1024)
	writeClientInferenceFrame(t, conn, map[string]any{"type": "delta", "id": id, "delta": delta})
	writeClientInferenceFrame(t, conn, map[string]any{"type": "result", "id": id, "text": terminal, "tool_calls": []map[string]any{}, "input_tokens": 1, "output_tokens": 1})
	select {
	case err := <-errCh:
		var providerErr *clientInferenceProviderError
		if !errors.As(err, &providerErr) || providerErr.Code != "malformed_response" {
			t.Fatalf("stream error = %v, want malformed_response", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("provider stream did not return after mixed overflow")
	}
	select {
	case total := <-forwarded:
		if total != len(delta) {
			t.Fatalf("forwarded bytes = %d, want only delta %d without terminal output", total, len(delta))
		}
	default:
		t.Fatal("forwarded total not reported")
	}
	writeClientInferenceFrame(t, conn, map[string]any{"type": "stop"})
	expectClientInferenceClosed(t, conn)
}

func TestClientInferenceProviderMixedAggregateTerminalDefense(t *testing.T) {
	broker, client := newClientInferenceBrokerPair(t)
	broker.openGate()
	provider := &clientInferenceProvider{broker: broker, reauthorize: func(context.Context) error { return nil }}
	errCh := make(chan error, 1)
	forwarded := make(chan int, 1)
	go func() {
		total := 0
		_, err := provider.ChatStream(context.Background(), "vendor/exact", []orchestrator.Message{{Role: "user", Content: "hi"}}, nil, func(delta string) error { total += len(delta); return nil })
		forwarded <- total
		errCh <- err
	}()
	infer := readClientInferenceFrame(t, client)
	id, _ := infer["id"].(string)
	call := broker.lookup(id)
	if call == nil {
		t.Fatal("call not pending")
	}
	delta := strings.Repeat("a", clientInferenceMaxAggregateBytes/2)
	terminal := strings.Repeat("b", clientInferenceMaxAggregateBytes/2)
	call.events <- clientInferenceCallEvent{delta: delta}
	call.events <- clientInferenceCallEvent{terminal: &clientInferenceTerminal{text: terminal, toolCalls: []orchestrator.ToolCall{{ID: "call_1", Name: "lookup", Arguments: strings.Repeat("c", 64)}}, inputTokens: 1, outputTokens: 1}}
	select {
	case err := <-errCh:
		var providerErr *clientInferenceProviderError
		if !errors.As(err, &providerErr) || providerErr.Code != "malformed_response" {
			t.Fatalf("mixed terminal error = %v, want malformed_response", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("provider did not reject mixed aggregate and terminal overflow")
	}
	if total := <-forwarded; total != len(delta) {
		t.Fatalf("forwarded = %d, want only delta %d without terminal output", total, len(delta))
	}
}

func TestClientInferenceBrokerMixedAggregateTerminalBudget(t *testing.T) {
	broker, _ := newClientInferenceBrokerPair(t)
	input := 1
	output := 1
	call, err := broker.register(context.Background(), "model", nil)
	if err != nil {
		t.Fatal(err)
	}
	delta := strings.Repeat("a", clientInferenceMaxAggregateBytes/2+1024)
	terminal := strings.Repeat("b", clientInferenceMaxAggregateBytes/2+1024)
	if broker.route(clientInferenceClientFrame{Type: "delta", ID: call.id, Delta: delta}) {
		t.Fatal("mixed delta closed route")
	}
	if broker.route(clientInferenceClientFrame{Type: "result", ID: call.id, Text: terminal, InputTokens: &input, OutputTokens: &output}) {
		t.Fatal("mixed result closed route")
	}
	select {
	case event := <-call.events:
		if event.delta != delta {
			t.Fatalf("delta event length = %d, want %d", len(event.delta), len(delta))
		}
	case <-time.After(10 * time.Second):
		t.Fatal("delta was not forwarded before mixed overflow")
	}
	select {
	case event := <-call.events:
		if event.terminal == nil || event.terminal.code != "malformed_response" {
			t.Fatalf("mixed result event = %+v, want malformed_response terminal", event)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("mixed result was not terminated")
	}
	select {
	case event := <-call.events:
		t.Fatalf("unexpected further output: %+v", event)
	default:
	}
	if got := broker.lookup(call.id); got != nil {
		t.Fatal("mixed-overflow call still pending")
	}
	toolsCall, err := broker.register(context.Background(), "model", []orchestrator.Tool{{Name: "lookup", Parameters: map[string]any{"type": "object"}}})
	if err != nil {
		t.Fatal(err)
	}
	toolDelta := strings.Repeat("a", clientInferenceMaxAggregateBytes/2)
	toolText := strings.Repeat("b", clientInferenceMaxAggregateBytes/2)
	arguments := `{"q":"` + strings.Repeat("c", clientInferenceMaxAggregateBytes/2) + `"}`
	if broker.route(clientInferenceClientFrame{Type: "delta", ID: toolsCall.id, Delta: toolDelta}) {
		t.Fatal("tool delta closed route")
	}
	if broker.route(clientInferenceClientFrame{Type: "result", ID: toolsCall.id, Text: toolText, ToolCalls: []clientInferenceToolCall{{ID: "call_1", Name: "lookup", Arguments: arguments}}, InputTokens: &input, OutputTokens: &output}) {
		t.Fatal("tool-mixed result closed route")
	}
	select {
	case event := <-toolsCall.events:
		if event.delta != toolDelta {
			t.Fatalf("tool delta event length = %d, want %d", len(event.delta), len(toolDelta))
		}
	case <-time.After(10 * time.Second):
		t.Fatal("tool delta was not forwarded before mixed overflow")
	}
	select {
	case event := <-toolsCall.events:
		if event.terminal == nil || event.terminal.code != "malformed_response" {
			t.Fatalf("tool-mixed result event = %+v, want malformed_response terminal", event)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("tool-mixed result was not terminated")
	}
	select {
	case event := <-toolsCall.events:
		t.Fatalf("unexpected further output: %+v", event)
	default:
	}
}

type simulatorMutableTargetResolver struct {
	mu     sync.Mutex
	target auth.ChatTarget
	err    error
}

func (r *simulatorMutableTargetResolver) ResolveChatTarget(context.Context, string, string) (auth.ChatTarget, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.target, r.err
}

func (r *simulatorMutableTargetResolver) set(target auth.ChatTarget, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.target = target
	r.err = err
}

func TestClientInferenceReauthorizeClosure(t *testing.T) {
	target := auth.ChatTarget{ChatID: "cht_1", ProjectID: testSimulatorProjectID, WorkspaceID: "wsp_1", TeamID: "team_1"}
	identity := auth.Identity{ProjectID: testSimulatorProjectID, KeyID: testSimulatorKeyID}
	control := &simulatorReauthControl{}
	ctx, err := auth.WithInternalIdentity(context.Background(), identity, control.reauthorize)
	if err != nil {
		t.Fatal(err)
	}
	resolver := &simulatorMutableTargetResolver{target: target}
	a := &api{authDB: resolver}
	reauthorize := a.clientInferenceReauthorize(identity, target)
	if err := reauthorize(ctx); err != nil {
		t.Fatalf("reauthorize live target: %v", err)
	}
	control.setErr(auth.ErrKeyRevoked)
	if err := reauthorize(ctx); !errors.Is(err, auth.ErrKeyRevoked) {
		t.Fatalf("reauthorize revoked = %v, want ErrKeyRevoked", err)
	}
	control.setErr(nil)
	otherCtx, err := auth.WithInternalIdentity(context.Background(), auth.Identity{ProjectID: testSimulatorProjectID, KeyID: "key_01ARZ3NDEKTSV4RRFFQ69G5FAW"}, control.reauthorize)
	if err != nil {
		t.Fatal(err)
	}
	if err := reauthorize(otherCtx); !errors.Is(err, auth.ErrInvalidClaims) {
		t.Fatalf("reauthorize switched identity = %v, want ErrInvalidClaims", err)
	}
	if err := reauthorize(context.Background()); !errors.Is(err, auth.ErrInvalidClaims) {
		t.Fatalf("reauthorize without callback = %v, want ErrInvalidClaims", err)
	}
	resolver.set(auth.ChatTarget{}, fmt.Errorf("%w: x", auth.ErrDatabase))
	if err := reauthorize(ctx); !errors.Is(err, auth.ErrDatabase) {
		t.Fatalf("reauthorize database = %v, want ErrDatabase", err)
	}
	resolver.set(auth.ChatTarget{ChatID: "cht_1", ProjectID: testSimulatorProjectID, WorkspaceID: "wsp_other", TeamID: "team_1"}, nil)
	if err := reauthorize(ctx); !errors.Is(err, auth.ErrChatNotFound) {
		t.Fatalf("reauthorize changed target = %v, want ErrChatNotFound", err)
	}
	a.authDB = nil
	if err := reauthorize(ctx); !errors.Is(err, auth.ErrDatabase) {
		t.Fatalf("reauthorize nil resolver = %v, want ErrDatabase", err)
	}
}
