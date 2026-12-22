package diskwatch

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/stubbedev/fsd"

	"github.com/stubbedev/shell-lsp/internal/platform"
)

const handlesPinAncestors = runtime.GOOS == "windows"

type Stamp struct {
	generation uint64
	tracked    bool
}

type ancestor struct {
	generation uint64
	present    bool
}

type Watcher struct {
	listings   *fsd.Watcher
	contents   *fsd.Watcher
	immutable  func(path string) bool
	generation atomic.Uint64
	partial    atomic.Bool

	mu        sync.Mutex
	files     map[string]uint64
	dirs      map[string]uint64
	ancestors map[string]ancestor
	watched   map[string]struct{}
	literal   map[string]struct{}
	closed    bool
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
		watched:   map[string]struct{}{},
		literal:   map[string]struct{}{},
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
	for _, source := range w.sources() {
		_ = source.Close()
	}
}

func (w *Watcher) Unchanged(s Stamp) bool {
	return w != nil && s.tracked && s.generation == w.generation.Load()
}

func (w *Watcher) Current() Stamp {
	if w == nil || w.partial.Load() {
		return Stamp{}
	}
	return Stamp{generation: w.generation.Load(), tracked: true}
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

type trackFunc func(path string, generation uint64) bool

func (w *Watcher) track(path string, tracked map[string]uint64, trackLocked trackFunc) Stamp {
	stamp := Stamp{generation: w.generation.Load(), tracked: true}
	path, ok := absClean(path)
	if !ok {
		w.partial.Store(true)
		return Stamp{}
	}
	if w.immutable != nil && w.immutable(path) {
		return stamp
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.closed {
		if at, known := tracked[key(path)]; known && at == stamp.generation || trackLocked(path, stamp.generation) {
			return stamp
		}
	}
	w.partial.Store(true)
	return Stamp{}
}

func (w *Watcher) trackLocked(path string, generation uint64) bool {
	parent := filepath.Dir(path)
	present, ok := w.ancestorLocked(parent, generation)
	if !ok {
		return false
	}
	if present && !w.trackPresentLocked(path, parent, generation) {
		return false
	}
	w.files[key(path)] = generation
	return true
}

func (w *Watcher) trackPresentLocked(path, parent string, generation uint64) bool {
	info, err := os.Lstat(path)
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
	return w.immutable != nil && w.immutable(target) || w.trackLocked(target, generation)
}

func (w *Watcher) trackDirLocked(dir string, generation uint64) bool {
	present, ok := w.ancestorLocked(dir, generation)
	if !ok || present && !w.watchDirLocked(dir) {
		return false
	}
	w.dirs[key(dir)] = generation
	return true
}

func (w *Watcher) ancestorLocked(dir string, generation uint64) (present, ok bool) {
	k := key(dir)
	if known, seen := w.ancestors[k]; seen && known.generation == generation {
		return known.present, true
	}
	parent := filepath.Dir(dir)
	present = true
	if parent != dir {
		if present, ok = w.ancestorLocked(parent, generation); !ok {
			return false, false
		}
		if present {
			if present, ok = w.enterLocked(dir, generation); !ok {
				return false, false
			}
		}
	}
	w.ancestors[k] = ancestor{generation: generation, present: present}
	return present, true
}

func (w *Watcher) enterLocked(dir string, generation uint64) (present, ok bool) {
	info, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return false, true
	}
	if err != nil {
		return false, false
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		target, err := filepath.EvalSymlinks(dir)
		if errors.Is(err, fs.ErrNotExist) {
			return false, true
		}
		if err != nil {
			return false, false
		}
		if w.immutable == nil || !w.immutable(target) {
			if present, ok := w.ancestorLocked(target, generation); !ok || !present {
				return false, ok
			}
		}
	} else if !info.IsDir() {
		return false, true
	}
	return true, w.watchDirLocked(dir)
}

func (w *Watcher) watchDirLocked(dir string) bool {
	k := key(dir)
	if _, ok := w.watched[k]; ok {
		return true
	}
	if err := w.listings.Add(fsd.Literal(dir) + "/*"); err != nil {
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
