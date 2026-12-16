package xerr_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/Ali127Dev/xerr"
)

// Sharing a Code must not make two errors equal: errors.Is used to ignore
// the message and match (and swallow) unrelated errors.
func TestError_Is(t *testing.T) {
	a := xerr.New(xerr.CodeConflict, xerr.WithMessage("a"))

	tests := []struct {
		name        string
		err, target error
		want        bool
	}{
		{"same message", a, xerr.New(xerr.CodeConflict, xerr.WithMessage("a")), true},
		{"different message", a, xerr.New(xerr.CodeConflict, xerr.WithMessage("b")), false},
		{"target without message", a, xerr.New(xerr.CodeConflict), true},
		{"error lacks message", xerr.New(xerr.CodeConflict), a, false},
		{"different code", a, xerr.New(xerr.CodeNotFound), false},
		{"wrapped", fmt.Errorf("ctx: %w", a), xerr.New(xerr.CodeConflict, xerr.WithMessage("a")), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := errors.Is(tt.err, tt.target); got != tt.want {
				t.Errorf("errors.Is(%v, %v) = %v, want %v", tt.err, tt.target, got, tt.want)
			}
		})
	}
}
