package parser

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textline"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

var byteOrderMark = []byte{0xef, 0xbb, 0xbf}

const (
	maxRecoveredTokens = 64
	maxUnrecoverable   = 32
)

type ErrorKind uint8

const (
	ErrSyntax ErrorKind = iota
	ErrDialect
)

type Error struct {
	Span    textspan.Span
	Kind    ErrorKind
	Message string
}

type Parsed struct {
	dialect.Shell
	File       *syntax.File
	Errors     []Error
	text       string
	lineStarts []int
}

func (p *Parsed) Text() string { return p.text }

func (p *Parsed) Line(offset int) int {
	return sort.SearchInts(p.lineStarts, offset+1)
}

func (p *Parsed) LineStart(offset int) int { return p.lineStarts[p.Line(offset)-1] }

type Tree struct {
	Parsed
	Index
	origin Origin
}

type Origin interface {
	SourceLine(offset int) int
	Synthetic(offset int) bool
	StandIn(offset int) bool
	ShellOf(offset int) int
}

func Parse(text string, d dialect.Dialect) *Tree {
	return ParseEdit(nil, text, dialect.ShellOf(d, dialect.Input{Text: text}))
}

func (t *Tree) Bats() bool { return t.Shell.Bats() || len(t.Tests) > 0 }

func (t *Tree) Runners() Wrappers { return Wrappers{Bats: t.Bats(), Programs: true} }

func newSyntaxParser(lang dialect.Language, more ...syntax.ParserOption) *syntax.Parser {
	return syntax.NewParser(append([]syntax.ParserOption{syntax.Variant(lang), syntax.KeepComments, syntax.RecoverErrors(maxRecoveredTokens)}, more...)...)
}

func ParseSnippet(text string, lang dialect.Language) (*syntax.File, error) {
	return newSyntaxParser(lang, syntax.SharedText(text, 0)).Parse(strings.NewReader(text))
}

func ParseDocument(text string, lang dialect.Language) (*syntax.Word, error) {
	return newSyntaxParser(lang, syntax.SharedText(text, 0)).Document(strings.NewReader(text))
}

func Closed(closer syntax.Pos) bool { return closer.IsValid() && !closer.IsRecovered() }

func ParseEdit(previous *Tree, text string, shell dialect.Shell) *Tree {
	parsed, closedAtEnd := parseText(text, shell)
	return newTree(previous, parsed, closedAtEnd, nil)
}

func ParseOnly(text string, shell dialect.Shell) *Parsed {
	parsed, _ := parseText(text, shell)
	return &parsed
}

func parseText(text string, shell dialect.Shell) (Parsed, map[*syntax.Redirect]bool) {
	src := []byte(text)
	blankByteOrderMark(src)
	file, errs, closedAtEnd := parseSource(newSyntaxParser(shell.Lang(), syntax.SharedText(text, 0)), src, 0, text, shell)
	return newParsed(file, errs, text, shell), closedAtEnd
}

func newParsed(file *syntax.File, errs []Error, text string, shell dialect.Shell) Parsed {
	return Parsed{Shell: shell, File: file, Errors: sortErrors(errs), text: text, lineStarts: lineStarts(text)}
}

func blankByteOrderMark(src []byte) {
	if bytes.HasPrefix(src, byteOrderMark) {
		copy(src, "   ")
	}
}

type SyntaxParser struct {
	parser *syntax.Parser
	shell  dialect.Shell
}

func NewSyntaxParser(shell dialect.Shell) SyntaxParser {
	return SyntaxParser{parser: newSyntaxParser(shell.Lang()), shell: shell}
}

func (p SyntaxParser) Parse(text string) *syntax.File {
	syntax.SharedText(text, 0)(p.parser)
	file, _, _ := parseSource(p.parser, []byte(text), 0, text, p.shell)
	return file
}

func (p SyntaxParser) ParseFragment(text string, at FragmentStart) (*syntax.File, bool) {
	syntax.StartAt(uint(at.Offset), uint(at.Line), 1)(p.parser)
	syntax.SharedText(text, uint(at.Offset))(p.parser)
	file, err := p.parser.Parse(strings.NewReader(text))
	return file, err == nil
}

type FragmentStart struct {
	Offset int
	Line   int
}

type ParseKey struct {
	Text   string
	Start  int
	Line   int
	Column int
	Shell  dialect.Shell
}

