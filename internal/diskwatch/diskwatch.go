package diskwatch

import (
	"errors"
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

const (
	settleFirstWait = 50 * time.Millisecond
	settleMaxWait   = 500 * time.Millisecond
	settleQuiet     = 25 * time.Millisecond
)

const flushLagsTheKernel = runtime.GOOS == "darwin"

type Stamp struct {
	generation uint64
	tracked    bool
}

type Watcher struct {
	listings   *fsd.Watcher
	contents   *fsd.Watcher
	immutable  func(path string) bool
	generation atomic.Uint64
	partial    atomic.Bool

	mu        sync.Mutex
	files     map[string]struct{}
	dirs      map[string]struct{}
	ancestors map[string]struct{}
	watched   map[string]struct{}
	literal   map[string]struct{}
	closed    bool
}

func New() (*Watcher, error) {
	listings, err := newSource(fsd.WithKinds(fsd.Create, fsd.Delete))
	if err != nil {
		return nil, err
	}
	contents, err := newSource()
	if err != nil {
		return nil, errors.Join(err, listings.Close())
	}
	return &Watcher{
		listings:  listings,
		contents:  contents,
		files:     map[string]struct{}{},
		dirs:      map[string]struct{}{},
		ancestors: map[string]struct{}{},
		watched:   map[string]struct{}{},
		literal:   map[string]struct{}{},
	}, nil
}

func (w *Watcher) TrustImmutable(immutable func(path string) bool) {
	if w != nil {
		w.immutable = immutable
	}
}

func newSource(opts ...fsd.Option) (*fsd.Watcher, error) {
	if !flushLagsTheKernel {
		opts = append(opts, fsd.WithFlushOnly())
	}
	return fsd.New(opts...)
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
	_ = w.listings.Close()
	_ = w.contents.Close()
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

type feeds struct {
	listingEvents, contentEvents <-chan fsd.Event
	listingErrs, contentErrs     <-chan error
}

func (f *feeds) open() bool {
	return f.listingEvents != nil || f.contentEvents != nil || f.listingErrs != nil || f.contentErrs != nil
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
	w.flush(w.listings)
	w.flush(w.contents)
	if flushLagsTheKernel {
		w.settle()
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

func (w *Watcher) settle() {
	f := &feeds{
		listingEvents: w.listings.Events(),
		contentEvents: w.contents.Events(),
		listingErrs:   w.listings.Errors(),
		contentErrs:   w.contents.Errors(),
	}
	start := time.Now()
	deadline := start.Add(settleMaxWait)
	quietUntil := start.Add(settleFirstWait)
	sawEvent := false
	timer := time.NewTimer(settleFirstWait)
	defer timer.Stop()
	for f.open() {
		until := deadline
		if !sawEvent || quietUntil.Before(until) {
			until = quietUntil
		}
		wait := time.Until(until)
		var timeout <-chan time.Time
		if wait > 0 {
			timer.Reset(wait)
			timeout = timer.C
		}
		if !w.receive(f, timeout) {
			return
		}
		sawEvent = true
		quietUntil = time.Now().Add(settleQuiet)
		if time.Now().After(deadline) {
			return
		}
	}
}

func (w *Watcher) receive(f *feeds, timeout <-chan time.Time) bool {
	if timeout == nil {
		select {
		case ev, ok := <-f.listingEvents:
			w.take(ev, ok, &f.listingEvents)
		case ev, ok := <-f.contentEvents:
			w.take(ev, ok, &f.contentEvents)
		case _, ok := <-f.listingErrs:
			w.fail(ok, &f.listingErrs)
		case _, ok := <-f.contentErrs:
			w.fail(ok, &f.contentErrs)
		default:
			return false
		}
		return true
	}
	select {
	case ev, ok := <-f.listingEvents:
		w.take(ev, ok, &f.listingEvents)
	case ev, ok := <-f.contentEvents:
		w.take(ev, ok, &f.contentEvents)
	case _, ok := <-f.listingErrs:
		w.fail(ok, &f.listingErrs)
	case _, ok := <-f.contentErrs:
		w.fail(ok, &f.contentErrs)
	case <-timeout:
		return false
	}
	return true
}

func (w *Watcher) take(ev fsd.Event, ok bool, ch *<-chan fsd.Event) {
	if !ok {
		*ch = nil
		return
	}
	w.handle(ev)
}

func (w *Watcher) fail(ok bool, ch *<-chan error) {
	if !ok {
		*ch = nil
		return
	}
	w.invalidate()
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
	if !w.watchAncestorsLocked(path) || !w.watchFileLocked(path) {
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
	if err := w.listings.Add(patterns...); err != nil {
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
