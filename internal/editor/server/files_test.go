package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/editor/protocol/jsonrpc"
	"github.com/stubbedev/shell-lsp/internal/editor/protocol/lsp"
	"github.com/stubbedev/shell-lsp/internal/files/fileuri"
	"github.com/stubbedev/shell-lsp/internal/files/platform"
	"github.com/stubbedev/shell-lsp/internal/files/workspace"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
)

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()

	for name, text := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestConfigurationPullPerFolder(t *testing.T) {
	t.Parallel()

	a, b := t.TempDir(), t.TempDir()
	c, _ := startClient(t, `{"workspaceFolders": [{"uri": "`+fileuri.FromPath(a)+`", "name": "a"}, {"uri": "`+fileuri.FromPath(b)+`", "name": "b"}],
		"capabilities": {"textDocument": {"diagnostic": {}}, "workspace": {"configuration": true, "didChangeWatchedFiles": {"dynamicRegistration": true}, "didChangeConfiguration": {"dynamicRegistration": true}}}}`)
	c.notify("initialized", `{}`)

	request := c.await("workspace/configuration", func(m *jsonrpc.Message) bool { return m.IsRequest() && m.Method == "workspace/configuration" })
	var params configurationParams
	if err := json.Unmarshal(request.Params, &params); err != nil {
		t.Fatal(err)
	}
	if len(params.Items) != 3 || params.Items[1].ScopeURI != fileuri.FromPath(a) {
		t.Fatalf("configuration items = %+v", params.Items)
	}
	if err := c.conn.Reply(request.ID, []any{nil, map[string]any{"dialect": "zsh"}, nil}, nil); err != nil {
		t.Fatal(err)
	}
	registered := c.answerServerRequest("client/registerCapability")
	if !strings.Contains(string(registered), `"workspace/didChangeWatchedFiles"`) {
		t.Errorf("registration = %s", registered)
	}
	for _, glob := range workspace.WatchGlobs() {
		if !strings.Contains(string(registered), `{"globPattern":"`+glob+`"}`) {
			t.Errorf("registration does not watch %s: %s", glob, registered)
		}
	}
	if !strings.Contains(string(registered), `{"id":"shell-lsp/configuration","method":"workspace/didChangeConfiguration","registerOptions":{"section":"shellLsp"}}`) {
		t.Errorf("settings changes are not registered for the shellLsp section: %s", registered)
	}

	uriA := fileuri.FromPath(filepath.Join(a, "x.sh"))
	uriB := fileuri.FromPath(filepath.Join(b, "x.sh"))
	c.notify("textDocument/didOpen", openParams(uriA, "echo $1\n"))
	c.notify("textDocument/didOpen", openParams(uriB, "echo $1\n"))
	splits := func(d lsp.Diagnostic) bool { return d.Code == "SC2086" }
	deadline := 0
	for {
		reportA := decodeResult[lsp.FullDocumentDiagnosticReport](t, c.call("textDocument/diagnostic", `{"textDocument": {"uri": "`+uriA+`"}}`))
		if slices.ContainsFunc(reportA.Items, splits) {
			deadline++
			if deadline > 200 {
				t.Fatalf("folder a never switched to zsh: %+v", reportA.Items)
			}
			continue
		}
		break
	}
	reportB := decodeResult[lsp.FullDocumentDiagnosticReport](t, c.call("textDocument/diagnostic", `{"textDocument": {"uri": "`+uriB+`"}}`))
	if !slices.ContainsFunc(reportB.Items, splits) {
		t.Errorf("folder b (POSIX sh) did not warn about word splitting: %+v", reportB.Items)
	}
}

func TestShebangRewriteKeepsSlashes(t *testing.T) {
	t.Parallel()

	tree := parser.Parse("#!/bin/sh -e\necho\n", dialect.Posix)
	edit, ok := shebangRewrite(tree, filepath.Join("lib", "x.sh"), filepath.Join("lib", "x.bash"))
	if !ok || edit.NewText != "#!/bin/bash -e" {
		t.Errorf("shebangRewrite = %+v, %v; want #!/bin/bash -e", edit, ok)
	}
}

