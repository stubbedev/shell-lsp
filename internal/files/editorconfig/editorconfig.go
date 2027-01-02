package editorconfig

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/stubbedev/shell-lsp/internal/files/watch/diskwatch"
	"github.com/stubbedev/shell-lsp/internal/files/watch/filecache"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

const FileName = ".editorconfig"

const (
	unset         = "unset"
	byteOrderMark = "\uFEFF"
)

type Properties map[string]string

type File struct {
	Root     bool
	sections []section
}

type section struct {
	glob     pattern
	language string
	values   [][2]string
}

func Parse(data []byte, dir string) (File, error) {
	var f File
	var current *section
	for number, raw := range strings.Split(strings.TrimPrefix(string(data), byteOrderMark), "\n") {
		content := strings.TrimSpace(lexLine(raw).content)
		switch {
		case content == "":
			continue
		case content[0] == char.LeftBracket && content[len(content)-1] == char.RightBracket:
			s, err := newSection(content[1:len(content)-1], dir)
			if err != nil {
				return File{}, fmt.Errorf("line %d: %w", number+1, err)
			}
			f.sections = append(f.sections, s)
			current = &f.sections[len(f.sections)-1]
			continue
		}
		key, value, ok := strings.Cut(content, "=")
		if !ok {
			return File{}, fmt.Errorf("line %d: %q is neither a section, a property nor a comment", number+1, content)
		}
		key, value = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(value)
		if current == nil {
			if key == "root" {
				f.Root = strings.EqualFold(value, "true")
			}
			continue
		}
		current.values = append(current.values, [2]string{key, value})
	}
	return f, nil
}

// A line is its content and the comment after it, which together are the line as
// written. As in shfmt, a comment starts at a `#` or `;` at the start of the
// line or after a space.
type line struct{ content, comment string }

func lexLine(raw string) line {
	space := true
	for i := range len(raw) {
		switch raw[i] {
		case char.Hash, char.Semicolon:
			if space {
				return line{content: raw[:i], comment: raw[i:]}
			}
			space = false
		case char.Space, char.Tab:
			space = true
		default:
			space = false
		}
	}
	return line{content: raw}
}

func newSection(header, dir string) (section, error) {
	if language, ok := strings.CutPrefix(header, "["); ok && strings.HasSuffix(language, "]") {
		return section{language: strings.ToLower(strings.TrimSuffix(language, "]"))}, nil
	}
	glob, err := compilePattern(header, filepath.ToSlash(dir))
	if err != nil {
		return section{}, err
	}
	return section{glob: glob}, nil
}

func (f File) apply(props Properties, path string, languages []string) {
	slashed := filepath.ToSlash(path)
	for _, s := range f.sections {
		if s.language != "" && !slices.Contains(languages, s.language) {
			continue
		}
		if s.language == "" && !s.glob.matches(slashed) {
			continue
		}
		for _, kv := range s.values {
			if strings.EqualFold(kv[1], unset) {
				delete(props, kv[0])
				continue
			}
			props[kv[0]] = kv[1]
		}
	}
}

type Resolver struct {
	files *filecache.Cache[File]
}

func NewResolver(read filecache.ReadFile, now func() time.Time, recheck time.Duration) *Resolver {
	parse := func(path string, data []byte) (File, error) {
		f, err := Parse(data, filepath.Dir(path))
		if err != nil {
			return File{}, fmt.Errorf("%s: %w", path, err)
		}
		return f, nil
	}
	return &Resolver{files: filecache.New(read, parse, now, recheck)}
}

func (r *Resolver) Watch(disk *diskwatch.Watcher) { r.files.Watch(disk) }

func (r *Resolver) Properties(path string, languages []string) (Properties, error) {
	var chain []File
	for dir := filepath.Dir(path); ; {
		f, present, err := r.files.Load(filepath.Join(dir, FileName))
		if err != nil {
			return nil, err
		}
		if present {
			chain = append(chain, f)
			if f.Root {
				break
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	props := Properties{}
	for _, f := range slices.Backward(chain) {
		f.apply(props, path, languages)
	}
	return props, nil
}

func (r *Resolver) Invalidate(path string) {
	r.files.Invalidate(path)
}

func (r *Resolver) InvalidateAll() { r.files.InvalidateAll() }
