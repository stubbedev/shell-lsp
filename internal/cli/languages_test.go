package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var editorsLanguages = filepath.Join("..", "..", "editors", "languages.json")

func TestLanguagesJSONIsWhatTheEditorsRead(t *testing.T) {
	t.Parallel()

	got := run(t, t.TempDir(), "", "languages", "--json")
	if got.status != statusOK {
		t.Fatalf("languages --json exited %d: %s", got.status, got.stderr)
	}
	if *update {
		if err := os.WriteFile(editorsLanguages, []byte(got.stdout), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(editorsLanguages)
	if err != nil {
		t.Fatal(err)
	}
	if got.stdout != string(want) {
		t.Errorf("%s differs from `shell-lsp languages --json`; regenerate it with go test ./internal/cli -run TestLanguagesJSONIsWhatTheEditorsRead -update\ngot:\n%s", editorsLanguages, got.stdout)
	}
}

func TestLanguagesListsEverySelectorOfALanguageOnOneLine(t *testing.T) {
	t.Parallel()

	got := run(t, t.TempDir(), "", "languages")
	if got.status != statusOK {
		t.Fatalf("languages exited %d: %s", got.status, got.stderr)
	}
	for _, want := range []string{
		"dockerfile: Dockerfile Containerfile *.Dockerfile *.dockerfile *.Containerfile Dockerfile.* Containerfile.* !*.dockerignore\n",
		"bats: *.bats #!bats\n",
	} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("languages output lacks %q:\n%s", want, got.stdout)
		}
	}
	if !strings.HasPrefix(got.stdout, "makefile: ") {
		t.Errorf("languages output does not start with the makefile line:\n%s", got.stdout)
	}
}

func TestLanguagesRejectsOtherArguments(t *testing.T) {
	t.Parallel()

	got := run(t, t.TempDir(), "", "languages", "--yaml")
	if got.status != statusUsage || !strings.Contains(got.stderr, "takes only --json") {
		t.Errorf("languages --yaml = %d %q, want a usage error", got.status, got.stderr)
	}
}
