package parser

import (
	"strings"

	"github.com/stubbedev/shell-lsp/internal/shell/syntax"
	"github.com/stubbedev/shell-lsp/internal/text/textspan"
)

type ZshFlag struct {
	Name       byte
	Args       []FlagArgument
	Arithmetic bool
}

type FlagArgument struct {
	Value string
	Span  textspan.Span
}

type flagArguments struct {
	most       int
	arithmetic bool
}

const (
	arithmeticParameterFlags = "Ilr"
	patternSubscripts        = "rRiIkK"
)

func parameterFlagArgs(flag byte) flagArguments {
	return flagArguments{most: syntax.ParamFlagArguments(flag), arithmetic: strings.IndexByte(arithmeticParameterFlags, flag) >= 0}
}

func subscriptFlagArgs(flag byte) flagArguments {
	switch flag {
	case 'b', 'n':
		return flagArguments{most: 1, arithmetic: true}
	case 's':
		return flagArguments{most: 1}
	}
	return flagArguments{}
}

const flagParameterArguments = 'p'

func ParameterFlags(flags *syntax.Lit) []ZshFlag { return zshFlags(flags, parameterFlagArgs) }

func SubscriptFlags(flags *syntax.Lit) []ZshFlag { return zshFlags(flags, subscriptFlagArgs) }

func SubscriptPattern(n *syntax.FlagsArithm) bool {
	if n.Brackets {
		return false
	}
	for _, flag := range SubscriptFlags(n.Flags) {
		if strings.IndexByte(patternSubscripts, flag.Name) >= 0 {
			return true
		}
	}
	return false
}

func zshFlags(flags *syntax.Lit, arguments func(byte) flagArguments) []ZshFlag {
	text, base := flags.Value, offset(flags.Pos())
	var out []ZshFlag
	for i := 0; i < len(text); i++ {
		spec := arguments(text[i])
		flag := ZshFlag{Name: text[i], Arithmetic: spec.arithmetic}
		var open byte
		for len(flag.Args) < spec.most && i+1 < len(text) {
			if len(flag.Args) > 0 && text[i+1] != open {
				break
			}
			open = text[i+1]
			end := strings.IndexByte(text[i+2:], syntax.ClosingDelimiter(open))
			if end < 0 {
				break
			}
			flag.Args = append(flag.Args, FlagArgument{Value: text[i+2 : i+2+end], Span: textspan.Span{Start: base + i + 2, End: base + i + 2 + end}})
			i += end + 2
		}
		out = append(out, flag)
	}
	return out
}

func ZshReads(node syntax.Node) []NameRead {
	switch n := node.(type) {
	case *syntax.ParamExp:
		var reads []NameRead
		if n.Flags() != nil {
			reads = flagReads(ParameterFlags(n.Flags()))
		}
		if name, ok := arrayOperand(n); ok {
			reads = append(reads, NameRead{Name: name.Value, Span: textspan.Span{Start: offset(name.Pos()), End: offset(name.End())}})
		}
		return reads
	case *syntax.FlagsArithm:
		if !n.Brackets {
			return flagReads(SubscriptFlags(n.Flags))
		}
	}
	return nil
}

func flagReads(flags []ZshFlag) []NameRead {
	var reads []NameRead
	parameterArguments := false
	for _, flag := range flags {
		parameterArguments = parameterArguments || flag.Name == flagParameterArguments
		for i, arg := range flag.Args {
			if flag.Arithmetic && i == 0 {
				found, _ := arithmeticReads(arg.Value, arg.Span.Start)
				reads = append(reads, found...)
				continue
			}
			if name, ok := strings.CutPrefix(arg.Value, "$"); ok && parameterArguments && IsName(name) {
				reads = append(reads, NameRead{Name: name, Span: textspan.Span{Start: arg.Span.Start + 1, End: arg.Span.End}})
			}
		}
	}
	return reads
}

func arrayOperand(n *syntax.ParamExp) (*syntax.Lit, bool) {
	if n.Exp == nil || n.Exp.Word == nil || len(n.Exp.Word.Parts) != 1 {
		return nil, false
	}
	switch n.Exp.Op {
	case syntax.ArrayExclude, syntax.ArrayIntersect, syntax.ArrayZip, syntax.ArrayZipLongest:
	default:
		return nil, false
	}
	lit, ok := n.Exp.Word.Parts[0].(*syntax.Lit)
	return lit, ok && IsName(lit.Value)
}
