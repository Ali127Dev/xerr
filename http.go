package xerr

import (
	"encoding/json"
	"net/http"
)

// WriteHTTP writes err as a client-safe JSON error response: it
// normalizes err with From (so a plain error becomes an unexposed
// CodeUnknownError), sets Content-Type to application/json and
// X-Content-Type-Options to nosniff, writes the status from
// (*Error).HTTPStatus, and writes the MarshalJSON body followed by a
// newline.
//
// It is the whole client half of an error handler; log the original err
// yourself first (the log view is deliberately different):
//
//	if err != nil {
//	    slog.ErrorContext(r.Context(), "request failed", "err", err)
//	    _ = xerr.WriteHTTP(w, err)
//	    return
//	}
//
// A nil err is a caller bug; it is answered with a generic 500 rather
// than a success. The returned error is the one from writing the body —
// typically only worth logging, since the status line is already sent.
func WriteHTTP(w http.ResponseWriter, err error) error {
	xe := From(err)
	if xe == nil {
		xe = New(CodeInternalError)
	}

	body, mErr := json.Marshal(xe)
	if mErr != nil { // unreachable in practice: MarshalJSON has its own fallback
		xe = New(CodeInternalError)
		body = []byte(`{"code":"` + string(CodeInternalError) + `"}`)
	}

	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(xe.HTTPStatus())

	_, wErr := w.Write(append(body, '\n'))
	return wErr
}
