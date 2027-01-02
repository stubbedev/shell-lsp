package syntax

import (
	"math/bits"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
)

const langVariantsCount = 9

func langCount(l dialect.Language) int {
	return bits.OnesCount32(uint32(l))
}

// withPOSIXReading adds [dialect.LangAsPOSIX] to a set with [dialect.LangBash],
// whose expectations they share unless the set or a later option names any.
func withPOSIXReading(langs dialect.Language) dialect.Language {
	if dialect.LangBash.In(langs) && langs&dialect.LangAsPOSIX == 0 {
		return langs | dialect.LangAsPOSIX
	}
	return langs
}

func langIndex(l dialect.Language) int {
	return bits.TrailingZeros32(uint32(l))
}

var langLazyParamExp = dialect.LazyParamExpansion.Languages()
