package perf

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stubbedev/shell-lsp/internal/editor/diagnostics"
	"github.com/stubbedev/shell-lsp/internal/editor/docstore"
	"github.com/stubbedev/shell-lsp/internal/editor/protocol/lsp"
	"github.com/stubbedev/shell-lsp/internal/files/git/gitrepo"
	"github.com/stubbedev/shell-lsp/internal/files/workspace"
	"github.com/stubbedev/shell-lsp/internal/shell/analysis/navigation"
	"github.com/stubbedev/shell-lsp/internal/shell/analysis/semantic"
	"github.com/stubbedev/shell-lsp/internal/shell/analysis/structure"
	"github.com/stubbedev/shell-lsp/internal/shell/builtin/manpage"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/embedded"
	"github.com/stubbedev/shell-lsp/internal/shell/format"
	"github.com/stubbedev/shell-lsp/internal/shell/ide/actions"
	"github.com/stubbedev/shell-lsp/internal/shell/ide/assist"
	"github.com/stubbedev/shell-lsp/internal/shell/ide/completion"
	"github.com/stubbedev/shell-lsp/internal/shell/ide/hover"
	"github.com/stubbedev/shell-lsp/internal/shell/lint"
	"github.com/stubbedev/shell-lsp/internal/shell/lint/filelint"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

type offlineEnv struct{}

func (offlineEnv) Executables() []string {
	names := make([]string, 3000)
	for i := range names {
		names[i] = fmt.Sprintf("cmd%04d", i)
	}
	return names
}
func (offlineEnv) ReadDir(string) ([]completion.DirEntry, error) { return nil, os.ErrNotExist }
func (offlineEnv) Home() string                                  { return "/home/u" }
func (offlineEnv) WorkDir() (string, error)                      { return "/work", nil }
func (offlineEnv) EnvironmentNames() []string                    { return []string{"HOME", "PATH"} }
func (offlineEnv) Options(context.Context, string, []string) ([]manpage.Option, error) {
	return nil, manpage.ErrNoPage
}

func (offlineEnv) Subcommands(context.Context, string, []string) (manpage.Listing, error) {
	return manpage.Listing{}, nil
}

type offlineCommands struct{}

func (offlineCommands) Describe(context.Context, string) (string, error) { return "external", nil }

func (offlineCommands) Subcommand(context.Context, string, []string) (manpage.Subcommand, error) {
	return manpage.Subcommand{}, manpage.ErrNoPage
}

func (offlineCommands) Options(context.Context, string, []string) ([]manpage.Option, error) {
	return nil, manpage.ErrNoPage
}

var (
	text         = LargeScript(10000)
	embeddedText = EmbeddedScript(2000)
)

func document() *docstore.Document {
	return docstore.NewDocument("file:///large.bash", "shellscript", 1, text)
}

func BenchmarkParse(b *testing.B) {
	for b.Loop() {
		parser.Parse(text, dialect.Bash)
	}
}

func syntaxDiagnostics(doc *docstore.Document) []lsp.Diagnostic {
	file := workspace.Parse("", doc, nil, func(dialect.Input) dialect.Detection {
		return dialect.Detection{Shell: dialect.Bash.Shell(), Source: dialect.SourceOverride}
	})
	return diagnostics.Lint(filelint.ParseFailures(file, filelint.Settings{}), doc.Positions(docstore.EncodingUTF16), false)
}

func BenchmarkSyntaxDiagnostics(b *testing.B) {
	doc := document()
	for b.Loop() {
		syntaxDiagnostics(doc)
	}
}

func BenchmarkLint(b *testing.B) {
	tree := parser.Parse(text, dialect.Bash)
	for b.Loop() {
		lint.Check(tree, nil, lint.Options{})
	}
}

