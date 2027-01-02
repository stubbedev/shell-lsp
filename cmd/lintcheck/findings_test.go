package main

import (
	"slices"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/shell/dialect"
	"github.com/stubbedev/shell-lsp/internal/shell/lint/filelint"
	"github.com/stubbedev/shell-lsp/internal/testkit/corpus"
)

const returnsOutOfRange = "f() { return 300; }\nf\n"

func reports(findings []observation, code finding.Code) bool {
	return slices.ContainsFunc(findings, func(f observation) bool { return f.code == code })
}

func TestOursLintsAnMkshUnitWithTheMkshFlavor(t *testing.T) {
	t.Parallel()

	units := specUnits(corpus.ParseOilsSpec("oils/spec/a.test.sh", "## compare_shells: mksh\n\n#### wraps\n"+returnsOutOfRange))
	if len(units) != 1 || units[0].name() != "oils/spec/a.test.sh#1@mksh" {
		t.Fatalf("units = %+v", units)
	}
	if got := ours(units[0]); !reports(got, 2341) {
		t.Errorf("mksh wraps a return status, so SC2341 is expected; got %+v", got)
	}
	ksh := unit{id: "r/x.ksh", text: "#!/bin/ksh\n" + returnsOutOfRange, detection: dialect.Detection{Shell: dialect.Ksh.Shell(), Source: dialect.SourceShebang}}
	if got := ours(ksh); reports(got, 2341) {
		t.Errorf("ksh93 does not wrap a return status, so SC2341 is not expected; got %+v", got)
	}
}

func TestOursCountsOurParseFailures(t *testing.T) {
	t.Parallel()

	u := unit{id: "r/x.sh", text: "#!/bin/bash\necho \"$1\"\n}\n", detection: dialect.Detection{Shell: dialect.Bash.Shell(), Source: dialect.SourceShebang}}
	if got := ours(u); !reports(got, filelint.ParseFailure) {
		t.Errorf("a stray } fails to parse, so SC1072 is expected; got %+v", got)
	}
	if !slices.Contains(implementedCodes(), filelint.ParseFailure) {
		t.Errorf("implementedCodes() = %v, want SC1072 compared", implementedCodes())
	}
}
