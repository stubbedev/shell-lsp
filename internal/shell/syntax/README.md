# Shell syntax

The lexer, parser, syntax tree and printer for bash, POSIX sh, mksh, ksh93,
zsh and Bats. They started as the `syntax` package of
[mvdan.cc/sh](https://github.com/mvdan/sh) v3.15.0, whose [LICENSE](LICENSE)
applies to this directory, and are developed here.

What a shell accepts is settled by asking it: [corpus.md](../../../docs/corpus.md#parser-conformance)
describes the comparisons. Which language has which construct is one table,
[construct.go](../dialect/construct.go).

## Readings the shells leave open

| Text | Read as |
| --- | --- |
| `((a) \| b)`, `$((a) \| b)` | Arithmetic only when the `)` closing the second `(` directly precedes another `)`, otherwise nested subshells. Outside zsh, text that parses as commands but not as arithmetic, like `((a $op b))`, is subshells too, as in ShellCheck |
| `m=([:]=x)`, `${a[(r)x]}` outside zsh | A string key, when the subscript is no arithmetic. `a[0.5]` stays an arithmetic error |
| `declare -A m=([8.4]=x)` | String keys in every later subscript of `m` |
| `$(( x$i = 1 ))`, `$(( ${base}#ff ))` | Words are expanded first, so an assignment applies to any word holding an expansion, and `#` after one marks a base |
| `$(( 1 ? a=1 : 42 ))` in zsh | An error: the middle operand binds like `?:` itself |
| `.5` | A number in zsh and ksh93, and an error that names floating point elsewhere |
| `${##prefix}`, `${###}` | `$#` with an operator |
| `${(%):-%x}`, `${x"y"}` outside zsh | The literal text, as the shells only fail on it when they run it; `Parser.ExpansionWord` reads the expansions within |
| `@(a$b\|c)` | A glob whose parts are words, expansions included; `@()` names a function only in front of a compound command |
| `[[ $x =~ (^$y ) ]]` | Blanks inside the parentheses belong to the regex |
| `@test a b {` outside zsh | A Bats test whose name is everything up to the last `{` after a blank; `@test()` is a function |

## Recovery and partial input

`StartAt` gives a fragment the positions it has in its file, and
`ParseError.Closer` holds the text that would close what recovery left open.
