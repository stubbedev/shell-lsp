package diskwatch

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/stubbedev/fsd"

	"github.com/stubbedev/shell-lsp/internal/files/platform"
)

const handlesPinAncestors = runtime.GOOS == "windows"

// retryInterval outlasts the second for which the caches keep what they read
// without asking, so that nothing read before a path was watched is trusted.
const (
	retryInterval    = 2 * time.Second
	maxFailedRetries = 16
)

type Stamp struct {
	generation uint64
	tracked    bool
}

type ancestor struct {
	generation uint64
	real       string
	present    bool
}

type Watcher struct {
	listings   *fsd.Watcher
	contents   *fsd.Watcher
	immutable  func(path string) bool
	now        func() time.Time
	generation atomic.Uint64
	partial    atomic.Bool

	mu        sync.Mutex
	files     map[string]uint64
	dirs      map[string]uint64
	ancestors map[string]ancestor
	entered   map[string]uint64
	watched   map[string]struct{}
	literal   map[string]struct{}
	failed    map[string]failedPath
	retried   time.Time
	recovered time.Time
	closed    bool
}

type failedPath struct {
	path  string
	track trackFunc
}

func New() (*Watcher, error) {
	contents, err := fsd.New(fsd.WithFlushOnly())
	if err != nil {
		return nil, err
	}
	listings := contents
	if !handlesPinAncestors {
		listings, err = fsd.New(fsd.WithFlushOnly(), fsd.WithKinds(fsd.Create, fsd.Delete))
		if err != nil {
			return nil, errors.Join(err, contents.Close())
		}
	}
	return &Watcher{
		listings:  listings,
		contents:  contents,
		files:     map[string]uint64{},
		dirs:      map[string]uint64{},
		ancestors: map[string]ancestor{},
		entered:   map[string]uint64{},
		watched:   map[string]struct{}{},
		literal:   map[string]struct{}{},
		failed:    map[string]failedPath{},
		now:       time.Now,
	}, nil
}

func (w *Watcher) TrustImmutable(immutable func(path string) bool) {
	if w != nil {
		w.immutable = immutable
	}
}

func (w *Watcher) Close() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	w.closed = true
	w.partial.Store(true)
	for _, source := range w.sources() {
		_ = source.Close()
	}
}

func (w *Watcher) Unchanged(s Stamp) bool {
	return w != nil && s.tracked && s.generation == w.generation.Load()
}

// Fresh reports whether what was read at the stamp, that long ago, still
// stands: the events tell for a tracked path, the time for any other.
func (w *Watcher) Fresh(s Stamp, age, recheck time.Duration) bool {
	if w != nil && s.tracked {
		return w.Unchanged(s)
	}
	return age < recheck
}

func (w *Watcher) Current() Stamp {
	if w == nil || w.partial.Load() {
		return Stamp{}
	}
	return Stamp{generation: w.generation.Load(), tracked: true}
}

func (w *Watcher) Generation() uint64 {
	if w == nil {
		return 0
	}
	return w.generation.Load()
}

func (s Stamp) And(other Stamp) Stamp {
	if !s.tracked || !other.tracked {
		return Stamp{}
	}
	return Stamp{generation: min(s.generation, other.generation), tracked: true}
}

func (w *Watcher) sources() []*fsd.Watcher {
	if w.listings == w.contents {
		return []*fsd.Watcher{w.contents}
	}
	return []*fsd.Watcher{w.listings, w.contents}
}

func (w *Watcher) Drain() {
	if w == nil {
		return
	}
	w.mu.Lock()
	closed := w.closed
	w.mu.Unlock()
	if closed {
		return
	}
	for _, source := range w.sources() {
		w.flush(source)
	}
	if w.partial.Load() {
		w.retryFailed()
	}
}

