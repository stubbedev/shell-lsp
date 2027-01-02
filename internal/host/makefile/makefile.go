package makefile

import (
	"fmt"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/document/projection"
	"github.com/stubbedev/shell-lsp/internal/host/model"
	"github.com/stubbedev/shell-lsp/internal/shell/builtin/shelloptions"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/scan"
	"github.com/stubbedev/shell-lsp/internal/text/textline"
)

const (
	defaultPrefix = char.Tab
	recipeFlags   = " \t@-+"
	oneShell      = ".ONESHELL"
	posixTarget   = ".POSIX"
	exportAll     = ".EXPORT_ALL_VARIABLES"
	phonyTarget   = ".PHONY"
	exportWord    = "export"
	unexportWord  = "unexport"
	overrideWord  = "override"
	defaultFlags  = "-c"
	posixFlags    = "-ec"
)

var (
	conditionals        = []string{"ifeq", "ifneq", "ifdef", "ifndef", "else", "endif"}
	modifiers           = []string{exportWord, overrideWord, "private"}
	loadDirectives      = []string{"load", "-load"}
	directives          = append([]string{"include", "-include", "sinclude", "vpath", "undefine", unexportWord, exportWord}, loadDirectives...)
	evaluatingFunctions = []string{"eval", "guile"}
	assignOps           = []string{":::=", "::=", ":=", "+=", "?=", "!=", "="}
	recursiveOps        = []string{"=", "?=", ""}
	simpleOps           = []string{"=", ":=", "::=", ":::="}
)

const patternUse = "; make fails when it uses this pattern rule"

const (
	whitespace       = " \t\f\v"
	escapedSemicolon = `\;`
	shellWordEnds    = " \t\n;&|<>()"
	callFunction     = "call"
)

var commandOpeners = []string{"!", "[[", "{", "case", "for", "function", "if", "select", "until", "while"}

type define struct {
	assignment *Assignment
	depth      int
}

type reader struct {
	text     string
	file     *File
	prefix   byte
	rule     *Rule
	assigned string
	ignored  bool
	defining *define
	open     []*Conditional
	oneShell bool
	shell    string
	shellSet bool
	flags    string
	posix    bool
	evidence string

	targetShells    []*Assignment
	bareExport      bool
	exportAllTarget bool
	evaluating      bool
	terminated      map[string]bool
	named           map[*Rule]value
	colons          map[armTarget]*Rule
}

func Parse(text string) *File {
	p := &reader{text: text, prefix: defaultPrefix, file: &File{Text: text}, named: map[*Rule]value{}, colons: map[armTarget]*Rule{}}
	if nul := strings.IndexByte(text, 0); nul >= 0 {
		p.fail(ErrSyntax, Span{Start: nul, End: nul + 1}, "make reads lines as C strings: a NUL byte drops the rest of its line and joins the next one onto it")
	}
	p.parse()
	p.file.ExportAll = p.bareExport || p.exportAllTarget
	p.file.values.settle()
	return p.file
}

func Project(text string) (*projection.Map, dialect.Detection) {
	m, detection, _ := project(Parse(text))
	return m, detection
}

func project(f *File) (*projection.Map, dialect.Detection, map[*Rule]bool) {
	p := f.settings()
	p.terminated = f.terminatedMacros()
	b := projection.NewBuilder(f.Text)
	detection, analysed := p.dialect()
	b.Shell(detection)
	b.Region(encode)
	prelude := p.prelude(f)
	exprs := map[int]Expr{}
	for _, rule := range f.Rules {
		for _, l := range rule.Recipe {
			exprs[l.Span.Start] = l.Expr
		}
	}
	body := func(l projection.RecipeLine) { p.content(b, exprs[l.Start], l.Command) }
	projected := map[*Rule]bool{}
	for _, rule := range f.Rules {
		shell, ok := p.ruleShell(rule, detection, analysed)
		if !ok {
			continue
		}
		projected[rule] = true
		b.Shell(shell)
		lines := make([]projection.RecipeLine, 0, len(rule.Recipe))
		for _, l := range rule.Recipe {
			lines = append(lines, p.recipeLine(l))
		}
		if p.oneShell {
			b.OneShell(prelude, slices.DeleteFunc(lines, projection.RecipeLine.Empty), body)
			continue
		}
		shells := b.LineShells(prelude)
		for _, l := range lines {
			shells.Add(l, body)
		}
	}
	return b.Map(), detection, projected
}

func (p *reader) ruleShell(r *Rule, global dialect.Detection, analysed bool) (dialect.Detection, bool) {
	for _, a := range slices.Backward(p.targetShells) {
		if !slices.ContainsFunc(a.Targets, func(t Word) bool {
			return slices.ContainsFunc(r.Targets, func(target Word) bool { return target.Text == t.Text })
		}) {
			continue
		}
		value, literal := a.Value.Literal(p.text)
		if !literal {
			return dialect.Detection{}, false
		}
		d, ok := shellDialect(value)
		return dialect.Detection{Dialect: d, Source: dialect.SourceHostSetting, Evidence: oneLine(p.text[a.Span.Start:a.Value.Span.End])}, ok
	}
	return global, analysed
}

func (f *File) settings() *reader {
	p := &reader{text: f.Text, prefix: defaultPrefix, file: f}
	for _, a := range f.Assignments {
		if len(a.Targets) == 0 && !a.Define {
			p.setting(a)
		}
		if len(a.Targets) > 0 && a.Name.Text == "SHELL" && a.Op != "+=" && a.Op != "?=" {
			p.targetShells = append(p.targetShells, a)
		}
	}
	for _, r := range f.Rules {
		for _, t := range r.Targets {
			p.oneShell = p.oneShell || t.Text == oneShell
			p.posix = p.posix || t.Text == posixTarget
		}
	}
	return p
}

func encode(_ string, _, _ int, text string) (string, bool) {
	if strings.ContainsRune(text, char.Newline) {
		return "", false
	}
	return strings.ReplaceAll(text, "$", "$$"), true
}

func (p *reader) dialect() (dialect.Detection, bool) {
	if !p.shellSet {
		return dialect.Detection{Dialect: dialect.Posix, Source: dialect.SourceHostDefault, Evidence: "make"}, true
	}
	found := dialect.Detection{Dialect: dialect.Posix, Source: dialect.SourceHostSetting, Evidence: p.evidence}
	if strings.ContainsRune(p.shell, char.Dollar) {
		return found, false
	}
	d, ok := shellDialect(p.shell)
	if !ok {
		return found, false
	}
	found.Dialect = d
	return found, true
}

