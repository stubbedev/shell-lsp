package lint

import (
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/dialect"
	"github.com/stubbedev/shell-lsp/internal/directive"
	"github.com/stubbedev/shell-lsp/internal/finding"
	"github.com/stubbedev/shell-lsp/internal/parser"
	"github.com/stubbedev/shell-lsp/internal/referencetest"
)

var forkRewrites = []struct {
	code   finding.Code
	script string
	want   string
}{
	{2001, "y=$(echo \"$x\" | sed 's/a/b/g')\n", "y=${x//a/b}\n"},
	{2001, "y=\"$(echo \"$x\" | sed -e 's/\\./_/')\"\n", "y=\"${x/./_}\"\n"},
	{2001, "y=$(sed 's/^foo/bar/' <<< \"$x\")\n", "y=${x/#foo/bar}\n"},
	{2001, "y=$(sed 's/c$/C/' <<< \"$x\")\n", "y=${x/%c/C}\n"},
	{2001, "y=$(echo \"$x\" | sed 's|/|-|g')\n", "y=${x//\\//-}\n"},
	{2001, "y=$(echo \"$x\" | sed 's/&/ and /g')\n", "y=${x//\\&/ and }\n"},
	{2001, "y=$(echo \"$x\" | sed 's/ //g')\n", "y=${x// }\n"},
	{2001, "y=$(echo \"$x\" | sed 's/b/x\\&y/g')\n", "y=${x//b/x\\&y}\n"},
	{2001, "#!/bin/zsh\ny=$(echo \"$x\" | sed 's/b/x\\&y/g')\n", "#!/bin/zsh\ny=${x//b/x&y}\n"},
	{2001, "#!/bin/zsh\ny=$(echo \"$x\" | sed 's/+/(/g')\n", "#!/bin/zsh\ny=${x//\\+/\\(}\n"},
	{codeShellDoesIt, "n=$(basename \"$f\")\n", "n=${f##*/}\n"},
	{codeShellDoesIt, "#!/bin/zsh\nn=$(basename \"$f\")\n", "#!/bin/zsh\nn=${f:t}\n"},
	{codeShellDoesIt, "#!/bin/zsh\nd=$(dirname \"$f\")\n", "#!/bin/zsh\nd=${f:h}\n"},
	{codeShellDoesIt, "p=\"$(pwd)/x\"\n", "p=\"$PWD/x\"\n"},
	{codeShellDoesIt, "u=$(echo \"$x\" | tr a-z A-Z)\n", "u=${x^^}\n"},
	{codeShellDoesIt, "#!/bin/zsh\nu=$(echo \"$x\" | tr a-z A-Z)\n", "#!/bin/zsh\nu=${(U)x}\n"},
	{codeShellDoesIt, "l=$(tr '[:upper:]' '[:lower:]' <<< \"$x\")\n", "l=${x,,}\n"},
	{codeShellDoesIt, "s=$(echo \"$x\" | tr ' ' '_')\n", "s=${x// /_}\n"},
	{codeShellDoesIt, "s=$(echo \"$x\" | tr '/' '&')\n", "s=${x//\\//\\&}\n"},
	{codeShellDoesIt, "t=$(echo \"$x\" | tr -d '\\n')\n", "t=${x//$'\\n'}\n"},
	{codeShellDoesIt, "t=$(echo \"$x\" | tr -d .)\n", "t=${x//.}\n"},
	{codeShellDoesIt, "k=$(echo \"$x\" | cut -d: -f1)\n", "k=${x%%:*}\n"},
	{codeShellDoesIt, "k=$(echo \"$x\" | cut -f 1 -d '/')\n", "k=${x%%\\/*}\n"},
	{codeShellDoesIt, "v=$(cut -d= -f2- <<< \"$x\")\n", "v=${x#*=}\n"},
	{codeShellDoesIt, "if echo \"$x\" | grep -q ' c'; then echo y; fi\n", "if [[ $x == *\" c\"* ]]; then echo y; fi\n"},
	{codeShellDoesIt, "printf '%s\\n' \"$x\" | grep -qF '.b' && echo y\n", "[[ $x == *\".b\"* ]] && echo y\n"},
	{codeShellDoesIt, "grep -q b <<< \"$x\" && echo y\n", "[[ $x == *\"b\"* ]] && echo y\n"},
	{codeCatSubstitution, "c=$(cat \"$f\")\n", "c=$(<\"$f\")\n"},
}

func TestForkRewrites(t *testing.T) {
	t.Parallel()

	for _, tc := range forkRewrites {
		got, safety := applyFix(t, tc.script, tc.code)
		if got != tc.want || safety != finding.Review {
			t.Errorf("%s %q fixed to %q (%d), want %q (review)", tc.code, tc.script, got, safety, tc.want)
		}
	}
}

