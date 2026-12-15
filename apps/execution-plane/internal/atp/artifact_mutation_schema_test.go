package atp

import "testing"

func TestArtifactMutationSchemaStrict(t *testing.T) {
	t.Parallel()
	sch := atpSchema(t)
	valid := newAgentEnvelope("agent.artifact.mutation", `{"artifact_id":"art_01J5ABCDEFGHJKMNPQRSTVWXYZ","path":"/artifact/report.md","operation":"created"}`)
	if err := validateRaw(t, sch, "valid mutation", valid); err != nil {
		t.Errorf("valid mutation rejected: %v", err)
	}
	invalid := map[string]string{
		"missing operation": newAgentEnvelope("agent.artifact.mutation", `{"artifact_id":"art_01J5ABCDEFGHJKMNPQRSTVWXYZ","path":"/artifact/report.md"}`),
		"missing path":      newAgentEnvelope("agent.artifact.mutation", `{"artifact_id":"art_01J5ABCDEFGHJKMNPQRSTVWXYZ","operation":"deleted"}`),
		"bad operation":     newAgentEnvelope("agent.artifact.mutation", `{"artifact_id":"art_01J5ABCDEFGHJKMNPQRSTVWXYZ","path":"/artifact/report.md","operation":"moved"}`),
		"non artifact path": newAgentEnvelope("agent.artifact.mutation", `{"artifact_id":"art_01J5ABCDEFGHJKMNPQRSTVWXYZ","path":"/wiki/report.md","operation":"created"}`),
		"extra field":       newAgentEnvelope("agent.artifact.mutation", `{"artifact_id":"art_01J5ABCDEFGHJKMNPQRSTVWXYZ","path":"/artifact/report.md","operation":"created","size":10}`),
		"producer identity": newAgentEnvelope("agent.artifact.mutation", `{"artifact_id":"art_01J5ABCDEFGHJKMNPQRSTVWXYZ","path":"/artifact/report.md","operation":"created","file_id":"00"}`),
		"null turn":         `{"v":3,"id":"` + validEvtID + `","seq":1,"ts":"` + validTS + `","chat_id":"` + validChatID + `","turn_id":null,"agent":{"instance_id":"` + validAgentID + `","name":"researcher","role":"member","parent_id":null},"type":"agent.artifact.mutation","data":{"artifact_id":"art_01J5ABCDEFGHJKMNPQRSTVWXYZ","path":"/artifact/report.md","operation":"created"}}`,
		"nested mutation":   `{"v":3,"id":"` + validEvtID + `","seq":1,"ts":"` + validTS + `","chat_id":"` + validChatID + `","turn_id":null,"agent":null,"type":"task.event","data":{"task_id":"task_01J5ABCDEFGHJKMNPQRSTVWXYZ","origin_turn_id":"` + validTurnID + `","event_type":"agent.artifact.mutation","event_payload":{"artifact_id":"art_01J5ABCDEFGHJKMNPQRSTVWXYZ","path":"/artifact/report.md","operation":"deleted"}}}`,
	}
	for name, raw := range invalid {
		if name == "nested mutation" {
			if err := validateRaw(t, sch, name, raw); err != nil {
				t.Errorf("%s rejected: %v", name, err)
			}
			continue
		}
		if err := validateRaw(t, sch, name, raw); err == nil {
			t.Errorf("%s accepted, want rejection", name)
		}
	}
}
