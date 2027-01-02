package diskwatch

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTrackingIsTrustedAgainOnceAFailedPathIsWatched(t *testing.T) {
	w, err := New()
	if err != nil {
		t.Skipf("cannot watch files here: %v", err)
	}
	t.Cleanup(w.Close)
	now := time.Now()
	w.now = func() time.Time { return now }
	works := false
	path := filepath.Join(t.TempDir(), "a")
	if w.Unchanged(w.track(path, w.files, func(string, uint64) bool { return works })) {
		t.Fatal("a path that could not be watched was vouched for")
	}
	later := func() Stamp {
		now = now.Add(retryInterval)
		w.Drain()
		return w.Current()
	}
	if w.Unchanged(later()) {
		t.Fatal("trusted while a path is still not watched")
	}
	works = true
	if w.Unchanged(later()) {
		t.Fatal("trusted before what was read earlier had expired")
	}
	if !w.Unchanged(later()) {
		t.Fatal("one failed watch ended the tracking for good")
	}
}

func TestADirectoryNobodyMayEnterDoesNotEndTracking(t *testing.T) {
	if os.Getuid() <= 0 {
		t.Skip("permissions do not stop this user")
	}
	w, err := New()
	if err != nil {
		t.Skipf("cannot watch files here: %v", err)
	}
	t.Cleanup(w.Close)
	dir := filepath.Join(t.TempDir(), "sealed")
	if err := os.Mkdir(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	w.TrackDir(dir)
	w.Track(filepath.Join(dir, "a"))
	if !w.Unchanged(w.Current()) {
		t.Fatal("an unreadable directory ended the tracking")
	}
}
