package diskwatch_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stubbedev/shell-lsp/internal/files/watch/diskwatch"
	"github.com/stubbedev/shell-lsp/internal/files/watch/diskwatch/diskwatchtest"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestChangesToATrackedFileAreSeen(t *testing.T) {
	dir := diskwatchtest.Dir(t)
	path := filepath.Join(dir, "a.nix")
	write(t, path, "1")
	w := diskwatchtest.New(t)
	stamp := w.Track(path)
	w.Drain()
	if !w.Unchanged(stamp) {
		t.Fatal("a quiet file reads as changed")
	}
	diskwatchtest.AwaitChange(t, w, func() { write(t, path, "2") })
	if w.Unchanged(stamp) {
		t.Fatal("an edit to a tracked file went unseen")
	}
}

func TestAMissingFileIsSeenWhenItAppears(t *testing.T) {
	dir := diskwatchtest.Dir(t)
	path := filepath.Join(dir, "missing", "deep", ".shellcheckrc")
	w := diskwatchtest.New(t)
	stamp := w.Track(path)
	w.Drain()
	if !w.Unchanged(stamp) {
		t.Fatal("nothing changed yet")
	}
	diskwatchtest.AwaitChange(t, w, func() {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
	})
	if w.Unchanged(stamp) {
		t.Fatal("the appearing parent directory went unseen")
	}
	stamp = w.Track(path)
	diskwatchtest.AwaitChange(t, w, func() { write(t, path, "x") })
	if w.Unchanged(stamp) {
		t.Fatal("the appearing file went unseen")
	}
}

func TestUnrelatedNamesInAWatchedDirectoryAreIgnored(t *testing.T) {
	dir := diskwatchtest.Dir(t)
	path := filepath.Join(dir, "a.nix")
	write(t, path, "1")
	w := diskwatchtest.New(t)
	stamp := w.Track(path)
	write(t, filepath.Join(dir, "scratch.tmp"), "noise")
	w.Drain()
	if !w.Unchanged(stamp) {
		t.Fatal("a file nothing tracks should not disturb the stamp")
	}
}

func TestAListingSeesOnlyLinkChanges(t *testing.T) {
	dir := diskwatchtest.Dir(t)
	child := filepath.Join(dir, "a.nix")
	write(t, child, "1")
	w := diskwatchtest.New(t)
	stamp := w.TrackDir(dir)
	write(t, child, "2")
	w.Drain()
	if !w.Unchanged(stamp) {
		t.Fatal("rewriting a file leaves the listing as it was")
	}
	diskwatchtest.AwaitChange(t, w, func() { write(t, filepath.Join(dir, "b.nix"), "1") })
	if w.Unchanged(stamp) {
		t.Fatal("a new file went unseen by the listing")
	}
}

func TestListedDirectoriesAreSeenLikeTrackedOnes(t *testing.T) {
	cases := map[string]func(t *testing.T, dir string){
		"new file": func(t *testing.T, dir string) { write(t, filepath.Join(dir, "sub", "a.nix"), "1") },
		"replaced by a file": func(t *testing.T, dir string) {
			if err := os.Remove(filepath.Join(dir, "sub")); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(dir, "sub"), "1")
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			dir := diskwatchtest.Dir(t)
			for _, sub := range []string{"sub", "other"} {
				if err := os.Mkdir(filepath.Join(dir, sub), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			w := diskwatchtest.New(t)
			w.EnterListed(w.TrackDir(dir), dir, []string{"sub", "other"})
			stamp := w.TrackDir(filepath.Join(dir, "sub"))
			if !w.Unchanged(stamp) {
				t.Fatal("a listed directory is not tracked")
			}
			diskwatchtest.AwaitChange(t, w, func() { change(t, dir) })
			if w.Unchanged(stamp) {
				t.Fatal("a change went unseen by the listing")
			}
		})
	}
}

func TestAListingFromBeforeAChangeIsNotTrusted(t *testing.T) {
	dir := diskwatchtest.Dir(t)
	elsewhere := diskwatchtest.Dir(t)
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	w := diskwatchtest.New(t)
	listed := w.TrackDir(dir)
	diskwatchtest.AwaitChange(t, w, func() {
		if err := os.Remove(sub); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(elsewhere, sub); err != nil {
			t.Skipf("cannot create a symlink: %v", err)
		}
	})
	w.EnterListed(listed, dir, []string{"sub"})
	stamp := w.TrackDir(sub)
	diskwatchtest.AwaitChange(t, w, func() { write(t, filepath.Join(elsewhere, "a.nix"), "1") })
	if w.Unchanged(stamp) {
		t.Fatal("a file behind the new link went unseen")
	}
}

