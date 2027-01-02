package server

import (
	"sync"

	"github.com/stubbedev/shell-lsp/internal/editor/config"
	"github.com/stubbedev/shell-lsp/internal/editor/docstore"
	"github.com/stubbedev/shell-lsp/internal/editor/protocol/jsonrpc"
	"github.com/stubbedev/shell-lsp/internal/editor/protocol/lsp"
	"github.com/stubbedev/shell-lsp/internal/files/workspace"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/format"
	"github.com/stubbedev/shell-lsp/internal/shell/project"
)

type snapshot struct {
	*workspace.File
	encoding   docstore.Encoding
	settings   config.Settings
	generation uint64
	project    project.Settings
	projectErr error
}

func (s *snapshot) positions() docstore.Positions { return s.Doc.Positions(s.encoding) }

func (s *snapshot) at(offset int) *snapshot {
	file := s.At(offset)
	if file == s.File {
		return s
	}
	variant := *s
	variant.File = file
	return &variant
}

func (s *snapshot) formatStyle() format.Style {
	return s.settings.Format.Style.Over(s.project.Style)
}

type snapshotEntry struct {
	doc        *docstore.Document
	generation uint64
	ready      chan struct{}
	snap       *snapshot
}

type snapshotCache struct {
	open    func(uri string) bool
	mu      sync.Mutex
	entries map[string]*snapshotEntry
}

func newSnapshotCache(open func(uri string) bool) *snapshotCache {
	return &snapshotCache{open: open, entries: map[string]*snapshotEntry{}}
}

func (c *snapshotCache) get(uri string, doc *docstore.Document, generation uint64, build func(previous *snapshot) *snapshot) *snapshot {
	for {
		e, owner, previous := c.claim(uri, doc, generation)
		if owner {
			return c.fill(uri, e, func() *snapshot { return build(previous) })
		}
		<-e.ready
		if e.snap != nil {
			return e.snap
		}
	}
}

func (c *snapshotCache) claim(uri string, doc *docstore.Document, generation uint64) (*snapshotEntry, bool, *snapshot) {
	c.mu.Lock()
	defer c.mu.Unlock()
	current, ok := c.entries[uri]
	if ok && current.doc == doc && current.generation == generation {
		return current, false, nil
	}
	e := &snapshotEntry{doc: doc, generation: generation, ready: make(chan struct{})}
	if !c.open(uri) {
		return e, true, nil
	}
	if !ok || current.doc.Version <= doc.Version {
		c.entries[uri] = e
	}
	if !ok {
		return e, true, nil
	}
	select {
	case <-current.ready:
		return e, true, current.snap
	default:
		return e, true, nil
	}
}

func (c *snapshotCache) fill(uri string, e *snapshotEntry, build func() *snapshot) *snapshot {
	defer close(e.ready)
	defer func() {
		if e.snap != nil {
			return
		}
		c.mu.Lock()
		if c.entries[uri] == e {
			delete(c.entries, uri)
		}
		c.mu.Unlock()
	}()
	e.snap = build()
	return e.snap
}

func (c *snapshotCache) forget(uri string) *snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, held := c.entries[uri]
	delete(c.entries, uri)
	if !held {
		return nil
	}
	select {
	case <-entry.ready:
		return entry.snap
	default:
		return nil
	}
}

func (s *Server) snapshot(docs *docstore.View, uri string) (*snapshot, error) {
	doc, ok := docs.Document(uri)
	if !ok {
		return nil, jsonrpc.NewError(jsonrpc.CodeInvalidParams, "document %s is not open", uri)
	}
	uri = doc.URI
	settings, generation := s.settings.at(doc.Location)
	return s.snapshots.get(uri, doc, generation, func(previous *snapshot) *snapshot {
		path := doc.Path
		var like *workspace.File
		if previous != nil {
			like = previous.File
		}
		var resolved project.Resolution
		var projectErr error
		forced := s.lintSettings(path, settings).Forced()
		file, reopened := (*workspace.File)(nil), false
		if previous == nil && doc.Local {
			file, reopened = s.workspace.Reopened(path, doc)
		}
		if !reopened {
			file = workspace.Parse(path, doc, like, func(in dialect.Input) dialect.Detection {
				resolved, projectErr = s.resolveProject(path, forced, in)
				return resolved.Detection
			})
		}
		return &snapshot{
			File:       file,
			encoding:   docs.Encoding(),
			settings:   settings,
			generation: generation,
			project:    resolved.Settings,
			projectErr: projectErr,
		}
	}), nil
}

func (s *Server) resolveProject(path string, forced *dialect.Detection, in dialect.Input) (project.Resolution, error) {
	resolved, err := project.Resolve(s.configs.editorconfig, path, forced, in)
	if err != nil {
		s.noticeOnce("editorconfig:"+err.Error(), lsp.MessageWarning, err.Error())
	}
	return resolved, err
}

type located struct {
	*snapshot
	offset int
}

func (s *Server) at(docs *docstore.View, p lsp.TextDocumentPositionParams) (located, bool, error) {
	snap, err := s.snapshot(docs, p.TextDocument.URI)
	if err != nil {
		return located{}, false, err
	}
	offset, inside := snap.positions().Offset(p.Position)
	return located{snapshot: snap.at(offset), offset: offset}, inside, nil
}

func (s *Server) warmNow(uri string) {
	s.warming.run(uri, func() {
		if _, err := s.snapshot(s.docs.View(), uri); err != nil {
			s.logger.Debug("warming closed document", "uri", uri)
		}
	})
}