func TestShebangRewriteFollowsTheNewExtension(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		shebang, from, to, want string
	}{
		{"#!/bin/zsh", "x.zsh", "x.bash", "#!/bin/bash"},
		{"#!/bin/sh", "x", "x.bash", "#!/bin/bash"},
		{"#!/bin/bash", "x.sh", "x.ksh", "#!/bin/ksh"},
		{"#!/bin/zsh", "x.bash", "x.dash", ""},
		{"#!/bin/bash", "x.sh", "x.bash", ""},
		{"#!/bin/bash", "x.bash", "x.sh", ""},
		{"echo", "x.sh", "x.bash", ""},
	} {
		edit, ok := shebangRewrite(parser.Parse(c.shebang+"\n", dialect.Bash), c.from, c.to)
		if got := map[bool]string{true: edit.NewText}[ok]; got != c.want {
			t.Errorf("rename %s to %s with %q rewrites the shebang to %q, want %q", c.from, c.to, c.shebang, got, c.want)
		}
	}
}

func TestWillRenameFilesRewritesSources(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"main.sh":        "#!/bin/sh\n. ./lib/util.sh\nsource \"$HOME/x.sh\"\n",
		"lib/util.sh":    "#!/usr/bin/env -S sh -e\nutil() { :; }\n",
		"bin/runner.sh":  "source ../lib/util.sh\n",
		"other/plain.sh": "echo unrelated\n",
	})
	c, _ := startClient(t, `{"rootUri": "`+fileuri.FromPath(root)+`", "capabilities": {"textDocument": {"diagnostic": {}}, "workspace": {"workspaceEdit": {"documentChanges": true}}}}`)

	oldURI := fileuri.FromPath(filepath.Join(root, "lib/util.sh"))
	newURI := fileuri.FromPath(filepath.Join(root, "shared/util.bash"))
	edit := decodeResult[lsp.WorkspaceEdit](t, c.call("workspace/willRenameFiles", `{"files": [{"oldUri": "`+oldURI+`", "newUri": "`+newURI+`"}]}`))
	got := map[string][]string{}
	for _, change := range edit.DocumentChanges {
		rel, _ := filepath.Rel(root, mustPath(t, change.TextDocument.URI))
		for _, e := range change.Edits {
			got[filepath.ToSlash(rel)] = append(got[filepath.ToSlash(rel)], e.NewText)
		}
	}
	want := map[string][]string{
		"main.sh":       {"./shared/util.bash"},
		"bin/runner.sh": {"../shared/util.bash"},
		"lib/util.sh":   {"#!/usr/bin/env -S bash -e"},
	}
	if len(got) != len(want) {
		t.Fatalf("edits = %v, want %v", got, want)
	}
	for file, texts := range want {
		if strings.Join(got[file], "|") != strings.Join(texts, "|") {
			t.Errorf("%s edits = %v, want %v", file, got[file], texts)
		}
	}

	dirEdit := decodeResult[lsp.WorkspaceEdit](t, c.call("workspace/willRenameFiles", `{"files": [{"oldUri": "`+fileuri.FromPath(filepath.Join(root, "bin"))+`", "newUri": "`+fileuri.FromPath(filepath.Join(root, "tools/bin"))+`"}]}`))
	if len(dirEdit.DocumentChanges) != 1 || dirEdit.DocumentChanges[0].Edits[0].NewText != "../../lib/util.sh" {
		t.Errorf("directory move edits = %+v", dirEdit)
	}
	none := c.call("workspace/willRenameFiles", `{"files": [{"oldUri": "`+fileuri.FromPath(filepath.Join(root, "other/plain.sh"))+`", "newUri": "`+fileuri.FromPath(filepath.Join(root, "other/renamed.sh"))+`"}]}`)
	if string(none.Result) != "null" {
		t.Errorf("unreferenced rename = %s", none.Result)
	}
}

func TestWorkspaceFolderChanges(t *testing.T) {
	t.Parallel()

	first, second := t.TempDir(), t.TempDir()
	writeFiles(t, second, map[string]string{"tool.sh": "added_folder_fn() { :; }\n"})
	c, _ := startClient(t, `{"rootUri": "`+fileuri.FromPath(first)+`", "capabilities": {"textDocument": {"diagnostic": {}}}}`)
	before := decodeResult[[]lsp.SymbolInformation](t, c.call("workspace/symbol", `{"query": "added_folder"}`))
	if len(before) != 0 {
		t.Fatalf("symbols before adding the folder = %+v", before)
	}
	c.notify("workspace/didChangeWorkspaceFolders", `{"event": {"added": [{"uri": "`+fileuri.FromPath(second)+`", "name": "second"}], "removed": [{"uri": "`+fileuri.FromPath(first)+`", "name": "first"}]}}`)
	after := decodeResult[[]lsp.SymbolInformation](t, c.call("workspace/symbol", `{"query": "added_folder"}`))
	if len(after) != 1 || after[0].Name != "added_folder_fn" {
		t.Errorf("symbols after adding the folder = %+v", after)
	}
}

