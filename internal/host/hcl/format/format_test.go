package format

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/host/testkit/hosttest"
	"github.com/stubbedev/shell-lsp/internal/testkit/referencetest"
)

var update = flag.Bool("update", false, "rewrite the golden files from what the real hclfmt prints")

const (
	referenceTool    = "hclfmt"
	referenceModule  = "github.com/hashicorp/hcl/v2"
	referenceVersion = "v2.25.0"
	versionEnv       = "HCLFMT_VERSION"
	repositoryRoot   = "../../../.."
)

var (
	casesInput  = filepath.Join("testdata", "cases.txt")
	casesGolden = filepath.Join("testdata", "cases.golden")
	repoGoldens = filepath.Join("testdata", "repo")
)

func corpusFiles(t testing.TB) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(filepath.Join(repositoryRoot, "corpus", "hcl"), func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && strings.HasSuffix(path, ".hcl") {
			out = append(out, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) == 0 {
		t.Fatal("corpus/hcl holds no .hcl files")
	}
	return out
}

func repositoryGolden(t testing.TB, path string) string {
	t.Helper()
	rel, err := filepath.Rel(repositoryRoot, path)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(repoGoldens, rel+".golden")
}

func readFile(t testing.TB, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func writeAtomically(t testing.TB, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.WriteString(content); err != nil {
		t.Fatal(err)
	}
	if err := tmp.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		t.Fatal(err)
	}
}

func referenceVersionOf(tb testing.TB) (string, error) {
	tb.Helper()
	path, err := exec.LookPath(referenceTool)
	if err != nil {
		return "", err
	}
	out, err := exec.CommandContext(tb.Context(), "go", "version", "-m", path).Output()
	if err != nil {
		return "", fmt.Errorf("reading the build information of %s: %w", path, err)
	}
	for line := range strings.SplitSeq(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 || fields[0] != "mod" || fields[1] != referenceModule {
			continue
		}
		if fields[2] != "(devel)" {
			return fields[2], nil
		}
		if v := os.Getenv(versionEnv); v != "" {
			return v, nil
		}
		return "", fmt.Errorf("%s was built from a %s source tree without its version; set %s to it, as the dev shell does", path, referenceModule, versionEnv)
	}
	return "", fmt.Errorf("%s is not built from %s", path, referenceModule)
}

func requireReference(t *testing.T) {
	t.Helper()
	got, err := referenceVersionOf(t)
	if err != nil {
		t.Fatalf("-update needs %s of %s %s on PATH: %v", referenceTool, referenceModule, referenceVersion, err)
	}
	if got != referenceVersion {
		t.Fatalf("the golden files are recorded with %s %s, but %s is installed", referenceModule, referenceVersion, got)
	}
}

func referenceFormat(t testing.TB, src string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), referenceTool)
	cmd.Stdin = strings.NewReader(src)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s refused %q: %v: %s", referenceTool, src, err, stderr.String())
	}
	return string(out)
}

func TestCases(t *testing.T) {
	t.Parallel()
	if *update {
		requireReference(t)
		var golden strings.Builder
		for _, c := range hosttest.Sections(t, casesInput) {
			fmt.Fprintf(&golden, "-- %s --\n%s", c.Name, referenceFormat(t, c.Text))
		}
		writeAtomically(t, casesGolden, golden.String())
	}
	inputs := hosttest.Sections(t, casesInput)
	goldens := hosttest.Sections(t, casesGolden)
	if len(inputs) != len(goldens) {
		t.Fatalf("%d inputs but %d goldens", len(inputs), len(goldens))
	}
	for i, input := range inputs {
		t.Run(input.Name, func(t *testing.T) {
			t.Parallel()
			assertFormats(t, input.Text, goldens[i].Text)
		})
	}
}

func TestCorpusFiles(t *testing.T) {
	t.Parallel()
	if *update {
		requireReference(t)
		for _, path := range corpusFiles(t) {
			writeAtomically(t, repositoryGolden(t, path), referenceFormat(t, readFile(t, path)))
		}
	}
	for _, path := range corpusFiles(t) {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			assertFormats(t, readFile(t, path), readFile(t, repositoryGolden(t, path)))
		})
	}
}

func assertFormats(t *testing.T, input, want string) {
	t.Helper()
	got, err := Format(input)
	if err != nil {
		t.Fatalf("Format(%q): %v", input, err)
	}
	if got != want {
		t.Errorf("Format(%q)\n got: %q\nwant: %q", input, got, want)
	}
	again, err := Format(got)
	if err != nil || again != got {
		t.Errorf("formatting %q again gives %q, %v", got, again, err)
	}
}

func TestRefusesSyntaxErrors(t *testing.T) {
	t.Parallel()
	for _, src := range []string{"a = \n", "b {\n", "a = \"x\n", "a = 1 2\n"} {
		if out, err := Format(src); err == nil {
			t.Errorf("Format(%q) = %q, want an error", src, out)
		}
	}
}

func TestAgreesWithLiveHclfmt(t *testing.T) {
	t.Parallel()
	if got, err := referenceVersionOf(t); err != nil || got != referenceVersion {
		referencetest.Unavailable(t, fmt.Sprintf("comparing with the live reference needs %s of %s %s on PATH (found %q, %v)", referenceTool, referenceModule, referenceVersion, got, err))
	}
	inputs := hosttest.Sections(t, casesInput)
	for _, path := range corpusFiles(t) {
		inputs = append(inputs, hosttest.Case{Name: path, Text: readFile(t, path)})
	}
	for _, c := range inputs {
		want := referenceFormat(t, c.Text)
		got, err := Format(c.Text)
		if err != nil || got != want {
			t.Errorf("%s differs from %s: %v\n got: %q\nwant: %q", c.Name, referenceTool, err, got, want)
		}
	}
}
