package makefile

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/host/model"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

const (
	targetsEnd = ":;"
	ambiguous  = `#\`
)

type value struct {
	text     string
	known    bool
	existing bool
	blank    bool
	assumed  bool
}

func knownValue(text string) value { return value{text: text, known: true} }

func (v value) after(inputs ...value) value {
	v.assumed = v.assumed || slices.ContainsFunc(inputs, func(in value) bool { return in.assumed })
	return v
}

func (v value) mayExist() bool {
	if v.known {
		return existingPaths(v.text)
	}
	return v.existing || v.blank
}

func (v value) mayBeBlank() bool { return v.blank || v.known && blankText(v.text) }

func join(a, b value) value {
	if a.known && b.known {
		return knownValue(a.text+" "+b.text).after(a, b)
	}
	return value{existing: a.mayExist() && b.mayExist(), blank: a.mayBeBlank() && b.mayBeBlank()}
}

// JoinedWords is the value of words that stand next to each other.
func (p *reader) joinedWords(words []Word) value {
	var text strings.Builder
	known := knownValue("")
	for i, w := range words {
		v := p.exprValue(w.Expr, w.Span.Start, nil)
		if !v.known {
			known.text = text.String()
			out := join(known, v)
			for _, rest := range words[i+1:] {
				out = join(out, p.exprValue(rest.Expr, rest.Span.Start, nil))
			}
			return out
		}
		text.WriteByte(char.Space)
		text.WriteString(v.text)
		known = known.after(v)
	}
	known.text = text.String()
	return known
}

func fileWords(s string) []string {
	return strings.FieldsFunc(strings.ReplaceAll(s, "\\\n", " "), func(r rune) bool { return strings.ContainsRune(whitespace+"\n", r) })
}

func existingPaths(s string) bool {
	return !slices.ContainsFunc(fileWords(s), func(w string) bool { return !existingPath(w) })
}

func existingPath(w string) bool {
	return machinePath(w) || !slices.ContainsFunc(strings.Split(w, "/"), func(part string) bool {
		return part != "" && part != "." && part != ".."
	})
}

func machinePath(w string) bool { return strings.HasPrefix(w, "/") || strings.HasPrefix(w, "~") }

func fileName(w string) string {
	for len(w) > 2 && strings.HasPrefix(w, "./") {
		rest := strings.TrimLeft(w[2:], "/")
		if rest == "" {
			return "./"
		}
		w = rest
	}
	return w
}

type namedFile struct {
	word     Word
	name     string
	assumed  bool
	symbolic bool
}

func (f *File) evaluator() *reader { return &reader{text: f.Text, file: f} }

type fileSet struct {
	files []namedFile
	seen  map[string]bool
}

func newFileSet(size int) *fileSet {
	return &fileSet{files: make([]namedFile, 0, size), seen: make(map[string]bool, size)}
}

func (s *fileSet) add(f namedFile) {
	if !f.symbolic {
		f.name = fileName(f.name)
	}
	if !s.seen[f.name] {
		s.seen[f.name] = true
		s.files = append(s.files, f)
	}
}

func (p *reader) namedFiles(words []Word) []namedFile {
	files, _ := p.recipeTargets(words)
	return slices.DeleteFunc(files, func(f namedFile) bool { return f.symbolic })
}

func (p *reader) recipeTargets(words []Word) ([]namedFile, bool) {
	files := make([]namedFile, 0, len(words))
	for _, w := range words {
		if !w.Expr.Dynamic() {
			files = append(files, namedFile{word: w, name: w.Text})
			continue
		}
		v := p.exprValue(w.Expr, w.Span.Start, nil)
		if !v.known {
			files = append(files, namedFile{word: w, name: w.Text, symbolic: true})
			continue
		}
		for _, name := range fileWords(v.text) {
			files = append(files, namedFile{word: w, name: name, assumed: v.assumed})
		}
	}
	out := newFileSet(len(files))
	known := true
	for _, f := range archiveMembers(files) {
		if hasPercent(f.name) {
			known = false
			continue
		}
		out.add(f)
	}
	return out.files, known
}

func (p *reader) settledTargets(words []Word) []namedFile {
	files := make([]namedFile, 0, len(words))
	for _, w := range words {
		if !w.Expr.Dynamic() {
			files = append(files, namedFile{word: w, name: w.Text})
			continue
		}
		v := p.exprValue(w.Expr, w.Span.Start, nil)
		if v.known && strings.ContainsAny(v.text, targetsEnd) {
			break
		}
		if !v.known || strings.ContainsAny(v.text, ambiguous) || !p.sure(w, v) {
			files = append(files, namedFile{word: w, name: w.Text, symbolic: true})
			continue
		}
		for _, name := range fileWords(v.text) {
			files = append(files, namedFile{word: w, name: name})
		}
	}
	out := newFileSet(len(files))
	for _, f := range archiveMembers(files) {
		out.add(f)
	}
	return out.files
}

func (p *reader) sameExpansion(w Word, from, to int) bool {
	names, ok := p.dependencies(w.Expr)
	if !ok {
		return false
	}
	between := func(s Span) bool { return from < s.End && s.End <= to }
	if slices.ContainsFunc(p.file.Assignments, func(a *Assignment) bool {
		return len(a.Targets) == 0 && between(a.Span) && names[a.Name.Text]
	}) {
		return false
	}
	return !slices.ContainsFunc(p.file.Directives, func(d *Directive) bool {
		return between(d.Span) && slices.ContainsFunc(d.Names, func(n Word) bool { return n.Expr.Dynamic() || names[n.Text] })
	})
}

func (p *reader) dependencies(e Expr) (map[string]bool, bool) {
	if p.file.computed {
		return nil, false
	}
	names := map[string]bool{}
	var walk func(p *reader, e Expr) bool
	walk = func(p *reader, e Expr) bool {
		for _, n := range e.Nodes {
			switch {
			case n.Unterminated:
				return false
			case n.Kind == NodeText, n.Unbalanced && n.Kind == NodeReference:
				continue
			case n.Kind == NodeCall:
				name, _ := n.Name.Literal(p.text)
				if _, ok := textFunctions[name]; !ok {
					return false
				}
			default:
				name, ok := p.resolvedName(n.Name, e.Span.Start, nil)
				if !ok {
					return false
				}
				if !names[name] {
					names[name] = true
					if slices.ContainsFunc(p.file.assigned[name], func(a *Assignment) bool {
						return len(a.Targets) == 0 && !walk(p.file.valueOf(a))
					}) {
						return false
					}
				}
			}
			if slices.ContainsFunc(n.Args, func(arg Expr) bool { return !walk(p, arg) }) {
				return false
			}
		}
		return true
	}
	return names, walk(p, e)
}

func (f *File) valueOf(a *Assignment) (*reader, Expr) {
	if len(a.Readings) == 0 {
		return f.evaluator(), a.Value
	}
	return a.latest().reader(f), a.latest().Value
}

func (r *Reading) reader(f *File) *reader { return &reader{text: r.Text, file: f} }

func (p *reader) surelyEmpty(w Word) bool {
	v := p.exprValue(w.Expr, w.Span.Start, nil)
	return v.known && v.text == "" && p.sure(w, v)
}

func (p *reader) sure(w Word, v value) bool {
	if !w.Expr.Dynamic() {
		return true
	}
	if v.assumed || len(p.open) > 0 {
		return false
	}
	names, ok := p.dependencies(w.Expr)
	if !ok || p.evaluating {
		return false
	}
	for name := range names {
		if !p.file.settles(name) {
			return false
		}
	}
	return true
}

func (p *reader) evaluates(e Expr) bool {
	found := false
	Walk(e, func(n Node) bool {
		name, _ := n.Name.Literal(p.text)
		found = found || n.Kind == NodeCall && slices.Contains(evaluatingFunctions, name)
		return !found
	})
	return found
}

func (f *File) settles(name string) bool {
	since := -1
	for _, a := range f.assigned[name] {
		if len(a.Targets) > 0 {
			continue
		}
		if slices.ContainsFunc(a.Modifiers, func(m Word) bool { return m.Text == overrideWord }) || slices.ContainsFunc(f.Conditionals, func(c *Conditional) bool {
			return c.Span.Start <= a.Span.Start && a.Span.Start < c.Span.End
		}) {
			return false
		}
		if slices.Contains(simpleOps, a.Op) {
			since = a.Span.Start
		}
	}
	return since >= 0 && !slices.ContainsFunc(f.Includes, func(inc *Include) bool { return inc.Span.Start > since }) && !slices.ContainsFunc(f.Directives, func(d *Directive) bool {
		return d.Span.Start > since && slices.Contains(loadDirectives, d.Keyword.Text)
	})
}

type expansion struct {
	name   string
	before int
}

func (p *reader) constant(n Node) (string, bool) {
	v := p.nodeValue(n, n.Span.Start, nil)
	return v.text, v.known
}

func (p *reader) constantText(e Expr) (string, bool) {
	v := p.exprValue(e, e.Span.Start, nil)
	return v.text, v.known
}

func (p *reader) nodeValue(n Node, before int, expanding []expansion) value {
	switch n.Kind {
	case NodeText:
		return knownValue(p.text[n.Span.Start:n.Span.End])
	case NodeSubstitution:
		return p.substitutionValue(n, before, expanding)
	case NodeCall:
		return p.callValue(n, before, expanding)
	case NodeReference:
		return p.referenceValue(n, before, expanding)
	}
	panic(fmt.Sprintf("makefile: node kind %d has no value", n.Kind))
}

func (p *reader) referenceValue(n Node, before int, expanding []expansion) value {
	if n.Unbalanced {
		return knownValue("")
	}
	name, ok := p.resolvedName(n.Name, before, expanding)
	if n.Unterminated || !ok {
		return value{}
	}
	self := expansion{name: name, before: before}
	if slices.Contains(expanding, self) {
		p.file.values.cyclesCut.Add(1)
		return value{}
	}
	return p.file.values.of(self, func() value {
		return p.expandedValue(name, before, append(slices.Clip(expanding), self))
	})
}

func (p *reader) expandedValue(name string, before int, expanding []expansion) value {
	inherited := FromEnvironment(name)
	program, known := programDefaults[name]
	if defaulted(name) && !inherited && !known {
		return value{}
	}
	v, defined, immediate, unwritten := knownValue(""), false, false, false
	switch {
	case inherited:
		v = value{existing: true, blank: true}
	case known:
		v, defined = knownValue(program), true
	}
	initial, preset := v, defined || inherited
	for _, a := range p.file.assigned[name] {
		if len(a.Targets) > 0 || a.Span.End > before {
			continue
		}
		defined = defined || p.file.declares(name, 0, a.Span.Start)
		if a.Define {
			return value{}
		}
		switch {
		case len(a.Readings) > 0 && a.Readings[0].joins():
			r := a.Readings[0]
			v = r.reader(p.file).exprValue(r.Value, before, expanding)
			switch head := r.Fragments[0].Assignment.Op; {
			case preset && head == "?=":
				return value{}
			case preset && head == "+=":
				v = join(initial, v)
			}
			defined, inherited, unwritten = true, false, false
		case a.Op == "?=" && known:
		case a.Op == "?=" && slices.Contains(predefined, name):
			return value{}
		case a.Op == "?=" && inherited:
			assigned := p.assignedValue(a, false, before, expanding)
			v, defined = value{existing: v.mayExist() && assigned.mayExist(), blank: assigned.mayBeBlank()}, true
		case a.Op == "?=" && defined:
		case a.Op == "+=" && (defined || inherited):
			added := p.assignedValue(a, immediate, before, expanding)
			switch {
			case a.writesNothing(immediate, added):
			case unwritten:
				v, unwritten = added.after(v), false
			default:
				v = join(v, added)
			}
			defined, inherited = true, false
		case a.Op == "+=", a.Op == "?=", slices.Contains(simpleOps, a.Op):
			immediate = a.Op == ":=" || a.Op == "::="
			once := immediate || a.Op == ":::="
			v, defined, inherited = p.assignedValue(a, once, before, expanding), true, false
			unwritten = a.writesNothing(once, v)
		default:
			return value{}
		}
	}
	v.assumed = v.assumed || !defined && !inherited
	return v
}

func (a *Assignment) writesNothing(expandedOnce bool, v value) bool {
	return a.Value.Span.Start == a.Value.Span.End || expandedOnce && v.known && v.text == ""
}

func defaulted(name string) bool {
	_, builtin := Builtins.Lookup(model.KindVariable, name)
	return builtin && !automatic(name) && !slices.Contains(unsetByDefault, name)
}

func (p *reader) substitutionValue(n Node, before int, expanding []expansion) value {
	v := p.nodeValue(Node{Kind: NodeReference, Span: n.Span, Name: n.Name, Braced: n.Braced}, before, expanding)
	from := p.exprValue(n.Args[0], before, expanding)
	to := p.exprValue(n.Args[1], before, expanding)
	switch {
	case !from.known || !to.known || strings.ContainsRune(from.text, char.Backslash) || strings.ContainsRune(to.text, char.Backslash):
		return value{}
	case !v.known:
		return value{existing: v.existing, blank: v.blank}
	}
	return knownValue(substituted(v.text, from.text, to.text)).after(v, from, to)
}

func substituted(value, from, to string) string {
	if !strings.Contains(from, "%") {
		from, to = "%"+from, "%"+to
	}
	return patsubst(from, to, value)
}

func patsubst(pattern, replacement, value string) string {
	prefix, suffix, wild := strings.Cut(pattern, "%")
	head, tail, stemmed := strings.Cut(replacement, "%")
	words := fileWords(value)
	for i, w := range words {
		switch {
		case !wild:
			if w == pattern {
				words[i] = replacement
			}
		case len(w) < len(prefix)+len(suffix) || !strings.HasPrefix(w, prefix) || !strings.HasSuffix(w, suffix):
		case stemmed:
			words[i] = head + w[len(prefix):len(w)-len(suffix)] + tail
		default:
			words[i] = replacement
		}
	}
	return strings.Join(words, " ")
}

func (p *reader) assignedValue(a *Assignment, immediate bool, before int, expanding []expansion) value {
	source := p.file.evaluator()
	if literal, ok := a.Value.Literal(source.text); ok {
		return knownValue(literal)
	}
	if immediate {
		before = a.Span.Start
	}
	return source.exprValue(a.Value, before, expanding)
}

func (p *reader) exprValue(e Expr, before int, expanding []expansion) value {
	segments := []string{""}
	assumed, existing, blank := false, true, true
	for _, n := range e.Nodes {
		v := p.nodeValue(n, before, expanding)
		switch {
		case v.known:
			segments[len(segments)-1] += v.text
			assumed = assumed || v.assumed
		case !v.existing && !v.blank:
			return value{}
		default:
			existing, blank = existing && v.existing, blank && v.blank
			segments = append(segments, "")
		}
	}
	if len(segments) == 1 {
		return value{text: segments[0], known: true, assumed: assumed}
	}
	return value{existing: existing && separated(segments), blank: blank && blankText(strings.Join(segments, ""))}
}

func separated(segments []string) bool {
	blank := func(b byte) bool { return strings.IndexByte(whitespace+"\n", b) >= 0 }
	last := len(segments) - 1
	for i, s := range segments {
		switch {
		case s == "" && 0 < i && i < last:
			return false
		case s == "":
		case i > 0 && !blank(s[0]), i < last && !blank(s[len(s)-1]), !existingPaths(s):
			return false
		}
	}
	return true
}

type textFunction struct {
	args        int
	apply       func(args []string) (string, bool)
	keeps       bool
	directories bool
}

var foundFiles = []string{"abspath", "realpath", "wildcard"}

var textFunctions = map[string]textFunction{
	"addprefix": {args: 2, apply: func(a []string) (string, bool) {
		return eachWord(a[1], func(w string) string { return a[0] + w }), true
	}},
	"addsuffix": {args: 2, apply: func(a []string) (string, bool) {
		return eachWord(a[1], func(w string) string { return w + a[0] }), true
	}},
	"basename": {args: 1, apply: func(a []string) (string, bool) {
		return eachWord(a[0], func(w string) string { return w[:extension(w)] }), true
	}},
	"dir": {args: 1, directories: true, apply: func(a []string) (string, bool) {
		return eachWord(a[0], func(w string) string {
			if slash := strings.LastIndexByte(w, char.Slash); slash >= 0 {
				return w[:slash+1]
			}
			return "./"
		}), true
	}},
	"filter":     {args: 2, keeps: true, apply: func(a []string) (string, bool) { return filtered(a, true) }},
	"filter-out": {args: 2, keeps: true, apply: func(a []string) (string, bool) { return filtered(a, false) }},
	"firstword": {args: 1, keeps: true, apply: func(a []string) (string, bool) {
		words := fileWords(a[0])
		if len(words) == 0 {
			return "", true
		}
		return words[0], true
	}},
	"lastword": {args: 1, keeps: true, apply: func(a []string) (string, bool) {
		words := fileWords(a[0])
		if len(words) == 0 {
			return "", true
		}
		return words[len(words)-1], true
	}},
	"notdir": {args: 1, apply: func(a []string) (string, bool) {
		return eachWord(a[0], func(w string) string { return w[strings.LastIndexByte(w, char.Slash)+1:] }), true
	}},
	"patsubst": {args: 3, apply: func(a []string) (string, bool) {
		return patsubst(a[0], a[1], a[2]), !strings.ContainsRune(a[0], char.Backslash) && !strings.ContainsRune(a[1], char.Backslash)
	}},
	"sort": {args: 1, keeps: true, apply: func(a []string) (string, bool) {
		words := fileWords(a[0])
		slices.Sort(words)
		return strings.Join(slices.Compact(words), " "), true
	}},
	"strip": {args: 1, keeps: true, apply: func(a []string) (string, bool) {
		return strings.Join(fileWords(a[0]), " "), true
	}},
	"subst": {args: 3, apply: func(a []string) (string, bool) {
		return strings.ReplaceAll(a[2], a[0], a[1]), a[0] != ""
	}},
	"suffix": {args: 1, apply: func(a []string) (string, bool) {
		var suffixes []string
		for _, w := range fileWords(a[0]) {
			if dot := extension(w); dot < len(w) {
				suffixes = append(suffixes, w[dot:])
			}
		}
		return strings.Join(suffixes, " "), true
	}},
	"words": {args: 1, apply: func(a []string) (string, bool) {
		return strconv.Itoa(len(fileWords(a[0]))), true
	}},
}

func (fn textFunction) onBlank(args []string) value {
	if text, ok := fn.apply(args); ok && blankText(text) {
		return value{blank: true}
	}
	return value{}
}

func foreachValue(list value) value {
	switch {
	case list.known && len(fileWords(list.text)) == 0:
		return knownValue("").after(list)
	case !list.known && (list.existing || list.blank):
		return value{existing: list.existing, blank: list.blank}
	}
	return value{}
}

func eachWord(list string, f func(string) string) string {
	words := fileWords(list)
	for i, w := range words {
		words[i] = f(w)
	}
	return strings.Join(words, " ")
}

func extension(w string) int {
	if dot := strings.LastIndexByte(w, char.Dot); dot > strings.LastIndexByte(w, char.Slash) {
		return dot
	}
	return len(w)
}

func filtered(a []string, keep bool) (string, bool) {
	if strings.ContainsRune(a[0], char.Backslash) {
		return "", false
	}
	patterns := fileWords(a[0])
	words := slices.DeleteFunc(fileWords(a[1]), func(w string) bool {
		return slices.ContainsFunc(patterns, func(pattern string) bool { return model.MatchesPattern(pattern, w) }) != keep
	})
	return strings.Join(words, " "), true
}

func (p *reader) callValue(n Node, before int, expanding []expansion) value {
	name, _ := n.Name.Literal(p.text)
	if slices.Contains(foundFiles, name) {
		return value{existing: true}
	}
	if name == "foreach" && len(n.Args) == 3 {
		return foreachValue(p.exprValue(n.Args[1], before, expanding))
	}
	fn, ok := textFunctions[name]
	if !ok || len(n.Args) != fn.args {
		return value{}
	}
	args := make([]string, len(n.Args))
	inputs := make([]value, len(n.Args))
	for i, e := range n.Args {
		v := p.exprValue(e, before, expanding)
		inputs[i] = v
		switch {
		case v.known:
			args[i] = v.text
		case fn.directories && i == len(n.Args)-1:
			return value{existing: true}
		case fn.keeps && i == len(n.Args)-1:
			return value{existing: v.existing, blank: v.blank}
		case v.blank && i == len(n.Args)-1:
			return fn.onBlank(args)
		default:
			return value{}
		}
	}
	text, ok := fn.apply(args)
	if !ok {
		return value{}
	}
	return knownValue(text).after(inputs...)
}