func TestRenamingAnAncestorIsSeen(t *testing.T) {
	root := diskwatchtest.Dir(t)
	dir := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "f.nix")
	write(t, path, "1")
	w := diskwatchtest.New(t)
	stamp := w.Track(path)
	diskwatchtest.AwaitChange(t, w, func() {
		if err := os.Rename(filepath.Join(root, "a"), filepath.Join(root, "moved")); err != nil {
			t.Fatal(err)
		}
	})
	if w.Unchanged(stamp) {
		t.Fatal("moving an ancestor directory went unseen")
	}
	moved := filepath.Join(root, "moved", "b", "f.nix")
	fresh := w.Track(moved)
	w.Drain()
	w.Drain()
	if !w.Unchanged(fresh) {
		t.Fatal("the watches removed by the move must not read as new losses")
	}
	diskwatchtest.AwaitChange(t, w, func() { write(t, moved, "2") })
	if w.Unchanged(fresh) {
		t.Fatal("tracking again after a move does not work")
	}
}

func TestSymlinkedFilesFollowTheirTarget(t *testing.T) {
	root := diskwatchtest.Dir(t)
	target := filepath.Join(root, "real", "config")
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, target, "1")
	link := filepath.Join(root, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	w := diskwatchtest.New(t)
	stamp := w.Track(link)
	diskwatchtest.AwaitChange(t, w, func() { write(t, target, "2") })
	if w.Unchanged(stamp) {
		t.Fatal("an edit behind a symlink went unseen")
	}
}

func TestABusyWriterCannotHoldUpADrain(t *testing.T) {
	dir := diskwatchtest.Dir(t)
	path := filepath.Join(dir, "a.nix")
	write(t, path, "1")
	w := diskwatchtest.New(t)
	w.Track(path)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		f, err := os.Create(filepath.Join(dir, "busy.log"))
		if err != nil {
			t.Error(err)
			return
		}
		defer f.Close()
		for {
			select {
			case <-stop:
				return
			default:
				_, _ = f.WriteString("x")
			}
		}
	}()
	for range 100 {
		finished := make(chan struct{})
		go func() {
			w.Drain()
			close(finished)
		}()
		select {
		case <-finished:
		case <-time.After(10 * time.Second):
			t.Fatal("a drain never finished while a file kept changing")
		}
	}
	close(stop)
	<-done
}

func TestANilWatcherTracksNothing(t *testing.T) {
	var w *diskwatch.Watcher
	w.Drain()
	w.Close()
	if w.Unchanged(w.Track("/x")) {
		t.Fatal("a nil watcher vouched for a file")
	}
}

func TestAMissingDirectoryIsSeenWhenItAppears(t *testing.T) {
	root := diskwatchtest.Dir(t)
	dir := filepath.Join(root, "later")
	w := diskwatchtest.New(t)
	stamp := w.TrackDir(dir)
	w.Drain()
	if !w.Unchanged(stamp) {
		t.Fatal("nothing changed yet")
	}
	diskwatchtest.AwaitChange(t, w, func() {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	})
	if w.Unchanged(stamp) {
		t.Fatal("the appearing directory went unseen")
	}
	stamp = w.TrackDir(dir)
	diskwatchtest.AwaitChange(t, w, func() { write(t, filepath.Join(dir, "a.nix"), "1") })
	if w.Unchanged(stamp) {
		t.Fatal("a file added to the appearing directory went unseen")
	}
}

func TestPathsWithGlobCharactersAreTrackedLiterally(t *testing.T) {
	root := diskwatchtest.Dir(t)
	dir := filepath.Join(root, "odd[1]{x}")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	name := "a.nix"
	if runtime.GOOS != "windows" {
		name = "a*.nix"
	}
	path := filepath.Join(dir, name)
	write(t, path, "1")
	w := diskwatchtest.New(t)
	stamp := w.Track(path)
	w.Drain()
	if !w.Unchanged(stamp) {
		t.Fatal("a quiet file reads as changed")
	}
	diskwatchtest.AwaitChange(t, w, func() { write(t, path, "2") })
	if w.Unchanged(stamp) {
		t.Fatal("an edit to a tracked file with glob characters went unseen")
	}
}

