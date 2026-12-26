package traderouter

import (
	"errors"
	"fmt"
)

type sentinelError struct {
	msg    string
	parent error
}

func (e *sentinelError) Error() string { return e.msg }
func (e *sentinelError) Unwrap() error { return e.parent }

// Sentinel errors returned by TradeRouter operations.
// Callers should inspect errors using errors.Is.
var (
	// ErrInvalidArgument indicates an invalid argument value.
	ErrInvalidArgument = errors.New("invalid argument")
	// ErrOutOfRange indicates a numeric or enum argument is outside its permitted range.
	// Errors wrapping ErrOutOfRange also match ErrInvalidArgument.
	ErrOutOfRange error = &sentinelError{msg: "argument out of range", parent: ErrInvalidArgument}
	// ErrInvalidOperation indicates an operation cannot be completed in the current state or configuration.
	ErrInvalidOperation = errors.New("invalid operation")
	// ErrFormat indicates input text could not be parsed in the expected format.
	ErrFormat = errors.New("format error")
	// ErrInvalidData indicates embedded or cached data is missing, corrupt, or invalid.
	ErrInvalidData = errors.New("invalid data")
)

type codedError struct {
	sentinel error
	msg      string
	param    string
	cause    error
}

func (e *codedError) Error() string {
	return e.msg
}

func (e *codedError) Is(target error) bool {
	if target == e.sentinel {
		return true
	}
	return e.sentinel == ErrOutOfRange && target == ErrInvalidArgument
}

// Unwrap returns the underlying error, if any.
func (e *codedError) Unwrap() error {
	return e.cause
}

// Param returns the parameter name associated with the error, if any.
func (e *codedError) Param() string {
	return e.param
}

func argErrorf(format string, args ...any) error {
	return &codedError{sentinel: ErrInvalidArgument, msg: fmt.Sprintf(format, args...)}
}

func rangeErrorf(param, format string, args ...any) error {
	return &codedError{sentinel: ErrOutOfRange, param: param, msg: fmt.Sprintf(format, args...)}
}

func opErrorf(format string, args ...any) error {
	return &codedError{sentinel: ErrInvalidOperation, msg: fmt.Sprintf(format, args...)}
}

func formatErrorf(format string, args ...any) error {
	return &codedError{sentinel: ErrFormat, msg: fmt.Sprintf(format, args...)}
}

// dataErrorf accepts %w, so callers can still find the cause with errors.Is and errors.As.
func dataErrorf(format string, args ...any) error {
	err := fmt.Errorf(format, args...)
	return &codedError{sentinel: ErrInvalidData, msg: err.Error(), cause: errors.Unwrap(err)}
}
