package xerr

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

// Error represents a structured application error.
//
// An Error always carries its full detail in memory — every field below
// — so a single value works for both destinations: pass it to your
// logger directly (via Error(), or by logging Code/Kind/Diagnostics as
// structured fields) and pass the same value to json.Marshal for the
// HTTP response. The two destinations see different things on purpose:
//
//	field        goes to your logs (Error() / accessors)   goes to the client (MarshalJSON)
//	----------   -----------------------------------------  -------------------------------
//	Code         always                                     always — real code if Exposed,
//	                                                         otherwise CodeInternalError
//	Kind         always                                     never (not serialized)
//	Message      always                                     only if Exposed
//	Params       always                                     only if Exposed
//	Violations   always                                     only if Exposed
//	Diagnostics  always                                     never — not even when Exposed
//	Err (cause)  always (via Error() / Unwrap())             never
//	Stack        always, if captured (via Stack())           never
//
// Exposed defaults from Kind: KindDomain and KindApplication are safe by
// default, KindInfrastructure and KindUnknown are not — see Kind.Safe.
// WithExpose overrides the default per error when a case genuinely needs
// it. Diagnostics are the one field with no exposure switch at all: they
// exist specifically for data that must never reach a client (internal
// identifiers, operation names, raw connection strings, ...), so treat
// WithDiagnostic as the "this can never leak" bucket and WithMessage /
// WithViolation as the "this is fine to leak, subject to Exposed" bucket.
type Error struct {
	// code is always logged and always present in the client response —
	// as the real Code when Exposed, or CodeInternalError otherwise.
	code Code

	// kind is always logged. Never sent to the client; it only decides
	// the Exposed default.
	kind Kind

	// message is always logged. Sent to the client only when Exposed.
	message string

	// params carries error-level dynamic detail a client-facing message
	// template needs (e.g. {"resource": "product", "max": 5}), set via
	// WithParam. Always logged. Sent to the client only when Exposed —
	// exactly like message and violations. Unlike diagnostics, this is
	// the "fine to leak, subject to Exposed" bucket, not the "never
	// leaks" one.
	params map[string]any

	// err is the wrapped cause. Always logged (Error()/Unwrap()/errors.As
	// walk it in full). Never sent to the client, regardless of Exposed.
	err error

	// expose is the WithExpose override, nil meaning "use kind.Safe()".
	expose *bool

	// violations is always logged. Sent to the client only when Exposed.
	violations []Violation

	// diagnostics is always logged, and never sent to the client — not
	// even when Exposed. Put anything here that must never leak.
	diagnostics map[DiagnosticKey]string

	// stack is the call stack captured by WithStack or Recover, if any.
	// Always logged (via Stack()), never sent to the client.
	stack []uintptr

	// origin is the error this one was derived from using With, if any. It
	// exists only so Is can recognize the derived error as its sentinel.
	origin *Error
}

// nilString is what Error() and the fmt verbs render for a nil *Error.
const nilString = "<nil>"

// Error renders a single-line, log-oriented description: code, kind,
// message, violations, params, diagnostics, and the wrapped cause. It
// includes data that must never reach a client — use MarshalJSON for
// responses, never Error(). Safe to call on a nil *Error.
func (e *Error) Error() string {
	if e == nil {
		return nilString
	}

	var b strings.Builder

	b.WriteString(e.code.String())
	b.WriteString(" (")
	b.WriteString(e.kind.String())
	b.WriteByte(')')

	if e.message != "" {
		b.WriteString(": ")
		b.WriteString(e.message)
	}

	if len(e.violations) > 0 {
		b.WriteString(" [")
		for i, v := range e.violations {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(v.Field)
			b.WriteByte('=')
			b.WriteString(v.Reason.String())
		}
		b.WriteByte(']')
	}

	if len(e.params) > 0 {
		keys := slices.Sorted(maps.Keys(e.params))

		b.WriteString(" <")
		for i, k := range keys {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(k)
			b.WriteByte('=')
			fmt.Fprintf(&b, "%v", e.params[k])
		}
		b.WriteByte('>')
	}

	if len(e.diagnostics) > 0 {
		keys := slices.Sorted(maps.Keys(e.diagnostics))

		b.WriteString(" {")
		for i, k := range keys {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(string(k))
			b.WriteByte('=')
			b.WriteString(e.diagnostics[k])
		}
		b.WriteByte('}')
	}

	if e.err != nil {
		b.WriteString(": ")
		b.WriteString(e.err.Error())
	}

	return b.String()
}

