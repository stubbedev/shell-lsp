package hadolint

import (
	"slices"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/check/hostcheck"
	"github.com/stubbedev/shell-lsp/internal/host/dockerfile"
	"github.com/stubbedev/shell-lsp/internal/host/hcl/bake"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

func mustCode(text string) finding.Code {
	code, err := finding.ParseCode(text)
	if err != nil {
		panic(err)
	}
	return code
}

var aliases = map[finding.Code][]finding.Code{
	mustCode("DL1000"): {hostcheck.CodeDockerSyntax, hostcheck.CodeDockerUnknownInstruction, hostcheck.CodeDockerUnknownFlag},
	mustCode("DL3000"): {hostcheck.CodeDockerWorkdirRelative},
	mustCode("DL3012"): {hostcheck.CodeDockerMultipleInstructions},
	mustCode("DL3022"): {hostcheck.CodeDockerUnknownStage},
	mustCode("DL3023"): {hostcheck.CodeDockerStageUsedBeforeDefinition},
	mustCode("DL3024"): {hostcheck.CodeDockerDuplicateStage},
	mustCode("DL3025"): {hostcheck.CodeDockerJSONArgsRecommended},
	mustCode("DL3029"): {hostcheck.CodeDockerConstantPlatform},
	mustCode("DL3043"): {hostcheck.CodeDockerSyntax},
	mustCode("DL3061"): {hostcheck.CodeDockerSyntax},
	mustCode("DL4000"): {hostcheck.CodeDockerMaintainerDeprecated},
	mustCode("DL4003"): {hostcheck.CodeDockerMultipleInstructions},
	mustCode("DL4004"): {hostcheck.CodeDockerMultipleInstructions},
}

func Covered(code finding.Code) []finding.Code { return slices.Clone(aliases[code]) }

func expand(codes []finding.Code) []finding.Code {
	out := slices.Clone(codes)
	for _, code := range codes {
		out = append(out, aliases[code]...)
	}
	return out
}

type scoped struct {
	span  textspan.Span
	codes []finding.Code
}

type Suppression struct {
	global    []finding.Code
	scoped    []scoped
	overrides map[finding.Code]finding.Severity
}

func NewSuppression(f *dockerfile.File, cfg Config, contexts bake.Contexts) Suppression {
	s := Suppression{global: expand(cfg.Ignored), overrides: map[finding.Code]finding.Severity{}, scoped: namedContextCopies(f, contexts)}
	for code, severity := range cfg.Overrides {
		for _, c := range expand([]finding.Code{code}) {
			s.overrides[c] = severity
		}
	}
	if cfg.DisableIgnorePragma {
		return s
	}
	for _, p := range f.Pragmas() {
		switch p.Kind {
		case dockerfile.PragmaGlobalIgnore:
			s.global = append(s.global, expand(p.Codes)...)
		case dockerfile.PragmaIgnore:
			next := lineAfter(f.Text, p.Span.End)
			for _, in := range f.Instructions {
				if lineStart(f.Text, in.Span.Start) == next {
					s.scoped = append(s.scoped, scoped{span: in.Span, codes: expand(p.Codes)})
				}
			}
		case dockerfile.PragmaShell:
		}
	}
	return s
}

func (s Suppression) Apply(findings []finding.Finding, hostOffset func(int) int) []finding.Finding {
	out := make([]finding.Finding, 0, len(findings))
	for _, f := range findings {
		at := hostOffset(f.Span.Start)
		if slices.Contains(s.global, f.Code) || slices.ContainsFunc(s.scoped, func(sc scoped) bool {
			return sc.span.Start <= at && at < sc.span.End && slices.Contains(sc.codes, f.Code)
		}) {
			continue
		}
		if severity, ok := s.overrides[f.Code]; ok {
			f.Severity = severity
		}
		out = append(out, f)
	}
	return out
}

func namedContextCopies(f *dockerfile.File, contexts bake.Contexts) []scoped {
	var out []scoped
	for _, in := range f.Instructions {
		if from, _, named := copiedContext(in, contexts); named {
			out = append(out, scoped{span: from.Span, codes: []finding.Code{hostcheck.CodeDockerUnknownStage}})
		}
	}
	return out
}

func copiedContext(in *dockerfile.Instruction, contexts bake.Contexts) (dockerfile.Word, []bake.Value, bool) {
	if in.Name != "COPY" {
		return dockerfile.Word{}, nil, false
	}
	for _, flag := range in.Flags {
		if flag.Name.Text != stageCopyKey || flag.Value == nil {
			continue
		}
		ref, valid := dockerfile.ParseReference(flag.Value.Text)
		if values, named := contexts[ref.ContextName()]; valid && named {
			return *flag.Value, values, true
		}
	}
	return dockerfile.Word{}, nil, false
}
