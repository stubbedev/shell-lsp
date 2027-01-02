package server

import (
	"time"

	"github.com/stubbedev/shell-lsp/internal/files/git/gitrepo"
	"github.com/stubbedev/shell-lsp/internal/files/regularfile"
	"github.com/stubbedev/shell-lsp/internal/files/workspace"
	"github.com/stubbedev/shell-lsp/internal/host/dockerfile/hadolint"
	"github.com/stubbedev/shell-lsp/internal/host/nix"
	"github.com/stubbedev/shell-lsp/internal/host/nix/statix"
	"github.com/stubbedev/shell-lsp/internal/shell/shellcheck/shellcheckrc"
)

func newShellcheckrcResolver(fallback []string) *shellcheckrc.Resolver {
	return shellcheckrc.NewResolver(regularfile.ReadConfig, time.Now, workspace.DiskRecheck, fallback)
}

func newStatixResolver() *statix.Resolver {
	return statix.NewResolver(regularfile.ReadConfig, time.Now, workspace.DiskRecheck)
}

func newFlakeLocks() *nix.LockFiles {
	return nix.NewLockFiles(regularfile.ReadConfig, time.Now, workspace.DiskRecheck)
}

func newHadolintResolver(fallback []string, git gitrepo.Environment) *hadolint.Resolver {
	return hadolint.NewResolver(regularfile.ReadConfig, time.Now, workspace.DiskRecheck, fallback, git)
}
