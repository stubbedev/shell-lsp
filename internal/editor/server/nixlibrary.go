package server

import (
	"os"
	"path/filepath"
	"sync"
	"weak"

	"github.com/stubbedev/shell-lsp/internal/editor/protocol/lsp"
	"github.com/stubbedev/shell-lsp/internal/files/regularfile"
	"github.com/stubbedev/shell-lsp/internal/files/workspace"
	"github.com/stubbedev/shell-lsp/internal/host/hostnav"
	"github.com/stubbedev/shell-lsp/internal/host/nix"
)

const (
	nixpkgsInput   = "nixpkgs"
	maxLibraryFile = 8 << 20
)

func (s *Server) nixLibrary(file *workspace.File) (*nix.Library, bool) {
	if !file.Doc.Local {
		return nil, false
	}
	dir, ok := s.nixFlakeDir(file.Path)
	if !ok {
		return nil, false
	}
	source, ok := s.configs.flakeLocks.SourceOf(dir, nixpkgsInput)
	if !ok {
		if !nixpkgsCheckout(dir) {
			return nil, false
		}
		source = dir
	}
	s.library.mu.Lock()
	defer s.library.mu.Unlock()
	if s.library.source == source {
		if library := s.library.held.Value(); library != nil {
			return library, true
		}
	}
	library := nix.NewLibrary(source, func(path string) (string, bool) {
		raw, _, err := regularfile.Read(path, maxLibraryFile)
		return string(raw), err == nil
	})
	s.library.source, s.library.held = source, weak.Make(library)
	return library, true
}

func nixpkgsCheckout(dir string) bool {
	for _, marker := range []string{"lib/default.nix", "pkgs/top-level/all-packages.nix"} {
		if info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(marker))); err != nil || !info.Mode().IsRegular() {
			return false
		}
	}
	return true
}

type heldLibrary struct {
	mu     sync.Mutex
	source string
	held   weak.Pointer[nix.Library]
}

func (s *Server) nixLibraryEntry(file *workspace.File, names []string) (nix.LibraryEntry, bool) {
	library, ok := s.nixLibrary(file)
	if !ok || len(names) == 0 {
		return nix.LibraryEntry{}, false
	}
	return library.Lookup(names)
}

func (s *Server) nixPackage(here nativeHere) (nix.LibraryEntry, hostnav.Hover, bool) {
	names, span, ok := here.File.Native.Nix().NixpkgsPathAt(here.source)
	if !ok || names[0] == nix.LibName {
		return nix.LibraryEntry{}, hostnav.Hover{}, false
	}
	library, ok := s.nixLibrary(here.File)
	if !ok {
		return nix.LibraryEntry{}, hostnav.Hover{}, false
	}
	entry, ok := library.Package(names)
	if !ok {
		return nix.LibraryEntry{}, hostnav.Hover{}, false
	}
	return entry, hostnav.Hover{Markdown: nix.PackageMarkdown(names, entry), Span: span}, true
}

func (s *Server) nixLibraryHover(here nativeHere) (lsp.Hover, bool) {
	names, span, ok := here.File.Native.Nix().NixpkgsPathAt(here.source)
	if !ok || names[0] != nix.LibName {
		return lsp.Hover{}, false
	}
	entry, ok := s.nixLibraryEntry(here.File, names[1:])
	if !ok {
		return lsp.Hover{}, false
	}
	markdown, ok := nix.LibraryMarkdown(names[1:], entry)
	if !ok {
		return lsp.Hover{}, false
	}
	return s.nativeHover(here.snapshot, hostnav.Hover{Markdown: markdown, Span: span}), true
}
