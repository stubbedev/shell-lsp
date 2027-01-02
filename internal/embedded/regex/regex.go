package regex

import (
	"strconv"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/scan"
)

type Flavor uint8

const (
	Basic Flavor = iota
	Extended
	Awk
	Oniguruma
)

type Error struct {
	Start, End int
	Message    string
}

func (e *Error) Error() string { return e.Message }

type Pattern struct {
	groups int
	known  bool
}

func (p Pattern) Groups() (int, bool) { return p.groups, p.known }

const BracketElements = ":.="

const (
	maxTrackedGroups = 32
	maxRepeat        = 32767
	maxReference     = 9
)

var classNames = map[string]bool{
	"alnum": true, "alpha": true, "blank": true, "cntrl": true, "digit": true, "graph": true,
	"lower": true, "print": true, "punct": true, "space": true, "upper": true, "xdigit": true,
}

type outcome uint8

const (
	proceed outcome = iota
	unknown
	invalid
)

type references uint16

func (r references) has(n int) bool { return r&(1<<n) != 0 }

type alternation struct {
	initial, accumulated references
}

type scanner struct {
	src          string
	flavor       Flavor
	pos          int
	groups       int
	depth        int
	opened       [maxTrackedGroups]int
	numbers      [maxTrackedGroups]int
	alternations [maxTrackedGroups + 1]alternation
	completed    references
	closed       references
	repeatable   bool
	classEndAt   int
	reference    int
	referredAt   int
	early        int
	earlyAt      int
	earlyClosed  bool
	err          *Error
}

func Check(pattern string, flavor Flavor) (Pattern, *Error) {
	s := scanner{src: pattern, flavor: flavor}
	for s.pos < len(s.src) {
		var next outcome
		switch c := s.src[s.pos]; c {
		case char.Backslash:
			next = s.escape()
		case char.LeftBracket:
			next = s.bracket()
		default:
			next = s.operator(c)
		}
		switch next {
		case invalid:
			return Pattern{}, s.err
		case unknown:
			return Pattern{}, nil
		case proceed:
		}
	}
	if s.depth > 0 {
		at, width := s.opened[0], s.groupWidth()
		return Pattern{}, s.error(at, at+width, "`"+s.src[at:at+width]+"` is never closed in the regular expression")
	}
	if s.reference > s.groups {
		at := s.referredAt
		return Pattern{}, s.error(at, at+2, "`"+s.src[at:at+2]+"` refers to group "+strconv.Itoa(s.reference)+", but the regular expression has "+GroupCount(s.groups))
	}
	if s.early > 0 {
		at := s.earlyAt
		return Pattern{}, s.error(at, at+2, s.earlyReference())
	}
	return Pattern{groups: s.groups, known: true}, nil
}

func (s *scanner) earlyReference() string {
	reference := "`" + s.src[s.earlyAt:s.earlyAt+2] + "` refers to group " + strconv.Itoa(s.early)
	if s.earlyClosed {
		return reference + " from another alternative, where it cannot have matched"
	}
	return reference + " before the group is closed"
}

func GroupCount(n int) string {
	switch n {
	case 0:
		return "no groups"
	case 1:
		return "only 1 group"
	}
	return "only " + strconv.Itoa(n) + " groups"
}

func (s *scanner) error(start, end int, message string) *Error {
	return &Error{Start: start, End: end, Message: message}
}

func (s *scanner) fail(start, end int, message string) outcome {
	s.err = s.error(start, end, message)
	return invalid
}

func (s *scanner) groupWidth() int {
	if s.flavor == Basic {
		return 2
	}
	return 1
}

func (s *scanner) open(at int) outcome {
	if s.depth == maxTrackedGroups {
		return unknown
	}
	if s.flavor != Oniguruma {
		s.groups++
	}
	s.opened[s.depth] = at
	s.numbers[s.depth] = s.groups
	s.depth++
	s.alternations[s.depth] = alternation{initial: s.completed}
	s.repeatable = false
	return proceed
}

func (s *scanner) close(at, width int) outcome {
	s.repeatable = true
	switch {
	case s.depth > 0:
		s.completed |= s.alternations[s.depth].accumulated
		s.depth--
		if n := s.numbers[s.depth]; n <= maxReference {
			s.completed |= 1 << n
			s.closed |= 1 << n
		}
	case s.flavor != Awk:
		return s.fail(at, at+width, "`"+s.src[at:at+width]+"` has no matching opening parenthesis in the regular expression")
	}
	return proceed
}

func (s *scanner) alternate() {
	a := &s.alternations[s.depth]
	a.accumulated |= s.completed
	s.completed = a.initial
	s.repeatable = false
}

func (s *scanner) refer(at, n int) {
	if n > s.reference {
		s.reference, s.referredAt = n, at
	}
	if s.early == 0 && !s.completed.has(n) {
		s.early, s.earlyAt, s.earlyClosed = n, at, s.closed.has(n)
	}
}

