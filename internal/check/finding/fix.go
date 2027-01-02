package finding

import (
	"slices"

	"github.com/stubbedev/shell-lsp/internal/text/textedit"
)

type Safety uint8

const (
	Safe Safety = iota + 1
	Review
)

type Fix struct {
	Title  string
	Safety Safety
	Edits  []textedit.Edit
}

func SafeFix(title string, edits ...textedit.Edit) Fix {
	return Fix{Title: title, Safety: Safe, Edits: edits}
}

func ReviewFix(title string, edits ...textedit.Edit) Fix {
	return Fix{Title: title, Safety: Review, Edits: edits}
}

func AutoFix(fixes []Fix) (Fix, bool) {
	i := slices.IndexFunc(fixes, func(f Fix) bool { return f.Safety == Safe })
	if i < 0 {
		return Fix{}, false
	}
	return fixes[i], true
}

func SafeEdits(fixSets [][]Fix) []textedit.Edit {
	chosen := make([]Fix, 0, len(fixSets))
	for _, fixes := range fixSets {
		if fix, ok := AutoFix(fixes); ok {
			chosen = append(chosen, fix)
		}
	}
	return MergedEdits(chosen)
}

func FindingsSafeEdits(findings []Finding) []textedit.Edit {
	fixSets := make([][]Fix, len(findings))
	for i, f := range findings {
		fixSets[i] = f.Fixes
	}
	return SafeEdits(fixSets)
}

func MergedEdits(fixes []Fix) []textedit.Edit {
	groups := make([][]textedit.Edit, len(fixes))
	for i, fix := range fixes {
		groups[i] = fix.Edits
	}
	return textedit.NonOverlapping(groups)
}
