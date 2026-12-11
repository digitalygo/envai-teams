package usage

func BillingOperation(scope Scope) string {
	if scope.OriginType == "classification" {
		return "decisions"
	}
	if scope.Phase != "" {
		return scope.Phase
	}
	return scope.Purpose
}
