# Changelog

All notable changes to this module are documented here. Format loosely
follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).

## [4.0.1] - 2026-12-16

### Fixed

- **`errors.Is` no longer treats every error with the same `Code` as the same
  error.** `Error.Is` compared only the `Code`, so "department not found"
  matched an "employee not found" sentinel, and a check such as
  `errors.Is(err, ErrPaymentAlreadyFinalized)` silently swallowed any other
  `CONFLICT`. Every detail the target carries must now be present in the error
  too: message (if set), params, and violations. Extra detail on the error is ignored.
- An error derived with `With` always matches the sentinel it came from, even
  when `With` replaced the message or a param.

### Upgrade note

- A target that carries only a `Code` still matches every error with that code,
  so `errors.Is(err, xerr.New(xerr.CodeNotFound))` behaves as before. Code that
  used a *detailed* error to test for the code alone now gets `false`; compare
  against a bare `xerr.New(code)` instead.

## [4.0.0] - 2026-12-09

A correctness and hardening release. Exposed JSON responses are byte-for-byte
unchanged; what changes is that the library can no longer be used to produce a
non-nil "nil" error, a panicking nil receiver, or a status line that contradicts
the response body.

### ⚠️ Breaking changes

- **Module path is now `github.com/Ali127Dev/xerr/v4`.**
- **`Wrap` and `Recover` return `error` instead of `*Error`.** With `*Error`,
  `return xerr.Wrap(err, code)` from a function returning `error` produced a
  non-nil error holding a nil pointer whenever `err` was nil (the typed-nil
  trap) — so callers saw a failure for a successful operation, and calling
  `Error()` on it panicked. The README even recommended that exact pattern. Both
  functions now return a true, untyped `nil`. Use `FromError`/`From` (or
  `New(code, WithErr(err))`) when you need the concrete type.
- **`(*Error).HTTPStatus()` never returns a 4xx for an unexposed error.** An
  infrastructure error such as `CodeRecordNotFound` (404) or `CodeDuplicateKey`
  (409) used to answer with that 4xx while its body said
  `INTERNAL_SERVER_ERROR` — contradicting the body and leaking exactly what the
  body hides. It now answers 500. 5xx statuses are kept. `Code.HTTPStatus()`
  still returns the raw registered value.
- **Renamed identifiers** (wire values unchanged):
  `ErrorReason*` → `Reason*`; `CodeExpiredToken` → `CodeTokenExpired`;
  `CodeRefreshTokenInvalid` → `CodeInvalidRefreshToken`;
  `CodeForeignKeyError` → `CodeForeignKeyConstraint`;
  `SwaggerErrOutput` → `SwaggerError`; `SwaggerViolationOutput` → `SwaggerViolation`.
  Each Go name now matches its wire value, and the reason type no longer
  stutters (`xerr.ErrorReasonRequired` → `xerr.ReasonRequired`).
- **`DefaultMessage()`** keys its generic fallback on `Exposed()` (honoring
  `WithExpose`) instead of `Kind().Safe()`.

### Added

- `From(err) *Error` — normalize any error for the client boundary: the `*Error`
  in the chain, or an unexposed `CodeUnknownError` wrapping a plain error.
- `HasCode(err, code) bool` — whether any `*Error` in the chain carries `code`.
- `WriteHTTP(w, err) error` — writes the complete client-safe JSON response
  (status, `Content-Type`, `X-Content-Type-Options: nosniff`, body).
- `(*Error).With(opts...) *Error` — copy-on-write derivation, safe for shared
  sentinels; params, violations (and their params) and diagnostics are
  deep-copied.
- `(*Error).UnmarshalJSON` — decode another service's error response. The
  decoded Kind comes from the local registry, so an unknown upstream code is not
  re-exposed by default.
- `(*Error).Format` — `%+v` prints the error followed by its captured stack.
- `Code.Registered() bool`.

### Fixed

- Every `*Error` method is safe on a nil receiver (`Error()` returns `"<nil>"`,
  `MarshalJSON` returns `null`, `LogValue` returns an empty value, ...) instead of
  panicking.
- `Is` no longer panics when the target is a nil `*Error`.
- `FromError` reports `false` for a chain containing only a nil `*Error`.
- `MarshalJSON` no longer fails the whole response when a `Param` value cannot be
  encoded (channel, func, cyclic value): it re-encodes without the free-form
  params, keeping code, message and violation field/reason.
- `Violations()` and `With` deep-copy each violation's `Params` map, so a caller
  can no longer mutate an error's state through a returned copy.

### Internal

- The two parallel registry maps (`kind.go`, `http_status.go`) are merged into
  one `registry` map in `registry.go`, so a code's Kind and status can never
  drift apart; `register.go` → `registry.go`.
