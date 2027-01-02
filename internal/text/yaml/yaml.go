package yaml

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/stubbedev/shell-lsp/internal/text/char"
)

type Kind uint8

const (
	Scalar Kind = iota + 1
	Sequence
	Mapping
)

func (k Kind) String() string {
	switch k {
	case Scalar:
		return "a scalar"
	case Sequence:
		return "a sequence"
	case Mapping:
		return "a mapping"
	}
	return "nothing"
}

type Node struct {
	Kind   Kind
	Value  string
	Quoted bool
	Items  []*Node
	Pairs  []Pair
	Line   int
	Column int
}

type Pair struct {
	Key   *Node
	Value *Node
}

func (n *Node) Null() bool {
	if n == nil {
		return true
	}
	return n.Kind == Scalar && !n.Quoted && slices.Contains(nulls, n.Value)
}

func (n *Node) Bool() (bool, bool) {
	if n.Kind != Scalar || n.Quoted {
		return false, false
	}
	switch {
	case slices.Contains(trues, n.Value):
		return true, true
	case slices.Contains(falses, n.Value):
		return false, true
	}
	return false, false
}

func (n *Node) Get(key string) (*Node, bool) {
	for _, p := range n.Pairs {
		if p.Key.Value == key {
			return p.Value, true
		}
	}
	return nil, false
}

var (
	nulls  = []string{"", "~", "null", "Null", "NULL"}
	trues  = []string{"true", "True", "TRUE"}
	falses = []string{"false", "False", "FALSE"}
)

type Error struct {
	Line    int
	Column  int
	Message string
}

func (e *Error) Error() string {
	return fmt.Sprintf("line %d, column %d: %s", e.Line, e.Column, e.Message)
}

const (
	byteOrderMark = "\uFEFF"
	mergeKey      = "<<"
	maxExpansion  = 1 << 16
)

func Parse(text string) (*Node, error) {
	p := &parser{text: strings.TrimPrefix(text, byteOrderMark), anchors: map[string]anchor{}}
	for i := range len(p.text) {
		if p.text[i] == char.Newline {
			p.lineStarts = append(p.lineStarts, i+1)
		}
	}
	return p.document()
}

type parser struct {
	text       string
	lineStarts []int
	anchors    map[string]anchor
	nodes      int
	expanded   int
}

type anchor struct {
	node *Node
	size int
}

type effect uint8

const (
	keep effect = iota
	remove
)

var composeTags = map[string]effect{"override": keep, "reset": remove}

type mapping struct {
	node  *Node
	reset map[string]bool
}

func (p *parser) mapping(pos int) *mapping {
	n := p.node(Mapping, pos)
	n.Pairs = []Pair{}
	return &mapping{node: n, reset: map[string]bool{}}
}

func (p *parser) add(m *mapping, pos int, key, value *Node, e effect) error {
	if key.Kind != Scalar {
		return p.failAt(pos, "a mapping key must be a scalar")
	}
	if _, dup := m.node.Get(key.Value); dup || m.reset[key.Value] {
		return p.failAt(pos, "the key %q appears twice in this mapping", key.Value)
	}
	if e == remove {
		m.reset[key.Value] = true
		return nil
	}
	m.node.Pairs = append(m.node.Pairs, Pair{Key: key, Value: value})
	return nil
}

func (m *mapping) done() (*Node, error) {
	return m.node, merge(m.node, m.reset)
}

func (p *parser) tag(pos int, flow bool) (effect, int, error) {
	start := p.skipBlanks(pos)
	if p.at(start) != char.Bang {
		return keep, pos, nil
	}
	name, end, err := p.name(start)
	if err != nil {
		return keep, 0, err
	}
	e, ok := composeTags[name]
	if !ok {
		return keep, 0, p.failAt(start, "the tag !%s is not supported; only the compose tags !reset and !override are", name)
	}
	if b := p.at(end); !char.Blank(b) && !breakOrEnd(b) && (!flow || b != char.Comma && b != char.RightBrace) {
		return keep, 0, p.failAt(end, "the tag !%s must be followed by a space", name)
	}
	return e, end, nil
}

func (p *parser) node(kind Kind, pos int) *Node {
	p.nodes++
	line, column := p.position(pos)
	return &Node{Kind: kind, Line: line, Column: column}
}

func (p *parser) position(pos int) (int, int) {
	line, _ := slices.BinarySearch(p.lineStarts, pos+1)
	start := 0
	if line > 0 {
		start = p.lineStarts[line-1]
	}
	return line + 1, utf8.RuneCountInString(p.text[start:pos]) + 1
}