func shellDialect(shell string) (dialect.Dialect, bool) {
	found, ok := dialect.Invoke(strings.Fields(shell))
	if !ok {
		return 0, false
	}
	return dialect.FromInterpreter(found.Interpreter)
}

func (p *reader) parse() {
	scan.Forward(0, len(p.text), func(pos int) int {
		end := p.logicalEnd(pos)
		line := p.text[pos:end]
		switch {
		case p.defining != nil:
			p.defineBody(pos, end, line)
		case p.ignored && line != "" && line[0] == p.prefix:
		case p.rule != nil && line != "" && line[0] == p.prefix:
			first := len(p.file.Errors)
			p.rule.Recipe = append(p.rule.Recipe, RecipeLine{Span: Span{Start: pos + 1, End: end}, Expr: p.expr(pos+1, end)})
			p.rule.Span.End = end
			if p.rule.Pattern() {
				p.convert(first, ErrPatternUnterminated, patternUse)
			}
		case blankText(line):
		case strings.HasPrefix(strings.TrimLeft(line, " \t"), "#"):
			p.comment(pos+len(line)-len(strings.TrimLeft(line, " \t")), end)
		default:
			p.directive(pos, end)
		}
		return end + 1
	})
	if p.defining != nil {
		a := p.defining.assignment
		p.fail(ErrDefine, a.Name.Span, "`define "+a.Name.Text+"` has no `endef`")
		first := len(p.file.Errors)
		a.Value = p.expr(a.Value.Span.Start, len(p.text))
		p.deferred(first, a)
		a.Span.End = len(p.text)
	}
	p.remadeAnyway()
	for _, r := range p.file.Rules {
		if r.Grouped && len(r.Recipe) == 0 {
			p.fail(ErrSyntax, r.Header, "grouped targets `&:` need a recipe")
		}
	}
	for _, c := range p.open {
		line := strings.Count(p.text[:c.Open.Keyword.Span.Start], "\n") + 1
		p.fail(ErrConditional, Span{Start: len(p.text), End: len(p.text)}, fmt.Sprintf("the `%s` on line %d has no `endif`", c.Open.Keyword.Text, line))
		c.Broken = true
		c.Span.End = len(p.text)
	}
}

func (p *reader) remadeAnyway() {
	remade := map[string]bool{}
	mark := func(v value) {
		if v.known {
			for _, name := range fileWords(v.text) {
				remade[fileName(name)] = true
			}
		}
	}
	for _, r := range p.file.Rules {
		switch {
		case slices.ContainsFunc(r.Targets, func(t Word) bool { return t.Text == phonyTarget }):
			for _, w := range r.Prereqs {
				mark(p.exprValue(w.Expr, w.Span.Start, nil))
			}
		case len(r.Prereqs) > 0 && len(r.Patterns) == 0:
			mark(p.named[r])
		}
	}
	for _, r := range p.file.Rules {
		if named := p.named[r]; r.MayBeUpToDate && named.known {
			r.MayBeUpToDate = !slices.ContainsFunc(fileWords(named.text), func(name string) bool { return remade[fileName(name)] })
		}
	}
}

func (p *reader) fail(kind ErrorKind, span Span, message string) {
	p.file.Errors = append(p.file.Errors, Error{Span: span, Message: message, Kind: kind})
}

func (p *reader) comment(start, end int) {
	p.file.Comments = append(p.file.Comments, Span{Start: start, End: end})
}

func (p *reader) logicalEnd(start int) int {
	end := len(p.text)
	scan.Forward(start, len(p.text), func(pos int) int {
		lineEnd := textline.End(p.text, pos)
		if lineEnd == len(p.text) || !scan.Continued(p.text[pos:lineEnd]) {
			end = lineEnd
			return len(p.text)
		}
		return lineEnd + 1
	})
	return end
}

func (p *reader) defineBody(start, end int, line string) {
	word := firstWord(skipContinued(line))
	switch word {
	case "endef":
		if p.defining.depth > 0 {
			p.defining.depth--
			return
		}
		a := p.defining.assignment
		first := len(p.file.Errors)
		a.Value = p.expr(a.Value.Span.Start, max(start-1, a.Value.Span.Start))
		p.deferred(first, a)
		a.End = Span{Start: start + len(line) - len(strings.TrimLeft(line, " \t")), End: end}
		a.Span.End = end
		p.defining = nil
	case "define":
		p.defining.depth++
	}
}

func (p *reader) keyword(start int, s string) Word {
	return Word{Text: s, Span: Span{Start: start, End: start + len(s)}}
}

func (p *reader) word(start int, s string) Word {
	return Word{Text: s, Span: Span{Start: start, End: start + len(s)}, Expr: p.expr(start, start+len(s))}
}

func (p *reader) expr(start, end int) Expr {
	e := exprParser{text: p.text, errors: &p.file.Errors}.parse(start, end)
	p.evaluating = p.evaluating || p.evaluates(e)
	return e
}