type Parses interface {
	Recall(key ParseKey) (*syntax.File, bool)
	Keep(key ParseKey, file *syntax.File)
}

type noParses struct{}

func (noParses) Recall(ParseKey) (*syntax.File, bool) { return nil, false }

func (noParses) Keep(ParseKey, *syntax.File) {}

func ParseScripts(text string, scripts []textspan.Span, shell dialect.Shell, origin Origin) *Tree {
	return ParseKept(nil, text, scripts, shell, origin, noParses{})
}

func ParseKept(previous *Tree, text string, scripts []textspan.Span, shell dialect.Shell, origin Origin, parses Parses) *Tree {
	starts := lineStarts(text)
	file := &syntax.File{}
	var errs []Error
	closedAtEnd := map[*syntax.Redirect]bool{}
	reused := newSyntaxParser(shell.Lang())
	for _, script := range scripts {
		line := sort.SearchInts(starts, script.Start+1)
		key := ParseKey{Text: text[script.Start:script.End], Start: script.Start, Line: line, Column: script.Start - starts[line-1] + 1, Shell: shell}
		if part, ready := parses.Recall(key); ready {
			file.Stmts = append(file.Stmts, part.Stmts...)
			file.Last = append(file.Last, part.Last...)
			continue
		}
		syntax.StartAt(uint(script.Start), uint(line), uint(key.Column))(reused)
		key.Text = strings.Clone(key.Text)
		syntax.SharedText(key.Text, uint(script.Start))(reused)
		part, partErrs, closed := parseSource(reused, []byte(text[script.Start:script.End]), script.Start, text[:script.End], shell)
		if len(partErrs) == 0 && len(closed) == 0 {
			parses.Keep(key, part)
		}
		file.Stmts = append(file.Stmts, part.Stmts...)
		file.Last = append(file.Last, part.Last...)
		errs = append(errs, partErrs...)
		maps.Copy(closedAtEnd, closed)
	}
	return newTree(previous, newParsed(file, errs, text, shell), closedAtEnd, origin)
}

func newTree(previous *Tree, parsed Parsed, closedAtEnd map[*syntax.Redirect]bool, origin Origin) *Tree {
	return &Tree{Parsed: parsed, Index: buildIndex(&parsed, closedAtEnd, previous), origin: origin}
}

func parseSource(parser *syntax.Parser, src []byte, base int, text string, shell dialect.Shell) (*syntax.File, []Error, map[*syntax.Redirect]bool) {
	var errs []Error
	var file *syntax.File
	parsedSrc := src
	closedAt := -1
	recovered := false
	unnested := -syntax.MaxNesting
	for range maxUnrecoverable {
		parsed, err := parser.Parse(bytes.NewReader(src))
		recovered = recovered || parser.Recovered()
		tooDeep := parser.TooDeep()
		if len(src) > len(text)-base && parsedPastText(parsed, err, text) {
			break
		}
		if err == nil {
			file, parsedSrc = parsed, src
			break
		}
		parseErr, located := convertError(err, text, shell)
		at := parseErr.Span.Start
		delimiter, unclosed := unclosedHeredocDelimiter(err)
		if unclosed && at == closedAt {
			break
		}
		file, parsedSrc = parsed, src
		errs = append(errs, parseErr)
		if do := doListedBeforeStrayDone(parser, src, base, err); do != nil {
			errs = append(errs, Error{Span: tokenSpan(text, offset(do.Pos())), Kind: ErrSyntax, Message: listedDoMessage})
		}
		if !located {
			break
		}
		if unclosed {
			src, closedAt = endAtEndOfFile(src, delimiter), at
			continue
		}
		if tooDeep {
			if at-unnested < syntax.MaxNesting {
				break // still within what nests too deeply
			}
			rest := restOfChain(src, at-base)
			if !blank(src[rest.Start:rest.End]) {
				break
			}
			unnested = base + rest.End
			continue
		}
		if at >= len(text) || !blankLines(src, recoveryStart(parser, src, base, at)-base, at-base) {
			break
		}
	}
	var closedAtEnd map[*syntax.Redirect]bool
	if len(parsedSrc) > len(text)-base {
		closedAtEnd = closeAtEndOfText(file, text)
	}
	if recovered {
		errs = append(errs, recoveryErrors(file, text)...)
	}
	return file, errs, closedAtEnd
}

