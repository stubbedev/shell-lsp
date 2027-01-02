package textline

import "testing"

func TestTableNumbersLinesAndFindsTheirStart(t *testing.T) {
	table := NewTable("a\n\nbc\n")
	for _, tt := range []struct{ offset, line, start int }{{0, 1, 0}, {1, 1, 0}, {2, 2, 2}, {3, 3, 3}, {5, 3, 3}, {6, 4, 6}} {
		if line, start := table.Line(tt.offset), table.Start(tt.offset); line != tt.line || start != tt.start {
			t.Errorf("offset %d is on line %d from %d, want line %d from %d", tt.offset, line, start, tt.line, tt.start)
		}
	}
}
