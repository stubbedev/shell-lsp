package nix

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/hostcheck"
	"github.com/stubbedev/shell-lsp/internal/host/model"
	"github.com/stubbedev/shell-lsp/internal/host/nix/scope"
	"github.com/stubbedev/shell-lsp/internal/host/nix/syntax"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
)

func TestWrappersMakeStringsShell(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, src, want string
	}{
		{
			name: "a let lambda that inherits into writeShellApplication",
			src:  "let\n  mk = { name, text }: writeShellApplication { inherit name text; };\nin\n  mk { name = \"x\"; text = ''\n    echo wrapped\n  ''; }\n",
			want: "echo wrapped",
		},
		{
			name: "positional arguments",
			src:  "let\n  w = name: text: writeShellScript name text;\nin\n  w \"x\" ''\n    echo wrapped\n  ''\n",
			want: "echo wrapped",
		},
		{
			name: "through a second function",
			src:  "let\n  a = { text }: writeShellApplication { name = \"n\"; inherit text; };\n  b = { body }: a { text = body; };\nin\n  b { body = ''\n    echo wrapped\n  ''; }\n",
			want: "echo wrapped",
		},
		{
			name: "an attribute of a set in the file",
			src:  "let\n  tools = { w = { text }: runCommand \"n\" { } text; };\nin\n  tools.w { text = ''\n    echo wrapped\n  ''; }\n",
			want: "echo wrapped",
		},
		{
			name: "bash -c of an escaped argument",
			src:  "let\n  w = { text }: runCommand \"n\" { } ''\n    bash -c ${lib.escapeShellArg text}\n  '';\nin\n  w { text = ''\n    echo wrapped\n  ''; }\n",
			want: "echo wrapped",
		},
		{
			name: "a script of its own line behind a shebang",
			src:  "let\n  w = { text }: writeTextFile {\n    name = \"n\";\n    text = ''\n      #!${runtimeShell}\n      ${text}\n    '';\n  };\nin\n  w { text = ''\n    echo wrapped\n  ''; }\n",
			want: "echo wrapped",
		},
		{
			name: "an alias of a writer",
			src:  "let\n  w = writeShellScript;\nin\n  w \"n\" ''\n    echo wrapped\n  ''\n",
			want: "echo wrapped",
		},
		{
			name: "an argument only printed is not a script",
			src:  "let\n  w = { text, note }: writeShellScript \"n\" ''\n    ${text}\n    echo ${note}\n  '';\nin\n  w { text = ''\n    echo wrapped\n  ''; note = ''\n    not (shell\n  ''; }\n",
			want: "echo wrapped",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := Analyze(tt.src).Map.Text()
			if !strings.Contains(got, tt.want) {
				t.Errorf("projection = %q, want it to hold %q", got, tt.want)
			}
			if strings.Contains(got, "not (shell") {
				t.Errorf("projection %q holds a string that is no script", got)
			}
		})
	}
}

func TestStringsNoWriterReachesStayNix(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct{ name, src string }{
		{"a function that does something else", "let\n  w = { text }: builtins.trace text 1;\nin\n  w { text = ''\n    echo\n  ''; }\n"},
		{"functions calling each other", "let\n  a = { text }: b { inherit text; };\n  b = { text }: a { inherit text; };\nin\n  a { text = ''\n    echo\n  ''; }\n"},
		{"a function that calls itself", "let\n  a = { text }: a { inherit text; };\nin\n  a { text = ''\n    echo\n  ''; }\n"},
		{"a parameter that may be anything", "f: f { text = ''\n  echo\n''; }\n"},
		{"a set that holds itself", "let\n  s = { w = s.w; };\nin\n  s.w { text = ''\n    echo\n  ''; }\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := Analyze(tt.src).Map.Text(); got != "" {
				t.Errorf("projection = %q", got)
			}
		})
	}
}

