package attachments

import "testing"

func TestAttachmentsEnabledDefaultsAndOverrides(t *testing.T) {
	for _, tt := range []struct {
		name, flag, token string
		want              bool
	}{
		{"unconfigured", "", "", false},
		{"configured", "", "fixture", true},
		{"explicitly enabled", "true", "", true},
		{"explicitly disabled", "false", "fixture", false},
		{"invalid value", "yes", "fixture", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("CHAT_ATTACHMENTS_ENABLED", tt.flag)
			t.Setenv("CHAT_ATTACHMENTS_SERVICE_TOKEN", tt.token)
			if got := Enabled(); got != tt.want {
				t.Fatalf("Enabled() = %v, want %v", got, tt.want)
			}
		})
	}
}
