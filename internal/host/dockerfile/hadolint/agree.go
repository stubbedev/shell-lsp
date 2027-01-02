package hadolint

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/hostcheck"
	"github.com/stubbedev/shell-lsp/internal/host/dockerfile"
)

type Reported struct {
	Code string
	Line int
}

var aliasedBy = sync.OnceValue(func() map[finding.Code][]finding.Code {
	out := map[finding.Code][]finding.Code{}
	for _, dl := range slices.Sorted(maps.Keys(aliases)) {
		for _, sl := range aliases[dl] {
			out[sl] = append(out[sl], dl)
		}
	}
	return out
})

var replacedBy = map[string]string{"CMD": "DL4003", "ENTRYPOINT": "DL4004", "HEALTHCHECK": "DL3012"}

func instructionAt(f *dockerfile.File, offset int) *dockerfile.Instruction {
	for _, in := range f.Instructions {
		if in.Span.Start <= offset && offset < max(in.Span.End, in.Span.Start+1) {
			return in
		}
	}
	return nil
}

func reportedAs(f *dockerfile.File, found finding.Finding, in *dockerfile.Instruction) (finding.Code, bool) {
	if found.Code.Hadolint() {
		return found.Code, true
	}
	codes := aliasedBy()[found.Code]
	pick := func(text string) (finding.Code, bool) {
		code := mustCode(text)
		return code, slices.Contains(codes, code)
	}
	switch {
	case len(codes) == 0:
		return 0, false
	case len(codes) == 1:
		return codes[0], true
	case in == nil:
		return pick("DL1000")
	case found.Code == hostcheck.CodeDockerMultipleInstructions:
		return pick(replacedBy[in.Name])
	case in.Name == "ONBUILD":
		return pick("DL3043")
	case slices.Contains(f.Preamble(), in):
		return pick("DL3061")
	}
	return pick("DL1000")
}

func lineOf(text string, offset int) int { return strings.Count(text[:offset], "\n") + 1 }

func Keys(f *dockerfile.File, findings []finding.Finding) []string {
	set := map[string]bool{}
	for _, found := range findings {
		in := instructionAt(f, found.Span.Start)
		code, ok := reportedAs(f, found, in)
		if !ok {
			continue
		}
		offset := found.Span.Start
		if in != nil {
			offset = in.Span.Start
		}
		set[code.String()+" "+strconv.Itoa(lineOf(f.Text, offset))] = true
	}
	return slices.Sorted(maps.Keys(set))
}

func ReportedKeys(reported []Reported) []string {
	set := map[string]bool{}
	for _, r := range reported {
		if strings.HasPrefix(r.Code, "DL") {
			set[r.Code+" "+strconv.Itoa(r.Line)] = true
		}
	}
	return slices.Sorted(maps.Keys(set))
}

func Disagreements(f *dockerfile.File, reported []Reported, findings []finding.Finding) []string {
	theirs, ours := ReportedKeys(reported), Keys(f, findings)
	var out []string
	for _, k := range theirs {
		if !slices.Contains(ours, k) {
			out = append(out, fmt.Sprintf("Hadolint reports %s, but the analysis does not", k))
		}
	}
	for _, k := range ours {
		if !slices.Contains(theirs, k) {
			out = append(out, fmt.Sprintf("the analysis reports %s, but Hadolint does not", k))
		}
	}
	return out
}