func TestWrapperEnvReachesTheShell(t *testing.T) {
	t.Parallel()

	src := "let\n  w = { text, env ? { } }: runCommand \"n\" env text;\nin\n  w {\n    env.marker = \"x\";\n    text = ''\n      echo $marker > $out\n    '';\n  }\n"
	a := Analyze(src)
	if len(a.Index.Shells) != 1 {
		t.Fatalf("shells = %+v", a.Index.Shells)
	}
	i := symbolNamed(t, a.Index, "marker")
	if !a.Index.Symbols[i].Exported {
		t.Errorf("env.marker = %+v, want it exported", a.Index.Symbols[i])
	}
}

func TestNixHeredocFindings(t *testing.T) {
	t.Parallel()

	src := "writeShellScript \"gen\" ''\n  cat > out.nix <<EOF\n  let one = ; in one\n  EOF\n''\n"
	syntaxErrors := func(text string) []finding.Finding {
		return slices.DeleteFunc(slices.Clone(Analyze(text).Index.Findings), func(f finding.Finding) bool { return f.Code != hostcheck.CodeNixSyntax })
	}
	found := syntaxErrors(src)
	if len(found) == 0 {
		t.Fatal("a broken heredoc reports nothing")
	}
	if line := strings.Count(src[:found[0].Span.Start], "\n"); line != 2 {
		t.Errorf("the finding is on line %d of the source, want 2", line)
	}
	for _, unmarked := range []string{
		"writeShellScript \"gen\" ''\n  cat > out.txt <<EOF\n  let one = ; in one\n  EOF\n''\n",
		"writeShellScript \"gen\" ''\n  cat > out.nix <<EOF\n  let one = ${x}; in one\n  EOF\n''\n",
	} {
		if got := syntaxErrors(unmarked); len(got) != 0 {
			t.Errorf("%q reports %+v", unmarked, got)
		}
	}
}

func TestReadsLeadIntoALockedDependency(t *testing.T) {
	t.Parallel()

	flake := filepath.Join("/w", FlakeFile)
	self := Analyze("{\n  inputs.nixpkgs.url = \"github:NixOS/nixpkgs\";\n  outputs = { nixpkgs, ... }: {\n    v = nixpkgs.lib.answer;\n  };\n}\n").Index
	source := memorySource{
		filepath.Join("/w", LockFileName): lockedInputs,
		lockedStore + "/" + FlakeFile:     "{\n  outputs = { self }: {\n    lib = import ./lib.nix;\n  };\n}\n",
		lockedStore + "/lib.nix":          "{\n  answer = 42;\n}\n",
	}
	p := Link(t.Context(), Request{Self: self, SelfPath: flake, Flake: flake}, source)
	for _, r := range self.Refs {
		if r.Name != "answer" {
			continue
		}
		homes, linked := p.Homes(0, r.Scope, r.Name)
		if !linked || len(homes) != 1 || p.paths[homes[0].File] != lockedStore+"/lib.nix" {
			t.Fatalf("homes of nixpkgs.lib.answer = %+v, %v", homes, linked)
		}
		symbol := symbolNamed(t, p.units[homes[0].File].ix, "answer")
		reason, decided := p.Refusal(homes[0].File, symbol)
		if !decided || !strings.Contains(reason, "dependency") {
			t.Errorf("renaming inside the store: %q, %v", reason, decided)
		}
		return
	}
	t.Fatal("no read of answer")
}

func TestASetThatHoldsItselfIsCut(t *testing.T) {
	t.Parallel()

	src := "{ lib }: lib.nixosSystem {\n  modules = [ (let s = { a = s; }; in s) ];\n}\n"
	a := Analyze(src)
	p := Link(t.Context(), Request{Self: a.Index}, localSource{})
	if reason := p.incomplete(); !strings.Contains(reason, "deeper") {
		t.Errorf("incomplete = %q", reason)
	}
}

