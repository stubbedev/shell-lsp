package dialect

import (
	"fmt"
	"iter"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/char"
	"github.com/stubbedev/shell-lsp/internal/directive"
	"github.com/stubbedev/shell-lsp/internal/getopt"
	"github.com/stubbedev/shell-lsp/internal/syntax"
)

type Dialect uint8

const (
	Bash Dialect = iota
	Zsh
	Posix
	Dash
	Ksh
	Busybox
)

const (
	ShellLanguageID = "shellscript"
	BatsLanguageID  = "bats"
	BatsInterpreter = "bats"
	BatsExtension   = ".bats"
)

type family uint8

const (
	posixFamily family = iota
	zshFamily
	kshFamily
)

type spec struct {
	name         string
	interpreters []string
	aliases      []string
	family       family
	width        uint8
	language     syntax.LangVariant
	features     Features
}

var specs = [...]spec{
	Bash: {
		name: "bash", aliases: []string{BatsLanguageID, ShellLanguageID, "bashrc"},
		family: posixFamily, width: 3, language: syntax.LangBash,
		features: Features{
			Arrays: true, DoubleBracket: true, Local: true, SplitsUnquoted: true, GlobsUnquoted: true,
			DeclarationAssigns: true, AssociativePairs: true, QuotedRegexLiteral: true, SubscriptsRunCode: true,
			ClearsErrexitInSubstitutions: true, NegativeStatus: true, WrapsReturnStatus: true,
		},
	},
	Zsh: {
		name: "zsh", family: zshFamily, language: syntax.LangZsh,
		features: Features{
			Arrays: true, DoubleBracket: true, Local: true, LastPipeInShell: true, DeclarationAssigns: true,
			ArithmeticStatus: true, AssignsPositionals: true, AssociativePairs: true, NegativeStatus: true,
		},
	},
	Posix: {
		name: "sh", aliases: []string{"posix", "posixsh"},
		family: posixFamily, width: 0, language: syntax.LangBash,
		features: Features{SplitsUnquoted: true, GlobsUnquoted: true, QuotedRegexLiteral: true},
	},
	Dash: {
		name: "dash", interpreters: []string{"ash"},
		family: posixFamily, width: 1, language: syntax.LangBash,
		features: Features{Local: true, SplitsUnquoted: true, GlobsUnquoted: true, DeclarationAssigns: true, QuotedRegexLiteral: true},
	},
	Ksh: {
		name: "ksh", interpreters: []string{"ksh88", ksh93Interpreter, mkshInterpreter, "oksh"},
		family: kshFamily, language: syntax.LangKsh93,
		features: Features{
			Arrays: true, DoubleBracket: true, SplitsUnquoted: true, GlobsUnquoted: true, LastPipeInShell: true,
			DeclarationAssigns: true, NegativeStatus: true,
		},
	},
	Busybox: {
		name: "busybox", aliases: []string{"busybox sh", "busybox ash"},
		family: posixFamily, width: 2, language: syntax.LangBash,
		features: Features{
			DoubleBracket: true, Local: true, SplitsUnquoted: true, GlobsUnquoted: true, DeclarationAssigns: true,
			ClearsErrexitInSubstitutions: true, WrapsReturnStatus: true,
		},
	},
}

var All = func() Set {
	var s Set
	for d := range specs {
		s |= 1 << d
	}
	return s
}()

var byName = func() map[string]Dialect {
	out := map[string]Dialect{}
	for d := range All.Members() {
		for _, name := range slices.Concat(d.interpreters(), specs[d].aliases) {
			out[name] = d
		}
	}
	return out
}()

func (d Dialect) spec() spec {
	if int(d) >= len(specs) {
		panic(fmt.Sprintf("dialect: unknown dialect %d", d))
	}
	return specs[d]
}

func (d Dialect) String() string { return d.spec().name }

func (d Dialect) interpreters() []string {
	return append([]string{d.String()}, d.spec().interpreters...)
}

func Interpreters() []string {
	var out []string
	for d := range All.Members() {
		out = append(out, d.interpreters()...)
	}
	return out
}

func (d Dialect) Language() syntax.LangVariant { return d.spec().language }

func (d Dialect) family() family { return d.spec().family }

func Names() []string {
	names := make([]string, 0, len(specs))
	for d := range All.Members() {
		names = append(names, d.String())
	}
	return names
}

func FromName(name string) (Dialect, bool) {
	d, ok := byName[strings.ToLower(strings.TrimSpace(name))]
	return d, ok
}

