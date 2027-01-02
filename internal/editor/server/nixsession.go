package server

import (
	"context"
	"sync"

	"github.com/stubbedev/shell-lsp/internal/host/nix"
	"github.com/stubbedev/shell-lsp/internal/host/nix/nixeval"
)

type nixSession struct {
	client     nixEvaluator
	closing    chan struct{}
	watchers   sync.WaitGroup
	classLinks sync.Mutex

	mu      sync.Mutex
	closed  bool
	warmed  map[string]bool
	warming map[string]bool
	watched map[<-chan struct{}]bool
	classes map[string]*nixClassLookup
}

type nixClassLookup struct {
	stamp   string
	done    chan struct{}
	cancel  context.CancelFunc
	found   bool
	classes []nix.OptionClass
	earlier []nix.OptionClass
}

func (n *nixSession) close() {
	n.mu.Lock()
	n.closed = true
	for _, lookup := range n.classes {
		lookup.cancel()
	}
	n.mu.Unlock()
	close(n.closing)
	n.client.Close()
	n.watchers.Wait()
}

func (n *nixSession) classLookup(uri, stamp string, find func(context.Context) []nix.OptionClass) *nixClassLookup {
	n.mu.Lock()
	defer n.mu.Unlock()
	previous, held := n.classes[uri]
	if held && previous.stamp == stamp {
		return previous
	}
	ctx, cancel := context.WithCancel(context.Background())
	lookup := &nixClassLookup{stamp: stamp, done: make(chan struct{}), cancel: cancel}
	if held {
		previous.cancel()
		lookup.earlier = previous.settled()
	}
	if n.closed {
		cancel()
		close(lookup.done)
		return lookup
	}
	n.classes[uri] = lookup
	n.watchers.Go(func() {
		defer cancel()
		defer close(lookup.done)
		n.classLinks.Lock()
		defer n.classLinks.Unlock()
		if ctx.Err() != nil {
			return
		}
		classes := find(ctx)
		if ctx.Err() == nil {
			lookup.classes, lookup.found = classes, true
		}
	})
	return lookup
}

func (l *nixClassLookup) settled() []nix.OptionClass {
	select {
	case <-l.done:
		if l.found {
			return l.classes
		}
	default:
	}
	return l.earlier
}

func (n *nixSession) forgetClasses(uri string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if lookup, held := n.classes[uri]; held {
		lookup.cancel()
		delete(n.classes, uri)
	}
}

func (n *nixSession) watch(refresh *nixeval.Refresh, finished func(error)) {
	done := refresh.Done()
	select {
	case <-done:
		finished(refresh.Err())
		return
	default:
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed || n.watched[done] {
		return
	}
	n.watched[done] = true
	n.watchers.Go(func() {
		select {
		case <-done:
			finished(refresh.Err())
		case <-n.closing:
		}
		n.mu.Lock()
		defer n.mu.Unlock()
		delete(n.watched, done)
	})
}

func (n *nixSession) claimWarm(dir string, force bool) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.closed || n.warming[dir] || (!force && n.warmed[dir]) {
		return false
	}
	n.warming[dir], n.warmed[dir] = true, true
	return true
}

func (n *nixSession) warmFinished(dir string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	delete(n.warming, dir)
}

func pendingRefresh(refresh *nixeval.Refresh) bool {
	select {
	case <-refresh.Done():
		return false
	default:
		return true
	}
}
