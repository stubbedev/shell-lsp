package selector

import (
	"testing"

	"github.com/stubbedev/shell-lsp/internal/host"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
)

func servedBy(t *testing.T, name string) string {
	t.Helper()
	if l, ok := host.FromName(name); ok {
		return l.LanguageID()
	}
	if _, named := dialect.FromFileName(name); !named && !dialect.IsShellFileName(name) {
		return ""
	}
	if dialect.ShellOf(dialect.Bash, dialect.Input{URI: name}).Bats() {
		return dialect.BatsLanguageID
	}
	return dialect.ShellLanguageID
}

func TestEverySelectorPicksItsLanguageInTheServer(t *testing.T) {
	t.Parallel()

	for _, l := range Served().Languages {
		var names []string
		names = append(names, l.FileNames...)
		for _, ext := range l.Extensions {
			names = append(names, "file"+ext)
		}
		for _, prefix := range l.Prefixes {
			names = append(names, prefix+"_suffix")
		}
		for _, name := range names {
			if got := servedBy(t, name); got != l.LanguageID {
				t.Errorf("the selectors give %s to %s, the server %q", name, l.LanguageID, got)
			}
		}
		for _, suffix := range l.ExcludedSuffixes {
			for _, name := range l.FileNames {
				if got := servedBy(t, name+suffix); got != "" {
					t.Errorf("the selectors exclude %s, the server gives it to %q", name+suffix, got)
				}
			}
		}
	}
}

func TestEveryInterpreterPicksItsLanguageInTheServer(t *testing.T) {
	t.Parallel()

	for _, l := range Served().Languages {
		for _, interpreter := range l.Interpreters {
			for _, shebang := range []string{"#!/bin/" + interpreter, "#!/usr/bin/env " + interpreter} {
				text := shebang + "\n"
				d, ok := dialect.FromShebang(text)
				if !ok {
					t.Errorf("the selectors give %q to %s, the server reads no shell from it", shebang, l.LanguageID)
					continue
				}
				bats := dialect.ShellOf(d, dialect.Input{Text: text}).Bats()
				if bats != (l.LanguageID == dialect.BatsLanguageID) {
					t.Errorf("the selectors give %q to %s, the server reads it as bats=%v", shebang, l.LanguageID, bats)
				}
			}
		}
	}
}

func TestEveryListIsPresentForEditorsToRead(t *testing.T) {
	t.Parallel()

	for _, l := range Served().Languages {
		for field, values := range map[string][]string{
			"fileNames": l.FileNames, "extensions": l.Extensions, "prefixes": l.Prefixes,
			"excludedSuffixes": l.ExcludedSuffixes, "interpreters": l.Interpreters,
		} {
			if values == nil {
				t.Errorf("%s has a null %s, which editors would have to special-case", l.LanguageID, field)
			}
		}
	}
}
