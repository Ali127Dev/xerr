package xerr

import "testing"

// TestBuiltinRegistryIsValid is a white-box invariant check on the
// hand-maintained built-in table: every entry must satisfy the same
// rules RegisterCode enforces for application codes.
func TestBuiltinRegistryIsValid(t *testing.T) {
	registryMu.RLock()
	defer registryMu.RUnlock()

	for code, info := range registry {
		if !codeFormat.MatchString(string(code)) {
			t.Errorf("code %q has an invalid format", code)
		}
		if !info.kind.known() {
			t.Errorf("code %q has unknown kind %q", code, info.kind)
		}
		if info.status < 400 || info.status > 599 {
			t.Errorf("code %q has out-of-range status %d", code, info.status)
		}
	}
}
