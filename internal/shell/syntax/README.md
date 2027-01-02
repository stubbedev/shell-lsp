# Shell syntax

The lexer, parser, syntax tree and printer for bash, POSIX sh, mksh, ksh93,
zsh and Bats. They started as the `syntax` package of
[mvdan.cc/sh](https://github.com/mvdan/sh) v3.15.0, whose [LICENSE](LICENSE)
applies to this directory, and are developed here. Fixes upstream makes are
brought over by hand.

## What differs from upstream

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
