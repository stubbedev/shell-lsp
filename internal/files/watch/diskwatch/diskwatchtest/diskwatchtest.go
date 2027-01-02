package diskwatchtest

import (
	"runtime"
	"testing"
	"time"

	"github.com/stubbedev/shell-lsp/internal/files/watch/diskwatch"
)

const ExactDrain = runtime.GOOS != "darwin"

const (
	Patience   = 10 * time.Second
	settleTime = 200 * time.Millisecond
	pollEvery  = 5 * time.Millisecond
)

func New(t testing.TB) *diskwatch.Watcher {
	t.Helper()
	w, err := diskwatch.New()
	if err != nil {
		t.Skipf("cannot watch files here: %v", err)
	}
	t.Cleanup(w.Close)
	return w
}

func Dir(t testing.TB) string {
	t.Helper()
	dir := t.TempDir()
	probe := New(t)
	if !probe.Unchanged(probe.TrackDir(dir)) {
		t.Skipf("cannot watch every ancestor of %s", dir)
	}
	return dir
}

func AwaitChange(t testing.TB, disk *diskwatch.Watcher, change func()) {
	t.Helper()
	before := disk.Current()
	change()
	disk.Drain()
	if ExactDrain {
		if disk.Unchanged(before) {
			t.Fatal("a drain right after a change to a tracked path did not see it")
		}
		return
	}
	for deadline := time.Now().Add(Patience); disk.Unchanged(before); disk.Drain() {
		if time.Now().After(deadline) {
			t.Fatalf("a change to a tracked path went unseen for %s", Patience)
		}
		time.Sleep(pollEvery)
	}
	time.Sleep(settleTime)
	disk.Drain()
}
