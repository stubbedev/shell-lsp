package selector

import (
	"slices"

	"github.com/stubbedev/shell-lsp/internal/host"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
)

type Language struct {
	LanguageID       string   `json:"languageId"`
	FileNames        []string `json:"fileNames"`
	Extensions       []string `json:"extensions"`
	Prefixes         []string `json:"prefixes"`
	ExcludedSuffixes []string `json:"excludedSuffixes"`
	Interpreters     []string `json:"interpreters"`
}

type Manifest struct {
	Languages []Language `json:"languages"`
}

func Served() Manifest {
	var languages []Language
	for _, l := range host.Languages() {
		files := l.Files()
		languages = append(languages, Language{
			LanguageID:       l.LanguageID(),
			FileNames:        list(files.Names),
			Extensions:       list(files.Extensions),
			Prefixes:         list(files.Prefixes),
			ExcludedSuffixes: list(files.Excluded),
			Interpreters:     []string{},
		})
	}
	languages = append(languages,
		Language{
			LanguageID:       dialect.BatsLanguageID,
			FileNames:        []string{},
			Extensions:       []string{dialect.BatsExtension},
			Prefixes:         []string{},
			ExcludedSuffixes: []string{},
			Interpreters:     []string{dialect.BatsInterpreter},
		},
		Language{
			LanguageID:       dialect.ShellLanguageID,
			FileNames:        dialect.FileNames(),
			Extensions:       slices.DeleteFunc(dialect.Extensions(), func(ext string) bool { return ext == dialect.BatsExtension }),
			Prefixes:         dialect.NamePrefixes(),
			ExcludedSuffixes: []string{},
			Interpreters:     dialect.Interpreters(),
		},
	)
	return Manifest{Languages: languages}
}

func list(values []string) []string {
	if values == nil {
		return []string{}
	}
	return slices.Clone(values)
}
