package scan

import (
	"slices"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/text/char"
)

func TestForwardVisitsEveryStep(t *testing.T) {
	t.Parallel()

	var visited []int
	Forward(2, 9, func(at int) int {
		visited = append(visited, at)
		return at + at%3 + 1
	})
	if want := []int{2, 5, 8}; !slices.Equal(visited, want) {
		t.Errorf("visited %v, want %v", visited, want)
	}
}

func TestForwardRefusesAStepThatStays(t *testing.T) {
	t.Parallel()

	for _, step := range []func(int) int{func(at int) int { return at }, func(at int) int { return at - 1 }} {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("a step that does not advance was accepted")
				}
			}()
			Forward(0, 10, step)
		}()
	}
}

func TestContinuedCountsTrailingBackslashes(t *testing.T) {
	t.Parallel()

	for line, want := range map[string]bool{
		``:           false,
		`echo`:       false,
		`echo \`:     true,
		`echo \\`:    false,
		`echo \\\`:   true,
		`\`:          true,
		`echo \ x`:   false,
		`echo \\\\\`: true,
	} {
		if got := Continued(line); got != want {
			t.Errorf("Continued(%q) = %v, want %v", line, got, want)
		}
	}
}

func TestWhileStopsAtTheFirstByteOutsideTheClass(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		s    string
		want int
	}{
		{"", 0},
		{"x1", 0},
		{"12x3", 2},
		{"123", 3},
	} {
		if got := While(tt.s, char.Digit); got != tt.want {
			t.Errorf("While(%q, Digit) = %d, want %d", tt.s, got, tt.want)
		}
	}
	if !All("", char.Digit) || !All("09", char.Digit) || All("0x", char.Digit) {
		t.Error("All disagrees with While")
	}
	if got := TrimBlanks(" \t a b "); got != "a b " {
		t.Errorf("TrimBlanks = %q, want the leading spaces and tabs gone", got)
	}
}
