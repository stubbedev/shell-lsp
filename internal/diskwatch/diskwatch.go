package diskwatch

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/stubbedev/fsd"
)

const drainQuiet = 500 * time.Microsecond

func drainTimings() (firstWait, maxWait time.Duration) {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		return 250 * time.Millisecond, time.Second
	}
	return 2 * time.Millisecond, 10 * time.Millisecond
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
	patterns  map[string]struct{}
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
		patterns:  map[string]struct{}{},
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
	firstWait, maxWait := drainTimings()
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
					quietUntil = time.Now().Add(drainQuiet)
				}
				if time.Now().After(deadline) {
					return
				}
				continue
			case err, ok := <-errs:
				if !ok {
					errs = nil
				} else {
					w.handleError(err)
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
			quietUntil = time.Now().Add(drainQuiet)
		case err, ok := <-errs:
			timer.Stop()
			if !ok {
				errs = nil
				continue
			}
			w.handleError(err)
			sawEvent = true
		case <-timer.C:
			return
		}
	}
}

func (w *Watcher) handle(ev fsd.Event) {
	path := filepath.Clean(ev.Path)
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

func (w *Watcher) handleError(error) {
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
	if w.closed {
		w.partial.Store(true)
		return Stamp{}
	}
	if !w.trackLocked(path) {
		w.partial.Store(true)
		return Stamp{}
	}
	return stamp
}

func (w *Watcher) TrackDir(dir string) Stamp {
	if w == nil {
		return Stamp{}
	}
	stamp := Stamp{generation: w.generation.Load(), tracked: true}
	dir, ok := absClean(dir)
	if !ok {
		w.partial.Store(true)
		return Stamp{}
	}
	if w.immutable != nil && w.immutable(dir) {
		return stamp
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		w.partial.Store(true)
		return Stamp{}
	}
	if !w.trackDirLocked(dir) {
		w.partial.Store(true)
		return Stamp{}
	}
	return stamp
}

func (w *Watcher) trackLocked(path string) bool {
	if !w.ensureAncestorPatternsLocked(path) {
		return false
	}
	w.files[path] = struct{}{}
	w.addAncestorsLocked(path)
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
	return w.trackLocked(target)
}

func (w *Watcher) trackDirLocked(dir string) bool {
	if !w.ensureAncestorPatternsLocked(dir) {
		return false
	}
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		if !w.ensurePatternsLocked(dirPattern(dir)) {
			return false
		}
	}
	w.dirs[dir] = struct{}{}
	w.addAncestorsLocked(dir)
	info, err := os.Lstat(dir)
	if err != nil || info.Mode()&fs.ModeSymlink == 0 {
		return true
	}
	target, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	target, ok := absClean(target)
	if !ok {
		return false
	}
	if target == dir || w.immutable != nil && w.immutable(target) {
		return true
	}
	return w.trackDirLocked(target)
}

func (w *Watcher) addAncestorsLocked(path string) {
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		w.ancestors[dir] = struct{}{}
		parent := filepath.Dir(dir)
		if parent == dir {
			return
		}
	}
}

func (w *Watcher) ensureAncestorPatternsLocked(path string) bool {
	var dirs []string
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		parent := filepath.Dir(dir)
		if parent != dir {
			if info, err := os.Stat(dir); err == nil && info.IsDir() {
				dirs = append(dirs, dir)
			}
		}
		if parent == dir {
			break
		}
	}
	patterns := make([]string, 0, len(dirs))
	for _, dir := range slices.Backward(dirs) {
		patterns = append(patterns, dirPattern(dir))
	}
	return w.ensurePatternsLocked(patterns...)
}

func (w *Watcher) ensurePatternsLocked(patterns ...string) bool {
	var added []string
	for _, pattern := range patterns {
		if _, ok := w.patterns[pattern]; ok {
			continue
		}
		w.patterns[pattern] = struct{}{}
		added = append(added, pattern)
	}
	if len(added) == 0 {
		return true
	}
	if err := w.source.Add(added...); err != nil {
		for _, pattern := range added {
			delete(w.patterns, pattern)
		}
		return false
	}
	return true
}

func dirPattern(dir string) string {
	slashed := strings.TrimSuffix(filepath.ToSlash(dir), "/")
	return escapePattern(slashed) + "/*"
}

func escapePattern(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case '\\', '*', '?', '[', ']', '{', '}':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func absClean(path string) (string, bool) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", false
	}
	return filepath.Clean(abs), true
}
