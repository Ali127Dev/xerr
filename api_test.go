package xerr_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Ali127Dev/xerr/v4"
)

// --- Wrap: no typed-nil trap ---------------------------------------------

func saveThatSucceeds() error {
	var dbErr error // the driver call succeeded
	return xerr.Wrap(dbErr, xerr.CodeDatabaseError)
}

func TestWrap_NilIsUntypedNilError(t *testing.T) {
	if err := saveThatSucceeds(); err != nil {
		t.Fatalf("Wrap(nil) returned through an error interface must be nil, got %#v", err)
	}
}

func TestWrap_ReturnsXerrErrorWithCause(t *testing.T) {
	cause := errors.New("connection refused")
	err := xerr.Wrap(cause, xerr.CodeDatabaseError, xerr.WithDiagnostic(xerr.DiagnosticOperation, "Save"))

	xe, ok := xerr.FromError(err)
	if !ok || xe.Code() != xerr.CodeDatabaseError || xe.Kind() != xerr.KindInfrastructure {
		t.Fatalf("FromError(Wrap(...)) = %v, %v", xe, ok)
	}
	if !errors.Is(err, cause) {
		t.Fatal("errors.Is must reach the wrapped cause")
	}
}

// --- nil receivers never panic -------------------------------------------

func TestNilReceiver_AllMethodsAreSafe(t *testing.T) {
	var e *xerr.Error

	if e.Error() != "<nil>" || e.Code() != "" || e.Kind() != "" || e.Message() != "" {
		t.Fatal("nil accessors should return zero values")
	}
	if e.Err() != nil || e.Unwrap() != nil || e.Params() != nil || e.Violations() != nil ||
		e.Diagnostics() != nil || e.Stack() != "" || e.Exposed() || e.With() != nil {
		t.Fatal("nil accessors should return zero values")
	}
	if e.HTTPStatus() != http.StatusInternalServerError {
		t.Fatalf("nil HTTPStatus() = %d", e.HTTPStatus())
	}
	if e.Is(xerr.New(xerr.CodeNotFound)) || xerr.New(xerr.CodeNotFound).Is(e) {
		t.Fatal("Is with a nil *Error must be false")
	}
	if b, err := json.Marshal(e); err != nil || string(b) != "null" {
		t.Fatalf("Marshal(nil) = %s, %v", b, err)
	}
	if e.DefaultMessage() == "" {
		t.Fatal("DefaultMessage on nil should still produce text")
	}
	_ = e.LogValue()
	_ = fmt.Sprintf("%v %+v %s %q", e, e, e, e)
}

// --- HTTPStatus agrees with the body -------------------------------------

func TestHTTPStatus_UnexposedClientStatusBecomes500(t *testing.T) {
	cases := []struct {
		err  *xerr.Error
		want int
	}{
		{xerr.New(xerr.CodeRecordNotFound), http.StatusInternalServerError}, // registered 404, infra
		{xerr.New(xerr.CodeDuplicateKey), http.StatusInternalServerError},   // registered 409, infra
		{xerr.New(xerr.CodeServiceUnavailable), http.StatusServiceUnavailable},
		{xerr.New(xerr.CodeTimeout), http.StatusGatewayTimeout},
		{xerr.New(xerr.CodeNotFound), http.StatusNotFound},
		{xerr.New(xerr.CodeNotFound, xerr.WithExpose(false)), http.StatusInternalServerError},
		{xerr.New(xerr.CodeRecordNotFound, xerr.WithExpose(true)), http.StatusNotFound},
	}
	for _, c := range cases {
		if got := c.err.HTTPStatus(); got != c.want {
			t.Errorf("%s exposed=%v: HTTPStatus() = %d, want %d", c.err.Code(), c.err.Exposed(), got, c.want)
		}
	}
	// The registry view is unchanged.
	if xerr.CodeRecordNotFound.HTTPStatus() != http.StatusNotFound {
		t.Fatal("Code.HTTPStatus must keep returning the registered status")
	}
}

// --- MarshalJSON never loses the response --------------------------------

func TestMarshalJSON_UnencodableParamFallsBack(t *testing.T) {
	e := xerr.New(xerr.CodeValidationFailed,
		xerr.WithMessage("bad"),
		xerr.WithParam("ch", make(chan int)),
		xerr.WithViolation("name", xerr.ReasonTooLong, xerr.P("fn", func() {})),
	)
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatalf("Marshal error = %v", err)
	}
	want := `{"code":"VALIDATION_FAILED","message":"bad","violations":[{"field":"name","reason":"too_long"}]}`
	if string(b) != want {
		t.Fatalf("Marshal = %s, want %s", b, want)
	}
}