// Format implements fmt.Formatter. %s and %v print Error(); %+v prints
// Error() followed by the captured stack (if any) on the next lines; %q
// prints Error() as a quoted string.
func (e *Error) Format(s fmt.State, verb rune) {
	switch verb {
	case 'v':
		_, _ = io.WriteString(s, e.Error())
		if s.Flag('+') && e != nil && len(e.stack) > 0 {
			_, _ = io.WriteString(s, "\n")
			_, _ = io.WriteString(s, e.Stack())
		}
	case 's':
		_, _ = io.WriteString(s, e.Error())
	case 'q':
		_, _ = io.WriteString(s, strconv.Quote(e.Error()))
	default:
		_, _ = fmt.Fprintf(s, "%%!%c(*xerr.Error=%s)", verb, e.Error())
	}
}

// Unwrap returns the wrapped cause, if any.
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.err
}

// Is reports whether e is an occurrence of target, for errors.Is. The Codes
// must be equal, and every detail target carries must be present in e:
//
//   - its message, if set, must be equal;
//   - each of its params must be in e with an equal value;
//   - each of its violations must be in e (same field and reason, and at
//     least the same params).
//
// Extra detail on e is ignored, so a target with only a Code, such as
// xerr.New(xerr.CodeNotFound), matches every error with that Code, while
// two errors that share a Code but describe different things don't match.
// Kind, diagnostics, the cause and the stack are never compared.
//
// An error derived from target using With always matches it, even if With
// replaced some of target's detail. To test the Code alone, use HasCode.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	if !ok || e == nil || t == nil {
		return false
	}
	for o := e.origin; o != nil; o = o.origin {
		if o == t {
			return true
		}
	}
	if e.code != t.code || (t.message != "" && e.message != t.message) {
		return false
	}
	if !containsParams(e.params, t.params) {
		return false
	}
	for _, want := range t.violations {
		if !slices.ContainsFunc(e.violations, func(v Violation) bool {
			return v.Field == want.Field && v.Reason == want.Reason && containsParams(v.Params, want.Params)
		}) {
			return false
		}
	}
	return true
}

// containsParams reports whether every entry of want is in have. Values
// are free-form and may not be comparable with ==, hence DeepEqual.
func containsParams(have, want map[string]any) bool {
	for k, w := range want {
		if h, ok := have[k]; !ok || !reflect.DeepEqual(h, w) {
			return false
		}
	}
	return true
}

// Code returns the machine-readable error code. Safe to log always; safe
// to return to a client always (MarshalJSON substitutes CodeInternalError
// for the real value when the error is not Exposed). A nil *Error
// reports "".
func (e *Error) Code() Code {
	if e == nil {
		return ""
	}
	return e.code
}

// Kind returns the error's classification. Log-only: never sent to a
// client, and not part of MarshalJSON's output.
func (e *Error) Kind() Kind {
	if e == nil {
		return ""
	}
	return e.kind
}

// Message returns the human-readable message, if any. Safe to log
// always. Only sent to a client when Exposed is true.
func (e *Error) Message() string {
	if e == nil {
		return ""
	}
	return e.message
}