func (s *scanner) escape() outcome {
	at := s.pos
	if at+1 == len(s.src) {
		return s.fail(at, at+1, "the regular expression ends with a lone `\\`")
	}
	c := s.src[at+1]
	s.pos += 2
	s.repeatable = true
	switch {
	case s.flavor == Basic && c == char.LeftParen:
		return s.open(at)
	case s.flavor == Basic && c == char.RightParen:
		return s.close(at, 2)
	case s.flavor == Basic && c == char.VerticalBar:
		s.alternate()
	case s.flavor == Basic && c == char.LeftBrace:
		return s.basicInterval(at)
	case (s.flavor == Basic || s.flavor == Extended) && char.NonZeroDigit(c):
		s.refer(at, int(c-char.DigitZero))
	case s.flavor == Extended && strings.IndexByte("bB<>`'", c) >= 0:
		s.repeatable = false
	case s.flavor == Oniguruma && c == 'Q':
		return unknown
	}
	return proceed
}

func (s *scanner) basicInterval(at int) outcome {
	end := strings.Index(s.src[s.pos:], `\}`)
	if end < 0 {
		return s.fail(at, at+2, "`\\{` is never closed in the regular expression")
	}
	body := s.src[s.pos : s.pos+end]
	s.pos += end + 2
	return s.interval(at, body)
}

func (s *scanner) extendedInterval(at int) outcome {
	if !s.repeatable {
		return s.fail(at, at+1, "`{` has nothing to repeat")
	}
	end := strings.IndexByte(s.src[s.pos:], char.RightBrace)
	if end < 0 {
		return s.fail(at, at+1, "`{` is never closed in the regular expression")
	}
	body := s.src[s.pos : s.pos+end]
	s.pos += end + 1
	return s.interval(at, body)
}

func (s *scanner) interval(at int, body string) outcome {
	low, high, ranged := strings.Cut(body, ",")
	if !isDigits(low) || !isDigits(high) || (low == "" && !ranged) {
		return s.fail(at, s.pos, "invalid interval `"+s.src[at:s.pos]+"`: it must hold a count such as 2, 1,3, 2, or ,3")
	}
	if max(count(low), count(high)) > maxRepeat {
		return s.fail(at, s.pos, "the interval `"+s.src[at:s.pos]+"` exceeds the largest count, "+strconv.Itoa(maxRepeat))
	}
	return s.ordered(at, low, high)
}

func (s *scanner) onigurumaInterval(at int) outcome {
	rest := s.src[s.pos:]
	end := scan.While(rest, char.Digit)
	low, high := rest[:end], ""
	if strings.HasPrefix(rest[end:], ",") {
		high = rest[end+1:]
		high = high[:scan.While(high, char.Digit)]
		end += 1 + len(high)
	}
	if low == "" || !strings.HasPrefix(rest[end:], "}") {
		s.repeatable = true
		return proceed
	}
	s.pos += end + 1
	return s.ordered(at, low, high)
}

func (s *scanner) ordered(at int, low, high string) outcome {
	if high != "" && count(low) > count(high) {
		return s.fail(at, s.pos, "the interval `"+s.src[at:s.pos]+"` has a minimum above its maximum")
	}
	return proceed
}

func isDigits(text string) bool {
	return strings.Trim(text, "0123456789") == ""
}

func count(digits string) int {
	n := 0
	for i := range len(digits) {
		n = min(n*10+int(digits[i]-char.DigitZero), maxRepeat+1)
	}
	return n
}

func (s *scanner) operator(c byte) outcome {
	at := s.pos
	s.pos++
	extended := s.flavor != Basic
	switch {
	case extended && c == char.LeftParen:
		if s.flavor != Oniguruma || !strings.HasPrefix(s.src[s.pos:], "?") {
			return s.open(at)
		}
		if strings.HasPrefix(s.src[s.pos:], "?#") {
			return unknown
		}
		s.pos++
		return s.open(at)
	case extended && c == char.RightParen:
		return s.close(at, 1)
	case extended && c == char.VerticalBar:
		s.alternate()
	case c == char.Asterisk || (extended && (c == char.Plus || c == char.Question)):
		if s.repeatable || s.flavor == Basic || s.flavor == Awk || (s.flavor == Oniguruma && at > 0 && s.src[at-1] == char.Caret) {
			s.repeatable = true
			return proceed
		}
		return s.fail(at, at+1, "`"+string(c)+"` has nothing to repeat")
	case c == char.LeftBrace && s.flavor == Extended:
		return s.extendedInterval(at)
	case c == char.LeftBrace && s.flavor == Oniguruma:
		return s.onigurumaInterval(at)
	case s.flavor == Extended && (c == char.Caret || c == char.Dollar):
		s.repeatable = false
	case c != char.Caret:
		s.repeatable = true
	}
	return proceed
}