// --- With: copy-on-write sentinels ---------------------------------------

func TestWith_DoesNotMutateSentinel(t *testing.T) {
	sentinel := xerr.New(xerr.CodeNotFound,
		xerr.WithMessage("user not found"),
		xerr.WithParam("resource", "user"),
		xerr.WithViolation("id", xerr.ReasonNotFound, xerr.P("value", "1")),
	)

	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			c := sentinel.With(
				xerr.WithParam("resource", fmt.Sprint("r", i)),
				xerr.WithDiagnostic(xerr.DiagnosticResource, "x"),
				xerr.WithViolation("other", xerr.ReasonRequired),
			)
			if c == sentinel || !errors.Is(c, sentinel) {
				t.Error("With must return a distinct error with the same code")
			}
		})
	}
	wg.Wait()

	if sentinel.Params()["resource"] != "user" || len(sentinel.Violations()) != 1 || sentinel.Diagnostics() != nil {
		t.Fatalf("sentinel was mutated: %v", sentinel)
	}

	c := sentinel.With()
	c.Violations()[0].Params["value"] = "mutated" // Violations() is itself a deep copy
	if sentinel.Violations()[0].Params["value"] != "1" {
		t.Fatal("violation params must not be shared")
	}
}

func withStackHelper(base *xerr.Error) *xerr.Error { return base.With(xerr.WithStack()) }

func TestWith_StackPointsAtCaller(t *testing.T) {
	e := withStackHelper(xerr.New(xerr.CodeDatabaseError))
	if !strings.Contains(e.Stack(), "withStackHelper") {
		t.Fatalf("Stack() = %q, want caller of With", e.Stack())
	}
}

// --- From / HasCode ------------------------------------------------------

func TestFrom(t *testing.T) {
	if xerr.From(nil) != nil {
		t.Fatal("From(nil) must be nil")
	}

	inner := xerr.New(xerr.CodeConflict)
	if got := xerr.From(fmt.Errorf("ctx: %w", inner)); got != inner {
		t.Fatalf("From should return the *Error in the chain, got %v", got)
	}

	plain := errors.New("boom")
	got := xerr.From(plain)
	if got.Code() != xerr.CodeUnknownError || got.Exposed() || !errors.Is(got, plain) {
		t.Fatalf("From(plain) = %v", got)
	}
}

func TestHasCode(t *testing.T) {
	err := fmt.Errorf("svc: %w", xerr.New(xerr.CodeNotFound, xerr.WithErr(xerr.New(xerr.CodeRecordNotFound))))
	if !xerr.HasCode(err, xerr.CodeNotFound) || !xerr.HasCode(err, xerr.CodeRecordNotFound) {
		t.Fatal("HasCode should see every *Error in the chain")
	}
	if xerr.HasCode(err, xerr.CodeConflict) || xerr.HasCode(nil, xerr.CodeNotFound) {
		t.Fatal("HasCode false positives")
	}
}

// --- UnmarshalJSON -------------------------------------------------------

func TestUnmarshalJSON_RoundTrip(t *testing.T) {
	orig := xerr.New(xerr.CodeValidationFailed,
		xerr.WithMessage("bad input"),
		xerr.WithParam("max", 5),
		xerr.WithViolation("email", xerr.ReasonInvalidFormat),
		xerr.WithDiagnostic(xerr.DiagnosticOperation, "secret"),
	)
	b, _ := json.Marshal(orig)

	var got xerr.Error
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got.Code() != orig.Code() || got.Kind() != xerr.KindDomain || got.Message() != "bad input" ||
		got.Params()["max"] != float64(5) || len(got.Violations()) != 1 || got.Diagnostics() != nil {
		t.Fatalf("round trip = %v", &got)
	}
	again, _ := json.Marshal(&got)
	if string(again) != string(b) {
		t.Fatalf("re-marshal = %s, want %s", again, b)
	}
}

func TestUnmarshalJSON_UnknownCodeStaysHidden(t *testing.T) {
	var got *xerr.Error
	if err := json.Unmarshal([]byte(`{"code":"SOME_UPSTREAM_CODE","message":"x"}`), &got); err != nil {
		t.Fatal(err)
	}
	if got.Kind() != xerr.KindUnknown || got.Exposed() {
		t.Fatalf("unknown code must decode as KindUnknown/unexposed, got %v", got)
	}
	if b, _ := json.Marshal(got); string(b) != internalBody {
		t.Fatalf("re-marshal leaked: %s", b)
	}
}

