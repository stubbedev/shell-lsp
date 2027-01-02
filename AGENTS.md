# Working on shell-lsp

shell-lsp is a hyper-optimised language server, linter and formatter. Three
things decide every change, in this order: it is correct, it is fast, and it
sits in the domain that owns it.

## Correctness

- **The real shell is the oracle.** What a shell accepts or does is found by
  running it, in every dialect and release we support, never from memory or
  from another tool. `corpus/` holds the recorded comparisons; see
  [docs/corpus.md](docs/corpus.md).
- **Fix the rule, not the script.** Probe the neighbouring forms and the
  negative cases, then implement what the shell really does. A known
  difference is a bug to close; a deliberate one is recorded with its reason.
- **Every fix carries a test** of the behaviour, and a new parse is checked
  for its tree, its positions, its printed form and each dialect.
- **Clean room.** [CLEAN_ROOM.md](CLEAN_ROOM.md) says what may inform the code.

## Performance

- **No duplicate work.** A script is read once, lexed once and parsed once, and
  everything else is derived from that tree and its index. Before computing
  anything, find out who already knows it; if two places need it, move it to
  the one that has it, even if that takes a refactor.
- **The memory layout is deliberate.** Nodes come from slabs, positions are
  packed, rare fields live in side structs such as `ParamExtras`, and
  `nodesize_test.go` holds the hot nodes to their size. Use padding or a side
  struct; never grow a hot node.
- **Nothing extra on the common path.** No allocation, system call, lookahead
  or map lookup that ordinary input pays for. Rare syntax is reached behind a
  check of one byte or the dialect. No rescanning, no quadratic lookahead.
- **Measure.** Compare `-benchmem` before and after a change to the lexer,
  parser, index, lint dispatch or server (`just bench-compare`). More
  allocations or time need a reason in the commit message. An optimisation
  that does not show in a measurement is not kept.
- Unsafe memory access and arenas come from `stubbedev/memory-go`, never from
  code written here.

## Structure

- **One domain per package.** [docs/development.md](docs/development.md#layout)
  lists the groups; each imports only the groups below it, which `depguard`
  enforces. Shell, embedded and host languages stay apart.
- **SOLID.** One reason to change per type and file; small interfaces shaped by
  their caller; effects (files, processes, clock, environment) built at the
  edge and passed in; a new case is a new table entry or implementation, not
  another branch on a kind.
- **One definition of each fact.** Literals with a meaning are named constants
  in the package that owns them: tokens and keywords in `syntax`, dialect
  differences in `dialect.Construct`, check codes in `finding`. Tests use them
  too.
- **No comments that restate code.** A comment gives a reason the code cannot,
  such as a rule of a shell.

## Workflow

- Run the tests of the packages you touched, `golangci-lint run` on them, and
  `go vet`; CI runs the rest.
- Generated files (`docs/divergences.md`, the baselines in `corpus/`) are
  rewritten by their commands and never edited by hand, apart from the
  categories in the baselines.
- One logical change per commit, and its message says why.
- Agents working side by side own separate areas, and no work is done twice.
