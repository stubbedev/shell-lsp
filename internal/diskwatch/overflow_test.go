package diskwatch

import (
	"path/filepath"
	"testing"
)

func TestAnOverflowForgetsEverything(t *testing.T) {
	w, err := New()
	if err != nil {
		t.Skipf("cannot watch files here: %v", err)
	}
	t.Cleanup(w.Close)
	stamp := w.Track(filepath.Join(t.TempDir(), "a"))
	w.invalidate()
	if w.Unchanged(stamp) {
		t.Fatal("a lost event queue must invalidate every stamp")
	}
}
