package orchestrator

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/digitalygo/envai-teams/apps/execution-plane/internal/clienttools"
	"strings"
	"testing"
	"time"
)

type pagingFixtureKey struct{ private ed25519.PrivateKey }

func (key pagingFixtureKey) ActiveSigningKey(context.Context) (string, ed25519.PrivateKey, error) {
	return "fixture", key.private, nil
}

type pagingFixtureSigner struct {
	real     clienttools.RequestSigner
	payloads []string
}

func (s *pagingFixtureSigner) Sign(ctx context.Context, payload []byte) (string, string, error) {
	s.payloads = append(s.payloads, string(payload))
	return s.real.Sign(ctx, payload)
}

func TestGenericFieldPolicyRealSignedToolLoop(t *testing.T) {
	turn := newTrustTurn(t, trustProjectA)
	tool := genericFieldTool()
	team := testTeam(nil, member("researcher", nil))
	team.Orchestrator.ExternalToolsEnabled = []ToolSpec{{Name: tool.Name}}
	provider := newFakeProvider([]providerHandler{
		respondUsage("", 10, 20, clientToolCall("call_fixture", tool.Name, `{"limit":17,"offset":123456789,"id":"record_1","query":"Din Din","note":"Din Din"}`)),
		respond("Verified result"),
	}, nil)
	rt := newTestRuntime(&fakeResolver{team: team}, provider)
	def := clientToolDef(tool.Name, time.Second)
	def.Parameters, _ = json.Marshal(tool.Parameters)
	def.PII = tool.PII
	rt.SetClientToolsRegistry(&fakeClientToolsRegistry{defs: []clienttools.Definition{def}})
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer := &pagingFixtureSigner{real: clienttools.NewSigner(pagingFixtureKey{private: privateKey})}
	broker := clienttools.NewForegroundBroker(signer, "cht_1", "cmpl_1")
	req := testRequest("cht_1", testUser("Find synthetic records"))
	req.ProjectID, req.CompletionID, req.Anonymize, req.PrivacyTurn, req.ClientTools = trustProjectA, "cmpl_1", true, turn, broker
	var events EventBuffer
	type completed struct {
		result Completion
		err    error
	}
	done := make(chan completed, 1)
	go func() {
		result, err := rt.ExecuteTurn(context.Background(), req, &events)
		done <- completed{result, err}
	}()
	event := waitForEvent(t, &events, EventAgentToolRequest)
	args := event.Payload["args"].(map[string]any)
	if args["query"] != "Din Din" || args["note"] != "Din Din" || args["id"] != "record_1" || args["limit"] != float64(17) || args["offset"] != float64(123456789) {
		t.Fatal("signed local arguments changed")
	}
	sig := event.Payload["signature"].(map[string]any)
	scoped := sig["scoped"].(map[string]any)
	if len(signer.payloads) != 2 {
		t.Fatal("missing signature preimages")
	}
	for i, proof := range []map[string]any{sig, scoped} {
		payload := signer.payloads[i]
		raw, err := base64.RawURLEncoding.DecodeString(proof["sig"].(string))
		if err != nil || !ed25519.Verify(publicKey, []byte(payload), raw) {
			t.Fatal("invalid signature")
		}
		if !strings.Contains(payload, `"limit":17`) || !strings.Contains(payload, "Din Din") || ed25519.Verify(publicKey, []byte(strings.Replace(payload, `"limit":17`, `"limit":18`, 1)), raw) {
			t.Fatal("signature failed to bind exact local payload")
		}
	}
	callID := event.Payload["call_id"].(string)
	raw := `{"name":"Din Din","notes":"Din Din","count":123456789,"id":"record_1"}`
	protect := func(ctx context.Context, value string) (string, error) { return protectText(ctx, turn, value) }
	if err := broker.ResolveWithPII("unknown", raw, false, nil, protect); !errors.Is(err, clienttools.ErrNotFound) {
		t.Fatal("unknown call accepted", err)
	}
	if err := broker.ResolveWithPII(callID, raw, false, []string{"/id"}, protect); !errors.Is(err, clienttools.ErrInvalidPIIPolicy) {
		t.Fatal("none field opt-in admitted", err)
	}
	if err := broker.ResolveWithPII(callID, raw, false, []string{"/notes"}, protect); err != nil {
		t.Fatal(err)
	}
	if err := broker.ResolveWithPII(callID, raw, false, nil, protect); !errors.Is(err, clienttools.ErrAlreadyResolved) {
		t.Fatal("duplicate completion accepted", err)
	}
	select {
	case result := <-done:
		if result.err != nil || result.result.Status != StatusSucceeded {
			t.Fatal(result.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("turn timed out")
	}
	calls := provider.ParentCalls()
	if len(calls) != 2 {
		t.Fatal("wrong inference count")
	}
	foundCall, foundResult := false, false
	for _, m := range calls[1].messages {
		for _, c := range m.ToolCalls {
			if c.Name == tool.Name {
				foundCall = true
				if !strings.Contains(c.Arguments, `"query":"[ORG_1]"`) || !strings.Contains(c.Arguments, `"note":"Din Din"`) || !strings.Contains(c.Arguments, `"limit":17`) {
					t.Fatal("wrong provider projection")
				}
			}
		}
		if m.Role == "tool" {
			foundResult = true
			if strings.Contains(m.Content, "Din Din") || !strings.Contains(m.Content, `"name":"[ORG_1]"`) || !strings.Contains(m.Content, `"notes":"[ORG_1]"`) || !strings.Contains(m.Content, `"count":123456789`) {
				t.Fatal("wrong output projection")
			}
		}
	}
	if !foundCall || !foundResult {
		t.Fatal("missing tool exchange")
	}
}
