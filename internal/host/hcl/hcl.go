package hcl

import (
	"fmt"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/hostcheck"
	"github.com/stubbedev/shell-lsp/internal/document/projection"
	"github.com/stubbedev/shell-lsp/internal/host/hcl/bake/files"
	"github.com/stubbedev/shell-lsp/internal/host/hcl/syntax"
	"github.com/stubbedev/shell-lsp/internal/host/model"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/text/char"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

type Span = textspan.Span

const tool = "HCL file"

var defaultDetection = dialect.Detection{Dialect: dialect.Posix, Source: dialect.SourceHostDefault, Evidence: tool}

type Flavour uint8

const (
	Generic Flavour = iota
	Bake
)

type scoped struct {
	span  Span
	scope model.Scope
}

type Document struct {
	File    *syntax.File
	Flavour Flavour
	scopes  []scoped
}

type Analysis struct {
	Document  *Document
	Map       *projection.Map
	Detection dialect.Detection
	Index     *model.Index
}

func Analyze(base, text string) Analysis {
	doc := &Document{File: syntax.Parse(text)}
	doc.Flavour = flavourOf(doc.File.Body)
	m, detection, shells := doc.project()
	ix := doc.index(shells)
	if doc.Flavour == Bake {
		if slices.Contains(files.HCL, base) {
			ix.Includes = bakeIncludes()
		} else {
			ix.Standalone = true
		}
	}
	return Analysis{Document: doc, Map: m, Detection: detection, Index: ix}
}

func flavourOf(body *syntax.Body) Flavour {
	declares := false
	for _, b := range body.Blocks() {
		if !slices.Contains(topLevelBlocks, b.Type.Name) || len(b.Labels) != 1 {
			return Generic
		}
		declares = declares || b.Type.Name == blockTarget || b.Type.Name == blockGroup
	}
	if !declares {
		return Generic
	}
	return Bake
}

var Checks = model.Checks{Of: rules}

func rules(kind model.Kind) model.Rules {
	switch kind {
	case model.KindVariable:
		return model.Rules{Unknown: hostcheck.CodeHCLUnknownVariable, Circular: hostcheck.CodeHCLCircular}
	case model.KindTarget:
		return model.Rules{Unknown: hostcheck.CodeHCLUnknownTarget, Circular: hostcheck.CodeHCLCircular}
	case model.KindFunction:
		return model.Rules{Unknown: hostcheck.CodeHCLUnknownFunction, Arity: hostcheck.CodeHCLFunctionArguments}
	case model.KindRecipe, model.KindAlias, model.KindParameter, model.KindModule, model.KindSetting, model.KindAttribute, model.KindKeyword, model.KindStage:
		return model.Rules{}
	}
	panic(fmt.Sprintf("hcl: kind %s has no rules", kind))
}

func ValidName(kind model.Kind, name string) bool {
	switch kind {
	case model.KindVariable, model.KindFunction, model.KindParameter:
		return syntax.IsIdentifier(name)
	case model.KindTarget:
		return validTargetName(name)
	case model.KindRecipe, model.KindAlias, model.KindModule, model.KindSetting, model.KindAttribute, model.KindKeyword, model.KindStage:
		return false
	}
	panic(fmt.Sprintf("hcl: kind %s has no names", kind))
}

func validTargetName(name string) bool {
	return name != "" && !strings.ContainsFunc(name, func(c rune) bool {
		return !char.Alnum(c) && c != char.Minus && c != char.Underscore
	})
}

func bakeIncludes() []model.Include {
	out := make([]model.Include, 0, len(files.Default))
	for _, name := range files.Default {
		out = append(out, model.Include{Path: name, Candidates: []string{name}, Optional: true, Probe: true})
	}
	return out
}
