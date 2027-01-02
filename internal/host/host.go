package host

import (
	"errors"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/document/docstore"
	"github.com/stubbedev/shell-lsp/internal/document/projection"
	"github.com/stubbedev/shell-lsp/internal/files/regularfile"
	"github.com/stubbedev/shell-lsp/internal/host/dockerfile"
	"github.com/stubbedev/shell-lsp/internal/host/hcl"
	"github.com/stubbedev/shell-lsp/internal/host/hcl/bake/files"
	hclformat "github.com/stubbedev/shell-lsp/internal/host/hcl/format"
	"github.com/stubbedev/shell-lsp/internal/host/justfile"
	"github.com/stubbedev/shell-lsp/internal/host/makefile"
	"github.com/stubbedev/shell-lsp/internal/host/model"
	"github.com/stubbedev/shell-lsp/internal/host/nix"
	nixformat "github.com/stubbedev/shell-lsp/internal/host/nix/format"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

type Language uint8

const (
	Make Language = iota
	Just
	Nix
	Docker
	HCL
)

func (l Language) String() string { return definitions[l].name }

type definition struct {
	name             string
	languageIDs      []string
	names            []string
	extensions       []string
	prefixes         []string
	companions       []string
	analyze          func(name, text string) analysis
	builtins         model.Builtins
	checks           model.Checks
	validName        func(kind model.Kind, name string) bool
	fence            string
	invocation       func(path, name string) []string
	recursion        Recursion
	formatter        func(text string) (string, error)
	nonRegularAbsent bool
	includesInPlace  bool
}

type Recursion struct {
	Command   string
	Ref       model.Ref
	FileFlags []string
	Kind      model.Kind
	Separator string
}

type analysis struct {
	projection *projection.Map
	detection  dialect.Detection
	index      *model.Index
	expect     func(offset int) (model.Expect, bool)
	invocation func(offset int) (model.Invocation, bool)
	enclosing  func(offset int) []textspan.Span
	format     func() (string, error)
	together   func() []textspan.Span
	dockerfile *dockerfile.File
	nix        *nix.Document
}

func analyzeNix(_, text string) analysis { return analyzeParsedNix(nix.Parse(text)) }

func analyzeParsedNix(parsed *nix.Parsed) analysis {
	text := parsed.Text()
	a := parsed.Analyze(embedHost)
	return analysis{projection: a.Map, detection: a.Detection, index: a.Index, expect: a.Expect, invocation: a.Invocation, enclosing: a.Enclosing, format: func() (string, error) { return nixformat.Format(text) }, together: func() []textspan.Span { return nixformat.IndentedStrings(text) }, nix: a.Document()}
}

func ProjectParsedNix(doc *docstore.Document, parsed *nix.Parsed) Script {
	a := analyzeParsedNix(parsed)
	script := projectedScript(doc, a.projection, a.detection)
	script.Native = &Native{Language: Nix, Index: a.index, expect: a.expect, invocation: a.invocation, enclosing: a.enclosing, format: a.format, together: a.together, nix: a.nix}
	return script
}

func embedHost(name string) (func(string) nix.Embedding, bool) {
	l, ok := FromName(name)
	if !ok || l == Nix {
		return nil, false
	}
	return func(text string) nix.Embedding {
		a := definitions[l].analyze(name, text)
		return nix.Embedding{Map: a.projection, Detection: a.detection, Index: a.index, Findings: embeddedFindings(l, a.index)}
	}, true
}

func embeddedFindings(l Language, ix *model.Index) []finding.Finding {
	checks := definitions[l].checks
	if !checks.Active() {
		return nil
	}
	m := &model.Module{Complete: len(ix.Includes) == 0, Builtins: definitions[l].builtins, Submodules: map[string]*model.Module{}, Files: []*model.Index{ix}}
	used := m.Usage()
	for i := range ix.Symbols {
		used[model.Target{Module: m, File: 0, Symbol: i}] = true
	}
	return m.Findings(0, checks, used)
}

func analyzeMake(_, text string) analysis {
	a := makefile.Analyze(text)
	return analysis{projection: a.Map, detection: a.Detection, index: a.Index, expect: a.File.Expect, invocation: a.File.Invocation, enclosing: a.File.Enclosing, format: func() (string, error) { return makefile.Format(a.File) }}
}

func analyzeDocker(_, text string) analysis {
	a := dockerfile.Analyze(text)
	return analysis{projection: a.Map, detection: a.Detection, index: a.Index, expect: a.File.Expect, invocation: a.File.Invocation, enclosing: a.File.Enclosing, dockerfile: a.File}
}

func analyzeHCL(name, text string) analysis {
	a := hcl.Analyze(baseName(name), text)
	return analysis{projection: a.Map, detection: a.Detection, index: a.Index, expect: a.Document.Expect, invocation: a.Document.Invocation, enclosing: a.Document.Enclosing, format: func() (string, error) { return hclformat.Format(text) }}
}

func analyzeJust(_, text string) analysis {
	a := justfile.Analyze(text)
	return analysis{projection: a.Map, detection: a.Detection, index: a.Index, expect: a.File.Expect, invocation: a.File.Invocation, enclosing: a.File.Enclosing, format: func() (string, error) { return justfile.Format(a.File) }, together: func() []textspan.Span { return justfile.ReindentedRecipes(a.File) }}
}

var definitions = [...]definition{
	Make: {
		name:        "Makefile",
		languageIDs: []string{"makefile", "make"},
		names:       []string{"Makefile", "makefile", "GNUmakefile"},
		extensions:  []string{".mk", ".mak"},
		analyze:     analyzeMake,
		builtins:    makefile.Builtins,
		checks:      makefile.Checks,
		validName:   makefile.ValidName,
		fence:       "make",
		invocation: func(path, name string) []string {
			return []string{"make", "-f", path, name}
		},
		formatter:       func(text string) (string, error) { return makefile.Format(makefile.Parse(text)) },
		recursion:       Recursion{Command: "make", Ref: model.Ref{Name: "MAKE", Kind: model.KindVariable}, FileFlags: []string{"-f", "--file", "--makefile", "-C", "--directory"}, Kind: model.KindTarget},
		includesInPlace: true,
	},
	Just: {
		name:        "justfile",
		languageIDs: []string{"just"},
		names:       []string{"justfile", "Justfile", "JUSTFILE", ".justfile"},
		extensions:  []string{".just"},
		analyze:     analyzeJust,
		builtins:    justfile.Builtins,
		checks:      justfile.Checks,
		validName:   justfile.ValidName,
		fence:       "just",
		invocation: func(path, name string) []string {
			return []string{"just", "--justfile", path, "--working-directory", filepath.Dir(path), name}
		},
		formatter:        func(text string) (string, error) { return justfile.Format(justfile.Parse(text)) },
		nonRegularAbsent: true,
		recursion:        Recursion{Command: "just", Ref: model.Ref{Name: "just_executable", Kind: model.KindFunction}, FileFlags: []string{"-f", "--justfile", "-d", "--working-directory"}, Kind: model.KindRecipe, Separator: "::"},
	},
	Nix: {
		name:        "Nix file",
		languageIDs: []string{"nix"},
		extensions:  []string{".nix"},
		checks:      nix.Checks,
		validName:   nix.ValidName,
		fence:       "nix",
		formatter:   nixformat.Format,
		invocation:  func(_, name string) []string { return nix.Invocation(name) },
		recursion:   Recursion{Kind: model.KindFunction},
	},
	Docker: {
		name:        "Dockerfile",
		languageIDs: []string{"dockerfile"},
		names:       []string{"Dockerfile", "Containerfile"},
		extensions:  []string{".Dockerfile", ".dockerfile", ".Containerfile"},
		prefixes:    []string{"Dockerfile.", "Containerfile."},
		companions:  []string{".dockerignore"},
		analyze:     analyzeDocker,
		builtins:    dockerfile.Builtins,
		checks:      dockerfile.Checks,
		validName:   dockerfile.ValidName,
		fence:       "dockerfile",
		invocation: func(path, name string) []string {
			return []string{"docker", "build", "--file", path, "--target", name, filepath.Dir(path)}
		},
	},
	HCL: {
		name:        "HCL file",
		languageIDs: []string{"hcl"},
		names:       files.HCL,
		extensions:  []string{".hcl"},
		analyze:     analyzeHCL,
		builtins:    hcl.Builtins,
		checks:      hcl.Checks,
		validName:   hcl.ValidName,
		fence:       "hcl",
		formatter:   hclformat.Format,
		recursion:   Recursion{Kind: model.KindTarget},
	},
}

func init() { definitions[Nix].analyze = analyzeNix }

func find(match func(definition) bool) (Language, bool) {
	for l := range Language(len(definitions)) {
		if match(definitions[l]) {
			return l, true
		}
	}
	return 0, false
}

func IsNixPath(path string) bool {
	return slices.Contains(definitions[Nix].extensions, filepath.Ext(path))
}

func Of(uri, languageID string) (Language, bool) {
	if l, ok := FromName(uri); ok {
		return l, true
	}
	return LanguageOf(languageID)
}

func LanguageOf(languageID string) (Language, bool) {
	return find(func(d definition) bool { return slices.Contains(d.languageIDs, languageID) })
}

func (l Language) EntryPoint(name string) bool {
	return slices.Contains(definitions[l].names, baseName(name))
}

func (l Language) LanguageID() string { return definitions[l].languageIDs[0] }

func baseName(name string) string { return path.Base(strings.ReplaceAll(name, "\\", "/")) }

func FromName(name string) (Language, bool) {
	base := baseName(name)
	return find(func(d definition) bool {
		if slices.ContainsFunc(d.companions, func(ext string) bool { return strings.HasSuffix(base, ext) }) {
			return false
		}
		return slices.Contains(d.names, base) || slices.ContainsFunc(d.extensions, func(ext string) bool { return strings.HasSuffix(base, ext) }) ||
			slices.ContainsFunc(d.prefixes, func(prefix string) bool { return strings.HasPrefix(base, prefix) })
	})
}

type Files struct {
	Names      []string
	Extensions []string
	Prefixes   []string
	Excluded   []string
}

func Languages() []Language {
	out := make([]Language, len(definitions))
	for l := range out {
		out[l] = Language(l)
	}
	return out
}

func (l Language) Files() Files {
	d := definitions[l]
	return Files{Names: d.names, Extensions: d.extensions, Prefixes: d.prefixes, Excluded: d.companions}
}

type Script struct {
	Doc       *docstore.Document
	Detection dialect.Detection
	Native    *Native
	scripts   []textspan.Span
	Variants  []Variant
}

type Variant struct {
	Detection dialect.Detection
	scripts   []textspan.Span
}

type Native struct {
	Language   Language
	Index      *model.Index
	expect     func(offset int) (model.Expect, bool)
	invocation func(offset int) (model.Invocation, bool)
	enclosing  func(offset int) []textspan.Span
	format     func() (string, error)
	together   func() []textspan.Span
	dockerfile *dockerfile.File
	nix        *nix.Document
}

func (n *Native) Nix() *nix.Document {
	if n.nix == nil {
		panic("host: " + n.Language.String() + " is not a Nix file")
	}
	return n.nix
}

func (n *Native) Hosts() int {
	if n.nix == nil {
		return 0
	}
	return n.nix.HostedCount()
}

func (n *Native) Dockerfile() (*dockerfile.File, bool) { return n.dockerfile, n.dockerfile != nil }

func (n *Native) Enclosing(offset int) []textspan.Span { return n.enclosing(offset) }

func (n *Native) Expect(offset int) (model.Expect, bool) { return n.expect(offset) }

func (n *Native) Invocation(offset int) (model.Invocation, bool) { return n.invocation(offset) }

func (n *Native) Formats() bool { return n.format != nil }

func (n *Native) Format() (string, error) {
	if n.format == nil {
		panic("host: " + n.Language.String() + " has no formatter")
	}
	return n.format()
}

func (n *Native) MoveTogether() []textspan.Span {
	if n.together == nil {
		return nil
	}
	return n.together()
}

func (l Language) Builtins() model.Builtins { return definitions[l].builtins }

func (l Language) Checks() model.Checks { return definitions[l].checks }

func (l Language) Absent(loadErr error) bool {
	return errors.Is(loadErr, fs.ErrNotExist) || definitions[l].nonRegularAbsent && errors.Is(loadErr, regularfile.ErrNotRegular)
}

func (l Language) ValidName(kind model.Kind, name string) bool {
	return definitions[l].validName(kind, name)
}

func (l Language) Fence() string { return definitions[l].fence }

func (l Language) Renames() bool { return definitions[l].validName != nil }

func (l Language) Invocation(path, name string) []string {
	return definitions[l].invocation(path, name)
}

func (l Language) TerminalInvocation(path, name string) []string {
	if l == Nix {
		return nix.TerminalInvocation(name)
	}
	return l.Invocation(path, name)
}

func (l Language) RunLabel(name string, argv []string) string {
	if l == Nix {
		return strings.Join(argv, " ")
	}
	return argv[0] + " " + name
}

func (l Language) Recursion() Recursion { return definitions[l].recursion }

// IncludesInPlace tells whether an included file is read where it is named, so
// that the order of definitions spans the files.
func (l Language) IncludesInPlace() bool { return definitions[l].includesInPlace }

func (l Language) Formats() bool { return definitions[l].formatter != nil }

func (l Language) Format(text string) (string, error) {
	if !l.Formats() {
		panic("host: " + l.String() + " has no formatter")
	}
	return definitions[l].formatter(text)
}

func NixStoreFile(path string) bool { return nix.InStore(path) }

func ProjectDependency(doc *docstore.Document) Script {
	a := nix.AnalyzeDependency(doc.Text())
	script := projectedScript(doc, a.Map, a.Detection)
	script.Native = &Native{Language: Nix, Index: a.Index, expect: a.Expect, invocation: a.Invocation, enclosing: a.Enclosing, format: func() (string, error) { return nixformat.Format(doc.Text()) }, together: func() []textspan.Span { return nixformat.IndentedStrings(doc.Text()) }, nix: a.Document()}
	return script
}

func (l Language) Project(doc *docstore.Document) Script { return l.ProjectAfter(doc, nil, nil) }

func (l Language) ProjectAfter(doc *docstore.Document, earlier *projection.Map, native *Native) Script {
	var a analysis
	if l == Nix {
		var ix *model.Index
		if native != nil {
			ix = native.Index
		}
		a = analyzeParsedNix(nix.Parse(doc.Text()).After(nix.EarlierOf(earlier, ix)))
	} else {
		a = definitions[l].analyze(doc.URI, doc.Text())
	}
	a.projection.Reuse(earlier)
	script := projectedScript(doc, a.projection, a.detection)
	if a.index != nil {
		script.Native = &Native{Language: l, Index: a.index, expect: a.expect, invocation: a.invocation, enclosing: a.enclosing, format: a.format, together: a.together, dockerfile: a.dockerfile, nix: a.nix}
	}
	return script
}

func projectedScript(doc *docstore.Document, m *projection.Map, detection dialect.Detection) Script {
	script := Script{Doc: docstore.Project(doc, m), Detection: detection}
	script.group(m.Scripts(), m.Shells())
	return script
}

func ProvenScript(doc *docstore.Document, proven []nix.ProvenString, shells []model.Shell) (Script, bool) {
	a, ok := nix.ProjectedStrings(doc.Text(), proven)
	if !ok {
		return Script{}, false
	}
	script := projectedScript(doc, a.Map, a.Detection)
	if shells != nil {
		a.Index.Shells = shells
	}
	script.Native = &Native{Language: Nix, Index: a.Index}
	return script, true
}

func (s *Script) group(scripts []textspan.Span, shells []dialect.Detection) {
	primary := slices.ContainsFunc(shells, func(d dialect.Detection) bool { return d.Shell == s.Detection.Shell })
	for i, span := range scripts {
		d := shells[i]
		if !primary {
			s.Detection, primary = d, true
		}
		if d.Shell == s.Detection.Shell {
			s.scripts = append(s.scripts, span)
			continue
		}
		v := slices.IndexFunc(s.Variants, func(v Variant) bool { return v.Detection.Shell == d.Shell })
		if v < 0 {
			s.Variants = append(s.Variants, Variant{Detection: d})
			v = len(s.Variants) - 1
		}
		s.Variants[v].scripts = append(s.Variants[v].scripts, span)
	}
}

func (s Script) Spans() []textspan.Span { return s.scripts }

func (v Variant) Spans() []textspan.Span { return v.scripts }

func (s Script) Parse(like *parser.Tree) *parser.Tree {
	return s.parse(like, s.scripts, s.Detection.Shell)
}

func (s Script) ParseVariant(v Variant) *parser.Tree {
	return s.parse(nil, v.scripts, v.Detection.Shell)
}

func (s Script) parse(like *parser.Tree, scripts []textspan.Span, shell dialect.Shell) *parser.Tree {
	tree := parser.ParseKept(like, s.Doc.Text(), scripts, shell, s.Doc, s.Doc.Parses())
	tree.Errors = s.authored(scripts, shell, tree.Errors)
	return tree
}

func (s Script) authored(scripts []textspan.Span, shell dialect.Shell, errs []parser.Error) []parser.Error {
	written := func(e parser.Error) bool { return !s.Doc.Synthetic(e.Span.Start) }
	byScript := make([][]parser.Error, len(scripts))
	for _, e := range errs {
		i := min(sort.Search(len(scripts), func(i int) bool { return scripts[i].End > e.Span.Start }), len(scripts)-1)
		byScript[i] = append(byScript[i], e)
	}
	blanked := sync.OnceValue(s.blanked)
	out := make([]parser.Error, 0, len(errs))
	for i, within := range byScript {
		switch {
		case slices.ContainsFunc(within, written):
			within = slices.DeleteFunc(within, func(e parser.Error) bool { return !written(e) })
		case len(within) > 0:
			if own := parser.ParseScripts(blanked(), scripts[i:i+1], shell, s.Doc).Errors; len(own) > 0 {
				within = own
			}
		}
		out = append(out, within...)
	}
	return out
}

func (s Script) blanked() string {
	text := []byte(s.Doc.Text())
	for i, c := range text {
		if c != char.Newline && s.Doc.Synthetic(i) {
			text[i] = char.Space
		}
	}
	return string(text)
}
