package lab

import "errors"

// errorFromString adapts a stored error text back into an error value.
func errorFromString(s string) error {
	if s == "" {
		return nil
	}
	return errors.New(s)
}
