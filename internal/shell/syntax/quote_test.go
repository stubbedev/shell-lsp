// Copyright (c) 2021, Daniel Martí <mvdan@mvdan.cc>
// See LICENSE for licensing information

package syntax

import (
	"testing"

	"github.com/go-quicktest/qt"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
)

func TestQuote(t *testing.T) {
	t.Parallel()
	tests := [...]struct {
		str  string
		lang dialect.Language
		want any
	}{
		{"", dialect.LangBash, `''`},
		{"foo", dialect.LangBash, `foo`},
		{"if", dialect.LangBash, `'if'`},
		{"elif", dialect.LangBash, `'elif'`},
		{"repeat", dialect.LangBash, `repeat`},
		{"repeat", dialect.LangZsh, `'repeat'`},
		{"end", dialect.LangBash, `end`},
		{"end", dialect.LangZsh, `'end'`},
		{"typeset", dialect.LangBash, `typeset`},
		{"typeset", dialect.LangZsh, `typeset`},
		{"a]b", dialect.LangBash, `'a]b'`},
		{"a}b", dialect.LangBash, `'a}b'`},
		{"\a", dialect.LangBash, `$'\a'`},
		{"\b", dialect.LangBash, `$'\b'`},
		{"\f", dialect.LangBash, `$'\f'`},
		{"\n", dialect.LangBash, `$'\n'`},
		{"\r", dialect.LangBash, `$'\r'`},
		{"\t", dialect.LangBash, `$'\t'`},
		{"\v", dialect.LangBash, `$'\v'`},
		{"null\x00", dialect.LangBash, &QuoteError{4, quoteErrNull}},
		{"posix\x1b", dialect.LangPOSIX, &QuoteError{5, quoteErrPOSIX}},
		{"posix\n", dialect.LangPOSIX, &QuoteError{5, quoteErrPOSIX}},
		{"mksh16\U00086199", dialect.LangMirBSDKorn, &QuoteError{6, quoteErrMksh}},
		{"\x1b\x1caaa", dialect.LangBash, `$'\x1b\x1caaa'`},
		{"\x1b\x1caaa", dialect.LangMirBSDKorn, `$'\x1b\x1c'$'aaa'`},
		{"\x1b\x1caaa", dialect.LangKsh93, `$'\x1b\x1c'$'aaa'`},
		{"\xe200", dialect.LangKsh93, `$'\xe2'$'00'`},
		{"\xe70", dialect.LangMirBSDKorn, `$'\xe7'$'0'`},
		{"\xe70", dialect.LangKsh93, `$'\xe7'$'0'`},
		{"\xe7q", dialect.LangKsh93, `$'\xe7q'`},
		{"\xff\x00", dialect.LangBash, &QuoteError{1, quoteErrNull}},
	}

	for _, test := range tests {
		t.Run("", func(t *testing.T) {
			t.Parallel()

			got, gotErr := Quote(test.str, test.lang)
			switch want := test.want.(type) {
			case string:
				qt.Assert(t, qt.Equals(got, want))
				qt.Assert(t, qt.IsNil(gotErr))
			case *QuoteError:
				qt.Assert(t, qt.Equals(got, ""))
				qt.Assert(t, qt.DeepEquals(gotErr, error(want)))
			default:
				t.Fatalf("unexpected type: %T", want)
			}
		})
	}
}