func BenchmarkCompletion(b *testing.B) {
	tree := parser.Parse(text, dialect.Bash)
	offset := strings.LastIndex(text, `"${items[@]}"`) + 4
	for b.Loop() {
		if _, err := completion.Complete(b.Context(), completion.Input{Tree: tree, Offset: offset, Env: offlineEnv{}}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkHover(b *testing.B) {
	tree := parser.Parse(text, dialect.Bash)
	offset := strings.LastIndex(text, "$count")
	for b.Loop() {
		if _, _, err := hover.Hover(b.Context(), hover.Input{Tree: tree, Offset: offset, Commands: offlineCommands{}}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSemanticTokens(b *testing.B) {
	tree := parser.Parse(text, dialect.Bash)
	for b.Loop() {
		semantic.Tokens(tree, nil, nil, embedded.Find(tree))
	}
}

func BenchmarkEmbeddedPrograms(b *testing.B) {
	tree := parser.Parse(embeddedText, dialect.Bash)
	for b.Loop() {
		semantic.Tokens(tree, nil, nil, embedded.Find(tree))
	}
}

func BenchmarkSymbols(b *testing.B) {
	tree := parser.Parse(text, dialect.Bash)
	for b.Loop() {
		structure.Symbols(tree)
	}
}

const (
	budgetRuns       = 21
	completionBudget = 50 * time.Millisecond
	diagnosticBudget = 200 * time.Millisecond
	lintParseRatio   = 8
)

func medianRatio(measured, reference func()) float64 {
	measuredSamples := make([]time.Duration, budgetRuns)
	referenceSamples := make([]time.Duration, budgetRuns)
	for i := range budgetRuns {
		start := time.Now()
		measured()
		measuredSamples[i] = time.Since(start)
		start = time.Now()
		reference()
		referenceSamples[i] = time.Since(start)
	}
	slices.Sort(measuredSamples)
	slices.Sort(referenceSamples)
	return float64(measuredSamples[budgetRuns/2]) / float64(referenceSamples[budgetRuns/2])
}

func median(t *testing.T, run func()) time.Duration {
	t.Helper()

	samples := make([]time.Duration, budgetRuns)
	for i := range samples {
		start := time.Now()
		run()
		samples[i] = time.Since(start)
	}
	slices.Sort(samples)
	return samples[len(samples)/2]
}

func TestBudgets(t *testing.T) {
	if testing.Short() {
		t.Skip("budgets are measured in full test runs")
	}
	if RaceDetector {
		t.Skip("the race detector slows execution several-fold, so wall-clock budgets do not apply")
	}
	doc := document()
	diagnose := median(t, func() { syntaxDiagnostics(doc) })
	if diagnose > diagnosticBudget {
		t.Errorf("parse + syntax diagnostics median = %v over 10k lines, budget %v", diagnose, diagnosticBudget)
	}
	tree := parser.Parse(text, dialect.Bash)
	lintRatio := medianRatio(func() { lint.Check(tree, nil, lint.Options{}) }, func() { parser.Parse(text, dialect.Bash) })
	if lintRatio > lintParseRatio {
		t.Errorf("lint takes %.1fx as long as parsing the same 10k lines, budget %dx", lintRatio, lintParseRatio)
	}
	offsets := []int{strings.LastIndex(text, `"${items[@]}"`) + 4, strings.LastIndex(text, "\tif ") + 1, strings.LastIndex(text, "grep ") + 2}
	for _, offset := range offsets {
		complete := median(t, func() {
			if _, err := completion.Complete(t.Context(), completion.Input{Tree: tree, Offset: offset, Env: offlineEnv{}}); err != nil {
				t.Fatal(err)
			}
		})
		if complete > completionBudget {
			t.Errorf("completion at %d median = %v over 10k lines, budget %v", offset, complete, completionBudget)
		}
	}
	t.Logf("median: diagnostics %v; lint %.1fx parse", diagnose, lintRatio)
}

func benchFile() *workspace.File {
	doc := document()
	return &workspace.File{Path: "/w/large.bash", URI: doc.URI, Doc: doc, Tree: parser.Parse(text, dialect.Bash)}
}

func benchEnv() navigation.Env {
	ws := workspace.New(func(string) (*workspace.File, bool) { return nil, false }, workspace.Detect, gitrepo.Environment{})
	return navigation.Env{Loader: ws}
}

func BenchmarkFolds(b *testing.B) {
	file := benchFile()
	for b.Loop() {
		structure.Folds(file.Tree, func(o int) int { return int(file.Doc.OffsetToPosition(o, docstore.EncodingUTF16).Line) })
	}
}

func BenchmarkReferencesLocal(b *testing.B) {
	file := benchFile()
	offset := strings.LastIndex(text, "$count")
	for b.Loop() {
		if _, err := navigation.References(b.Context(), file, offset+1, benchEnv(), nil, true); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkReferencesGlobalFunction(b *testing.B) {
	file := benchFile()
	offset := strings.LastIndex(text, "\nstep_") + 1
	for b.Loop() {
		if _, err := navigation.References(b.Context(), file, offset, benchEnv(), nil, true); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDefinition(b *testing.B) {
	file := benchFile()
	offset := strings.LastIndex(text, "$count") + 1
	for b.Loop() {
		if _, err := navigation.Definition(b.Context(), file, offset, benchEnv(), nil, navigation.ModeDefinition); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkInlayHints(b *testing.B) {
	file := benchFile()
	lookup := func(name string) (*parser.Tree, parser.Function, bool) {
		fn, ok := file.Tree.FunctionNamed(name)
		return file.Tree, fn, ok
	}
	for b.Loop() {
		assist.InlayHints(file, textspan.Span{Start: 0, End: len(text)}, lookup, benchEnv())
	}
}

func BenchmarkCodeActions(b *testing.B) {
	tree := parser.Parse(text, dialect.Bash)
	offset := strings.LastIndex(text, "count=0")
	for b.Loop() {
		actions.Actions(actions.Input{Tree: tree, Selection: textspan.Span{Start: offset, End: offset + 5}})
	}
}

func BenchmarkFormat(b *testing.B) {
	tree := parser.Parse(text, dialect.Bash)
	for b.Loop() {
		formatted, err := format.Format(&tree.Parsed, format.Options{})
		if err != nil {
			b.Fatal(err)
		}
		format.Edits(text, formatted)
	}
}

func BenchmarkFormatFormatted(b *testing.B) {
	formatted, err := format.Format(parser.ParseOnly(text, dialect.ShellOf(dialect.Bash, dialect.Input{Text: text})), format.Options{})
	if err != nil {
		b.Fatal(err)
	}
	tree := parser.Parse(formatted, dialect.Bash)
	for b.Loop() {
		again, err := format.Format(&tree.Parsed, format.Options{})
		if err != nil {
			b.Fatal(err)
		}
		format.Edits(formatted, again)
	}
}

func BenchmarkSelection(b *testing.B) {
	tree := parser.Parse(text, dialect.Bash)
	offset := strings.LastIndex(text, "$count")
	for b.Loop() {
		structure.SelectionPath(tree, offset)
	}
}

func BenchmarkDocumentChange(b *testing.B) {
	store := docstore.NewStore()
	store.Open(lsp.TextDocumentItem{URI: "file:///large.bash", Version: 1, Text: text})
	version := int32(1)
	change := []lsp.TextDocumentContentChangeEvent{{Range: &lsp.Range{Start: lsp.Position{Line: 5000}, End: lsp.Position{Line: 5000}}, Text: "x"}}
	for b.Loop() {
		version++
		if err := store.Change("file:///large.bash", version, change); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDetect(b *testing.B) {
	for b.Loop() {
		dialect.Detect(nil, dialect.Input{URI: "file:///w/large", Text: text})
	}
}

func largeWorkspace(b *testing.B) (*workspace.Workspace, *workspace.File) {
	b.Helper()

	root := b.TempDir()
	for i := range 1500 {
		dir := filepath.Join(root, fmt.Sprintf("pkg%02d", i%30))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			b.Fatal(err)
		}
		body := fmt.Sprintf("source ../lib.sh\nhelper_%d() { shared \"$1\"; }\nhelper_%d x\n", i, i)
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%04d.sh", i)), []byte(body), 0o600); err != nil {
			b.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "lib.sh"), []byte("shared() { echo \"$1\"; }\n"), 0o600); err != nil {
		b.Fatal(err)
	}
	ws := workspace.New(func(string) (*workspace.File, bool) { return nil, false }, workspace.Detect, gitrepo.Environment{})
	ws.SetRoots([]string{root})
	lib, err := ws.Load(filepath.Join(root, "lib.sh"))
	if err != nil {
		b.Fatal(err)
	}
	return ws, lib
}

func BenchmarkWorkspaceReferences(b *testing.B) {
	ws, lib := largeWorkspace(b)
	benchmarkReferences(b, ws, lib)
}

func BenchmarkWorkspaceReferencesWatched(b *testing.B) {
	ws, lib := largeWorkspace(b)
	ws.SetWatched(true)
	benchmarkReferences(b, ws, lib)
}

func benchmarkReferences(b *testing.B, ws *workspace.Workspace, lib *workspace.File) {
	b.Helper()

	env := navigation.Env{Loader: ws, Roots: ws.Roots()}
	files := func(ctx context.Context) ([]*workspace.File, error) {
		paths, err := ws.ShellFiles(ctx)
		if err != nil {
			return nil, err
		}
		return ws.LoadAll(ctx, paths, runtime.GOMAXPROCS(0), func(int, int) {})
	}
	if _, err := navigation.References(b.Context(), lib, 0, env, files, true); err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		refs, err := navigation.References(b.Context(), lib, 0, env, files, true)
		if err != nil || len(refs) != 1501 {
			b.Fatalf("references = %d, %v", len(refs), err)
		}
	}
}

func BenchmarkWorkspaceScan(b *testing.B) {
	ws, _ := largeWorkspace(b)
	for b.Loop() {
		if _, err := ws.ShellFiles(b.Context()); err != nil {
			b.Fatal(err)
		}
	}
}
