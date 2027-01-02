package docstore

import (
	"sort"
	"sync"
	"unicode/utf8"
)

const (
	unitBlock   = 512
	countedSpan = 2 * unitBlock
)

// unitTable says how many code units precede every block of a text, so that a
// position far into a long line is found without counting the line. It is built
// by the first such position, since most lines are short.
type unitTable struct {
	once   sync.Once
	blocks []unitMark
}

type unitMark struct {
	offset       int
	utf16, utf32 uint32
}

func (m unitMark) units(enc Encoding) uint32 {
	if enc == EncodingUTF16 {
		return m.utf16
	}
	return m.utf32
}

func (t *unitTable) marks(text string) []unitMark {
	t.once.Do(func() {
		t.blocks = make([]unitMark, 1, len(text)/unitBlock+1)
		var at unitMark
		for at.offset < len(text) {
			if at.offset >= t.blocks[len(t.blocks)-1].offset+unitBlock {
				t.blocks = append(t.blocks, at)
			}
			r, size := utf8.DecodeRuneInString(text[at.offset:])
			at.offset += size
			at.utf16 += codeUnits(r, size, EncodingUTF16)
			at.utf32 += codeUnits(r, size, EncodingUTF32)
		}
	})
	return t.blocks
}

func (t *unitTable) before(text string, offset int, enc Encoding) uint32 {
	marks := t.marks(text)
	mark := marks[sort.Search(len(marks), func(i int) bool { return marks[i].offset > offset })-1]
	return mark.units(enc) + enc.Units(text[mark.offset:offset])
}

func (d *Document) unitsBetween(start, offset int, enc Encoding) uint32 {
	switch {
	case d.nonASCII == 0 || enc == EncodingUTF8:
		return uint32(offset - start) //nolint:gosec // both index into text
	case offset-start <= countedSpan:
		return enc.Units(d.text[start:offset])
	}
	return d.units.before(d.text, offset, enc) - d.units.before(d.text, start, enc)
}

func (d *Document) offsetAfter(start, end int, units uint32, enc Encoding) int {
	if d.nonASCII == 0 {
		return min(start+int(units), end)
	}
	offset := start
	if enc != EncodingUTF8 && end-start > countedSpan {
		target := uint64(d.units.before(d.text, start, enc)) + uint64(units)
		marks := d.units.marks(d.text)
		if i := sort.Search(len(marks), func(i int) bool { return marks[i].offset > end || uint64(marks[i].units(enc)) > target }); i > 0 && marks[i-1].offset > start {
			offset, units = marks[i-1].offset, uint32(target-uint64(marks[i-1].units(enc))) //nolint:gosec // the block starts after start, so at most units are left
		}
	}
	var passed uint32
	for offset < end {
		r, size := utf8.DecodeRuneInString(d.text[offset:end])
		if passed += codeUnits(r, size, enc); passed > units {
			break
		}
		offset += size
	}
	return offset
}
