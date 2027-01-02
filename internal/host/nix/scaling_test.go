package nix

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/host/model"
	"github.com/stubbedev/shell-lsp/internal/testkit/scalingtest"
)

func numbered(n int, piece string) string {
	var sb strings.Builder
	for i := range n {
		sb.WriteString(strings.ReplaceAll(piece, "#", strconv.Itoa(i)))
	}
	return sb.String()
}

func dottedPath(n int) string { return strings.TrimSuffix(numbered(n, "a#."), ".") }

func TestExpectTimeGrowsLinearlyWithNestedWiths(t *testing.T) {
	scalingtest.Linear(t, "reading a name in nested withs", 10, func(n int) func() {
		src := strings.Repeat("with a; ", n) + "b"
		a := Analyze(src)
		return func() { a.Expect(len(src)) }
	})
}

func TestAnalysisAndLinkingGrowLinearly(t *testing.T) {
	for _, tt := range []struct {
		name string
		base int
		src  func(n int) string
	}{
		{"nested withs", 64, func(n int) string { return strings.Repeat("with a; ", n) + "b" }},
		{"nested withs of bound names", 64, func(n int) string { return "{ " + numbered(n, "a#, ") + "z }: " + numbered(n, "with a#; ") + "b" }},
		{"names read below many withs", 64, func(n int) string {
			return "{ a }: " + strings.Repeat("with a; [ b (", n) + "c" + strings.Repeat(") ]", n)
		}},
		{"unread formals with defaults", 128, func(n int) string { return "{ z, " + numbered(n, "a# ? z, ") + "y }: y" }},
		{"defaults that each read the formal before", 128, func(n int) string {
			formals := make([]string, n)
			for i := range formals {
				formals[i] = fmt.Sprintf("a%d ? a%d", i+1, i)
			}
			return fmt.Sprintf("{ a0 ? 0, %s, unread ? 0 }: a%d", strings.Join(formals, ", "), n)
		}},
		{"scripts of services in one set", 64, func(n int) string {
			return "{\n" + numbered(n, "systemd.services.s#.script = ''\n  echo #\n'';\n") + "}"
		}},
		{"repeated phases of one derivation", 64, func(n int) string {
			return "stdenv.mkDerivation {\n" + strings.Repeat("buildPhase = ''\n  make\n'';\n", n) + "}"
		}},
		{"a phase joined of many strings", 64, func(n int) string {
			return "stdenv.mkDerivation { buildPhase = \"x\"" + strings.Repeat(" + \"make\\n\"", n) + "; }"
		}},
		{"undefined names", 64, func(n int) string { return "{ a }: [ " + strings.Repeat("undefined ", n) + "]" }},
		{"names read through many sets in withs", 200, func(n int) string {
			return numbered(n, "with { a# = 1; }; ") + "[ " + strings.Repeat("a0 ", n) + numbered(n, "(b# 1) ") + "]"
		}},
		{"an inherit of many unread names", 256, func(n int) string { return "{ p }: let inherit (p) " + numbered(n, "a# ") + "; in a1" }},
		{"names passed as files", 256, func(n int) string {
			return "{ stdenv }: stdenv.mkDerivation {\n" + numbered(n, "v# = \"#\";\n") + "passAsFile = [" + numbered(n, " \"v#\"") + " ];\nbuildPhase = ''\n echo $v1Path\n''; }"
		}},
		{"a long path", 1024, func(n int) string { return "{ x }: x." + dottedPath(n) }},
		{"a function mapped over many attributes", 1024, func(n int) string {
			return "{ lib }: lib.mapAttrs (n: v: v.x) {\n" + numbered(n, "a# = { x = #; };\n") + "}"
		}},
		{"many calls of a function with many formals", 128, func(n int) string {
			return "let f = {" + numbered(n, " a#,") + " z }: z; in [ " + numbered(n, "(f { a# = 1; }) ") + "]"
		}},
		{"dead bindings on one line", 256, func(n int) string { return "{ z }: let " + numbered(n, "a# = z; ") + "in z" }},
	} {
		scalingtest.Linear(t, tt.name, tt.base, func(n int) func() {
			src := tt.src(n)
			return func() { Unlinked(Analyze(src).Index, "", "") }
		})
	}
}

