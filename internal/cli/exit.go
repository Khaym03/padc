package cli

import (
	"encoding/json"
	"fmt"
	"io"
)

// Exit codes enforced across all padc CLI commands.
const (
	ExitOK    = 0 // Success.
	ExitError = 1 // Domain or validation failure.
	ExitUsage = 2 // Invalid flags, arguments, or CLI usage.
)

// CodedError carries an explicit exit code and machine-readable error kind.
type CodedError struct {
	Code   int
	Kind   string
	Err    error
	Silent bool // Suppress writing to stderr when stdout already carries a structured report.
}

func (e *CodedError) Error() string {
	if e.Err == nil {
		return ""
	}
	return e.Err.Error()
}

func (e *CodedError) Unwrap() error {
	return e.Err
}

// SilentExitError returns a CodedError that exits with code without writing to stderr.
func SilentExitError(code int) error {
	return &CodedError{
		Code:   code,
		Kind:   "domain_error",
		Silent: true,
	}
}

// UsageError wraps an error as a CLI usage failure (exit code 2).
func UsageError(err error) error {
	if err == nil {
		return nil
	}
	return &CodedError{
		Code: ExitUsage,
		Kind: "usage_error",
		Err:  err,
	}
}

// DomainError wraps an error as a domain/validation failure (exit code 1).
func DomainError(err error) error {
	if err == nil {
		return nil
	}
	return &CodedError{
		Code: ExitError,
		Kind: "domain_error",
		Err:  err,
	}
}

type jsonErrorEnvelope struct {
	Error jsonErrorDetail `json:"error"`
}

type jsonErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// writeError renders an error to w in plain text or structured JSON with no ANSI codes.
func writeError(w io.Writer, asJSON bool, kind string, err error) {
	if asJSON {
		env := jsonErrorEnvelope{
			Error: jsonErrorDetail{
				Code:    kind,
				Message: err.Error(),
			},
		}
		data, marshalErr := json.Marshal(env)
		if marshalErr == nil {
			_, _ = fmt.Fprintf(w, "%s\n", data)
			return
		}
	}
	_, _ = fmt.Fprintf(w, "Error: %s\n", err.Error())
}
