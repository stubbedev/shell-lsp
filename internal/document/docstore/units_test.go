package docstore

import (
	"math"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stubbedev/shell-lsp/internal/protocol/lsp"
	"github.com/stubbedev/shell-lsp/internal/testkit/scalingtest"
)

func TestPositionsFarIntoALongLineCountEveryCharacter(t *testing.T) {
	t.Parallel()

	unit := "ab é中😀\xff\xe4\xb8 "
	lines := []string{"é", strings.Repeat(unit, 400), "", strings.Repeat("a", 3000), strings.Repeat("😀", 700) + "x"}
	text := strings.Join(lines, "\n")
	d := NewDocument("file:///long.sh", "", 1, text)
	for _, enc := range []Encoding{EncodingUTF8, EncodingUTF16, EncodingUTF32} {
		start := 0
		for number, line := range lines {
			for at, size := 0, 0; at <= len(line); at += max(size, 1) {
				_, size = utf8.DecodeRuneInString(line[at:])
				want := lsp.Position{Line: uint32(number), Character: enc.Units(line[:at])}
				if got := d.OffsetToPosition(start+at, enc); got != want {
					t.Fatalf("%v: offset %d of line %d is at %+v, want %+v", enc, at, number, got, want)
				}
				if got := d.PositionToOffset(want, enc); got != start+at {
					t.Fatalf("%v: %+v leads to offset %d of its line, want %d", enc, want, got-start, at)
				}
			}
			past := lsp.Position{Line: uint32(number), Character: math.MaxUint32}
			if got := d.PositionToOffset(past, enc); got != start+len(line) {
				t.Fatalf("%v: a position past the end of line %d leads to %d, want %d", enc, number, got, start+len(line))
			}
			start += len(line) + 1
		}
	}
}

func TestPositionsInALongLineTakeTimeLinearInTheirNumber(t *testing.T) {
	scalingtest.Linear(t, "positions in one line", 200, func(n int) func() {
		const unit = "$é word "
		text := strings.Repeat(unit, n)
		return func() {
			d := NewDocument("file:///long.sh", "", 1, text)
			for at := 0; at < len(text); at += len(unit) {
				d.PositionToOffset(d.OffsetToPosition(at, EncodingUTF16), EncodingUTF16)
			}
		}
	})
}