func (p *parser) failAt(pos int, format string, args ...any) error {
	line, column := p.position(pos)
	return &Error{Line: line, Column: column, Message: fmt.Sprintf(format, args...)}
}

func (p *parser) column(pos int) int {
	return pos - (strings.LastIndexByte(p.text[:pos], char.Newline) + 1)
}

func (p *parser) at(pos int) byte {
	if pos >= len(p.text) {
		return 0
	}
	return p.text[pos]
}

func (p *parser) lineEnd(pos int) int {
	if i := strings.IndexByte(p.text[pos:], char.Newline); i >= 0 {
		return pos + i
	}
	return len(p.text)
}

func breakOrEnd(b byte) bool { return b == char.Newline || b == char.CarriageReturn || b == 0 }

func (p *parser) skipBlanks(pos int) int {
	for char.Blank(p.at(pos)) {
		pos++
	}
	return pos
}

func (p *parser) restIsEmpty(pos int) bool {
	pos = p.skipBlanks(pos)
	return breakOrEnd(p.at(pos)) || p.at(pos) == char.Hash
}

func (p *parser) nextContent(pos int) (int, error) {
	for pos < len(p.text) {
		start := pos
		indent := start
		for p.at(indent) == char.Space {
			indent++
		}
		content := p.skipBlanks(indent)
		if breakOrEnd(p.at(content)) || p.at(content) == char.Hash {
			pos = p.lineEnd(start) + 1
			continue
		}
		if content != indent {
			return 0, p.failAt(indent, "a tab indents this line; YAML indents with spaces only")
		}
		return content, nil
	}
	return len(p.text), nil
}

func (p *parser) document() (*Node, error) {
	pos, err := p.nextContent(0)
	if err != nil {
		return nil, err
	}
	if p.at(pos) == char.Percent {
		return nil, p.failAt(pos, "YAML directives are not supported")
	}
	if p.marker(pos, "---") {
		if !p.restIsEmpty(pos + 3) {
			return nil, p.failAt(pos+3, "content after the --- that starts the document is not supported")
		}
		if pos, err = p.nextContent(p.lineEnd(pos)); err != nil {
			return nil, err
		}
	}
	var root *Node
	if pos < len(p.text) && !p.marker(pos, "...") {
		if p.column(pos) != 0 {
			return nil, p.failAt(pos, "the document is indented; its top level must start in the first column")
		}
		if root, pos, err = p.block(pos, -1); err != nil {
			return nil, err
		}
	}
	if pos, err = p.nextContent(pos); err != nil {
		return nil, err
	}
	if p.marker(pos, "...") {
		if !p.restIsEmpty(pos + 3) {
			return nil, p.failAt(pos+3, "content after the ... that ends the document")
		}
		if pos, err = p.nextContent(p.lineEnd(pos)); err != nil {
			return nil, err
		}
	}
	switch {
	case pos >= len(p.text):
		return root, nil
	case p.marker(pos, "---"):
		return nil, p.failAt(pos, "a second document starts here; only one document is supported")
	}
	return nil, p.failAt(pos, "unexpected content; check the indentation")
}

func (p *parser) marker(pos int, m string) bool {
	return p.column(pos) == 0 && strings.HasPrefix(p.text[pos:], m) && (char.Blank(p.at(pos+3)) || breakOrEnd(p.at(pos+3)))
}

func (p *parser) indicator(pos int) bool {
	b := p.at(pos + 1)
	return char.Blank(b) || breakOrEnd(b)
}

func (p *parser) block(pos, parent int) (*Node, int, error) {
	if p.at(pos) == char.Ampersand {
		name, end, err := p.name(pos)
		if err != nil {
			return nil, 0, err
		}
		if p.restIsEmpty(end) {
			return p.anchored(name, func() (*Node, int, error) { return p.empty(end, parent, true) })
		}
	}
	indent := p.column(pos)
	if p.at(pos) == char.Minus && p.indicator(pos) {
		return p.sequence(pos, indent)
	}
	key, end, err := p.inline(pos, false)
	if err != nil {
		return nil, 0, err
	}
	if p.at(end) == char.Colon && p.indicator(end) {
		return p.blockMapping(pos, indent, key, end)
	}
	if err := p.lineDone(end); err != nil {
		return nil, 0, err
	}
	next, err := p.nextContent(p.lineEnd(end))
	if err != nil {
		return nil, 0, err
	}
	if next < len(p.text) && p.column(next) > parent && !p.marker(next, "...") {
		return nil, 0, p.failAt(next, "a scalar continues onto this line; multi-line plain scalars are not supported, so quote it on one line")
	}
	return key, p.lineEnd(end), nil
}

