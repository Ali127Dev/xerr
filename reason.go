package xerr

// Reason is a stable, translatable identifier for why a single field
// violated a rule. It intentionally stays a closed enum: the frontend can
// build a static localization table keyed by these values. Anything that
// varies per-occurrence (a length bound, an allowed set, ...) belongs in
// a Violation's Params instead of growing this enum.
type Reason string

const (
	ReasonRequired      Reason = "required"
	ReasonInvalidFormat Reason = "invalid_format"
	ReasonInvalidValue  Reason = "invalid_value" // params: allowed
	ReasonTooShort      Reason = "too_short"     // params: min
	ReasonTooLong       Reason = "too_long"      // params: max
	ReasonTooSmall      Reason = "too_small"     // params: min
	ReasonTooLarge      Reason = "too_large"     // params: max
	ReasonMismatch      Reason = "mismatch"
	ReasonAlreadyExists Reason = "already_exists"
	ReasonNotFound      Reason = "not_found"
	ReasonCorrupted     Reason = "corrupted"
	ReasonExpired       Reason = "expired"
)

// String returns the reason's wire value.
func (r Reason) String() string { return string(r) }
