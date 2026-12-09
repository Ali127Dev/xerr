# xerr v4.0.0

A correctness and hardening release. Exposed JSON error responses are **byte-for-byte unchanged**, but the library can no longer produce a "non-nil nil" error, panic on a nil receiver, or send a status line that contradicts the response body.

```sh
go get github.com/Ali127Dev/xerr/v4@v4.0.0
```

## Highlights

### 🐛 The typed-nil trap is gone

`Wrap` and `Recover` now return `error`. In v3 they returned `*Error`, so the pattern the README itself recommended:

```go
func (r *Repo) Save(ctx context.Context, u User) error {
    _, err := r.db.ExecContext(ctx, q, u.ID)
    return xerr.Wrap(err, xerr.CodeDatabaseError)
}
```

returned a **non-nil** error holding a nil pointer whenever the exec succeeded, so callers treated a success as a failure and calling `err.Error()` panicked. In v4 it returns a real `nil`.

### 🔒 Status line and body always agree

`(*Error).HTTPStatus()` no longer returns a 4xx for an error that isn't exposed. Previously an infrastructure `CodeRecordNotFound` answered **404** (or `CodeDuplicateKey` **409**) with the body `{"code":"INTERNAL_SERVER_ERROR"}`. That contradicted the body and leaked exactly what the body hides. Such errors now answer 500. 5xx statuses (502/503/504) are kept for proxies and retry policies.

### 🛡️ Nothing panics, nothing gets lost

- Every `*Error` method is safe on a nil receiver.
- `MarshalJSON` no longer fails the whole response when a param value isn't JSON-encodable: it drops the free-form params and keeps the code, message and violations.
- `Violations()` and `With` deep-copy nested params, so callers can't mutate an error through a copy.

### ✨ New API

| API | Purpose |
|---|---|
| `xerr.WriteHTTP(w, err)` | The whole client half of an HTTP error handler: status, `Content-Type`, `nosniff`, safe body |
| `xerr.From(err) *Error` | Normalize any error for the client boundary (a plain error becomes an unexposed `UNKNOWN_ERROR`) |
| `xerr.HasCode(err, code)` | Does any `*Error` in the chain carry `code`? |
| `(*Error).With(opts...)` | Copy-on-write derivation, safe for shared package-level sentinels |
| `(*Error).UnmarshalJSON` | Decode another service's error response; an unknown upstream code is never re-exposed by default |
| `%+v` formatting | Prints the error line followed by the captured stack |
| `Code.Registered()` | Whether a code is known |

## ⚠️ Breaking changes and migration

1. **Import path:** `github.com/Ali127Dev/xerr/v4`.
2. **`Wrap` / `Recover` return `error`.** Most call sites compile unchanged. If you held the result as `*xerr.Error`, use `xerr.From(...)`, `xerr.FromError(...)`, or `xerr.New(code, xerr.WithErr(err))`.
3. **Renamed identifiers.** Wire values are unchanged, so clients see no difference.

   | v3 | v4 |
   |---|---|
   | `ErrorReason`, `ErrorReasonRequired`, … | `Reason`, `ReasonRequired`, … |
   | `CodeExpiredToken` | `CodeTokenExpired` |
   | `CodeRefreshTokenInvalid` | `CodeInvalidRefreshToken` |
   | `CodeForeignKeyError` | `CodeForeignKeyConstraint` |
   | `SwaggerErrOutput` / `SwaggerViolationOutput` | `SwaggerError` / `SwaggerViolation` |

4. **`(*Error).HTTPStatus()`**: an unexposed error with a 4xx code now reports 500. `Code.HTTPStatus()` still returns the raw registered value.
5. **`DefaultMessage()`** keys its generic fallback on `Exposed()`, so it now honors `WithExpose`.

The full guide is in [README → Migrating from v3 to v4](README.md#migrating-from-v3-to-v4), and every change is listed in [CHANGELOG.md](CHANGELOG.md#400---2026-12-09).

## Internals

- The built-in registry is a single `map[Code]codeInfo` in `registry.go`, so a code's Kind and HTTP status can't drift apart.
- Test coverage is 97%, every test runs under `-race`, and golangci-lint reports zero issues. CI now also runs `govulncheck`.
- Still zero dependencies outside the standard library.
