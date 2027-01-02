package lint

import (
	"strings"
	"testing"
)

func TestSnippet(t *testing.T) {
	t.Parallel()

	full := strings.Repeat("é", snippetLimit)
	for text, want := range map[string]string{
		"":                "",
		"$x":              "$x",
		full:              full,
		full + "é":        full + "…",
		full + "\n":       full + "…",
		"$(a\nb)":         "$(a…",
		"\n":              "…",
		"a\xff\xfe":       "a\xff\xfe",
		"a\xff\xfe\nb":    "a��…",
		"日本" + full + "語": "日本" + full[:2*(snippetLimit-2)] + "…",
	} {
		if got := snippet(text); got != want {
			t.Errorf("snippet(%q) = %q, want %q", text, got, want)
		}
	}
}
