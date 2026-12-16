# xerr — Structured, Layer-Aware Error Handling for Go

`xerr` is a small, zero-dependency Go library for handling errors in a DDD / clean-architecture service. It gives you **one error type** to use in every layer of your app — domain, application, infrastructure — and it automatically decides what's safe to send back to an HTTP client versus what should only ever appear in your logs.

This guide walks through every feature, step by step, with runnable code. No prior knowledge of the library is assumed.

- [Why this library exists](#why-this-library-exists)
- [Install](#install)
- [Step 1: Create your first error](#step-1-create-your-first-error)
- [Step 2: Understand `Code`](#step-2-understand-code)
- [Step 3: Understand `Kind` and who gets to see what](#step-3-understand-kind-and-who-gets-to-see-what)
- [Step 4: Override the default with `WithKind` / `WithExpose`](#step-4-override-the-default-with-withkind--withexpose)
- [Step 5: Three ways to describe an error to a client](#step-5-three-ways-to-describe-an-error-to-a-client)
- [Step 6: `Diagnostics` — notes that never leave the server](#step-6-diagnostics--notes-that-never-leave-the-server)
- [Step 7: Wrapping an existing error](#step-7-wrapping-an-existing-error)
- [Step 8: The full DDD pattern — repository → service → HTTP](#step-8-the-full-ddd-pattern--repository--service--http)
- [Step 9: `errors.Is`, `errors.As`, and `FromError`](#step-9-errorsis-errorsas-and-fromerror)
- [Step 10: Logging with `log/slog`](#step-10-logging-with-logslog)
- [Step 11: Call-stack capture](#step-11-call-stack-capture)
- [Step 12: Recovering from panics](#step-12-recovering-from-panics)
- [Step 13: `DefaultMessage()` — a plain-English fallback](#step-13-defaultmessage--a-plain-english-fallback)
- [Step 14: HTTP status codes](#step-14-http-status-codes)
- [Step 15: Wiring it into an HTTP framework](#step-15-wiring-it-into-an-http-framework)
- [Step 16: Swagger / OpenAPI docs](#step-16-swagger--openapi-docs)
- [Step 17: Sentinels, `With`, and service-to-service errors](#step-17-sentinels-with-and-service-to-service-errors)
- [Reference: built-in codes](#reference-built-in-codes)
- [Reference: built-in violation reasons](#reference-built-in-violation-reasons)
- [Reference: full API](#reference-full-api)
- [Production checklist](#production-checklist)
- [Migrating from v3 to v4](#migrating-from-v3-to-v4)
- [Migrating from v2 to v3](#migrating-from-v2-to-v3)
- [License](#license)

---

## Why this library exists

In a real backend you get three very different kinds of errors, and they need three very different responses:

1. **Domain errors** — "this order was already shipped", "this user was not found". These are expected, well-understood, and the client is *supposed* to see them.
2. **Application errors** — "unauthorized", "too many requests". Also expected, also safe to show.
3. **Infrastructure errors** — "the database connection timed out", "the payment gateway is unreachable". These are *not* safe to show. Leaking a raw database error message to a client is both bad UX and a security smell — but you still very much want the full message in your logs.

Without a library, you end up hand-writing an `if` somewhere in every handler to decide "is this error safe to show?" — and it's easy to forget, once, and leak something you shouldn't have.

`xerr` bakes that decision into the error itself, so you can't forget it.

---

## Install

```sh
go get github.com/Ali127Dev/xerr/v4
```

Import it like this:

```go
import "github.com/Ali127Dev/xerr/v4"
```

Requires Go 1.25+. No dependencies outside the standard library.

The Go package name is still `xerr` (the `/v4` is just part of the module path, required by Go once a library makes a breaking change — see [CHANGELOG.md](CHANGELOG.md)). So in code you still write `xerr.New(...)`, `xerr.Code`, etc., exactly as shown below.

Coming from `v3`? See [Migrating from v3 to v4](#migrating-from-v3-to-v4).

---

## Step 1: Create your first error

The most basic thing you can do is create an error with a `Code`:

```go
err := xerr.New(xerr.CodeNotFound)
```

That's it — `err` is now a `*xerr.Error`, which implements Go's standard `error` interface, so you can return it, wrap it, log it, and compare it just like any other error.

---

## Step 2: Understand `Code`

A `Code` is a short, machine-readable, all-caps string identifying *what kind of problem* happened — e.g. `"RESOURCE_NOT_FOUND"`, `"VALIDATION_FAILED"`, `"DATABASE_ERROR"`. The client's frontend can safely branch on these strings (`if (error.code === "RESOURCE_NOT_FOUND")`) without ever having to parse a human sentence.

`xerr` ships a set of common codes ready to use — see the [full table below](#reference-built-in-codes). You can also define your own:

```go
const CodeCouponExpired xerr.Code = "COUPON_EXPIRED"
```

A bare constant like that isn't enough on its own — `xerr` has no idea what `Kind` or HTTP status it should carry, so until you register it, `CodeCouponExpired.Kind()` reports `KindUnknown` and `.HTTPStatus()` reports `500`. Teach `xerr` about it with `RegisterCode`, typically from an `init()` so it happens once, before your server starts accepting traffic:

```go
func init() {
    xerr.RegisterCode(CodeCouponExpired, xerr.KindDomain, http.StatusConflict)
}
```

`RegisterCode` panics if the code is already registered — whether that's one of `xerr`'s own built-ins or a code your application registered earlier — so a typo that collides with an existing code fails loudly at startup instead of silently changing that code's behavior. It also panics on malformed input: an empty or lower-case code (codes must match `^[A-Z][A-Z0-9_]*$`), a `Kind` outside the four defined constants, or an `httpStatus` outside 400-599. `xerr` itself stays generic and knows nothing about any single application's domain (entity names, plan tiers, feature flags, ...) — every app-specific code, like `CodeCouponExpired` above, is defined and registered by the application that owns it.

Once registered, a custom code behaves exactly like a built-in one everywhere — `Kind()`, `HTTPStatus()`, `Exposed()`, `MarshalJSON`, `ExposedCodes()` (below).

Every `Code` has two things attached to it automatically:

```go
xerr.CodeNotFound.HTTPStatus() // 404
xerr.CodeNotFound.Kind()       // xerr.KindDomain
```

`HTTPStatus()` is what you'd expect — the right HTTP status for that kind of problem (see [Step 14](#step-14-http-status-codes) for how an *error's* status differs when it isn't exposed). `Registered()` tells you whether a code is known at all. `Kind()` is explained next, and it's the most important concept in this library.

---

## Step 3: Understand `Kind` and who gets to see what

Every `Code` belongs to a `Kind`:

| `Kind` | What it means | Example codes | Safe for a client to see? |
|---|---|---|---|
| `KindDomain` | A rule about your business entities | `CodeNotFound`, `CodeValidationFailed`, `CodeConflict` | ✅ Yes |
| `KindApplication` | A cross-cutting app concern, not tied to one entity | `CodeUnauthorized`, `CodeTooManyRequests` | ✅ Yes |
| `KindInfrastructure` | An external system failed (DB, network, cache, ...) | `CodeDatabaseError`, `CodeTimeout` | ❌ No |
| `KindUnknown` | Anything unclassified / unexpected | `CodeInternalError`, `CodePanic` | ❌ No |

`Kind` decides `Exposed()` — whether the error's message and violations are allowed to reach a client:

```go
domainErr := xerr.New(xerr.CodeNotFound)
domainErr.Kind()    // KindDomain
domainErr.Exposed() // true

infraErr := xerr.New(xerr.CodeDatabaseError)
infraErr.Kind()    // KindInfrastructure
infraErr.Exposed() // false
```

This matters most when you serialize the error to JSON for an HTTP response — `MarshalJSON` looks at `Exposed()` and decides what to include:

```go
safe := xerr.New(xerr.CodeValidationFailed, xerr.WithMessage("email is invalid"))
json.Marshal(safe)
// {"code":"VALIDATION_FAILED","message":"email is invalid"}

unsafe := xerr.New(xerr.CodeDatabaseError, xerr.WithMessage("connection refused"))
json.Marshal(unsafe)
// {"code":"INTERNAL_SERVER_ERROR"}
```

Look closely at that second example: the `message` is gone, **and the `code` itself changed** to a generic `INTERNAL_SERVER_ERROR`. This is on purpose — the specific code `DATABASE_ERROR` is itself information you probably don't want a stranger fingerprinting your stack with. Nothing about what really happened crosses the boundary.

But the full information is *never lost* — it's just not in the JSON. You still have it in the Go value itself:

```go
unsafe.Code()             // CodeDatabaseError  (the real one)
unsafe.Kind()              // KindInfrastructure
unsafe.Message()           // "connection refused"
unsafe.Error()             // "DATABASE_ERROR (infrastructure): connection refused"
```

So: log `unsafe.Error()` (or better, pass `unsafe` straight to `log/slog` — see [Step 10](#step-10-logging-with-logslog)), and send `unsafe` (the same Go value!) to `json.Marshal` for the HTTP response. One value, two different views, decided automatically.

---

## Step 4: Override the default with `WithKind` / `WithExpose`

Sometimes the default is wrong for one specific error. Two options let you override it:

```go
// Force a database error to behave like a domain error (rare — be careful):
err := xerr.New(xerr.CodeDatabaseError, xerr.WithKind(xerr.KindDomain))

// Or leave the Kind alone but just force exposure on/off directly:
err := xerr.New(xerr.CodeDatabaseError, xerr.WithExpose(true))  // now safe to expose
err := xerr.New(xerr.CodeValidationFailed, xerr.WithExpose(false)) // now hidden, even though it's a domain error
```

`WithExpose` is the more direct and usually the right tool — it overrides exactly the "should this leak" decision, without also changing what `Kind()` reports (which is useful for filtering/metrics separately from exposure).

---

## Step 5: Three ways to describe an error to a client

You get to choose (per error) how the client should learn *what* went wrong. None is required, and you can combine them freely.

### Option A — Structured `Violations` (the client builds its own text)

Good when you have a frontend that wants to translate error messages itself, or render them next to specific form fields.

```go
err := xerr.New(xerr.CodeValidationFailed,
    xerr.WithViolation("email", xerr.ReasonInvalidFormat),
    xerr.WithViolation("password", xerr.ReasonTooShort, xerr.P("min", 8)),
)
```

```json
{
  "code": "VALIDATION_FAILED",
  "violations": [
    { "field": "email", "reason": "invalid_format" },
    { "field": "password", "reason": "too_short", "params": { "min": 8 } }
  ]
}
```

- `field` — which field the problem is about.
- `reason` — a **fixed, stable string** from the [`Reason` enum](#reference-built-in-violation-reasons). Give this list to your frontend team once, they build one translation table (`too_short` → "must be at least {min} characters" in every supported language), and it never needs to change again, no matter how the English wording evolves.
- `params` — the dynamic values a translated message needs, e.g. `{"min": 8}`. This is the one place that's intentionally *not* a fixed enum, because it has to carry arbitrary numbers/strings.

If you already have a list of violations built by something else (e.g. a third-party validation library), attach them all at once instead of one by one:

```go
var violations []xerr.Violation
// ... fill violations from your validator ...
err := xerr.New(xerr.CodeValidationFailed, xerr.WithViolations(violations...))
```

`WithViolation` and `WithViolations` can be combined and both can be called more than once — every call appends.

### Option B — A direct `Message` (the backend decides the exact text)

Good for one-off cases where there's no "field", just a sentence — or when you don't have (or don't trust) a frontend translation layer for this specific case.

```go
err := xerr.New(xerr.CodeConflict, xerr.WithMessage("this coupon has already been redeemed"))
```

```json
{ "code": "CONFLICT", "message": "this coupon has already been redeemed" }
```

### Using both together

Nothing stops you from setting both — e.g. a short message for a toast notification, plus violations for inline field errors:

```go
err := xerr.New(xerr.CodeValidationFailed,
    xerr.WithMessage("please fix the highlighted fields"),
    xerr.WithViolation("email", xerr.ReasonInvalidFormat),
)
```

Remember: both `Message` and `Violations` only reach the client if `Exposed()` is true (see [Step 3](#step-3-understand-kind-and-who-gets-to-see-what)). Set them on any error, regardless of `Kind` — they just won't be serialized if that error turns out to be unsafe to expose.

### Option C — Error-level `Params` (dynamic detail with no natural field)

`Violation.Params` carries dynamic values for one field's rule (`{"min": 8}` next to an email violation). Sometimes the dynamic detail isn't about a single field at all — it's about the error as a whole: *which* resource, *what* limit was hit. That's what `WithParam` is for:

```go
err := xerr.New(xerr.CodeInvalidParam,
    xerr.WithMessage("seat limit exceeded"),
    xerr.WithParam("resource", "seats"),
    xerr.WithParam("max", 5),
)
```

```json
{ "code": "INVALID_PARAMETER", "message": "seat limit exceeded", "params": { "resource": "seats", "max": 5 } }
```

Same rule as `Message` and `Violations`: `params` is only serialized when `Exposed()` is true, and `.Params()` always has the full value server-side regardless.

---

## Step 6: `Diagnostics` — notes that never leave the server

`Diagnostics` are for internal debugging notes that must **never** reach a client, no matter what — not even if the error is otherwise `Exposed()`. Use them for things like which operation was running, or an internal resource id:

```go
err := xerr.New(xerr.CodeDatabaseError,
    xerr.WithDiagnostic(xerr.DiagnosticOperation, "CreateUser"),
    xerr.WithDiagnostic(xerr.DiagnosticResource, "users"),
)
```

They show up in `err.Error()` (for plain-text logs) and in `LogValue()` (for `log/slog`), but `json.Marshal(err)` never includes them, under any circumstance. Built-in keys are `DiagnosticOperation`, `DiagnosticReason`, `DiagnosticResource` — `DiagnosticKey` is just a `string` type, so you can define your own too.

**Rule of thumb:** if it must never leak, it's a `Diagnostic`. If it's fine to leak *when the error is Exposed*, it's a `Message`, a `Violation`, or a `Param`.

---

## Step 7: Wrapping an existing error

`New` starts a fresh error. `Wrap` does the same thing but also attaches an existing Go error as the *cause*, which is preserved for logs and for `errors.Is` / `errors.As`:

```go
row := db.QueryRow("SELECT ...")
if err := row.Scan(&user); err != nil {
    return xerr.Wrap(err, xerr.CodeRecordNotFound)
}
```

`Wrap` returns the plain `error` interface, and `Wrap(nil, ...)` returns a **real, untyped `nil`** — so the tail-call form is safe:

```go
func (r *Repo) Save(ctx context.Context, u User) error {
    _, err := r.db.ExecContext(ctx, q, u.ID)
    return xerr.Wrap(err, xerr.CodeDatabaseError) // nil when the exec succeeded
}
```

(Up to v3, `Wrap` returned `*xerr.Error`, and a nil `*xerr.Error` stored in an `error` is *not* `== nil` — the classic Go typed-nil trap. v4 closes it by construction.) When you need the concrete type, get it back with `FromError`/`From`, or build it with `New(code, WithErr(err))`.

You can see the wrapped cause with `.Err()`, and it also shows up automatically at the end of `.Error()`:

```go
xe, _ := xerr.FromError(err)
xe.Err()    // the original sql.ErrNoRows (or whatever it was)
xe.Error()  // "RECORD_NOT_FOUND (infrastructure): sql: no rows in result set"
errors.Is(err, sql.ErrNoRows) // true — the cause stays in the chain
```

`.Err()` is **never** included in the JSON response — same rule as `Diagnostics`.

---

## Step 8: The full DDD pattern — repository → service → HTTP

This is the pattern the whole library is built around: an infrastructure failure gets wrapped where it happens, then **translated** into a safe domain error one layer up, while the original stays attached for your logs.

```go
// --- repository layer ---
// A raw database error. Kind defaults to KindInfrastructure (unsafe),
// so even if this accidentally bubbled all the way to an HTTP response
// by itself, nothing about the database would leak.
func (r *UserRepo) FindByID(ctx context.Context, id string) (*User, error) {
    var u User
    if err := r.db.First(&u, "id = ?", id).Error; err != nil {
        return nil, xerr.Wrap(err, xerr.CodeRecordNotFound,
            xerr.WithDiagnostic(xerr.DiagnosticOperation, "UserRepo.FindByID"),
        )
    }
    return &u, nil
}

// --- service layer ---
// Translate the infra failure into a well-known, client-safe domain
// error. The original error stays reachable through Unwrap/errors.As.
func (s *UserService) GetUser(ctx context.Context, id string) (*User, error) {
    u, err := s.repo.FindByID(ctx, id)
    if err != nil {
        return nil, xerr.New(xerr.CodeNotFound,
            xerr.WithMessage("user not found"),
            xerr.WithErr(err), // chain preserved
        )
    }
    return u, nil
}

// --- HTTP layer ---
func GetUserHandler(w http.ResponseWriter, r *http.Request) {
    user, err := userService.GetUser(r.Context(), id)
    if err != nil {
        slog.ErrorContext(r.Context(), "get user failed", "err", err) // full detail, safely
        _ = xerr.WriteHTTP(w, err) // 404 {"code":"RESOURCE_NOT_FOUND","message":"user not found"}
        return
    }
    // ...
}
```

What the client sees: `{"code":"RESOURCE_NOT_FOUND","message":"user not found"}` — clean and safe.

What your logs see (via `slog.Error("...", "err", err)`): the full chain, including the original `sql: no rows in result set` and the `UserRepo.FindByID` diagnostic — because `slog`'s view of an `*xerr.Error` is a completely different, unfiltered view from the JSON one. That's covered next.

---

## Step 9: `errors.Is`, `errors.As`, and `FromError`

`*xerr.Error` works with Go's standard `errors` package.

**`errors.Is`** — the `Code`s must be equal, and every detail the target carries (message, params and violations) must be present in the error too. Extra detail on the error is ignored, so a target with only a `Code` matches every error with that code:

```go
if errors.Is(err, xerr.New(xerr.CodeNotFound)) {
    // handle "not found" generically, wherever it came from
}
```

A target with detail matches only that specific error, not everything that shares its code:

```go
var ErrAlreadyPaid = xerr.New(xerr.CodeConflict, xerr.WithMessage("payment already finalized"))

errors.Is(xerr.New(xerr.CodeConflict, xerr.WithMessage("seat already taken")), ErrAlreadyPaid) // false
```

**`errors.As` / `FromError`** — pull the concrete `*xerr.Error` back out of an error chain (e.g. after it's been wrapped by `fmt.Errorf("...: %w", err)` somewhere):

```go
var xe *xerr.Error
if errors.As(err, &xe) {
    fmt.Println(xe.Code(), xe.Kind())
}

// FromError is the same thing, just shorter to write:
xe, ok := xerr.FromError(err)

// From always gives you an *Error: the one in the chain, or the plain
// error wrapped as an unexposed CodeUnknownError (nil stays nil).
xe := xerr.From(err)
```

**`HasCode`** — the short form of the code-only `errors.Is` check above; it looks at every `*xerr.Error` in the chain:

```go
if xerr.HasCode(err, xerr.CodeNotFound) { ... }
```

**`Unwrap`** — also works, since `xerr.Error` implements the standard `Unwrap() error` method, so `errors.Unwrap(err)` walks the chain one step at a time just like it would for any wrapped error.

---

## Step 10: Logging with `log/slog`

`*xerr.Error` implements `slog.LogValuer`. Pass it straight to your logger and every field gets logged as structured data — **including the fields the client never sees** (`Kind`, `Diagnostics`, the wrapped cause, and the stack trace if you captured one):

```go
slog.Error("request failed", "err", xerr.Wrap(dbErr, xerr.CodeDatabaseError,
    xerr.WithDiagnostic(xerr.DiagnosticOperation, "CreateUser"),
))
```

Produces (with the JSON handler):

```json
{
  "msg": "request failed",
  "err": {
    "code": "DATABASE_ERROR",
    "kind": "infrastructure",
    "cause": "dial tcp 10.0.0.5:5432: connection refused",
    "diagnostics": { "operation": "CreateUser" }
  }
}
```

No manual `"code", xe.Code(), "kind", xe.Kind(), ...` boilerplate needed at every call site — just log the error value itself.

---

## Step 11: Call-stack capture

`WithStack()` records the current call stack, so later you can see exactly *where* an error was created — very useful for infrastructure errors you're trying to debug.

```go
if err != nil {
    return xerr.Wrap(err, xerr.CodeExternalService, xerr.WithStack())
}
```

```go
fmt.Println(xe.Stack())   // or: fmt.Printf("%+v\n", xe) — the error line followed by the stack
// github.com/you/app/internal/payment.(*Client).Charge
//     /home/you/app/internal/payment/client.go:42
// github.com/you/app/internal/service.(*OrderService).Pay
//     /home/you/app/internal/service/order.go:88
// ...
```

It's **opt-in on purpose**. Capturing a stack costs a little bit of time, and most errors (a failed validation that happens on every request) don't need one. Reach for it on the errors you'll actually want to debug — typically the `KindInfrastructure` / `KindUnknown` ones.

`Stack()` is log-only: it's never part of the JSON response, and it's deliberately left out of `Error()`'s one-line output too (so your logs don't get a giant multi-line blob by accident) — call `.Stack()` explicitly, or just log the error through `slog` (see [Step 10](#step-10-logging-with-logslog)), which includes it automatically whenever one was captured.

---

## Step 12: Recovering from panics

`Recover` turns a recovered panic into a normal `*xerr.Error`, with a stack trace captured automatically — because a stack trace is the entire reason you'd want to catch a panic in the first place.

```go
func (s *Service) Handle(ctx context.Context, req Request) (resp Response, err error) {
    defer func() {
        if v := recover(); v != nil {
            err = xerr.Recover(v)
        }
    }()

    // ... code that might panic ...
    return doSomething(req)
}
```

The resulting error (an `error` whose concrete type is `*xerr.Error`) uses `CodePanic` (`KindUnknown` — unsafe by default, so a client only ever sees a generic internal-error response, never the panic message). If the panic value was itself an `error`, it stays reachable with `errors.Is`/`errors.As`. `Recover(nil)` returns an untyped `nil`, so it's safe to call unconditionally:

```go
defer func() {
    if perr := xerr.Recover(recover()); perr != nil {
        err = perr
    }
}()
```

In HTTP middleware, re-panic `http.ErrAbortHandler` instead of converting it — `net/http` uses it to abort a response on purpose.

---

## Step 13: `DefaultMessage()` — a plain-English fallback

Sometimes there's no frontend to build a message from `Reason` + `Params` — a CLI tool, a log meant for a human to read directly, a quick prototype. `DefaultMessage()` gives you a best-effort English sentence:

```go
err := xerr.New(xerr.CodeValidationFailed,
    xerr.WithViolation("email", xerr.ReasonRequired),
    xerr.WithViolation("password", xerr.ReasonTooShort, xerr.P("min", 8)),
)

fmt.Println(err.DefaultMessage())
// "email is required; password must be at least 8 characters"
```

The rule it follows: use the explicit `Message` if one was set; otherwise join every `Violation`'s own `DefaultMessage()`; otherwise fall back to a generic sentence (the code itself if the error is `Exposed()`, or just `"something went wrong"` if it isn't). It is meant for CLIs and human-readable logs — for client responses use `MarshalJSON`/`WriteHTTP`, which hide unexposed detail.

**Important:** this is *not* a translation/localization system. There's no language catalog, no locale switching, nothing pluggable — it only ever produces English. Wherever you actually have a frontend, prefer letting it build the message itself from `Reason` + `Params` (that's exactly what that enum exists for). Use `DefaultMessage()` only where that's not an option.

---

## Step 14: HTTP status codes

Every error already knows its HTTP status, derived from its `Code`:

```go
xerr.New(xerr.CodeNotFound).HTTPStatus()        // 404
xerr.New(xerr.CodeDatabaseError).HTTPStatus()   // 500
xerr.New(xerr.CodeTooManyRequests).HTTPStatus() // 429
```

One safety rule applies: **an error that is not `Exposed()` never answers with a 4xx.** Its body is the generic `{"code":"INTERNAL_SERVER_ERROR"}`, so sending, say, the 404 registered for `CodeRecordNotFound` or the 409 of `CodeDuplicateKey` would contradict the body and leak exactly what the body hides. Such errors answer 500. 5xx statuses (502/503/504) are kept, because they reveal nothing and proxies and retry policies depend on them.

```go
xerr.New(xerr.CodeRecordNotFound).HTTPStatus()                        // 500 (infra, hidden)
xerr.New(xerr.CodeRecordNotFound, xerr.WithExpose(true)).HTTPStatus() // 404
xerr.New(xerr.CodeTimeout).HTTPStatus()                               // 504
xerr.CodeRecordNotFound.HTTPStatus()                                  // 404 — the raw registry value
```

See the [full table](#reference-built-in-codes) below for every built-in code.

---

## Step 15: Wiring it into an HTTP framework

A minimal example with [Gin](https://github.com/gin-gonic/gin), as a central error-handling middleware:

```go
func ErrorHandler(c *gin.Context) {
    c.Next()

    if len(c.Errors) == 0 {
        return
    }

    err := c.Errors.Last().Err

    // From: the *xerr.Error in the chain, or a plain error wrapped as an
    // unexposed CodeUnknownError.
    xe := xerr.From(err)

    slog.ErrorContext(c.Request.Context(), "request failed", "err", err)
    c.JSON(xe.HTTPStatus(), xe)
}
```

With plain `net/http` (or chi, or anything that hands you an `http.ResponseWriter`), `WriteHTTP` does the whole client half — normalize, set `Content-Type` and `X-Content-Type-Options: nosniff`, write the status and the safe body:

```go
func handle(w http.ResponseWriter, r *http.Request) {
    if err := serve(w, r); err != nil {
        slog.ErrorContext(r.Context(), "request failed", "err", err)
        _ = xerr.WriteHTTP(w, err)
    }
}
```

The important part is always the same two lines: log the original error (full detail), then serialize `xerr.From(err)` for the response body.

---

## Step 16: Swagger / OpenAPI docs

For `swaggo/swag`-style generators, use the dedicated DTOs — they mirror the exact JSON shape without exposing any internal fields:

```go
// @Failure 400 {object} xerr.SwaggerError
// @Failure 404 {object} xerr.SwaggerError
// @Failure 500 {object} xerr.SwaggerError
```

```go
type SwaggerError struct {
    Code       string                   `json:"code" example:"VALIDATION_FAILED"`
    Message    string                   `json:"message,omitempty" example:"invalid request body"`
    Params     map[string]any           `json:"params,omitempty" example:"resource:product"`
    Violations []SwaggerViolation `json:"violations,omitempty"`
}

type SwaggerViolation struct {
    Field  string         `json:"field" example:"email"`
    Reason string         `json:"reason" example:"invalid_format"`
    Params map[string]any `json:"params,omitempty" example:"min:8"`
}
```

### Making `code` render as an enum

`SwaggerError.Code` is a plain `string`, not a generated enum — `xerr` only knows its own built-in codes plus whatever your application registered with `RegisterCode`, so it can't bake a closed set into this struct without also knowing every domain code your application defines. If you want `code` to render as an OpenAPI enum, build the value list yourself and apply it as a `swaggo` `enums:"..."` tag (or an equivalent doc-generation step) on your own copy of the struct:

```go
func exposedCodeNames() []string {
    names := make([]string, 0)
    for code := range xerr.ExposedCodes() { // built-ins + everything you registered
        names = append(names, string(code))
    }
    sort.Strings(names)
    return names
}
```

`ExposedCodes()` returns every code whose *default* `Kind` is safe to expose — see [Step 2](#step-2-understand-code) for `RegisterCode` and the note there about `WithExpose` overrides not being reflected here.

---

## Step 17: Sentinels, `With`, and service-to-service errors

**Sentinels.** A package-level error is convenient for `errors.Is`, but it's a shared value — never add detail to it in place. `With` returns a deep copy with extra options applied, leaving the sentinel untouched (safe from any number of goroutines):

```go
var ErrUserNotFound = xerr.New(xerr.CodeNotFound, xerr.WithMessage("user not found"))

func (s *Service) Get(ctx context.Context, id string) (*User, error) {
    // ...
    return nil, ErrUserNotFound.With(xerr.WithDiagnostic(xerr.DiagnosticResource, "user:"+id))
}

errors.Is(err, ErrUserNotFound) // true — a With copy always matches its sentinel
```

**Decoding another service's error.** `*xerr.Error` implements `json.Unmarshaler`, so a Go client can decode an error response body produced by `MarshalJSON` and branch on it:

```go
var remote *xerr.Error
if err := json.NewDecoder(resp.Body).Decode(&remote); err == nil {
    if xerr.HasCode(remote, xerr.CodeNotFound) { ... }
}
```

The wire format has no `Kind`, so the decoded error takes the code's **locally registered** `Kind`. A code this process never registered decodes as `KindUnknown` and is therefore *not* re-exposed if you pass it on to your own client — forward it deliberately with `remote.With(xerr.WithExpose(true))` if that's what you want. Decoding fails if `code` is missing.

---

## Production checklist

- **Register every application code in `init()`**, before serving traffic. `RegisterCode` panics on duplicates and malformed input, so mistakes surface at startup.
- **Log the original error, respond with `From(err)` / `WriteHTTP`.** The log view (`Error()`, `LogValue`, `%+v`) includes causes, diagnostics and stacks; the client view never does.
- **Put anything secret in `WithDiagnostic`**, never in `WithMessage`/`WithParam`/`WithViolation` — diagnostics have no exposure switch at all.
- **Use `WithStack()` on infrastructure/unknown errors** you'll want to debug; skip it on hot-path validation errors.
- **Never mutate a shared sentinel** — use `.With(...)`.
- **Param values should be JSON-encodable.** If one isn't, `MarshalJSON` drops the free-form params rather than failing the response — but you lose that detail on the wire.
- **Treat `Code` values as API.** Clients branch on them; never change a published code's string.

---

## Reference: built-in codes

Every code below has a default `Kind` (safe to expose or not) and a default HTTP status, both overridable with `WithKind` / `WithExpose`.

### System / Internal

| `Code` | `Kind` | HTTP Status |
|---|---|---|
| `CodeInternalError` (`INTERNAL_SERVER_ERROR`) | `KindUnknown` | 500 |
| `CodeUnknownError` (`UNKNOWN_ERROR`) | `KindUnknown` | 500 |
| `CodeServiceUnavailable` (`SERVICE_UNAVAILABLE`) | `KindInfrastructure` | 503 |
| `CodePanic` (`PANIC`) | `KindUnknown` | 500 |

### Request

| `Code` | `Kind` | HTTP Status |
|---|---|---|
| `CodeBadRequest` (`BAD_REQUEST`) | `KindDomain` | 400 |
| `CodeValidationFailed` (`VALIDATION_FAILED`) | `KindDomain` | 400 |
| `CodeMalformedJSON` (`MALFORMED_JSON`) | `KindDomain` | 400 |
| `CodeMissingField` (`MISSING_REQUIRED_FIELD`) | `KindDomain` | 400 |
| `CodeInvalidParam` (`INVALID_PARAMETER`) | `KindDomain` | 400 |

### Authentication

| `Code` | `Kind` | HTTP Status |
|---|---|---|
| `CodeUnauthorized` (`UNAUTHORIZED`) | `KindApplication` | 401 |
| `CodeInvalidCredentials` (`INVALID_CREDENTIALS`) | `KindApplication` | 401 |
| `CodeInvalidToken` (`INVALID_TOKEN`) | `KindApplication` | 401 |
| `CodeTokenExpired` (`TOKEN_EXPIRED`) | `KindApplication` | 401 |
| `CodeInvalidRefreshToken` (`INVALID_REFRESH_TOKEN`) | `KindApplication` | 401 |

### Authorization

| `Code` | `Kind` | HTTP Status |
|---|---|---|
| `CodeForbidden` (`FORBIDDEN`) | `KindApplication` | 403 |
| `CodePermissionDenied` (`PERMISSION_DENIED`) | `KindApplication` | 403 |
| `CodeInsufficientScope` (`INSUFFICIENT_SCOPE`) | `KindApplication` | 403 |

### Resource

| `Code` | `Kind` | HTTP Status |
|---|---|---|
| `CodeNotFound` (`RESOURCE_NOT_FOUND`) | `KindDomain` | 404 |
| `CodeAlreadyExists` (`RESOURCE_ALREADY_EXISTS`) | `KindDomain` | 409 |
| `CodeResourceLocked` (`RESOURCE_LOCKED`) | `KindDomain` | 423 |
| `CodeResourceDeleted` (`RESOURCE_DELETED`) | `KindDomain` | 410 |

### Business logic

| `Code` | `Kind` | HTTP Status |
|---|---|---|
| `CodeConflict` (`CONFLICT`) | `KindDomain` | 409 |
| `CodeOperationFailed` (`OPERATION_FAILED`) | `KindDomain` | 422 |
| `CodeInvalidState` (`INVALID_STATE`) | `KindDomain` | 409 |

### Rate limit / security

| `Code` | `Kind` | HTTP Status |
|---|---|---|
| `CodeTooManyRequests` (`TOO_MANY_REQUESTS`) | `KindApplication` | 429 |

### Storage / database

| `Code` | `Kind` | HTTP Status |
|---|---|---|
| `CodeDatabaseError` (`DATABASE_ERROR`) | `KindInfrastructure` | 500 |
| `CodeDuplicateKey` (`DUPLICATE_KEY`) | `KindInfrastructure` | 409 |
| `CodeForeignKeyConstraint` (`FOREIGN_KEY_CONSTRAINT`) | `KindInfrastructure` | 409 |
| `CodeRecordNotFound` (`RECORD_NOT_FOUND`) | `KindInfrastructure` | 404 |

> Notice `CodeRecordNotFound` (infra, hidden) vs `CodeNotFound` (domain, shown) — this pair is exactly the repository-vs-domain distinction from [Step 8](#step-8-the-full-ddd-pattern--repository--service--http).

### External / network

| `Code` | `Kind` | HTTP Status |
|---|---|---|
| `CodeNetworkError` (`NETWORK_ERROR`) | `KindInfrastructure` | 502 |
| `CodeTimeout` (`TIMEOUT`) | `KindInfrastructure` | 504 |
| `CodeExternalService` (`EXTERNAL_SERVICE_ERROR`) | `KindInfrastructure` | 502 |

You are not limited to these — define your own `Code` constants freely (`const CodeCouponExpired xerr.Code = "COUPON_EXPIRED"`) and call `RegisterCode` to give it a real `Kind` and HTTP status (see [Step 2](#step-2-understand-code)). An unregistered code defaults to `KindUnknown` (hidden) and HTTP 500, or you can skip registration and just override per error with `WithKind`/`WithExpose` instead.

---

## Reference: built-in violation reasons

Use these with `WithViolation(field, reason, params...)`. `params` in the table below are the `Param` keys that [`DefaultMessage()`](#step-13-defaultmessage--a-plain-english-fallback) understands for that reason — your own frontend translation table can use the same keys, or different ones entirely, since this is just a suggestion, not enforced by the type system.

| `Reason` | String value | Relevant params |
|---|---|---|
| `ReasonRequired` | `required` | — |
| `ReasonInvalidFormat` | `invalid_format` | — |
| `ReasonInvalidValue` | `invalid_value` | `allowed` |
| `ReasonTooShort` | `too_short` | `min` |
| `ReasonTooLong` | `too_long` | `max` |
| `ReasonTooSmall` | `too_small` | `min` |
| `ReasonTooLarge` | `too_large` | `max` |
| `ReasonMismatch` | `mismatch` | — |
| `ReasonAlreadyExists` | `already_exists` | — |
| `ReasonNotFound` | `not_found` | — |
| `ReasonCorrupted` | `corrupted` | — |
| `ReasonExpired` | `expired` | — |

---

## Reference: full API

### Constructors

| Function | What it does |
|---|---|
| `New(code Code, opts ...ErrorOption) *Error` | Create a fresh error. `Kind` defaults from `code.Kind()`. Never nil. |
| `Wrap(err error, code Code, opts ...ErrorOption) error` | Same as `New`, plus attaches `err` as the cause. Returns an untyped `nil` if `err` is `nil`. |
| `Recover(v any, opts ...ErrorOption) error` | Converts a recovered panic value (from `recover()`) into an `*Error` with `CodePanic` and a captured stack. Returns an untyped `nil` if `v` is `nil`. |
| `FromError(err error) (*Error, bool)` | Finds the outermost `*Error` in `err`'s chain. Thin wrapper over `errors.As`. |
| `From(err error) *Error` | Like `FromError`, but a plain error becomes an unexposed `CodeUnknownError`; `nil` stays `nil`. |
| `HasCode(err error, code Code) bool` | Whether any `*Error` in the chain has `code`. |
| `WriteHTTP(w http.ResponseWriter, err error) error` | Writes the client-safe JSON response (status, headers, body) for any error. |

### Registration

| Function | What it does |
|---|---|
| `RegisterCode(code Code, kind Kind, httpStatus int)` | Registers a new `Code` with its `Kind` and HTTP status. Panics if `code` is already registered (built-in or previously registered), or if `code`/`kind`/`httpStatus` is malformed (empty or lower-case code, unknown `Kind`, status outside 400-599). See [Step 2](#step-2-understand-code). |
| `RegisteredCodes() map[Code]Kind` | Every registered code (built-ins and anything from `RegisterCode`), regardless of whether it's safe to expose. |
| `ExposedCodes() map[Code]Kind` | Every registered code whose default `Kind` is safe to expose (`Kind.Safe()`) — built-ins and anything from `RegisterCode`. Handy for a Swagger enum or a sync test. See [Step 16](#step-16-swagger--openapi-docs). |

### Options (pass any combination to `New`/`Wrap`/`Recover`/`With`)

| Option | Effect |
|---|---|
| `WithMessage(string)` | Sets a ready-to-display message. Sent to client only if `Exposed()`. |
| `WithParam(key string, value any)` | Sets one error-level param (e.g. `resource`, `max`). Sent to client only if `Exposed()`. Repeatable; a later call with the same key overwrites it. |
| `WithViolation(field string, reason Reason, params ...Param)` | Appends one field violation. Repeatable. |
| `WithViolations(vs ...Violation)` | Appends a pre-built batch of violations. |
| `WithErr(error)` | Attaches the wrapped cause. Log-only, never serialized. |
| `WithDiagnostic(key DiagnosticKey, value string)` | Attaches an internal-only debug note. Log-only, never serialized. |
| `WithKind(Kind)` | Overrides the code's default `Kind`. |
| `WithExpose(bool)` | Overrides whether `Message`/`Violations`/`Params` are sent to a client. |
| `WithStack()` | Captures the current call stack for `.Stack()`. |

### Types

| Type | Shape |
|---|---|
| `Error` | The error type itself. Implements `error`, `Unwrap() error`, `Is(error) bool`, `json.Marshaler`, `json.Unmarshaler`, `fmt.Formatter`, `slog.LogValuer`. All methods are safe on a nil `*Error`. |
| `Code` | `string`. Has `.String()`, `.HTTPStatus() int`, `.Kind() Kind`, `.Registered() bool`. |
| `Kind` | `string`: `KindDomain`, `KindApplication`, `KindInfrastructure`, `KindUnknown`. Has `.String()`, `.Safe() bool`. |
| `Violation` | `struct { Field string; Reason Reason; Params map[string]any }`. Has `.DefaultMessage() string`. |
| `Param` | `struct { Key string; Value any }`. Build with `P(key, value)`. |
| `Reason` | `string` enum — see [table above](#reference-built-in-violation-reasons). |
| `DiagnosticKey` | `string`. Built-ins: `DiagnosticOperation`, `DiagnosticReason`, `DiagnosticResource`. |
| `SwaggerError`, `SwaggerViolation` | Plain DTOs for Swagger/OpenAPI doc generators. |

### `*Error` methods

| Method | Returns | Notes |
|---|---|---|
| `Code() Code` | The real code | Always safe to log; `MarshalJSON` substitutes `CodeInternalError` when not `Exposed()`. |
| `Kind() Kind` | The classification | Log-only, never in JSON. |
| `Message() string` | The explicit message, if set | Sent to client only if `Exposed()`. |
| `Params() map[string]any` | A defensive copy of error-level params | Sent to client only if `Exposed()`. |
| `Violations() []Violation` | A defensive copy | Sent to client only if `Exposed()`. |
| `Diagnostics() map[DiagnosticKey]string` | A defensive copy | Log-only, never in JSON, even if `Exposed()`. |
| `Err() error` | The wrapped cause, if any | Log-only, never in JSON. |
| `Stack() string` | Formatted call stack, or `""` | Log-only, never in JSON. Only set if `WithStack()`/`Recover` was used. |
| `Exposed() bool` | Whether `Message`/`Params`/`Violations` reach the client | Defaults to `Kind().Safe()`; overridden by `WithExpose`. |
| `HTTPStatus() int` | HTTP status for the response | The code's status, except a 4xx becomes 500 when not `Exposed()`. See [Step 14](#step-14-http-status-codes). |
| `With(opts ...ErrorOption) *Error` | A deep copy with `opts` applied | The receiver is never modified. See [Step 17](#step-17-sentinels-with-and-service-to-service-errors). |
| `DefaultMessage() string` | Best-effort English fallback text | See [Step 13](#step-13-defaultmessage--a-plain-english-fallback). |
| `Error() string` | One-line description for plain-text logs | Always full detail; excludes `Stack()`. |
| `Unwrap() error` | The wrapped cause | For `errors.Unwrap`/`errors.Is`/`errors.As`. |
| `Is(target error) bool` | Whether the error has `target`'s `Code()` and every detail `target` carries | For `errors.Is`. |
| `MarshalJSON() ([]byte, error)` | Client-safe JSON | See [Step 3](#step-3-understand-kind-and-who-gets-to-see-what). Never fails because of an unencodable param. |
| `UnmarshalJSON([]byte) error` | Decodes a `MarshalJSON` body | See [Step 17](#step-17-sentinels-with-and-service-to-service-errors). |
| `Format(fmt.State, rune)` | `%v`/`%s`: `Error()`; `%+v`: plus stack | |
| `LogValue() slog.Value` | Structured log view | See [Step 10](#step-10-logging-with-logslog). Unfiltered — includes everything, unlike `MarshalJSON`. |

---

## Migrating from v3 to v4

v4 is a correctness release: it removes the typed-nil trap, makes HTTP status agree with what the client is shown, and fixes naming inconsistencies. JSON output for exposed errors is byte-for-byte unchanged.

**1. Bump the import path** to `github.com/Ali127Dev/xerr/v4`.

**2. `Wrap` and `Recover` return `error`.** Most call sites (`return xerr.Wrap(err, ...)` from a function returning `error`) compile unchanged — and are now correct when `err` is nil. If you held the result as `*xerr.Error`:

```diff
-xe := xerr.Wrap(err, xerr.CodeDatabaseError)
-status := xe.HTTPStatus()
+xe := xerr.From(xerr.Wrap(err, xerr.CodeDatabaseError))   // or xerr.New(code, xerr.WithErr(err))
+status := xe.HTTPStatus()
```

**3. Renamed identifiers** (wire values unchanged — clients see no difference):

| v3 | v4 |
|---|---|
| `ErrorReason`, `ErrorReasonRequired`, … | `Reason`, `ReasonRequired`, … |
| `CodeExpiredToken` | `CodeTokenExpired` (`"TOKEN_EXPIRED"`) |
| `CodeRefreshTokenInvalid` | `CodeInvalidRefreshToken` (`"INVALID_REFRESH_TOKEN"`) |
| `CodeForeignKeyError` | `CodeForeignKeyConstraint` (`"FOREIGN_KEY_CONSTRAINT"`) |
| `SwaggerErrOutput`, `SwaggerViolationOutput` | `SwaggerError`, `SwaggerViolation` |

A mechanical rewrite: `gofmt -r 'xerr.CodeExpiredToken -> xerr.CodeTokenExpired' -w .` (repeat per name), or a `sed` over your sources.

**4. `(*Error).HTTPStatus()` for unexposed errors.** A hidden error whose code maps to a 4xx now reports 500, matching its `INTERNAL_SERVER_ERROR` body. `Code.HTTPStatus()` still returns the raw registered value.

**5. `DefaultMessage()`** now keys its generic fallback on `Exposed()` (so `WithExpose` is honored), not on `Kind().Safe()`.

---

## Migrating from v2 to v3

v3 closes a backdoor v2 left open: `CodesKind` and `CodesHttpStatus` used to be exported `map[Code]Kind` / `map[Code]int` variables, which meant any caller could write straight into the registry (`xerr.CodesKind[x] = y`) — no validation, no locking, no duplicate check. `RegisterCode` (added in v2.1.0) was always the *recommended* way in; v3 makes it the *only* way in by unexporting both maps. Everything else about the public API is unchanged.

**1. Bump the import path.**

```diff
-go get github.com/Ali127Dev/xerr/v2
+go get github.com/Ali127Dev/xerr/v3
```

```diff
-import "github.com/Ali127Dev/xerr/v2"
+import "github.com/Ali127Dev/xerr/v3"
```

Nothing else changes at the call site — `xerr.New(...)`, `xerr.Wrap(...)`, every option and accessor keep their exact signatures.

**2. Replace any direct write to `CodesKind` / `CodesHttpStatus` with `RegisterCode`.**

If you had application code doing this (undocumented, but technically possible in v2):

```diff
-xerr.CodesKind[CodePlanNotIncluded] = xerr.KindDomain
-xerr.CodesHttpStatus[CodePlanNotIncluded] = http.StatusForbidden
+xerr.RegisterCode(CodePlanNotIncluded, xerr.KindDomain, http.StatusForbidden)
```

If you were already using `RegisterCode` (the documented v2.1.0 path), nothing changes — just the import path from step 1.

**3. If you were reading `CodesKind` / `CodesHttpStatus` directly** (e.g. to enumerate codes for a test or an OpenAPI enum), switch to the public functions that return the same information as a defensive copy:

```diff
-for code := range xerr.CodesKind { ... }
+for code := range xerr.RegisteredCodes() { ... } // every registered code
```

```diff
-for code := range xerr.CodesKind {
-    if xerr.CodesKind[code].Safe() { ... }
-}
+for code := range xerr.ExposedCodes() { ... } // only the safe-to-expose subset
```

**4. `RegisterCode` got stricter.** It was already documented to panic on a duplicate/collision (v2.1.0). v3 additionally panics on malformed input: an empty or lower-case code (codes must match `^[A-Z][A-Z0-9_]*$`, the same shape as every built-in), a `Kind` outside the four defined constants, or an `httpStatus` outside 400-599. If your registered codes already followed the built-in naming convention (as the examples throughout this README do), nothing changes for you.

---

## License

MIT
