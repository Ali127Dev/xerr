# xerr v4.0.1

An important bug fix: `errors.Is` no longer treats every error with the same `Code` as the same error. Upgrading is recommended for everyone.

```sh
go get github.com/Ali127Dev/xerr/v4@v4.0.1
```

## The bug

`Error.Is` compared only the `Code`, so unrelated errors matched each other:

```go
var ErrPaymentAlreadyFinalized = xerr.New(xerr.CodeConflict, xerr.WithMessage("payment already finalized"))

if errors.Is(err, ErrPaymentAlreadyFinalized) {
    return nil // any other CONFLICT was swallowed here too
}
```

## The fix

Every detail the target carries (message, params, violations) must now be present in the error too. Extra detail on the error is ignored.

| Check | v4.0.0 | v4.0.1 |
|---|---|---|
| Target has only a `Code`: `errors.Is(err, xerr.New(xerr.CodeNotFound))` | matches by code | unchanged |
| `xerr.HasCode(err, code)` | matches by code | unchanged |
| Same code, different message, param or violation | `true` | **`false`** |
| Error derived from the sentinel using `With` | `true` | unchanged |

JSON responses and HTTP statuses are unchanged.

## Before you upgrade

Code that used a *detailed* error to test for the code alone now gets `false`. Use `xerr.HasCode(err, code)` there. Also use `HasCode` for errors decoded from another service's JSON, because param values come back as plain JSON types.

The same fix is released for older versions as v1.2.5, v2.0.1, v2.1.1 and v3.0.1.
