package projection

import (
	"strings"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/testkit/scalingtest"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
)

func upper(_ string, _, _ int, text string) (string, bool) {
	return strings.ToUpper(text), true
}

func refuseQuotes(_ string, _, _ int, text string) (string, bool) {
	return text, !strings.Contains(text, "'")
}

func build(t *testing.T) (string, *Map) {
	t.Helper()
	host := "<<ab%cd>> [é f]"
	b := NewBuilder(host)
	b.Opaque(0, 2, "")
	b.Region(upper)
	b.Opaque(2, 2, "(")
	b.Verbatim(2, 4)
	b.Escape(4, 5, "x")
	b.Verbatim(5, 7)
	b.Opaque(7, 9, "")
	b.Region(refuseQuotes)
	b.Opaque(10, 11, "$$")
	b.Verbatim(11, len(host)-1)
	b.Opaque(len(host), len(host), ")")
	return host, b.Map()
}

func TestMapText(t *testing.T) {
	t.Parallel()

	_, m := build(t)
	if want := "(abxcd$$é f)"; m.Text() != want {
		t.Fatalf("Text() = %q, want %q", m.Text(), want)
	}
}

func TestHostOffset(t *testing.T) {
	t.Parallel()

	host, m := build(t)
	for _, tt := range []struct {
		proj ProjOffset
		host HostOffset
	}{
		{0, 2},
		{1, 2},
		{2, 3},
		{3, 4},
		{4, 5},
		{6, 10},
		{7, 10},
		{8, 11},
		{ProjOffset(len(m.Text()) - 1), HostOffset(len(host))},
		{ProjOffset(len(m.Text())), HostOffset(len(host))},
	} {
		if got := m.HostOffset(tt.proj); got != tt.host {
			t.Errorf("HostOffset(%d) = %d, want %d", tt.proj, got, tt.host)
		}
	}
}

func TestOffset(t *testing.T) {
	t.Parallel()

	host, m := build(t)
	for _, tt := range []struct {
		host   HostOffset
		proj   ProjOffset
		inside bool
	}{
		{0, 0, false},
		{2, 1, true},
		{4, 3, true},
		{5, 4, true},
		{7, 6, true},
		{8, 6, false},
		{1, 0, false},
		{9, 6, false},
		{10, 6, false},
		{11, 8, true},
		{HostOffset(len(host) - 1), ProjOffset(len(m.Text()) - 1), true},
		{HostOffset(len(host)), ProjOffset(len(m.Text())), false},
	} {
		got, inside := m.Offset(tt.host)
		if got != tt.proj || inside != tt.inside {
			t.Errorf("Offset(%d) = %d, %v, want %d, %v", tt.host, got, inside, tt.proj, tt.inside)
		}
	}
}

func TestEdit(t *testing.T) {
	t.Parallel()

	host, m := build(t)
	for _, tt := range []struct {
		name string
		edit textedit.Edit
		want string
		ok   bool
	}{
		{"replace inside a verbatim span", textedit.Edit{Start: 1, End: 2, NewText: "q"}, "<<Qb%cd>> [é f]", true},
		{"replace a whole escape", textedit.Edit{Start: 2, End: 4, NewText: "yz"}, "<<aYZcd>> [é f]", true},
		{"replace part of an escape", textedit.Edit{Start: 3, End: 3, NewText: "y"}, "<<abY%cd>> [é f]", true},
		{"insert at the end of a region", textedit.Edit{Start: 6, End: 6, NewText: "!"}, "<<ab%cd!>> [é f]", true},
		{"unchanged ends are trimmed", textedit.Edit{Start: 1, End: 6, NewText: "abQcd"}, "<<abQcd>> [é f]", true},
		{"trimming keeps whole runes", textedit.Edit{Start: 8, End: 10, NewText: "è"}, "<<ab%cd>> [è f]", true},
		{"the second region uses its own encoder", textedit.Edit{Start: 11, End: 12, NewText: "g"}, "<<ab%cd>> [é g]", true},
		{"its encoder can refuse", textedit.Edit{Start: 10, End: 11, NewText: "'"}, "", false},
		{"a synthetic start", textedit.Edit{Start: 0, End: 0, NewText: "x"}, "", false},
		{"across a placeholder", textedit.Edit{Start: 5, End: 9, NewText: "x"}, "", false},
		{"across two regions", textedit.Edit{Start: 4, End: 9, NewText: "x"}, "", false},
	} {
		got, ok := m.Edit(tt.edit)
		if ok != tt.ok {
			t.Errorf("%s: Edit(%+v) ok = %v, want %v", tt.name, tt.edit, ok, tt.ok)
			continue
		}
		if ok {
			if applied := textedit.Apply(host, []textedit.Edit{got}); applied != tt.want {
				t.Errorf("%s: applying %+v gives %q, want %q", tt.name, got, applied, tt.want)
			}
		}
	}
	if _, ok := m.Edits([]textedit.Edit{{Start: 1, End: 2, NewText: "q"}, {Start: 0, End: 0, NewText: "x"}}); ok {
		t.Error("Edits maps a group in which one edit has no place in the host")
	}
}

