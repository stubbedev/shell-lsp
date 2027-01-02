package hcl

import (
	"slices"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/check/hostcheck"
	"github.com/stubbedev/shell-lsp/internal/document/projection"
	"github.com/stubbedev/shell-lsp/internal/host/model"
	"github.com/stubbedev/shell-lsp/internal/host/testkit/hosttest"
)

func findings(t *testing.T, src string) []string {
	t.Helper()
	a := Analyze("docker-bake.hcl", src)
	hosttest.Bounded(t, src, a.Index)
	m := &model.Module{Files: []*model.Index{a.Index}, Complete: true, Builtins: Builtins}
	all := append(slices.Clone(a.Index.Findings), m.Findings(0, Checks, m.Usage())...)
	return hosttest.Describe(src, all)
}

func TestBakeFindings(t *testing.T) {
	t.Parallel()

	src := `variable "TAG" {
  default = "1.0"
  type    = list(string)
}
variable "A" {
  default = "${B}"
}
variable "B" {
  default = A
}
function "tag" {
  params          = [name]
  variadic_params = rest
  result          = "${name}:${TAG}:${join(",", rest)}"
}
function "pair" {
  params = [a, b]
  result = [a, b]
}
group "default" {
  targets = ["app", "nothing"]
}
target "base" {
  inherits = ["app"]
  contexts = {
    tools = "target:tools"
    other = "target:base"
  }
}
target "app" {
  inherits = ["base"]
  tags     = [tag("app"), pair(1), uper(TAG), "${TAGG}"]
  platforms = [BAKE_LOCAL_PLATFORM]
  labels   = { for k, v in { a = TAG } : k => v }
  args = {
    A = "%{ for x in [TAG] }${x}%{ endfor }"
  }
  tags = []
}
target "m" {
  name   = "m-${item}"
  matrix = { item = ["a", TAG] }
  output = target.app.output
  cache-to = target.missing.output
}
target "m" {
}
`
	got := findings(t, src)
	wantExactly := []string{
		hostcheck.CodeHCLUnknownTarget.String() + " `nothing`",
		hostcheck.CodeHCLUnknownTarget.String() + " `tools`",
		hostcheck.CodeHCLUnknownTarget.String() + " `missing`",
		hostcheck.CodeHCLUnknownFunction.String() + " `uper`",
		hostcheck.CodeHCLUnknownVariable.String() + " `TAGG`",
		hostcheck.CodeHCLFunctionArguments.String() + " `pair` takes 2 arguments but is given 1",
		hostcheck.CodeHCLDuplicateAttribute.String() + " `tags` is already set",
		hostcheck.CodeHCLDuplicateBlock.String() + " target `m` is defined again",
		hostcheck.CodeHCLCircular.String() + " target `base`",
		hostcheck.CodeHCLCircular.String() + " variable `A`",
	}
	for _, want := range wantExactly {
		code, rest, _ := strings.Cut(want, " ")
		if !slices.ContainsFunc(got, func(g string) bool { return strings.Contains(g, code) && strings.Contains(g, rest) }) {
			t.Errorf("no %q in\n%s", want, strings.Join(got, "\n"))
		}
	}
	for _, g := range got {
		for _, quiet := range []string{"`list`", "`string`", "`name`", "`rest`", "`item`", "`x`", "`k`", "`v`", "`BAKE_LOCAL_PLATFORM`", "`join`", "`base`", "`app`"} {
			if strings.Contains(g, "unknown") && strings.Contains(g, quiet) {
				t.Errorf("unexpected %s", g)
			}
		}
	}
}

func TestGenericHCLHasNoSchema(t *testing.T) {
	t.Parallel()

	src := "service \"web\" {\n  port = var.port\n  check \"http\" {\n    path = upper(x)\n  }\n  port = 2\n}\n"
	a := Analyze("main.hcl", src)
	if a.Document.Flavour != Generic {
		t.Fatalf("flavour = %v", a.Document.Flavour)
	}
	got := findings(t, src)
	if len(got) != 1 || !strings.Contains(got[0], hostcheck.CodeHCLDuplicateAttribute.String()) {
		t.Errorf("findings = %v", got)
	}
	var names []string
	for _, i := range a.Index.Children(model.NoParent) {
		names = append(names, a.Index.Symbols[i].Name)
		for _, c := range a.Index.Children(int(i)) {
			names = append(names, "  "+a.Index.Symbols[c].Name)
		}
	}
	want := []string{`service "web"`, "  port", `  check "http"`, "  port"}
	if !slices.Equal(names, want) {
		t.Errorf("outline = %q, want %q", names, want)
	}
}

func TestSyntaxErrorsAreFindings(t *testing.T) {
	t.Parallel()

	a := Analyze("docker-bake.hcl", "target \"a\" {\n  context = \n}\n")
	if !a.Index.Broken || len(a.Index.Findings) == 0 || a.Index.Findings[0].Code != hostcheck.CodeHCLSyntax {
		t.Errorf("findings = %+v", a.Index.Findings)
	}
}

