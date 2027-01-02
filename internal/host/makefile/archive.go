package makefile

import (
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/text/char"
)

func closesArchive(f namedFile) bool { return strings.HasSuffix(f.name, ")") }

func partOfArchive(f namedFile) bool {
	return !f.symbolic && strings.Contains(f.name, "(") != closesArchive(f)
}

func archiveMembers(files []namedFile) []namedFile {
	if !slices.ContainsFunc(files, partOfArchive) {
		return files
	}
	out := make([]namedFile, 0, len(files))
	if slices.ContainsFunc(files, func(f namedFile) bool { return f.symbolic }) {
		for _, f := range files {
			f.symbolic = true
			out = append(out, f)
		}
		return out
	}
	lastClosing := len(files) - 1
	for lastClosing >= 0 && !closesArchive(files[lastClosing]) {
		lastClosing--
	}
	archive := ""
	for i, f := range files {
		name := fileName(f.name)
		if archive == "" {
			open := strings.IndexByte(name, char.LeftParen)
			if open <= 0 || closesArchive(f) || i >= lastClosing {
				out = append(out, f)
				continue
			}
			archive, name = name[:open+1], name[open+1:]
		}
		if member := strings.TrimSuffix(name, ")"); member != "" {
			f.name = archive + member + ")"
			out = append(out, f)
		}
		if strings.HasSuffix(name, ")") {
			archive = ""
		}
	}
	return out
}

func writtenFiles(words []Word) []namedFile {
	files := make([]namedFile, 0, len(words))
	for _, w := range words {
		files = append(files, namedFile{word: w, name: w.Text, symbolic: w.Expr.Dynamic()})
	}
	return archiveMembers(files)
}

func (f namedFile) literal() bool { return !f.symbolic && !hasPercent(f.name) }

func (f namedFile) partOfName() bool { return fileName(f.name) != fileName(f.word.Text) }
