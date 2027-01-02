package server

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/files/fileuri"
	"github.com/stubbedev/shell-lsp/internal/host"
	"github.com/stubbedev/shell-lsp/internal/project/hostnav"
)

func TestImportGraphFollowsIncludesNotKeystrokes(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"one.mk": "X := 1\n", "two.mk": "X := 2\n"})
	uri := fileuri.FromPath(filepath.Join(root, "Makefile"))
	c, srv := startClient(t, `{"rootUri": "`+fileuri.FromPath(root)+`", "capabilities": {}}`)
	c.notify("textDocument/didOpen", openLanguageParams(uri, "makefile", "include one.mk\nall:\n\techo a\n"))
	version := 1
	replace := func(text string) *hostnav.Graph {
		t.Helper()
		version++
		c.notify("textDocument/didChange", fmt.Sprintf(`{"textDocument": {"uri": %q, "version": %d}, "contentChanges": [{"text": %q}]}`, uri, version, text))
		c.call("textDocument/documentSymbol", `{"textDocument": {"uri": "`+uri+`"}}`)
		docs := srv.docs.View()
		graph, err := srv.hostEnv(docs, host.Make).Graph(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return graph
	}
	before := replace("include one.mk\nall:\n\techo b\n")
	if after := replace("include one.mk\nall:\n\techo bc\n"); after != before {
		t.Error("editing a recipe rebuilt the import graph")
	}
	if after := replace("include two.mk\nall:\n\techo bc\n"); after == before {
		t.Error("the import graph kept an include that was replaced")
	}
}
