package gateway

import (
	"slices"
	"testing"
)

func TestArtifactCapabilityOnlyAdvertisedForV3(t *testing.T) {
	for _, version := range []int{2, 3} {
		capabilities := CapabilitiesFor(version)
		if slices.Contains(capabilities.EventTypes, "agent.artifact") != (version == 3) {
			t.Fatal("artifact event capability mismatch")
		}
		if slices.Contains(capabilities.EventTypes, "agent.artifact.mutation") != (version == 3) {
			t.Fatal("artifact mutation event capability mismatch")
		}
		if slices.Contains(capabilities.Features, "agent_artifacts") != (version == 3) {
			t.Fatal("artifact feature capability mismatch")
		}
	}
}