func TestBuilderRejectsDisorder(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name  string
		build func(b *Builder)
	}{
		{"backwards", func(b *Builder) {
			b.Region(upper)
			b.Verbatim(2, 3)
			b.Verbatim(0, 1)
		}},
		{"before a region", func(b *Builder) { b.Verbatim(0, 1) }},
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: the builder accepted it", tt.name)
				}
			}()
			tt.build(NewBuilder("abc"))
		}()
	}
}

func TestOnlyStandIn(t *testing.T) {
	t.Parallel()

	const host = "aa ${x} bb"
	b := NewBuilder(host)
	b.Region(keep)
	b.Script()
	b.Verbatim(0, 3)
	b.Placeholder(3, 7)
	b.Verbatim(7, len(host))
	m := b.Map()
	at := strings.Index(m.Text(), Dynamic)
	for _, tt := range []struct {
		start, end int
		want       bool
	}{
		{at, at + len(Dynamic), true},
		{0, at + len(Dynamic), false},
		{at, len(m.Text()), false},
		{0, 2, false},
	} {
		if got := m.OnlyStandIn(ProjOffset(tt.start), ProjOffset(tt.end)); got != tt.want {
			t.Errorf("OnlyStandIn(%d, %d) over %q = %v, want %v", tt.start, tt.end, m.Text(), got, tt.want)
		}
	}
}

func TestOnlyASourcedScriptReadsAsSourced(t *testing.T) {
	t.Parallel()

	host := "one two three"
	b := NewBuilder(host)
	b.Region(upper)
	b.Script()
	b.Verbatim(0, 4)
	b.SourcedScript()
	b.Verbatim(4, 8)
	b.Script()
	b.Verbatim(8, len(host))
	m := b.Map()
	for _, tt := range []struct {
		at   ProjOffset
		want bool
	}{{0, false}, {3, false}, {4, true}, {7, true}, {8, false}, {ProjOffset(len(host)), false}} {
		if got := m.Sourced(tt.at); got != tt.want {
			t.Errorf("Sourced(%d) = %v, want %v", tt.at, got, tt.want)
		}
	}
}

func indentedLines(host string, lines ...[2]int) *Map {
	b := NewBuilder(host)
	b.StandIn("__hole__")
	b.Region(func(_ string, _, _ int, text string) (string, bool) {
		return strings.ReplaceAll(text, "\n", "\n  "), true
	})
	for _, line := range lines {
		b.Indent(line[0], line[0]+2)
		b.Verbatim(line[0]+2, line[1])
	}
	return b.Map()
}

