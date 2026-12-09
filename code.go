package xerr

import "net/http"

// Code represents a machine-readable application error code. Its string
// value is the wire format sent to clients, so it is part of your API
// contract: never change the value of a published code.
type Code string

// String returns the code's wire value.
func (c Code) String() string { return string(c) }

// HTTPStatus reports the HTTP status registered for this code (see
// RegisterCode), or 500 for an unregistered code. This is the raw
// registry value; (*Error).HTTPStatus additionally turns a 4xx into 500
// when the error is not exposed — use that one for responses.
func (c Code) HTTPStatus() int {
	if info, ok := lookup(c); ok {
		return info.status
	}
	return http.StatusInternalServerError
}

// Kind reports the default Kind for this code, which in turn decides
// whether an error carrying it is exposed to clients by default. An
// unregistered code reports KindUnknown (never exposed). See
// RegisterCode.
func (c Code) Kind() Kind {
	if info, ok := lookup(c); ok {
		return info.kind
	}
	return KindUnknown
}

// Registered reports whether c is a built-in code or was added with
// RegisterCode.
func (c Code) Registered() bool {
	_, ok := lookup(c)
	return ok
}

// ========================
// System / Internal Errors
// ========================

const (
	CodeInternalError      Code = "INTERNAL_SERVER_ERROR"
	CodeUnknownError       Code = "UNKNOWN_ERROR"
	CodeServiceUnavailable Code = "SERVICE_UNAVAILABLE"
	CodePanic              Code = "PANIC"
)

// ========================
// Request Errors
// ========================

const (
	CodeBadRequest       Code = "BAD_REQUEST"
	CodeValidationFailed Code = "VALIDATION_FAILED"
	CodeMalformedJSON    Code = "MALFORMED_JSON"
	CodeMissingField     Code = "MISSING_REQUIRED_FIELD"
	CodeInvalidParam     Code = "INVALID_PARAMETER"
)

// ========================
// Authentication Errors
// ========================

const (
	CodeUnauthorized        Code = "UNAUTHORIZED"
	CodeInvalidCredentials  Code = "INVALID_CREDENTIALS" //nolint:gosec
	CodeInvalidToken        Code = "INVALID_TOKEN"
	CodeTokenExpired        Code = "TOKEN_EXPIRED"
	CodeInvalidRefreshToken Code = "INVALID_REFRESH_TOKEN"
)

// ========================
// Authorization Errors
// ========================

const (
	CodeForbidden         Code = "FORBIDDEN"
	CodePermissionDenied  Code = "PERMISSION_DENIED"
	CodeInsufficientScope Code = "INSUFFICIENT_SCOPE"
)

// ========================
// Resource Errors
// ========================

const (
	CodeNotFound        Code = "RESOURCE_NOT_FOUND"
	CodeAlreadyExists   Code = "RESOURCE_ALREADY_EXISTS"
	CodeResourceLocked  Code = "RESOURCE_LOCKED"
	CodeResourceDeleted Code = "RESOURCE_DELETED"
)

// ========================
// Business Logic Errors
// ========================

const (
	CodeConflict        Code = "CONFLICT"
	CodeOperationFailed Code = "OPERATION_FAILED"
	CodeInvalidState    Code = "INVALID_STATE"
)

// ========================
// Rate Limit / Security
// ========================

const (
	CodeTooManyRequests Code = "TOO_MANY_REQUESTS"
)

// ========================
// Storage / Database
// ========================

const (
	CodeDatabaseError        Code = "DATABASE_ERROR"
	CodeDuplicateKey         Code = "DUPLICATE_KEY"
	CodeForeignKeyConstraint Code = "FOREIGN_KEY_CONSTRAINT"
	CodeRecordNotFound       Code = "RECORD_NOT_FOUND"
)

// ========================
// External / Network
// ========================

const (
	CodeNetworkError    Code = "NETWORK_ERROR"
	CodeTimeout         Code = "TIMEOUT"
	CodeExternalService Code = "EXTERNAL_SERVICE_ERROR"
)
