package xerr

import "errors"

// New creates a new structured xerr.Error. Its Kind defaults to the
// Code's registered Kind (see RegisterCode) and can be overridden with
// WithKind.
//
// New always returns a non-nil *Error, so it is safe to call methods on
// the result directly (xerr.New(code).HTTPStatus()) and to return it
// from a function whose result type is error.
func New(code Code, opts ...ErrorOption) *Error {
	e := &Error{
		code: code,
		kind: code.Kind(),
	}
	for _, opt := range opts {
		opt(e)
	}
	return e
}

// Wrap converts a raw error into an xerr.Error with a given code,
// preserving err for Unwrap/errors.Is/errors.As and log output. Its Kind
// defaults to the Code's registered Kind (see RegisterCode) and can be
// overridden with WithKind.
//
// Wrap returns a true, untyped nil error when err is nil, so the common
// tail-call pattern is safe:
//
//	func (r *Repo) Save(ctx context.Context, u User) error {
//	    _, err := r.db.ExecContext(ctx, q, u.ID)
//	    return xerr.Wrap(err, xerr.CodeDatabaseError) // nil stays nil
//	}
//
// (Before v4 Wrap returned *Error, so a nil result assigned to an error
// interface became a non-nil error holding a nil pointer — the classic
// Go typed-nil trap. v4 returns the error interface precisely to make
// that impossible.) Use FromError or From to get the *Error back, or New
// with WithErr when you need the concrete type up front.
func Wrap(err error, code Code, opts ...ErrorOption) error {
	if err == nil {
		return nil
	}

	e := &Error{
		code: code,
		kind: code.Kind(),
		err:  err,
	}
	for _, opt := range opts {
		opt(e)
	}
	return e
}

// FromError extracts the outermost *Error from err's chain, if present.
// It is a thin convenience wrapper around errors.As, handy in HTTP
// middleware that needs to branch on whether an error is already an
// xerr.Error. It reports false for a nil err and for a chain that only
// contains a nil *Error.
func FromError(err error) (*Error, bool) {
	var e *Error
	if !errors.As(err, &e) || e == nil {
		return nil, false
	}
	return e, true
}

// From normalizes any error into an *Error, for the client boundary:
//
//   - nil returns nil;
//   - an error whose chain contains an *Error returns that *Error (the
//     outermost one, as FromError does);
//   - any other error is wrapped as CodeUnknownError (KindUnknown, so it
//     is never exposed to a client), keeping err as the cause for logs.
//
// Log the original err (it carries any extra fmt.Errorf context) and
// send From(err) to the client — or use WriteHTTP, which does exactly
// that.
func From(err error) *Error {
	if err == nil {
		return nil
	}
	if e, ok := FromError(err); ok {
		return e
	}
	return &Error{code: CodeUnknownError, kind: CodeUnknownError.Kind(), err: err}
}

// HasCode reports whether any *Error in err's chain carries code. It is
// the allocation-light, intention-revealing form of
// errors.Is(err, xerr.New(code)).
func HasCode(err error, code Code) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, &Error{code: code})
}