- CI runs tests with `-race` and uses the Go version from `go.mod`.

## [3.0.0] - 2026-09-19

A deliberate breaking release with one purpose: close the direct-registry-mutation
backdoor v2.1.0 left open. `RegisterCode` was already the documented way to add a
code; this release makes it the *only* way, by unexporting the maps it wrote into.

### ⚠️ Breaking changes

- **Module path is now `github.com/Ali127Dev/xerr/v3`.** Required by Go's module
  versioning rules for a breaking v3+ API. Import as
  `github.com/Ali127Dev/xerr/v3` — the package name is still `xerr`, so call
  sites don't otherwise change. See [README.md](README.md#migrating-from-v2-to-v3)
  for the full migration guide.
- **`CodesKind` and `CodesHttpStatus` are no longer exported.** They were
  `map[Code]Kind` / `map[Code]int` package vars that any caller could write into
  directly — no validation, no locking, no duplicate check — bypassing
  `RegisterCode` entirely. They're now unexported (`codeKinds`, `codeStatuses`);
  `RegisterCode` is the only way to add a code. If you read these maps to
  enumerate codes, use the new `RegisteredCodes()` (all codes) or the existing
  `ExposedCodes()` (safe-to-expose codes only) instead — both return a
  defensive copy.
- **`RegisterCode` validates the code's format.** It already panicked (since
  v2.1.0) on a duplicate/collision, an empty code, an unknown `Kind`, or an
  `httpStatus` outside 400-599. It now also panics if `code` doesn't match
  `^[A-Z][A-Z0-9_]*$` — the same upper-case-with-underscores shape every
  built-in code already follows. A code registered under the old, looser rules
  that happened to already match this shape is unaffected.

### Added

- `RegisteredCodes() map[Code]Kind` — every registered code (built-in and
  anything from `RegisterCode`), regardless of whether it's safe to expose.
  The replacement for iterating the old exported `CodesKind` directly.
- A structural test (`TestNoExportedMutableGlobals`, parses the package's own
  source with `go/parser`) that fails the build if the package ever gains
  another exported package-level `var` of map or slice type — the guardrail
  that keeps this release's backdoor closed for good.

### Notes

- Deliberately unchanged: registering a code concurrently with traffic that's
  already reading the registry is still not recommended. The `sync.RWMutex`
  added in v2.1.0 makes concurrent registration data-race-free, but a code
  registered mid-traffic can still be seen as unregistered by requests that
  raced ahead of the write. The documented pattern remains: register from
  `init()`, before your server starts accepting traffic.
- No other exported identifier was renamed or removed.

## [2.1.0] - 2026-09-19

A backward-compatible feature release: applications can now register
their own domain-specific `Code`s instead of writing directly to the
exported `CodesKind`/`CodesHttpStatus` maps, and errors can carry
dynamic detail that isn't tied to one field.

### Added

- `RegisterCode(code Code, kind Kind, httpStatus int)` — registers a new
  `Code` with its `Kind` and HTTP status, so `Code.Kind()` /
  `Code.HTTPStatus()` (and everything built on them) recognize it
  exactly like a built-in code. Panics on a duplicate registration —
  whether the collision is with a built-in code or one your application
  registered earlier — instead of silently overwriting it. Also panics
  on malformed input: an empty `code`, a `kind` outside the four defined
  `Kind` constants, or an `httpStatus` outside 400-599. Guards
  `CodesKind`/`CodesHttpStatus` with a `sync.RWMutex`, also now used by
  `Code.Kind()`/`Code.HTTPStatus()` for their reads, so registration is
  safe under `-race` as long as it happens before those reads race with
  it (typically: register from `init()`, before your server starts
  accepting traffic).
- `ExposedCodes() map[Code]Kind` — every registered code (built-in or
  via `RegisterCode`) whose default `Kind` is safe to expose. Meant for
  building a Swagger/OpenAPI enum for the `code` field, or a test that
  keeps an application's public codes in sync with what's registered.
- `WithParam(key string, value any) ErrorOption` and `Error.Params()` —
  error-level dynamic detail (e.g. `{"resource": "product", "max": 5}`),
  analogous to a `Violation`'s `Params` but scoped to the whole error.
  Follows the exact same exposure rule as `Message` and `Violations`:
  included in `MarshalJSON` only when `Exposed()`, always included in
  `Error()` and `LogValue()`.
- `SwaggerErrOutput.Params map[string]any` — brings the Swagger DTO back
  in sync with the real `MarshalJSON` shape now that `Error` can carry
  params. Its doc comment explains why `Code` still can't be a generated
  enum (xerr doesn't know an application's domain codes) and how to
  build one yourself from `ExposedCodes()`.