func TestImmutablePathsAreNotWatched(t *testing.T) {
	dir := diskwatchtest.Dir(t)
	path := filepath.Join(dir, "a.nix")
	write(t, path, "1")
	w := diskwatchtest.New(t)
	w.TrustImmutable(func(p string) bool { return p == path })
	stamp := w.Track(path)
	write(t, path, "2")
	w.Drain()
	if !w.Unchanged(stamp) {
		t.Fatal("an immutable path should keep its stamp")
	}
}

func TestAPathThatAppearsIsSeenWhenItIsEdited(t *testing.T) {
	path := filepath.Join(diskwatchtest.Dir(t), "a.nix")
	w := diskwatchtest.New(t)
	w.Track(path)
	diskwatchtest.AwaitChange(t, w, func() { write(t, path, "1") })
	stamp := w.Track(path)
	diskwatchtest.AwaitChange(t, w, func() { write(t, path, "2") })
	if w.Unchanged(stamp) {
		t.Fatal("an edit to a file first tracked while it was missing went unseen")
	}
}

func TestARetargetedSymlinkIsFollowedAgain(t *testing.T) {
	root := diskwatchtest.Dir(t)
	link := filepath.Join(root, "link")
	targets := []string{filepath.Join(root, "one"), filepath.Join(root, "two")}
	for _, target := range targets {
		write(t, target, "1")
	}
	if err := os.Symlink(targets[0], link); err != nil {
		t.Fatal(err)
	}
	w := diskwatchtest.New(t)
	w.Track(link)
	diskwatchtest.AwaitChange(t, w, func() {
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(targets[1], link); err != nil {
			t.Fatal(err)
		}
	})
	stamp := w.Track(link)
	diskwatchtest.AwaitChange(t, w, func() { write(t, targets[1], "2") })
	if w.Unchanged(stamp) {
		t.Fatal("an edit behind a retargeted symlink went unseen")
	}
}

func TestMovingTheTargetOfALinkedDirectoryIsSeen(t *testing.T) {
	root := diskwatchtest.Dir(t)
	target := filepath.Join(root, "real", "dir")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(target, "a.nix"), "1")
	link := filepath.Join(root, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	w := diskwatchtest.New(t)
	stamp := w.Track(filepath.Join(link, "a.nix"))
	diskwatchtest.AwaitChange(t, w, func() {
		if err := os.Rename(filepath.Join(root, "real"), filepath.Join(root, "moved")); err != nil {
			t.Fatal(err)
		}
	})
	if w.Unchanged(stamp) {
		t.Fatal("moving a directory above the target of a symlink went unseen")
	}
}

func TestAListingBehindASymlinkSeesNewFiles(t *testing.T) {
	root := diskwatchtest.Dir(t)
	target := filepath.Join(root, "real")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	w := diskwatchtest.New(t)
	stamp := w.TrackDir(link)
	diskwatchtest.AwaitChange(t, w, func() { write(t, filepath.Join(target, "a.nix"), "1") })
	if w.Unchanged(stamp) {
		t.Fatal("a new file behind a symlinked directory went unseen by the listing")
	}
}

func TestAFileReplacedByADirectoryIsSeen(t *testing.T) {
	parent := filepath.Join(diskwatchtest.Dir(t), "pkg.nix")
	write(t, parent, "1")
	w := diskwatchtest.New(t)
	path := filepath.Join(parent, "default.nix")
	stamp := w.Track(path)
	diskwatchtest.AwaitChange(t, w, func() {
		if err := os.Remove(parent); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(parent, 0o755); err != nil {
			t.Fatal(err)
		}
	})
	if w.Unchanged(stamp) {
		t.Fatal("a directory taking the place of a file went unseen")
	}
	stamp = w.Track(path)
	diskwatchtest.AwaitChange(t, w, func() { write(t, path, "1") })
	if w.Unchanged(stamp) {
		t.Fatal("a file in the new directory went unseen")
	}
}