// restOfChain returns the commands chained after the one at offset at, along
// with it and the operator before it. Each operator nests its commands one level
// deeper, so that past the limit no line of the rest would parse.
func restOfChain(src []byte, at int) textspan.Span {
	start := bytes.LastIndexByte(src[:at], char.Newline) + 1
	if before, chained := chainedLine(src[:start]); chained {
		start = len(before)
	}
	for end := at; ; end++ {
		length := bytes.IndexByte(src[end:], char.Newline)
		if length < 0 {
			return textspan.Span{Start: start, End: len(src)}
		}
		if _, chained := chainedLine(src[end : end+length]); !chained {
			return textspan.Span{Start: start, End: end + length}
		}
		end += length
	}
}

// chainedLine returns what stands before the operator which ends a line, and
// whether the command goes on after the line.
func chainedLine(line []byte) ([]byte, bool) {
	text := bytes.TrimRight(line, " \t\n")
	command := bytes.TrimRight(text, " \t\n\\&|")
	operator := text[len(command):]
	return command, bytes.ContainsAny(operator, "\\|") || bytes.Contains(operator, []byte("&&"))
}

const strayDoneText = "`done` can only be used to end a loop"

func doListedBeforeStrayDone(parser *syntax.Parser, src []byte, base int, err error) *syntax.Word {
	parseErr, ok := errors.AsType[syntax.ParseError](err)
	if !ok || parseErr.Text != strayDoneText || !parseErr.Pos.IsValid() {
		return nil
	}
	prefix, _ := parser.Parse(bytes.NewReader(src[:offset(parseErr.Pos)-base]))
	var closest *syntax.ForClause
	Walk(prefix, func(n syntax.Node) bool {
		if loop, ok := n.(*syntax.ForClause); ok && loop.Short && (closest == nil || !closest.End().After(loop.End())) {
			closest = loop
		}
		return true
	})
	if closest == nil {
		return nil
	}
	return listedDo(closest)
}

func parsedPastText(file *syntax.File, err error, text string) bool {
	if parseErr, ok := errors.AsType[syntax.ParseError](err); ok && parseErr.Pos.IsValid() && offset(parseErr.Pos) >= len(text) {
		return true
	}
	if langErr, ok := errors.AsType[syntax.LangError](err); ok && langErr.Pos.IsValid() && offset(langErr.Pos) >= len(text) {
		return true
	}
	return outsideHeredocsPastText(file, text)
}

func outsideHeredocsPastText(file *syntax.File, text string) bool {
	end := uint(len(text))
	bodies := map[*syntax.Word]bool{}
	past := false
	Walk(file, func(n syntax.Node) bool {
		switch n := n.(type) {
		case nil:
			return true
		case *syntax.Redirect:
			if n.Hdoc != nil {
				bodies[n.Hdoc] = true
			}
		case *syntax.Word:
			if bodies[n] {
				return false
			}
			past = endsPast(n, end)
		case *syntax.Comment:
			past = endsPast(n, end)
		}
		if past {
			return false
		}
		past = !withinText(n, text)
		return !past
	})
	return past
}

func endsPast(n syntax.Node, end uint) bool {
	nodeEnd := n.End()
	return nodeEnd.IsValid() && nodeEnd.Offset() > end
}

func unclosedHeredocDelimiter(err error) (string, bool) {
	parseErr, ok := errors.AsType[syntax.ParseError](err)
	if !ok {
		return "", false
	}
	return quotedToken(parseErr.Text, unclosedHeredocPrefix)
}

func endAtEndOfFile(src []byte, delimiter string) []byte {
	if len(src) > 0 && src[len(src)-1] != char.Newline {
		src = append(src, char.Newline)
	}
	return append(src, delimiter...)
}

func closeAtEndOfText(file *syntax.File, text string) map[*syntax.Redirect]bool {
	end := uint(len(text))
	closed := map[*syntax.Redirect]bool{}
	Walk(file, func(n syntax.Node) bool {
		r, ok := n.(*syntax.Redirect)
		if !ok || r.Hdoc == nil || r.Hdoc.End().Offset() <= end {
			return true
		}
		closed[r] = true
		r.Hdoc.Parts = partsWithinText(r.Hdoc.Parts, text)
		if len(r.Hdoc.Parts) == 0 {
			r.Hdoc = nil
		}
		return true
	})
	if len(closed) > 0 {
		syntax.Settle(file)
	}
	return closed
}