type Features struct {
	Arrays                       bool
	DoubleBracket                bool
	Local                        bool
	SplitsUnquoted               bool
	GlobsUnquoted                bool
	LastPipeInShell              bool
	DeclarationAssigns           bool
	ArithmeticStatus             bool
	AssignsPositionals           bool
	AssociativePairs             bool
	QuotedRegexLiteral           bool
	SubscriptsRunCode            bool
	ClearsErrexitInSubstitutions bool
	NegativeStatus               bool
	WrapsReturnStatus            bool
}

// Input is everything detection may look at for one document.
type Input struct {
	URI        string
	LanguageID string
	Text       string
}

// Detect resolves the dialect of a document. Precedence: explicit
// override, a shellcheck shell directive in the comment header before
// the first command (an unrecognised shell there means bash, as in
// shellcheck), shebang (with interpreter resolved through PATH so
// `#!/usr/bin/env bash` works, flags like `#!/bin/sh -e` tolerated),
// a zsh completion system tag (`#compdef`, `#autoload`) on the first
// line, file name or extension, editor languageId, vim modeline. The
// default is bash, matching the common editor setup where shellscript
// buffers are bash; Resolve also reports what decided it.
func Detect(override *Detection, in Input) Dialect {
	return Resolve(override, in).Dialect
}

func Resolve(override *Detection, in Input) Detection {
	found := decide(override, in)
	found.Shell = found.refine(in)
	return found
}

func decide(override *Detection, in Input) Detection {
	if override != nil {
		return *override
	}
	if name, ok := headerShellDirective(in.Text); ok {
		sh, known := ShellFromName(name)
		if !known {
			sh = Bash.Shell()
		}
		return Detection{Shell: sh, Source: SourceDirective, Evidence: name}
	}
	for _, line := range shebangLines(in.Text) {
		if name, ok := Interpreter(line); ok {
			if d, known := FromInterpreter(name); known {
				first, _, _ := strings.Cut(line, "\n")
				return Detection{Dialect: d, Source: SourceShebang, Evidence: strings.TrimSpace(first)}
			}
		}
	}
	if tag, ok := completionTag(in.Text); ok {
		return Detection{Dialect: Zsh, Source: SourceCompletionTag, Evidence: tag}
	}
	if found, ok := fromFileName(in.URI); ok {
		return found
	}
	if d, ok := FromName(in.LanguageID); ok && in.LanguageID != ShellLanguageID {
		return Detection{Dialect: d, Source: SourceLanguageID, Evidence: in.LanguageID}
	}
	if d, value, ok := fromModeline(in.Text); ok {
		return Detection{Dialect: d, Source: SourceModeline, Evidence: value}
	}
	return Detection{Dialect: Bash, Source: SourceDefault}
}

// shebangLines returns the text from its first line, and from a shebang which
// only comments and blank lines precede, as ShellCheck reads the shell from
// it while reporting it as misplaced (SC1128).
func shebangLines(text string) []string {
	out := []string{text}
	for rest := text; ; {
		_, after, found := strings.Cut(rest, "\n")
		if !found {
			return out
		}
		rest = after
		switch trimmed := strings.TrimLeft(rest, " \t\r"); {
		case strings.HasPrefix(rest, "#!"):
			return append(out, rest)
		case trimmed == "" || trimmed[0] == char.Newline || trimmed[0] == char.Hash:
		default:
			return out
		}
	}
}

func FromShebang(text string) (Dialect, bool) {
	name, ok := Interpreter(text)
	if !ok {
		return 0, false
	}
	return FromInterpreter(name)
}

func FromInterpreter(name string) (Dialect, bool) {
	if d, ok := FromName(name); ok {
		return d, true
	}
	unversioned := strings.TrimSuffix(strings.TrimRight(name, "0123456789."), "-")
	if unversioned == name || !strings.ContainsAny(name[len(unversioned):], "0123456789") {
		return 0, false
	}
	return FromName(unversioned)
}

type Shebang struct {
	Interpreter string
	Arguments   []string
}

func ParseShebang(text string) (Shebang, bool) {
	first, _, _ := strings.Cut(text, "\n")
	return shebangLine(first)
}

func shebangLine(line string) (Shebang, bool) {
	rest, ok := strings.CutPrefix(line, "#!")
	if !ok {
		return Shebang{}, false
	}
	words := strings.Fields(rest)
	if len(words) == 0 {
		return Shebang{}, false
	}
	return Shebang{Interpreter: words[0], Arguments: words[1:]}, true
}

type Invocation struct {
	Interpreter string
	Arguments   []string
}

