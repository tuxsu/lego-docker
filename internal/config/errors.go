package config

type safeError struct {
	message string
	cause   error
}

func (err *safeError) Error() string { return err.message }
func (err *safeError) Unwrap() error { return err.cause }

func safeFailure(message string, cause error) error {
	return &safeError{message: message, cause: cause}
}
