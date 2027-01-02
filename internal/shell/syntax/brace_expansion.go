// Copyright (c) 2018, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import (
	"fmt"
	"iter"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/stubbedev/shell-lsp/internal/text/char"
)

// maxBraceWords limits how many words one word may expand to, so that a word
// like {1..1000000} works, while one like {1..10}{1..10000000} fails quickly.
const maxBraceWords = 1 << 20

// ExpandBraces performs brace expansion on a word, given that it contains any
// [BraceExp] parts. For example, the word with a brace expansion
// "foo{bar,baz}" will return two literal words, "foobar" and "foobaz".
//
// The iteration yields an error and stops if the total expansion is too
// large, including combinatorial blow-ups across multiple brace expansions
// like {1..100}{1..100}{1..100}.
//
// Note that the resulting words may share word parts.
func ExpandBraces(word *Word) iter.Seq2[*Word, error] {
	return func(yield func(*Word, error) bool) {
		count := 0
		expandBraces(nil, word.Parts, nil, 0, func(w *Word, err error) bool {
			if err != nil {
				yield(nil, err)
				return false
			}
			count++
			if count > maxBraceWords {
				yield(nil, fmt.Errorf(msgBraceWords, maxBraceWords))
				return false
			}
			return yield(w, nil)
		})
	}
}

// maxBraceDepth is how many brace expansions may apply to each word,
// nested like {a,{b,c}} or in a row like {a,b}{c,d},
// so that a long word cannot overflow the Go stack.
// [SplitBraces] splits one level deeper, so that this error is reported.
const maxBraceDepth = 10_000

// braceRest is a linked list of the word parts left to expand
// after the brace expansions currently being expanded.
type braceRest struct {
	parts []WordPart
	next  *braceRest
}

// expandBraces yields each fully-expanded word made of prefix,
// followed by the expansions of parts and rest.
// It returns false if iteration should stop.
//
// Siblings share the backing array of prefix, so that building each word
// takes time proportional to its length rather than to its depth.
func expandBraces(prefix, parts []WordPart, rest *braceRest, depth int, yield func(*Word, error) bool) bool {
	// Find the next brace expansion, moving the parts before it to prefix.
	var br *BraceExp
	for {
		i := slices.IndexFunc(parts, func(wp WordPart) bool {
			brace, ok := wp.(*BraceExp)
			br = brace
			return ok
		})
		if i >= 0 {
			prefix = append(prefix, parts[:i]...)
			if len(parts) > i+1 {
				rest = &braceRest{parts: parts[i+1:], next: rest}
			}
			break
		}
		prefix = append(prefix, parts...)
		if rest == nil {
			return yield(&Word{Parts: slices.Clone(prefix)}, nil)
		}
		parts, rest = rest.parts, rest.next
	}
	if depth >= maxBraceDepth {
		yield(nil, fmt.Errorf(msgBraceDepth, maxBraceDepth))
		return false
	}
	expand := func(elem ...WordPart) bool {
		return expandBraces(prefix, elem, rest, depth+1, yield)
	}
	if br.Sequence {
		return braceSequence(br, func(lit *Lit) bool { return expand(lit) })
	}
	for _, elem := range br.Elems {
		if !expand(elem.Parts...) {
			return false
		}
	}
	return true
}

// braceSequence yields each element of a sequence brace expansion like {1..9},
// returning false if iteration should stop.
func braceSequence(br *BraceExp, yield func(*Lit) bool) bool {
	fromLit := br.Elems[0].Lit()
	toLit := br.Elems[1].Lit()

	chars := false
	// ParseInt with bit size 64 to ensure consistent behavior on 32-bit platforms.
	from, err1 := strconv.ParseInt(fromLit, 10, 64)
	to, err2 := strconv.ParseInt(toLit, 10, 64)
	if err1 != nil || err2 != nil {
		chars = true
		from = int64(fromLit[0])
		to = int64(toLit[0])
	}
	// Endpoints with leading zeros pad all results to the
	// widest endpoint, e.g. {01..10} gives 01 02 [...] 09 10.
	width := 0
	if !chars && (hasLeadingZeros(fromLit) || hasLeadingZeros(toLit)) {
		width = max(len(fromLit), len(toLit))
	}
	upward := from <= to
	step := uint64(1)
	if len(br.Elems) > 2 {
		// ParseInt with bit size 64 to ensure consistent behavior on 32-bit platforms.
		n, _ := strconv.ParseInt(br.Elems[2].Lit(), 10, 64)
		// Only the absolute value of the step matters.
		if n < 0 {
			step = -uint64(n)
		} else if n > 0 {
			step = uint64(n)
		}
	}
	for n := from; ; {
		lit := &Lit{}
		switch {
		case chars:
			// Character sequences step over single bytes, so every value fits
			// in a rune; keep any other value as utf8.RuneError.
			lit.Value = string(byteRune(n))
		case width > 0:
			lit.Value = fmt.Sprintf(paddedNumber, width, n)
		default:
			lit.Value = strconv.FormatInt(n, 10)
		}
		if !yield(lit) {
			return false
		}
		// Stop before stepping past the end, which may overflow.
		if upward {
			if uint64(to)-uint64(n) < step {
				return true
			}
			n += int64(step)
		} else {
			if uint64(n)-uint64(to) < step {
				return true
			}
			n -= int64(step)
		}
	}
}

func hasLeadingZeros(s string) bool {
	s = strings.TrimPrefix(s, TextMinus)
	return len(s) > 1 && s[0] == char.DigitZero
}

func byteRune(n int64) rune {
	if n < 0 || n > utf8.MaxRune {
		return utf8.RuneError
	}
	return rune(n)
}