func TestRebasedStringsFollowAnEdit(t *testing.T) {
	t.Parallel()

	const before = "a ''one'' b ''two'' c"
	proven := []ProvenString{{Start: strings.Index(before, "''one"), Writer: "w"}, {Start: strings.Index(before, "''two"), Writer: "w"}}
	for _, tt := range []struct {
		name, after string
		want        []int
	}{
		{"nothing changed", before, []int{2, 12}},
		{"before both", "xx a ''one'' b ''two'' c", []int{5, 15}},
		{"inside the first", "a ''onexx'' b ''two'' c", []int{2, 14}},
		{"after both", "a ''one'' b ''two'' cxx", []int{2, 12}},
		{"over the first", "axx b ''two'' c", []int{6}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var got []int
			for _, s := range RebasedStrings(proven, before, tt.after) {
				got = append(got, s.Start)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("starts = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestProjectedStringsKeepTheirWriter(t *testing.T) {
	t.Parallel()

	src := "wrapped ''\n  echo one\n''\n"
	a, ok := ProjectedStrings(src, []ProvenString{{Start: strings.Index(src, "''"), Writer: "writeDash"}})
	if !ok || a.Detection.Dialect != dialect.Dash {
		t.Errorf("detection = %+v, %v", a.Detection, ok)
	}
	if _, ok := ProjectedStrings(src, []ProvenString{{Start: strings.Index(src, "''"), Writer: "writeScript"}}); ok {
		t.Error("writeScript without a shebang projected a string")
	}
}

func TestHeredocsComeFromTheShellParser(t *testing.T) {
	t.Parallel()

	broken := "let one = ; in one"
	syntaxErrors := func(text string) int {
		count := 0
		for _, f := range Analyze(text).Index.Findings {
			if f.Code == hostcheck.CodeNixSyntax {
				count++
			}
		}
		return count
	}
	for _, tt := range []struct {
		name, script string
		embeds       bool
	}{
		{"a file named in a redirect", "cat > out.nix <<EOF\n  " + broken + "\n  EOF", true},
		{"a quoted file name", "cat > \"out.nix\" <<'EOF'\n  " + broken + "\n  EOF", true},
		{"the delimiter names the language", "cat <<NIX\n  " + broken + "\n  NIX", true},
		{"a marker comment", "cat <<EOF # nix\n  " + broken + "\n  EOF", true},
		{"a marker comment in other words", "cat <<EOF # nixpkgs\n  " + broken + "\n  EOF", false},
		{"text about a heredoc is not one", "echo 'cat <<NIX'\n  " + broken + "\n  echo NIX", false},
		{"a comment about a heredoc is not one", "# cat <<NIX\n  : " + broken + "\n  # NIX", false},
		{"a here-string is not one", "cat <<<NIX\n  " + broken + "\n  NIX", false},
		{"never closed", "cat <<NIX\n  " + broken, false},
		{"an indented delimiter does not close it", "cat <<NIX\n  " + broken + "\n    NIX", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			src := "writeShellScript \"gen\" ''\n  " + tt.script + "\n''\n"
			if got := syntaxErrors(src) > 0; got != tt.embeds {
				t.Errorf("%q embeds = %v, want %v", src, got, tt.embeds)
			}
		})
	}
}

func TestSplicesInSingleQuotesAreTheShellsDecision(t *testing.T) {
	t.Parallel()

	const splice = "${lib.optionalString c ''echo inner''}"
	for _, tt := range []struct {
		name, script string
		spliced      bool
	}{
		{"plain", splice, true},
		{"an apostrophe in a comment before it", "# don't\n  " + splice, true},
		{"an apostrophe earlier on the line, in double quotes", `echo "it's" ` + splice, true},
		{"a prime inside an earlier hole", "${lib.getExe' pkgs.gzip \"gzip\"} " + splice, true},
		{"inside single quotes", "echo '" + splice + "'", false},
		{"inside single quotes opened on an earlier line", "echo '\n  " + splice + "\n  '", false},
		{"after a closed pair", "echo 'a' " + splice, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			src := "writeShellScript \"gen\" ''\n  " + tt.script + "\n''\n"
			if got := strings.Contains(Analyze(src).Map.Text(), "echo inner"); got != tt.spliced {
				t.Errorf("%q spliced = %v, want %v:\n%s", src, got, tt.spliced, Analyze(src).Map.Text())
			}
		})
	}
}

func TestShebangWriters(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		line string
		want string
	}{
		{"#!/bin/sh", "sh"},
		{"#!/usr/bin/env zsh", "zsh"},
		{"#!${pkgs.dash}/bin/dash", "dash"},
		{"#!${pkgs.runtimeShell}", "bash"},
		{"#!${runtimeShell}", "bash"},
		{"#!${stdenv.shell}", "bash"},
		{"#!${lib.getExe pkgs.zsh}", "zsh"},
		{"#!/usr/bin/env python3", ""},
		{"#!/usr/bin/fishzsh", ""},
		{"# not one: zsh", ""},
	} {
		src := "lib: pkgs: writeTextFile { name = \"x\"; text = ''\n  " + tt.line + "\n  echo hi\n''; }\n"
		tree := syntax.Parse(src)
		f := &file{src: src, tree: tree, table: scope.Resolve(tree)}
		var str *syntax.String
		syntax.Inspect(tree.Root, func(n syntax.Node) bool {
			if s, ok := n.(*syntax.String); ok && str == nil && s.Kind == syntax.Indented {
				str = s
			}
			return true
		})
		w := &sinkWalk{f: f}
		got, _ := w.shebangWriter(str)
		if got != tt.want {
			t.Errorf("%q: writer = %q, want %q", tt.line, got, tt.want)
		}
	}
}

func TestAFunctionBoundHereIsNotTheLibraryFunctionOfThatName(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct{ name, src, absent string }{
		{"a local optionalString is not spliced", "{ pkgs }:\nlet\n  optionalString = c: s: \"x\";\nin\npkgs.writeShellScript \"s\" ''\n  ${optionalString true \"echo inner\"}\n''\n", "echo inner"},
		{"a local concatStringsSep is not spliced", "{ pkgs }:\nlet\n  concatStringsSep = a: b: \"x\";\nin\npkgs.writeShellScript \"s\" ''\n  ${concatStringsSep \" \" [ \"echo inner\" ]}\n''\n", "echo inner"},
		{"a local lib is not the library", "{ pkgs }:\nlet\n  lib = { optionalString = c: s: \"x\"; };\nin\npkgs.writeShellScript \"s\" ''\n  ${lib.optionalString true \"echo inner\"}\n''\n", "echo inner"},
		{"a local writer does not make its text shell", "let\n  writeShellScript = n: s: s;\n  w = text: writeShellScript \"x\" text;\nin\nw ''\n  echo inner\n''\n", "echo inner"},
		{"a local mkIf does not carry a script", "{ lib }:\nlet\n  mkIf = c: s: \"x\";\nin\n{ environment.shellInit = mkIf true ''\n  echo inner\n''; }\n", "echo inner"},
		{"a local writer named in a call is not a sink through a splice", "let\n  writeBash = a: b: \"\";\nin\nx: writeBash \"n\" ''\n  echo inner\n''\n", "echo inner"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := Analyze(tt.src).Map.Text(); strings.Contains(got, tt.absent) {
				t.Errorf("projection %q holds %q", got, tt.absent)
			}
		})
	}
}