func TestUnmarshalJSON_Errors(t *testing.T) {
	var e xerr.Error
	if err := json.Unmarshal([]byte(`{"message":"no code"}`), &e); err == nil {
		t.Fatal("missing code must fail")
	}
	if err := json.Unmarshal([]byte(`[1]`), &e); err == nil {
		t.Fatal("wrong shape must fail")
	}
}

// --- Format --------------------------------------------------------------

func TestFormat(t *testing.T) {
	e := xerr.New(xerr.CodeDatabaseError, xerr.WithStack())
	if s := fmt.Sprintf("%v", e); s != e.Error() {
		t.Fatalf("%%v = %q", s)
	}
	if s := fmt.Sprintf("%s", e); s != e.Error() {
		t.Fatalf("%%s = %q", s)
	}
	if s := fmt.Sprintf("%+v", e); !strings.HasPrefix(s, e.Error()+"\n") || !strings.Contains(s, "TestFormat") {
		t.Fatalf("%%+v = %q, want error then stack", s)
	}
	if s := fmt.Sprintf("%q", e); s != fmt.Sprintf("%q", e.Error()) {
		t.Fatalf("%%q = %q", s)
	}
	if s := fmt.Sprintf("%d", e); !strings.HasPrefix(s, "%!d(") {
		t.Fatalf("%%d = %q", s)
	}
}

// --- WriteHTTP -----------------------------------------------------------

func TestWriteHTTP(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
		body   string
	}{
		{"exposed", fmt.Errorf("h: %w", xerr.New(xerr.CodeNotFound, xerr.WithMessage("user not found"))),
			http.StatusNotFound, `{"code":"RESOURCE_NOT_FOUND","message":"user not found"}`},
		{"infra", xerr.Wrap(errors.New("dial tcp 10.0.0.5"), xerr.CodeRecordNotFound),
			http.StatusInternalServerError, internalBody},
		{"plain", errors.New("secret detail"), http.StatusInternalServerError, internalBody},
		{"nil", nil, http.StatusInternalServerError, internalBody},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			if err := xerr.WriteHTTP(rec, c.err); err != nil {
				t.Fatal(err)
			}
			if rec.Code != c.status || strings.TrimSpace(rec.Body.String()) != c.body {
				t.Fatalf("got %d %s, want %d %s", rec.Code, rec.Body, c.status, c.body)
			}
			if rec.Header().Get("Content-Type") != "application/json; charset=utf-8" ||
				rec.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Fatalf("headers = %v", rec.Header())
			}
		})
	}
}

// --- slog with a nil *Error ----------------------------------------------

func TestLogValue_NilDoesNotPanic(t *testing.T) {
	var b strings.Builder
	var e *xerr.Error
	slog.New(slog.NewJSONHandler(&b, nil)).Error("x", "err", e)
	if !strings.Contains(b.String(), `"msg":"x"`) {
		t.Fatalf("log = %s", b.String())
	}
}

// --- Concurrency ---------------------------------------------------------

func TestConcurrentReadsAndRegistration(t *testing.T) {
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			xerr.RegisterCode(xerr.Code(fmt.Sprintf("CONCURRENT_TEST_%d", i)), xerr.KindDomain, http.StatusConflict)
		})
		wg.Go(func() {
			e := xerr.New(xerr.CodeNotFound, xerr.WithParam("i", i))
			_, _ = json.Marshal(e)
			_ = e.HTTPStatus()
			_ = xerr.ExposedCodes()
		})
	}
	wg.Wait()
	if xerr.Code("CONCURRENT_TEST_3").HTTPStatus() != http.StatusConflict {
		t.Fatal("registration lost")
	}
}

// --- Examples ------------------------------------------------------------

func ExampleWrap() {
	find := func(fail bool) error {
		var err error
		if fail {
			err = errors.New("sql: no rows in result set")
		}
		return xerr.Wrap(err, xerr.CodeRecordNotFound)
	}
	fmt.Println(find(false) == nil)
	fmt.Println(find(true))
	// Output:
	// true
	// RECORD_NOT_FOUND (infrastructure): sql: no rows in result set
}

func ExampleError_With() {
	var ErrUserNotFound = xerr.New(xerr.CodeNotFound, xerr.WithMessage("user not found"))

	err := ErrUserNotFound.With(xerr.WithDiagnostic(xerr.DiagnosticResource, "user:42"))
	b, _ := json.Marshal(err)
	fmt.Println(string(b))
	fmt.Println(errors.Is(err, ErrUserNotFound))
	// Output:
	// {"code":"RESOURCE_NOT_FOUND","message":"user not found"}
	// true
}