func (p *parser) lineDone(pos int) error {
	pos = p.skipBlanks(pos)
	if breakOrEnd(p.at(pos)) || p.at(pos) == char.Hash && char.Blank(p.at(pos-1)) {
		return nil
	}
	return p.failAt(pos, "unexpected %q after the value", p.at(pos))
}

func (p *parser) sequence(pos, indent int) (*Node, int, error) {
	seq := p.node(Sequence, pos)
	seq.Items = []*Node{}
	for {
		item, end, err := p.value(pos+1, indent, true)
		if err != nil {
			return nil, 0, err
		}
		seq.Items = append(seq.Items, item)
		next, err := p.nextContent(end)
		if err != nil {
			return nil, 0, err
		}
		switch {
		case next >= len(p.text) || p.column(next) < indent || p.marker(next, "...") || p.marker(next, "---"):
			return seq, next, nil
		case p.column(next) > indent:
			return nil, 0, p.failAt(next, "this line is indented deeper than the sequence item before it")
		case p.at(next) != char.Minus || !p.indicator(next):
			return seq, next, nil
		}
		pos = next
	}
}

func (p *parser) blockMapping(pos, indent int, key *Node, colon int) (*Node, int, error) {
	m := p.mapping(pos)
	for {
		e, start, err := p.tag(colon+1, false)
		if err != nil {
			return nil, 0, err
		}
		value, end, err := p.value(start, indent, false)
		if err != nil {
			return nil, 0, err
		}
		if err := p.add(m, pos, key, value, e); err != nil {
			return nil, 0, err
		}
		next, err := p.nextContent(end)
		if err != nil {
			return nil, 0, err
		}
		switch {
		case next >= len(p.text) || p.column(next) < indent || p.marker(next, "...") || p.marker(next, "---"):
			n, err := m.done()
			return n, next, err
		case p.column(next) > indent:
			return nil, 0, p.failAt(next, "this line is indented deeper than the mapping key before it")
		case p.at(next) == char.Minus && p.indicator(next):
			return nil, 0, p.failAt(next, "a sequence item appears where the mapping expects a key")
		}
		pos = next
		if key, colon, err = p.inline(pos, false); err != nil {
			return nil, 0, err
		}
		if p.at(colon) != char.Colon || !p.indicator(colon) {
			return nil, 0, p.failAt(colon, "expected `:` after the mapping key")
		}
	}
}

func (p *parser) empty(pos, indent int, item bool) (*Node, int, error) {
	next, err := p.nextContent(p.lineEnd(pos))
	if err != nil {
		return nil, 0, err
	}
	switch {
	case next < len(p.text) && p.column(next) > indent && !p.marker(next, "..."):
		return p.block(next, indent)
	case !item && next < len(p.text) && p.column(next) == indent && p.at(next) == char.Minus && p.indicator(next):
		return p.sequence(next, indent)
	}
	return p.node(Scalar, pos), p.lineEnd(pos), nil
}

func (p *parser) value(pos, indent int, item bool) (*Node, int, error) {
	start := p.skipBlanks(pos)
	if p.at(start) == char.Ampersand {
		name, end, err := p.name(start)
		if err != nil {
			return nil, 0, err
		}
		if p.restIsEmpty(end) {
			return p.anchored(name, func() (*Node, int, error) { return p.empty(end, indent, item) })
		}
	}
	if p.restIsEmpty(start) {
		return p.empty(start, indent, item)
	}
	if !item && p.at(start) == char.Minus && p.indicator(start) {
		return nil, 0, p.failAt(start, "a block sequence cannot start on the line of its key; start it on the next line")
	}
	if item {
		return p.block(start, indent)
	}
	node, end, err := p.inline(start, false)
	if err != nil {
		return nil, 0, err
	}
	if p.at(end) == char.Colon && p.indicator(end) {
		return nil, 0, p.failAt(end, "a mapping cannot start on the line of its key; start it on the next line")
	}
	if err := p.lineDone(end); err != nil {
		return nil, 0, err
	}
	next, err := p.nextContent(p.lineEnd(end))
	if err != nil {
		return nil, 0, err
	}
	if next < len(p.text) && p.column(next) > indent && !p.marker(next, "...") {
		return nil, 0, p.failAt(next, "a scalar continues onto this line; multi-line plain scalars are not supported, so quote it on one line")
	}
	return node, p.lineEnd(end), nil
}

