package atp

import (
	"testing"
)

func scopedRequestData(scoped string) string {
	return `{"call_id":"tc_01J5ABCDEFGHJKMNPQRSTVWXYZ","tool_name":"send_email","kind":"client","args":{"to":"synthetic@example.test"},"signature":{"alg":"EdDSA","kid":"sig_test","sig":"legacy-synthetic","scoped":` + scoped + `}}`
}

func legacyRequestData() string {
	return `{"call_id":"tc_01J5ABCDEFGHJKMNPQRSTVWXYZ","tool_name":"send_email","kind":"client","args":{"to":"synthetic@example.test"},"signature":{"alg":"EdDSA","kid":"sig_test","sig":"legacy-synthetic"}}`
}

func TestScopedSignatureSchemaPositive(t *testing.T) {
	t.Parallel()
	sch := atpSchema(t)
	envelope := newAgentEnvelope("agent.tool.request", scopedRequestData(`{"version":1,"kid":"sig_test","sig":"scoped-synthetic"}`))
	if err := validateRaw(t, sch, "scoped positive", envelope); err != nil {
		t.Fatalf("scoped request rejected: %v", err)
	}
	legacy := newAgentEnvelope("agent.tool.request", legacyRequestData())
	if err := validateRaw(t, sch, "legacy positive", legacy); err != nil {
		t.Fatalf("legacy request rejected: %v", err)
	}
}

func TestScopedSignatureSchemaReject(t *testing.T) {
	t.Parallel()
	sch := atpSchema(t)
	cases := []struct {
		name   string
		scoped string
	}{
		{name: "version two", scoped: `{"version":2,"kid":"sig_test","sig":"scoped-synthetic"}`},
		{name: "version string", scoped: `{"version":"1","kid":"sig_test","sig":"scoped-synthetic"}`},
		{name: "missing kid", scoped: `{"version":1,"sig":"scoped-synthetic"}`},
		{name: "missing sig", scoped: `{"version":1,"kid":"sig_test"}`},
		{name: "missing version", scoped: `{"kid":"sig_test","sig":"scoped-synthetic"}`},
		{name: "extra field", scoped: `{"version":1,"kid":"sig_test","sig":"scoped-synthetic","extra":1}`},
		{name: "wrong kid type", scoped: `{"version":1,"kid":1,"sig":"scoped-synthetic"}`},
		{name: "wrong sig type", scoped: `{"version":1,"kid":"sig_test","sig":1}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			envelope := newAgentEnvelope("agent.tool.request", scopedRequestData(tc.scoped))
			if err := validateRaw(t, sch, tc.name, envelope); err == nil {
				t.Fatalf("invalid scoped accepted: %s", tc.name)
			}
		})
	}
}

func TestScopedSignatureSchemaRejectsNullScoped(t *testing.T) {
	t.Parallel()
	sch := atpSchema(t)
	envelope := newAgentEnvelope("agent.tool.request", scopedRequestData(`null`))
	if err := validateRaw(t, sch, "null scoped", envelope); err == nil {
		t.Fatal("null scoped accepted")
	}
}

func TestScopedSignatureSchemaRejectsMissingLegacyFields(t *testing.T) {
	t.Parallel()
	sch := atpSchema(t)
	data := `{"call_id":"tc_01J5ABCDEFGHJKMNPQRSTVWXYZ","tool_name":"send_email","kind":"client","args":{"to":"synthetic@example.test"},"signature":{"alg":"EdDSA","kid":"sig_test","scoped":{"version":1,"kid":"sig_test","sig":"scoped-synthetic"}}}`
	envelope := newAgentEnvelope("agent.tool.request", data)
	if err := validateRaw(t, sch, "missing legacy sig", envelope); err == nil {
		t.Fatal("request without legacy sig accepted")
	}
}