func (s *scanner) bracket() outcome {
	at := s.pos
	if s.flavor == Oniguruma {
		return s.onigurumaBracket(at)
	}
	end, closed := bracketEnd(s.src, at, false)
	if s.flavor == Awk {
		escapedEnd, escapedClosed := bracketEnd(s.src, at, true)
		switch {
		case !closed && !escapedClosed:
		case closed != escapedClosed || end != escapedEnd:
			return unknown
		case strings.IndexByte(s.src[at:end], char.Backslash) >= 0:
			s.pos, s.repeatable = end, true
			return proceed
		}
	}
	if !closed {
		return s.fail(at, at+1, "`[` is never closed in the regular expression")
	}
	s.pos, s.repeatable = end, true
	return s.bracketContents(at, end, true)
}

func BracketEnd(pattern string, at int) (int, bool) { return bracketEnd(pattern, at, false) }

func bracketEnd(src string, at int, escapes bool) (int, bool) {
	var unterminated [len(BracketElements)]bool
	i := skipBracketStart(src, at+1, len(src))
	for i < len(src) {
		switch c := src[i]; {
		case c == char.RightBracket:
			return i + 1, true
		case escapes && c == char.Backslash:
			i += 2
			continue
		case c == char.LeftBracket && i+1 < len(src):
			kind := strings.IndexByte(BracketElements, src[i+1])
			if kind < 0 || unterminated[kind] {
				break
			}
			if end := strings.Index(src[i+2:], src[i+1:i+2]+"]"); end >= 0 {
				i += end + 4
				continue
			}
			unterminated[kind] = true
		}
		i++
	}
	return 0, false
}

func skipBracketStart(src string, i, end int) int {
	if i < end && src[i] == char.Caret {
		i++
	}
	if i < end && src[i] == char.RightBracket {
		i++
	}
	return i
}

func (s *scanner) bracketContents(at, end int, classes bool) outcome {
	last := end - 1
	for i := skipBracketStart(s.src, at+1, last); i < last; {
		c := s.src[i]
		if c == char.LeftBracket && i+1 < last && strings.IndexByte(BracketElements, s.src[i+1]) >= 0 {
			close := strings.Index(s.src[i+2:last], s.src[i+1:i+2]+"]")
			if close < 0 {
				return proceed
			}
			end := i + close + 4
			if name := s.src[i+2 : i+2+close]; classes && s.src[i+1] == char.Colon && !classNames[name] {
				return s.fail(i, end, "unknown character class `"+s.src[i:end]+"`")
			}
			if s.posix() && s.src[i+1] != char.Dot && end+1 < last && s.src[end] == char.Minus {
				return s.fail(i, end+2, "the range `"+s.src[i:end+2]+"` starts at a character class")
			}
			i = end
			continue
		}
		if i+2 < last && s.src[i+1] == char.Minus {
			if end, ok := s.classAt(i+2, last); ok {
				return s.fail(i, end, "the range `"+s.src[i:end]+"` ends at a character class")
			}
			if low, high := s.src[i], s.src[i+2]; sameClass(low, high) && low > high {
				return s.fail(i, i+3, "the range `"+s.src[i:i+3]+"` is empty because `"+string(low)+"` sorts after `"+string(high)+"`")
			}
			i += 3
			continue
		}
		i++
	}
	return proceed
}

func (s *scanner) posix() bool { return s.flavor == Basic || s.flavor == Extended }

func (s *scanner) classAt(i, last int) (int, bool) {
	if !s.posix() || i+1 >= last || s.src[i] != char.LeftBracket || (s.src[i+1] != char.Colon && s.src[i+1] != char.Equals) {
		return 0, false
	}
	close := strings.Index(s.src[i+2:last], s.src[i+1:i+2]+"]")
	if close < 0 {
		return 0, false
	}
	return i + close + 4, true
}

func sameClass(a, b byte) bool {
	switch {
	case char.Lower(a):
		return char.Lower(b)
	case char.Upper(a):
		return char.Upper(b)
	case char.Digit(a):
		return char.Digit(b)
	}
	return false
}

func (s *scanner) classEnd(from int) int {
	if from > s.classEndAt && s.classEndAt >= 0 {
		s.classEndAt = -1
		if i := strings.Index(s.src[from:], ":]"); i >= 0 {
			s.classEndAt = from + i
		}
	}
	return s.classEndAt
}

func (s *scanner) onigurumaBracket(at int) outcome {
	depth := 0
	plain := true
	for i := at; i < len(s.src); i++ {
		switch c := s.src[i]; {
		case c == char.Backslash:
			plain = false
			i++
		case c == char.LeftBracket && strings.HasPrefix(s.src[i+1:], ":") && s.classEnd(i+2) >= 0:
			i = s.classEnd(i+2) + 1
		case c == char.LeftBracket:
			if depth > 0 {
				plain = false
			}
			depth++
			i = skipBracketStart(s.src, i+1, len(s.src)) - 1
		case c == char.RightBracket:
			if depth--; depth > 0 {
				continue
			}
			s.pos, s.repeatable = i+1, true
			if !plain {
				return proceed
			}
			return s.bracketContents(at, i+1, false)
		}
	}
	return s.fail(at, at+1, "`[` is never closed in the regular expression")
}
