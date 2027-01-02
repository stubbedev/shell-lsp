package hover

import (
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/shell/lint"
)

func CodeDoc(info lint.CodeInfo) string {
	return codeHeader(info) + "\n\n" + references(info.Code)
}

func codeHeader(info lint.CodeInfo) string {
	var sb strings.Builder
	sb.WriteString("**" + info.Code.String() + "** · " + info.Severity.String())
	if info.Optional != "" {
		sb.WriteString(" · optional, turned on with `enable=" + info.Optional + "`")
	} else if !info.Minimal {
		sb.WriteString(" · hidden by the `minimal` profile")
	}
	if info.Summary != "" {
		sb.WriteString("\n\n" + info.Summary)
	}
	return sb.String()
}

func references(code finding.Code) string {
	links := "[" + code.String() + " in the shell-lsp " + docsPage(code) + "](" + code.Docs() + ")"
	if wiki, ok := code.Wiki(); ok {
		links += " · [" + wiki.Name + "](" + wiki.URL + ")"
	}
	return links
}

func docsPage(code finding.Code) string {
	if code.Native() {
		return "rules"
	}
	return "checks"
}

func referenceTitle(code finding.Code) string {
	if wiki, ok := code.Wiki(); ok {
		return code.String() + " on the " + wiki.Name
	}
	return code.String() + " in the shell-lsp rules"
}
