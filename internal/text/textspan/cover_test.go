package textspan

import (
	"slices"
	"testing"
)

func TestFirstCovering(t *testing.T) {
	t.Parallel()

	ranges := []Span{{Start: 2, End: 4}, {Start: 1, End: 1}, {Start: 0, End: 5}, {Start: 3, End: 6}}
	if got, want := FirstCovering(7, slices.All(ranges)), []int{2, 2, 0, 0, 2, 3, Uncovered}; !slices.Equal(got, want) {
		t.Errorf("first = %v, want %v", got, want)
	}
	if got, want := FirstCovering(7, slices.Backward(ranges)), []int{2, 2, 2, 3, 3, 3, Uncovered}; !slices.Equal(got, want) {
		t.Errorf("last = %v, want %v", got, want)
	}
}

func TestAmongHoldsTheOffsetsTheSpanTouches(t *testing.T) {
	t.Parallel()

	offsets := []int{1, 3, 5, 9}
	for span, want := range map[Span]Span{
		{Start: 3, End: 5}: {Start: 1, End: 3},
		{Start: 4, End: 4}: {Start: 2, End: 2},
		{Start: 0, End: 9}: {Start: 0, End: 4},
	} {
		if got := span.Among(offsets); got != want {
			t.Errorf("%v.Among = %v, want %v", span, got, want)
		}
	}
}