### Notes

- `CodesKind` and `CodesHttpStatus` remain exported for backward
  compatibility — writing to them directly still works — but their doc
  comments now point to `RegisterCode` as the safe, validated way to add
  a code.
- No existing exported identifier was renamed or removed.

## [2.0.0] - 2026-09-18

This release reworks the public API around one idea: an error's `Kind`
(domain / application / infrastructure / unknown) decides, by default,
whether it's safe to hand back to a client. See [README.md](README.md)
and the package doc comment (`doc.go`) for the full design.

The API breaks compared to `v1.2.4`, so the module path now carries the
major version as Go requires: `go get github.com/Ali127Dev/xerr/v2`.
Import it as `github.com/Ali127Dev/xerr/v2` — the Go package name is
still `xerr`, so call sites (`xerr.New(...)`, etc.) don't change.

### ⚠️ Breaking changes

- **Module path is now `github.com/Ali127Dev/xerr/v2`.** Required by Go's
  module versioning rules once a module ships a breaking v2+ API; a bare
  `v2.0.0` tag on the old path would not be resolvable by `go get`.
- **`meta map[string]ErrorReason` replaced by `Violations []Violation`.**
  `WithMeta(key, value)` is gone; use `WithViolation(field, reason,
  params...)` (or the new `WithViolations` for a pre-built batch)
  instead. A `Violation` is `{Field, Reason, Params}` — `Reason` stays
  the closed, translatable enum `ErrorReason` always was; `Params` is
  new, a `map[string]any` for dynamic values a message template needs
  (e.g. `{"min": 8}` alongside `ErrorReasonTooShort`).
- **`MarshalJSON` output changed for unsafe-by-default errors.** Any
  error whose `Kind` is `KindInfrastructure` or `KindUnknown` (e.g.
  `CodeDatabaseError`, `CodeInternalError`) now serializes to a bare
  `{"code":"INTERNAL_SERVER_ERROR"}` — no message, no violations — so
  infrastructure detail can no longer leak into a client response by
  accident. Override with `WithExpose(true)` for the rare case where
  that's actually wanted. Domain/application errors are unaffected and
  now additionally carry a `violations` field when set.
- **`Error.Is` now matches by `Code` only.** It previously also required
  exact `meta` equality, which made `xerr.New(xerr.CodeNotFound)` an
  unreliable sentinel for `errors.Is` the moment a concrete error
  carried any detail. It's now a proper sentinel.
- Removed `WithMeta`; `Meta()` accessor removed (see `Violations()`).

### Added

- `Kind` type (`KindDomain`, `KindApplication`, `KindInfrastructure`,
  `KindUnknown`) and `Code.Kind()` / `CodesKind`, mirroring the existing
  `Code.HTTPStatus()` / `CodesHttpStatus` pattern.
- `Error.Exposed()`, plus `WithKind` and `WithExpose` to override the
  Kind-based default per error.
- `Violation` type and `WithViolation` / `WithViolations` options; `P()`
  helper for building `Violation.Params` entries.
- New `ErrorReason` values: `ErrorReasonTooSmall`, `ErrorReasonTooLarge`,
  `ErrorReasonInvalidValue`.
- New codes: `CodeNetworkError`, `CodeTimeout`, `CodeExternalService`,
  `CodePanic`.
- `FromError(err) (*Error, bool)` — thin `errors.As` convenience wrapper.
- `WithStack()` option and `Error.Stack()` — opt-in call-stack capture.
- `Recover(v any, opts ...ErrorOption) *Error` — converts a recovered
  panic into an `*Error` (`CodePanic`, unsafe to expose) with a stack
  always captured.
- `Error.LogValue()` — implements `slog.LogValuer`, so `slog.Error("...",
  "err", xerr.Wrap(...))` logs every field structured, including the
  ones `MarshalJSON` hides from clients (`Kind`, `Diagnostics`, `Err`).
- `Violation.DefaultMessage()` / `Error.DefaultMessage()` — a best-effort
  plain-English fallback message for contexts with no frontend to build
  one from `Reason` + `Params`. Not a localization system: no catalog,
  no locale negotiation.
- `SwaggerViolationOutput`, and `SwaggerErrOutput.Violations` replacing
  its old `Meta` field, to match the real JSON shape.

### Fixed

- `Error()`'s log-line formatting was non-deterministic (map iteration
  order for violations/diagnostics); output is now stable.

### Other

- `.golangci.yml` migrated from the golangci-lint v1 config schema to
  v2 (`golangci-lint migrate`), matching the v2 toolchain. CI's install
  step now points at the `/v2` module path so it actually installs v2
  instead of silently falling back to the last v1 release.