func TestForkRewritesAreNotOfferedWhenTheyWouldDiffer(t *testing.T) {
	t.Parallel()

	for _, script := range []string{
		"y=$(echo \"$x\" | sed 's/ *$//')\n",
		"y=$(echo \"$x\" | sed 's/a/&&/g')\n",
		"y=$(echo \"$x\" | sed 's/a/b/2')\n",
		"y=$(echo \"$x\" | sed 's/^a$/b/')\n",
		"y=$(echo $x | sed 's/a/b/')\n",
		"y=$(echo \"$x\" | tr -s ' ')\n",
		"y=$(echo \"$x\" | cut -d: -f2)\n",
		"y=$(echo \"$x\" | cut -c1-3)\n",
		"y=$(basename \"$f\" .txt)\n",
		"y=$(dirname \"$f\")\n",
		"y=$(basename -a \"$f\")\n",
		"y=$(pwd -P)\n",
		"y=$(cat $f)\n",
		"y=$(cat a b)\n",
		"echo \"$x\" | grep -q 'a.b'\n",
		"echo \"$x\" | grep 'ab'\n",
		"echo \"$x\" | grep -qi 'ab'\n",
		"#!/bin/sh\necho \"$x\" | grep -q ab\n",
		"#!/bin/sh\ny=$(echo \"$x\" | tr a-z A-Z)\n",
	} {
		d := findingsFor(script)
		for _, f := range d {
			if (f.Code == codeShellDoesIt || f.Code == codeCatSubstitution || f.Code == 2001) && len(f.Fixes) > 0 {
				t.Errorf("%q: %s offers %q", script, f.Code, f.Fixes[0].Title)
			}
		}
	}
}

func findingsFor(script string) []finding.Finding {
	d := dialect.Detect(nil, dialect.Input{URI: "file:///fix", Text: script})
	return Check(parser.Parse(script, d), nil, Options{Optional: []string{directive.All}})
}

func TestForkRewritesMatchTheShells(t *testing.T) {
	values := []string{"a.b c/d:e=f&g", "abc", "", "path/to/file.tar.gz", "/root", "Hello World", "x=y=z"}
	type pair struct{ script, rewrite, value string }
	batches := map[string][]pair{}
	for _, tc := range forkRewrites {
		if strings.Contains(tc.script, "basename") || strings.Contains(tc.script, "dirname") || strings.Contains(tc.script, "$(cat") {
			continue
		}
		name := referencetest.Bash.Name
		if strings.HasPrefix(tc.script, "#!/bin/zsh") {
			name = referencetest.Zsh.Name
		}
		for _, value := range values {
			batches[name] = append(batches[name], pair{tc.script, tc.want, value})
		}
	}
	for _, sh := range []referencetest.Shell{referencetest.Bash, referencetest.Zsh} {
		sh.Require(t)
		program := func(script, value string) string {
			return "x=" + referencetest.Quote(value) + "\n" + strings.TrimPrefix(script, "#!/bin/zsh\n") + "printf '<%s>' \"$y\" \"$u\" \"$l\" \"$s\" \"$t\" \"$k\" \"$v\" \"$p\"\n"
		}
		pairs := batches[sh.Name]
		scripts := make([]string, 0, 2*len(pairs))
		for _, pr := range pairs {
			scripts = append(scripts, program(pr.script, pr.value), program(pr.rewrite, pr.value))
		}
		outputs := sh.RunEach(t, scripts)
		for i, pr := range pairs {
			if before, after := outputs[2*i], outputs[2*i+1]; before != after {
				t.Errorf("%s with x=%q: %q prints %q, the rewrite %q prints %q", sh.Name, pr.value, pr.script, before, pr.rewrite, after)
			}
		}
	}
}

func TestPatternOptionsInSourcedFilesAreInformational(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		script   string
		severity finding.Severity
		says     string
	}{
		{"#!/bin/zsh\n[[ $1 == ^x ]] && print y\n", finding.SeverityWarning, "so zsh matches it literally"},
		{"# shellcheck shell=zsh\n[[ $1 == ^x ]] && print y\n", finding.SeverityInfo, "unless whatever sources or autoloads this file"},
		{"# shellcheck shell=bash\nrm -- @(a|b)\n", finding.SeverityInfo, "here or in the script that sources this file"},
		{"# shellcheck shell=zsh\nsetopt $opts\n[[ $1 == ^x ]] && print y\n", 0, ""},
	} {
		f, found := finding.Finding{}, false
		for _, g := range findingsFor(tc.script) {
			if g.Code == codePatternNeedsOption {
				f, found = g, true
			}
		}
		if tc.says == "" {
			if found {
				t.Errorf("%q: unexpected %s", tc.script, f.Message)
			}
			continue
		}
		if !found || f.Severity != tc.severity || !strings.Contains(f.Message, tc.says) {
			t.Errorf("%q: got %v %q, want severity %v saying %q", tc.script, f.Severity, f.Message, tc.severity, tc.says)
		}
	}
}
