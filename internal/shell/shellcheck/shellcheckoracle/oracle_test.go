package shellcheckoracle

import "testing"

func TestParseVersion(t *testing.T) {
	t.Parallel()

	got, err := parseVersion("ShellCheck - shell script analysis tool\nversion: 0.12.0\nlicense: GNU General Public License, version 3\n")
	if err != nil || got != "0.12.0" {
		t.Errorf("parseVersion = %q, %v; want 0.12.0", got, err)
	}
	if got, err := parseVersion("ShellCheck - shell script analysis tool\n"); err == nil {
		t.Errorf("parseVersion of output without a version line = %q, want an error", got)
	}
}