func TestBakeFlavourNeedsATargetOrGroup(t *testing.T) {
	t.Parallel()

	for src, want := range map[string]Flavour{
		"target \"a\" {}\n":                          Bake,
		"variable \"v\" {}\ngroup \"g\" {}\n":        Bake,
		"variable \"v\" {}\n":                        Generic,
		"target \"a\" {}\nresource \"x\" \"y\" {}\n": Generic,
		"target \"a\" \"b\" {}\n":                    Generic,
	} {
		if got := Analyze("docker-bake.hcl", src).Document.Flavour; got != want {
			t.Errorf("%q: flavour %v, want %v", src, got, want)
		}
	}
}

func TestExpect(t *testing.T) {
	t.Parallel()

	src := "variable \"V\" {\n  default = \"x\"\n}\ntarget \"app\" {\n  inherits = [\"ba\"]\n  tags = [up]\n  output = target.ap\n  con\n}\ngrou\n"
	doc := Analyze("docker-bake.hcl", src).Document
	for marker, want := range map[string][]model.Kind{
		"\"ba":          {model.KindTarget},
		"[up":           {model.KindVariable, model.KindFunction},
		"target.ap":     {model.KindTarget},
		"  con":         {model.KindAttribute},
		"\ngrou":        {model.KindKeyword},
		"default = \"x": nil,
	} {
		offset := strings.Index(src, marker) + len(marker)
		e, ok := doc.Expect(offset)
		if want == nil {
			if ok {
				t.Errorf("%q: expect %v, want nothing", marker, e.Kinds)
			}
			continue
		}
		if !ok || !slices.Equal(e.Kinds, want) {
			t.Errorf("%q: expect %v %v, want %v", marker, e.Kinds, ok, want)
		}
	}
}

func TestInvocation(t *testing.T) {
	t.Parallel()

	src := "target \"a\" {\n  tags = [join(\",\", x)]\n}\n"
	doc := Analyze("docker-bake.hcl", src).Document
	inv, ok := doc.Invocation(strings.Index(src, "x)"))
	if !ok || inv.Name != "join" || inv.Active != 1 {
		t.Errorf("invocation = %+v, %v", inv, ok)
	}
}

func TestBuiltinSignaturesNameTheirParameters(t *testing.T) {
	t.Parallel()

	for _, b := range Builtins.Of(model.KindFunction) {
		for _, p := range b.Params {
			if !strings.Contains(b.Signature, p) {
				t.Errorf("%s: %s is not in %s", b.Name, p, b.Signature)
			}
		}
	}
	for _, kind := range []model.Kind{model.KindKeyword, model.KindAttribute, model.KindFunction, model.KindVariable} {
		if len(Builtins.Of(kind)) == 0 {
			t.Errorf("no %s builtins", kind)
		}
	}
}

func TestShellInStringsIsProjected(t *testing.T) {
	t.Parallel()

	src := "build {\n" +
		"  provisioner \"shell\" {\n" +
		"    inline = [\"echo \\\"$HOME\\\"\", \"cd ${var.dir}\"]\n" +
		"  }\n" +
		"  provisioner \"local-exec\" {\n" +
		"    interpreter = [\"bash\", \"-c\"]\n" +
		"    command     = \"set -e\"\n" +
		"  }\n" +
		"  provisioner \"file\" {\n" +
		"    content = \"echo not shell\"\n" +
		"  }\n" +
		"}\n" +
		"x = <<-EOT\n" +
		"    #!/bin/bash -e\n" +
		"    echo $${HOME} %%{x}\n" +
		"      indented\n" +
		"    EOT\n"
	a := Analyze("docker-bake.hcl", src)
	m := a.Map
	var scripts []string
	for _, s := range m.Scripts() {
		scripts = append(scripts, m.Text()[s.Start:s.End])
	}
	want := []string{
		"echo \"$HOME\"\ncd $$\n",
		"set -e\n",
		"set -e\n#!/bin/bash -e\necho ${HOME} %{x}\n  indented\n",
	}
	if !slices.Equal(scripts, want) {
		t.Errorf("scripts = %q, want %q", scripts, want)
	}
	if len(a.Index.Shells) != 3 || a.Detection.Dialect.String() == "" {
		t.Errorf("shells = %+v, detection %+v", a.Index.Shells, a.Detection)
	}
	home := strings.Index(src, "$HOME")
	if got := m.HostOffset(projectionOffset(t, m.Text(), "$HOME")); int(got) != home {
		t.Errorf("$HOME maps to %d, want %d", got, home)
	}
}

func projectionOffset(t *testing.T, text, marker string) projection.ProjOffset {
	t.Helper()
	at := strings.Index(text, marker)
	if at < 0 {
		t.Fatalf("%q is not in %q", marker, text)
	}
	return projection.ProjOffset(at)
}

func TestOnlyADefaultNamedBakeFileReadsItsSiblings(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		base, src  string
		includes   bool
		standalone bool
	}{
		{"docker-bake.hcl", "target \"a\" {}\n", true, false},
		{"docker-bake.override.hcl", "target \"a\" {}\n", true, false},
		{"ci.hcl", "target \"a\" {}\n", false, true},
		{"main.hcl", "resource \"x\" \"y\" {}\n", false, false},
	} {
		ix := Analyze(tt.base, tt.src).Index
		if got := len(ix.Includes) > 0; got != tt.includes || ix.Standalone != tt.standalone {
			t.Errorf("%s: includes %v standalone %v, want %v %v", tt.base, got, ix.Standalone, tt.includes, tt.standalone)
		}
	}
}
