package server

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/files/fileuri"
	"github.com/stubbedev/shell-lsp/internal/protocol/lsp"
	"github.com/stubbedev/shell-lsp/internal/testkit/scalingtest"
)

func TestRequestsTakeTimeLinearInTheDocument(t *testing.T) {
	documents := []struct {
		name     string
		file     string
		head     string
		unit     string
		tail     string
		requests []string
	}{
		{"embedded scripts", "Makefile", "", "include missing%d.mk\nt%[1]d: gone%[1]d\n\t@f%[1]d() { echo `ls $$x`; }; f%[1]d\n", "", []string{"documentSymbol", "documentLink", "semanticTokens/full", "semanticTokens/range", "codeAction", "completion"}},
		{"statements", "script.sh", "", "v%d=é; echo $v%[1]d\n", "", []string{"documentSymbol", "semanticTokens/full", "codeAction", "hover", "completion", "inlayHint"}},
		{"here-documents of one script", "default.nix", "{ pkgs, v }: pkgs.writeShellScript \"x\" ''\n", "  cat <<EOF # json\n  ${v} %d\n  EOF\n  ${pkgs.jq}/bin/jq .a%[1]d\n", "''\n", []string{"documentSymbol", "semanticTokens/full", "codeAction", "hover"}},
		{"words of one line", "line.sh", "echo", " é$v \"$w%d\"", "", []string{"semanticTokens/full", "codeAction", "hover", "documentHighlight"}},
	}
	for _, document := range documents {
		for _, request := range document.requests {
			t.Run(document.name+"/"+request, func(t *testing.T) {
				scalingtest.Linear(t, request+" over "+document.name, 25, func(n int) func() {
					root := t.TempDir()
					uri := fileuri.FromPath(filepath.Join(root, document.file))
					var text strings.Builder
					text.WriteString(document.head)
					for i := range n {
						fmt.Fprintf(&text, document.unit, i)
					}
					text.WriteString(document.tail)
					c, _ := startClient(t, `{"rootUri": "`+fileuri.FromPath(root)+`", "capabilities": {"textDocument": {"diagnostic": {}}}}`)
					c.notify("textDocument/didOpen", openParams(uri, text.String()))
					report := c.result[struct {
						Items []lsp.Diagnostic `json:"items"`
					}]("textDocument/diagnostic", `{"textDocument": {"uri": "`+uri+`"}}`)
					end := lsp.Position{Line: uint32(strings.Count(text.String(), "\n"))}
					params, err := json.Marshal(struct {
						lsp.CodeActionParams
						Position lsp.Position `json:"position"`
					}{lsp.CodeActionParams{TextDocument: lsp.TextDocumentIdentifier{URI: uri}, Range: lsp.Range{End: end}, Context: lsp.CodeActionContext{Diagnostics: report.Items}}, lsp.Position{Line: end.Line / 2, Character: 1}})
					if err != nil {
						t.Fatal(err)
					}
					return func() { c.call("textDocument/"+request, string(params)) }
				})
			})
		}
	}
}