func (p *parser) unsupported(pos int) error {
	switch p.at(pos) {
	case char.Bang:
		return p.failAt(pos, "tags are only supported as !reset or !override on the value of a mapping key")
	case char.VerticalBar, char.GreaterThan:
		return p.failAt(pos, "block scalars are not supported; quote the value on one line")
	case char.Question:
		if p.indicator(pos) {
			return p.failAt(pos, "complex mapping keys are not supported")
		}
	case char.At, char.Backtick:
		return p.failAt(pos, "a plain scalar cannot start with %q; quote it", p.at(pos))
	}
	return nil
}

func (p *parser) inline(pos int, flow bool) (*Node, int, error) {
	if err := p.unsupported(pos); err != nil {
		return nil, 0, err
	}
	switch p.at(pos) {
	case char.Ampersand:
		return p.inlineAnchored(pos, flow)
	case char.Asterisk:
		return p.alias(pos)
	case char.LeftBracket:
		return p.flowSequence(pos)
	case char.LeftBrace:
		return p.flowMapping(pos)
	case char.SingleQuote, char.DoubleQuote:
		return p.quoted(pos)
	case char.RightBracket, char.RightBrace, char.Comma:
		if !flow {
			return nil, 0, p.failAt(pos, "a plain scalar cannot start with %q; quote it", p.at(pos))
		}
		return p.node(Scalar, pos), pos, nil
	}
	end := p.plainEnd(pos, flow)
	n := p.node(Scalar, pos)
	n.Value = strings.TrimRight(p.text[pos:end], " \t")
	return n, end, nil
}

func (p *parser) quoted(pos int) (*Node, int, error) {
	read := p.doubleQuoted
	if p.at(pos) == char.SingleQuote {
		read = p.singleQuoted
	}
	value, end, err := read(pos)
	if err != nil {
		return nil, 0, err
	}
	n := p.node(Scalar, pos)
	n.Value = value
	n.Quoted = true
	return n, end, nil
}

func (p *parser) name(pos int) (string, int, error) {
	end := pos + 1
	for b := p.at(end); !char.Blank(b) && !breakOrEnd(b) && !flowIndicator(b); b = p.at(end) {
		end++
	}
	if end == pos+1 {
		return "", 0, p.failAt(pos, "%q must be followed by a name", p.at(pos))
	}
	return p.text[pos+1 : end], end, nil
}

func (p *parser) anchored(name string, parse func() (*Node, int, error)) (*Node, int, error) {
	p.anchors[name] = anchor{}
	before := p.nodes
	n, end, err := parse()
	if err != nil {
		return nil, 0, err
	}
	p.anchors[name] = anchor{node: n, size: p.nodes - before}
	return n, end, nil
}

func (p *parser) inlineAnchored(pos int, flow bool) (*Node, int, error) {
	name, end, err := p.name(pos)
	if err != nil {
		return nil, 0, err
	}
	next := p.skipBlanks(end)
	if flow {
		if next, err = p.skipFlowSpace(end); err != nil {
			return nil, 0, err
		}
	}
	switch {
	case p.at(next) == char.Ampersand:
		return nil, 0, p.failAt(next, "a node carries at most one anchor, but &%s already names this one", name)
	case p.at(next) == char.Asterisk:
		return nil, 0, p.failAt(next, "an alias cannot carry an anchor; &%s names it", name)
	case !flow && p.at(next) == char.Minus && p.indicator(next):
		return nil, 0, p.failAt(next, "a block sequence cannot start on the line of its anchor; start it on the next line")
	}
	return p.anchored(name, func() (*Node, int, error) { return p.inline(next, flow) })
}

func (p *parser) alias(pos int) (*Node, int, error) {
	name, end, err := p.name(pos)
	if err != nil {
		return nil, 0, err
	}
	a, ok := p.anchors[name]
	switch {
	case !ok:
		return nil, 0, p.failAt(pos, "the alias *%s refers to no anchor &%s defined before it", name, name)
	case a.node == nil:
		return nil, 0, p.failAt(pos, "the alias *%s sits inside the node that &%s names; recursive aliases are not supported", name, name)
	}
	p.nodes += a.size
	p.expanded += a.size
	if p.expanded > maxExpansion {
		return nil, 0, p.failAt(pos, "aliases expand to more than %d nodes, which looks like an alias bomb", maxExpansion)
	}
	return a.node, p.skipBlanks(end), nil
}