func TestEditAcrossStrippedIndentation(t *testing.T) {
	t.Parallel()

	const host = "  a\n  b\n  c\n"
	m := indentedLines(host, [2]int{0, 4}, [2]int{4, 8}, [2]int{8, 12})
	if got, want := m.Text(), "a\nb\nc\n"; got != want {
		t.Fatalf("text = %q, want %q", got, want)
	}
	for _, tt := range []struct {
		name string
		edit textedit.Edit
		want string
	}{
		{"a whole line goes with its indentation", textedit.Edit{Start: 2, End: 4}, "  a\n  c\n"},
		{"two whole lines", textedit.Edit{Start: 0, End: 4}, "  c\n"},
		{"lines joined lose the indentation between them", textedit.Edit{Start: 1, End: 2}, "  ab\n  c\n"},
		{"a replacement across lines indents what it writes", textedit.Edit{Start: 0, End: 3, NewText: "x\ny"}, "  x\n  y\n  c\n"},
		{"a replacement ending a line keeps one indent", textedit.Edit{Start: 2, End: 4, NewText: "x\ny\n"}, "  a\n  x\n  y\n  c\n"},
		{"a line inserted between two", textedit.Edit{Start: 2, End: 2, NewText: "x\n"}, "  a\n  x\n  b\n  c\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			edit, ok := m.Edit(tt.edit)
			if !ok {
				t.Fatalf("Edit(%+v) was refused", tt.edit)
			}
			if got := textedit.Apply(host, []textedit.Edit{edit}); got != tt.want {
				t.Errorf("host = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestEditRefusesToWriteAStandIn(t *testing.T) {
	t.Parallel()

	const host = "${v} a"
	b := NewBuilder(host)
	b.StandIn("__hole__")
	b.Region(func(_ string, _, _ int, text string) (string, bool) { return text, true })
	b.Placeholder(0, 4)
	b.Verbatim(4, 6)
	m := b.Map()
	if got, want := m.Text(), "__hole__ a"; got != want {
		t.Fatalf("text = %q, want %q", got, want)
	}
	if edit, ok := m.Edit(textedit.Edit{Start: 9, End: 10, NewText: "__hole__"}); ok {
		t.Errorf("a stand-in was written as %+v", edit)
	}
	if _, ok := m.Edit(textedit.Edit{Start: 0, End: 10, NewText: "__hole__ b"}); !ok {
		t.Error("an edit that keeps the stand-in where it is was refused")
	}
}

func TestEditsJudgeTheWholeSet(t *testing.T) {
	t.Parallel()

	host := "aa\nbb\n"
	strict := func(_ string, edits []textedit.Edit) bool { return len(edits) < 2 }
	b := NewBuilder(host)
	b.Enter(NewRegion(func(_ string, _, _ int, text string) (string, bool) { return text, true }, strict))
	b.Verbatim(0, len(host))
	m := b.Map()
	one := textedit.Edit{Start: 0, End: 2, NewText: "x"}
	two := textedit.Edit{Start: 3, End: 5, NewText: "y"}
	if _, ok := m.Edits([]textedit.Edit{one}); !ok {
		t.Error("one edit was refused")
	}
	if _, ok := m.Edit(two); !ok {
		t.Error("the other edit was refused")
	}
	if got, ok := m.Edits([]textedit.Edit{one, two}); ok {
		t.Errorf("the set was mapped to %+v though the region does not settle under it", got)
	}
}

func TestEditsOfManyRegionsTakeLinearTime(t *testing.T) {
	scalingtest.Linear(t, "writing back an edit per region", 200, func(n int) func() {
		b := NewBuilder(strings.Repeat("a\n", n))
		edits := make([]textedit.Edit, n)
		for i := range n {
			b.Region(upper)
			b.Verbatim(2*i, 2*i+2)
			edits[i] = textedit.Edit{Start: 2 * i, End: 2*i + 1, NewText: "b"}
		}
		m := b.Map()
		if written, ok := m.Edits(edits); !ok || len(written) != n {
			t.Fatalf("%d edits written back (%t), want %d", len(written), ok, n)
		}
		return func() { m.Edits(edits) }
	})
}
