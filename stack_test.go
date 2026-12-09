package xerr_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/Ali127Dev/xerr/v4"
)

func TestError_Stack_EmptyByDefault(t *testing.T) {
	e := xerr.New(xerr.CodeDatabaseError)
	if e.Stack() != "" {
		t.Fatalf("Stack() = %q, want empty (WithStack not used)", e.Stack())
	}
}

func causingFuncForTest() *xerr.Error {
	return xerr.New(xerr.CodeDatabaseError, xerr.WithStack())
}

func TestError_Stack_CapturesCallSite(t *testing.T) {
	e := causingFuncForTest()

	s := e.Stack()
	if s == "" {
		t.Fatal("Stack() should be non-empty when WithStack is used")
	}
	if !strings.Contains(s, "causingFuncForTest") {
		t.Fatalf("Stack() = %q, want it to include the actual call site", s)
	}
	if strings.Contains(s, "captureStack") || strings.Contains(s, "WithStack") {
		t.Fatalf("Stack() = %q, leaked internal library frames", s)
	}
}

func panickingFuncForTest() (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = xerr.Recover(v)
		}
	}()
	panic("boom")
}

func TestRecover_CapturesPanicAsError(t *testing.T) {
	e, ok := xerr.FromError(panickingFuncForTest())

	if !ok {
		t.Fatal("Recover should have produced an *Error")
	}
	if e.Code() != xerr.CodePanic {
		t.Fatalf("Code() = %q, want %q", e.Code(), xerr.CodePanic)
	}
	if e.Exposed() {
		t.Fatal("a recovered panic should not be exposed to clients")
	}
	if !strings.Contains(e.Message(), "boom") {
		t.Fatalf("Message() = %q, want it to mention the panic value", e.Message())
	}

	s := e.Stack()
	if !strings.Contains(s, "panickingFuncForTest") {
		t.Fatalf("Stack() = %q, want it to include the panicking call site", s)
	}
}

func TestRecover_WithErrorValue(t *testing.T) {
	cause := errPanic{"db closed"}

	var got error
	func() {
		defer func() {
			if v := recover(); v != nil {
				got = xerr.Recover(v)
			}
		}()
		panic(cause)
	}()

	xe, _ := xerr.FromError(got)
	if xe.Err() != cause || !errors.Is(got, cause) {
		t.Fatalf("Err() = %v, want the original error value %v", xe.Err(), cause)
	}
}

func TestRecover_NilReturnsNil(t *testing.T) {
	if err := xerr.Recover(nil); err != nil {
		t.Fatalf("Recover(nil) = %#v, want an untyped nil error", err)
	}
}

// unconditionalRecover uses the documented "call Recover unconditionally"
// pattern; with no panic it must leave err untouched (nil).
func unconditionalRecover(panics bool) (err error) {
	defer func() {
		if perr := xerr.Recover(recover()); perr != nil {
			err = perr
		}
	}()
	if panics {
		panic("x")
	}
	return nil
}

func TestRecover_UnconditionalPattern(t *testing.T) {
	if err := unconditionalRecover(false); err != nil {
		t.Fatalf("no panic: err = %v, want nil", err)
	}
	err := unconditionalRecover(true)
	if !xerr.HasCode(err, xerr.CodePanic) {
		t.Fatalf("panic: err = %v, want CodePanic", err)
	}
	xe, _ := xerr.FromError(err)
	if !strings.Contains(xe.Stack(), "unconditionalRecover") {
		t.Fatalf("Stack() = %q, want the panicking function", xe.Stack())
	}
}

type errPanic struct{ msg string }

func (e errPanic) Error() string { return e.msg }
