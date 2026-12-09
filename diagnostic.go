package xerr

// DiagnosticKey names one piece of internal-only debug context attached
// with WithDiagnostic. Diagnostics are logged but never sent to a
// client. Define your own keys freely; the built-ins cover the most
// common needs.
type DiagnosticKey string

// Built-in diagnostic keys.
const (
	DiagnosticOperation DiagnosticKey = "operation" // the operation that failed, e.g. "UserRepo.FindByID"
	DiagnosticReason    DiagnosticKey = "reason"    // an internal explanation of the failure
	DiagnosticResource  DiagnosticKey = "resource"  // an internal resource identifier, e.g. "user:42"
)

// String returns the key's name.
func (d DiagnosticKey) String() string { return string(d) }
