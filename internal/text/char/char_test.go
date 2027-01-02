package char

import "testing"

func TestClasses(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		class   string
		in      func(byte) bool
		members string
	}{
		{"Digit", Digit[byte], "0123456789"},
		{"NonZeroDigit", NonZeroDigit[byte], "123456789"},
		{"OctalDigit", OctalDigit[byte], "01234567"},
		{"HexDigit", HexDigit[byte], "0123456789abcdefABCDEF"},
		{"LowerHexDigit", LowerHexDigit[byte], "0123456789abcdef"},
		{"Lower", Lower[byte], lower},
		{"Upper", Upper[byte], upper},
		{"Letter", Letter[byte], lower + upper},
		{"Alnum", Alnum[byte], lower + upper + "0123456789"},
		{"LowerOrDigit", LowerOrDigit[byte], lower + "0123456789"},
		{"NameStart", NameStart[byte], lower + upper + "_"},
		{"NameChar", NameChar[byte], lower + upper + "_0123456789"},
		{"Blank", Blank[byte], " \t"},
	} {
		want := map[byte]bool{}
		for i := range len(tt.members) {
			want[tt.members[i]] = true
		}
		for c := range 256 {
			if got := tt.in(byte(c)); got != want[byte(c)] {
				t.Errorf("%s(%q) = %v, want %v", tt.class, byte(c), got, want[byte(c)])
			}
		}
	}
}

const (
	lower = "abcdefghijklmnopqrstuvwxyz"
	upper = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
)
