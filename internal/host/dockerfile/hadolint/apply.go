package hadolint

import (
	"slices"
	"sort"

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

// scopes holds spans in the order of the file, none of which overlap.
type scopes []scoped

func (s scopes) hides(at int, code finding.Code) bool {
	i := sort.Search(len(s), func(i int) bool { return s[i].span.End > at })
	return i < len(s) && s[i].span.Start <= at && slices.Contains(s[i].codes, code)
}

type Suppression struct {
	global    map[finding.Code]bool
	pragmas   scopes
	copies    scopes
	overrides map[finding.Code]finding.Severity
}

func NewSuppression(f *dockerfile.File, cfg Config, contexts bake.Contexts) Suppression {
	s := Suppression{global: map[finding.Code]bool{}, overrides: map[finding.Code]finding.Severity{}, copies: namedContextCopies(f, contexts)}
	s.ignore(cfg.Ignored)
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
			s.ignore(p.Codes)
		case dockerfile.PragmaIgnore:
			next := lineAfter(f.Text, p.Span.End)
			i := sort.Search(len(f.Instructions), func(i int) bool { return f.Instructions[i].Span.Start >= next })
			if i < len(f.Instructions) && lineStart(f.Text, f.Instructions[i].Span.Start) == next {
				s.pragmas = append(s.pragmas, scoped{span: f.Instructions[i].Span, codes: expand(p.Codes)})
			}
		case dockerfile.PragmaShell:
		}
	}
	return s
}

func (s Suppression) ignore(codes []finding.Code) {
	for _, code := range expand(codes) {
		s.global[code] = true
	}
}

func (s Suppression) Apply(findings []finding.Finding, hostOffset func(int) int) []finding.Finding {
	out := make([]finding.Finding, 0, len(findings))
	for _, f := range findings {
		at := hostOffset(f.Span.Start)
		if s.global[f.Code] || s.pragmas.hides(at, f.Code) || s.copies.hides(at, f.Code) {
			continue
		}
		if severity, ok := s.overrides[f.Code]; ok {
			f.Severity = severity
		}
		out = append(out, f)
	}
	return out
}

func namedContextCopies(f *dockerfile.File, contexts bake.Contexts) scopes {
	var out scopes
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
