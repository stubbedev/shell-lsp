# mvdan.cc/sh, forked

This directory holds a fork of [mvdan.cc/sh](https://github.com/mvdan/sh) at
**v3.15.0**, limited to the packages shell-lsp builds against (`syntax`,
`expand`, `pattern`, `fileutil` and `internal`). It is part of the
`github.com/stubbedev/shell-lsp` module and imported as
`github.com/stubbedev/shell-lsp/third_party/mvdan-sh/...`; a `replace`
directive would keep the upstream import paths, but Go refuses
`go install module@version` for modules that replace a dependency. The
patch below is written against upstream's paths. The upstream `LICENSE` applies
to everything in this directory. Upstream style is kept on purpose, comments
included, so that the change can be sent upstream as it is.

## Why

Upstream marks zsh support as experimental and incomplete
([mvdan/sh#120](https://github.com/mvdan/sh/issues/120)), and parses ksh as
mksh ([mvdan/sh#614](https://github.com/mvdan/sh/issues/614)). shell-lsp needs
every valid zsh and ksh93 script to parse into a correct syntax tree instead of
producing syntax errors, so the gaps are closed here first.

v3.15.0 closed most of the zsh gap itself, which is why the fork is now a
single patch instead of the 53 it carried on top of v3.14.1: the zsh loop,
function, try/always, case, coproc, expansion and arithmetic forms that used to
be added here are upstream's, and the fork's own fixes for upstream bugs were
sent there as [mvdan/sh#1471](https://github.com/mvdan/sh/issues/1471) to
[#1480](https://github.com/mvdan/sh/issues/1480).

## Changes

The fork differs from v3.15.0 by leaving out the `typedjson` package and the
`go:generate` tool dependency, which shell-lsp does not use, by rewriting the
import paths from `mvdan.cc/sh/v3/` to
`github.com/stubbedev/shell-lsp/third_party/mvdan-sh/`, and by the patch in
[patches/](patches) and nothing else. The patch is a `git diff` against the
module root, applies to pristine v3.15.0
(`git apply patches/*.patch` in a copy of the module), and starts with a
description so that it can be sent upstream as it is.

Every change to the fork therefore lands in that patch, together with the
change to the files themselves. `TestPatchesReproduceFork` in
[patches_test.go](patches_test.go) applies the chain to the copy of v3.15.0 in
the module cache, rewrites the import paths, and fails with the files that
differ from this directory in any byte, or that exist on only one side. It
skips when the module is not in the cache, unless `REQUIRE_REFERENCES=1` is
set, as CI's nix job does after `go mod download "$(cat UPSTREAM)"`;
[UPSTREAM](UPSTREAM) names the pristine module and version.

## What the patch holds

- `LangKsh93` and the ksh93 dialect: dotted variable names, compound
  variables and types, arithmetic functions, `namespace`, `<<#`, the
  replacing and seeking redirections, `${@a}` and `${#prefix@}`, and the
  features ksh93 shares with mksh or bash ([mvdan/sh#614](https://github.com/mvdan/sh/issues/614)).
- `StartAt`, so a fragment of a file keeps the positions it has in that file.
- `ParseError.Closer`, the text which would close what error recovery left
  open, for completing partial input.
- `IfClause.Braces`, `.Short` and `.Rbrace`, zsh's alternate `if` forms, which
  upstream does not parse.
- `Replace.Whole` for zsh's `${a:/pat/repl}`, which replaces only a value
  matching the whole pattern.
- `ArrayElem.Elems` for further subscripts, as in `a[1][2]=x`.
- `FlagsArithm.Brackets` for zsh's output base in `${a[(#)16]}`.
- `ModuleTest` for the conditions zsh modules add to `[[ ]]`.
- The printer keeping `$[expr]` as written.
- `Quote` closing a ksh93 and mksh `$'\xXX'` escape before a following hex
  digit, which those shells would otherwise read as one longer escape.
- `ExtGlob.Parts` as word parts and `ExtGlob.Rparen`, so that the expansions
  within an extended glob like `@($alts|x)` are parsed and expanded like those
  in any other word, rather than kept as literal text.
- An empty extended glob like `@()` parsed as a glob in every word, and as a
  function name only before a compound command, as in `@() { ...; }`.
- `((` and `$((` read like Bash, ksh, mksh and zsh do: as arithmetic only when
  the `)` closing the second `(` directly precedes another `)`, otherwise as a
  subshell or command substitution opening with a subshell, as in
  `$((cmd) | cmd)`. Outside zsh, text which parses as commands but not as an
  arithmetic expression, as in `((a $op b))`, is read as nested subshells, as
  ShellCheck does; the read buffer grows for the lookahead this needs.
- The subscripts of an array literal assigned to an associative array, as in
  `declare -A m=([8.4]=x)`, parsed as string keys; the arrays declared
  associative are forgotten between parses.
- Outside zsh and POSIX, any subscript which does not parse as arithmetic,
  as in `m=([:]=x)` or bash's `${a[(r)x]}`, parsed as a string key too, as
  the shells and ShellCheck accept it; a decimal like `a[0.5]` stays an
  arithmetic error.
- `#` directly after an expansion in arithmetic, as in `$(( ${base}#ff ))`,
  read as the base of a number rather than an operator.
- `@test` followed by a space parsed as a Bats test block in every language
  but zsh, as ShellCheck does, with a `{ }` group as its body; `@test()`
  stays a function, and the printer keeps a tab after a `@test` command so
  that it does not turn into a test block. `TestDecl.Description` holds
  every word up to the `{`, as Bats reads an unquoted name like
  `@test a b c {`; as in Bats, the body starts at the last `{` after a blank
  on the line, so `@test a { b {` names the test `a { b`.
- Blanks within the parentheses of a `=~` regex kept after an expansion, as in
  `[[ $x =~ (^$y ) ]]`.
- In arithmetic, the shells expand words before evaluating the expression,
  so an assignment or `++` and `--` apply to any word holding an expansion,
  like `x$i` in `$(( x$i = 1 ))`, which only fails when running if it does
  not expand to a name; a word starting with a digit stays an error.
- Further subscripts in arithmetic, as in `$(( a[1][2] ))`, parsed into
  `ParamExp.Elems` with bash, mksh and ksh93, which accept them when parsing
  as they do outside arithmetic; a subscript after something other than a
  name, as in `$(( 1[2] ))`, is an error, as it is in every shell.
- A float like `.5` lexed as a number in zsh as it is in ksh93, and reported
  as floating point arithmetic elsewhere rather than as a missing
  expression.
- In zsh, the operand between `?` and `:` read at the precedence of `?:`
  itself, as zsh reads it, so an assignment or a comma there, as in
  `$(( 1 ? a=1 : 42 ))`, is an error unless it is in parentheses.
- An expansion which bash, POSIX shells and mksh accept when parsing but
  can never expand, so that they only reject it with "bad substitution"
  when it runs, kept as a literal holding its text, as ShellCheck accepts
  it too: one starting with a rune no parameter can start with, like
  `${(%):-%x}` or `${.sh.file}`, a special parameter followed by a word,
  like `${@name@}`, and one holding text no expansion can, like the quotes
  in `${x"y"}` and `${#"x"}`, the word in `${@ x}` or the pattern in
  `${a[@](a|b)}`. The text of the last kind is parsed ahead, unless it is
  a parameter followed by nothing or by an operator, as nearly every
  expansion is.
- `${##prefix}` and `${###}` read as `$#` with an operator, as every shell
  reads them and as upstream reads `${#-default}`, rather than as the
  length of `$#` followed by a word.
- `Parser.ExpansionWord`, which parses text as the word of `${name:-word}`,
  so that the text of an expansion which bash, POSIX shells and mksh keep as
  a literal, like `${(f)"$(cmd "$x")"}`, can be read for the expansions
  within.