func (w *Watcher) retryFailed() {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.now()
	if w.closed || now.Sub(w.retried) < retryInterval {
		return
	}
	w.retried = now
	if len(w.failed) == 0 {
		w.partial.Store(now.Sub(w.recovered) < retryInterval)
		return
	}
	failures := 0
	for at, failed := range w.failed {
		if failed.track(failed.path, w.generation.Load()) {
			w.recoverLocked(at, now)
			continue
		}
		if failures++; failures == maxFailedRetries {
			return
		}
	}
}

func (w *Watcher) recoverLocked(at string, now time.Time) {
	if _, failed := w.failed[at]; failed {
		delete(w.failed, at)
		w.recovered = now
	}
}

func (w *Watcher) flush(source *fsd.Watcher) {
	if err := source.Flush(w.handle); err != nil {
		w.invalidate()
		return
	}
	for {
		select {
		case _, ok := <-source.Errors():
			if !ok {
				return
			}
			w.invalidate()
		default:
			return
		}
	}
}

func (w *Watcher) handle(ev fsd.Event) {
	path := key(ev.Path)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	if w.bumpsLocked(path, ev.Kind) {
		w.generation.Add(1)
	}
}

func (w *Watcher) bumpsLocked(path string, kind fsd.EventKind) bool {
	if _, tracked := w.files[path]; tracked {
		return true
	}
	if kind == fsd.Modify {
		return false
	}
	if _, listed := w.dirs[path]; listed {
		return true
	}
	if _, ancestor := w.ancestors[path]; ancestor {
		return true
	}
	_, parentListed := w.dirs[filepath.Dir(path)]
	return parentListed
}

func (w *Watcher) invalidate() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	w.generation.Add(1)
}

func (w *Watcher) Track(path string) Stamp {
	if w == nil {
		return Stamp{}
	}
	return w.track(path, w.files, w.trackLocked)
}

func (w *Watcher) TrackDir(dir string) Stamp {
	if w == nil {
		return Stamp{}
	}
	return w.track(dir, w.dirs, w.trackDirLocked)
}

