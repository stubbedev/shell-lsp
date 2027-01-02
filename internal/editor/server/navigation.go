package server

import (
	"context"
	"path/filepath"
	"slices"

	"github.com/stubbedev/shell-lsp/internal/editor/docstore"
	"github.com/stubbedev/shell-lsp/internal/editor/protocol/lsp"
	"github.com/stubbedev/shell-lsp/internal/files/editorconfig"
	"github.com/stubbedev/shell-lsp/internal/files/fileuri"
	"github.com/stubbedev/shell-lsp/internal/files/workspace"
	"github.com/stubbedev/shell-lsp/internal/host"
	"github.com/stubbedev/shell-lsp/internal/host/dockerfile/hadolint"
	"github.com/stubbedev/shell-lsp/internal/host/nix"
	"github.com/stubbedev/shell-lsp/internal/host/nix/statix"
	"github.com/stubbedev/shell-lsp/internal/shell/analysis/navigation"
	"github.com/stubbedev/shell-lsp/internal/shell/builtin/shelloptions"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/shellcheck/shellcheckrc"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

func newWorkspace(s *Server) *workspace.Workspace {
	return workspace.New(
		func(uri string) (*workspace.File, bool) {
			file, err := s.workspaceFile(s.docs.View(), uri)
			return file, err == nil
		},
		func(path string, in dialect.Input) dialect.Detection {
			s.mu.Lock()
			settings := settingsForPath(s.settings, s.folderSettings, path)
			s.mu.Unlock()
			resolved, _ := s.resolveProject(path, s.lintSettings(path, settings).Forced(), in)
			return resolved.Detection
		},
		s.process.git(),
	)
}

func (s *Server) workspaceFile(docs *docstore.View, uri string) (*workspace.File, error) {
	snap, err := s.snapshot(docs, uri)
	if err != nil {
		return nil, err
	}
	return snap.File, nil
}

func (s *Server) navigationEnv() navigation.Env {
	return navigation.Env{
		Loader:   s.workspace,
		Roots:    s.workspace.Roots(),
		Home:     s.process.Home,
		PathDirs: s.process.PathDirs(),
	}
}

func navigationHandler(mode navigation.Mode) func(*Server, context.Context, *docstore.View, lsp.TextDocumentPositionParams) (any, error) {
	return func(s *Server, ctx context.Context, docs *docstore.View, p lsp.TextDocumentPositionParams) (any, error) {
		here, inside, err := s.at(docs, p)
		if err != nil {
			return nil, err
		}
		if native, ok := nativeLocation(here, p.Position, inside); ok {
			if mode == navigation.ModeTypeDefinition {
				if !inside {
					return s.nativeTypeDefinition(ctx, docs, native)
				}
			} else if locations, handled, err := s.nativeDefinition(ctx, docs, native); handled {
				return locations, err
			}
		}
		if !inside {
			return nil, nil
		}
		locations, err := navigation.Definition(ctx, here.File, here.offset, s.navigationEnv(), s.shellCandidates(docs), mode)
		if err != nil {
			return nil, err
		}
		return toLocations(locations, docs), nil
	}
}

func toLocations(locations []navigation.Location, docs *docstore.View) []lsp.Location {
	out := make([]lsp.Location, len(locations))
	for i, loc := range locations {
		out[i] = lsp.Location{URI: loc.File.URI, Range: docs.Positions(loc.File.Doc).Range(loc.Span)}
	}
	return out
}

func (s *Server) handleDidChangeWatchedFiles(ctx context.Context, watched lsp.DidChangeWatchedFilesParams) error {
	projectChanged := false
	for _, change := range watched.Changes {
		path, err := fileuri.ToPath(change.URI)
		if err != nil {
			s.logger.Warn("ignoring watched file event", "uri", change.URI, "err", err)
			continue
		}
		if filepath.Base(path) == editorconfig.FileName {
			s.editorconfig.Invalidate(path)
			projectChanged = true
			continue
		}
		if shellcheckrc.IsName(path) {
			s.shellcheckrc.Invalidate(path)
			projectChanged = true
			continue
		}
		if hadolint.IsConfigName(path) {
			s.hadolint.Invalidate(path)
			projectChanged = true
			continue
		}
		if filepath.Base(path) == statix.FileName {
			s.statix.Invalidate(path)
			projectChanged = true
			continue
		}
		if filepath.Base(path) == nix.LockFileName {
			s.flakeLocks.Invalidate(path)
			projectChanged = true
			continue
		}
		s.workspace.Invalidate(path)
	}
	if projectChanged {
		s.applySettings(ctx, func() {})
		return nil
	}
	s.refreshDiagnostics(ctx)
	return nil
}

func (s *Server) folderPath(folder lsp.WorkspaceFolder) (string, bool) {
	path, err := fileuri.ToPath(folder.URI)
	if err != nil {
		s.noticeOnce("folder:"+folder.URI, lsp.MessageWarning, "Ignoring the workspace folder "+folder.URI+": "+err.Error())
		return "", false
	}
	return path, true
}

func (s *Server) workspaceRoots(params InitializeParams) []string {
	var roots []string
	for _, folder := range params.WorkspaceFolders {
		if path, ok := s.folderPath(folder); ok {
			roots = append(roots, path)
		}
	}
	if len(roots) == 0 && params.RootURI != "" {
		if path, ok := s.folderPath(lsp.WorkspaceFolder{URI: params.RootURI}); ok {
			roots = append(roots, path)
		}
	}
	if len(roots) == 0 && params.RootPath != "" {
		roots = append(roots, params.RootPath)
	}
	return roots
}

func nixPath(path string) bool {
	l, known := host.FromName(path)
	return known && l == host.Nix
}

func (s *Server) shellCandidates(docs *docstore.View) navigation.WorkspaceFiles {
	return s.candidates(docs, nixPath)
}

func (s *Server) candidatePaths(ctx context.Context, docs *docstore.View, skipped func(path string) bool) ([]string, error) {
	paths, err := s.workspace.ShellFiles(ctx)
	if err != nil {
		return nil, err
	}
	paths = slices.DeleteFunc(paths, skipped)
	for _, doc := range docs.Documents() {
		if !doc.Local {
			continue
		}
		if at, listed := slices.BinarySearch(paths, doc.Path); !listed {
			paths = slices.Insert(paths, at, doc.Path)
		}
	}
	return paths, nil
}

func (s *Server) candidates(docs *docstore.View, skipped func(path string) bool) navigation.WorkspaceFiles {
	return func(ctx context.Context) ([]*workspace.File, error) {
		paths, err := s.candidatePaths(ctx, docs, skipped)
		if err != nil {
			return nil, err
		}
		return s.workspace.LoadAll(ctx, paths, interactive.workers(), func(int, int) {})
	}
}

func (s *Server) imports(file *workspace.File) []parser.Import {
	return navigation.Imports(file, s.navigationEnv())
}

func (s *Server) sourcedOptions(file *workspace.File) map[textspan.Span]shelloptions.Effect {
	return navigation.SourcedOptions(file, s.navigationEnv())
}
