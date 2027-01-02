package syntax

import (
	"math/bits"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
)

const langVariantsCount = 7

func langCount(l dialect.Language) int {
	return bits.OnesCount32(uint32(l))
}

// withPOSIXReading adds [dialect.LangBashPOSIX] to a set with [dialect.LangBash],
// whose expectations it shares unless a later option names it.
func withPOSIXReading(langs dialect.Language) dialect.Language {
	if dialect.LangBash.In(langs) {
		return langs | dialect.LangBashPOSIX
	}
	return langs
}

func langIndex(l dialect.Language) int {
	return bits.TrailingZeros32(uint32(l))
}

var langLazyParamExp = dialect.LazyParamExpansion.Languages()
