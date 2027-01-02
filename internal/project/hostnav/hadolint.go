package hostnav

import (
	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/host"
	"github.com/stubbedev/shell-lsp/internal/host/dockerfile"
	"github.com/stubbedev/shell-lsp/internal/host/dockerfile/hadolint"
	"github.com/stubbedev/shell-lsp/internal/host/hcl/bake"
	"github.com/stubbedev/shell-lsp/internal/project/workspace"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

type Hadolint struct {
	file        *workspace.File
	dockerfile  *dockerfile.File
	config      hadolint.Config
	contexts    bake.Contexts
	suppression hadolint.Suppression
	embedded    []embeddedDockerfile
}

// MayHoldDockerfile reports whether HadolintOf can find a Dockerfile in the
// file. Looking up the configuration it takes may walk the whole repository
// for bake files, so callers ask this first.
func MayHoldDockerfile(file *workspace.File) bool {
	if file.Native == nil {
		return false
	}
	_, ok := file.Native.Dockerfile()
	return ok || file.Native.Language == host.Nix && file.Native.Hosts() > 0
}

func HadolintOf(file *workspace.File, cfg hadolint.Config) (Hadolint, bool) {
	if !MayHoldDockerfile(file) {
		return Hadolint{}, false
	}
	f, ok := file.Native.Dockerfile()
	if !ok {
		return embeddedHadolint(file, cfg)
	}
	contexts := cfg.Bake.Dockerfiles.Of(file.Path)
	return Hadolint{file: file, dockerfile: f, config: cfg, contexts: contexts, suppression: hadolint.NewSuppression(f, cfg, contexts)}, true
}

func embeddedHadolint(file *workspace.File, cfg hadolint.Config) (Hadolint, bool) {
	embedded := embeddedDockerfiles(file, cfg)
	return Hadolint{file: file, embedded: embedded}, len(embedded) > 0
}

func (h Hadolint) runs() []*hadolint.Run {
	return workspace.Memo(h.file, "hostnav.hadolint.runs", 0, func() []*hadolint.Run {
		variants := h.file.Variants()
		scripts := make([]hadolint.Script, len(variants))
		for i, v := range variants {
			scripts[i] = hadolint.Script{Tree: v.Tree, Doc: v.Doc}
		}
		read := make([]textspan.Span, len(h.file.Native.Index.Shells))
		for i, s := range h.file.Native.Index.Shells {
			read[i] = s.Span
		}
		return hadolint.Runs(h.dockerfile, scripts, read)
	})
}

func (h Hadolint) Findings() []finding.Finding {
	if h.dockerfile == nil {
		var out []finding.Finding
		for _, d := range h.embedded {
			out = append(out, d.findings()...)
		}
		return out
	}
	return hadolint.Check(hadolint.Input{File: h.dockerfile, Runs: h.runs(), Config: h.config, Contexts: h.contexts})
}

func (h Hadolint) Host(findings []finding.Finding) []finding.Finding {
	if h.dockerfile == nil {
		return h.suppressEmbedded(findings, func(offset int) int { return offset })
	}
	return h.suppression.Apply(findings, func(offset int) int { return offset })
}

func (h Hadolint) Shell(findings []finding.Finding) []finding.Finding {
	if h.dockerfile == nil {
		if len(h.embedded) == 0 {
			return findings
		}
		return h.suppressEmbedded(findings, h.file.Doc.SourceOffset)
	}
	return h.suppression.Apply(findings, h.file.Doc.SourceOffset)
}

func (h Hadolint) suppressEmbedded(findings []finding.Finding, hostOffset func(int) int) []finding.Finding {
	if len(h.embedded) == 0 {
		return findings
	}
	out := make([]finding.Finding, 0, len(findings))
	for _, f := range findings {
		kept := []finding.Finding{f}
		for _, d := range h.embedded {
			if applied, inside := d.suppress(f, hostOffset(f.Span.Start)); inside {
				kept = applied
				break
			}
		}
		out = append(out, kept...)
	}
	return out
}
