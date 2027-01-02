package lint

import (
	"testing"
)

func TestDisabledRangeKeepsItsEnd(t *testing.T) {
	t.Parallel()

	src := "#!/bin/sh\n# shellcheck disable=SC2000-SC2086\necho $1\n"
	if got := findingsWith(t, src, 2086); len(got) != 1 {
		t.Errorf("disable=SC2000-SC2086 left %d SC2086 findings, want 1: shellcheck excludes a range's end", len(got))
	}
}
