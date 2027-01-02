package server

import (
	"path/filepath"
	"slices"
	"time"

	"github.com/stubbedev/shell-lsp/internal/files/editorconfig"
	"github.com/stubbedev/shell-lsp/internal/files/git/gitrepo"
	"github.com/stubbedev/shell-lsp/internal/files/platform"
	"github.com/stubbedev/shell-lsp/internal/files/regularfile"
	"github.com/stubbedev/shell-lsp/internal/files/watch/diskwatch"
	"github.com/stubbedev/shell-lsp/internal/host/dockerfile/hadolint"
	"github.com/stubbedev/shell-lsp/internal/host/hcl/bake"
	"github.com/stubbedev/shell-lsp/internal/host/nix"
	"github.com/stubbedev/shell-lsp/internal/host/nix/statix"
	"github.com/stubbedev/shell-lsp/internal/project/workspace"
	"github.com/stubbedev/shell-lsp/internal/shell/shellcheck/shellcheckrc"
)

type projectFiles struct {
	editorconfig *editorconfig.Resolver
	shellcheckrc *shellcheckrc.Resolver
	hadolint     *hadolint.Resolver
	statix       *statix.Resolver
	flakeLocks   *nix.LockFiles
}

func newProjectFiles(dirs platform.UserDirs, git gitrepo.Environment) projectFiles {
	return projectFiles{
		editorconfig: editorconfig.NewResolver(regularfile.ReadConfig, time.Now, workspace.DiskRecheck),
		shellcheckrc: shellcheckrc.NewResolver(regularfile.ReadConfig, time.Now, workspace.DiskRecheck, shellcheckrc.Fallback(dirs)),
		hadolint:     hadolint.NewResolver(regularfile.ReadConfig, time.Now, workspace.DiskRecheck, hadolint.ConfigFallback(dirs), git),
		statix:       statix.NewResolver(regularfile.ReadConfig, time.Now, workspace.DiskRecheck),
		flakeLocks:   nix.NewLockFiles(regularfile.ReadConfig, time.Now, workspace.DiskRecheck),
	}
}

type projectFileKind struct {
	patterns []string
	claims   func(path string) bool
	resolver interface {
		Watch(disk *diskwatch.Watcher)
		Invalidate(path string)
		InvalidateAll()
	}
}

func (p projectFiles) kinds() []projectFileKind {
	return []projectFileKind{
		{[]string{editorconfig.FileName}, named(editorconfig.FileName), p.editorconfig},
		{shellcheckrc.Names, shellcheckrc.IsName, p.shellcheckrc},
		{slices.Concat(hadolint.ConfigNames, bake.Patterns), hadolint.IsConfigName, p.hadolint},
		{[]string{statix.FileName}, named(statix.FileName), p.statix},
		{[]string{nix.LockFileName}, named(nix.LockFileName), p.flakeLocks},
	}
}

func named(name string) func(path string) bool {
	return func(path string) bool { return filepath.Base(path) == name }
}

func (p projectFiles) watch(disk *diskwatch.Watcher) {
	for _, kind := range p.kinds() {
		kind.resolver.Watch(disk)
	}
}

func (p projectFiles) invalidate(path string) bool {
	for _, kind := range p.kinds() {
		if kind.claims(path) {
			kind.resolver.Invalidate(path)
			return true
		}
	}
	return false
}

func (p projectFiles) invalidateAll() {
	for _, kind := range p.kinds() {
		kind.resolver.InvalidateAll()
	}
}

func (p projectFiles) globs() []string {
	var globs []string
	for _, kind := range p.kinds() {
		for _, pattern := range kind.patterns {
			globs = append(globs, "**/"+pattern)
		}
	}
	return globs
}
