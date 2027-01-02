package gitrepo

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/text/char"
)

type key uint8

const (
	excludesFile key = iota + 1
	include
	conditionalInclude
	remoteURL
	worktreeConfig
	refStorage
	formatVersion
	objectFormat
	workTree
	bare
)

type setting struct {
	key       key
	condition string
	value     string
	line      int
}

type config []setting

const (
	byteOrderMark      = "\xef\xbb\xbf"
	conditionalSection = "includeif"
	remoteSection      = "remote"
	pathName           = "path"
	urlName            = "url"
)

var (
	errBadSection   = errors.New("malformed section header")
	errBadVariable  = errors.New("malformed variable")
	errBadEscape    = errors.New("unknown escape sequence in a value")
	errOpenQuote    = errors.New("unterminated quote in a value")
	errNoValue      = errors.New("missing value")
	errEmptyInclude = errors.New("empty include path")
	errBadBoolean   = errors.New("not a boolean")
	errBadNumber    = errors.New("not a number in git's range")
	errNoSection    = errors.New("the key has no section")
	errNoName       = errors.New("the key has no variable name")
	errBadKey       = errors.New("invalid key")
)

func classify(name string) (key, string, bool) {
	switch name {
	case "core.excludesfile":
		return excludesFile, "", true
	case "include.path":
		return include, "", true
	case "extensions.worktreeconfig":
		return worktreeConfig, "", true
	case "extensions.refstorage":
		return refStorage, "", true
	case "core.repositoryformatversion":
		return formatVersion, "", true
	case "extensions.objectformat":
		return objectFormat, "", true
	case "core.worktree":
		return workTree, "", true
	case "core.bare":
		return bare, "", true
	}
	section, rest, _ := strings.Cut(name, ".")
	before, after, ok := strings.CutLast(rest, ".")
	if !ok {
		return 0, "", false
	}
	subsection, variable := before, after
	switch {
	case section == conditionalSection && variable == pathName:
		return conditionalInclude, subsection, true
	case section == remoteSection && variable == urlName:
		return remoteURL, "", true
	}
	return 0, "", false
}

func newSetting(name, value string, hasValue bool, line int) (setting, bool, error) {
	k, condition, ok := classify(name)
	if !ok {
		return setting{}, false, nil
	}
	if !hasValue {
		switch k {
		case worktreeConfig, bare:
			value = "true"
		case formatVersion, workTree:
		case excludesFile, include, conditionalInclude, remoteURL, refStorage, objectFormat:
			return setting{}, false, fmt.Errorf("%s: %w", name, errNoValue)
		}
	}
	return setting{key: k, condition: condition, value: value, line: line}, true, nil
}

func parseConfig(path string, data []byte) (config, error) {
	s := scanner{text: strings.TrimPrefix(string(data), byteOrderMark), line: 1}
	var out config
	base := ""
	comment := false
	for {
		c := s.next()
		if c == char.Newline {
			if s.eof {
				return out, nil
			}
			comment = false
			continue
		}
		if comment || isSpace(c) {
			continue
		}
		if c == char.Hash || c == char.Semicolon {
			comment = true
			continue
		}
		line := s.line
		if c == char.LeftBracket {
			parsed, err := s.section()
			if err != nil {
				return nil, fmt.Errorf("reading git config %s, line %d: %w", path, line, err)
			}
			base = parsed
			continue
		}
		name, value, hasValue, err := s.variable(c)
		if err != nil {
			return nil, fmt.Errorf("reading git config %s, line %d: %w", path, line, err)
		}
		parsed, ok, err := newSetting(base+"."+name, value, hasValue, line)
		if err != nil {
			return nil, fmt.Errorf("reading git config %s, line %d: %w", path, line, err)
		}
		if ok {
			out = append(out, parsed)
		}
	}
}

func canonicalKey(name string) (string, error) {
	last := strings.LastIndexByte(name, char.Dot)
	if last <= 0 {
		return "", fmt.Errorf("%q: %w", name, errNoSection)
	}
	if last == len(name)-1 {
		return "", fmt.Errorf("%q: %w", name, errNoName)
	}
	first := strings.IndexByte(name, char.Dot)
	out := []byte(name)
	for i := range out {
		c := out[i]
		if i > first && i < last {
			if c == char.Newline {
				return "", fmt.Errorf("%q: %w", name, errBadKey)
			}
			continue
		}
		if i == first || i == last {
			continue
		}
		if !isKeyChar(c) || i == last+1 && !char.Letter(c) {
			return "", fmt.Errorf("%q: %w", name, errBadKey)
		}
		out[i] = lower(c)
	}
	return string(out), nil
}

func parseBool(value string) (bool, error) {
	switch strings.ToLower(value) {
	case "true", "yes", "on":
		return true, nil
	case "false", "no", "off", "":
		return false, nil
	}
	n, err := parseInt(value)
	if err != nil {
		return false, fmt.Errorf("%q: %w", value, errBadBoolean)
	}
	return n != 0, nil
}

const (
	maxInt = 1<<31 - 1
	minInt = -1 << 31
)

