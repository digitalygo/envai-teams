package usage

func BillingOperation(scope Scope) string {
	if scope.Phase != "" {
		return scope.Phase
	}
	return scope.Purpose
}
