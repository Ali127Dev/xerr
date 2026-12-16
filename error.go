package xerr

import (
	"encoding/json"
	"strings"
)

// Error represents a structured application error.
type Error struct {
	code        Code
	message     string
	err         error
	diagnostics map[DiagnosticKey]string
	meta        map[string]ErrorReason
}

func (e *Error) Error() string {
	var b strings.Builder

	b.WriteString(e.code.String())

	if e.message != "" {
		b.WriteString(": ")
		b.WriteString(e.message)
	}

	if len(e.meta) > 0 {
		b.WriteString(" [")
		i := 0
		for field, reason := range e.meta {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(field)
			b.WriteByte('=')
			b.WriteString(reason.String())
			i++
		}
		b.WriteByte(']')
	}

	if len(e.diagnostics) > 0 {
		b.WriteString(" {")
		i := 0
		for key, value := range e.diagnostics {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(string(key))
			b.WriteByte('=')
			b.WriteString(value)
			i++
		}
		b.WriteByte('}')
	}

	if e.err != nil {
		b.WriteString(": ")
		b.WriteString(e.err.Error())
	}

	return b.String()
}

func (e *Error) Unwrap() error { return e.err }

// Is reports whether target is an *Error with the same Code and Meta and,
// if target has a message, the same message. A target without a message
// matches any message.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	if !ok || e == nil || t == nil {
		return false
	}
	if e.code != t.code {
		return false
	}
	if t.message != "" && e.message != t.message {
		return false
	}
	if len(e.meta) != len(t.meta) {
		return false
	}
	for k, v := range t.meta {
		if e.meta[k] != v {
			return false
		}
	}
	return true
}

func (e *Error) Code() Code      { return e.code }
func (e *Error) Message() string { return e.message }
func (e *Error) Err() error      { return e.err }

func (e *Error) Meta() map[string]ErrorReason {
	if e.meta == nil {
		return nil
	}
	cp := make(map[string]ErrorReason, len(e.meta))
	for k, v := range e.meta {
		cp[k] = v
	}
	return cp
}

func (e *Error) Diagnostics() map[DiagnosticKey]string {
	if e.diagnostics == nil {
		return nil
	}
	cp := make(map[DiagnosticKey]string, len(e.diagnostics))
	for k, v := range e.diagnostics {
		cp[k] = v
	}
	return cp
}

func (e *Error) HTTPStatus() int {
	return e.code.HTTPStatus()
}

func (e *Error) MarshalJSON() ([]byte, error) {
	type response struct {
		Code    Code                   `json:"code"`
		Message string                 `json:"message,omitempty"`
		Meta    map[string]ErrorReason `json:"meta,omitempty"`
	}

	return json.Marshal(response{
		Code:    e.code,
		Message: e.message,
		Meta:    e.meta,
	})
}
