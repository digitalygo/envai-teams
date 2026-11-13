package atp

import "testing"

func TestArtifactLocationsAreAdditiveV3Fields(t *testing.T) {
	for _, data := range []string{
		`{"artifact_id":"art_one","name":"report.md","media_type":"text/markdown","size":10,"path":"/artifact/report.md"}`,
		`{"artifact_id":"art_one","name":"image.png","media_type":"image/png","size":10,"generation_id":"generation-one","expires_at":"2026-11-13T23:00:00Z"}`,
	} {
		if err := atpSchema(t).Validate(decodeJSON(t, newAgentEnvelope("agent.artifact", data))); err != nil {
			t.Fatal(err)
		}
	}
	for _, data := range []string{
		`{"artifact_id":"art_one","name":"report.md","media_type":"text/markdown","size":10,"path":"/wiki/artifacts/report.md"}`,
		`{"artifact_id":"art_one","name":"image.png","media_type":"image/png","size":10,"expires_at":"invalid"}`,
	} {
		if err := atpSchema(t).Validate(decodeJSON(t, newAgentEnvelope("agent.artifact", data))); err == nil {
			t.Fatal("invalid artifact accepted")
		}
	}
}