func TestAFunctionTakenFromTheLibraryStaysThatFunction(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct{ name, src string }{
		{"a formal", "{ pkgs, optionalString }:\npkgs.writeShellScript \"s\" ''\n  ${optionalString true \"echo inner\"}\n''\n"},
		{"an inherit from lib", "{ pkgs, lib }:\nlet\n  inherit (lib) optionalString;\nin\npkgs.writeShellScript \"s\" ''\n  ${optionalString true \"echo inner\"}\n''\n"},
		{"an alias of the same name", "{ pkgs, lib }:\nlet\n  optionalString = lib.optionalString;\nin\npkgs.writeShellScript \"s\" ''\n  ${optionalString true \"echo inner\"}\n''\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := Analyze(tt.src).Map.Text(); !strings.Contains(got, "echo inner") {
				t.Errorf("projection %q misses the spliced string", got)
			}
		})
	}
}

func TestAShadowedProgramGetterNamesNoProgram(t *testing.T) {
	t.Parallel()

	src := "{ pkgs }:\nlet\n  getExe = p: \"/bin/other\";\nin\npkgs.writeShellScript \"s\" ''\n  ${getExe pkgs.ripgrep} x\n''\n"
	if got := Analyze(src).Map.Text(); strings.Contains(got, "rg") {
		t.Errorf("a local getExe named a program: %q", got)
	}
	if got := Analyze(strings.Replace(src, "getExe = p: \"/bin/other\";", "inherit (pkgs.lib) getExe;", 1)).Map.Text(); !strings.Contains(got, "rg") {
		t.Errorf("the library getExe named no program: %q", got)
	}
}

