package server

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/stubbedev/shell-lsp/internal/document/docstore"
	"github.com/stubbedev/shell-lsp/internal/host"
	"github.com/stubbedev/shell-lsp/internal/project/hostnav"
)

type nixStrings struct {
	quiet   time.Duration
	proving sync.Mutex

	mu        sync.Mutex
	stopped   bool
	scheduler *pushScheduler
	opened    *pushScheduler
	proofs    map[string]hostnav.Proof
	revision  uint64
}

func (n *nixStrings) of(uri string) (hostnav.Proof, uint64, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	proof, held := n.proofs[uri]
	return proof, n.revision, held
}

func (n *nixStrings) forget(uri string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	delete(n.proofs, uri)
}

func (n *nixStrings) publish(proofs map[string]hostnav.Proof, open func(uri string) bool) bool {
	next := make(map[string]hostnav.Proof, len(proofs))
	for uri, proof := range proofs {
		if len(proof.Strings) > 0 && open(uri) {
			next[uri] = proof
		}
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	changed := len(next) != len(n.proofs)
	for uri, proof := range next {
		held, had := n.proofs[uri]
		changed = changed || !had || !slices.Equal(held.On(proof.Doc), proof.Strings)
	}
	n.proofs = next
	if changed {
		n.revision++
	}
	return changed
}

func (n *nixStrings) stop() {
	n.mu.Lock()
	n.stopped = true
	scheduler, opened := n.scheduler, n.opened
	n.mu.Unlock()
	if scheduler != nil {
		scheduler.close()
	}
	if opened != nil {
		opened.close()
	}
}

func (s *Server) nixDocumentsChanged(uris []string) {
	view := s.docs.View()
	if slices.ContainsFunc(uris, func(uri string) bool {
		doc, open := view.Document(uri)
		if !open {
			return false
		}
		language, known := host.Of(doc.URI, doc.Language)
		return known && language == host.Nix
	}) {
		s.scheduleNixStrings()
	}
}

func (s *Server) scheduleNixStrings() {
	n := &s.nixEval.strings
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.stopped {
		return
	}
	if n.scheduler == nil {
		n.scheduler = newPushScheduler(cmp.Or(n.quiet, nixStringsQuiet), s.proveNixStrings)
	}
	n.scheduler.schedule(nixStringsJob)
}

func (s *Server) scheduleNixProjects() {
	n := &s.nixEval.strings
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.stopped {
		return
	}
	if n.opened == nil {
		n.opened = newPushScheduler(cmp.Or(n.quiet, nixOpenedQuiet), s.wantNixProjects)
	}
	n.opened.schedule(nixStringsJob)
}

func (s *Server) proveNixStrings(ctx context.Context, _ string) {
	n := &s.nixEval.strings
	n.proving.Lock()
	defer n.proving.Unlock()
	docs := s.docs.View()
	hosts := s.nixHosts(docs)
	env := s.hostEnv(docs, host.Nix)
	env.Patience = 0
	proofs := hostnav.Prove(ctx, hosts, env)
	if proofs == nil || !n.publish(proofs, s.docs.Has) {
		return
	}
	s.redeliverNixStrings()
}

func (s *Server) nixHosts(docs *docstore.View) []hostnav.Host {
	var hosts []hostnav.Host
	for _, doc := range docs.Documents() {
		if language, known := host.Of(doc.URI, doc.Language); !known || language != host.Nix {
			continue
		}
		snap, err := s.snapshot(docs, doc.URI)
		if err != nil {
			s.logger.Debug("proving the shell strings of a closed document", "uri", doc.URI)
			continue
		}
		if h, ok := hostnav.Of(snap.File); ok {
			hosts = append(hosts, h)
		}
	}
	slices.SortFunc(hosts, func(a, b hostnav.Host) int { return strings.Compare(a.File().URI, b.File().URI) })
	return hosts
}

func (s *Server) wantNixProjects(context.Context, string) {
	docs := s.docs.View()
	env := s.hostEnv(docs, host.Nix)
	for _, h := range s.nixHosts(docs) {
		s.projects.Want(h, env)
	}
}

func (s *Server) redeliverNixStrings() {
	ctx := context.Background()
	view := s.docs.View().Documents()
	uris := make([]string, len(view))
	for i, doc := range view {
		uris[i] = doc.URI
	}
	s.delivery.redeliver(ctx, uris)
	if s.session.clientCapabilities().Workspace.SemanticTokens.RefreshSupport {
		s.requestRefresh(ctx, semanticTokensRefreshMethod)
	}
}