func parseInt(value string) (int64, error) {
	text := strings.TrimLeft(value, cSpace)
	sign := ""
	if text != "" && (text[0] == char.Plus || text[0] == char.Minus) {
		sign, text = text[:1], text[1:]
	}
	base, digits := 10, text
	switch {
	case hasRadix(text, "xX", 16):
		base, digits = 16, text[2:]
	case hasRadix(text, "bB", 2):
		base, digits = 2, text[2:]
	case strings.HasPrefix(text, "0"):
		base = 8
	}
	end := 0
	for end < len(digits) && digitValue(digits[end]) < base {
		end++
	}
	if end == 0 {
		return 0, fmt.Errorf("%q: %w", value, errBadNumber)
	}
	n, err := strconv.ParseInt(sign+digits[:end], base, 64)
	if err != nil {
		return 0, fmt.Errorf("%q: %w", value, errBadNumber)
	}
	unit, ok := unitFactor(digits[end:])
	if !ok || n > maxInt/unit || n < minInt/unit {
		return 0, fmt.Errorf("%q: %w", value, errBadNumber)
	}
	return n * unit, nil
}

func hasRadix(text, letters string, base int) bool {
	return len(text) > 2 && text[0] == char.DigitZero && strings.IndexByte(letters, text[1]) >= 0 && digitValue(text[2]) < base
}

func digitValue(c byte) int {
	switch {
	case char.Digit(c):
		return int(c - char.DigitZero)
	case char.Lower(lower(c)):
		return int(lower(c)-'a') + 10
	}
	return 36
}

func unitFactor(unit string) (int64, bool) {
	switch strings.ToLower(unit) {
	case "":
		return 1, true
	case "k":
		return 1 << 10, true
	case "m":
		return 1 << 20, true
	case "g":
		return 1 << 30, true
	}
	return 0, false
}

type scanner struct {
	text string
	pos  int
	line int
	eof  bool
}

func (s *scanner) next() byte {
	if s.pos >= len(s.text) {
		s.eof = true
		return char.Newline
	}
	c := s.text[s.pos]
	s.pos++
	if c == char.CarriageReturn && s.pos < len(s.text) && s.text[s.pos] == char.Newline {
		c = char.Newline
		s.pos++
	}
	if c == char.Newline {
		s.line++
	}
	return c
}

func (s *scanner) section() (string, error) {
	var name strings.Builder
	for {
		c := s.next()
		switch {
		case c == char.RightBracket:
			if name.Len() == 0 {
				return "", errBadSection
			}
			return name.String(), nil
		case isSpace(c):
			return s.subsection(name.String())
		case c == char.Dot || isKeyChar(c):
			name.WriteByte(lower(c))
		default:
			return "", errBadSection
		}
	}
}

func (s *scanner) subsection(name string) (string, error) {
	c := s.next()
	for isSpace(c) {
		c = s.next()
	}
	if c != char.DoubleQuote || name == "" {
		return "", errBadSection
	}
	out := []byte(name + ".")
	for {
		c = s.next()
		if c == char.Backslash {
			c = s.next()
		} else if c == char.DoubleQuote {
			break
		}
		if c == char.Newline {
			return "", errBadSection
		}
		out = append(out, c)
	}
	if s.next() != char.RightBracket {
		return "", errBadSection
	}
	return string(out), nil
}

func (s *scanner) variable(first byte) (name, value string, hasValue bool, err error) {
	if !char.Letter(first) {
		return "", "", false, errBadVariable
	}
	var key strings.Builder
	key.WriteByte(lower(first))
	c := s.next()
	for isKeyChar(c) {
		key.WriteByte(lower(c))
		c = s.next()
	}
	for c == char.Space || c == char.Tab {
		c = s.next()
	}
	if c == char.Newline {
		return key.String(), "", false, nil
	}
	if c != char.Equals {
		return "", "", false, errBadVariable
	}
	value, err = s.value()
	return key.String(), value, true, err
}

func (s *scanner) value() (string, error) {
	var out strings.Builder
	quoted, comment := false, false
	spaces := 0
	for {
		c := s.next()
		if c == char.Newline {
			if quoted {
				return "", errOpenQuote
			}
			return out.String(), nil
		}
		if comment {
			continue
		}
		if isSpace(c) && !quoted {
			if out.Len() > 0 {
				spaces++
			}
			continue
		}
		if !quoted && (c == char.Semicolon || c == char.Hash) {
			comment = true
			continue
		}
		for ; spaces > 0; spaces-- {
			out.WriteByte(char.Space)
		}
		switch c {
		case char.Backslash:
			escaped, continued, err := s.escape()
			if err != nil {
				return "", err
			}
			if !continued {
				out.WriteByte(escaped)
			}
		case char.DoubleQuote:
			quoted = !quoted
		default:
			out.WriteByte(c)
		}
	}
}

func (s *scanner) escape() (byte, bool, error) {
	c := s.next()
	switch c {
	case char.Newline:
		return 0, true, nil
	case 't':
		return char.Tab, false, nil
	case 'b':
		return char.Backspace, false, nil
	case 'n':
		return char.Newline, false, nil
	case char.Backslash, char.DoubleQuote:
		return c, false, nil
	}
	return 0, false, errBadEscape
}

func isSpace(c byte) bool {
	return c == char.Space || c == char.Tab || c == char.CarriageReturn || c == char.VerticalTab || c == char.FormFeed
}

func isKeyChar(c byte) bool { return char.Letter(c) || char.Digit(c) || c == char.Minus }

func lower(c byte) byte {
	if char.Upper(c) {
		return c + 'a' - 'A'
	}
	return c
}