func TestProvenStringsSayWhetherAnEnvironmentIsKnown(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, src string
		ambient   bool
	}{
		{"a writer on its own", "let\n  w = text: writeShellScript \"x\" text;\nin\nw ''\n  echo inner\n''\n", false},
		{"writeShellApplication without runtimeEnv", "let\n  w = text: writeShellApplication { name = \"x\"; inherit text; };\nin\nw ''\n  echo inner\n''\n", false},
		{"writeShellApplication with its own runtimeEnv", "let\n  w = text: writeShellApplication { name = \"x\"; inherit text; runtimeEnv.A = 1; };\nin\nw ''\n  echo inner\n''\n", true},
		{"spliced into a larger script", "let\n  w = text: writeShellScript \"x\" ''\n    A=1\n    ${text}\n  '';\nin\nw ''\n  echo inner\n''\n", true},
		{"a derivation", "let\n  w = text: mkDerivation { name = \"x\"; buildPhase = text; };\nin\nw ''\n  echo inner\n''\n", true},
		{"runCommand", "let\n  w = text: runCommand \"x\" { } text;\nin\nw ''\n  echo inner\n''\n", true},
		{"an environment given at the call", "let\n  w = { text, env }: writeShellApplication { name = \"x\"; inherit text; runtimeEnv = env; };\nin\nw { env.A = \"1\"; text = ''\n  echo inner\n''; }\n", true},
		{"an environment given by the function between", "let\n  v = { text, env }: runCommand \"x\" env text;\n  w = text: v { inherit text; env.A = \"1\"; };\nin\nw ''\n  echo inner\n''\n", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tree := syntax.Parse(tt.src)
			f := &file{src: tt.src, tree: tree, table: scope.Resolve(tree)}
			ix := &model.Index{}
			newSymbolTable(f, ix).build()
			proven := standalone(ix).provenIn(0)
			if len(proven) == 0 {
				t.Fatalf("no proven string in %q", tt.src)
			}
			if got := proven[len(proven)-1].sink.ambient; got != tt.ambient {
				t.Errorf("ambient = %v, want %v, for %+v", got, tt.ambient, proven)
			}
		})
	}
}

func TestAProvenStringSplicedIntoAScriptKeepsItsAmbientVariables(t *testing.T) {
	t.Parallel()

	src := "let\n  w = text: writeShellScript \"x\" ''\n    A=1\n    ${text}\n  '';\nin\nw ''\n  echo \"$A\"\n''\n"
	if got := Analyze(src).Map.Text(); !strings.Contains(got, "SC2154") {
		t.Errorf("the spliced string may read what the script sets, so SC2154 must stay off:\n%s", got)
	}
	src = "let\n  w = text: writeShellScript \"x\" text;\nin\nw ''\n  echo \"$A\"\n''\n"
	if got := Analyze(src).Map.Text(); strings.Contains(got, "SC2154") {
		t.Errorf("a script on its own should report reads it never sets:\n%s", got)
	}
}