func Invoke(argv []string) (Invocation, bool) {
	if len(argv) == 0 {
		return Invocation{}, false
	}
	interpreter, arguments := argv[0], argv[1:]
	if filepath.Base(interpreter) == "env" {
		command, ok := envCommand(arguments)
		if !ok {
			return Invocation{}, false
		}
		interpreter, arguments = command[0], command[1:]
	}
	name := filepath.Base(interpreter)
	if name == "busybox" && len(arguments) > 0 {
		return Invocation{Interpreter: name + " " + arguments[0], Arguments: arguments[1:]}, true
	}
	return Invocation{Interpreter: name, Arguments: arguments}, true
}

var envGrammar = getopt.Commands["env"]

func envCommand(arguments []string) ([]string, bool) {
	for i := 0; i < len(arguments); i++ {
		word := arguments[i]
		switch {
		case word == getopt.EndOfOptions:
			return envOperands(arguments[i+1:])
		case word == "-":
		case !getopt.IsOption(word):
			return envOperands(arguments[i:])
		default:
			words, known := getopt.Words(word, envGrammar.Arity)
			if !known {
				return nil, false
			}
			option := arguments[i:min(i+words, len(arguments))]
			if split, ok := envSplitString(option); ok {
				return envCommand(append(strings.Fields(split), arguments[i+len(option):]...))
			}
			i += len(option) - 1
		}
	}
	return nil, false
}

func envSplitString(option []string) (string, bool) {
	for _, o := range getopt.Parse(envGrammar, option, verbatim).Options {
		if o.Name == "-S" || o.Name == "--split-string" {
			return o.Argument.Text(verbatim)
		}
	}
	return "", false
}

func verbatim(word string) (string, bool) { return word, true }

func envOperands(words []string) ([]string, bool) {
	i := slices.IndexFunc(words, func(word string) bool { return !strings.Contains(word, "=") })
	if i < 0 {
		return nil, false
	}
	return words[i:], true
}

func ShebangInvocation(text string) (Invocation, bool) {
	shebang, ok := ParseShebang(text)
	if !ok {
		return Invocation{}, false
	}
	found, ok := Invoke(append([]string{shebang.Interpreter}, shebang.Arguments...))
	if !ok || found.Interpreter != nixShell {
		return found, ok
	}
	if interpreter, ok := nixShellInterpreter(text); ok {
		return Invocation{Interpreter: interpreter}, true
	}
	return found, true
}

func Interpreter(text string) (string, bool) {
	found, ok := ShebangInvocation(text)
	return found.Interpreter, ok
}

const nixShell = "nix-shell"

func nixShellInterpreter(text string) (string, bool) {
	for line := range strings.SplitSeq(text, "\n") {
		if !strings.HasPrefix(line, "#!") {
			return "", false
		}
		shebang, ok := shebangLine(line)
		if !ok || filepath.Base(shebang.Interpreter) != nixShell {
			continue
		}
		if i := slices.Index(shebang.Arguments, "-i"); i >= 0 && i+1 < len(shebang.Arguments) {
			return filepath.Base(shebang.Arguments[i+1]), true
		}
	}
	return "", false
}

var completionTags = []string{"#compdef", "#autoload"}

func CompletionFile(text string) bool {
	_, ok := completionTag(text)
	return ok
}

func completionTag(text string) (string, bool) {
	first, _, _ := strings.Cut(text, "\n")
	tag, _, _ := strings.Cut(strings.TrimRight(first, "\r"), " ")
	return tag, slices.Contains(completionTags, tag)
}

type fileRole int

const (
	startupFile fileRole = iota
	sourcedFile
)

type namedFile struct {
	dialect Dialect
	role    fileRole
}

var namedFiles = map[string]namedFile{
	".bashrc": {Bash, startupFile}, ".bash_profile": {Bash, startupFile}, ".bash_login": {Bash, startupFile},
	".bash_logout": {Bash, startupFile}, ".bash_aliases": {Bash, startupFile}, ".profile": {Posix, startupFile},
	".zshrc": {Zsh, startupFile}, ".zprofile": {Zsh, startupFile}, ".zshenv": {Zsh, startupFile},
	".zlogin": {Zsh, startupFile}, ".zlogout": {Zsh, startupFile}, ".kshrc": {Ksh, startupFile},
	".mkshrc": {Ksh, startupFile}, ".envrc": {Bash, sourcedFile},
}

var sourcedSuffixes = []string{".zsh-theme", ".plugin.zsh"}

const bashNamePrefix = ".bash"

func NamePrefixes() []string { return []string{bashNamePrefix} }

func IsRCFile(path string) bool {
	named, ok := namedFiles[filepath.Base(path)]
	return ok && named.role == startupFile
}

