package treescan

import (
	"github.com/stubbedev/shell-lsp/internal/files/git/gitrepo"
	"github.com/stubbedev/shell-lsp/internal/files/platform"
)

var skippedDirs = map[string]bool{
	gitrepo.MarkerName: true, ".hg": true, ".svn": true, "node_modules": true, ".direnv": true, ".venv": true,
	"vendor": true, "__pycache__": true, ".cache": true, "result": true,
}

func SkipsDir(name string) bool { return skippedDirs[name] }

func JoinRel(rel, name string) string {
	name = platform.Native.Fold(name)
	if rel == "" {
		return name
	}
	return rel + "/" + name
}