// Err returns the wrapped underlying cause, if any. Log-only: include it
// in your logger output (or call Error(), which already does), but never
// serialize it to a client — it commonly holds raw driver/library errors
// (SQL, HTTP client, ...) that can leak internal topology.
func (e *Error) Err() error {
	if e == nil {
		return nil
	}
	return e.err
}

// HTTPStatus returns the HTTP status to send with this error's
// MarshalJSON body. It is the Code's registered status (see
// Code.HTTPStatus), with one safety rule: when the error is not Exposed
// and that status is a 4xx, it becomes 500.
//
// An unexposed error's body collapses to {"code":"INTERNAL_SERVER_ERROR"},
// so answering it with, say, the 404 of CodeRecordNotFound or the 409 of
// CodeDuplicateKey would both contradict the body and leak precisely the
// detail the body hides. 5xx statuses (503, 502, 504, ...) are kept:
// they reveal nothing beyond "the server failed" and are what proxies,
// load balancers and retry policies key on. A nil *Error reports 500.
func (e *Error) HTTPStatus() int {
	if e == nil {
		return http.StatusInternalServerError
	}
	status := e.code.HTTPStatus()
	if !e.Exposed() && status < http.StatusInternalServerError {
		return http.StatusInternalServerError
	}
	return status
}

// Exposed reports whether this error's Code, Message, Params and
// Violations are safe to return to a client. It defaults to Kind.Safe()
// and can be overridden per-error with WithExpose. A nil *Error is never
// exposed.
func (e *Error) Exposed() bool {
	if e == nil {
		return false
	}
	if e.expose != nil {
		return *e.expose
	}
	return e.kind.Safe()
}

// Violations returns a copy of the field-level violations attached to
// this error. Safe to log always. Only sent to a client when Exposed is
// true.
func (e *Error) Violations() []Violation {
	if e == nil || e.violations == nil {
		return nil
	}
	return cloneViolations(e.violations)
}

// Params returns a copy of the error-level dynamic detail attached via
// WithParam (e.g. which Resource was involved, or a limit that was
// exceeded). Safe to log always. Only sent to a client when Exposed is
// true.
func (e *Error) Params() map[string]any {
	if e == nil {
		return nil
	}
	return maps.Clone(e.params)
}

// Diagnostics returns a copy of the internal-only debug context attached
// to this error (e.g. which operation was running, an internal resource
// id). Log-only, unconditionally: unlike Message and Violations,
// diagnostics have no Exposed switch and are never serialized by
// MarshalJSON no matter what — put here anything that must never reach
// a client.
func (e *Error) Diagnostics() map[DiagnosticKey]string {
	if e == nil {
		return nil
	}
	return maps.Clone(e.diagnostics)
}

// Stack returns the call stack captured by WithStack or Recover, if any,
// formatted one frame per line as "function\n\tfile:line". Returns "" if
// no stack was captured. Log-only: never part of MarshalJSON's output,
// and deliberately excluded from Error()'s compact single-line output —
// call Stack() explicitly, format with %+v, or log the *Error via slog
// (whose LogValue includes it) when you want it.
func (e *Error) Stack() string {
	if e == nil || len(e.stack) == 0 {
		return ""
	}

	frames := runtime.CallersFrames(e.stack)

	var b strings.Builder
	for {
		frame, more := frames.Next()
		b.WriteString(frame.Function)
		b.WriteString("\n\t")
		b.WriteString(frame.File)
		b.WriteByte(':')
		b.WriteString(strconv.Itoa(frame.Line))
		if !more {
			break
		}
		b.WriteByte('\n')
	}

	return b.String()
}