func IsSourced(path string) bool {
	base := filepath.Base(path)
	if _, ok := namedFiles[base]; ok {
		return true
	}
	return slices.ContainsFunc(sourcedSuffixes, func(suffix string) bool { return strings.HasSuffix(base, suffix) })
}

func FileNames() []string {
	return slices.Sorted(maps.Keys(namedFiles))
}

func FromFileName(path string) (Dialect, bool) {
	found, ok := fromFileName(path)
	return found.Dialect, ok
}

type extension struct {
	suffix  string
	dialect Dialect
}

var extensions = []extension{
	{".bash", Bash}, {BatsExtension, Bash}, {".zsh", Zsh}, {".zsh-theme", Zsh}, {".dash", Dash}, {".ksh", Ksh},
}

const unnamedExtension = ".sh"

func Extensions() []string {
	out := make([]string, 0, len(extensions)+1)
	for _, ext := range extensions {
		out = append(out, ext.suffix)
	}
	return append(out, unnamedExtension)
}

func IsShellFileName(path string) bool {
	base := filepath.Base(path)
	if _, ok := namedFiles[base]; ok {
		return true
	}
	_, ok := extensionOf(base)
	return ok || strings.HasSuffix(base, unnamedExtension)
}

func extensionOf(base string) (extension, bool) {
	for _, ext := range extensions {
		if strings.HasSuffix(base, ext.suffix) {
			return ext, true
		}
	}
	return extension{}, false
}

func fromFileName(path string) (Detection, bool) {
	base := filepath.Base(path)
	if named, ok := namedFiles[base]; ok {
		return Detection{Dialect: named.dialect, Source: SourceFileName, Evidence: base}, true
	}
	if strings.HasPrefix(base, bashNamePrefix) {
		return Detection{Dialect: Bash, Source: SourceFileName, Evidence: base}, true
	}
	if ext, ok := extensionOf(base); ok {
		return Detection{Dialect: ext.dialect, Source: SourceExtension, Evidence: ext.suffix}, true
	}
	return Detection{}, false
}

func headerShellDirective(text string) (string, bool) {
	found, ok := findShellDirective(text)
	return found.pair.Value, ok
}

type shellDirective struct {
	line directive.Line
	pair directive.Pair
}

func findShellDirective(text string) (shellDirective, bool) {
	for _, line := range directive.HeaderLines(text) {
		if pair, ok := line.Directive.Pair(directive.Shell); ok {
			return shellDirective{line: line, pair: pair}, true
		}
	}
	return shellDirective{}, false
}

func fromModeline(text string) (Dialect, string, bool) {
	for line := range strings.SplitSeq(text, "\n") {
		trimmed := strings.TrimSpace(line)
		modeline, ok := strings.CutPrefix(trimmed, "# vim:")
		if !ok {
			modeline, ok = strings.CutPrefix(trimmed, "# vi:")
			if !ok {
				continue
			}
		}
		for setting := range strings.FieldsSeq(modeline) {
			value, ok := strings.CutPrefix(setting, "ft=")
			if !ok {
				value, ok = strings.CutPrefix(setting, "filetype=")
				if !ok {
					continue
				}
			}
			value = strings.TrimSuffix(value, ":")
			if d, ok := FromName(value); ok {
				return d, value, true
			}
		}
	}
	return 0, "", false
}

type Set uint8

func SetOf(dialects ...Dialect) Set {
	var s Set
	for _, d := range dialects {
		s |= 1 << d
	}
	return s
}

func (s Set) Has(d Dialect) bool { return s&(1<<d) != 0 }

func (s Set) Members() iter.Seq[Dialect] {
	return func(yield func(Dialect) bool) {
		for d := Bash; s>>d != 0; d++ {
			if s.Has(d) && !yield(d) {
				return
			}
		}
	}
}

func Shared(dialects []Dialect) (Dialect, func(Dialect) bool) {
	counts := map[family]int{}
	var order []family
	for _, d := range dialects {
		if counts[d.family()] == 0 {
			order = append(order, d.family())
		}
		counts[d.family()]++
	}
	if len(order) == 0 {
		return Posix, func(d Dialect) bool { return d.family() == posixFamily }
	}
	chosen := order[0]
	for _, f := range order[1:] {
		if counts[f] > counts[chosen] {
			chosen = f
		}
	}
	fits := func(d Dialect) bool { return d.family() == chosen }
	widest := slices.MaxFunc(slices.DeleteFunc(slices.Clone(dialects), func(d Dialect) bool { return !fits(d) }), func(a, b Dialect) int {
		return int(a.spec().width) - int(b.spec().width)
	})
	return widest, fits
}
