package hostcheck

import (
	"slices"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
)

type StatixLint struct {
	Name string
	ID   int
	Code finding.Code
}

var statixLints = []StatixLint{
	{"bool_comparison", 1, CodeNixBoolComparison},
	{"empty_let_in", 2, CodeNixEmptyBinding},
	{"manual_inherit", 3, CodeNixSpelledInherit},
	{"manual_inherit_from", 4, CodeNixManualInheritFrom},
	{"legacy_let_syntax", 5, CodeNixLegacyLet},
	{"collapsible_let_in", 6, CodeNixCollapsibleLet},
	{"eta_reduction", 7, CodeNixEtaReduction},
	{"useless_parens", 8, CodeNixUselessParens},
	{"empty_pattern", 10, CodeNixEmptyPattern},
	{"redundant_pattern_bind", 11, CodeNixRedundantPatternBind},
	{"unquoted_uri", 12, CodeNixUnquotedURI},
	{"empty_inherit", 14, CodeNixEmptyInherit},
	{"deprecated_to_path", 17, CodeNixDeprecatedToPath},
	{"bool_simplification", 18, CodeNixBoolSimplification},
	{"useless_has_attr", 19, CodeNixUselessHasAttr},
	{"repeated_keys", 20, CodeNixRepeatedKeys},
	{"empty_list_concat", 23, CodeNixEmptyListConcat},
}

func StatixLints() []StatixLint { return slices.Clone(statixLints) }

func StatixCodes() finding.CodeSet {
	codes := make([]finding.Code, len(statixLints))
	for i, l := range statixLints {
		codes[i] = l.Code
	}
	return finding.CodesOf(codes...)
}

func DeadnixCodes() finding.CodeSet {
	return finding.CodesOf(CodeNixUnusedLet, CodeNixUnusedArgument, CodeNixUnusedFormal, CodeNixUnusedUnderscore, CodeNixUsedUnderscore)
}
