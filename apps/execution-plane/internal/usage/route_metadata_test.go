package usage

import (
	"context"
	"encoding/json"
	"testing"
)

type routeRecorder struct {
	intent Intent
}

func (r *routeRecorder) Begin(_ context.Context, intent Intent) error {
	r.intent = intent
	return nil
}

func (r *routeRecorder) Finish(context.Context, Intent, Observation) error {
	return nil
}

func TestRouteMetadataSurvivesPreparationAndSpool(t *testing.T) {
	recorder := &routeRecorder{}
	ctx := WithRouteMetadata(WithScope(context.Background(), usageScopeFixture()), RouteMetadata{ProviderKey: "openrouter", UpstreamModel: "vendor/upstream"})
	intent, err := Prepare(ctx, recorder, "openrouter", "account", "logical/model", "")
	if err != nil {
		t.Fatal(err)
	}
	if intent.Model != "logical/model" || intent.RouteProvider != "openrouter" || intent.UpstreamModel != "vendor/upstream" || recorder.intent.RouteProvider != "openrouter" || recorder.intent.UpstreamModel != "vendor/upstream" {
		t.Fatalf("prepared intent = %+v recorder = %+v", intent, recorder.intent)
	}
	data, err := json.Marshal(observationEnvelope{Intent: intent})
	if err != nil {
		t.Fatal(err)
	}
	var decoded observationEnvelope
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Intent.RouteProvider != "openrouter" || decoded.Intent.UpstreamModel != "vendor/upstream" || decoded.Intent.Model != "logical/model" {
		t.Fatalf("spool round trip = %+v", decoded.Intent)
	}
	var metadata map[string]string
	if err := json.Unmarshal(invocationMetadata(intent), &metadata); err != nil {
		t.Fatal(err)
	}
	if metadata["route_provider"] != "openrouter" || metadata["upstream_model"] != "vendor/upstream" {
		t.Fatalf("invocation metadata = %+v", metadata)
	}
	var identityMetadata map[string]string
	identity := Intent{Scope: usageScopeFixture(), Model: "logical/model"}
	if err := json.Unmarshal(invocationMetadata(identity), &identityMetadata); err != nil {
		t.Fatal(err)
	}
	if _, ok := identityMetadata["route_provider"]; ok {
		t.Fatalf("identity route retained internal metadata: %+v", identityMetadata)
	}
	if _, ok := identityMetadata["upstream_model"]; ok {
		t.Fatalf("identity route retained internal metadata: %+v", identityMetadata)
	}
}
