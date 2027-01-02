package finding

import "testing"

func TestSeverityNamesRoundTrip(t *testing.T) {
	t.Parallel()

	for _, s := range []Severity{SeverityError, SeverityWarning, SeverityInfo, SeverityStyle} {
		if got, ok := SeverityNamed(s.String()); !ok || got != s {
			t.Errorf("SeverityNamed(%q) = %v, %t, want %v", s.String(), got, ok, s)
		}
	}
	if _, ok := SeverityNamed(""); ok {
		t.Error("SeverityNamed accepted the empty name of the zero severity")
	}
}
