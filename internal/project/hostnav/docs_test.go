package hostnav

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stubbedev/shell-lsp/docs"
	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/hostcheck"
	"github.com/stubbedev/shell-lsp/internal/host/nix"
)

var documentedCode = regexp.MustCompile(`#\s+(SL\d{4})\b`)

type docLanguage struct {
	fence, file string
	marks       func(example string) map[int]string
}

func trailingMarks(example string) map[int]string {
	out := map[int]string{}
	for n, line := range strings.Split(example, "\n") {
		if m := documentedCode.FindStringSubmatch(line); m != nil {
			out[n+1] = m[1]
		}
	}
	return out
}

func precedingMarks(example string) map[int]string {
	out := map[int]string{}
	lines := strings.Split(example, "\n")
	for n, line := range lines {
		m := documentedCode.FindStringSubmatch(line)
		if m == nil || !strings.HasPrefix(line, "#") {
			continue
		}
		next := n + 1
		for next < len(lines) && strings.HasPrefix(lines[next], "#") {
			next++
		}
		out[next+1] = m[1]
	}
	return out
}

func docLanguageOf(code finding.Code) docLanguage {
	switch {
	case code.Just():
		return docLanguage{fence: "just", file: "justfile", marks: trailingMarks}
	case code.Make():
		return docLanguage{fence: "make", file: "Makefile", marks: trailingMarks}
	case code.Nix():
		return docLanguage{fence: "nix", file: "default.nix", marks: trailingMarks}
	case code.HCL():
		return docLanguage{fence: "hcl", file: "docker-bake.hcl", marks: trailingMarks}
	}
	return docLanguage{fence: "dockerfile", file: "Dockerfile", marks: precedingMarks}
}

var documentedLock = nix.NewLockFiles(func(string) ([]byte, error) {
	return []byte(`{"root": "root", "version": 7, "nodes": {
		"root": {"inputs": {"a": "a", "b": "b", "nixpkgs": "nixpkgs"}},
		"a": {"inputs": {"nixpkgs": "nixpkgs_2"}},
		"b": {},
		"nixpkgs": {},
		"nixpkgs_2": {}
	}}`), nil
}, time.Now, time.Hour)

func TestRulesDocHostExamplesReportTheirCodes(t *testing.T) {
	t.Parallel()

	examples := 0
	for _, section := range strings.Split(docs.Rules, "\n## ")[1:] {
		heading, body, _ := strings.Cut(section, "\n")
		code, err := finding.ParseCode(heading)
		if err != nil || !code.Host() {
			continue
		}
		language := docLanguageOf(code)
		blocks := strings.Split(body, "```"+language.fence+"\n")[1:]
		if len(blocks) == 0 {
			t.Errorf("%s has no ```%s example", heading, language.fence)
		}
		for i, block := range blocks {
			examples++
			example, _, _ := strings.Cut(block, "```")
			found := map[int][]string{}
			findings := findingsAlone(t, language.file)(example)
			if code == hostcheck.CodeNixUnescapedAntiquotation {
				findings = append(findings, nix.UnescapedAntiquotationFindings(example)...)
			}
			if code.Nix() {
				findings = append(findings, nix.OptionalLintFindings(example, finding.CodesOf(nix.OptionalLintCodes()...))...)
				locked, err := documentedLock.FindingsFor("/w/flake.nix", example, finding.CodesOf(hostcheck.CodeNixMissingNixpkgsFollows))
				if err != nil {
					t.Fatal(err)
				}
				findings = append(findings, locked...)
			}
			for _, f := range findings {
				line := strings.Count(example[:f.Span.Start], "\n") + 1
				found[line] = append(found[line], f.Code.String())
			}
			marks := language.marks(example)
			if len(marks) == 0 {
				t.Errorf("%s example %d marks no line with its code", heading, i+1)
			}
			for line, want := range marks {
				if !slices.Contains(found[line], want) {
					t.Errorf("%s example %d line %d reports %v, not %s", heading, i+1, line, found[line], want)
				}
			}
		}
	}
	if examples == 0 {
		t.Fatal("docs/rules.md has no host examples")
	}
}
