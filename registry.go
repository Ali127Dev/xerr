package xerr

import (
	"fmt"
	"net/http"
	"regexp"
	"sync"
)

// codeInfo is everything the registry knows about one Code. Kind and
// HTTP status live in a single entry (instead of two parallel maps) so
// they can never drift apart: a code is either fully registered or not
// at all.
type codeInfo struct {
	kind   Kind
	status int
}

// registryMu guards registry. Code.Kind() and Code.HTTPStatus() take a
// read lock; RegisterCode takes a write lock.
var registryMu sync.RWMutex

// registry holds every known Code: the built-ins below plus anything
// added through RegisterCode — the only way to add an entry, so every
// entry has gone through its validation and through registryMu.
// Unexported on purpose (see TestNoExportedMutableGlobals).
var registry = map[Code]codeInfo{
	// System / Internal
	CodeInternalError:      {KindUnknown, http.StatusInternalServerError},
	CodeUnknownError:       {KindUnknown, http.StatusInternalServerError},
	CodeServiceUnavailable: {KindInfrastructure, http.StatusServiceUnavailable},
	CodePanic:              {KindUnknown, http.StatusInternalServerError},

	// Request
	CodeBadRequest:       {KindDomain, http.StatusBadRequest},
	CodeValidationFailed: {KindDomain, http.StatusBadRequest},
	CodeMalformedJSON:    {KindDomain, http.StatusBadRequest},
	CodeMissingField:     {KindDomain, http.StatusBadRequest},
	CodeInvalidParam:     {KindDomain, http.StatusBadRequest},

	// Authentication
	CodeUnauthorized:        {KindApplication, http.StatusUnauthorized},
	CodeInvalidCredentials:  {KindApplication, http.StatusUnauthorized},
	CodeInvalidToken:        {KindApplication, http.StatusUnauthorized},
	CodeTokenExpired:        {KindApplication, http.StatusUnauthorized},
	CodeInvalidRefreshToken: {KindApplication, http.StatusUnauthorized},

	// Authorization
	CodeForbidden:         {KindApplication, http.StatusForbidden},
	CodePermissionDenied:  {KindApplication, http.StatusForbidden},
	CodeInsufficientScope: {KindApplication, http.StatusForbidden},

	// Resource
	CodeNotFound:        {KindDomain, http.StatusNotFound},
	CodeAlreadyExists:   {KindDomain, http.StatusConflict},
	CodeResourceLocked:  {KindDomain, http.StatusLocked},
	CodeResourceDeleted: {KindDomain, http.StatusGone},

	// Business logic
	CodeConflict:        {KindDomain, http.StatusConflict},
	CodeOperationFailed: {KindDomain, http.StatusUnprocessableEntity},
	CodeInvalidState:    {KindDomain, http.StatusConflict},

	// Rate limit / security
	CodeTooManyRequests: {KindApplication, http.StatusTooManyRequests},

	// Storage / database
	CodeDatabaseError:        {KindInfrastructure, http.StatusInternalServerError},
	CodeDuplicateKey:         {KindInfrastructure, http.StatusConflict},
	CodeForeignKeyConstraint: {KindInfrastructure, http.StatusConflict},
	CodeRecordNotFound:       {KindInfrastructure, http.StatusNotFound},

	// External / network
	CodeNetworkError:    {KindInfrastructure, http.StatusBadGateway},
	CodeTimeout:         {KindInfrastructure, http.StatusGatewayTimeout},
	CodeExternalService: {KindInfrastructure, http.StatusBadGateway},
}

// lookup returns the registry entry for c.
func lookup(c Code) (codeInfo, bool) {
	registryMu.RLock()
	defer registryMu.RUnlock()
	info, ok := registry[c]
	return info, ok
}

// codeFormat is the shape RegisterCode requires of a new Code: an
// upper-case identifier starting with a letter, matching the style of
// every built-in code (e.g. "RESOURCE_NOT_FOUND", "PLAN_NOT_INCLUDED").
var codeFormat = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)

