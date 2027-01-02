package lint

import (
	"github.com/stubbedev/shell-lsp/internal/shell/builtin/shelloptions"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

func (sc *script) shellOptions() shelloptions.PerShell {
	if sc.perShell == nil {
		options := shelloptions.Scan(sc.tree, sc.sourcedOptions)
		sc.perShell = &options
	}
	return *sc.perShell
}

func (sc *script) optionsAt(n syntax.Node) shelloptions.Options {
	return sc.shellOptions().At(parser.Offset(n.Pos()))
}

func runsLastPipeInShell(s dialect.Shell, opts shelloptions.Options) bool {
	return s.Features().LastPipeInShell || s.Dialect == dialect.Bash && opts.Lastpipe
}

func (sc *script) implicitlySplit(pe *syntax.ParamExp) bool {
	return sc.tree.Features().SplitsUnquoted || pe.Split == syntax.OptUnset && sc.optionsAt(pe).ShWordSplit
}

func (sc *script) implicitlyGlobbed(pe *syntax.ParamExp) bool {
	return sc.tree.Features().GlobsUnquoted || pe.GlobSubst == syntax.OptUnset && sc.optionsAt(pe).GlobSubst
}

func (sc *script) globSubstituted(n syntax.Node) bool {
	return sc.tree.Features().GlobsUnquoted || sc.optionsAt(n).GlobSubst
}

func sourcedOptions(sources []Source) map[textspan.Span]shelloptions.Effect {
	options := make(map[textspan.Span]shelloptions.Effect, len(sources))
	for _, s := range sources {
		options[s.Command] = s.Options
	}
	return options
}
