package diskwatch

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/stubbedev/fsd"

	"github.com/stubbedev/shell-lsp/internal/platform"
)

const drainQuiet = 500 * time.Microsecond

func drainTimings() (firstWait, maxWait, quiet time.Duration) {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		return 50 * time.Millisecond, 500 * time.Millisecond, 25 * time.Millisecond
	}
	return 2 * time.Millisecond, 10 * time.Millisecond, drainQuiet
}

type Stamp struct {
	generation uint64
	tracked    bool
}

type Watcher struct {
	source     *fsd.Watcher
	immutable  func(path string) bool
	generation atomic.Uint64
	partial    atomic.Bool

	mu        sync.Mutex
	files     map[string]struct{}
	dirs      map[string]struct{}
	ancestors map[string]struct{}
	watched   map[string]struct{}
	closed    bool
}

func New() (*Watcher, error) {
	source, err := fsd.New()
	if err != nil {
		return nil, err
	}
	return &Watcher{
		source:    source,
		files:     map[string]struct{}{},
		dirs:      map[string]struct{}{},
		ancestors: map[string]struct{}{},
		watched:   map[string]struct{}{},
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
	_ = w.source.Close()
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
	events := w.source.Events()
	errs := w.source.Errors()
	firstWait, maxWait, quiet := drainTimings()
	start := time.Now()
	deadline := start.Add(maxWait)
	quietUntil := start.Add(firstWait)
	sawEvent := false
	for {
		for {
			select {
			case ev, ok := <-events:
				if !ok {
					events = nil
				} else {
					w.handle(ev)
					sawEvent = true
					quietUntil = time.Now().Add(quiet)
				}
				if time.Now().After(deadline) {
					return
				}
				continue
			case _, ok := <-errs:
				if !ok {
					errs = nil
				} else {
					w.invalidate()
					sawEvent = true
				}
				if time.Now().After(deadline) {
					return
				}
				continue
			default:
			}
			break
		}
		if events == nil && errs == nil {
			return
		}
		until := deadline
		if !sawEvent || quietUntil.Before(until) {
			until = quietUntil
		}
		now := time.Now()
		if !now.Before(until) {
			return
		}
		timer := time.NewTimer(until.Sub(now))
		select {
		case ev, ok := <-events:
			timer.Stop()
			if !ok {
				events = nil
				continue
			}
			w.handle(ev)
			sawEvent = true
			quietUntil = time.Now().Add(quiet)
		case _, ok := <-errs:
			timer.Stop()
			if !ok {
				errs = nil
				continue
			}
			w.invalidate()
			sawEvent = true
		case <-timer.C:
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
	return w.track(path, (*Watcher).trackLocked)
}

func (w *Watcher) TrackDir(dir string) Stamp {
	return w.track(dir, (*Watcher).trackDirLocked)
}

func (w *Watcher) track(path string, trackLocked func(*Watcher, string) bool) Stamp {
	if w == nil {
		return Stamp{}
	}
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
	if w.closed || !trackLocked(w, path) {
		w.partial.Store(true)
		return Stamp{}
	}
	return stamp
}

func (w *Watcher) trackLocked(path string) bool {
	if !w.watchAncestorsLocked(path) {
		return false
	}
	w.files[key(path)] = struct{}{}
	w.addAncestorsLocked(path)
	return w.followLocked(path, (*Watcher).trackLocked)
}

func (w *Watcher) trackDirLocked(dir string) bool {
	if !w.watchAncestorsLocked(dir) || !w.watchDirLocked(dir) {
		return false
	}
	w.dirs[key(dir)] = struct{}{}
	w.addAncestorsLocked(dir)
	return w.followLocked(dir, (*Watcher).trackDirLocked)
}

func (w *Watcher) followLocked(path string, trackLocked func(*Watcher, string) bool) bool {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&fs.ModeSymlink == 0 {
		return true
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	target, ok := absClean(target)
	if !ok {
		return false
	}
	if target == path || w.immutable != nil && w.immutable(target) {
		return true
	}
	return trackLocked(w, target)
}

func (w *Watcher) addAncestorsLocked(path string) {
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		k := key(dir)
		if _, known := w.ancestors[k]; known {
			return
		}
		w.ancestors[k] = struct{}{}
		if filepath.Dir(dir) == dir {
			return
		}
	}
}

func (w *Watcher) watchAncestorsLocked(path string) bool {
	var chain []string
	for dir := filepath.Dir(path); filepath.Dir(dir) != dir; dir = filepath.Dir(dir) {
		if _, ok := w.watched[key(dir)]; ok {
			break
		}
		chain = append(chain, dir)
	}
	if len(chain) == 0 {
		return true
	}
	patterns := make([]string, len(chain))
	for i, dir := range slices.Backward(chain) {
		patterns[len(chain)-1-i] = fsd.Literal(dir) + "/*"
	}
	if err := w.source.Add(patterns...); err != nil {
		return false
	}
	for _, dir := range chain {
		w.watched[key(dir)] = struct{}{}
	}
	return true
}

func (w *Watcher) watchDirLocked(dir string) bool {
	k := key(dir)
	if _, ok := w.watched[k]; ok {
		return true
	}
	if err := w.source.Add(fsd.Literal(dir) + "/*"); err != nil {
		return false
	}
	w.watched[k] = struct{}{}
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
