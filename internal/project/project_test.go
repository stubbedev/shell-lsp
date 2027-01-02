package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stubbedev/shell-lsp/internal/files/editorconfig"
	"github.com/stubbedev/shell-lsp/internal/files/fileuri"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
)

func TestFromEditorConfig(t *testing.T) {
	t.Parallel()

	p, err := FromEditorConfig(editorconfig.Properties{
		"indent_style": "space", "indent_size": "4", "binary_next_line": "TRUE",
		"switch_case_indent": "false", "keep_padding": "true", "ignore": "true",
		"end_of_line": "lf",
	})
	if err != nil {
		t.Fatal(err)
	}
	if *p.Style.Indent != 4 || !*p.Style.BinaryNextLine || *p.Style.SwitchCaseIndent || !*p.Style.KeepPadding ||
		p.Style.Minify != nil || !p.Ignore {
		t.Errorf("project settings = %+v", p)
	}
	for props, want := range map[string]uint{"tab|4": 0, "space|tab": 0, "|8": 8} {
		style, size, _ := strings.Cut(props, "|")
		p, err := FromEditorConfig(editorconfig.Properties{"indent_style": style, "indent_size": size})
		if err != nil || p.Style.Indent == nil || *p.Style.Indent != want {
			t.Errorf("indent %s = %v, %v; want %d", props, p.Style.Indent, err, want)
		}
	}
	if p, err := FromEditorConfig(editorconfig.Properties{"indent_style": "space"}); err != nil || p.Style.Indent != nil {
		t.Errorf("space without a size = %v, %v; want the editor's size", p.Style.Indent, err)
	}
	for _, bad := range []editorconfig.Properties{
		{"indent_size": "lots"}, {"indent_style": "wavy"}, {"simplify": "yes"}, {"ignore": "1"},
	} {
		if _, err := FromEditorConfig(bad); err == nil {
			t.Errorf("%v was accepted", bad)
		}
	}
}

func TestShellVariantRanksBelowTheForcedDialect(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, editorconfig.FileName), []byte("root = true\n[*]\nshell_variant = zsh\n[[zsh]]\nminify = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	resolver := editorconfig.NewResolver(os.ReadFile, time.Now, time.Second)
	script := filepath.Join(dir, "a.sh")
	in := dialect.Input{URI: fileuri.FromPath(script), Text: "#!/bin/bash\necho\n"}
	r, err := Resolve(resolver, script, nil, in)
	if err != nil || r.Dialect != dialect.Zsh || r.Source != dialect.SourceEditorConfig || r.Evidence != "zsh" {
		t.Errorf("resolution = %+v, %v; want zsh from shell_variant", r, err)
	}
	if r.Settings.Style.Minify != nil {
		t.Error("a [[zsh]] section applied to a script detected as bash")
	}
	if r, _ := Resolve(resolver, script, dialect.Forced(dialect.Ksh.Shell(), dialect.SourceOverride), in); r.Dialect != dialect.Ksh {
		t.Errorf("dialect = %v; the forced dialect must win", r.Dialect)
	}
}

func TestOnlyAnUnknownShellKeepsAScriptFromBeingRead(t *testing.T) {
	t.Parallel()

	resolver := editorconfig.NewResolver(os.ReadFile, time.Now, time.Second)
	for _, tc := range []struct {
		settings          string
		want              dialect.Dialect
		detects, resolves bool
	}{
		{"shell_variant = zsh\nsimplify = true\n", dialect.Zsh, true, true},
		{"shell_variant = zsh\nsimplify = yes\n", dialect.Zsh, true, false},
		{"shell_variant = fish\n", dialect.Bash, false, false},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, editorconfig.FileName), []byte("root = true\n[*]\n"+tc.settings), 0o600); err != nil {
			t.Fatal(err)
		}
		script := filepath.Join(dir, "a.sh")
		in := dialect.Input{URI: fileuri.FromPath(script), Text: "#!/bin/bash\n"}
		if d, err := Detect(resolver, script, nil, in); d.Dialect != tc.want || (err == nil) != tc.detects {
			t.Errorf("%q: Detect = %v, %v; want %v", tc.settings, d.Dialect, err, tc.want)
		}
		if r, err := Resolve(resolver, script, nil, in); r.Dialect != tc.want || (err == nil) != tc.resolves {
			t.Errorf("%q: Resolve = %v, %v; want %v", tc.settings, r.Dialect, err, tc.want)
		}
	}
}

func TestShellVariantKeepsTheFlavor(t *testing.T) {
	t.Parallel()

	resolver := editorconfig.NewResolver(os.ReadFile, time.Now, time.Second)
	ksh93, ok := dialect.ShellFromName("ksh93")
	if !ok {
		t.Fatal("ksh93 is not a shell name")
	}
	for _, tc := range []struct {
		variant, name, text string
		want                dialect.Shell
	}{
		{"mksh", "a.sh", "echo\n", dialect.FlavorMksh.Shell()},
		{"bats", "a.sh", "echo\n", dialect.FlavorBats.Shell()},
		{"ksh", "a.ksh", "#!/bin/mksh\necho\n", dialect.FlavorMksh.Shell()},
		{"ksh93", "a.ksh", "#!/bin/mksh\necho\n", ksh93},
		{"bash", "a.bats", "@test x {\n}\n", dialect.FlavorBats.Shell()},
		{"sh", "a.sh", "#!/usr/bin/env bats\n", dialect.Posix.Shell()},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, editorconfig.FileName), []byte("root = true\n[*]\nshell_variant = "+tc.variant+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		script := filepath.Join(dir, tc.name)
		r, err := Resolve(resolver, script, nil, dialect.Input{URI: fileuri.FromPath(script), Text: tc.text})
		if err != nil || r.Shell != tc.want || r.Source != dialect.SourceEditorConfig || r.Evidence != tc.variant {
			t.Errorf("shell_variant = %s on %s %q: resolution = %+v, %v; want %s", tc.variant, tc.name, tc.text, r.Detection, err, tc.want.Name())
		}
	}
}

func TestResolveReportsWhetherAnythingNamedTheShell(t *testing.T) {
	t.Parallel()

	resolver := editorconfig.NewResolver(os.ReadFile, time.Now, time.Second)
	dir := t.TempDir()
	for name, want := range map[string]bool{"script": false, "script.bash": true} {
		path := filepath.Join(dir, name)
		r, err := Resolve(resolver, path, nil, dialect.Input{URI: fileuri.FromPath(path), Text: "echo hi\n"})
		if err != nil || r.Named() != want || r.Dialect != dialect.Bash {
			t.Errorf("%s: resolution = %+v, %v; want named=%v", name, r, err, want)
		}
	}
}
