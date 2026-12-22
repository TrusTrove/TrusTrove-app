package db

import (
	"errors"
)

// ErrNotFound is returned when a database record is not found.
var ErrNotFound = errors.New("record not found")

// DBError wraps database errors with context and request tracking capability.
type DBError struct {
	Err       error
	Message   string
	Operation string
}

func (e *DBError) Error() string {
	if e.Message != "" {
		return e.Message + ": " + e.Err.Error()
	}
	return e.Err.Error()
}

func (e *DBError) Unwrap() error {
	return e.Err
}

// WrapDBError wraps an error with an operation name.
func WrapDBError(op string, err error, msg string) error {
	if err == nil {
		return nil
	}
	return &DBError{
		Err:       err,
		Message:   msg,
		Operation: op,
	}
}