// With returns a copy of e with opts applied on top; e itself is never
// modified. It is the safe way to add per-occurrence detail to a shared,
// package-level sentinel:
//
//	var ErrUserNotFound = xerr.New(xerr.CodeNotFound, xerr.WithMessage("user not found"))
//
//	return ErrUserNotFound.With(xerr.WithDiagnostic(xerr.DiagnosticResource, id))
//
// Params, Violations (including each Violation's Params) and Diagnostics
// are deep-copied, so neither the original nor the copy can observe the
// other's later changes. With on a nil *Error returns nil.
func (e *Error) With(opts ...ErrorOption) *Error {
	if e == nil {
		return nil
	}
	c := &Error{
		code:        e.code,
		kind:        e.kind,
		message:     e.message,
		params:      maps.Clone(e.params),
		err:         e.err,
		expose:      e.expose, // points at an immutable bool; WithExpose replaces the pointer
		violations:  cloneViolations(e.violations),
		diagnostics: maps.Clone(e.diagnostics),
		stack:       e.stack, // never mutated after capture
		origin:      e,
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

func cloneViolations(vs []Violation) []Violation {
	if vs == nil {
		return nil
	}
	out := make([]Violation, len(vs))
	for i, v := range vs {
		v.Params = maps.Clone(v.Params)
		out[i] = v
	}
	return out
}

// response is the wire shape shared by MarshalJSON and UnmarshalJSON.
type response struct {
	Code       Code           `json:"code"`
	Message    string         `json:"message,omitempty"`
	Params     map[string]any `json:"params,omitempty"`
	Violations []Violation    `json:"violations,omitempty"`
}

// MarshalJSON produces the client-safe JSON representation of the error.
// Only four fields are ever eligible to appear: code, message, params,
// and violations — Kind, Diagnostics, the wrapped Err, and the stack are
// never serialized, under any circumstance.
//
// When Exposed is false, the response collapses further, to a bare
// {"code":"INTERNAL_SERVER_ERROR"}: the specific code, message, params,
// and any wrapped error stay available server-side via Error(), Code(),
// Params(), and Diagnostics(), but never reach the client.
//
// MarshalJSON never fails because of what an error carries: if a Param
// value cannot be encoded (a channel, a func, a cyclic value, ...), the
// response is re-encoded without params rather than losing the whole
// error response. A nil *Error marshals as null.
func (e *Error) MarshalJSON() ([]byte, error) {
	if e == nil {
		return []byte("null"), nil
	}

	if !e.Exposed() {
		return json.Marshal(response{Code: CodeInternalError})
	}

	r := response{
		Code:       e.code,
		Message:    e.message,
		Params:     e.params,
		Violations: e.violations,
	}
	b, err := json.Marshal(r)
	if err == nil {
		return b, nil
	}

	// Fallback: drop every free-form value; code, message and each
	// violation's field + reason are plain strings and always encode.
	r.Params = nil
	if len(e.violations) > 0 {
		r.Violations = make([]Violation, len(e.violations))
		for i, v := range e.violations {
			r.Violations[i] = Violation{Field: v.Field, Reason: v.Reason}
		}
	}
	return json.Marshal(r)
}

// UnmarshalJSON decodes the client-facing JSON produced by MarshalJSON —
// typically an error response received from another service — back into
// an *Error, so it can be inspected with Code(), HasCode, errors.Is, or
// forwarded. Param values come back as plain JSON types (an int becomes a
// float64), so prefer HasCode over errors.Is with a target that has params.
//
// The wire format carries no Kind, so the decoded error takes its Code's
// locally registered Kind (KindUnknown for a code this process has not
// registered — which keeps an unknown upstream code from being re-exposed
// by default; use With(WithExpose(true)) to forward it deliberately).
// Diagnostics, cause and stack are never on the wire and stay empty.
// Decoding fails if "code" is missing or empty. JSON null leaves e
// unchanged.
func (e *Error) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		return nil
	}
	var r response
	if err := json.Unmarshal(data, &r); err != nil {
		return err
	}
	if r.Code == "" {
		return errors.New(`xerr: cannot decode error: missing "code"`)
	}
	*e = Error{
		code:       r.Code,
		kind:       r.Code.Kind(),
		message:    r.Message,
		params:     r.Params,
		violations: r.Violations,
	}
	return nil
}