func mergeKeyed(pair Pair) bool {
	return pair.Key.Kind == Scalar && !pair.Key.Quoted && pair.Key.Value == mergeKey
}

func mergeSources(pair Pair) ([]*Node, error) {
	switch pair.Value.Kind {
	case Mapping:
		return []*Node{pair.Value}, nil
	case Sequence:
		for _, item := range pair.Value.Items {
			if item.Kind != Mapping {
				return nil, nodeError(pair.Key, "the merge key %s takes a mapping or a list of mappings, but the list holds %s", mergeKey, item.Kind)
			}
		}
		return pair.Value.Items, nil
	case Scalar:
	}
	return nil, nodeError(pair.Key, "the merge key %s takes a mapping or a list of mappings, found %s", mergeKey, pair.Value.Kind)
}

func merge(m *Node, reset map[string]bool) error {
	if !slices.ContainsFunc(m.Pairs, mergeKeyed) {
		return nil
	}
	seen := make(map[string]bool, len(m.Pairs)+len(reset))
	for key := range reset {
		seen[key] = true
	}
	for _, pair := range m.Pairs {
		if !mergeKeyed(pair) {
			seen[pair.Key.Value] = true
		}
	}
	pairs := make([]Pair, 0, len(m.Pairs))
	for _, pair := range m.Pairs {
		if !mergeKeyed(pair) {
			pairs = append(pairs, pair)
			continue
		}
		sources, err := mergeSources(pair)
		if err != nil {
			return err
		}
		for _, source := range sources {
			for _, merged := range source.Pairs {
				if seen[merged.Key.Value] {
					continue
				}
				seen[merged.Key.Value] = true
				pairs = append(pairs, merged)
			}
		}
	}
	m.Pairs = pairs
	return nil
}

func nodeError(n *Node, format string, args ...any) error {
	return &Error{Line: n.Line, Column: n.Column, Message: fmt.Sprintf(format, args...)}
}

func flowIndicator(b byte) bool {
	return b == char.Comma || b == char.LeftBracket || b == char.RightBracket || b == char.LeftBrace || b == char.RightBrace
}

func (p *parser) plainEnd(pos int, flow bool) int {
	end := pos
	for !breakOrEnd(p.at(end)) {
		b := p.at(end)
		switch {
		case b == char.Colon && (char.Blank(p.at(end+1)) || breakOrEnd(p.at(end+1)) || flow && flowIndicator(p.at(end+1))):
			return end
		case b == char.Hash && end > pos && char.Blank(p.at(end-1)):
			return end
		case flow && flowIndicator(b):
			return end
		}
		end++
	}
	return end
}

func (p *parser) singleQuoted(pos int) (string, int, error) {
	var sb strings.Builder
	for i := pos + 1; i < len(p.text); i++ {
		switch p.text[i] {
		case char.SingleQuote:
			if p.at(i+1) == char.SingleQuote {
				sb.WriteByte(char.SingleQuote)
				i++
				continue
			}
			return sb.String(), i + 1, nil
		case char.Newline:
			return "", 0, p.failAt(pos, "a quoted scalar continues onto the next line; multi-line scalars are not supported")
		}
		sb.WriteByte(p.text[i])
	}
	return "", 0, p.failAt(pos, "the single-quoted scalar is never closed")
}

var escapes = map[byte]string{
	char.DigitZero: "\x00", 'a': "\a", 'b': "\b", 't': "\t", char.Tab: "\t", 'n': "\n", 'v': "\v", 'f': "\f", 'r': "\r", 'e': "\x1b",
	char.Space: " ", char.DoubleQuote: "\"", char.Slash: "/", char.Backslash: "\\", 'N': "\u0085", char.Underscore: " ", 'L': " ", 'P': " ",
}

var hexEscapes = map[byte]int{'x': 2, 'u': 4, 'U': 8}

