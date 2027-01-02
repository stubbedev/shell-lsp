package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/host/selector"
)

const languagesUsage = `usage: shell-lsp languages [--json]

Print the files editors should start shell-lsp for, one language per line:
its language identifier, then the file names, *extensions, prefixes*,
excluded *suffixes (prefixed with !) and #!interpreters that select it.
The first language that matches a file wins; a file without an extension
that no name selects is matched by the interpreter of its shebang, directly
or through env.

  --json   print the same as JSON, the format editors/languages.json holds
`

func runLanguages(env Env, args []string) int {
	switch {
	case len(args) == 0:
		writeLanguages(env.Stdout, selector.Served())
		return statusOK
	case len(args) == 1 && args[0] == "--json":
		if err := writeLanguagesJSON(env.Stdout, selector.Served()); err != nil {
			fmt.Fprintf(env.Stderr, "%s: writing the served languages as JSON: %v\n", programName, err)
			return statusFailed
		}
		return statusOK
	}
	fmt.Fprintf(env.Stderr, "%s: languages takes only --json, got %q\n\n%s", programName, args, languagesUsage)
	return statusUsage
}

func writeLanguages(w io.Writer, manifest selector.Manifest) {
	for _, l := range manifest.Languages {
		var selectors []string
		selectors = append(selectors, l.FileNames...)
		for _, ext := range l.Extensions {
			selectors = append(selectors, "*"+ext)
		}
		for _, prefix := range l.Prefixes {
			selectors = append(selectors, prefix+"*")
		}
		for _, suffix := range l.ExcludedSuffixes {
			selectors = append(selectors, "!*"+suffix)
		}
		for _, interpreter := range l.Interpreters {
			selectors = append(selectors, "#!"+interpreter)
		}
		fmt.Fprintf(w, "%s: %s\n", l.LanguageID, strings.Join(selectors, " "))
	}
}

func writeLanguagesJSON(w io.Writer, manifest selector.Manifest) error {
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	return encoder.Encode(manifest)
}
