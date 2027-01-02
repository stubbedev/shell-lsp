package server

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stubbedev/shell-lsp/internal/editor/docstore"
	"github.com/stubbedev/shell-lsp/internal/editor/protocol/lsp"
	"github.com/stubbedev/shell-lsp/internal/files/regularfile"
	"github.com/stubbedev/shell-lsp/internal/files/workspace"
	"github.com/stubbedev/shell-lsp/internal/host"
	"github.com/stubbedev/shell-lsp/internal/host/hostnav"
	"github.com/stubbedev/shell-lsp/internal/shell/analysis/navigation"
)

const projectLinkPatience = 100 * time.Millisecond

func (s *Server) hostEnv(docs *docstore.View, language host.Language) hostnav.Env {
	env := hostnav.Env{Loader: s.workspace, Home: s.process.Home, Exists: func(path string) bool {
		_, err := regularfile.Stat(path)
		return err == nil
	}, Projects: s.projects, Disk: s.disk, Stamp: hostnav.Stamp{Docs: docs.Revision(), Disk: s.workspace.Generation()}, Patience: cmp.Or(s.linkPatience, projectLinkPatience), OnPartial: s.partialAnswer}
	env.Graph = func(ctx context.Context) (*hostnav.Graph, error) { return s.graphs.of(ctx, s, docs, language, env) }
	return env
}

func (s *Server) hostFiles(docs *docstore.View, language host.Language) navigation.WorkspaceFiles {
	all := s.candidates(docs, func(path string) bool {
		named, known := host.FromName(path)
		return !known || named != language
	})
	return func(ctx context.Context) ([]*workspace.File, error) {
		files, err := all(ctx)
		return slices.DeleteFunc(files, func(f *workspace.File) bool { return f.Native == nil || f.Native.Language != language }), err
	}
}

type hostGraphs struct {
	mu      sync.Mutex
	entries map[host.Language]hostGraph
}

type hostGraph struct {
	stamp string
	graph *hostnav.Graph
}

func (s *Server) hostStamp(docs *docstore.View, language host.Language) string {
	var sb strings.Builder
	sb.WriteString(strconv.FormatUint(s.workspace.Generation(), 10))
	for _, doc := range docs.Documents() {
		if l, ok := host.Of(doc.URI, doc.Language); ok && l == language {
			sb.WriteString(" " + doc.URI + "@" + strconv.FormatInt(int64(doc.Version), 10))
		}
	}
	return sb.String()
}

func (s *Server) nixGraphStamp(docs *docstore.View) string {
	var sb strings.Builder
	sb.WriteString(strconv.FormatUint(s.workspace.Generation(), 10))
	for _, doc := range docs.Documents() {
		l, known := host.Of(doc.URI, doc.Language)
		if !known || l != host.Nix {
			continue
		}
		snap, err := s.snapshot(docs, doc.URI)
		if err != nil || snap.Native == nil {
			continue
		}
		sb.WriteString(" " + doc.URI)
		for _, inc := range snap.Native.Index.Includes {
			if !inc.Probe && !inc.Dynamic {
				sb.WriteString(" " + inc.Path)
			}
		}
	}
	return sb.String()
}

func (s *Server) graphStamp(docs *docstore.View, language host.Language) string {
	if language == host.Nix {
		return s.nixGraphStamp(docs)
	}
	return s.hostStamp(docs, language)
}

func (g *hostGraphs) of(ctx context.Context, s *Server, docs *docstore.View, language host.Language, env hostnav.Env) (*hostnav.Graph, error) {
	stamp := s.graphStamp(docs, language)
	g.mu.Lock()
	defer g.mu.Unlock()
	if cached, ok := g.entries[language]; ok && cached.stamp == stamp {
		return cached.graph, nil
	}
	graph, err := s.importGraph(ctx, docs, language, env)
	if err != nil {
		return nil, fmt.Errorf("finding the files that include %s files: %w", language, err)
	}
	if g.entries == nil {
		g.entries = map[host.Language]hostGraph{}
	}
	g.entries[language] = hostGraph{stamp: stamp, graph: graph}
	return graph, nil
}

func (s *Server) importGraph(ctx context.Context, docs *docstore.View, language host.Language, env hostnav.Env) (*hostnav.Graph, error) {
	if language != host.Nix {
		return hostnav.NewGraph(ctx, language, s.hostFiles(docs, language), env)
	}
	return hostnav.NewNixGraph(ctx, func(ctx context.Context) ([]string, error) {
		notNix := func(path string) bool { return !nixPath(path) }
		paths, err := s.candidatePaths(ctx, docs, notNix)
		if err != nil {
			return nil, err
		}
		return slices.DeleteFunc(paths, notNix), nil
	}, env)
}

func (s *Server) partialAnswer() {
	if s.partialShown.Swap(true) {
		return
	}
	s.notify(logMessageMethod, lsp.LogMessageParams{Type: lsp.MessageInfo, Message: "Answering from single files until the project finishes linking; hints and lenses refresh when it does."})
	if !s.projects.Linking() {
		s.linkLanded()
	}
}

func (s *Server) linkLanded() {
	s.workspace.ReleaseStash()
	if !s.partialShown.Swap(false) {
		return
	}
	caps := s.session.clientCapabilities().Workspace
	ctx := context.Background()
	if caps.InlayHint.RefreshSupport {
		s.requestRefresh(ctx, inlayHintRefreshMethod)
	}
	if caps.CodeLens.RefreshSupport {
		s.requestRefresh(ctx, codeLensRefreshMethod)
	}
}

func (s *Server) group(ctx context.Context, docs *docstore.View, h hostnav.Host) (*hostnav.Group, error) {
	return hostnav.Build(ctx, h, s.hostEnv(docs, h.Language()))
}

func (s *Server) hostGroup(h hostnav.Host) (*hostnav.Group, bool) {
	g, err := s.group(context.Background(), s.docs.View(), h)
	if err != nil {
		file := h.File()
		s.noticeOnce("hostnav:"+file.URI+":"+err.Error(), lsp.MessageWarning, "Checking "+file.Path+" on its own, without the files it includes: "+err.Error())
		return nil, false
	}
	return g, true
}

func linkingNote(g *hostnav.Group) string {
	if !g.Linking() {
		return ""
	}
	return "\n\n*The rest of the project is still being linked, so this answer covers this file alone.*"
}
