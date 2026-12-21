package attachments

import "os"

func Enabled() bool {
	value := os.Getenv("CHAT_ATTACHMENTS_ENABLED")
	if value != "" {
		return value == "true"
	}
	return os.Getenv("CHAT_ATTACHMENTS_SERVICE_TOKEN") != ""
}
