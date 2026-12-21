package gateway

func attachmentControlPlaneURL(value string) string {
	if value == "" {
		return "http://control-plane"
	}
	return value
}
