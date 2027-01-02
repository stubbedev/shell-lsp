package lint

import (
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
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
	if got, want := variableFindings(src, []parser.Import{{Name: "./lib.sh", Tree: lib}}), []string{"SC2034 color=red", "SC2034 size=2"}; !slices.Equal(got, want) {
		t.Errorf("with a function reading a name it cannot trace = %v, want %v", got, want)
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

func TestExistenceTestsAreNotReads(t *testing.T) {
	t.Parallel()

	for _, guard := range []string{
		`test -z "$mode" && mode=slow`,
		`test ! -n $mode || mode=slow`,
		`[ -z "$mode" ] && mode=slow`,
		`[ ! -n "${mode}" ] && mode=slow`,
		`[[ -n $mode ]] || mode=slow`,
		`[[ ! -z "$mode" ]] || mode=slow`,
		`[ -n "$mode" ] && echo set`,
		`[ -z "${mode:-}" ] && mode=slow`,
		`[ -z "${mode#f}" ] && mode=slow`,
		`[[ -z $mode && -n $other ]] && echo "$other"`,
		"if [[ -z ${mode} ]]; then\n  mode='.'\nfi",
		"if [ -z \"$mode\" ]; then mode=slow; else echo set; fi",
		"while [[ -z $mode ]]; do mode=slow; done",
		"set -e\n[ -z \"$mode\" ] && mode=slow",
		"[ -z \"$mode\" ] && mode=slow\necho \"status $?\"",
	} {
		src := "mode=fast\nother=1\n" + guard + "\n"
		if got := variableFindings(src, nil); !slices.ContainsFunc(got, func(f string) bool { return strings.HasPrefix(f, "SC2034 mode=") }) {
			t.Errorf("%q: findings = %v, want SC2034 for mode", guard, got)
		}
	}
	for _, guard := range []string{
		`[ -z "$mode" ] || echo "$mode"`,
		`[ -z "$mode" ] && mode="$mode/x"`,
		`[ "$mode" ] || mode=slow`,
		`[[ $mode ]] || mode=slow`,
		`[ -z "${mode}x" ] && mode=slow`,
		`[ -z "$(printf %s "$mode")" ] && mode=slow`,
	} {
		src := "mode=fast\n" + guard + "\n"
		if got := variableFindings(src, nil); len(got) != 0 {
			t.Errorf("%q: findings = %v, want mode counted as read", guard, got)
		}
	}
}

func TestSelfReferentialDefaultsAreNotReads(t *testing.T) {
	t.Parallel()

	for _, assign := range []string{
		`mode="${mode:-fast}"`, `mode=${mode-fast}`, `mode="${mode:=fast}"`, `mode=${mode=fast}`, `mode=${mode-}`, `local mode="${mode:-fast}"`,
	} {
		src := "f() {\n  " + assign + "\n}\nf\n"
		if got, want := variableFindings(src, nil), []string{"SC2034 " + assign[strings.Index(assign, "mode"):]}; !slices.Equal(got, want) {
			t.Errorf("%q: findings = %v, want %v", assign, got, want)
		}
	}
	for _, assign := range []string{`: "${mode:=fast}"`, `true ${mode=fast}`} {
		if got, want := variableFindings(assign+"\n", nil), []string{"SC2034 ${mode" + assign[strings.Index(assign, "mode")+4:strings.Index(assign, "}")+1]}; !slices.Equal(got, want) {
			t.Errorf("%q: findings = %v, want %v", assign, got, want)
		}
	}
	for src, want := range map[string]string{
		"mode=(1)\nmode[1]=\"${mode:-fast}\"\n": "SC2034 mode[1]=\"${mode:-fast}\"",
		"mode=1\nmode=\"${mode:-fast}\" env\n":  "SC2034 mode=1",
	} {
		if got := variableFindings(src, nil); !slices.Equal(got, []string{want}) {
			t.Errorf("%q: findings = %v, want [%s]", src, got, want)
		}
	}
	for _, src := range []string{
		"mode=\"${mode:-fast}\"\necho \"$mode\"\n",
		": \"${mode:=fast}\"\necho \"$mode\"\n",
		"mode=\"${mode:-fast}x\"\n",
		"mode=\"${mode:-} more\"\n",
		"mode=\"$HOME${mode:-fast}\"\n",
		"mode=\"${mode:+fast}\"\n",
		"mode+=\"${mode:-fast}\"\n",
		"mode=1\n: \"${mode:-fast}\"\n",
		"mode=1\nother=\"${other:-$mode}\"\necho \"$other\"\n",
		"other=\"${mode:-fast}\"\nmode=1\necho \"$other\"\n",
		"mode=\"${mode:-fast}\" env\n",
	} {
		if got := variableFindings(src, nil); len(got) != 0 {
			t.Errorf("%q: findings = %v, want none", src, got)
		}
	}
}
