package orchestrator

func MarkProtectedHistory(messages []Message) {
	for i := range messages {
		messages[i].protectedHistory = true
	}
}
func IsProtectedHistory(message Message) bool { return message.protectedHistory }

// MarkProtectedDisplayInput records trusted chat preflight provenance.
func MarkProtectedDisplayInput(req *CompletionRequest) {
	req.displayInputProtected = true
}