func partsWithinText(parts []syntax.WordPart, text string) []syntax.WordPart {
	end := uint(len(text))
	for len(parts) > 0 && parts[len(parts)-1].Pos().Offset() >= end {
		parts = parts[:len(parts)-1]
	}
	if len(parts) == 0 || parts[len(parts)-1].End().Offset() <= end {
		return parts
	}
	last, ok := parts[len(parts)-1].(*syntax.Lit)
	if !ok {
		panic(fmt.Sprintf("parser: here-document part %T runs past the end of the text", parts[len(parts)-1]))
	}
	lineStart := textline.Start(text, len(text))
	if lineStart < len(text) {
		last.Value = strings.TrimSuffix(last.Value, "\n")
	}
	last.ValueEnd = syntax.NewPos(end, uint(strings.Count(text, "\n")+1), uint(len(text)-lineStart+1))
	return parts
}

func convertError(err error, text string, shell dialect.Shell) (Error, bool) {
	if parseErr, ok := errors.AsType[syntax.ParseError](err); ok && parseErr.Pos.IsValid() {
		return refine(Error{Span: tokenSpan(text, offset(parseErr.Pos)), Kind: ErrSyntax, Message: parseErr.Text}, text, shell.Dialect), true
	}
	if langErr, ok := errors.AsType[syntax.LangError](err); ok && langErr.Pos.IsValid() {
		return refine(Error{Span: tokenSpan(text, offset(langErr.Pos)), Kind: ErrDialect, Message: dialectMessage(langErr, shell)}, text, shell.Dialect), true
	}
	return Error{Span: tokenSpan(text, 0), Kind: ErrSyntax, Message: err.Error()}, false
}

func dialectMessage(err syntax.LangError, shell dialect.Shell) string {
	var names strings.Builder
	for i, lang := range err.Langs {
		if i > 0 {
			names.WriteByte(char.Slash)
		}
		names.WriteString(lang.String())
	}
	verb := "is"
	if strings.HasSuffix(err.Feature, "s") {
		verb = "are"
	}
	return fmt.Sprintf("%s %s a %s feature, not available in %s", err.Feature, verb, names.String(), shell.Name())
}

func recoveryStart(parser *syntax.Parser, src []byte, base, at int) int {
	before := src[:at-base]
	if !bytes.Contains(before, []byte("=(")) && !bytes.Contains(before, []byte("=\\")) {
		return at
	}
	prefix, _ := parser.Parse(bytes.NewReader(before))
	start := at
	Walk(prefix, func(n syntax.Node) bool {
		if array, ok := n.(*syntax.ArrayExpr); ok && array.Rparen.IsRecovered() {
			start = offset(array.Lparen)
		}
		return start == at
	})
	return start
}

func blankLines(src []byte, from, at int) bool {
	if at >= len(src) {
		return false
	}
	start := bytes.LastIndexByte(src[:from], char.Newline) + 1
	end := len(src)
	if i := bytes.IndexByte(src[at:], char.Newline); i >= 0 {
		end = at + i
	}
	return blank(src[start:end])
}

func blank(src []byte) bool {
	changed := false
	for i, c := range src {
		if c != char.Space && c != char.Newline {
			src[i] = char.Space
			changed = true
		}
	}
	return changed
}

func tokenSpan(text string, start int) textspan.Span {
	start = min(start, len(text))
	end := start
	for end < len(text) && !isBlank(text[end]) {
		end++
	}
	if end > start {
		return textspan.Span{Start: start, End: end}
	}
	for start > 0 && !isBlank(text[start-1]) {
		start--
	}
	return textspan.Span{Start: start, End: end}
}

func isBlank(c byte) bool {
	return c == char.Space || c == char.Tab || c == char.Newline
}

func sortErrors(errs []Error) []Error {
	slices.SortStableFunc(errs, func(a, b Error) int { return cmp.Compare(a.Span.Start, b.Span.Start) })
	return slices.CompactFunc(errs, func(a, b Error) bool {
		return a.Span.Start == b.Span.Start && a.Message == b.Message
	})
}

func Offset(p syntax.Pos) int {
	return offset(p)
}

func offset(p syntax.Pos) int {
	return int(p.Offset())
}

func lineStarts(text string) []int {
	starts := make([]int, 1, strings.Count(text, "\n")+1)
	for i := range len(text) {
		if text[i] == char.Newline {
			starts = append(starts, i+1)
		}
	}
	return starts
}