func (w *Watcher) EnterListed(listed Stamp, dir string, subdirs []string) {
	dir, ok := absClean(dir)
	if len(subdirs) == 0 || !ok || !w.Unchanged(listed) {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if last, seen := w.entered[key(dir)]; seen && last == listed.generation {
		return
	}
	at, known := w.ancestors[key(dir)]
	if w.closed || !known || !at.present || at.generation != listed.generation {
		return
	}
	entered := make([]string, 0, len(subdirs))
	patterns := make([]string, 0, len(subdirs))
	for _, name := range subdirs {
		real := filepath.Join(at.real, name)
		if w.trusted(real) {
			continue
		}
		entered = append(entered, name)
		if _, ok := w.watched[key(real)]; !ok {
			patterns = append(patterns, childrenOf(real))
		}
	}
	if err := w.listings.Add(patterns...); err != nil {
		return
	}
	for _, name := range entered {
		real := filepath.Join(at.real, name)
		present := ancestor{generation: listed.generation, real: real, present: true}
		w.watched[key(real)] = struct{}{}
		w.ancestors[key(real)] = present
		w.ancestors[key(filepath.Join(dir, name))] = present
	}
	w.entered[key(dir)] = listed.generation
}

type trackFunc func(path string, generation uint64) bool

func (w *Watcher) track(path string, tracked map[string]uint64, trackLocked trackFunc) Stamp {
	stamp := Stamp{generation: w.generation.Load(), tracked: true}
	path, ok := absClean(path)
	if ok && w.trusted(path) {
		return stamp
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return Stamp{}
	}
	at := key(path)
	if ok {
		if last, known := tracked[at]; known && last == stamp.generation {
			return stamp
		}
		if trackLocked(path, stamp.generation) {
			w.recoverLocked(at, w.now())
			return stamp
		}
	}
	if !ok {
		trackLocked = untrackable
	}
	w.failed[at] = failedPath{path: path, track: trackLocked}
	w.partial.Store(true)
	return Stamp{}
}

func untrackable(string, uint64) bool { return false }

func (w *Watcher) trackLocked(path string, generation uint64) bool {
	parent, ok := w.ancestorLocked(filepath.Dir(path), generation)
	if !ok {
		return false
	}
	real := filepath.Join(parent.real, filepath.Base(path))
	if parent.present && !w.trusted(real) && !w.trackPresentLocked(real, parent.real, generation) {
		return false
	}
	w.files[key(real)] = generation
	w.files[key(path)] = generation
	return true
}

func (w *Watcher) trackPresentLocked(path, parent string, generation uint64) bool {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrPermission) {
		return true
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	holdsContents := err == nil && !info.IsDir()
	_, listed := w.watched[key(parent)]
	if (holdsContents || !listed) && !w.watchFileLocked(path) {
		return false
	}
	return !holdsContents || info.Mode()&fs.ModeSymlink == 0 || w.followLocked(path, generation)
}

func (w *Watcher) followLocked(link string, generation uint64) bool {
	target, err := filepath.EvalSymlinks(link)
	if err != nil {
		return false
	}
	return w.trusted(target) || w.trackLocked(target, generation)
}

func (w *Watcher) trackDirLocked(dir string, generation uint64) bool {
	at, ok := w.ancestorLocked(dir, generation)
	if !ok || at.present && !w.trusted(at.real) && !w.watchDirLocked(at.real) && !sealed(at.real) {
		return false
	}
	w.dirs[key(at.real)] = generation
	w.dirs[key(dir)] = generation
	return true
}

func (w *Watcher) trusted(path string) bool {
	return w.immutable != nil && w.immutable(path)
}

func (w *Watcher) ancestorLocked(dir string, generation uint64) (ancestor, bool) {
	if known, seen := w.ancestors[key(dir)]; seen && known.generation == generation {
		return known, true
	}
	at := ancestor{generation: generation, real: dir, present: true}
	if parent := filepath.Dir(dir); parent != dir {
		above, ok := w.ancestorLocked(parent, generation)
		if !ok {
			return ancestor{}, false
		}
		entry := filepath.Join(above.real, filepath.Base(dir))
		at.real, at.present = entry, above.present
		if above.present && !w.trusted(entry) {
			if at, ok = w.enterLocked(entry, generation); !ok {
				return ancestor{}, false
			}
		}
		w.ancestors[key(entry)] = at
	}
	w.ancestors[key(dir)] = at
	return at, true
}

func (w *Watcher) enterLocked(dir string, generation uint64) (ancestor, bool) {
	absent := ancestor{generation: generation, real: dir}
	info, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) {
		return absent, true
	}
	if err != nil {
		return ancestor{}, false
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		target, err := filepath.EvalSymlinks(dir)
		if errors.Is(err, fs.ErrNotExist) {
			return absent, true
		}
		if err != nil {
			return ancestor{}, false
		}
		if w.trusted(target) {
			return ancestor{generation: generation, real: target, present: true}, true
		}
		return w.ancestorLocked(target, generation)
	}
	if !info.IsDir() {
		return absent, true
	}
	return ancestor{generation: generation, real: dir, present: true}, w.watchDirLocked(dir) || sealed(dir)
}

func sealed(dir string) bool {
	_, err := os.Lstat(dir + string(filepath.Separator) + ".")
	return errors.Is(err, fs.ErrPermission)
}

func (w *Watcher) watchDirLocked(dir string) bool {
	k := key(dir)
	if _, ok := w.watched[k]; ok {
		return true
	}
	if err := w.listings.Add(childrenOf(dir)); err != nil {
		return false
	}
	w.watched[k] = struct{}{}
	return true
}

func (w *Watcher) watchFileLocked(path string) bool {
	k := key(path)
	if _, ok := w.literal[k]; ok {
		return true
	}
	if err := w.contents.Add(fsd.Literal(path)); err != nil {
		return false
	}
	w.literal[k] = struct{}{}
	return true
}

func childrenOf(dir string) string {
	return fsd.Literal(dir) + "/*"
}

func absClean(path string) (string, bool) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", false
	}
	return filepath.Clean(abs), true
}

func key(path string) string {
	return platform.Native.Fold(path)
}