// RegisterCode registers a new application Code with its Kind and HTTP
// status, so Code.Kind() / Code.HTTPStatus() — and everything built on
// them: Exposed(), MarshalJSON, ExposedCodes() — recognize it exactly
// like a built-in code.
//
// xerr intentionally does not know about any single application's
// domain codes (e.g. a "PLAN_NOT_INCLUDED" or "USAGE_LIMIT_EXCEEDED"
// that only makes sense to one service). RegisterCode is how the owning
// application teaches xerr about them, typically from an init() so
// registration happens once, before the server accepts traffic:
//
//	const CodePlanNotIncluded xerr.Code = "PLAN_NOT_INCLUDED"
//
//	func init() {
//	    xerr.RegisterCode(CodePlanNotIncluded, xerr.KindDomain, http.StatusForbidden)
//	}
//
// RegisterCode panics if code is already registered — whether it's one
// of xerr's own built-in codes or one your application registered
// earlier — since a silent overwrite would change the Kind/status of an
// existing code out from under whatever already depends on it.
//
// It also panics on malformed input, so a mistake fails loudly at
// startup instead of quietly registering a code no error will ever
// match correctly:
//   - code must match ^[A-Z][A-Z0-9_]*$ (upper-case letters, digits,
//     and underscores, starting with a letter);
//   - kind must be one of the four defined Kind constants;
//   - httpStatus must fall in the 400-599 range.
//
// Registration is safe for concurrent use, but register before serving
// traffic: a request racing a registration may still see the code as
// unregistered (KindUnknown, 500).
func RegisterCode(code Code, kind Kind, httpStatus int) {
	if !codeFormat.MatchString(string(code)) {
		panic(fmt.Sprintf("xerr: RegisterCode: code %q must match %s (upper-case letters, digits, and underscores, starting with a letter)", code, codeFormat.String()))
	}
	if !kind.known() {
		panic(fmt.Sprintf("xerr: RegisterCode: %q is not a valid Kind", kind))
	}
	if httpStatus < 400 || httpStatus > 599 {
		panic(fmt.Sprintf("xerr: RegisterCode: httpStatus %d is outside the valid 400-599 range", httpStatus))
	}

	registryMu.Lock()
	defer registryMu.Unlock()

	if _, exists := registry[code]; exists {
		panic(fmt.Sprintf("xerr: RegisterCode: code %q is already registered", code))
	}
	registry[code] = codeInfo{kind: kind, status: httpStatus}
}

// RegisteredCodes returns every registered Code (built-in and anything
// added via RegisterCode) together with its default Kind — regardless
// of whether that Kind is safe to expose. Use ExposedCodes instead if
// you only want the subset that's safe to expose by default. The result
// is a fresh copy the caller owns.
func RegisteredCodes() map[Code]Kind {
	registryMu.RLock()
	defer registryMu.RUnlock()

	out := make(map[Code]Kind, len(registry))
	for code, info := range registry {
		out[code] = info.kind
	}
	return out
}

// ExposedCodes returns every registered Code whose default Kind is safe
// to expose to a client (Kind.Safe()) — built-in codes and anything
// added via RegisterCode alike. Use it to build an OpenAPI/Swagger enum
// for the response "code" field, or in a test asserting your
// application's public codes stay in sync with what's actually
// registered.
//
// This reflects each Code's registered default only. An individual
// *Error can still override that default with WithExpose, so a code
// appearing here is not a guarantee every instance of it is exposed —
// only that it is by default.
func ExposedCodes() map[Code]Kind {
	registryMu.RLock()
	defer registryMu.RUnlock()

	out := make(map[Code]Kind, len(registry))
	for code, info := range registry {
		if info.kind.Safe() {
			out[code] = info.kind
		}
	}
	return out
}
