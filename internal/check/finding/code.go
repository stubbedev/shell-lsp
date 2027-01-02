package finding

import (
	"fmt"
	"strconv"
	"strings"
)

const (
	docsURL    = "https://github.com/stubbedev/shell-lsp/blob/main/docs/"
	checksPage = "checks.md"
	rulesPage  = "rules.md"
)

func (c Code) Anchor() string { return strings.ToLower(c.String()) }

func (c Code) Docs() string {
	if c.Native() {
		return docsURL + rulesPage + "#" + c.Anchor()
	}
	return docsURL + checksPage + "#" + c.Anchor()
}

func (c Code) Wiki() (Wiki, bool) {
	wiki := c.family().wiki
	if wiki.URL == "" {
		return Wiki{}, false
	}
	return Wiki{Name: wiki.Name, URL: wiki.URL + c.String()}, true
}

func (c Code) Reference() string {
	if wiki, ok := c.Wiki(); ok {
		return wiki.URL
	}
	return c.Docs()
}

type Code uint16

const ParseFailure Code = 1072

type codeFamily struct {
	prefix string
	base   int
	end    int
	wiki   Wiki
}

type Wiki struct {
	Name string
	URL  string
}

const (
	NativeBase   Code = 10000
	HadolintBase Code = 20000
	FamilyEnd    Code = 30000
)

var (
	shellcheckCodes = codeFamily{prefix: "SC", base: 0, end: int(NativeBase), wiki: Wiki{Name: "ShellCheck wiki", URL: "https://www.shellcheck.net/wiki/"}}
	nativeCodes     = codeFamily{prefix: "SL", base: int(NativeBase), end: int(HadolintBase)}
	hadolintCodes   = codeFamily{prefix: "DL", base: int(HadolintBase), end: int(FamilyEnd), wiki: Wiki{Name: "Hadolint wiki", URL: "https://github.com/hadolint/hadolint/wiki/"}}
	codeFamilies    = []codeFamily{shellcheckCodes, nativeCodes, hadolintCodes}
)

func (f codeFamily) has(c Code) bool { return int(c) > f.base && int(c) < f.end }

func (c Code) family() codeFamily {
	for _, f := range codeFamilies {
		if f.has(c) {
			return f
		}
	}
	panic("finding: code " + strconv.Itoa(int(c)) + " belongs to no code family")
}

func (c Code) ShellCheck() bool { return shellcheckCodes.has(c) }

func (c Code) Native() bool { return nativeCodes.has(c) }

func (c Code) Hadolint() bool { return hadolintCodes.has(c) }

func (c Code) Portability() bool { return c >= 3000 && c < 4000 }

func (c Code) Parser() bool { return c >= 1000 && c < 2000 }

func (c Code) String() string {
	f := c.family()
	return f.prefix + strconv.Itoa(int(c)-f.base)
}

func ParseCode(s string) (Code, error) {
	upper := strings.ToUpper(strings.TrimSpace(s))
	family := shellcheckCodes
	for _, f := range codeFamilies {
		if strings.HasPrefix(upper, f.prefix) {
			family = f
		}
	}
	n, err := strconv.ParseUint(strings.TrimPrefix(upper, family.prefix), 10, 16)
	if err != nil {
		return 0, fmt.Errorf("expected a check code like SC2034, SL1001 or DL3008, got %q: %w", s, err)
	}
	if n == 0 || int(n) >= family.end-family.base {
		return 0, fmt.Errorf("expected a check code like SC2034, SL1001 or DL3008, got %q: the number after %s must be between 1 and %d", s, family.prefix, family.end-family.base-1)
	}
	return Code(family.base + int(n)), nil //nolint:gosec // G115: base + n stays below the family's end, which a Code holds
}

const (
	JustBase   = NativeBase + 5000
	MakeBase   = NativeBase + 6000
	DockerBase = NativeBase + 7000
	NixBase    = NativeBase + 8000
	HCLBase    = NativeBase + 9000
	HostEnd    = NativeBase + 10000
)

func (c Code) Host() bool { return c > JustBase && c < HostEnd }

func (c Code) Just() bool { return c > JustBase && c < MakeBase }

func (c Code) Make() bool { return c > MakeBase && c < DockerBase }

func (c Code) Docker() bool { return c > DockerBase && c < NixBase }

func (c Code) Nix() bool { return c > NixBase && c < HCLBase }

func (c Code) HCL() bool { return c > HCLBase && c < HostEnd }
