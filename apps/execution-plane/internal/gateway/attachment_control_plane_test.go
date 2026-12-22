package gateway

import "testing"

func TestAttachmentControlPlaneURL(t *testing.T) {
	for input, want := range map[string]string{
		"":                                 "http://control-plane",
		"https://attachments.example.test": "https://attachments.example.test",
	} {
		if got := attachmentControlPlaneURL(input); got != want {
			t.Errorf("attachmentControlPlaneURL(%q) = %q, want %q", input, got, want)
		}
	}
}
