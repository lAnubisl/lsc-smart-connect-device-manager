package deviceapi

import (
	"errors"
	"fmt"
)

// RequestError retains the underlying request failure for diagnostics and
// errors.Is/As. Use UserMessage when displaying it in the browser.
type RequestError struct {
	message string
	cause   error
}

func (e *RequestError) Error() string { return fmt.Sprintf("%s %v", e.message, e.cause) }
func (e *RequestError) Unwrap() error { return e.cause }

// UserMessage returns the public error message without transport or decode details.
// Other API errors already contain public messages and are returned unchanged.
func UserMessage(err error) string {
	if err == nil {
		return ""
	}
	var requestErr *RequestError
	if errors.As(err, &requestErr) {
		return requestErr.message
	}
	return err.Error()
}