func (p *reader) directive(start, end int) {
	body := p.text[start:end]
	cut := commentStart(body)
	if cut < len(body) {
		p.comment(start+cut, end)
		cut -= (cut - len(strings.TrimRight(body[:cut], `\`))) / 2
	}
	body = trimTrailing(body[:cut])
	s := skipContinued(body)
	at := start + len(body) - len(s)
	from := at
	if strings.ContainsRune(body[:at-start], char.Newline) {
		from = start
	}
	word := firstWord(s)
	if named(s, word) {
		word = ""
	}
	if slices.Contains(conditionals, word) {
		p.conditional(at, s, word)
		return
	}
	wasRule, assigned := p.rule != nil || p.ignored, p.assigned
	p.rule, p.ignored, p.assigned = nil, false, ""
	var mods []Word
	for slices.Contains(modifiers, word) && modifies(skipContinued(s[len(word):])) {
		mods = append(mods, p.keyword(at, word))
		rest := skipContinued(s[len(word):])
		at += len(s) - len(rest)
		s = rest
		if word = firstWord(s); named(s, word) {
			word = ""
		}
	}
	switch {
	case word == "define":
		p.define(at, s, mods, Span{Start: start, End: end})
		return
	case word == "endef" && !hasOperator(s):
		p.fail(ErrDefine, p.keyword(at, word).Span, "`endef` without a `define`")
		return
	case slices.Contains(directives, word):
		p.plainDirective(at, s, word, mods)
		return
	}
	i, rule := operator(s)
	if i >= 0 && !rule && escapesAssignmentName(s, i) && !slices.ContainsFunc(mods, exports) {
		i, rule = topLevel(s, 0, ":"), true
		if i == len(s) {
			p.fail(ErrSyntax, Span{Start: from, End: at + len(s)}, "missing separator: make reads no assignment from a line with a `\\#` or `\\:` before its operator")
			return
		}
	}
	switch {
	case body != "" && body[0] == p.prefix && (i < 0 || rule || spacedName(s, i)):
		p.fail(ErrRecipeOutsideRule, Span{Start: start, End: start + len(body)}, "a recipe line comes before the first rule"+assigned)
	case i >= 0 && rule:
		p.ruleLine(s, i, at, end, Span{Start: from, End: at + len(s)})
	case i >= 0:
		p.assign(s, i, at, mods, nil)
	case strings.HasPrefix(s, escapedSemicolon):
	case strings.HasPrefix(s, "$"):
		semicolon := topLevel(s, 0, ";")
		e := p.expr(at, at+semicolon)
		p.file.Expressions = append(p.file.Expressions, e)
		if text, ok := p.literalText(e); ok {
			if from < at {
				text.Start = from
			}
			p.fail(ErrSyntax, text, "missing separator: this line expands to text that is no rule, assignment or directive")
		} else {
			p.ignored = !p.empty(e) || semicolon < len(s)
		}
	case wasRule && (body[0] == char.Space || body[0] == char.Tab):
		p.fail(ErrRecipePrefix, Span{Start: start, End: start + len(body)}, "a recipe line must start with "+prefixName(p.prefix))
	default:
		e := p.expr(at, at+len(s))
		p.file.Expressions = append(p.file.Expressions, e)
		if _, ok := p.literalText(e); ok {
			p.fail(ErrSyntax, Span{Start: from, End: at + len(s)}, "missing separator: this line is no rule, assignment or directive")
		} else {
			p.ignored = !p.empty(e)
		}
	}
}

func (p *reader) deferred(first int, a *Assignment) {
	a.Deferred = slices.Contains(recursiveOps, a.Op) || a.Op == "+=" && p.appendsRecursively(a)
	if !a.Deferred {
		return
	}
	p.read(a)
	p.convert(first, ErrDeferredUnterminated, "; make fails when it expands `"+a.Name.Text+"`")
}

func (p *reader) read(a *Assignment) {
	chain := p.appended(a)
	if len(chain) == 0 || !chain[len(chain)-1].open() {
		a.Readings = []*Reading{newReading(p.text, a.Value, []Fragment{{Assignment: a, Start: a.Value.Span.Start}})}
		return
	}
	var joined strings.Builder
	fragments := make([]Fragment, 0, len(chain)+1)
	for _, f := range append(chain, a) {
		if joined.Len() > 0 && f.Value.Span.Start < f.Value.Span.End {
			joined.WriteByte(char.Space)
		}
		fragments = append(fragments, Fragment{Assignment: f, Start: joined.Len()})
		joined.WriteString(p.text[f.Value.Span.Start:f.Value.Span.End])
	}
	var errs []Error
	r := newReading(joined.String(), exprParser{text: joined.String(), errors: &errs}.parse(0, joined.Len()), fragments)
	for _, f := range fragments {
		f.Assignment.Readings = append(f.Assignment.Readings, r)
	}
	for _, e := range errs {
		e.Span = r.sourceSpan(e.Span)
		if !slices.ContainsFunc(p.file.Errors, func(known Error) bool { return known.Span == e.Span }) {
			p.file.Errors = append(p.file.Errors, e)
		}
	}
}

func (p *reader) appended(a *Assignment) []*Assignment {
	if a.Op != "+=" || len(a.Targets) > 0 {
		return nil
	}
	var chain []*Assignment
	for _, prior := range p.file.Assignments {
		if prior == a || prior.Name.Text != a.Name.Text || len(prior.Targets) > 0 || prior.Op == "?=" && (len(chain) > 0 || slices.Contains(predefined, a.Name.Text)) {
			continue
		}
		if prior.Op != "+=" {
			chain = chain[:0]
		}
		chain = append(chain, prior)
	}
	return chain
}

func newReading(text string, value Expr, fragments []Fragment) *Reading {
	r := &Reading{From: fragments[len(fragments)-1].Assignment.Span.Start, Text: text, Value: value, Fragments: fragments}
	Walk(value, func(n Node) bool {
		if n.open() {
			r.Unexpanded = append(r.Unexpanded, n.unexpanded())
		}
		if n.Unterminated {
			r.Unterminated = append(r.Unterminated, n.Span.Start)
		}
		return true
	})
	return r
}

func (r *Reading) joins() bool { return len(r.Fragments) > 1 }

func (r *Reading) fragment(at int) Fragment {
	i := len(r.Fragments) - 1
	for r.Fragments[i].Start > at {
		i--
	}
	return r.Fragments[i]
}

func (r *Reading) source(at int) int {
	f := r.fragment(at)
	return f.Assignment.Value.Span.Start + at - f.Start
}

func (r *Reading) sourceSpan(s Span) Span {
	if s.Start == s.End {
		return Span{Start: r.source(s.Start), End: r.source(s.Start)}
	}
	return Span{Start: r.source(s.Start), End: r.source(s.End-1) + 1}
}

func (r *Reading) offset(a *Assignment, source int) int {
	i := slices.IndexFunc(r.Fragments, func(f Fragment) bool { return f.Assignment == a })
	return r.Fragments[i].Start + source - a.Value.Span.Start
}

func (r *Reading) expands(at int) bool {
	return !slices.ContainsFunc(r.Unexpanded, func(s Span) bool { return s.Start <= at && at < s.End })
}

func (a *Assignment) latest() *Reading { return a.Readings[len(a.Readings)-1] }

func (a *Assignment) open() bool {
	if len(a.Readings) == 0 {
		return false
	}
	nodes := a.latest().Value.Nodes
	return len(nodes) > 0 && nodes[len(nodes)-1].open()
}

func (a *Assignment) expandedSince(source int) int {
	i := slices.IndexFunc(a.Readings, func(r *Reading) bool { return r.expands(r.offset(a, source)) })
	if i < 0 {
		return model.Never
	}
	return a.Readings[i].From
}

func (a *Assignment) unterminatedDuring(source int) []model.Window {
	var out []model.Window
	open := false
	for _, r := range a.Readings {
		unterminated := slices.Contains(r.Unterminated, r.offset(a, source))
		switch {
		case unterminated && !open:
			out = append(out, model.Window{Since: r.From})
		case !unterminated && open:
			out[len(out)-1].Until = r.From
		}
		open = unterminated
	}
	return out
}

func (p *reader) appendsRecursively(a *Assignment) bool {
	defined, recursive := len(a.Targets) == 0 && slices.Contains(predefined, a.Name.Text), true
	declares := func(from, to int) bool {
		return len(a.Targets) == 0 && slices.ContainsFunc(p.file.Directives, func(d *Directive) bool {
			return from <= d.Span.Start && d.Span.Start < to && slices.ContainsFunc(d.Names, func(w Word) bool { return w.Text == a.Name.Text })
		})
	}
	from := 0
	for _, prior := range p.file.Assignments {
		if prior == a {
			break
		}
		if prior.Name.Text != a.Name.Text || !sameTargets(prior.Targets, a.Targets) {
			continue
		}
		if !defined && declares(from, prior.Span.Start) {
			defined, recursive = true, false
		}
		from = prior.Span.Start
		switch {
		case prior.Op == "?=" && defined:
		case prior.Op == "+=" && defined:
		default:
			defined, recursive = true, prior.Deferred
		}
	}
	if !defined && declares(from, a.Span.Start) {
		recursive = false
	}
	return recursive
}

func sameTargets(a, b []Word) bool {
	return slices.EqualFunc(a, b, func(x, y Word) bool { return fileName(x.Text) == fileName(y.Text) })
}

func (p *reader) convert(first int, kind ErrorKind, why string) {
	for i := first; i < len(p.file.Errors); i++ {
		if e := &p.file.Errors[i]; e.Kind == ErrUnterminated {
			e.Kind = kind
			e.Message += why
		}
	}
}

func (p *reader) known(words []Word) int {
	n := 0
	for _, w := range words {
		if _, ok := p.literalText(w.Expr); ok {
			n++
		}
	}
	return n
}

func blankText(s string) bool {
	return strings.Trim(strings.ReplaceAll(s, "\\\n", " "), whitespace+"\n") == ""
}

func (p *reader) empty(e Expr) bool {
	return !slices.ContainsFunc(e.Nodes, func(n Node) bool {
		return n.Kind == NodeText && !blankText(p.text[n.Span.Start:n.Span.End]) || n.Kind != NodeText && !p.emptyReference(n)
	})
}

func (p *reader) resolvedName(e Expr, before int, expanding []expansion) (string, bool) {
	var sb strings.Builder
	for _, n := range e.Nodes {
		v := p.nodeValue(n, before, expanding)
		if !v.known {
			return "", false
		}
		sb.WriteString(v.text)
	}
	return sb.String(), true
}

func (p *reader) emptyReference(n Node) bool {
	value, ok := p.constant(n)
	return ok && blankText(value)
}

func (p *reader) spaced(e Expr) bool {
	return slices.ContainsFunc(e.Nodes, func(n Node) bool {
		text := p.text[n.Span.Start:n.Span.End]
		return n.Kind == NodeText && (strings.ContainsAny(text, " \t") || strings.Contains(text, "\\\n"))
	})
}

func (p *reader) literalText(e Expr) (Span, bool) {
	if slices.ContainsFunc(e.Nodes, func(n Node) bool { return n.Kind != NodeText && !p.emptyReference(n) }) {
		return Span{}, false
	}
	for _, n := range e.Nodes {
		if n.Kind == NodeText && !blankText(p.text[n.Span.Start:n.Span.End]) {
			return n.Span, true
		}
	}
	return Span{}, false
}

func hasOperator(s string) bool {
	i, _ := operator(s)
	return i >= 0
}

func targetAssignment(rest string) bool {
	rest = strings.TrimLeft(rest, " \t")
	for word := firstWord(rest); slices.Contains(modifiers, word) && strings.TrimSpace(rest[len(word):]) != ""; word = firstWord(rest) {
		rest = strings.TrimLeft(rest[len(word):], " \t")
	}
	i, isRule := operator(rest)
	if isRule || i < 0 {
		return false
	}
	name, _ := assignmentName(rest, i)
	return !escapesSeparator(name) && topLevel(name, 0, " \t") == len(name) && !strings.Contains(name, "\\\n")
}

func (p *reader) percent(w Word) bool {
	return slices.ContainsFunc(w.Expr.Nodes, func(n Node) bool {
		return n.Kind == NodeText && hasPercent(p.text[n.Span.Start:n.Span.End])
	})
}

func (p *reader) patternTarget(t namedFile) bool {
	if t.symbolic {
		return p.percent(t.word)
	}
	return hasPercent(t.name)
}

func (p *reader) normalTarget(t namedFile) bool {
	if t.symbolic {
		if _, literal := p.literalText(t.word.Expr); !literal {
			return false
		}
	}
	return !p.patternTarget(t)
}

func (p *reader) patternHead(targets []namedFile) {
	if len(targets) > 0 && p.patternTarget(targets[0]) {
		p.fail(ErrSyntax, targets[0].word.Span, fmt.Sprintf("pattern target `%s` cannot head a static pattern rule", targets[0].name))
	}
}

func (p *reader) mixedTargets(targets []namedFile) {
	if len(targets) == 0 || !p.patternTarget(targets[0]) {
		return
	}
	if i := slices.IndexFunc(targets, p.normalTarget); i >= 0 {
		p.fail(ErrSyntax, targets[i].word.Span, fmt.Sprintf("normal target `%s` follows the pattern target `%s`; a rule is either a pattern rule or a normal one", targets[i].name, targets[0].name))
	}
}

type arm struct {
	conditional *Conditional
	index       int
}

func (p *reader) arm() arm {
	if len(p.open) == 0 {
		return arm{}
	}
	c := p.open[len(p.open)-1]
	return arm{conditional: c, index: len(c.Else)}
}

type armTarget struct {
	arm  arm
	name string
}

func (p *reader) mixedColons(targets []namedFile, r *Rule) {
	for _, t := range targets {
		if t.symbolic || hasPercent(t.name) {
			continue
		}
		key := armTarget{arm: p.arm(), name: t.name}
		prior, ok := p.colons[key]
		switch {
		case !ok:
			p.colons[key] = r
		case prior.DoubleColon != r.DoubleColon:
			p.fail(ErrSyntax, t.word.Span, fmt.Sprintf("target `%s` has both `:` and `::` rules; the first is on line %d", t.name, p.file.line(prior.Span.Start)))
		}
	}
}

func named(s, word string) bool {
	if strings.HasPrefix(s[len(word):], ":") {
		return true
	}
	rest := skipContinued(s[len(word):])
	return slices.ContainsFunc(assignOps, func(op string) bool { return strings.HasPrefix(rest, op) })
}

func trimTrailing(s string) string {
	trimmed := strings.TrimRight(s, " \t")
	dollars := len(trimmed) - len(strings.TrimRight(trimmed, "$"))
	if dollars%2 == 1 && len(trimmed) < len(s) {
		return s[:len(trimmed)+1]
	}
	return trimmed
}

func (p *reader) conditional(at int, s, word string) {
	d := Directive{Keyword: p.keyword(at, word), Span: Span{Start: at, End: at + len(s)}}
	rest := strings.TrimLeft(s[len(word):], " \t")
	argsAt := at + len(s) - len(rest)
	switch word {
	case "ifeq", "ifneq", "ifdef", "ifndef":
		d.Args = p.expr(argsAt, at+len(s))
		c := &Conditional{Open: d, Span: d.Span}
		if !p.conditionArgs(&c.Open, word, rest) {
			c.Broken = true
		}
		p.open = append(p.open, c)
		p.file.Conditionals = append(p.file.Conditionals, c)
	case "else":
		if len(p.open) == 0 {
			p.fail(ErrConditional, d.Keyword.Span, "`else` without an `ifeq`, `ifneq`, `ifdef` or `ifndef`")
			return
		}
		c := p.open[len(p.open)-1]
		if next := firstWord(rest); next != "" {
			inner := p.keyword(argsAt, next)
			tail := strings.TrimLeft(rest[len(next):], " \t")
			nested := Directive{Keyword: inner, Span: d.Span, Args: p.expr(at+len(s)-len(tail), at+len(s))}
			if !slices.Contains([]string{"ifeq", "ifneq", "ifdef", "ifndef"}, next) || !p.conditionArgs(&nested, next, tail) {
				p.fail(ErrConditional, Span{Start: argsAt, End: at + len(s)}, "only another conditional can follow `else` on the same line")
			}
			d.Names, d.Args = nested.Names, nested.Args
		}
		c.Else = append(c.Else, d)
	case "endif":
		if len(p.open) == 0 {
			p.fail(ErrConditional, d.Keyword.Span, "`endif` without an `ifeq`, `ifneq`, `ifdef` or `ifndef`")
			return
		}
		c := p.open[len(p.open)-1]
		p.open = p.open[:len(p.open)-1]
		c.End = &d
		c.Span.End = d.Span.End
	}
}

func (p *reader) conditionArgs(d *Directive, word, rest string) bool {
	switch word {
	case "ifdef", "ifndef":
		name := strings.TrimSpace(rest)
		if name == "" || strings.ContainsAny(name, " \t") && !strings.HasPrefix(name, "$") {
			p.fail(ErrConditional, d.Span, "`"+word+"` needs exactly one variable name")
			return false
		}
		d.Names = []Word{{Text: name, Span: Span{Start: d.Args.Span.Start, End: d.Args.Span.Start + len(name)}, Expr: d.Args}}
		d.Args = Expr{Span: d.Args.Span}
		return true
	}
	if strings.HasPrefix(rest, "(") {
		if closing := matching(rest, 0); closing < 0 || strings.TrimSpace(rest[closing+1:]) != "" || topLevel(rest[1:closing], 0, ",") == closing-1 {
			p.fail(ErrConditional, d.Span, "invalid syntax in conditional: write `"+word+" (a,b)`")
			return false
		}
		return true
	}
	first, after, ok := quoted(rest)
	if ok {
		_, tail, ok2 := quoted(strings.TrimLeft(after, " \t"))
		if ok2 && strings.TrimSpace(tail) == "" && first >= 0 {
			return true
		}
	}
	p.fail(ErrConditional, d.Span, "invalid syntax in conditional: write `"+word+" (a,b)` or `"+word+" \"a\" \"b\"`")
	return false
}

func quoted(s string) (int, string, bool) {
	if s == "" || s[0] != char.DoubleQuote && s[0] != char.SingleQuote {
		return 0, "", false
	}
	end := strings.IndexByte(s[1:], s[0])
	if end < 0 {
		return 0, "", false
	}
	return end, s[end+2:], true
}

func matching(s string, open int) int {
	closing := map[byte]byte{char.LeftParen: char.RightParen, char.LeftBrace: char.RightBrace}[s[open]]
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case s[open]:
			depth++
		case closing:
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func (p *reader) define(at int, s string, mods []Word, line Span) {
	rest := strings.TrimLeft(s[len("define"):], " \t")
	nameAt := at + len(s) - len(rest)
	name, op := rest, ""
	for _, candidate := range assignOps {
		if trimmed, ok := strings.CutSuffix(name, candidate); ok {
			name, op = strings.TrimRight(trimmed, " \t"), candidate
			break
		}
	}
	body := min(line.End+1, len(p.text))
	a := &Assignment{Name: p.word(nameAt, strings.TrimSpace(name)), Op: op, Keyword: Span{Start: at, End: at + len("define")}, Modifiers: mods, Define: true, Span: Span{Start: line.Start, End: line.End}, Value: Expr{Span: Span{Start: body, End: body}}}
	if a.Name.Text == "" {
		p.fail(ErrDefine, Span{Start: at, End: at + len(s)}, "`define` needs a variable name")
	}
	p.namesVariable(a)
	p.file.Assignments = append(p.file.Assignments, a)
	p.defining = &define{assignment: a}
}

func (p *reader) plainDirective(at int, s, word string, mods []Word) {
	d := &Directive{Keyword: p.keyword(at, word), Span: Span{Start: at, End: at + len(s)}}
	rest := strings.TrimLeft(s[len(word):], " \t")
	argsAt := at + len(s) - len(rest)
	switch word {
	case "include", "-include", "sinclude":
		inc := &Include{Keyword: d.Keyword, Files: p.fields(argsAt, rest), Span: d.Span}
		if word != "include" {
			inc.Kind = IncludeOptional
		}
		p.file.Includes = append(p.file.Includes, inc)
		return
	case exportWord, unexportWord:
		if i, rule := operator(rest); i >= 0 && !rule {
			p.assign(rest, i, argsAt, append(mods, d.Keyword), nil)
			return
		}
		if rest == "" {
			p.bareExport = word == exportWord
		}
	}
	if word == exportWord || word == unexportWord || word == "undefine" {
		d.Names = p.fields(argsAt, rest)
	} else {
		d.Args = p.expr(argsAt, at+len(s))
	}
	p.file.Directives = append(p.file.Directives, d)
}

func (p *reader) fields(at int, s string) []Word {
	var out []Word
	scan.Forward(0, len(s), func(i int) int {
		if strings.IndexByte(whitespace+"\n\r", s[i]) >= 0 || continuation(s, i) {
			return i + 1
		}
		end := i
		for end < len(s) && strings.IndexByte(whitespace+"\n\r", s[end]) < 0 && !continuation(s, end) {
			if s[end] == char.Backslash && end+1 < len(s) && (s[end+1] == char.Space || s[end+1] == char.Tab) {
				end += 2
				continue
			}
			if s[end] == char.Dollar {
				end = referenceEnd(s, end, len(s))
				continue
			}
			end++
		}
		out = append(out, p.word(at+i, s[i:end]))
		return end
	})
	return out
}

func (p *reader) ruleLine(s string, colon, at, end int, line Span) {
	if semicolon := topLevel(s, 0, ";"); semicolon < colon {
		text, known := p.constantText(p.expr(at, at+semicolon))
		switch {
		case blankText(s[:semicolon]):
			p.fail(ErrSyntax, line, "missing rule before recipe: the `;` that starts a recipe has no rule before it")
		case known && !blankText(text):
			p.fail(ErrSyntax, line, "missing separator: a `;` comes before the rule's `:`")
		}
		return
	}
	p.parseRule(s, colon, at, end)
}

func (p *reader) parseRule(s string, colon, at, end int) {
	after := colon + 1
	double := after < len(s) && s[after] == char.Colon
	if double {
		after++
	}
	targetText := s[:colon]
	if before := strings.TrimSuffix(targetText, "&"); len(before) < len(targetText) && (len(before)-len(strings.TrimRight(before, "$")))%2 == 0 {
		targetText = before
	}
	if strings.TrimSpace(targetText) == "" {
		p.ignored = true
		return
	}
	targets := p.fields(at, targetText)
	i := topLevel(s, after, "=;")
	assigns := i < len(s) && s[i] == char.Equals && targetAssignment(s[after:])
	if p.expandedSeparator(targets, ruleText{text: s, at: at, assigns: assigns, hasRecipe: topLevel(s, after, ";") < len(s)}) {
		for _, w := range slices.Concat(targets, p.fields(at+after, s[after:topLevel(s, after, ";")])) {
			p.file.Expressions = append(p.file.Expressions, w.Expr)
		}
		return
	}
	if assigns {
		rest := s[after:]
		rest = strings.TrimLeft(rest, " \t")
		restAt := at + len(s) - len(rest)
		var mods []Word
		word := firstWord(rest)
		for slices.Contains(modifiers, word) && strings.TrimSpace(rest[len(word):]) != "" {
			mods = append(mods, p.keyword(restAt, word))
			trimmed := strings.TrimLeft(rest[len(word):], " \t")
			restAt += len(rest) - len(trimmed)
			rest = trimmed
			word = firstWord(rest)
		}
		if j, isRule := operator(rest); j >= 0 && !isRule {
			p.assign(rest, j, restAt, mods, targets)
		}
		return
	}
	i = topLevel(s, after, ";")
	rule := &Rule{Targets: targets, DoubleColon: double, Grouped: len(targetText) < colon, Colon: at + colon, Header: Span{Start: at, End: at + i}, Span: Span{Start: at, End: end}}
	named := knownValue("")
	for _, t := range targets {
		named = join(named, p.exprValue(t.Expr, t.Span.Start, nil))
	}
	rule.NoTargets = named.known && blankText(named.text)
	p.named[rule] = named
	deps := s[after:i]
	depsAt := at + after
	static := false
	if second := topLevel(deps, 0, ":"); second < len(deps) {
		rule.Patterns = p.fields(depsAt, deps[:second])
		switch {
		case len(rule.Patterns) == 0:
			p.fail(ErrSyntax, Span{Start: depsAt + second, End: depsAt + second + 1}, "a static pattern rule needs a target pattern before this `:`")
		case p.known(rule.Patterns) > 1:
			p.fail(ErrSyntax, rule.Patterns[1].Span, "a static pattern rule takes one target pattern")
		}
		for _, pattern := range rule.Patterns {
			if literal(pattern) {
				p.fail(ErrSyntax, pattern.Span, "the target pattern of a static pattern rule needs a `%`")
				continue
			}
			for _, t := range targets {
				if !pattern.Expr.Dynamic() && literal(t) && !strings.HasPrefix(t.Text, ".") && !model.MatchesPattern(pattern.Text, t.Text) {
					p.fail(ErrPatternMismatch, t.Span, fmt.Sprintf("target `%s` does not match the target pattern `%s`, so make ignores it", t.Text, pattern.Text))
				}
			}
		}
		deps = deps[second+1:]
		depsAt += second + 1
		static = true
	} else if named.known && !rule.NoTargets {
		static = p.expandedPattern(targets, p.fields(depsAt, deps), i < len(s))
	}
	settled := p.settledTargets(targets)
	if static {
		p.patternHead(settled)
	} else {
		p.mixedTargets(settled)
	}
	p.mixedColons(settled, rule)
	if bar := topLevel(deps, 0, "|"); bar < len(deps) {
		rule.Prereqs = p.fields(depsAt, deps[:bar])
		rule.OrderOnly = p.fields(depsAt+bar+1, deps[bar+1:])
	} else {
		rule.Prereqs = p.fields(depsAt, deps)
	}
	rule.MayBeUpToDate = !rule.NoTargets && !double && !rule.Pattern() && (len(rule.Prereqs) == 0 || len(rule.Patterns) > 0) && named.mayExist()
	rule.OnThisMachine = rule.MayBeUpToDate && (!named.known || slices.ContainsFunc(fileWords(named.text), machinePath))
	for _, w := range slices.Concat(targets, rule.Prereqs, rule.OrderOnly) {
		if symbol := strings.Index(w.Text, "(("); symbol > 0 && !strings.Contains(w.Text[:symbol], "(") && strings.HasSuffix(w.Text, "))") && !w.Expr.Dynamic() {
			p.fail(ErrSyntax, w.Span, fmt.Sprintf("make does not support archive symbols such as `%s`; name the member as `archive(member.o)`", w.Text))
		}
	}
	if i < len(s) && s[i] == char.Semicolon {
		first := len(p.file.Errors)
		rule.Recipe = append(rule.Recipe, RecipeLine{Span: Span{Start: at + i + 1, End: end}, Inline: true, Expr: p.expr(at+i+1, end)})
		if rule.Pattern() {
			p.convert(first, ErrPatternUnterminated, patternUse)
		}
	}
	p.file.Rules = append(p.file.Rules, rule)
	p.rule = rule
	for _, t := range targets {
		if t.Text == exportAll {
			p.exportAllTarget = true
		}
	}
}

func assignmentName(s string, i int) (string, int) {
	opStart := i
	for _, op := range assignOps {
		start := i + 1 - len(op)
		if strings.HasSuffix(s[:i+1], op) && (start-len(strings.TrimRight(s[:start], "$")))%2 == 0 {
			opStart = start
			break
		}
	}
	return trimContinued(s[:opStart]), opStart
}

func escapesAssignmentName(s string, i int) bool {
	name, _ := assignmentName(s, i)
	return escapesSeparator(name)
}

func escapesSeparator(name string) bool {
	for i := 0; i+1 < len(name); i++ {
		if name[i] == char.Backslash && (name[i+1] == char.Hash || name[i+1] == char.Colon) && (i-len(strings.TrimRight(name[:i], "$")))%2 == 0 {
			return true
		}
	}
	return false
}

func spacedName(s string, i int) bool {
	name, _ := assignmentName(s, i)
	return topLevel(name, 0, " \t") < len(name)
}

func exports(m Word) bool { return m.Text == exportWord || m.Text == unexportWord }

func skipContinued(s string) string {
	for {
		s = strings.TrimLeft(s, whitespace)
		rest, ok := strings.CutPrefix(s, "\\\n")
		if !ok {
			return s
		}
		s = rest
	}
}

func trimContinued(s string) string {
	for {
		s = strings.TrimRight(s, " \t")
		joined, ok := strings.CutSuffix(s, "\n")
		if !ok || !scan.Continued(joined) {
			return s
		}
		s = joined[:len(joined)-1]
	}
}

func (p *reader) assign(s string, i, at int, mods, targets []Word) {
	name, opStart := assignmentName(s, i)
	opEnd := i + 1
	if name == "" {
		if !slices.ContainsFunc(targets, func(t Word) bool { return t.Expr.Dynamic() }) {
			p.fail(ErrSyntax, Span{Start: at + opStart, End: at + opEnd}, "this assignment has no variable name")
		}
		return
	}
	escaped := escapesSeparator(name)
	if len(targets) == 0 && (escaped || p.spaced(p.expr(at, at+len(name)))) {
		if k := slices.IndexFunc(mods, exports); k >= 0 {
			p.file.Directives = append(p.file.Directives, &Directive{Keyword: mods[k], Names: p.fields(at, s), Span: Span{Start: mods[k].Span.Start, End: at + len(s)}})
			return
		}
		if escaped {
			p.fail(ErrSyntax, Span{Start: at, End: at + len(s)}, "missing separator: make reads no assignment from a line with a `\\#` or `\\:` before its operator")
			return
		}
		line := Span{Start: at, End: at + len(s)}
		if s[opStart] == char.Colon {
			p.ruleLine(s, opStart, at, line.End, line)
			return
		}
		if colon := topLevel(s, opEnd, ":"); colon < len(s) {
			p.ruleLine(s, colon, at, line.End, line)
			return
		}
		p.fail(ErrSyntax, Span{Start: at, End: at + len(name)}, "missing separator: a variable name cannot contain whitespace")
		return
	}
	value := strings.TrimLeft(s[opEnd:], " \t")
	first := len(p.file.Errors)
	a := &Assignment{
		Name:      p.word(at, name),
		Op:        s[opStart:opEnd],
		Value:     p.expr(at+len(s)-len(value), p.valueEnd(value, at+len(s))),
		Modifiers: mods,
		Targets:   targets,
		Span:      Span{Start: at, End: at + len(s)},
	}
	if len(targets) > 0 {
		a.Span.Start = targets[0].Span.Start
	}
	p.namesVariable(a)
	p.deferred(first, a)
	p.file.Assignments = append(p.file.Assignments, a)
	if len(targets) == 0 {
		p.setting(a)
	}
}

func (p *reader) valueEnd(value string, trimmed int) int {
	if value == "" {
		return trimmed
	}
	return trimmed + scan.While(p.text[trimmed:], char.Blank)
}

func (p *reader) namesVariable(a *Assignment) {
	if a.Name.Expr.Dynamic() && !slices.ContainsFunc(a.Targets, func(t Word) bool { return t.Expr.Dynamic() }) && p.surelyEmpty(a.Name) {
		p.fail(ErrSyntax, a.Name.Span, fmt.Sprintf("this assignment has no variable name: `%s` expands to nothing", a.Name.Text))
	}
}

func (p *reader) setting(a *Assignment) {
	value := strings.TrimSpace(p.text[a.Value.Span.Start:a.Value.Span.End])
	op := a.Op[0]
	setting := oneLine(p.text[a.Name.Span.Start:a.Value.Span.End])
	switch a.Name.Text {
	case "SHELL":
		switch op {
		case char.Equals, char.Colon:
			p.shell, p.shellSet, p.evidence = value, true, setting
		case char.Bang:
			p.shell, p.shellSet, p.evidence = "$(shell)", true, setting
		}
	case ".SHELLFLAGS":
		if op == char.Equals || op == char.Colon {
			p.flags = value
		}
	case ".RECIPEPREFIX":
		switch {
		case value == "":
			p.prefix = defaultPrefix
		case !strings.ContainsRune(value, char.Dollar):
			p.prefix = value[0]
		}
	}
}

func continuation(s string, i int) bool {
	return s[i] == char.Backslash && i+1 < len(s) && s[i+1] == char.Newline
}

func modifies(rest string) bool {
	if firstWord(rest) == "define" || slices.Contains(modifiers, firstWord(rest)) {
		return true
	}
	i, rule := operator(rest)
	return i >= 0 && !rule
}

func prefixName(prefix byte) string {
	if prefix == defaultPrefix {
		return "a tab"
	}
	return "`" + string(prefix) + "`, the `.RECIPEPREFIX`"
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "\\\n", " ")), " ")
}