func (p *parser) doubleQuoted(pos int) (string, int, error) {
	var sb strings.Builder
	for i := pos + 1; i < len(p.text); i++ {
		switch b := p.text[i]; b {
		case char.DoubleQuote:
			return sb.String(), i + 1, nil
		case char.Newline:
			return "", 0, p.failAt(pos, "a quoted scalar continues onto the next line; multi-line scalars are not supported")
		case char.Backslash:
			e := p.at(i + 1)
			if s, ok := escapes[e]; ok {
				sb.WriteString(s)
				i++
				continue
			}
			digits, ok := hexEscapes[e]
			if !ok || i+2+digits > len(p.text) {
				return "", 0, p.failAt(i, "unknown escape \\%c", e)
			}
			r, err := strconv.ParseUint(p.text[i+2:i+2+digits], 16, 21)
			if err != nil {
				return "", 0, p.failAt(i, "the escape \\%c needs %d hexadecimal digits: %v", e, digits, err)
			}
			if !utf8.ValidRune(rune(r)) {
				return "", 0, p.failAt(i, "the escape \\%c%s is no valid character", e, p.text[i+2:i+2+digits])
			}
			sb.WriteRune(rune(r))
			i += 1 + digits
		default:
			sb.WriteByte(b)
		}
	}
	return "", 0, p.failAt(pos, "the double-quoted scalar is never closed")
}

func (p *parser) skipFlowSpace(pos int) (int, error) {
	for pos < len(p.text) {
		switch b := p.at(pos); {
		case char.Blank(b) || b == char.Newline || b == char.CarriageReturn:
			pos++
		case b == char.Hash && (pos == 0 || char.Blank(p.at(pos-1)) || p.at(pos-1) == char.Newline):
			pos = p.lineEnd(pos)
		default:
			return pos, nil
		}
	}
	return pos, p.failAt(pos, "the flow collection is never closed")
}

func (p *parser) flowSequence(pos int) (*Node, int, error) {
	seq := p.node(Sequence, pos)
	seq.Items = []*Node{}
	pos++
	for {
		var err error
		if pos, err = p.skipFlowSpace(pos); err != nil {
			return nil, 0, err
		}
		if p.at(pos) == char.RightBracket {
			return seq, pos + 1, nil
		}
		item, end, err := p.flowEntry(pos)
		if err != nil {
			return nil, 0, err
		}
		seq.Items = append(seq.Items, item)
		if pos, err = p.flowSeparator(end, char.RightBracket); err != nil {
			return nil, 0, err
		}
	}
}

func (p *parser) flowMapping(pos int) (*Node, int, error) {
	m := p.mapping(pos)
	pos++
	for {
		var err error
		if pos, err = p.skipFlowSpace(pos); err != nil {
			return nil, 0, err
		}
		if p.at(pos) == char.RightBrace {
			n, err := m.done()
			return n, pos + 1, err
		}
		key, end, err := p.inline(pos, true)
		if err != nil {
			return nil, 0, err
		}
		if end, err = p.skipFlowSpace(end); err != nil {
			return nil, 0, err
		}
		value := p.node(Scalar, end)
		e := keep
		if p.at(end) == char.Colon {
			if end, err = p.skipFlowSpace(end + 1); err != nil {
				return nil, 0, err
			}
			if e, end, err = p.tag(end, true); err != nil {
				return nil, 0, err
			}
			if end, err = p.skipFlowSpace(end); err != nil {
				return nil, 0, err
			}
			if p.at(end) != char.Comma && p.at(end) != char.RightBrace {
				if value, end, err = p.inline(end, true); err != nil {
					return nil, 0, err
				}
			}
		}
		if err := p.add(m, pos, key, value, e); err != nil {
			return nil, 0, err
		}
		if pos, err = p.flowSeparator(end, char.RightBrace); err != nil {
			return nil, 0, err
		}
	}
}

func (p *parser) flowEntry(pos int) (*Node, int, error) {
	node, end, err := p.inline(pos, true)
	if err != nil {
		return nil, 0, err
	}
	after, err := p.skipFlowSpace(end)
	if err != nil {
		return nil, 0, err
	}
	if p.at(after) != char.Colon {
		return node, end, nil
	}
	value, end, err := p.inline(p.skipBlanks(after+1), true)
	if err != nil {
		return nil, 0, err
	}
	m := p.node(Mapping, pos)
	m.Pairs = []Pair{{Key: node, Value: value}}
	return m, end, merge(m, nil)
}

func (p *parser) flowSeparator(pos int, closer byte) (int, error) {
	pos, err := p.skipFlowSpace(pos)
	if err != nil {
		return 0, err
	}
	switch p.at(pos) {
	case char.Comma:
		return pos + 1, nil
	case closer:
		return pos, nil
	}
	return 0, p.failAt(pos, "expected `,` or `%c` in the flow collection", closer)
}