func TestRequestsGrowLinearly(t *testing.T) {
	complete := func(src string) func() {
		at := strings.LastIndex(src, "a1") + len("a1")
		return func() { Complete(src, at, NoFiles, NoEvaluation) }
	}
	rename := func(src string) func() {
		ix := Analyze(src).Index
		last := len(ix.Symbols) - 1
		return func() {
			ix.Renames.Conflict(last, "fresh")
			ix.Renames.Conflict(last, "b7")
		}
	}
	projectRename := func(src string) func() {
		ix := Analyze(src).Index
		return func() {
			p := Unlinked(ix, "", "")
			for _, i := range []int{1, len(ix.Symbols) / 2, len(ix.Symbols) - 1} {
				p.Refusal(0, i)
				p.Conflict(0, i, "fresh")
			}
		}
	}
	homes := func(src string) func() {
		ix := Analyze(src).Index
		return func() {
			p := Unlinked(ix, "", "")
			for _, r := range ix.Refs {
				p.Homes(0, r.Scope, r.Name)
			}
			p.Refusal(0, 0)
		}
	}
	refactor := func(marker string) func(src string) func() {
		return func(src string) func() {
			d := Analyze(src).Document()
			at := strings.LastIndex(src, marker)
			return func() {
				d.Refactorings(model.Span{Start: at, End: at})
				d.Refactorings(model.Span{Start: at, End: at + len(marker)})
			}
		}
	}
	for _, tt := range []struct {
		name    string
		base    int
		src     func(n int) string
		prepare func(src string) func()
	}{
		{"completing a name of a long inherit", 256, func(n int) string {
			return "{ p }: let inherit (p)\n" + numbered(n, "b#\n") + "a1; in [\n" + numbered(n, "b#\n") + "a1 ]"
		}, complete},
		{"completing in a long path", 1024, func(n int) string { return "{ " + dottedPath(n) + ".a1 = 1; }" }, complete},
		{"completing below many withs of one set", 128, func(n int) string {
			return "let s = {\n" + numbered(n, "s# = 1;\n") + "}; in " + strings.Repeat("with s; ", n) + "[ " + numbered(n, "b# ") + "a1 ]"
		}, complete},
		{"renaming what many withs open", 250, func(n int) string { return "{ p }: " + strings.Repeat("with p; ", n) + "[ b ]" }, rename},
		{"renaming an option of many modules", 512, func(n int) string {
			return "{ nixpkgs }: nixpkgs.lib.nixosSystem { modules = [\n" + numbered(n, "{ services.s#.enable = true; }\n") + "({ config, ... }: { a = config.services.s1.enable; }) ]; }"
		}, projectRename},
		{"names selected from many updates", 128, func(n int) string {
			return "let x = {" + numbered(n, " a# = #;") + "}" + numbered(n, " // { a# = #; }\n") + "; in [" + numbered(n, " x.a#") + " ]"
		}, homes},
		{"names selected from updates built up in a let", 128, func(n int) string {
			return "let x0 = { };\n" + numbered(n, "y# = #;\n") + updatesInLet(n) + "in [" + numbered(n, " x#.a0") + " ]"
		}, projectRename},
		{"converting a with beside many others", 250, func(n int) string {
			return "{ p }: [ (" + strings.Repeat("with p; ", n) + "[ " + numbered(n, "b# ") + "]) (with p; c) ]"
		}, refactor("with")},
		{"refactoring a formal read beside many", 1024, func(n int) string {
			return "let f = {\n" + numbered(n, "a#,\n") + "z }: z; in f {\n" + numbered(n, "a# = #;\n") + " z = 1; }"
		}, refactor("z; in")},
		{"extracting beside many extracted names", 256, func(n int) string { return "{ extracted = 1;" + numbered(n, "extracted# = 1;\n") + "a = 1 + 2; }" }, refactor("1 + 2")},
	} {
		scalingtest.Linear(t, tt.name, tt.base, func(n int) func() { return tt.prepare(tt.src(n)) })
	}
}

func updatesInLet(n int) string {
	var sb strings.Builder
	for i := range n {
		fmt.Fprintf(&sb, "x%d = x%d // { a%d = %d; };\n", i+1, i, i, i)
	}
	return sb.String()
}
