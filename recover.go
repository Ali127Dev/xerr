package xerr

import (
	"errors"
	"fmt"
)

// Recover converts a recovered panic value into an error whose concrete
// type is *Error. Call it from a deferred function:
//
//	defer func() {
//	    if v := recover(); v != nil {
//	        err = xerr.Recover(v)
//	    }
//	}()
//
// or unconditionally — a nil v (no panic) yields a true, untyped nil
// error, so this is also correct:
//
//	defer func() {
//	    if perr := xerr.Recover(recover()); perr != nil {
//	        err = perr
//	    }
//	}()
//
// The result uses CodePanic (KindUnknown, unsafe to expose — the client
// only ever sees a generic internal error) and always carries a captured
// stack (see Stack), since a stack trace is the entire reason to catch
// a panic in the first place. If the panic value is an error it becomes
// the cause, so errors.Is/errors.As still see it.
//
// Note for HTTP middleware: net/http uses panic(http.ErrAbortHandler) to
// abort a response deliberately; re-panic that value instead of
// converting it.
func Recover(v any, opts ...ErrorOption) error {
	if v == nil {
		return nil
	}

	e := &Error{
		code:  CodePanic,
		kind:  CodePanic.Kind(),
		stack: captureStack(3),
	}

	if cause, ok := v.(error); ok {
		e.err = cause
		e.message = fmt.Sprintf("panic: %v", cause)
	} else {
		e.message = fmt.Sprintf("panic: %v", v)
		e.err = errors.New(e.message)
	}

	for _, opt := range opts {
		opt(e)
	}
	return e
}
