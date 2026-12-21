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

	"github.com/stubbedev/shell-lsp/internal/platform"
)

const drainQuiet = 500 * time.Microsecond

func drainQuietWindow() time.Duration {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		return 25 * time.Millisecond
	}
	return drainQuiet
}

func drainTimings() (firstWait, maxWait time.Duration) {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		return 50 * time.Millisecond, 500 * time.Millisecond
	}
	return 2 * time.Millisecond, 10 * time.Millisecond
}

type Stamp struct {
	generation uint64
	tracked    bool
}

type fileState struct {
	exists  bool
	modTime time.Time
	size    int64
}

func readFileState(path string) fileState {
	info, err := os.Lstat(path)
	if err != nil {
		return fileState{}
	}
	return fileState{exists: true, modTime: info.ModTime(), size: info.Size()}
}

func (s fileState) same(other fileState) bool {
	return s.exists == other.exists && s.size == other.size && s.modTime.Equal(other.modTime)
}

type dirState struct {
	exists  bool
	modTime time.Time
}

func readDirState(path string) dirState {
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return dirState{}
	}
	return dirState{exists: true, modTime: info.ModTime()}
}

func (s dirState) same(other dirState) bool {
	return s.exists == other.exists && s.modTime.Equal(other.modTime)
}

type Watcher struct {
	source     *fsd.Watcher
	immutable  func(path string) bool
	generation atomic.Uint64
	partial    atomic.Bool

	mu        sync.Mutex
	files     map[string]fileState
	dirs      map[string]dirState
	ancestors map[string]struct{}
	treeDirs  map[string]struct{}
	patterns  map[string]struct{}
	closed    bool
}

func New() (*Watcher, error) {
	source, err := fsd.New(fsd.WithBuffer(16))
	if err != nil {
		return nil, err
	}
	return &Watcher{
		source:    source,
		files:     map[string]fileState{},
		dirs:      map[string]dirState{},
		ancestors: map[string]struct{}{},
		treeDirs:  map[string]struct{}{},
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
	quiet := drainQuietWindow()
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
			quietUntil = time.Now().Add(quiet)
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
	if normalized, ok := normalize(path); ok {
		path = normalized
	}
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
	if state, tracked := w.files[path]; tracked {
		if current := readFileState(path); current.same(state) {
			return false
		} else {
			w.files[path] = current
			return true
		}
	}
	if kind == fsd.Modify {
		return false
	}
	if state, listed := w.dirs[path]; listed {
		if current := readDirState(path); current.same(state) {
			return false
		} else {
			w.dirs[path] = current
			return true
		}
	}
	if _, ancestor := w.ancestors[path]; ancestor {
		return true
	}
	parent := filepath.Dir(path)
	if state, parentListed := w.dirs[parent]; parentListed {
		if current := readDirState(parent); current.same(state) {
			return false
		} else {
			w.dirs[parent] = current
			return true
		}
	}
	return false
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
	raw, ok := absClean(path)
	if !ok {
		w.partial.Store(true)
		return Stamp{}
	}
	if w.immutable != nil && w.immutable(raw) {
		return stamp
	}
	path, ok = normalize(raw)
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
	raw, ok := absClean(dir)
	if !ok {
		w.partial.Store(true)
		return Stamp{}
	}
	if w.immutable != nil && w.immutable(raw) {
		return stamp
	}
	dir, ok = normalize(raw)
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
	w.files[path] = readFileState(path)
	w.addAncestorsLocked(path)
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&fs.ModeSymlink == 0 {
		return true
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	target, ok := normalize(target)
	if !ok {
		return false
	}
	if target == path || w.immutable != nil && w.immutable(target) {
		return true
	}
	return w.trackLocked(target)
}

func (w *Watcher) trackDirLocked(dir string) bool {
	if !w.coveredByTreeLocked(dir) {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			if !w.ensurePatternsLocked(treePattern(dir)) {
				return false
			}
			w.treeDirs[dir] = struct{}{}
		} else if !w.ensureAncestorPatternsLocked(dir) {
			return false
		}
	}
	w.dirs[dir] = readDirState(dir)
	w.addAncestorsLocked(dir)
	info, err := os.Lstat(dir)
	if err != nil || info.Mode()&fs.ModeSymlink == 0 {
		return true
	}
	target, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	target, ok := normalize(target)
	if !ok {
		return false
	}
	if target == dir || w.immutable != nil && w.immutable(target) {
		return true
	}
	return w.trackDirLocked(target)
}

func (w *Watcher) coveredByTreeLocked(path string) bool {
	for dir := path; ; dir = filepath.Dir(dir) {
		if _, ok := w.treeDirs[dir]; ok {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
	}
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
	if w.coveredByTreeLocked(path) {
		return true
	}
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
		if w.coveredByTreeLocked(dir) {
			continue
		}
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
	return escapedDir(dir) + "/*"
}

func treePattern(dir string) string {
	return escapedDir(dir) + "/**"
}

func escapedDir(dir string) string {
	slashed := strings.TrimSuffix(filepath.ToSlash(dir), "/")
	return escapePattern(slashed)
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

var resolvedDirs sync.Map

func normalize(path string) (string, bool) {
	abs, ok := absClean(path)
	if !ok {
		return "", false
	}
	if runtime.GOOS != "windows" {
		return abs, true
	}
	parent := filepath.Dir(abs)
	if cached, ok := resolvedDirs.Load(parent); ok {
		if resolved, ok := cached.(string); ok {
			return platform.Native.Fold(filepath.Join(resolved, filepath.Base(abs))), true
		}
	}
	if resolved := resolveDir(parent); resolved != "" {
		resolvedDirs.Store(parent, resolved)
		abs = filepath.Join(resolved, filepath.Base(abs))
	}
	return platform.Native.Fold(abs), true
}

func resolveDir(dir string) string {
	var suffix []string
	for cur := dir; ; {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			for _, part := range slices.Backward(suffix) {
				resolved = filepath.Join(resolved, part)
			}
			return resolved
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		suffix = append(suffix, filepath.Base(cur))
		cur = parent
	}
}