func mustPath(t *testing.T, uri string) string {
	t.Helper()

	path, err := fileuri.ToPath(uri)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAFullInvalidationRereadsTheGitConfigurationOfBakeFiles(t *testing.T) {
	t.Parallel()

	const bakeFile = "target \"t\" {\n  context = \"../build\"\n  contexts = { %s = \"x\" }\n}\n"
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"home/.gitconfig":                "[core]\n\texcludesFile = ~/first\n",
		"home/first":                     "generated/\n",
		"home/second":                    "vendored/\n",
		"repo/.git/HEAD":                 "ref: refs/heads/main\n",
		"repo/.git/objects/info/packs":   "",
		"repo/.git/refs/heads/main":      "0123456789abcdef0123456789abcdef01234567\n",
		"repo/build/Dockerfile":          "FROM base\n",
		"repo/generated/docker-bake.hcl": strings.ReplaceAll(bakeFile, "%s", "generated"),
		"repo/vendored/docker-bake.hcl":  strings.ReplaceAll(bakeFile, "%s", "vendored"),
	})
	process := Process{Home: filepath.Join(dir, "home")}
	srv := New(jsonrpc.NewConn(nil, nil), "test", process)
	srv.configs.hadolint = newProjectFiles(platform.UserDirs{}, process.git()).hadolint
	build := filepath.Join(dir, "repo", "build")
	contexts := func() []string {
		t.Helper()
		cfg, _, err := srv.configs.hadolint.Nearest(build)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for name := range cfg.Bake.Dockerfiles.Of(filepath.Join(build, "Dockerfile")) {
			names = append(names, name)
		}
		return names
	}
	if got := contexts(); !slices.Equal(got, []string{"vendored"}) {
		t.Fatalf("bake contexts = %v, want [vendored]", got)
	}
	writeFiles(t, dir, map[string]string{"home/.gitconfig": "[core]\n\texcludesFile = ~/second\n"})
	if err := srv.handleFilesChanged(t.Context(), lsp.FileOperationsParams{}); err != nil {
		t.Fatal(err)
	}
	if got := contexts(); !slices.Equal(got, []string{"generated"}) {
		t.Errorf("bake contexts after a full invalidation = %v, want [generated]", got)
	}
}

func TestAFullInvalidationRereadsEveryConfigurationFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	flake := filepath.Join(dir, "flake.nix")
	const flakeText = "{ outputs = { self }: { }; }\n"
	srv := New(jsonrpc.NewConn(nil, nil), "test", Process{Home: filepath.Join(dir, "home")})
	for _, tt := range []struct {
		file, broken, fixed string
		load                func() error
	}{
		{".editorconfig", "not a property\n", "root = true\n", func() error {
			_, err := srv.configs.editorconfig.Properties(filepath.Join(dir, "x.sh"), nil)
			return err
		}},
		{".shellcheckrc", "not a setting\n", "disable=SC2034\n", func() error {
			_, _, err := srv.configs.shellcheckrc.Nearest(dir)
			return err
		}},
		{"statix.toml", "disabled = [\n", "disabled = []\n", func() error {
			_, err := srv.configs.statix.ExcludedFor(filepath.Join(dir, "x.nix"))
			return err
		}},
		{"flake.lock", "{", `{"nodes": {"root": {}}, "root": "root", "version": 7}`, func() error {
			_, err := srv.configs.flakeLocks.FindingsFor(flake, flakeText, finding.CodeSet{})
			return err
		}},
	} {
		writeFiles(t, dir, map[string]string{tt.file: tt.broken})
		if err := tt.load(); err == nil {
			t.Fatalf("%s: a broken file loaded without an error", tt.file)
		}
		writeFiles(t, dir, map[string]string{tt.file: tt.fixed})
		if err := srv.handleFilesChanged(t.Context(), lsp.FileOperationsParams{}); err != nil {
			t.Fatal(err)
		}
		if err := tt.load(); err != nil {
			t.Errorf("%s after it was fixed and a full invalidation: %v", tt.file, err)
		}
	}
}