func operator(s string) (int, bool) {
	i := topLevel(s, 0, "=:")
	switch {
	case i == len(s):
		return -1, false
	case s[i] == char.Equals:
		return i, false
	}
	rest := strings.TrimLeft(s[i:], ":")
	if strings.HasPrefix(rest, "=") && len(s)-i-len(rest) <= 3 {
		return i + len(s) - i - len(rest), false
	}
	return i, true
}

func commentStart(s string) int {
	for i := 0; i < len(s); i++ {
		switch {
		case strings.HasPrefix(s[i:], "$$"):
			i++
			continue
		case s[i] == char.Dollar && i+1 < len(s) && (s[i+1] == char.LeftParen || s[i+1] == char.LeftBrace):
			if j := balanced(s, i+1, len(s)); j >= 0 {
				i = j
				continue
			}
			return len(s)
		case s[i] != char.Hash:
			continue
		}
		slashes := i - len(strings.TrimRight(s[:i], `\`))
		dollars := i - len(strings.TrimRight(s[:i], "$"))
		if slashes%2 == 0 && dollars%2 == 0 {
			return i
		}
	}
	return len(s)
}

func topLevel(s string, from int, stops string) int {
	found := len(s)
	scan.Forward(from, len(s), func(i int) int {
		switch {
		case s[i] == char.Backslash && i+1 < len(s) && strings.IndexByte("\\#:\n", s[i+1]) >= 0:
			return i + 2
		case s[i] == char.Dollar && i+1 < len(s) && (s[i+1] == char.LeftParen || s[i+1] == char.LeftBrace):
			if j := balanced(s, i+1, len(s)); j >= 0 {
				return j + 1
			}
			return len(s)
		case s[i] == char.Dollar:
			return i + 2
		case strings.IndexByte(stops, s[i]) >= 0:
			found = i
			return len(s)
		}
		return i + 1
	})
	return found
}

func lineKeyword(word string) bool {
	return word == "define" || word == "endef" || slices.Contains(conditionals, word) || slices.Contains(modifiers, word) || slices.Contains(directives, word)
}

func firstWord(s string) string {
	for i := range len(s) {
		if s[i] == char.Space || s[i] == char.Tab || continuation(s, i) {
			return s[:i]
		}
	}
	return s
}

func (p *reader) prelude(f *File) string {
	var sb strings.Builder
	sb.WriteString(p.shellOptions())
	for _, name := range f.exported() {
		sb.WriteString(name + "=" + projection.UnknownValue + "\n")
	}
	return sb.String()
}

func (p *reader) shellOptions() string {
	flags := p.flags
	switch {
	case flags != "":
	case p.posix:
		flags = posixFlags
	default:
		flags = defaultFlags
	}
	if strings.ContainsRune(flags, char.Dollar) {
		return ""
	}
	return shelloptions.ParseFlags(strings.Fields(flags)).SetCommand()
}

func (p *reader) recipeLine(l RecipeLine) projection.RecipeLine {
	command := l.Span.End - len(strings.TrimLeft(p.text[l.Span.Start:l.Span.End], recipeFlags))
	comment := command < l.Span.End && p.text[command] == char.Hash && !strings.Contains(p.text[command:l.Span.End], "\n")
	return projection.RecipeLine{Start: l.Span.Start, Command: command, End: l.Span.End, Comment: comment}
}

func (p *reader) content(b *projection.Builder, line Expr, from int) {
	command := p.commandStart(line, from)
	for _, n := range line.Nodes {
		switch {
		case n.Span.End <= from:
		case n.Kind == NodeText:
			p.verbatim(b, max(n.Span.Start, from), n.Span.End)
		case n.Span.End <= command:
			b.Opaque(n.Span.Start, n.Span.End, "")
		default:
			b.Placeholder(n.Span.Start, n.Span.End)
			if p.expandsToTerminated(n) {
				b.Opaque(n.Span.End, n.Span.End, ";")
			}
		}
	}
}

func (p *reader) commandStart(line Expr, from int) int {
	at, settled := from, from
	for i, n := range line.Nodes {
		flags := at == settled
		switch {
		case n.Span.End <= from:
		case n.Kind != NodeText:
			if !p.expandsToFlags(n) {
				return settled
			}
			at = n.Span.End
			if flags && p.holdsOnlyFlags(n, nil) {
				settled = at
			}
		case flags && strings.Trim(p.text[n.Span.Start:n.Span.End], whitespace) == "":
		case at > from && (flags || opensCommand(p.text[n.Span.Start:n.Span.End], i == len(line.Nodes)-1)):
			return at
		default:
			return settled
		}
	}
	return settled
}

func (p *reader) expandsToFlags(n Node) bool {
	value, known := p.constant(n)
	return !known || flagsOnly(value)
}

func (p *reader) holdsOnlyFlags(n Node, visiting []string) bool {
	name, ok := p.resolvedName(n.Name, n.Span.Start, nil)
	if n.Kind != NodeReference || n.open() || !ok || defaulted(name) || slices.Contains(visiting, name) {
		return false
	}
	visiting = append(slices.Clip(visiting), name)
	assigned := false
	for _, a := range p.file.Assignments {
		if a.Name.Text != name || len(a.Targets) > 0 {
			continue
		}
		if a.Define || a.Op == "!=" || slices.ContainsFunc(a.Value.Nodes, func(v Node) bool {
			if v.Kind == NodeText {
				return !flagsOnly(p.text[v.Span.Start:v.Span.End])
			}
			return !p.holdsOnlyFlags(v, visiting)
		}) {
			return false
		}
		assigned = true
	}
	return assigned
}

func flagsOnly(value string) bool { return strings.Trim(value, recipeFlags) == "" }

func opensCommand(text string, endsLine bool) bool {
	if text[0] == char.LeftParen {
		return true
	}
	name := text[:scan.While(text, char.NameChar)]
	if rest := text[len(name):]; shellName(name) && (strings.HasPrefix(rest, "=") || strings.HasPrefix(rest, "+=")) {
		return true
	}
	word := text[:scan.While(text, shellWordByte)]
	return slices.Contains(commandOpeners, word) && (len(word) < len(text) || endsLine)
}

func shellWordByte(c byte) bool { return strings.IndexByte(shellWordEnds, c) < 0 }

func (p *reader) expandsToTerminated(n Node) bool {
	switch n.Kind {
	case NodeReference:
		name, ok := p.resolvedName(n.Name, n.Name.Span.Start, nil)
		return ok && p.terminated[name]
	case NodeCall:
		function, ok := n.Name.Literal(p.text)
		if !ok || function != callFunction {
			return false
		}
		name, ok := p.resolvedName(n.Args[0], n.Args[0].Span.Start, nil)
		return ok && p.terminated[strings.TrimSpace(name)]
	case NodeText, NodeSubstitution:
		return false
	}
	panic(fmt.Sprintf("makefile: node kind %d has no expansion", n.Kind))
}

func (f *File) terminatedMacros() map[string]bool {
	terminated := make(map[string]bool, len(f.Assignments))
	for _, a := range f.Assignments {
		value := strings.TrimRight(f.Text[a.Value.Span.Start:a.Value.Span.End], whitespace+"\n")
		ends := strings.HasSuffix(value, ";") && !strings.HasSuffix(value, escapedSemicolon)
		earlier, seen := terminated[a.Name.Text]
		terminated[a.Name.Text] = ends && (earlier || !seen)
	}
	return terminated
}

func (p *reader) verbatim(b *projection.Builder, start, end int) {
	run := start
	for i := start; i < end; i++ {
		switch {
		case p.text[i] == char.Backslash && i+2 < end && p.text[i+1] == char.Newline && p.text[i+2] == p.prefix:
			b.Verbatim(run, i+2)
			b.Opaque(i+2, i+3, "")
			run = i + 3
			i += 2
		case p.text[i] == char.Dollar && i+1 < end && p.text[i+1] == char.Dollar:
			b.Verbatim(run, i)
			b.Escape(i, i+2, "$")
			run = i + 2
			i++
		}
	}
	b.Verbatim(run, end)
}
