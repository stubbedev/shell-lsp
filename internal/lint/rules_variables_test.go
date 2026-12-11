package lint

import (
	"slices"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/dialect"
	"github.com/stubbedev/shell-lsp/internal/parser"
)

func variableFindings(src string, imports []parser.Import) []string {
	var out []string
	for _, f := range Check(parser.Parse(src, dialect.Bash), imports, Options{}) {
		if f.Code == 2034 || f.Code == 2154 {
			out = append(out, f.Code.String()+" "+src[f.Span.Start:f.Span.End])
		}
	}
	return out
}

func TestSourcedFilesShareVariables(t *testing.T) {
	t.Parallel()

	src := "source ./lib.sh\nlog_level=debug\necho \"$app_name\"\n"
	if got, want := variableFindings(src, nil), []string{"SC2034 log_level=debug", "SC2154 $app_name"}; !slices.Equal(got, want) {
		t.Fatalf("without imports = %v, want %v", got, want)
	}
	lib := parser.Parse("app_name=demo\nlog() { echo \"$log_level\"; }\n", dialect.Bash)
	if got := variableFindings(src, []parser.Import{{Name: "./lib.sh", Tree: lib}}); len(got) != 0 {
		t.Errorf("with the sourced file = %v, want none", got)
	}
}

func TestEnvironmentNamesAreAssigned(t *testing.T) {
	t.Parallel()

	src := "echo \"$token\" \"$level\"\n"
	var got []string
	for _, f := range Check(parser.Parse(src, dialect.Bash), nil, Options{Environment: []string{"token"}}) {
		got = append(got, f.Code.String()+" "+src[f.Span.Start:f.Span.End])
	}
	if want := []string{"SC2154 $level"}; !slices.Equal(got, want) {
		t.Errorf("findings with token in the environment = %v, want %v", got, want)
	}
}

func TestSourcedFunctionReadsItsArgumentByName(t *testing.T) {
	t.Parallel()

	src := "source ./lib.sh\ncolor=red\nsize=2\ndump color\n"
	lib := parser.Parse("dump() { local -n ref=$1; echo \"$ref\"; }\n", dialect.Bash)
	if got, want := variableFindings(src, []parser.Import{{Name: "./lib.sh", Tree: lib}}), []string{"SC2034 size=2"}; !slices.Equal(got, want) {
		t.Errorf("with a function reading its argument by name = %v, want %v", got, want)
	}
	lib = parser.Parse("dump() { local names; readarray -t names < <(compgen -v); local -n ref=${names[0]}; echo \"$ref\"; }\n", dialect.Bash)
	if got := variableFindings(src, []parser.Import{{Name: "./lib.sh", Tree: lib}}); len(got) != 0 {
		t.Errorf("with a function reading every variable by name = %v, want none", got)
	}
}

func TestExtendedGlobPatternExpansionsAreReads(t *testing.T) {
	t.Parallel()

	src := "#!/bin/bash\n\nignore_this_type() { [[ $(lowercase \"$1\") == @(xml|rels|fntdata) ]] ;}\n\nIGNORE_TYPES_GLOB=\"xml|rels|fntdata\"\n\nignore_this_type2() { [[ $(lowercase \"$1\") == @(${IGNORE_TYPES_GLOB}) ]] ;}\n\nignore_this_type RELS && echo success\nignore_this_type2 RELS && echo success\n"
	var got []string
	for _, f := range Check(parser.Parse(src, dialect.Bash), nil, Options{}) {
		got = append(got, f.Code.String()+" "+src[f.Span.Start:f.Span.End])
	}
	if len(got) != 0 {
		t.Errorf("findings = %v, want none", got)
	}
}
