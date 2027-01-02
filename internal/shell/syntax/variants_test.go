package syntax

import (
	"math/bits"

	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
)

const langVariantsCount = 6

func langCount(l dialect.Language) int {
	return bits.OnesCount32(uint32(l))
}

func langIndex(l dialect.Language) int {
	return bits.TrailingZeros32(uint32(l))
}

var langLazyParamExp = dialect.LazyParamExpansion.Languages()
