# Differences from ShellCheck

shell-lsp aims at parity with ShellCheck. For every check code the two share,
shell-lsp reports what ShellCheck reports, at the same place, and the lint
fixtures under [internal/shell/lint/testdata/fixtures](../internal/shell/lint/testdata/fixtures)
hold it to that: each case records ShellCheck's findings, and the tests fail
when shell-lsp reports anything else.

shell-lsp departs from ShellCheck only where ShellCheck is demonstrably wrong
about what the shell does, as the shell itself or its manual shows. Every such
departure is a fixture case whose label carries the reason. The other entries
below follow from what each tool covers rather than from a disagreement:
shell-lsp's own `SL` checks, scripts in shells ShellCheck refuses, such
as zsh, and malformed scripts that shell-lsp reports as a syntax error from its
parser instead of under a ShellCheck code.

The fixtures are compared with two ShellChecks: the release that
nix/shellcheck.nix pins, which labels them, and
ShellCheck master, which the weekly `upstream` job of
[corpus.yml](../.github/workflows/corpus.yml) checks them against. Where master
holds an unreleased change that shell-lsp already follows, the entry is
reported by shell-lsp and ShellCheck master but not by the pinned ShellCheck.

This page is generated from the fixture labels by
`go test ./internal/shell/lint -run TestDivergencesDoc -update`, so it lists
every difference the tests know of and nothing else. Each entry gives the
reason, which side reports the finding, and the cases with the line:column of
the finding in the case's script. The differences of the command line are in
[cli.md](cli.md#differences-from-shellcheck).

## SC1003

- a string holding only a backslash, as in tr '\\' '/', is that backslash; there is no text whose quote it could be escaping. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [strings of only backslashes or ending in an escaped backslash](../internal/shell/lint/testdata/fixtures/parser/sc1003.fixture#L18) (1:5)
- an even run of backslashes is a doubled backslash for printf, sed or JSON, not an attempt to escape the quote. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [strings of only backslashes or ending in an escaped backslash](../internal/shell/lint/testdata/fixtures/parser/sc1003.fixture#L18) (2:19, 3:8)

## SC1008

- deliberate: we recognise busybox ash and lint it with the dash dialect, so the shebang is not unrecognised. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [busybox ash applet is fine](../internal/shell/lint/testdata/fixtures/analytics1/sc2187.fixture#L41) (1:1), [busybox ash selects busybox sh but is not a recognised shebang prefix](../internal/shell/lint/testdata/fixtures/directives/shell-directive.fixture#L70) (1:1)
- deliberate: we recognise mksh and lint it as a ksh variant, so the shebang is not unrecognised. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [mksh keeps errexit in command substitutions](../internal/shell/lint/testdata/fixtures/analytics4/sc2311.fixture#L98) (1:1), [return negative in mksh](../internal/shell/lint/testdata/fixtures/commands/sc2152.fixture#L99) (1:1), [return above 255 in mksh](../internal/shell/lint/testdata/fixtures/commands/sc2152.fixture#L106) (1:1), [exit negative in mksh](../internal/shell/lint/testdata/fixtures/commands/sc2242.fixture#L71) (1:1), [exit above 255 in mksh](../internal/shell/lint/testdata/fixtures/commands/sc2242.fixture#L77) (1:1), [mksh reads a second subscript in arithmetic as arithmetic](../internal/shell/lint/testdata/fixtures/parser/sc1102.fixture#L82) (1:1), [mksh reads a second subscript in an arithmetic command as arithmetic](../internal/shell/lint/testdata/fixtures/parser/sc1105.fixture#L32) (1:1), [second subscript in mksh arithmetic](../internal/shell/lint/testdata/fixtures/portability/sc2180.fixture#L93) (1:1), [mksh runs code in arithmetic subscripts like bash](../internal/shell/lint/testdata/fixtures/security/sl1003.fixture#L41) (1:1), [mksh hash transformation](../internal/shell/lint/testdata/fixtures/security/sl2002.fixture#L21) (1:1), [mksh has local in both function forms](../internal/shell/lint/testdata/fixtures/security/sl2014.fixture#L175) (1:1)
- bashful only starts like a shell's name, so nothing says which shell runs it; shellcheck accepts any such prefix and lints the script as bash. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [interpreter name merely starting with bash](../internal/shell/lint/testdata/fixtures/parser/sc1008.fixture#L28) (1:1)
- shtool only starts like a shell's name, so nothing says which shell runs it; shellcheck accepts any such prefix and lints the script as bash. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [interpreter name starting with sh](../internal/shell/lint/testdata/fixtures/parser/sc1008.fixture#L34) (1:1)
- dashboard only starts like a shell's name, so nothing says which shell runs it; shellcheck accepts any such prefix and lints the script as bash. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [interpreter name starting with dash](../internal/shell/lint/testdata/fixtures/parser/sc1008.fixture#L40) (1:1)
- ashen only starts like a shell's name, so nothing says which shell runs it; shellcheck accepts any such prefix and lints the script as bash. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [interpreter name starting with ash](../internal/shell/lint/testdata/fixtures/parser/sc1008.fixture#L46) (1:1)
- batsman only starts like a shell's name, so nothing says which shell runs it; shellcheck accepts any such prefix and lints the script as bash. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [interpreter name starting with bats](../internal/shell/lint/testdata/fixtures/parser/sc1008.fixture#L52) (1:1)
- kshell only starts like a shell's name, so nothing says which shell runs it; shellcheck accepts any such prefix and lints the script as bash. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [interpreter name starting with ksh](../internal/shell/lint/testdata/fixtures/parser/sc1008.fixture#L58) (1:1)
- okshell only starts like a shell's name, so nothing says which shell runs it; shellcheck accepts any such prefix and lints the script as bash. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [interpreter name starting with oksh](../internal/shell/lint/testdata/fixtures/parser/sc1008.fixture#L64) (1:1)

## SC1010

- no loop, if or case is open here for this keyword to close, so the shell can only have meant it as a plain word. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [escaped semicolon belongs to the next command](../internal/shell/lint/testdata/fixtures/analytics1/sc2067.fixture#L5) (1:39), [command whose first argument is a plus sign is fine](../internal/shell/lint/testdata/fixtures/analytics1/sc2099.fixture#L15) (1:8), [then and fi used as plain arguments](../internal/shell/lint/testdata/fixtures/parser/sc1010.fixture#L6) (1:11, 1:6), [do and esac used as plain arguments](../internal/shell/lint/testdata/fixtures/parser/sc1010.fixture#L11) (1:15, 1:18), [plain no-newline flag is accepted in dash](../internal/shell/lint/testdata/fixtures/portability/sc3036.fixture#L33) (2:9), [no-newline plus escapes cluster is accepted in busybox](../internal/shell/lint/testdata/fixtures/portability/sc3036.fixture#L38) (3:10), [no-newline flag with a word in sh](../internal/shell/lint/testdata/fixtures/portability/sc3037.fixture#L8) (2:9), [combined n and e flags in sh](../internal/shell/lint/testdata/fixtures/portability/sc3037.fixture#L14) (2:10), [unknown letter is not an echo flag](../internal/shell/lint/testdata/fixtures/portability/sc3037.fixture#L30) (2:9)

## SC1014

- mvdan rejects this \[\[ \]\] expression; the parser syntax error says to run the command without brackets. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [echo wrapped in double brackets](../internal/shell/lint/testdata/fixtures/parser/sc1014.fixture#L11) (1:7)

## SC1019

- mvdan rejects this \[\[ \]\] expression; the parser syntax error says -z is missing its operand. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [string length test with no operand in double brackets](../internal/shell/lint/testdata/fixtures/parser/sc1019.fixture#L10) (1:10)
- mvdan rejects this \[\[ \]\] expression; the parser syntax error says a word is expected after -d. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [unary operator followed by a logical and](../internal/shell/lint/testdata/fixtures/parser/sc1019.fixture#L19) (1:10)

## SC1020

- mvdan rejects this \[\[ \]\] expression; the parser syntax error says to put a space before \]\]. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [closing double bracket glued to the operand](../internal/shell/lint/testdata/fixtures/parser/sc1020.fixture#L11) (2:24)

## SC1026

- mvdan rejects this \[\[ \]\] expression; the parser syntax error says to group with ( ). Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [nested brackets inside double brackets](../internal/shell/lint/testdata/fixtures/parser/sc1026.fixture#L11) (1:7)

## SC1027

- mvdan rejects this \[\[ \]\] expression; the parser syntax error says -lt is missing its operand. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [numeric comparison with nothing on the right in double brackets](../internal/shell/lint/testdata/fixtures/parser/sc1027.fixture#L11) (2:16)
- shellcheck reads this completion function as sh, where (#i) is a syntax error. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [completion functions run with extendedglob](../internal/shell/lint/testdata/fixtures/zsh/patterns.fixture#L27) (2:7)

## SC1028

- bash rejects bare parentheses inside \[ \], so this is a parser syntax error whose message says to escape them. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [bare parentheses around a single-bracket comparison](../internal/shell/lint/testdata/fixtures/parser/sc1028.fixture#L1) (2:24, 2:6)

## SC1029

- bash rejects escaped or quoted parentheses inside \[\[ \]\], so this is a parser syntax error whose message says to use plain ( ). Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [backslash-escaped parentheses in double brackets](../internal/shell/lint/testdata/fixtures/parser/sc1029.fixture#L1) (1:21, 1:7), [quoted parentheses in double brackets](../internal/shell/lint/testdata/fixtures/parser/sc1029.fixture#L8) (1:21, 1:7)

## SC1033

- bash rejects \[\[ closed by \], so this is a parser syntax error whose message names the mismatch. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [nested brackets inside double brackets](../internal/shell/lint/testdata/fixtures/parser/sc1026.fixture#L11) (1:18), [double bracket closed with a single bracket](../internal/shell/lint/testdata/fixtures/parser/sc1033.fixture#L1) (1:19)

## SC1036

- bash rejects the unquoted parenthesis, so this is reported as a parser syntax error. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [parenthesis in the middle of arguments](../internal/shell/lint/testdata/fixtures/parser/sc1036.fixture#L1) (1:17), [parenthesis glued inside a word](../internal/shell/lint/testdata/fixtures/parser/sc1036.fixture#L6) (1:9), [dollar on the name of an array assignment](../internal/shell/lint/testdata/fixtures/parser/sc1066.fixture#L1) (1:9), [dollar on an indexed append of an array](../internal/shell/lint/testdata/fixtures/parser/sc1066.fixture#L9) (1:12), [leftover starting with a parenthesis reports SC1088 instead](../internal/shell/lint/testdata/fixtures/parser/sc1070.fixture#L7) (2:10), [leftover input starting with a parenthesis](../internal/shell/lint/testdata/fixtures/parser/sc1088.fixture#L1) (2:10), [unquoted array assignment passed to eval](../internal/shell/lint/testdata/fixtures/parser/sc1098.fixture#L1) (1:12)
- bash rejects the unquoted parenthesis; the parser reports =( as a syntax error. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [no dollar but a space before the equals sign](../internal/shell/lint/testdata/fixtures/parser/sc1066.fixture#L25) (1:9)
- shellcheck reads this completion function as sh, where (#i) is a syntax error. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [completion functions run with extendedglob](../internal/shell/lint/testdata/fixtures/zsh/patterns.fixture#L27) (2:10)

## SC1038

- bash rejects \<\< followed by a parenthesis, so this is a parser syntax error whose message suggests \< \<(...). Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [here-doc operator glued to a process substitution](../internal/shell/lint/testdata/fixtures/parser/sc1038.fixture#L1) (3:6), [here-doc operator, space, process substitution](../internal/shell/lint/testdata/fixtures/parser/sc1038.fixture#L9) (1:6)

## SC1041

- mvdan treats CRLF as a line ending, so the end token matches and only SC1017 applies. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [end token followed by a space and Windows line endings](../internal/shell/lint/testdata/fixtures/parser/sc1041.fixture#L1) (1:7), [end token followed by a space and Windows line endings](../internal/shell/lint/testdata/fixtures/parser/sc1042.fixture#L1) (1:7)
- an unterminated here-document is a parser syntax error whose message quotes the line holding the end token. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [end token with a suffix on its line](../internal/shell/lint/testdata/fixtures/parser/sc1041.fixture#L12) (1:7), [end token in the middle of a body line](../internal/shell/lint/testdata/fixtures/parser/sc1041.fixture#L22) (1:24), [two body lines containing the token](../internal/shell/lint/testdata/fixtures/parser/sc1042.fixture#L12) (1:7), [end token found as a substring instead](../internal/shell/lint/testdata/fixtures/parser/sc1043.fixture#L19) (1:7)

## SC1042

- mvdan treats CRLF as a line ending, so the end token matches and only SC1017 applies. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [end token followed by a space and Windows line endings](../internal/shell/lint/testdata/fixtures/parser/sc1041.fixture#L1) (1:7), [end token followed by a space and Windows line endings](../internal/shell/lint/testdata/fixtures/parser/sc1042.fixture#L1) (1:7)
- an unterminated here-document is a parser syntax error whose message quotes the line holding the end token. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [end token with a suffix on its line](../internal/shell/lint/testdata/fixtures/parser/sc1041.fixture#L12) (1:7), [end token in the middle of a body line](../internal/shell/lint/testdata/fixtures/parser/sc1041.fixture#L22) (1:24), [two body lines containing the token](../internal/shell/lint/testdata/fixtures/parser/sc1042.fixture#L12) (1:7), [end token found as a substring instead](../internal/shell/lint/testdata/fixtures/parser/sc1043.fixture#L19) (1:7)

## SC1043

- an unterminated here-document is a parser syntax error whose message names the differently cased end line. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [end token written in lower case](../internal/shell/lint/testdata/fixtures/parser/sc1043.fixture#L1) (1:7), [end token with mixed case](../internal/shell/lint/testdata/fixtures/parser/sc1043.fixture#L10) (1:7), [token appears with different case](../internal/shell/lint/testdata/fixtures/parser/sc1044.fixture#L15) (1:7)

## SC1044

- an unterminated here-document is a parser syntax error whose message says the end token is missing. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [here-doc operator and token as the whole script](../internal/shell/lint/testdata/fixtures/directives/end-to-end.fixture#L1) (1:7), [token not in the body at all](../internal/shell/lint/testdata/fixtures/parser/sc1042.fixture#L28) (1:7), [no case-insensitive match](../internal/shell/lint/testdata/fixtures/parser/sc1043.fixture#L29) (1:7), [end token never appears](../internal/shell/lint/testdata/fixtures/parser/sc1044.fixture#L1) (1:7), [here-doc operator on the last line](../internal/shell/lint/testdata/fixtures/parser/sc1044.fixture#L10) (1:7)

## SC1045

- bash rejects &; so this is a parser syntax error whose message says to drop the ;. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [ampersand followed by a semicolon](../internal/shell/lint/testdata/fixtures/parser/sc1045.fixture#L1) (1:23)

## SC1046

- a missing fi is a parser syntax error. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [if without fi](../internal/shell/lint/testdata/fixtures/parser/sc1046.fixture#L1) (1:1), [if with elif and else but no fi](../internal/shell/lint/testdata/fixtures/parser/sc1046.fixture#L10) (1:1), [loop inside an if that is never closed](../internal/shell/lint/testdata/fixtures/parser/sc1047.fixture#L1) (1:1), [else branch at the end of the file](../internal/shell/lint/testdata/fixtures/parser/sc1047.fixture#L11) (1:1)
- bash rejects elsif; the parser reports the stray then as a syntax error. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [elsif with an argument](../internal/shell/lint/testdata/fixtures/parser/sc1131.fixture#L1) (1:1)

## SC1047

- a missing fi is a parser syntax error. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [if without fi](../internal/shell/lint/testdata/fixtures/parser/sc1046.fixture#L1) (3:1), [if with elif and else but no fi](../internal/shell/lint/testdata/fixtures/parser/sc1046.fixture#L10) (7:1), [loop inside an if that is never closed](../internal/shell/lint/testdata/fixtures/parser/sc1047.fixture#L1) (5:1), [else branch at the end of the file](../internal/shell/lint/testdata/fixtures/parser/sc1047.fixture#L11) (6:1)
- bash rejects elsif; the parser reports the stray then as a syntax error. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [elsif with an argument](../internal/shell/lint/testdata/fixtures/parser/sc1131.fixture#L1) (2:17)

## SC1048

- an empty branch is a parser syntax error naming the keyword it follows. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [empty then branch before fi](../internal/shell/lint/testdata/fixtures/parser/sc1048.fixture#L1) (2:1), [empty then branch after a semicolon](../internal/shell/lint/testdata/fixtures/parser/sc1048.fixture#L9) (1:28), [empty then branch before else](../internal/shell/lint/testdata/fixtures/parser/sc1048.fixture#L17) (2:1), [empty then branch of an elif before else](../internal/shell/lint/testdata/fixtures/parser/sc1048.fixture#L27) (4:1), [empty else branch](../internal/shell/lint/testdata/fixtures/parser/sc1048.fixture#L39) (4:1), [empty then branch before elif](../internal/shell/lint/testdata/fixtures/parser/sc1048.fixture#L57) (2:1)

## SC1049

- a missing then is a parser syntax error. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [if condition followed directly by fi](../internal/shell/lint/testdata/fixtures/parser/sc1049.fixture#L1) (1:1), [if condition followed directly by else](../internal/shell/lint/testdata/fixtures/parser/sc1049.fixture#L9) (1:1), [elif condition followed directly by fi](../internal/shell/lint/testdata/fixtures/parser/sc1049.fixture#L19) (3:1), [if condition followed directly by elif](../internal/shell/lint/testdata/fixtures/parser/sc1049.fixture#L35) (1:1), [if condition runs straight into a command without then](../internal/shell/lint/testdata/fixtures/parser/sc1050.fixture#L1) (1:1)
- bash rejects then glued to the colon; the parser reports the stray fi as a syntax error. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [then glued to the colon no-op](../internal/shell/lint/testdata/fixtures/parser/sc1130.fixture#L5) (1:1)

## SC1050

- shellcheck aborts after SC1026, but \[ is an ordinary command so the script parses. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [nested single brackets used as grouping](../internal/shell/lint/testdata/fixtures/parser/sc1026.fixture#L1) (1:21)
- mvdan rejects this \[\[ \]\] expression; the parser syntax error says to group with ( ). Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [nested brackets inside double brackets](../internal/shell/lint/testdata/fixtures/parser/sc1026.fixture#L11) (1:35)
- a missing then is a parser syntax error. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [if condition followed directly by fi](../internal/shell/lint/testdata/fixtures/parser/sc1049.fixture#L1) (2:1), [if condition followed directly by else](../internal/shell/lint/testdata/fixtures/parser/sc1049.fixture#L9) (2:1), [if condition followed directly by elif](../internal/shell/lint/testdata/fixtures/parser/sc1049.fixture#L35) (2:1), [if condition runs straight into a command without then](../internal/shell/lint/testdata/fixtures/parser/sc1050.fixture#L1) (3:1)
- bash rejects do in place of then; the parser reports the stray do as a syntax error. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [if condition followed by do instead of then](../internal/shell/lint/testdata/fixtures/parser/sc1050.fixture#L10) (1:30)
- bash rejects then glued to the colon; the parser reports the stray fi as a syntax error. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [then glued to the colon no-op](../internal/shell/lint/testdata/fixtures/parser/sc1130.fixture#L5) (1:17)
- shellcheck aborts here, but -o is just an argument of the first \[ command so the script parses. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [-o between test commands](../internal/shell/lint/testdata/fixtures/parser/sc1139.fixture#L1) (1:18)
- shellcheck aborts here, but -a is just an argument of the first \[ command so the script parses. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [-a between test commands](../internal/shell/lint/testdata/fixtures/parser/sc1139.fixture#L8) (1:18)
- bash rejects or between tests; the parser reports that statements must be separated. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [or between test commands](../internal/shell/lint/testdata/fixtures/parser/sc1139.fixture#L15) (1:20)
- bash rejects and between tests; the parser reports that statements must be separated. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [and between test commands](../internal/shell/lint/testdata/fixtures/parser/sc1139.fixture#L22) (1:20)

## SC1051

- bash rejects ; directly after then, so this is a parser syntax error whose message says to remove it. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [empty then branch after a semicolon](../internal/shell/lint/testdata/fixtures/parser/sc1048.fixture#L9) (1:26), [semicolon glued after then](../internal/shell/lint/testdata/fixtures/parser/sc1051.fixture#L1) (1:31)

## SC1052

- bash rejects ; directly after then, so this is a parser syntax error whose message says to remove it. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [semicolon after the then of an elif](../internal/shell/lint/testdata/fixtures/parser/sc1052.fixture#L1) (3:28)

## SC1053

- bash rejects ; directly after else, so this is a parser syntax error whose message says to remove it. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [semicolon right after else](../internal/shell/lint/testdata/fixtures/parser/sc1053.fixture#L1) (3:5)

## SC1054

- bash rejects the unmatched }, so this is a parser syntax error whose message points at the glued {. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [brace glued to the command name](../internal/shell/lint/testdata/fixtures/parser/sc1054.fixture#L1) (1:2)

## SC1055

- an empty brace group is a parser syntax error. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [empty brace group](../internal/shell/lint/testdata/fixtures/parser/sc1055.fixture#L1) (1:13)

## SC1056

- a missing } is a parser syntax error. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [only one construct open gives no context note](../internal/shell/lint/testdata/fixtures/parser/sc1009.fixture#L15) (3:1), [closing brace glued to the last word](../internal/shell/lint/testdata/fixtures/parser/sc1056.fixture#L1) (2:1)

## SC1057

- a missing do is a parser syntax error. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [for loop with done where do belongs](../internal/shell/lint/testdata/fixtures/parser/sc1057.fixture#L1) (1:1), [until loop with done where do belongs](../internal/shell/lint/testdata/fixtures/parser/sc1057.fixture#L9) (1:1), [while loop body without do](../internal/shell/lint/testdata/fixtures/parser/sc1058.fixture#L1) (1:1)

## SC1058

- valid shell: a comment line may separate the word list from do, and bash and our parser accept it. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [actual: directive before do after a for list reports a missing do instead](../internal/shell/lint/testdata/fixtures/directives/misplaced.fixture#L83) (3:1)
- a missing do is a parser syntax error. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [for loop with done where do belongs](../internal/shell/lint/testdata/fixtures/parser/sc1057.fixture#L1) (2:1), [until loop with done where do belongs](../internal/shell/lint/testdata/fixtures/parser/sc1057.fixture#L9) (2:1), [while loop body without do](../internal/shell/lint/testdata/fixtures/parser/sc1058.fixture#L1) (3:1)

## SC1059

- bash rejects ; directly after do, so this is a parser syntax error whose message says to remove it. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [semicolon right after do](../internal/shell/lint/testdata/fixtures/parser/sc1059.fixture#L1) (1:19), [empty body after do and a semicolon](../internal/shell/lint/testdata/fixtures/parser/sc1060.fixture#L8) (1:28)

## SC1060

- an empty loop body is a parser syntax error. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [while loop with an empty body](../internal/shell/lint/testdata/fixtures/parser/sc1060.fixture#L1) (1:23), [empty body after do and a semicolon](../internal/shell/lint/testdata/fixtures/parser/sc1060.fixture#L8) (1:26)

## SC1061

- a missing done is a parser syntax error. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [loop body never closed with done](../internal/shell/lint/testdata/fixtures/parser/sc1061.fixture#L1) (1:17), [while loop that runs off the end of the file](../internal/shell/lint/testdata/fixtures/parser/sc1062.fixture#L1) (1:21)

## SC1062

- a missing done is a parser syntax error. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [loop body never closed with done](../internal/shell/lint/testdata/fixtures/parser/sc1061.fixture#L1) (3:1), [while loop that runs off the end of the file](../internal/shell/lint/testdata/fixtures/parser/sc1062.fixture#L1) (3:1)

## SC1063

- bash rejects do without a separator after the word list, so this is a parser syntax error saying so. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [for list followed by do on the same line](../internal/shell/lint/testdata/fixtures/parser/sc1063.fixture#L1) (1:30), [select list followed by do on the same line](../internal/shell/lint/testdata/fixtures/parser/sc1063.fixture#L7) (1:26)

## SC1064

- mvdan reads function with two words as a zsh multi-name function and reports a syntax error for bash. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [function keyword followed by a plain command](../internal/shell/lint/testdata/fixtures/parser/sc1064.fixture#L7) (1:16)
- bash takes any compound command as a function body, a loop included. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [loop body in a list](../internal/shell/lint/testdata/fixtures/parser/sc1064.fixture#L19) (1:9)

## SC1065

- bash rejects a parameter list in a function definition, so this is a parser syntax error saying so. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [parameter names inside the function parentheses](../internal/shell/lint/testdata/fixtures/parser/sc1065.fixture#L1) (1:5)

## SC1066

- bash rejects $name=(...), so this is a parser syntax error whose message says to remove the $. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [dollar on the name of an array assignment](../internal/shell/lint/testdata/fixtures/parser/sc1066.fixture#L1) (1:1), [dollar on an indexed append of an array](../internal/shell/lint/testdata/fixtures/parser/sc1066.fixture#L9) (1:1)

## SC1069

- bash rejects a keyword glued to \[, so this is a parser syntax error whose message says to add the space. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [if glued to the opening bracket](../internal/shell/lint/testdata/fixtures/parser/sc1069.fixture#L1) (1:3), [while glued to the opening bracket](../internal/shell/lint/testdata/fixtures/parser/sc1069.fixture#L5) (1:6), [until glued to the opening bracket](../internal/shell/lint/testdata/fixtures/parser/sc1069.fixture#L9) (1:6)

## SC1070

- mvdan rejects this input, so it is reported as a syntax error, not as a lint code; the error stops at the same place. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [line starting with a logical and](../internal/shell/lint/testdata/fixtures/parser/sc1070.fixture#L1) (2:1), [line starting with a pipe](../internal/shell/lint/testdata/fixtures/parser/sc1133.fixture#L1) (2:1), [line starting with a logical or](../internal/shell/lint/testdata/fixtures/parser/sc1133.fixture#L7) (2:1), [line starting with a logical and](../internal/shell/lint/testdata/fixtures/parser/sc1133.fixture#L13) (2:1), [extra word after a double bracket test](../internal/shell/lint/testdata/fixtures/parser/sc1140.fixture#L1) (1:16), [conjunction after the test reports SC1139 instead](../internal/shell/lint/testdata/fixtures/parser/sc1140.fixture#L19) (1:17), [word after a brace group](../internal/shell/lint/testdata/fixtures/parser/sc1141.fixture#L1) (1:13), [word after a loop](../internal/shell/lint/testdata/fixtures/parser/sc1141.fixture#L6) (1:34), [word after a subshell](../internal/shell/lint/testdata/fixtures/parser/sc1141.fixture#L11) (1:11), [process substitution glued to done](../internal/shell/lint/testdata/fixtures/parser/sc1142.fixture#L1) (1:37)
- mvdan reads the extra word as an argument of \[, so nothing stops parsing; the word is reported as SC1139. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [word that merely starts with or](../internal/shell/lint/testdata/fixtures/parser/sc1139.fixture#L29) (1:17)

## SC1071

- shellcheck refuses zsh. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [zsh reads a list without bracketed keys as key value pairs](../internal/shell/lint/testdata/fixtures/analytics3/sc2190.fixture#L40) (1:1), [zsh rejects a bare element after a bracketed key](../internal/shell/lint/testdata/fixtures/analytics3/sc2190.fixture#L47) (1:1), [zsh keeps err\_exit in command substitutions](../internal/shell/lint/testdata/fixtures/analytics4/sc2311.fixture#L80) (1:1), [return negative in zsh](../internal/shell/lint/testdata/fixtures/commands/sc2152.fixture#L113) (1:1), [return above 255 in zsh](../internal/shell/lint/testdata/fixtures/commands/sc2152.fixture#L119) (1:1), [exit negative in zsh](../internal/shell/lint/testdata/fixtures/commands/sc2242.fixture#L83) (1:1), [exit above 255 in zsh](../internal/shell/lint/testdata/fixtures/commands/sc2242.fixture#L89) (1:1), [a zsh script whose helper nothing calls](../internal/shell/lint/testdata/fixtures/security/sl2001.fixture#L91) (1:1), [zsh has no patsub\_replacement](../internal/shell/lint/testdata/fixtures/security/sl2018.fixture#L17) (1:1), [basename and dirname in zsh](../internal/shell/lint/testdata/fixtures/security/sl2020.fixture#L41) (1:1), [\\d in zsh](../internal/shell/lint/testdata/fixtures/security/sl2022.fixture#L28) (1:1), [zsh rejects a bracketed element in a pair list](../internal/shell/lint/testdata/fixtures/security/sl2023.fixture#L28) (1:1), [zsh rejects a bracketed element in the value position of a pair list](../internal/shell/lint/testdata/fixtures/security/sl2023.fixture#L36) (1:1), [an escaped bracket in a pair list is plain text](../internal/shell/lint/testdata/fixtures/security/sl2023.fixture#L44) (1:1), [zsh rejects an odd number of elements in a pair list](../internal/shell/lint/testdata/fixtures/security/sl2024.fixture#L1) (1:1), [zsh rejects an odd pair list in a declaration](../internal/shell/lint/testdata/fixtures/security/sl2024.fixture#L9) (1:1), [zsh rejects an odd pair list appended to an associative array](../internal/shell/lint/testdata/fixtures/security/sl2024.fixture#L16) (1:1), [an even pair list is complete](../internal/shell/lint/testdata/fixtures/security/sl2024.fixture#L34) (1:1), [an unquoted expansion can add or drop words](../internal/shell/lint/testdata/fixtures/security/sl2024.fixture#L41) (1:1), [an array expansion can add words](../internal/shell/lint/testdata/fixtures/security/sl2024.fixture#L48) (1:1), [a command substitution is split into words](../internal/shell/lint/testdata/fixtures/security/sl2024.fixture#L55) (1:1), [a glob can add words](../internal/shell/lint/testdata/fixtures/security/sl2024.fixture#L63) (1:1), [a brace expansion adds words](../internal/shell/lint/testdata/fixtures/security/sl2024.fixture#L70) (1:1), [a quoted expansion is one word](../internal/shell/lint/testdata/fixtures/security/sl2024.fixture#L77) (1:1), [a list in subscript form is not counted](../internal/shell/lint/testdata/fixtures/security/sl2024.fixture#L85) (1:1), [a dollar on the left of a positional assignment in zsh](../internal/shell/lint/testdata/fixtures/zsh/assignments.fixture#L10) (1:1), [reading a line in zsh still processes backslashes](../internal/shell/lint/testdata/fixtures/zsh/builtins.fixture#L9) (1:1), [zsh still splits a command substitution inside a loop glob](../internal/shell/lint/testdata/fixtures/zsh/globsubst.fixture#L9) (1:1), [glob\_subst makes zsh glob the value of a parameter](../internal/shell/lint/testdata/fixtures/zsh/globsubst.fixture#L26) (1:1), [sh\_word\_split makes zsh split the value of a parameter](../internal/shell/lint/testdata/fixtures/zsh/globsubst.fixture#L36) (1:1), [sh emulation globs and splits values](../internal/shell/lint/testdata/fixtures/zsh/globsubst.fixture#L46) (1:1), [glob\_subst makes the right side of == a pattern](../internal/shell/lint/testdata/fixtures/zsh/globsubst.fixture#L71) (1:1), [glob\_subst makes a parameter inside a removal pattern a pattern](../internal/shell/lint/testdata/fixtures/zsh/globsubst.fixture#L95) (1:1), [a parameter that zstyle assigns but nothing reads](../internal/shell/lint/testdata/fixtures/zsh/names.fixture#L46) (1:1), [a numbered vcs\_info message needs digits](../internal/shell/lint/testdata/fixtures/zsh/parameters.fixture#L60) (1:1), [a misspelt zsh parameter is still unassigned](../internal/shell/lint/testdata/fixtures/zsh/parameters.fixture#L66) (1:1), [extended glob operators without setopt extendedglob](../internal/shell/lint/testdata/fixtures/zsh/patterns.fixture#L1) (1:1), [setopt extendedglob anywhere turns them on](../internal/shell/lint/testdata/fixtures/zsh/patterns.fixture#L11) (1:1), [emulate -o extendedglob turns them on](../internal/shell/lint/testdata/fixtures/zsh/patterns.fixture#L18) (1:1), [groups, numeric ranges and qualifiers need no option](../internal/shell/lint/testdata/fixtures/zsh/patterns.fixture#L35) (1:1), [a bad pattern](../internal/shell/lint/testdata/fixtures/zsh/patterns.fixture#L40) (1:1), [match is read without (#b)](../internal/shell/lint/testdata/fixtures/zsh/patterns.fixture#L49) (1:1), [match is read after (#b)](../internal/shell/lint/testdata/fixtures/zsh/patterns.fixture#L55) (1:1), [MATCH needs (#m), not (#b)](../internal/shell/lint/testdata/fixtures/zsh/patterns.fixture#L61) (1:1), [=~ sets match](../internal/shell/lint/testdata/fixtures/zsh/patterns.fixture#L68) (1:1), [a local match is the script's own variable](../internal/shell/lint/testdata/fixtures/zsh/patterns.fixture#L73) (1:1), [a bare qualifier stays literal text inside \[\[ \]\]](../internal/shell/lint/testdata/fixtures/zsh/qualifiers.fixture#L10) (1:1), [a bracket expression before the qualifiers is still checked](../internal/shell/lint/testdata/fixtures/zsh/qualifiers.fixture#L22) (1:1), [a glob without (#q) is not expanded by \[\[ \]\]](../internal/shell/lint/testdata/fixtures/zsh/qualifiers.fixture#L52) (1:1), [other single-quoted expansions are still reported in zsh](../internal/shell/lint/testdata/fixtures/zsh/quotes.fixture#L29) (1:1), [an unset padding width is reported](../internal/shell/lint/testdata/fixtures/zsh/reads.fixture#L10) (1:1), [a status that is no arithmetic expression is still reported in zsh](../internal/shell/lint/testdata/fixtures/zsh/reads.fixture#L63) (1:1), [an unset name in a return expression is reported](../internal/shell/lint/testdata/fixtures/zsh/reads.fixture#L72) (1:1), [a word subscript is still arithmetic](../internal/shell/lint/testdata/fixtures/zsh/subscripts.fixture#L23) (1:1)
- shellcheck refuses zsh; zsh does not split unquoted parameters, so there is nothing to report. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [zsh does not split unquoted parameters](../internal/shell/lint/testdata/fixtures/core/quoting.fixture#L188) (1:1)
- shellcheck refuses zsh; zsh evaluates a\[$(cmd)\] in arithmetic without running the command. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [zsh does not run code in arithmetic subscripts](../internal/shell/lint/testdata/fixtures/security/sl1003.fixture#L26) (1:1)
- shellcheck refuses zsh; shell-lsp lints it, and these are hooks zsh calls itself. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [shell hooks](../internal/shell/lint/testdata/fixtures/security/sl2001.fixture#L61) (1:1)
- shellcheck refuses zsh; compinit only makes sense in an interactive shell, whose user calls prompt\_setup. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [a zsh script that sets up completion configures an interactive shell](../internal/shell/lint/testdata/fixtures/security/sl2001.fixture#L68) (1:1)
- shellcheck refuses zsh; a sourced file defines helper for its caller. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [a zsh script that checks whether it is sourced](../internal/shell/lint/testdata/fixtures/security/sl2001.fixture#L84) (1:1)
- shellcheck refuses zsh; zsh keeps NUL bytes in strings. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [zsh strings hold NUL bytes](../internal/shell/lint/testdata/fixtures/security/sl2010.fixture#L14) (1:1)
- shellcheck refuses zsh; shell-lsp lints it. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [zsh shares the precedence](../internal/shell/lint/testdata/fixtures/security/sl2012.fixture#L54) (1:1), [zsh source also tries the working directory, dot does not](../internal/shell/lint/testdata/fixtures/security/sl2013.fixture#L31) (1:1), [zsh](../internal/shell/lint/testdata/fixtures/security/sl2014.fixture#L192) (1:1), [zsh is reported](../internal/shell/lint/testdata/fixtures/security/sl4001.fixture#L31) (1:1)
- shellcheck refuses zsh; zsh assigns $0 and the positional parameters with n=value. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [zsh assigns $0 and positional parameters](../internal/shell/lint/testdata/fixtures/zsh/assignments.fixture#L1) (1:1)
- shellcheck refuses zsh; zsh takes alternating keys and values. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [zsh assigns associative arrays from alternating keys and values](../internal/shell/lint/testdata/fixtures/zsh/assignments.fixture#L25) (1:1)
- shellcheck refuses zsh; integer and float assign level and ratio like typeset does. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [integer and float declare variables whatever their value](../internal/shell/lint/testdata/fixtures/zsh/assignments.fixture#L47) (1:1)
- shellcheck refuses zsh; -q, -k and -z do not read a line, so backslashes are not processed. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [reading an answer, keys or the buffer stack involves no escapes](../internal/shell/lint/testdata/fixtures/zsh/builtins.fixture#L1) (1:1)
- shellcheck refuses zsh; without GLOB\_SUBST and SH\_WORD\_SPLIT the value of dir is used as it is. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [zsh neither splits nor globs a parameter inside a loop glob](../internal/shell/lint/testdata/fixtures/zsh/globsubst.fixture#L1) (1:1)
- shellcheck refuses zsh; ${~dir} and ${=dir} glob and split the value deliberately. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [a tilde asks for the value to be globbed on purpose](../internal/shell/lint/testdata/fixtures/zsh/globsubst.fixture#L18) (1:1)
- shellcheck refuses zsh; without GLOB\_SUBST $b is compared literally, and ${~b} is a pattern on purpose. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [zsh compares with the value of a parameter, not a pattern](../internal/shell/lint/testdata/fixtures/zsh/globsubst.fixture#L64) (1:1)
- shellcheck refuses zsh; without GLOB\_SUBST expansions inside a removal pattern match literally. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [zsh removes the value of a parameter literally](../internal/shell/lint/testdata/fixtures/zsh/globsubst.fixture#L86) (1:1)
- shellcheck refuses zsh; \_describe, compadd -a and \_store\_cache take array names. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [completion helpers read the arrays they are given by name](../internal/shell/lint/testdata/fixtures/zsh/names.fixture#L1) (1:1)
- shellcheck refuses zsh; \_wanted fills expl for compadd and reads hosts through compadd -a. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [label helpers set the array they are given and pass it on](../internal/shell/lint/testdata/fixtures/zsh/names.fixture#L17) (1:1)
- shellcheck refuses zsh; zstyle -s, -a and -g, print -v, strftime -s, zparseopts and vared assign these. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [zsh builtins that assign the parameter they are given](../internal/shell/lint/testdata/fixtures/zsh/names.fixture#L32) (1:1)
- shellcheck refuses zsh; zsh reads every one of these parameters itself. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [parameters the shell reads are not unused](../internal/shell/lint/testdata/fixtures/zsh/parameters.fixture#L1) (1:1)
- shellcheck refuses zsh; zle sets and reads these parameters around every widget. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [line editor parameters in a widget](../internal/shell/lint/testdata/fixtures/zsh/parameters.fixture#L16) (1:1)
- shellcheck refuses zsh; \_arguments sets these parameters and the completion system reads them. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [completion parameters in a completion function](../internal/shell/lint/testdata/fixtures/zsh/parameters.fixture#L28) (1:1)
- shellcheck refuses zsh; zsh, its modules and the vcs\_info and colors functions set these. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [parameters the shell and its modules set are assigned](../internal/shell/lint/testdata/fixtures/zsh/parameters.fixture#L40) (1:1)
- shellcheck refuses zsh; these specials are associative arrays, so the subscripts are keys. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [a key of an associative special parameter is not a variable](../internal/shell/lint/testdata/fixtures/zsh/parameters.fixture#L49) (1:1)
- shellcheck refuses zsh; ${+name} tests whether name is set. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [testing whether a parameter is set does not read it](../internal/shell/lint/testdata/fixtures/zsh/parameters.fixture#L55) (1:1)
- shellcheck refuses zsh; RPROMPT is prompt-expanded, so the single quotes are deliberate and mood is read. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [a single-quoted zsh prompt is expanded later](../internal/shell/lint/testdata/fixtures/zsh/parameters.fixture#L72) (1:1)
- shellcheck refuses zsh; like in bash, an unassigned all-uppercase variable is assumed to come from the environment. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [environment variables are not reported in zsh](../internal/shell/lint/testdata/fixtures/zsh/parameters.fixture#L79) (1:1)
- shellcheck refuses zsh; zsh reads $10 as the tenth argument, so there is nothing to brace. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [zsh reads every digit of a positional parameter](../internal/shell/lint/testdata/fixtures/zsh/positional-digits.fixture#L1) (1:1)
- shellcheck refuses zsh; with (#qN) the word expands to nothing when no file matches. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [a (#q) qualifier makes \[\[ \]\] glob, so the operand may be empty](../internal/shell/lint/testdata/fixtures/zsh/qualifiers.fixture#L1) (1:1)
- shellcheck refuses zsh; \[1,11\] in a qualifier list selects matches 1 to 11. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [a subscript in glob qualifiers is a range, not a bracket expression](../internal/shell/lint/testdata/fixtures/zsh/qualifiers.fixture#L17) (1:1)
- shellcheck refuses zsh; the qualifiers make the word a glob, so the loop runs once per match. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [a word with glob qualifiers is a glob that may match nothing](../internal/shell/lint/testdata/fixtures/zsh/qualifiers.fixture#L33) (1:1)
- shellcheck refuses zsh; \[1,5\] selects the first five matches. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [a comma in a qualifier range does not separate array elements](../internal/shell/lint/testdata/fixtures/zsh/qualifiers.fixture#L41) (1:1)
- shellcheck refuses zsh; this is the manual's own example of testing whether a glob matches. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [(#q) makes \[\[ \]\] glob and join the matches into one word](../internal/shell/lint/testdata/fixtures/zsh/qualifiers.fixture#L47) (1:1)
- shellcheck refuses zsh; zstyle, zmv, bindkey -s, sched and emulate -c evaluate these strings later. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [zsh commands that expand their arguments later](../internal/shell/lint/testdata/fixtures/zsh/quotes.fixture#L1) (1:1)
- shellcheck refuses zsh; \_arguments, \_alternative and \_call\_program evaluate their actions. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [completion specs whose actions are evaluated](../internal/shell/lint/testdata/fixtures/zsh/quotes.fixture#L13) (1:1)
- shellcheck refuses zsh; the (e) flag performs parameter expansion on the result. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [the e flag expands a single-quoted value](../internal/shell/lint/testdata/fixtures/zsh/quotes.fixture#L23) (1:1)
- shellcheck refuses zsh; the l flag pads to n characters, so n is read. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [the width of padding flags is arithmetic](../internal/shell/lint/testdata/fixtures/zsh/reads.fixture#L1) (1:1)
- shellcheck refuses zsh; the n subscript flag and the I parameter flag take arithmetic expressions. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [arithmetic arguments of subscript and search flags](../internal/shell/lint/testdata/fixtures/zsh/reads.fixture#L16) (1:1)
- shellcheck refuses zsh; with p, the $sep argument is the value of sep. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [a parameter named in a flag argument after p](../internal/shell/lint/testdata/fixtures/zsh/reads.fixture#L26) (1:1)
- shellcheck refuses zsh; the operands of :^, :\| and :\* are array names. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [the array an expansion zips or filters with is read](../internal/shell/lint/testdata/fixtures/zsh/reads.fixture#L35) (1:1)
- shellcheck refuses zsh; zsh evaluates the operands of return, exit, break and repeat arithmetically. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [return and exit take arithmetic expressions](../internal/shell/lint/testdata/fixtures/zsh/reads.fixture#L44) (1:1)
- shellcheck refuses zsh; after (r), (i) and (I) the subscript is a pattern, so gamma and delta are not variables. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [the argument of a pattern subscript flag is not a variable](../internal/shell/lint/testdata/fixtures/zsh/subscripts.fixture#L1) (1:1)
- shellcheck refuses zsh; prefix is read by the expansion inside the subscript pattern. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [a variable expanded in a subscript pattern is read](../internal/shell/lint/testdata/fixtures/zsh/subscripts.fixture#L7) (1:1)
- shellcheck refuses zsh; 08 is a pattern here, not an arithmetic number. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [a number in a subscript pattern is not an octal literal](../internal/shell/lint/testdata/fixtures/zsh/subscripts.fixture#L17) (1:1)
- shellcheck refuses zsh; counts\[ext\] would count the literal key ext. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [the key of an associative array in arithmetic needs its $](../internal/shell/lint/testdata/fixtures/zsh/subscripts.fixture#L30) (1:1)
- shellcheck refuses zsh; zsh hands the regex to regcomp after quote removal, so quotes do not make it literal. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [zsh matches a quoted regex as a regex](../internal/shell/lint/testdata/fixtures/zsh/tests.fixture#L1) (1:1)

## SC1072

- bash rejects .5 like 0.5 when it evaluates the expression (operand expected), so the parser reports floating point arithmetic; ShellCheck accepts it. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [decimal without an integer part in bash arithmetic](../internal/shell/lint/testdata/fixtures/analytics1/sc2079.fixture#L17) (2:14)
- 1$x always expands to a word starting with a digit, which bash refuses to assign to (attempted assignment to non-variable), so the parser reports it. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [name starting with a digit built at run time](../internal/shell/lint/testdata/fixtures/parser/sc1102.fixture#L77) (2:14)
- shellcheck reads this completion function as sh, where (#i) is a syntax error. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [completion functions run with extendedglob](../internal/shell/lint/testdata/fixtures/zsh/patterns.fixture#L27) (2:10)

## SC1074

- mvdan rejects this input, so it is reported as a syntax error, not as a lint code at the pattern of the next case branch. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [case branch missing its double semicolon](../internal/shell/lint/testdata/fixtures/parser/sc1074.fixture#L1) (3:7)

## SC1076

- mvdan rejects this \[\[ \]\] expression, so it is reported as a syntax error instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [star inside a double bracket test](../internal/shell/lint/testdata/fixtures/parser/sc1076.fixture#L9) (1:14)

## SC1081

- mvdan rejects the script at the keyword that follows, so it is reported as a syntax error whose message names the misspelled keyword. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [capitalised for at the start of a line](../internal/shell/lint/testdata/fixtures/parser/sc1081.fixture#L8) (1:1)

## SC1084

- !#/bin/sh is a command, so the directive after it comes after the first command and only covers echo; shellcheck 0.12 takes the !# line for a malformed shebang and lets the directive cover the whole file. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [shebang diagnostic is not suppressed by a file-wide directive](../internal/shell/lint/testdata/fixtures/directives/disable-parser.fixture#L73) (1:1)

## SC1085

- mvdan accepts a comment in front of a case pattern, so nothing stops parsing; the misplaced directive is reported as SC1124. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [directive before esac](../internal/shell/lint/testdata/fixtures/directives/misplaced.fixture#L95) (4:5), [directive placed as the first thing of a case branch](../internal/shell/lint/testdata/fixtures/directives/misplaced.fixture#L130) (4:5), [directive in front of a case branch](../internal/shell/lint/testdata/fixtures/parser/sc1124.fixture#L1) (3:5)
- mvdan rejects this input, so it is reported as a syntax error, not as a lint code at the misread case pattern. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [command added after a branch terminator](../internal/shell/lint/testdata/fixtures/parser/sc1085.fixture#L1) (3:8)

## SC1086

- mvdan rejects this input, so it is reported as a syntax error, not as a lint code whose message says to drop the dollar from the loop variable. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [dollar on the loop variable](../internal/shell/lint/testdata/fixtures/parser/sc1086.fixture#L1) (1:5)

## SC1087

- mvdan rejects this line (invalid function name), so no tree is built for it; the syntax error is reported instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [dollar on an indexed append of an array](../internal/shell/lint/testdata/fixtures/parser/sc1066.fixture#L9) (1:1)

## SC1088

- mvdan rejects this input, so it is reported as a syntax error, not as a lint code; the error stops at the same parenthesis. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [parenthesis in the middle of arguments](../internal/shell/lint/testdata/fixtures/parser/sc1036.fixture#L1) (1:17), [parenthesis glued inside a word](../internal/shell/lint/testdata/fixtures/parser/sc1036.fixture#L6) (1:9), [dollar on the name of an array assignment](../internal/shell/lint/testdata/fixtures/parser/sc1066.fixture#L1) (1:9), [dollar on an indexed append of an array](../internal/shell/lint/testdata/fixtures/parser/sc1066.fixture#L9) (1:12), [no dollar but a space before the equals sign](../internal/shell/lint/testdata/fixtures/parser/sc1066.fixture#L25) (1:9), [leftover starting with a parenthesis reports SC1088 instead](../internal/shell/lint/testdata/fixtures/parser/sc1070.fixture#L7) (2:10), [leftover input starting with a parenthesis](../internal/shell/lint/testdata/fixtures/parser/sc1088.fixture#L1) (2:10), [unquoted array assignment passed to eval](../internal/shell/lint/testdata/fixtures/parser/sc1098.fixture#L1) (1:12)

## SC1089

- mvdan rejects this input, so it is reported as a syntax error, not as a lint code; the error names the stray keyword. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [leftover starting with a keyword reports SC1089 instead](../internal/shell/lint/testdata/fixtures/parser/sc1070.fixture#L13) (2:1), [capitalised for at the start of a line](../internal/shell/lint/testdata/fixtures/parser/sc1081.fixture#L8) (1:17), [stray fi after a complete script](../internal/shell/lint/testdata/fixtures/parser/sc1089.fixture#L1) (2:1), [stray done](../internal/shell/lint/testdata/fixtures/parser/sc1089.fixture#L6) (2:1), [stray closing brace](../internal/shell/lint/testdata/fixtures/parser/sc1089.fixture#L11) (2:1), [stray closing parenthesis](../internal/shell/lint/testdata/fixtures/parser/sc1089.fixture#L16) (2:1), [stray double semicolon](../internal/shell/lint/testdata/fixtures/parser/sc1089.fixture#L21) (2:1), [stray then](../internal/shell/lint/testdata/fixtures/parser/sc1089.fixture#L26) (2:1), [if glued to a bang](../internal/shell/lint/testdata/fixtures/parser/sc1129.fixture#L1) (1:31), [while glued to a bang](../internal/shell/lint/testdata/fixtures/parser/sc1129.fixture#L6) (1:26), [until glued to a bang](../internal/shell/lint/testdata/fixtures/parser/sc1129.fixture#L11) (1:28)

## SC1091

- shellcheck abandons the script at its parse error; this linter parses it and keeps checking. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [if without fi](../internal/shell/lint/testdata/fixtures/parser/sc1046.fixture#L1) (2:5)
- shellcheck abandons the script at the malformed directive; this linter keeps checking. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [external-sources value starting with a digit is a directive syntax error](../internal/shell/lint/testdata/fixtures/parser/sc1145.fixture#L18) (2:8)
- shellcheck refuses zsh; the sourced file is not in the fixture. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [zsh source also tries the working directory, dot does not](../internal/shell/lint/testdata/fixtures/security/sl2013.fixture#L31) (3:8, 4:3)

## SC1095

- mvdan rejects this input, so it is reported as a syntax error, not as a lint code at the closing brace. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [function name glued to the brace](../internal/shell/lint/testdata/fixtures/parser/sc1095.fixture#L1) (1:15)

## SC1098

- mvdan rejects this input, so it is reported as a syntax error, not as a lint code whose message says to quote the arguments of eval. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [unquoted array assignment passed to eval](../internal/shell/lint/testdata/fixtures/parser/sc1098.fixture#L1) (1:12)

## SC1100

- mvdan rejects this \[\[ \]\] expression, so it is reported as a syntax error instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [fullwidth hyphen before a double bracket file test](../internal/shell/lint/testdata/fixtures/parser/sc1100.fixture#L10) (1:4)

## SC1102

- bash expands x$foo to the name it builds before it evaluates the expression, so this is arithmetic, as bash runs it; ShellCheck reads a command substitution instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [name built at run time assigned in arithmetic](../internal/shell/lint/testdata/fixtures/parser/sc1102.fixture#L32) (2:6), [name built at run time incremented in arithmetic](../internal/shell/lint/testdata/fixtures/parser/sc1102.fixture#L41) (2:6)
- bash expands f$x to the name f1 before it evaluates the expression, so this is arithmetic, as bash runs it; ShellCheck reads a command substitution instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [expansion joined to a name in arithmetic](../internal/shell/lint/testdata/fixtures/parser/sc1102.fixture#L48) (2:6)
- @ is the digit 62 in base 64, so bash evaluates 64#@ as arithmetic; ShellCheck reads a command substitution instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [base 64 number with its highest digit](../internal/shell/lint/testdata/fixtures/parser/sc1102.fixture#L55) (1:6)
- bash evaluates an assignment as the middle operand of ?:, so this is arithmetic which assigns a; ShellCheck reads a command substitution instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [assignment in the middle of a ternary](../internal/shell/lint/testdata/fixtures/parser/sc1102.fixture#L61) (1:6)

## SC1103

- zsh is a dialect this linter supports, so shell=zsh is a known shell. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [unknown shell name in a directive](../internal/shell/lint/testdata/fixtures/parser/sc1103.fixture#L1) (1:20)

## SC1105

- bash expands x$foo to the name it builds before it evaluates the expression, so this is arithmetic, as bash runs it; ShellCheck reads a command substitution instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [arithmetic command assigning a name built at run time](../internal/shell/lint/testdata/fixtures/parser/sc1105.fixture#L25) (2:1)

## SC1108

- mvdan rejects this \[\[ \]\] expression, so it is reported as a syntax error instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [numeric comparison glued to the left operand](../internal/shell/lint/testdata/fixtures/parser/sc1108.fixture#L8) (1:13)

## SC1116

- mvdan rejects this input, so it is reported as a syntax error, not as a lint code whose message suggests $((...)). Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [assignment value starting with double parentheses](../internal/shell/lint/testdata/fixtures/parser/sc1116.fixture#L1) (1:7)

## SC1123

- shellcheck reads the directive as part of the for list and reports a missing do; the directive stands in front of do exactly as in the while case. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [actual: directive before do after a for list reports a missing do instead](../internal/shell/lint/testdata/fixtures/directives/misplaced.fixture#L83) (3:1)

## SC1125

- shellcheck aborts the whole script at a malformed directive (SC1072); this linter reports the invalid code and keeps checking. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [SC prefix without digits is a syntax error](../internal/shell/lint/testdata/fixtures/directives/directive-syntax.fixture#L105) (2:22)
- shellcheck aborts the whole script at a malformed directive (SC1072); this linter reports the invalid range and keeps checking. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [range missing its second code is a syntax error](../internal/shell/lint/testdata/fixtures/directives/directive-syntax.fixture#L114) (2:22)
- shellcheck aborts the whole script at a malformed directive (SC1072); this linter reports the stray word and keeps checking. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [leftover word without an equals sign](../internal/shell/lint/testdata/fixtures/parser/sc1125.fixture#L21) (1:29)

## SC1129

- mvdan rejects the script at the keyword that follows, so it is reported as a syntax error whose message names the misspelled keyword. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [if glued to a bang](../internal/shell/lint/testdata/fixtures/parser/sc1129.fixture#L1) (1:3), [while glued to a bang](../internal/shell/lint/testdata/fixtures/parser/sc1129.fixture#L6) (1:6), [until glued to a bang](../internal/shell/lint/testdata/fixtures/parser/sc1129.fixture#L11) (1:6)

## SC1130

- mvdan rejects the script at the keyword that follows, so it is reported as a syntax error whose message names the misspelled keyword. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [then glued to the colon no-op](../internal/shell/lint/testdata/fixtures/parser/sc1130.fixture#L5) (1:14)

## SC1131

- mvdan rejects the script at the keyword that follows, so it is reported as a syntax error whose message names the misspelled keyword. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [elsif with an argument](../internal/shell/lint/testdata/fixtures/parser/sc1131.fixture#L1) (2:1), [elseif glued to a test](../internal/shell/lint/testdata/fixtures/parser/sc1131.fixture#L15) (1:1)

## SC1133

- mvdan rejects this input, so it is reported as a syntax error, not as a lint code whose message says to move the operator to the end of the previous line. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [line starting with a logical and](../internal/shell/lint/testdata/fixtures/parser/sc1070.fixture#L1) (2:1), [line starting with a pipe](../internal/shell/lint/testdata/fixtures/parser/sc1133.fixture#L1) (2:1), [line starting with a logical or](../internal/shell/lint/testdata/fixtures/parser/sc1133.fixture#L7) (2:1), [line starting with a logical and](../internal/shell/lint/testdata/fixtures/parser/sc1133.fixture#L13) (2:1)

## SC1137

- mvdan rejects this input, so it is reported as a syntax error, not as a lint code whose message asks for double parentheses. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [missing second opening parenthesis](../internal/shell/lint/testdata/fixtures/parser/sc1137.fixture#L1) (1:6), [missing second closing parenthesis](../internal/shell/lint/testdata/fixtures/parser/sc1137.fixture#L8) (1:21)

## SC1138

- mvdan rejects this input, so it is reported as a syntax error, not as a lint code whose message asks for parentheses without spaces. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [space between the opening parentheses](../internal/shell/lint/testdata/fixtures/parser/sc1138.fixture#L1) (1:6), [space between the closing parentheses](../internal/shell/lint/testdata/fixtures/parser/sc1138.fixture#L5) (1:21)

## SC1139

- mvdan rejects a word after \]\], so it is reported as a syntax error whose message suggests && or \|\|. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [or between test commands](../internal/shell/lint/testdata/fixtures/parser/sc1139.fixture#L15) (1:20), [and between test commands](../internal/shell/lint/testdata/fixtures/parser/sc1139.fixture#L22) (1:20), [conjunction after the test reports SC1139 instead](../internal/shell/lint/testdata/fixtures/parser/sc1140.fixture#L19) (1:17)

## SC1140

- mvdan rejects this \[\[ \]\] expression, so it is reported as a syntax error instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [nested brackets inside double brackets](../internal/shell/lint/testdata/fixtures/parser/sc1026.fixture#L11) (1:35)
- mvdan rejects a word after \]\], so it is reported as a syntax error whose message suggests && or \|\|. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [extra word after a double bracket test](../internal/shell/lint/testdata/fixtures/parser/sc1140.fixture#L1) (1:16)

## SC1141

- mvdan rejects this input, so it is reported as a syntax error, not as a lint code whose message says to separate the extra word with ; && \|\| or a line break. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [word after a brace group](../internal/shell/lint/testdata/fixtures/parser/sc1141.fixture#L1) (1:13), [word after a loop](../internal/shell/lint/testdata/fixtures/parser/sc1141.fixture#L6) (1:34), [word after a subshell](../internal/shell/lint/testdata/fixtures/parser/sc1141.fixture#L11) (1:11), [process substitution glued to done](../internal/shell/lint/testdata/fixtures/parser/sc1142.fixture#L1) (1:37)

## SC1142

- mvdan rejects this input, so it is reported as a syntax error, not as a lint code whose message suggests done \< \<(...). Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [process substitution glued to done](../internal/shell/lint/testdata/fixtures/parser/sc1142.fixture#L1) (1:37)

## SC1145

- shellcheck aborts the whole script at a malformed directive value (SC1072); this linter reports the invalid value and keeps checking. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [external-sources value starting with a digit is a directive syntax error](../internal/shell/lint/testdata/fixtures/parser/sc1145.fixture#L18) (1:31)

## SC2003

- inside escaped nested backticks shellcheck's columns drift by the removed backslash; this linter reports the expr word itself. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [arithmetic expr nested in escaped backticks inside backticks](../internal/shell/lint/testdata/fixtures/commands/sc2003.fixture#L6) (1:21)
- reported at the actual position of the expr word inside the nested backticks. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [arithmetic expr nested in escaped backticks inside backticks](../internal/shell/lint/testdata/fixtures/commands/sc2003.fixture#L6) (1:22)

## SC2005

- bash expands x$foo to the name it builds before it evaluates the expression, so this is arithmetic, as bash runs it; ShellCheck reads a command substitution instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [name built at run time assigned in arithmetic](../internal/shell/lint/testdata/fixtures/parser/sc1102.fixture#L32) (2:6), [name built at run time incremented in arithmetic](../internal/shell/lint/testdata/fixtures/parser/sc1102.fixture#L41) (2:6)
- bash expands f$x to the name f1 before it evaluates the expression, so this is arithmetic, as bash runs it; ShellCheck reads a command substitution instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [expansion joined to a name in arithmetic](../internal/shell/lint/testdata/fixtures/parser/sc1102.fixture#L48) (2:6)
- @ is the digit 62 in base 64, so bash evaluates 64#@ as arithmetic; ShellCheck reads a command substitution instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [base 64 number with its highest digit](../internal/shell/lint/testdata/fixtures/parser/sc1102.fixture#L55) (1:6)
- bash evaluates an assignment as the middle operand of ?:, so this is arithmetic which assigns a; ShellCheck reads a command substitution instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [assignment in the middle of a ternary](../internal/shell/lint/testdata/fixtures/parser/sc1102.fixture#L61) (1:6)

## SC2006

- an acute accent is a literal character to the shell; SC1077 reports the likely typo instead of treating it as a backtick. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [acute accents around an escaped quote](../internal/shell/lint/testdata/fixtures/parser/sc1077.fixture#L1) (1:7)

## SC2009

- shellcheck aborts at a comment between pipeline stages, but the script is valid and does grep ps output. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [directive at the start of a continued pipeline stage](../internal/shell/lint/testdata/fixtures/directives/misplaced.fixture#L177) (2:1)

## SC2010

- mvdan.cc/sh rejects a doubled !, so there is no tree to inspect. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [leading bangs negate the whole pipeline](../internal/shell/lint/testdata/fixtures/portability/sc2326.fixture#L12) (2:5)

## SC2012

- mvdan.cc/sh rejects ! after a pipe, so there is no tree to inspect. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [negated grep after a pipe](../internal/shell/lint/testdata/fixtures/portability/sc2326.fixture#L1) (2:1)

## SC2016

- \\$HOME is literal in double quotes as well, so the single quotes hide no expansion. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [escaped dollar stays literal in double quotes too](../internal/shell/lint/testdata/fixtures/analytics1/sc2016.fixture#L145) (1:6)
- ${name without } is a syntax error in double quotes, not an expansion. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [braced expansion without its closing brace](../internal/shell/lint/testdata/fixtures/analytics1/sc2016.fixture#L149) (1:6)
- $( without ) is a syntax error in double quotes, not an expansion. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [command substitution without its closing parenthesis](../internal/shell/lint/testdata/fixtures/analytics1/sc2016.fixture#L153) (1:6)
- $$ is the process ID and foo stays literal, so no variable foo is hidden. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [double dollar before a word](../internal/shell/lint/testdata/fixtures/analytics1/sc2016.fixture#L157) (1:6)
- sed reads $ as the last line address of q. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [sed quit on the last line is fine](../internal/shell/lint/testdata/fixtures/analytics1/sc2016.fixture#L165) (1:5)
- sed reads $ as the last line address of a, which appends text. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [sed append glued to its text is fine](../internal/shell/lint/testdata/fixtures/analytics1/sc2016.fixture#L169) (1:5)
- \`do something bad\` does not parse as a command, so double quotes would be a syntax error rather than a substitution. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [backticks around words that are no command](../internal/shell/lint/testdata/fixtures/analytics1/sc2016.fixture#L190) (1:6)
- print does not expand its arguments again. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [other single-quoted expansions are still reported in zsh](../internal/shell/lint/testdata/fixtures/zsh/quotes.fixture#L29) (2:13)
- the U flag does not expand the value. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [other single-quoted expansions are still reported in zsh](../internal/shell/lint/testdata/fixtures/zsh/quotes.fixture#L29) (2:28)

## SC2024

- reported at the start of the &\> operator. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [sudo does not cover the combined output redirection](../internal/shell/lint/testdata/fixtures/commands/sc2024.fixture#L13) (1:21)
- shellcheck points at the \> inside &\>; this linter reports the whole &\> operator. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [sudo does not cover the combined output redirection](../internal/shell/lint/testdata/fixtures/commands/sc2024.fixture#L13) (1:22)

## SC2032

- -s takes KILL as its value, so the duration is 10 and the command is probe; shellcheck skips only the flag words and takes 10 for the command. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [function given to timeout after a valued option](../internal/shell/lint/testdata/fixtures/analytics2/sc2033.fixture#L78) (1:1)

## SC2033

- -s takes KILL as its value, so the duration is 10 and the command is probe; shellcheck skips only the flag words and takes 10 for the command. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [function given to timeout after a valued option](../internal/shell/lint/testdata/fixtures/analytics2/sc2033.fixture#L78) (2:20)

## SC2034

- mvdan rejects the decimal literal as a syntax error, and whole-script variable checks are skipped for scripts that do not parse completely. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [decimal times a variable](../internal/shell/lint/testdata/fixtures/analytics1/sc2079.fixture#L1) (1:11)
- mvdan rejects the decimal subscript as a syntax error, and whole-script variable checks are skipped for scripts that do not parse completely. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [decimal used as an array index](../internal/shell/lint/testdata/fixtures/analytics1/sc2079.fixture#L7) (1:1)
- ${!pointer} reads the variable named by pointer, which is depth. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [indirect expansion is fine](../internal/shell/lint/testdata/fixtures/analytics2/sc2004.fixture#L90) (2:1)
- ShellCheck master (koalaman/shellcheck#3615, unreleased after 0.12.0) and shell-lsp do not count a -z/-n test operand as a read of the variable; 0.12.0 still does. Reported by shell-lsp and ShellCheck master, not by the pinned ShellCheck: [used alone in a double-bracket test](../internal/shell/lint/testdata/fixtures/analytics2/sc2086.fixture#L133) (1:1), [a -z guard that only sets the default leaves the variable unread](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L555) (2:3), [a flag tested with -n is not read even when the test controls a command](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L561) (1:1), [a loop flag tested with -z is not read](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L567) (2:19), [a guard as the last statement of a function](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L574) (4:1), [a guard as the last line of the script](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L582) (1:19), [a guard as the last statement of an if body](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L586) (2:18), [a guard after set -e](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L593) (2:16), [the set -u idiom inside a -z guard](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L621) (1:30), [local in the guard body](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L625) (3:30), [readonly in the guard body](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L634) (1:31), [an array element guarded by -z](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L638) (2:23), [a compound -z and -n test reads only the variable used elsewhere](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L643) (2:49), [a set and a capture tested only with -n and -z after a case that continues the loop](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L734) (2:23, 9:3), [a function's output read elsewhere is fine](../internal/shell/lint/testdata/fixtures/security/sl2014.fixture#L94) (4:3)
- bash assigns mode through declare "mode"="fast", and mode is never read. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [equals sign between quoted parts in declare](../internal/shell/lint/testdata/fixtures/analytics2/sc2140.fixture#L36) (1:9)
- ShellCheck master (koalaman/shellcheck#3615, unreleased after 0.12.0) and shell-lsp do not count the default that : or true assigns through ${v:=d} as a read; 0.12.0 still does. Reported by shell-lsp and ShellCheck master, not by the pinned ShellCheck: [default assignment through colon builtin](../internal/shell/lint/testdata/fixtures/analytics2/sc2223.fixture#L1) (1:3), [default assignment without colon](../internal/shell/lint/testdata/fixtures/analytics2/sc2223.fixture#L6) (1:3), [quoted default assignment is fine](../internal/shell/lint/testdata/fixtures/analytics2/sc2223.fixture#L11) (1:4), [colon-equals default through the colon builtin is never read](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L120) (1:4), [plain equals default through the colon builtin is never read](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L124) (1:4), [true assigning a default through the expansion](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L613) (1:7), [default assignment through the colon builtin](../internal/shell/lint/testdata/fixtures/core/quoting.fixture#L135) (1:3)
- set -a only exports what its own shell assigns afterwards, and here it runs in a subshell; shellcheck turns SC2034 off when set -a appears anywhere in the script. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [allexport in a subshell does not export the parent's assignment](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L368) (2:1)
- dump reads its argument by name through local -n and declare -p, and is called with the names in the names array. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [variables read by name through namerefs, declare -p and indirection](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L384) (13:1, 14:1)
- the nameref alias\_of refers to third, so reading alias\_of reads third. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [variables read by name through namerefs, declare -p and indirection](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L384) (21:1)
- the loop expands every variable whose name ${!pre\_@} lists, pre\_one included. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [a loop over the names of a prefix reads each variable it names](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L427) (2:1)
- file\_env expands ${!var} with var=$1, and is called with PASSWORD. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [a name built after a parameter reads no particular variable](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L437) (8:1)
- ShellCheck master (koalaman/shellcheck#3615, unreleased after 0.12.0) and shell-lsp do not count the default that : or true assigns through ${v:=d} as a read, and ${!LEVEL\_@} lists the names without reading their values; 0.12.0 still counts the default. Reported by shell-lsp and ShellCheck master, not by the pinned ShellCheck: [listing the names of a prefix reads none of their values](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L450) (3:4)
- ShellCheck master (koalaman/shellcheck#3615, unreleased after 0.12.0) and shell-lsp do not count a -z/-n test operand as a read of the variable, and ${!VAR} reads only what its names can be traced to, here the HOMEBREW\_ variables; 0.12.0 still counts the test. Reported by shell-lsp and ShellCheck master, not by the pinned ShellCheck: [a -n test with an untraced indirect expansion elsewhere](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L458) (3:36)
- dump runs declare -p without names, which prints every variable. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [a function that runs declare -p without names prints every variable](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L468) (3:1)
- ${!indirect} reads a variable whose name starts with includes\_. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [a name built from a fixed prefix reads only variables with that prefix](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L475) (2:1, 3:1)
- get expands ${!1}, and is called with picked. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [indirection through positional parameters and subscripted names](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L487) (4:1)
- row expands the variable named by its first argument, and is called with column. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [indirection through positional parameters and subscripted names](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L487) (5:1)
- ${!cell} reads cells\[1\]. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [indirection through positional parameters and subscripted names](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L487) (6:1)
- declare -p without names prints every variable. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [declare -p without names prints every variable](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L504) (2:1, 3:1)
- the nameref ref refers to target, so reading ref reads target. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [ksh namerefs read their target, and ${!ref} only names it](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L512) (2:1)
- ShellCheck master (koalaman/shellcheck#3615, unreleased after 0.12.0) and shell-lsp do not count a read that only picks the variable's own default for itself as a read; 0.12.0 still does. Reported by shell-lsp and ShellCheck master, not by the pinned ShellCheck: [a getopts value that only defaults itself is never read](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L544) (8:1), [a prefix assignment that defaults itself leaves the earlier value unread](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L598) (1:1), [a self default among several prefixes of a function call](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L607) (1:1), [an empty default to itself](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L617) (1:1), [a nameref defaulted to itself](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L648) (3:1), [an element defaulted from the array's own name is never read](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L665) (1:1), [self assignment with a default modifier](../internal/shell/lint/testdata/fixtures/analytics4/sc2269.fixture#L17) (1:1)
- the nameref r refers to v, so shell-lsp counts it as v's reader. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [a nameref defaulted to itself](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L648) (1:1)
- the old value becomes part of the new one, so it is read; ShellCheck master (koalaman/shellcheck#3615) drops every defaulting read inside an assignment to the same name. Reported by ShellCheck master, not by shell-lsp or the pinned ShellCheck: [appending to a default of itself reads the old value](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L655) (2:1), [a default of itself after other text reads the old value](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L660) (2:1)
- ShellCheck master (koalaman/shellcheck#3615, unreleased after 0.12.0) and shell-lsp do not count a -z/-n test operand as a read of the variable, whatever its subscript; 0.12.0 still counts the test. Reported by shell-lsp and ShellCheck master, not by the pinned ShellCheck: [zsh subscript flag in an existence test of a bash script](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L689) (2:1)
- mvdan rejects a subscripted command word as a syntax error, and whole-script variable checks are skipped for scripts that do not parse completely. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [bracket range split by an expansion](../internal/shell/lint/testdata/fixtures/analytics4/sc2211.fixture#L14) (1:1)
- shellcheck ignores an attached -vNAME; printf -vnow assigns now, which nothing reads. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [attached -v name with a lone time conversion](../internal/shell/lint/testdata/fixtures/commands/sc2183.fixture#L75) (1:8)
- read 'arr\[val\]' assigns an element of arr, which is never read. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [quoted array index in read](../internal/shell/lint/testdata/fixtures/commands/sc2313.fixture#L6) (1:6)
- bash parses banner===3 as an assignment of ==3, and banner is never read. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [three equals signs are decoration](../internal/shell/lint/testdata/fixtures/parser/sc1097.fixture#L11) (1:1)
- mvdan rejects the double parentheses as a syntax error, and whole-script variable checks are skipped for scripts that do not parse completely. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [assignment value starting with double parentheses](../internal/shell/lint/testdata/fixtures/parser/sc1116.fixture#L1) (1:1)
- mvdan rejects the nested array as a syntax error, and whole-script variable checks are skipped for scripts that do not parse completely. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [nested array with a space between the parentheses](../internal/shell/lint/testdata/fixtures/parser/sc1116.fixture#L6) (1:1)
- this linter honours a directive written after a command on the same line. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [directive after an assignment-only prefix](../internal/shell/lint/testdata/fixtures/parser/sc1126.fixture#L7) (1:1), [directive directly after for-in](../internal/shell/lint/testdata/fixtures/parser/sc1126.fixture#L12) (1:1)
- zstyle -s assigns theme, which is never read. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [a parameter that zstyle assigns but nothing reads](../internal/shell/lint/testdata/fixtures/zsh/names.fixture#L46) (2:27)

## SC2035

- set -f only stops globbing in its own shell, and here it runs in a subshell; shellcheck turns SC2035 off when set -f appears anywhere in the script. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [noglob in a subshell leaves the parent globbing](../internal/shell/lint/testdata/fixtures/analytics3/sc2035.fixture#L50) (2:4)
- mvdan rejects the capitalised For line as a syntax error. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [capitalised for at the start of a line](../internal/shell/lint/testdata/fixtures/parser/sc1081.fixture#L8) (1:10)
- bash evaluates an assignment as the middle operand of ?:, so this is arithmetic which assigns a; ShellCheck reads a command substitution instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [assignment in the middle of a ternary](../internal/shell/lint/testdata/fixtures/parser/sc1102.fixture#L61) (1:12)

## SC2046

- compgen with these actions prints only names and fixed words, which splitting and globbing leave intact. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [compgen of names and fixed words](../internal/shell/lint/testdata/fixtures/analytics3/sc2207.fixture#L28) (14:6)
- bash expands x$foo to the name it builds before it evaluates the expression, so this is arithmetic, as bash runs it; ShellCheck reads a command substitution instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [name built at run time assigned in arithmetic](../internal/shell/lint/testdata/fixtures/parser/sc1102.fixture#L32) (2:6), [name built at run time incremented in arithmetic](../internal/shell/lint/testdata/fixtures/parser/sc1102.fixture#L41) (2:6)
- bash expands f$x to the name f1 before it evaluates the expression, so this is arithmetic, as bash runs it; ShellCheck reads a command substitution instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [expansion joined to a name in arithmetic](../internal/shell/lint/testdata/fixtures/parser/sc1102.fixture#L48) (2:6)
- @ is the digit 62 in base 64, so bash evaluates 64#@ as arithmetic; ShellCheck reads a command substitution instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [base 64 number with its highest digit](../internal/shell/lint/testdata/fixtures/parser/sc1102.fixture#L55) (1:6)
- bash evaluates an assignment as the middle operand of ?:, so this is arithmetic which assigns a; ShellCheck reads a command substitution instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [assignment in the middle of a ternary](../internal/shell/lint/testdata/fixtures/parser/sc1102.fixture#L61) (1:6)

## SC2050

- mvdan.cc/sh rejects an escaped \< inside \[\[ \]\] as a syntax error; only SC2075 is recovered from that error. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [escaped less than in double brackets](../internal/shell/lint/testdata/fixtures/analytics1/sc2075.fixture#L1) (1:6)

## SC2053

- with GLOB\_SUBST the value of b is a pattern. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [glob\_subst makes the right side of == a pattern](../internal/shell/lint/testdata/fixtures/zsh/globsubst.fixture#L71) (4:10)

## SC2059

- the format variable is only ever assigned fixed text, so no data can reach the format. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [format held in variables assigned only fixed text](../internal/shell/lint/testdata/fixtures/commands/sc2059.fixture#L25) (9:8, 12:9)

## SC2071

- mvdan.cc/sh rejects \>= inside \[\[ \]\] as a syntax error, so no test expression exists to inspect. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [greater or equal against a command substitution](../internal/shell/lint/testdata/fixtures/analytics1/sc2071.fixture#L6) (1:6)
- mvdan.cc/sh rejects an escaped \< inside \[\[ \]\] as a syntax error; only SC2075 is recovered from that error. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [escaped less than in double brackets](../internal/shell/lint/testdata/fixtures/analytics1/sc2075.fixture#L1) (1:6)

## SC2076

- ksh93 matches a quoted right side of =~ as a regex, so the quotes do not make it literal. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [ksh93 reads a quoted right side as a regex](../internal/shell/lint/testdata/fixtures/analytics1/sc2076.fixture#L35) (2:13)
- busybox sh matches a quoted right side of =~ as a regex, so the quotes do not make it literal. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [busybox reads a quoted right side as a regex](../internal/shell/lint/testdata/fixtures/analytics1/sc2076.fixture#L41) (2:13)

## SC2086

- mvdan requires = after name\[...\] in command position; reported as a syntax error instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [bracket range split by an expansion](../internal/shell/lint/testdata/fixtures/analytics4/sc2211.fixture#L14) (1:5)
- shellcheck abandons the script at its parse error; this linter parses it and keeps checking. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [word without an equals sign breaks the parse](../internal/shell/lint/testdata/fixtures/directives/directive-syntax.fixture#L89) (3:6), [keyword followed by more letters breaks the parse](../internal/shell/lint/testdata/fixtures/directives/directive-syntax.fixture#L97) (3:6), [SC prefix without digits is a syntax error](../internal/shell/lint/testdata/fixtures/directives/directive-syntax.fixture#L105) (3:6), [range missing its second code is a syntax error](../internal/shell/lint/testdata/fixtures/directives/directive-syntax.fixture#L114) (3:6), [directive before elif](../internal/shell/lint/testdata/fixtures/directives/misplaced.fixture#L1) (6:17), [plus inside a single bracket test](../internal/shell/lint/testdata/fixtures/parser/sc1076.fixture#L1) (1:6), [slash inside a test](../internal/shell/lint/testdata/fixtures/parser/sc1076.fixture#L16) (1:3), [percent inside a test](../internal/shell/lint/testdata/fixtures/parser/sc1076.fixture#L23) (1:3), [minus followed by a space inside a test](../internal/shell/lint/testdata/fixtures/parser/sc1076.fixture#L30) (1:3), [directive just before an elif branch](../internal/shell/lint/testdata/fixtures/parser/sc1123.fixture#L1) (5:8)
- shellcheck abandons the script at its parse error; this linter keeps checking and a directive in front of a case pattern has no effect. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [directive placed as the first thing of a case branch](../internal/shell/lint/testdata/fixtures/directives/misplaced.fixture#L130) (5:19), [directive in front of a case branch](../internal/shell/lint/testdata/fixtures/parser/sc1124.fixture#L1) (4:14)
- mvdan rejects a dollar-prefixed indexed array append; the line is reported as a syntax error instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [dollar on an indexed append of an array](../internal/shell/lint/testdata/fixtures/parser/sc1066.fixture#L9) (1:1)
- zsh is linted natively, and zsh does not split unquoted parameters; shellcheck falls back to bash. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [unknown shell name in a directive](../internal/shell/lint/testdata/fixtures/parser/sc1103.fixture#L1) (2:6)
- mvdan rejects elseif\[ as a command word and reports a syntax error. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [elseif glued to a test](../internal/shell/lint/testdata/fixtures/parser/sc1131.fixture#L15) (1:9)

## SC2096

- env receives "--split-string bash -e" as one unknown long option and fails; shellcheck matches the text --split-string. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [env --split-string with a separate argument is still one word](../internal/shell/lint/testdata/fixtures/analytics1/sc2096.fixture#L22) (1:1)
- env reads the cluster -vS and splits the rest; shellcheck only accepts -S right after env. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [env -S clustered behind another option is fine](../internal/shell/lint/testdata/fixtures/analytics1/sc2096.fixture#L32) (1:1)
- myenv is not env, so nothing splits its argument; shellcheck matches the text env -S anywhere. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [an interpreter merely ending in env does not split](../internal/shell/lint/testdata/fixtures/analytics1/sc2096.fixture#L42) (1:1)

## SC2102

- before the qualifiers \[1,11\] is a bracket expression with 1 twice. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [a bracket expression before the qualifiers is still checked](../internal/shell/lint/testdata/fixtures/zsh/qualifiers.fixture#L22) (2:14)

## SC2116

- an acute accent is a literal character to the shell, so there is no command substitution whose echo could be useless. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [acute accents around an escaped quote](../internal/shell/lint/testdata/fixtures/parser/sc1077.fixture#L1) (1:7)

## SC2118

- ksh starts make as a coprocess here and runs tee on its own, so nothing is piped; shellcheck 0.12 learned to parse \|& as the ksh coprocess operator and dropped this warning with it. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [ksh script uses pipe-stderr operator](../internal/shell/lint/testdata/fixtures/analytics3/sc2118.fixture#L1) (2:10)

## SC2127

- ksh93 accepts ;;& (sh(1) of ksh93u+m, Compound Commands), and mksh scripts reject it as a syntax error. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [ksh case branch with continue-testing terminator](../internal/shell/lint/testdata/fixtures/analytics3/sc2127.fixture#L9) (2:1)

## SC2140

- deliberate: the backslash-newline between the quotes is removed before the word is formed, so nothing unquoted sits between them; this is the usual way to wrap a long string. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [a string continued on the next line after a backslash-newline](../internal/shell/lint/testdata/fixtures/analytics2/sc2140.fixture#L40) (1:19)

## SC2142

- the alias body escapes the dollar, so awk receives $1 and the shell never reads a positional parameter. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [escaped field reference passed to awk](../internal/shell/lint/testdata/fixtures/commands/sc2142.fixture#L14) (1:7)
- the alias body escapes the dollar, so echo prints $1 literally. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [escaped dollar in the alias body](../internal/shell/lint/testdata/fixtures/commands/sc2142.fixture#L18) (1:7)
- the $9 sits in single quotes inside the alias body, so awk reads it and the shell never does. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [awk program single-quoted inside the alias body](../internal/shell/lint/testdata/fixtures/commands/sc2142.fixture#L22) (1:7)
- $1 belongs to the function the alias defines and calls, which receives the alias arguments. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [positional parameter of a function the alias defines](../internal/shell/lint/testdata/fixtures/commands/sc2142.fixture#L26) (1:7)
- $0 names the shell rather than a positional parameter. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [shell name in an alias](../internal/shell/lint/testdata/fixtures/commands/sc2142.fixture#L30) (1:7)
- ${#1} reads the first positional parameter too; shellcheck only matches $1 and ${1. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [length of a positional parameter in an alias](../internal/shell/lint/testdata/fixtures/commands/sc2142.fixture#L34) (1:7)

## SC2144

- \[\[ \]\] does not glob, so this tests for a file named \*.log. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [a glob without (#q) is not expanded by \[\[ \]\]](../internal/shell/lint/testdata/fixtures/zsh/qualifiers.fixture#L52) (2:7)

## SC2152

- not found is neither a number nor an arithmetic expression. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [a status that is no arithmetic expression is still reported in zsh](../internal/shell/lint/testdata/fixtures/zsh/reads.fixture#L63) (3:10)

## SC2154

- mvdan rejects the quoted operator as a syntax error, and whole-script variable checks are skipped for scripts that do not parse completely. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [quoted greater than in double brackets](../internal/shell/lint/testdata/fixtures/analytics1/sc2075.fixture#L7) (1:11, 1:4)
- mvdan rejects the decimal literal as a syntax error, and whole-script variable checks are skipped for scripts that do not parse completely. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [decimal times a variable](../internal/shell/lint/testdata/fixtures/analytics1/sc2079.fixture#L1) (1:19)
- mvdan rejects the unknown operator as a syntax error, and whole-script variable checks are skipped for scripts that do not parse completely. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [unknown binary operator in double bracket](../internal/shell/lint/testdata/fixtures/analytics2/sc2057.fixture#L1) (1:13, 1:4), [unknown unary operator in double bracket](../internal/shell/lint/testdata/fixtures/analytics2/sc2058.fixture#L6) (1:7)
- test runs the same builtin as \[ without the closing bracket, so its bare operand marks the variable as tested just as \[ does. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [absolute path test with redirection to a variable](../internal/shell/lint/testdata/fixtures/analytics2/sc2065.fixture#L8) (1:15), [test with a less-than redirection](../internal/shell/lint/testdata/fixtures/analytics2/sc2065.fixture#L16) (1:7)
- nameref ref=target assigns ref. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [ksh namerefs read their target, and ${!ref} only names it](../internal/shell/lint/testdata/fixtures/analytics3/sc2034.fixture#L512) (5:7)
- test runs the same builtin as \[ without the closing bracket, so its -z, -n and bare operand checks mark the variable as tested just as \[ does. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [test builtin -z on a braced operand](../internal/shell/lint/testdata/fixtures/analytics3/sc2154.fixture#L245) (1:13), [test builtin -n on a plain operand](../internal/shell/lint/testdata/fixtures/analytics3/sc2154.fixture#L249) (1:13), [test builtin on a bare operand](../internal/shell/lint/testdata/fixtures/analytics3/sc2154.fixture#L253) (1:7), [test builtin by path with -z](../internal/shell/lint/testdata/fixtures/analytics3/sc2154.fixture#L257) (1:19)
- test runs the same builtin as \[ without the closing bracket, so -v declares the name checked just as \[ -v does. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [test builtin -v on a name](../internal/shell/lint/testdata/fixtures/analytics3/sc2154.fixture#L265) (1:32)
- mvdan rejects a subscripted command word as a syntax error, and whole-script variable checks are skipped for scripts that do not parse completely. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [bracket range split by an expansion](../internal/shell/lint/testdata/fixtures/analytics4/sc2211.fixture#L14) (1:5)
- mvdan rejects the spaced let expression as a syntax error, and whole-script variable checks are skipped for scripts that do not parse completely. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [let with spaces around equals](../internal/shell/lint/testdata/fixtures/commands/sc2290.fixture#L15) (1:5)
- a subscript which does not parse as arithmetic, like a b, can only be a string key, as bash would reject it as an index when the script runs, so it reads no variable; shellcheck reads the a of it as one. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [array element keys which are not arithmetic](../internal/shell/lint/testdata/fixtures/parser/acceptance.fixture#L1040) (2:11)
- mvdan rejects the parameter list as a syntax error, and whole-script variable checks are skipped for scripts that do not parse completely. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [parameter names inside the function parentheses](../internal/shell/lint/testdata/fixtures/parser/sc1065.fixture#L1) (2:12, 2:16)
- mvdan rejects the dollar-prefixed assignment as a syntax error, and whole-script variable checks are skipped for scripts that do not parse completely. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [dollar on the name of an array assignment](../internal/shell/lint/testdata/fixtures/parser/sc1066.fixture#L1) (1:1), [dollar on an indexed append of an array](../internal/shell/lint/testdata/fixtures/parser/sc1066.fixture#L9) (1:1)
- an acute accent is a literal character, so stamp=´echo is only a prefix assignment for the command \\"today\\"´ and stamp stays unset. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [acute accents around an escaped quote](../internal/shell/lint/testdata/fixtures/parser/sc1077.fixture#L1) (2:7)
- bash evaluates an assignment as the middle operand of ?:, so this is arithmetic which assigns a; ShellCheck reads a command substitution instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [assignment in the middle of a ternary](../internal/shell/lint/testdata/fixtures/parser/sc1102.fixture#L61) (2:7)
- shell-lsp reads a function body written as (( )) as the arithmetic command bash runs, where ShellCheck reads it as two subshells. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [test operator in an arithmetic function body](../internal/shell/lint/testdata/fixtures/parser/sc1106.fixture#L93) (1:15, 1:8)
- shellcheck abandons the script at its parse error; this linter parses it and keeps checking. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [directive just before an elif branch](../internal/shell/lint/testdata/fixtures/parser/sc1123.fixture#L1) (5:8)
- mvdan rejects elseif\[ as a command word and reports a syntax error, and whole-script variable checks are skipped for scripts that do not parse completely. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [elseif glued to a test](../internal/shell/lint/testdata/fixtures/parser/sc1131.fixture#L15) (1:9)
- vcs\_info only sets vcs\_info\_msg\_ followed by a number and an underscore. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [a numbered vcs\_info message needs digits](../internal/shell/lint/testdata/fixtures/zsh/parameters.fixture#L60) (2:13)
- funcstak is not one of zsh's parameters. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [a misspelt zsh parameter is still unassigned](../internal/shell/lint/testdata/fixtures/zsh/parameters.fixture#L66) (2:13)
- width is read as the padding width and never assigned. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [an unset padding width is reported](../internal/shell/lint/testdata/fixtures/zsh/reads.fixture#L10) (2:18)
- missing is read as an arithmetic variable and never assigned. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [an unset name in a return expression is reported](../internal/shell/lint/testdata/fixtures/zsh/reads.fixture#L72) (3:10)
- after only (s) and (w) the subscript is arithmetic, so n is a variable that is never assigned. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [a word subscript is still arithmetic](../internal/shell/lint/testdata/fixtures/zsh/subscripts.fixture#L23) (3:29)

## SC2156

- sudo runs zsh, which pastes the file name into its script all the same; shellcheck looks only for sh, bash, dash or ksh right after -exec. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [zsh script behind sudo](../internal/shell/lint/testdata/fixtures/commands/sc2156.fixture#L17) (1:40)

## SC2157

- without the space the test sees the single word -f"$config", a non-empty string, so the test is always true. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [no space after a unary operator](../internal/shell/lint/testdata/fixtures/parser/sc1035.fixture#L19) (2:6)
- \[\[ \]\] does not glob, so (N) is literal text unless written as (#qN). Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [a bare qualifier stays literal text inside \[\[ \]\]](../internal/shell/lint/testdata/fixtures/zsh/qualifiers.fixture#L10) (3:12)

## SC2162

- without -r zsh's read removes backslashes from the line as well. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [reading a line in zsh still processes backslashes](../internal/shell/lint/testdata/fixtures/zsh/builtins.fixture#L9) (2:1)

## SC2164

- return "$?" passes on cd's status just as return $? does; shellcheck only recognises the unquoted spelling. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [cd followed by return of its quoted status](../internal/shell/lint/testdata/fixtures/analytics3/sc2164.fixture#L193) (1:15)
- mvdan rejects a word after a subshell as a syntax error and drops the line. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [word after a subshell](../internal/shell/lint/testdata/fixtures/parser/sc1141.fixture#L11) (1:2)

## SC2166

- without the space -a-n is one operand, not the -a conjunction; the missing space itself is SC1035. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [no space after the -a conjunction](../internal/shell/lint/testdata/fixtures/parser/sc1035.fixture#L40) (1:14)
- without the space -o-z is one operand, not the -o conjunction; the missing space itself is SC1035. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [no space after the -o conjunction](../internal/shell/lint/testdata/fixtures/parser/sc1035.fixture#L47) (1:14)
- mvdan.cc/sh ends the \[ command at the unescaped newline, so the -o line is a separate command. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [-o conjunction on the next line of a single bracket test](../internal/shell/lint/testdata/fixtures/parser/sc1080.fixture#L1) (2:3)

## SC2171

- mvdan rejects elseif\[ as a command word and reports a syntax error. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [elseif glued to a test](../internal/shell/lint/testdata/fixtures/parser/sc1131.fixture#L15) (1:14)

## SC2180

- bash rejects a second subscript in arithmetic too, failing on an invalid arithmetic operator when it runs; ShellCheck checks it only outside arithmetic. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [second subscript in bash arithmetic](../internal/shell/lint/testdata/fixtures/portability/sc2180.fixture#L81) (3:10)

## SC2190

- zsh rejects a bare element once the first one has a bracketed key. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [zsh rejects a bare element after a bracketed key](../internal/shell/lint/testdata/fixtures/analytics3/sc2190.fixture#L47) (3:17, 3:24)

## SC2191

- mvdan rejects an expansion followed by = inside an array literal; reported as a syntax error instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [expansion followed by equals and value](../internal/shell/lint/testdata/fixtures/analytics3/sc2191.fixture#L12) (2:13), [arithmetic expansion followed by equals and value](../internal/shell/lint/testdata/fixtures/analytics3/sc2191.fixture#L19) (1:17)

## SC2205

- bash expands x$foo to the name it builds before it evaluates the expression, so this is arithmetic, as bash runs it; ShellCheck reads a command substitution instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [name built at run time assigned in arithmetic](../internal/shell/lint/testdata/fixtures/parser/sc1102.fixture#L32) (2:8), [arithmetic command assigning a name built at run time](../internal/shell/lint/testdata/fixtures/parser/sc1105.fixture#L25) (2:2)
- shell-lsp reads a function body written as (( )) as the arithmetic command bash runs, where ShellCheck reads it as two subshells. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [test operator in an arithmetic function body](../internal/shell/lint/testdata/fixtures/parser/sc1106.fixture#L93) (1:6)

## SC2206

- mvdan rejects an expansion followed by = inside an array literal; reported as a syntax error instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [expansion followed by equals and value](../internal/shell/lint/testdata/fixtures/analytics3/sc2191.fixture#L12) (2:8)

## SC2207

- pgrep prints only process IDs, which splitting and globbing leave intact. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [unquoted brace command substitution in array literal](../internal/shell/lint/testdata/fixtures/analytics3/sc2207.fixture#L12) (1:7)
- compgen with these actions prints only names and fixed words, which splitting and globbing leave intact. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [compgen of names and fixed words](../internal/shell/lint/testdata/fixtures/analytics3/sc2207.fixture#L28) (4:3, 5:3, 6:3)
- shellcheck refuses zsh. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [a command substitution is split into words](../internal/shell/lint/testdata/fixtures/security/sl2024.fixture#L55) (3:6)

## SC2209

- id is a POSIX utility; shellcheck's list of common commands leaves it out. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [assigning the id command](../internal/shell/lint/testdata/fixtures/analytics1/sc2209.fixture#L22) (1:1)

## SC2211

- mvdan requires = after name\[...\] in command position; reported as a syntax error instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [bracket range split by an expansion](../internal/shell/lint/testdata/fixtures/analytics4/sc2211.fixture#L14) (1:1)
- mvdan rejects a dollar-prefixed indexed array append; the line is reported as a syntax error instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [dollar on an indexed append of an array](../internal/shell/lint/testdata/fixtures/parser/sc1066.fixture#L9) (1:1)

## SC2212

- mvdan rejects an empty \[\[ \]\] as a syntax error, so the line is not linted. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [empty double brackets](../internal/shell/lint/testdata/fixtures/analytics4/sc2212.fixture#L7) (1:4)

## SC2219

- mvdan rejects let with spaces around =; the line is reported as a syntax error instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [let with spaces around equals](../internal/shell/lint/testdata/fixtures/commands/sc2290.fixture#L15) (1:1)

## SC2224

- after -- only one operand remains; shellcheck mistakes -- for an abbreviation of --target-directory. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [end-of-options marker leaves a single operand](../internal/shell/lint/testdata/fixtures/commands/sc2224.fixture#L46) (1:1)
- mvdan rejects a parenthesis inside a word; the line is reported as a syntax error instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [parenthesis glued inside a word](../internal/shell/lint/testdata/fixtures/parser/sc1036.fixture#L6) (1:1)

## SC2225

- the shell, like mvdan, keeps a no-break space inside the word, so cp really receives a single operand. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [no-break space between two arguments](../internal/shell/lint/testdata/fixtures/parser/sc1018.fixture#L6) (1:1)

## SC2231

- zsh splits unquoted command substitutions on IFS. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [zsh still splits a command substitution inside a loop glob](../internal/shell/lint/testdata/fixtures/zsh/globsubst.fixture#L9) (2:10)
- with GLOB\_SUBST the value of dir is globbed. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [glob\_subst makes zsh glob the value of a parameter](../internal/shell/lint/testdata/fixtures/zsh/globsubst.fixture#L26) (4:10)
- with SH\_WORD\_SPLIT the value of dir is split. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [sh\_word\_split makes zsh split the value of a parameter](../internal/shell/lint/testdata/fixtures/zsh/globsubst.fixture#L36) (4:10)
- emulating sh sets GLOB\_SUBST and SH\_WORD\_SPLIT. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [sh emulation globs and splits values](../internal/shell/lint/testdata/fixtures/zsh/globsubst.fixture#L46) (4:10)

## SC2232

- sudo -D takes a directory (sudo(8)); shellcheck does not know -D and gives up on the options. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [sudo with a working directory still cannot change directory](../internal/shell/lint/testdata/fixtures/commands/sc2232.fixture#L33) (1:1)

## SC2238

- true is a POSIX utility; shellcheck's list of common commands leaves it out. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [redirect to a file named true](../internal/shell/lint/testdata/fixtures/analytics4/sc2238.fixture#L31) (1:11)

## SC2267

- GNU and BusyBox xargs take the -e end-of-file string only when attached, so -i belongs to sed. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [xargs -e consumes a word then -i follows](../internal/shell/lint/testdata/fixtures/commands/sc2267.fixture#L5) (1:14)
- --null is GNU xargs' long spelling of -0; shellcheck does not know long options and gives up on the options. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [xargs -i after a long option](../internal/shell/lint/testdata/fixtures/commands/sc2267.fixture#L26) (1:14)

## SC2276

- mvdan rejects a dollar-prefixed indexed array append; the line is reported as a syntax error instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [dollar on an indexed append of an array](../internal/shell/lint/testdata/fixtures/parser/sc1066.fixture#L9) (1:1)

## SC2281

- mvdan rejects a dollar-prefixed array assignment; the line is reported as a syntax error instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [dollar on the name of an array assignment](../internal/shell/lint/testdata/fixtures/parser/sc1066.fixture#L1) (1:1)
- zsh assigns positional parameters with 1=value, so only the $ is wrong. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [a dollar on the left of a positional assignment in zsh](../internal/shell/lint/testdata/fixtures/zsh/assignments.fixture#L10) (2:1)

## SC2283

- mvdan rejects =( after a command word as a syntax error, so the line is not linted. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [no dollar but a space before the equals sign](../internal/shell/lint/testdata/fixtures/parser/sc1066.fixture#L25) (1:8)
- bash expands x$foo to the name it builds before it evaluates the expression, so this is arithmetic, as bash runs it; ShellCheck reads a command substitution instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [name built at run time assigned in arithmetic](../internal/shell/lint/testdata/fixtures/parser/sc1102.fixture#L32) (2:16), [arithmetic command assigning a name built at run time](../internal/shell/lint/testdata/fixtures/parser/sc1105.fixture#L25) (2:10)

## SC2288

- mvdan rejects elseif\[ as a command word and reports a syntax error. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [elseif glued to a test](../internal/shell/lint/testdata/fixtures/parser/sc1131.fixture#L15) (1:1)

## SC2290

- mvdan rejects let with spaces around =; the line is reported as a syntax error instead. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [let with spaces around equals](../internal/shell/lint/testdata/fixtures/commands/sc2290.fixture#L15) (1:13)

## SC2295

- with GLOB\_SUBST the value of original is a pattern. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [glob\_subst makes a parameter inside a removal pattern a pattern](../internal/shell/lint/testdata/fixtures/zsh/globsubst.fixture#L95) (5:24)

## SC2296

- ksh93 names variables with dots, like .sh.version (sh(1) of ksh93u+m, Parameter Expansion). Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [ksh special dotted version variable](../internal/shell/lint/testdata/fixtures/analytics3/sc2154.fixture#L177) (2:9)

## SC2311

- ksh93 and mksh keep errexit in command substitutions; only bash outside posix mode clears it. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [ksh keeps errexit in command substitutions](../internal/shell/lint/testdata/fixtures/analytics4/sc2311.fixture#L89) (5:11), [mksh keeps errexit in command substitutions](../internal/shell/lint/testdata/fixtures/analytics4/sc2311.fixture#L98) (5:11)
- shellcheck models SC2311 for bash only, but busybox sh also clears errexit in command substitutions. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [busybox sh clears errexit in command substitutions like bash](../internal/shell/lint/testdata/fixtures/analytics4/sc2311.fixture#L108) (5:11)

## SC2337

- grep -m stops reading early, so under pipefail the writer upstream can fail with SIGPIPE whether or not set -e is on; shellcheck reports -m and -L only under set -e or in a condition. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [max-count grep in the middle of a pipeline](../internal/shell/lint/testdata/fixtures/commands/sc2337.fixture#L27) (2:9)
- grep -L stops reading early, so under pipefail the writer upstream can fail with SIGPIPE whether or not set -e is on; shellcheck reports -m and -L only under set -e or in a condition. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [files-without-match grep in the middle of a pipeline](../internal/shell/lint/testdata/fixtures/commands/sc2337.fixture#L32) (2:23)
- --silent is the same as --quiet; shellcheck only knows the -q and --quiet spellings. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [long silent option is not counted](../internal/shell/lint/testdata/fixtures/commands/sc2337.fixture#L97) (2:18)

## SC2340

- zsh wraps an exit status to 0 to 255 like every other shell. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [exit negative in zsh](../internal/shell/lint/testdata/fixtures/commands/sc2242.fixture#L83) (2:6), [exit above 255 in zsh](../internal/shell/lint/testdata/fixtures/commands/sc2242.fixture#L89) (2:6)

## SC3015

- busybox sh matches =~ as a regex, so it is supported there. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [busybox reads a quoted right side as a regex](../internal/shell/lint/testdata/fixtures/analytics1/sc2076.fixture#L41) (2:10), [busybox quoted, escaped and non-pattern operands are fine](../internal/shell/lint/testdata/fixtures/analytics2/sc2330.fixture#L47) (5:7)

## SC3036

- busybox 1.37 echo accepts -E and prints the backslash escape literally. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [uppercase E flag in busybox](../internal/shell/lint/testdata/fixtures/portability/sc3036.fixture#L21) (3:6)

## SC3038

- -- only ends the options, which POSIX sh, dash and busybox sh all accept. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [end of options before the command in sh](../internal/shell/lint/testdata/fixtures/portability/sc3038.fixture#L11) (2:6)
- busybox 1.37 exec takes -a to set the command name. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [command name set with -a in busybox](../internal/shell/lint/testdata/fixtures/portability/sc3038.fixture#L16) (3:6)

## SC3040

- dash added pipefail in 0.5.13, and Debian 13 and Ubuntu 24.04 still ship 0.5.12. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [pipefail in dash before 0.5.13](../internal/shell/lint/testdata/fixtures/portability/sc3040.fixture#L16) (2:8)
- dash 0.5.13 rejects set -o posix. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [posix mode in dash](../internal/shell/lint/testdata/fixtures/portability/sc3040.fixture#L21) (2:8)
- busybox 1.37 sh rejects set -o emacs. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [emacs editing mode in busybox](../internal/shell/lint/testdata/fixtures/portability/sc3040.fixture#L26) (3:8)

## SC3041

- dash 0.5.13 rejects set -B. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [brace expansion flag in dash](../internal/shell/lint/testdata/fixtures/portability/sc3041.fixture#L27) (2:5)

## SC3045

- dash 0.5.13 rejects hash -v with "Illegal option -v"; shellcheck allows it. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [hash verbose in dash is not supported](../internal/shell/lint/testdata/fixtures/portability/sc3045.fixture#L139) (2:6)
- busybox 1.37 ulimit rejects -p ("invalid option"); shellcheck checks busybox ulimit flags against dash's list, which has -p. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [ulimit pipe size is not in busybox](../internal/shell/lint/testdata/fixtures/portability/sc3045.fixture#L166) (3:8)
- busybox 1.37 ulimit accepts -e; shellcheck checks busybox ulimit flags against dash's list, which lacks it. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [ulimit nice limit in busybox is fine](../internal/shell/lint/testdata/fixtures/portability/sc3045.fixture#L172) (3:8)
- busybox 1.37 read takes -t, as well as -s, -n, -d and -u. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [read timeout in busybox is fine](../internal/shell/lint/testdata/fixtures/portability/sc3045.fixture#L178) (3:9)
- busybox 1.37 export takes -n to remove the export attribute. Reported by the pinned ShellCheck and ShellCheck master, not by shell-lsp: [export -n in busybox is fine](../internal/shell/lint/testdata/fixtures/portability/sc3045.fixture#L185) (3:8)

## SL1001

- shell-lsp native injection check; shellcheck has no taint analysis. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [argument interpolated into eval'd code](../internal/shell/lint/testdata/fixtures/security/sl1001.fixture#L1) (3:18), [input read at run time](../internal/shell/lint/testdata/fixtures/security/sl1001.fixture#L37) (3:12), [arguments reach a function parameter](../internal/shell/lint/testdata/fixtures/security/sl1001.fixture#L43) (2:25), [forwarded arguments](../internal/shell/lint/testdata/fixtures/security/sl1001.fixture#L55) (2:19), [option values](../internal/shell/lint/testdata/fixtures/security/sl1001.fixture#L61) (4:16), [eval joins its arguments into code](../internal/shell/lint/testdata/fixtures/security/sl1001.fixture#L71) (2:33)

## SL1002

- shell-lsp native injection check; shellcheck has no taint analysis. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [argument interpolated into a shell -c script](../internal/shell/lint/testdata/fixtures/security/sl1002.fixture#L1) (2:17), [through sudo](../internal/shell/lint/testdata/fixtures/security/sl1002.fixture#L11) (2:18), [su runs its -c argument](../internal/shell/lint/testdata/fixtures/security/sl1002.fixture#L21) (2:41), [env in front of the shell](../internal/shell/lint/testdata/fixtures/security/sl1002.fixture#L26) (2:30), [setsid and timeout with a duration](../internal/shell/lint/testdata/fixtures/security/sl1002.fixture#L31) (2:30), [a shell option with its value before -c](../internal/shell/lint/testdata/fixtures/security/sl1002.fixture#L36) (2:26), [a plus option with its value before -c](../internal/shell/lint/testdata/fixtures/security/sl1002.fixture#L41) (2:24), [the script after the end of options](../internal/shell/lint/testdata/fixtures/security/sl1002.fixture#L46) (2:15)

## SL1003

- shell-lsp native injection check; shellcheck has no taint analysis. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [arithmetic on an argument when enabled](../internal/shell/lint/testdata/fixtures/security/sl1003.fixture#L1) (4:7, 5:10, 6:4)
- shell-lsp native injection check; mksh evaluates array subscripts in arithmetic like bash. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [mksh runs code in arithmetic subscripts like bash](../internal/shell/lint/testdata/fixtures/security/sl1003.fixture#L41) (4:7)
- shell-lsp native injection check; %s copies the argument's text, while %d and %x print only a number. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [printf with only numeric conversions prints a plain number](../internal/shell/lint/testdata/fixtures/security/sl1003.fixture#L49) (8:4)

## SL1004

- shell-lsp native injection check; shellcheck has no taint analysis. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [argument interpolated into a sourced path](../internal/shell/lint/testdata/fixtures/security/sl1004.fixture#L1) (2:13)

## SL1005

- shell-lsp native check; shellcheck does not flag downloaded code run unchecked. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [a download piped into a shell](../internal/shell/lint/testdata/fixtures/security/sl1005.fixture#L1) (2:45, 3:43, 4:39), [a download run through -c, process substitution, source and eval](../internal/shell/lint/testdata/fixtures/security/sl1005.fixture#L10) (2:7, 3:21, 4:6, 5:8, 6:39, 7:6)

## SL1006

- shell-lsp native check; shellcheck does not look at file modes. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [octal modes on ssh files](../internal/shell/lint/testdata/fixtures/security/sl1006.fixture#L1) (2:11, 3:11, 4:12, 5:15), [symbolic modes that grant others write](../internal/shell/lint/testdata/fixtures/security/sl1006.fixture#L12) (2:11, 3:13, 4:24, 5:12, 6:12), [system directories and homes](../internal/shell/lint/testdata/fixtures/security/sl1006.fixture#L25) (2:11, 3:14, 4:12, 5:11, 6:11, 7:11, 8:11), [behind sudo and env](../internal/shell/lint/testdata/fixtures/security/sl1006.fixture#L42) (2:19, 3:37), [mkdir and install modes](../internal/shell/lint/testdata/fixtures/security/sl1006.fixture#L49) (2:14, 3:22, 4:24, 5:18, 6:21), [rc files only count directly in the home directory](../internal/shell/lint/testdata/fixtures/security/sl1006.fixture#L95) (2:11, 4:11)

## SL2001

- shell-lsp native check; shellcheck does not report uncalled functions. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [a helper nothing calls](../internal/shell/lint/testdata/fixtures/security/sl2001.fixture#L1) (2:1), [only called from an unused function](../internal/shell/lint/testdata/fixtures/security/sl2001.fixture#L8) (3:1)
- shell-lsp native check; only an uncalled function calls inner. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [only called from an unused function](../internal/shell/lint/testdata/fixtures/security/sl2001.fixture#L8) (2:1)
- shell-lsp native check; nothing calls helper and nothing marks the file as sourced or interactive. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [a zsh script whose helper nothing calls](../internal/shell/lint/testdata/fixtures/security/sl2001.fixture#L91) (2:1)

## SL2002

- shell-lsp native check; shellcheck does not validate @ transformations. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [lower-case q is not a transformation](../internal/shell/lint/testdata/fixtures/security/sl2002.fixture#L1) (3:14)
- shell-lsp native check; shellcheck does not validate @ transformations; bash only rejects the operator when the parameter is set, so the script still parses. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [a template placeholder inside a parameter name](../internal/shell/lint/testdata/fixtures/security/sl2002.fixture#L13) (2:19)

## SL2003

- shell-lsp native check; shellcheck does not check the names declaration commands assign. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [a dash in an exported name](../internal/shell/lint/testdata/fixtures/security/sl2003.fixture#L1) (2:8), [a name starting with a digit in a function](../internal/shell/lint/testdata/fixtures/security/sl2003.fixture#L6) (3:9), [a template placeholder in an exported name](../internal/shell/lint/testdata/fixtures/security/sl2003.fixture#L17) (2:8)

## SL2004

- shell-lsp native check; shellcheck does not flag a trap that only lives in a subshell. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [a trap set inside a command substitution or pipeline stage](../internal/shell/lint/testdata/fixtures/security/sl2004.fixture#L1) (2:7, 3:29)

## SL2005

- shell-lsp native check; exit only leaves the command substitution and nothing checks the assignment's status. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [command substitution with newline before close](../internal/shell/lint/testdata/fixtures/parser/acceptance.fixture#L490) (1:22)
- shell-lsp native check; shellcheck does not flag exit lost in a subshell. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [exit inside a command substitution or pipeline stage nobody checks](../internal/shell/lint/testdata/fixtures/security/sl2005.fixture#L1) (2:18, 4:21, 5:45)

## SL2006

- shell-lsp native check; shellcheck does not track temporary files. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [temporary files and directories that are never removed](../internal/shell/lint/testdata/fixtures/security/sl2006.fixture#L1) (2:8, 5:8)

## SL2007

- shell-lsp native check; shellcheck does not pair pushd with popd. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [pushd in a function without popd](../internal/shell/lint/testdata/fixtures/security/sl2007.fixture#L1) (3:3)

## SL2008

- shell-lsp native check; bash runs into "bad substitution" here and shellcheck does not report it. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [an expansion bash rejects is not a constant operand](../internal/shell/lint/testdata/fixtures/analytics1/sc2050.fixture#L44) (2:4), [unquoted array expansions with text after the parameter](../internal/shell/lint/testdata/fixtures/analytics1/sc2068.fixture#L51) (2:14, 2:21, 2:6), [the subscript of an expansion bash rejects is no glob](../internal/shell/lint/testdata/fixtures/analytics1/sc2125.fixture#L47) (2:3), [unquoted expansions with text after the parameter](../internal/shell/lint/testdata/fixtures/analytics2/sc2086.fixture#L414) (2:14, 2:22, 2:29, 2:6), [an operator right after the brace applies to the empty name](../internal/shell/lint/testdata/fixtures/analytics2/sc2296.fixture#L31) (1:15, 1:23, 1:31, 1:39, 1:7), [an extglob after an operator applies the operator to the empty name](../internal/shell/lint/testdata/fixtures/analytics2/sc2301.fixture#L28) (1:17, 1:6), [the names read by expansions with text after the parameter](../internal/shell/lint/testdata/fixtures/analytics3/sc2154.fixture#L398) (1:17, 1:27, 1:7, 2:22, 2:31, 2:7), [an expansion with text after the parameter uses the variable](../internal/shell/lint/testdata/fixtures/analytics3/sc2154.fixture#L414) (2:7), [a quoted word after the parameter joins its name](../internal/shell/lint/testdata/fixtures/analytics3/sc2154.fixture#L419) (2:7), [expansions bash parses but rejects when it runs them](../internal/shell/lint/testdata/fixtures/security/sl2008.fixture#L1) (2:7, 3:7, 5:7), [text after the parameter that no expansion can hold](../internal/shell/lint/testdata/fixtures/security/sl2008.fixture#L17) (3:17, 3:27, 3:36, 3:51, 3:61, 3:7, 4:16, 4:27, 4:37, 4:47, 4:55, 4:7)
- bash runs into "bad substitution" on ${} before it could treat the word as a command name. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [empty braced expansion before equals](../internal/shell/lint/testdata/fixtures/analytics4/sc2276.fixture#L7) (1:1)

## SL2009

- shell-lsp native check for directives that silence nothing; shellcheck has no such check. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [a directive for a finding that is no longer there](../internal/shell/lint/testdata/fixtures/security/sl2009.fixture#L1) (4:22), [one code of a list is unused](../internal/shell/lint/testdata/fixtures/security/sl2009.fixture#L9) (4:29), [a range and an unknown code that silence nothing](../internal/shell/lint/testdata/fixtures/security/sl2009.fixture#L17) (4:22)
- shellcheck has no SC9999 either, and shell-lsp reports disabling a code it does not run. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [a range and an unknown code that silence nothing](../internal/shell/lint/testdata/fixtures/security/sl2009.fixture#L17) (4:36)

## SL2010

- shell-lsp native check; shellcheck does not decode $'...' escapes. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [a NUL escape truncates the string](../internal/shell/lint/testdata/fixtures/security/sl2010.fixture#L1) (2:7, 3:5, 4:6, 5:5)

## SL2011

- shell-lsp native check; shellcheck does not compare arithmetic bounds. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [bounds that exclude each other](../internal/shell/lint/testdata/fixtures/security/sl2011.fixture#L1) (3:20, 4:15, 5:20, 9:21), [a chain with an unrelated condition in between](../internal/shell/lint/testdata/fixtures/security/sl2011.fixture#L17) (4:25), [negative bounds](../internal/shell/lint/testdata/fixtures/security/sl2011.fixture#L24) (3:14)

## SL2012

- shell-lsp native check; shellcheck does not report unparenthesised && inside \|\|. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [and before or](../internal/shell/lint/testdata/fixtures/security/sl2012.fixture#L1) (3:19), [or before and](../internal/shell/lint/testdata/fixtures/security/sl2012.fixture#L7) (3:10), [and groups on both sides of one or](../internal/shell/lint/testdata/fixtures/security/sl2012.fixture#L13) (3:23), [longer chains are reported once per or](../internal/shell/lint/testdata/fixtures/security/sl2012.fixture#L19) (3:19, 4:28), [mix inside parentheses](../internal/shell/lint/testdata/fixtures/security/sl2012.fixture#L27) (3:23), [zsh shares the precedence](../internal/shell/lint/testdata/fixtures/security/sl2012.fixture#L54) (3:19), [ksh shares the precedence](../internal/shell/lint/testdata/fixtures/security/sl2012.fixture#L61) (3:19)

## SL2013

- shell-lsp native check; shellcheck does not report relative source paths. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [paths relative to the working directory](../internal/shell/lint/testdata/fixtures/security/sl2013.fixture#L1) (3:3, 4:8, 5:3), [bash looks a name without a slash up in PATH and the working directory](../internal/shell/lint/testdata/fixtures/security/sl2013.fixture#L14) (3:8), [sh and dash look a name without a slash up only in PATH](../internal/shell/lint/testdata/fixtures/security/sl2013.fixture#L21) (3:3, 4:3), [zsh source also tries the working directory, dot does not](../internal/shell/lint/testdata/fixtures/security/sl2013.fixture#L31) (3:8, 4:3), [a variable holding a relative path](../internal/shell/lint/testdata/fixtures/security/sl2013.fixture#L42) (4:3)

## SL2014

- shell-lsp native check; shellcheck does not ask for local. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [assignments, loops, read and arithmetic without local](../internal/shell/lint/testdata/fixtures/security/sl2014.fixture#L1) (4:3, 5:7, 6:11, 7:6, 8:16), [reported once per variable and function](../internal/shell/lint/testdata/fixtures/security/sl2014.fixture#L19) (4:3, 9:3), [local before the assignment is fine, after it is not](../internal/shell/lint/testdata/fixtures/security/sl2014.fixture#L36) (6:3), [a variable read in another function that assigns it too](../internal/shell/lint/testdata/fixtures/security/sl2014.fixture#L108) (4:7, 7:7), [dash has local](../internal/shell/lint/testdata/fixtures/security/sl2014.fixture#L150) (4:3), [ksh needs the function keyword for typeset to be local](../internal/shell/lint/testdata/fixtures/security/sl2014.fixture#L160) (4:3), [mksh has local in both function forms](../internal/shell/lint/testdata/fixtures/security/sl2014.fixture#L175) (4:3, 8:3), [zsh](../internal/shell/lint/testdata/fixtures/security/sl2014.fixture#L192) (4:3)

## SL2015

- shell-lsp native check; shellcheck does not track reassigned globals. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [a global set twice at the top level](../internal/shell/lint/testdata/fixtures/security/sl2015.fixture#L1) (5:1, 7:1), [a default overridden later is a new value](../internal/shell/lint/testdata/fixtures/security/sl2015.fixture#L57) (5:3, 8:31), [functions that change top-level globals](../internal/shell/lint/testdata/fixtures/security/sl2015.fixture#L70) (11:7, 6:3, 8:3)

## SL2016

- shell-lsp native check; without shopt -s extglob bash rejects \*(cache) as a syntax error. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [unquoted extended glob after ipath](../internal/shell/lint/testdata/fixtures/commands/sc2061.fixture#L6) (1:23)
- shell-lsp native check; shellcheck does not track the glob options a pattern needs. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [an extended glob in arguments without shopt is a syntax error](../internal/shell/lint/testdata/fixtures/security/sl2016.fixture#L1) (2:7), [shopt in the same function comes too late](../internal/shell/lint/testdata/fixtures/security/sl2016.fixture#L12) (4:9), [shopt on the same line comes too late](../internal/shell/lint/testdata/fixtures/security/sl2016.fixture#L21) (2:25), [an extended glob in a case pattern without shopt](../internal/shell/lint/testdata/fixtures/security/sl2016.fixture#L26) (3:3), [an extended glob in an expansion is matched literally without shopt](../internal/shell/lint/testdata/fixtures/security/sl2016.fixture#L38) (2:12), [globstar without shopt only matches one level](../internal/shell/lint/testdata/fixtures/security/sl2016.fixture#L43) (2:10), [shopt in a subshell does not reach the shell around it](../internal/shell/lint/testdata/fixtures/security/sl2016.fixture#L59) (3:7), [globstar set in a command substitution does not reach the loop](../internal/shell/lint/testdata/fixtures/security/sl2016.fixture#L71) (3:10)
- shell-lsp native check; zsh matches these literally without setopt extendedglob. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [extended glob operators without setopt extendedglob](../internal/shell/lint/testdata/fixtures/zsh/patterns.fixture#L1) (2:10, 3:10, 4:17)

## SL2017

- shell-lsp native check; shellcheck does not check that capture variables are ever set. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [BASH\_REMATCH without =~](../internal/shell/lint/testdata/fixtures/security/sl2017.fixture#L1) (2:9)
- shell-lsp native check; no (#b) pattern or =~ here sets $match. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [parameters the shell and its modules set are assigned](../internal/shell/lint/testdata/fixtures/zsh/parameters.fixture#L40) (2:66)
- shell-lsp native check; no (#m) pattern or =~ here sets $MATCH. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [parameters the shell and its modules set are assigned](../internal/shell/lint/testdata/fixtures/zsh/parameters.fixture#L40) (2:73)
- shell-lsp native check; nothing in the script sets this capture variable. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [match is read without (#b)](../internal/shell/lint/testdata/fixtures/zsh/patterns.fixture#L49) (2:17), [MATCH needs (#m), not (#b)](../internal/shell/lint/testdata/fixtures/zsh/patterns.fixture#L61) (3:21)

## SL2018

- shell-lsp native check; shellcheck predates the patsub\_replacement option of bash 5.2. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [an unquoted ampersand in the replacement](../internal/shell/lint/testdata/fixtures/security/sl2018.fixture#L1) (2:16)

## SL2019

- shell-lsp native check; zsh rejects these patterns. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [a bad pattern](../internal/shell/lint/testdata/fixtures/zsh/patterns.fixture#L40) (3:12, 4:12)

## SL2020

- shell-lsp native check; $(pwd) forks a subshell for what $PWD holds. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [command substitution in the glob word](../internal/shell/lint/testdata/fixtures/analytics4/sc2231.fixture#L8) (1:13), [zsh still splits a command substitution inside a loop glob](../internal/shell/lint/testdata/fixtures/zsh/globsubst.fixture#L9) (2:10)
- shell-lsp native check; shellcheck does not suggest the shell's own way of doing this. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [basename of one value, and dirname, which bash cannot match exactly](../internal/shell/lint/testdata/fixtures/security/sl2020.fixture#L1) (2:6), [pwd](../internal/shell/lint/testdata/fixtures/security/sl2020.fixture#L8) (2:6), [tr and cut on one value](../internal/shell/lint/testdata/fixtures/security/sl2020.fixture#L14) (2:7, 3:5), [grep for a fixed string in one value](../internal/shell/lint/testdata/fixtures/security/sl2020.fixture#L24) (2:4), [basename and dirname in zsh](../internal/shell/lint/testdata/fixtures/security/sl2020.fixture#L41) (2:6, 3:5)

## SL2021

- shell-lsp native check; shellcheck does not flag $(cat file). Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [cat into a substitution is optional](../internal/shell/lint/testdata/fixtures/security/sl2020.fixture#L34) (3:8)

## SL2022

- shell-lsp native check; shellcheck does not check the escapes of =~ regular expressions. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [\\d in an unquoted regular expression](../internal/shell/lint/testdata/fixtures/security/sl2022.fixture#L1) (2:11), [\\d in a quoted regular expression](../internal/shell/lint/testdata/fixtures/security/sl2022.fixture#L6) (2:11), [GNU escapes written directly in the word](../internal/shell/lint/testdata/fixtures/security/sl2022.fixture#L11) (2:11, 2:14), [\\d in zsh](../internal/shell/lint/testdata/fixtures/security/sl2022.fixture#L28) (2:12)

## SL2023

- shell-lsp native check; shellcheck does not know that bash 5.1 reads this list as key value pairs. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [bash reads a bracketed element of a pair list as a literal key](../internal/shell/lint/testdata/fixtures/security/sl2023.fixture#L1) (3:8), [bash reads a bracketed element of a pair list as a literal value](../internal/shell/lint/testdata/fixtures/security/sl2023.fixture#L10) (3:6), [a pair list appended to an associative array](../internal/shell/lint/testdata/fixtures/security/sl2023.fixture#L18) (3:9)
- zsh rejects \[key\]=value in a key value list. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [zsh rejects a bracketed element in a pair list](../internal/shell/lint/testdata/fixtures/security/sl2023.fixture#L28) (3:8), [zsh rejects a bracketed element in the value position of a pair list](../internal/shell/lint/testdata/fixtures/security/sl2023.fixture#L36) (3:6)

## SL2024

- bash 5.1 reads the lone element as a key and gives it an empty value; shellcheck does not count the elements of a key value list. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [associative array literal with a plain element](../internal/shell/lint/testdata/fixtures/analytics3/sc2190.fixture#L1) (2:7), [typeset -A then append a plain element](../internal/shell/lint/testdata/fixtures/analytics3/sc2190.fixture#L8) (2:10)
- zsh rejects a key value list with an odd number of elements. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [zsh rejects an odd number of elements in a pair list](../internal/shell/lint/testdata/fixtures/security/sl2024.fixture#L1) (3:8), [zsh rejects an odd pair list in a declaration](../internal/shell/lint/testdata/fixtures/security/sl2024.fixture#L9) (2:19), [zsh rejects an odd pair list appended to an associative array](../internal/shell/lint/testdata/fixtures/security/sl2024.fixture#L16) (3:5), [a quoted expansion is one word](../internal/shell/lint/testdata/fixtures/security/sl2024.fixture#L77) (3:14)
- shell-lsp native check; shellcheck does not count the elements of a key value list. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [bash gives the last key of an odd pair list an empty value](../internal/shell/lint/testdata/fixtures/security/sl2024.fixture#L24) (3:8)

## SL3002

- shell-lsp native check; sed reads the address $, the command p and then refix as extra characters. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [sed -n with a dollar and a word starting with p](../internal/shell/lint/testdata/fixtures/analytics1/sc2016.fixture#L21) (1:11)
- shell-lsp native check; sed reads the address $ and then the unknown command 1. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [sed rejects a dollar digit so it is reported](../internal/shell/lint/testdata/fixtures/analytics1/sc2016.fixture#L181) (1:7)
- shell-lsp native check; GNU xargs takes the -e end-of-file string only when attached, so it runs sed with the script foo. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [xargs -e consumes a word then -i follows](../internal/shell/lint/testdata/fixtures/commands/sc2267.fixture#L5) (1:17)

## SL4001

- all also enables the Google style checks, which shellcheck does not have. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [enable all turns on every optional check](../internal/shell/lint/testdata/fixtures/directives/directive-syntax.fixture#L159) (1:1), [enable all turns on every optional check](../internal/shell/lint/testdata/fixtures/directives/enable-optional.fixture#L19) (1:1)
- shell-lsp style guide check; shellcheck does not prescribe a shebang. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [env bash is reported](../internal/shell/lint/testdata/fixtures/security/sl4001.fixture#L13) (1:1), [another path to bash is reported](../internal/shell/lint/testdata/fixtures/security/sl4001.fixture#L19) (1:1), [sh is reported](../internal/shell/lint/testdata/fixtures/security/sl4001.fixture#L25) (1:1), [zsh is reported](../internal/shell/lint/testdata/fixtures/security/sl4001.fixture#L31) (1:1)

## SL4002

- all also enables the Google style checks, which shellcheck does not have. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [enabled through the all keyword](../internal/shell/lint/testdata/fixtures/analytics1/sc2002.fixture#L12) (2:1), [enable all turns on every optional check](../internal/shell/lint/testdata/fixtures/directives/directive-syntax.fixture#L159) (3:1), [enable all turns on every optional check](../internal/shell/lint/testdata/fixtures/directives/enable-optional.fixture#L19) (3:1)
- shell-lsp style guide check; shellcheck does not ask for a file header. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [code right after the shebang](../internal/shell/lint/testdata/fixtures/security/sl4002.fixture#L18) (3:1), [code after blank and bare comment lines](../internal/shell/lint/testdata/fixtures/security/sl4002.fixture#L24) (5:1), [libraries need a header too](../internal/shell/lint/testdata/fixtures/security/sl4002.fixture#L32) (2:1)

## SL4003

- shell-lsp style guide check; shellcheck does not read TODO comments. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [todo comments without an owner](../internal/shell/lint/testdata/fixtures/security/sl4003.fixture#L9) (3:3, 4:3, 5:3, 6:5, 7:15, 8:11)

## SL4004

- shell-lsp style guide check; shellcheck does not ask for function comments. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [a long function without a comment](../internal/shell/lint/testdata/fixtures/security/sl4004.fixture#L10) (3:1), [a directive above a function is not its comment](../internal/shell/lint/testdata/fixtures/security/sl4004.fixture#L64) (5:1), [every function of a library needs a comment](../internal/shell/lint/testdata/fixtures/security/sl4004.fixture#L83) (4:1)

## SL4005

- shell-lsp style guide check; shellcheck does not read function comments. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [every section missing](../internal/shell/lint/testdata/fixtures/security/sl4005.fixture#L24) (6:1), [arguments through shift and getopts, globals written](../internal/shell/lint/testdata/fixtures/security/sl4005.fixture#L37) (6:1), [stderr is output](../internal/shell/lint/testdata/fixtures/security/sl4005.fixture#L69) (5:1)

## SL4006

- shell-lsp style guide check; shellcheck does not limit script length. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [a script of 101 lines](../internal/shell/lint/testdata/fixtures/security/sl4006.fixture#L104) (1:1), [a library of 101 lines](../internal/shell/lint/testdata/fixtures/security/sl4006.fixture#L208) (1:1)

## SL4007

- shell-lsp style guide check; shellcheck does not ask for a main function. Reported by shell-lsp, not by the pinned ShellCheck or ShellCheck master: [functions but no main](../internal/shell/lint/testdata/fixtures/security/sl4007.fixture#L12) (4:1), [main not called last](../internal/shell/lint/testdata/fixtures/security/sl4007.fixture#L19) (6:1), [main called the wrong way](../internal/shell/lint/testdata/fixtures/security/sl4007.fixture#L28) (5:1), [main with a redirect is not the plain call](../internal/shell/lint/testdata/fixtures/security/sl4007.fixture#L37) (5:1)