func ExampleWriteHTTP() {
	rec := httptest.NewRecorder()
	_ = xerr.WriteHTTP(rec, xerr.Wrap(errors.New("dial tcp 10.0.0.5:5432: refused"), xerr.CodeDuplicateKey))
	fmt.Print(rec.Code, " ", rec.Body.String())
	// Output: 500 {"code":"INTERNAL_SERVER_ERROR"}
}

// --- Error() renders every log field deterministically -------------------

func TestError_FullRendering(t *testing.T) {
	e := xerr.New(xerr.CodeValidationFailed,
		xerr.WithMessage("bad"),
		xerr.WithViolation("a", xerr.ReasonRequired),
		xerr.WithViolation("b", xerr.ReasonTooLong),
		xerr.WithParam("z", 1),
		xerr.WithParam("m", "x"),
		xerr.WithDiagnostic(xerr.DiagnosticResource, "r"),
		xerr.WithDiagnostic(xerr.DiagnosticOperation, "op"),
		xerr.WithErr(errors.New("cause")),
	)
	want := "VALIDATION_FAILED (domain): bad [a=required, b=too_long] <m=x, z=1> {operation=op, resource=r}: cause"
	if got := e.Error(); got != want {
		t.Fatalf("Error() =\n%s\nwant\n%s", got, want)
	}
}

// --- DefaultMessage branches ---------------------------------------------

func TestViolationDefaultMessage_AllReasons(t *testing.T) {
	cases := []struct {
		v    xerr.Violation
		want string
	}{
		{xerr.Violation{Field: "f", Reason: xerr.ReasonInvalidValue, Params: map[string]any{"allowed": []string{"a", "b"}}}, "f must be one of [a b]"},
		{xerr.Violation{Field: "f", Reason: xerr.ReasonInvalidValue}, "f has an invalid value"},
		{xerr.Violation{Field: "f", Reason: xerr.ReasonTooShort, Params: map[string]any{"min": 3}}, "f must be at least 3 characters"},
		{xerr.Violation{Field: "f", Reason: xerr.ReasonTooShort}, "f is too short"},
		{xerr.Violation{Field: "f", Reason: xerr.ReasonTooLong, Params: map[string]any{"max": 9}}, "f must be at most 9 characters"},
		{xerr.Violation{Field: "f", Reason: xerr.ReasonTooLong}, "f is too long"},
		{xerr.Violation{Field: "f", Reason: xerr.ReasonTooSmall, Params: map[string]any{"min": 1}}, "f must be at least 1"},
		{xerr.Violation{Field: "f", Reason: xerr.ReasonTooSmall}, "f is too small"},
		{xerr.Violation{Field: "f", Reason: xerr.ReasonTooLarge, Params: map[string]any{"max": 2}}, "f must be at most 2"},
		{xerr.Violation{Field: "f", Reason: xerr.ReasonTooLarge}, "f is too large"},
		{xerr.Violation{Field: "f", Reason: xerr.ReasonExpired}, "f has expired"},
		{xerr.Violation{Field: "f", Reason: "custom"}, "f is invalid (custom)"},
	}
	for _, c := range cases {
		if got := c.v.DefaultMessage(); got != c.want {
			t.Errorf("%s: got %q, want %q", c.v.Reason, got, c.want)
		}
	}
}

func TestErrorDefaultMessage_FollowsExposed(t *testing.T) {
	if got := xerr.New(xerr.CodeNotFound).DefaultMessage(); got != "RESOURCE_NOT_FOUND" {
		t.Fatalf("exposed fallback = %q", got)
	}
	if got := xerr.New(xerr.CodeNotFound, xerr.WithExpose(false)).DefaultMessage(); got != "something went wrong" {
		t.Fatalf("hidden fallback = %q", got)
	}
	if got := xerr.New(xerr.CodeDatabaseError, xerr.WithExpose(true)).DefaultMessage(); got != "DATABASE_ERROR" {
		t.Fatalf("WithExpose(true) fallback = %q", got)
	}
}

func TestCodeRegistered(t *testing.T) {
	if !xerr.CodeNotFound.Registered() || xerr.Code("NEVER_REGISTERED_X").Registered() {
		t.Fatal("Registered() mismatch")
	}
	if xerr.Kind("bogus").Safe() {
		t.Fatal("an unknown Kind must never be safe")
	}
}
