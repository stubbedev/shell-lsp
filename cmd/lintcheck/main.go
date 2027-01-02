package main

import (
	"flag"
	"os"

	"github.com/stubbedev/shell-lsp/internal/testkit/corpus"
	"github.com/stubbedev/shell-lsp/internal/testkit/subcommand"
)

const usage = `usage:
  lintcheck compare [-manifest FILE] [-cache DIR] [-examples N] [-code SCxxxx] [PATH...]
  lintcheck fetch [-manifest FILE] [-cache DIR]
  lintcheck hosts [-manifest FILE] [-cache DIR] [-baseline FILE] [-update]
  lintcheck recipes [-manifest FILE] [-cache DIR] [-baseline FILE] [-update]
  lintcheck nixlint [-nixpkgs DIR] [-sample N] [-baseline FILE] [-update] [-examples N] [-skip NAMES] [PATH...]
  lintcheck shellcheck [-manifest FILE] [-cache DIR] [-baseline FILE] [-update] [-explain SCxxxx]
  lintcheck shells [-manifest FILE] [-cache DIR] [-baseline FILE] [-update] [-explain]
  lintcheck versions [-shell NAME] [-baseline FILE] [-update] [-explain]`

var subcommands = map[string]subcommand.Command{
	"compare":    runCompare,
	"nixlint":    runNixLint,
	"fetch":      subcommand.Fetch(registerCorpus),
	"hosts":      runHosts,
	"recipes":    runRecipes,
	"shellcheck": runShellcheck,
	"shells":     runShells,
	"versions":   runVersions,
}

func main() {
	subcommand.Program{Name: "lintcheck", Usage: usage, Commands: subcommands}.Main()
}

func isolatedEnv() []string {
	return []string{"PATH=" + os.Getenv("PATH"), "LC_ALL=C.UTF-8", "HOME=/nonexistent"}
}

func registerCorpus(fs *flag.FlagSet, c *corpus.Source) {
	c.Register(fs, "corpus/repos.txt", "corpus")
}
