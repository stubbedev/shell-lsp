package lint

import (
	"strings"
	"sync"

	"github.com/stubbedev/shell-lsp/docs"
	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/rule"
)

type CodeInfo struct {
	Code     finding.Code
	Severity finding.Severity
	Optional string
	Summary  string
	Minimal  bool
	Example  string
}

func Describe(code finding.Code) (CodeInfo, bool) {
	m, ok := catalog[code]
	if !ok {
		return CodeInfo{}, false
	}
	info := CodeInfo{Code: code, Severity: m.Severity, Optional: m.Optional.String(), Summary: m.Summary, Minimal: rule.KeptByMinimal(m.Severity, m.Bug)}
	if code.Native() {
		doc := nativeDocs()[code]
		info.Summary, info.Example = doc.summary, doc.example
	}
	return info, true
}

func Catalog() []CodeInfo {
	codes := Codes()
	out := make([]CodeInfo, len(codes))
	for i, code := range codes {
		out[i], _ = Describe(code)
	}
	return out
}

const (
	sectionPrefix = "\n## "
	bold          = "**"
	fence         = "```"
)

var exampleLanguages = []string{"bash", "just", "make"}

type nativeDoc struct {
	summary string
	example string
}

var nativeDocs = sync.OnceValue(func() map[finding.Code]nativeDoc {
	out := map[finding.Code]nativeDoc{}
	for _, section := range strings.Split(docs.Rules, sectionPrefix)[1:] {
		heading, body, _ := strings.Cut(section, "\n")
		code, err := finding.ParseCode(heading)
		if err != nil || !code.Native() {
			continue
		}
		summary, ok := strings.CutPrefix(strings.TrimSpace(body), bold)
		if !ok {
			continue
		}
		text, _, closed := strings.Cut(summary, bold)
		if !closed {
			continue
		}
		doc := nativeDoc{summary: strings.TrimSpace(text)}
		if block, found := firstExample(body); found {
			doc.example, _, _ = strings.Cut(block, fence)
			doc.example = strings.TrimSuffix(doc.example, "\n")
		}
		out[code] = doc
	}
	return out
})

func firstExample(body string) (string, bool) {
	at, found := -1, ""
	for _, lang := range exampleLanguages {
		open := fence + lang + "\n"
		if i := strings.Index(body, open); i >= 0 && (at < 0 || i < at) {
			at, found = i, body[i+len(open):]
		}
	}
	return found, at >= 0
}
