# Building and publishing the Zed extension

The extension lives in `editors/zed`: `extension.toml` registers shell-lsp as
a language server, and a Rust crate compiled to WebAssembly (`wasm32-wasip2`,
against `zed_extension_api` 0.7.0, which needs Zed 0.205 or later) finds or
downloads the server and passes it its settings.

## Building and testing

From `editors/zed`, inside `nix develop` (which provides `rustup`; Zed also
compiles dev extensions with the `rustup` toolchain):

```sh
rustup toolchain install stable --profile minimal --target wasm32-wasip2 --component clippy,rustfmt
cargo +stable test
cargo +stable clippy --target wasm32-wasip2 --all-targets -- -D warnings
cargo +stable build --release --target wasm32-wasip2
```

The tests check the release asset names and `SHA256SUMS` handling, and that
the Zed languages in `extension.toml` map onto exactly the language
identifiers in `editors/languages.json`, the output of
`shell-lsp languages --json`. To try the extension, run `zed: install dev
extension` from the command palette and pick `editors/zed`; start Zed with
`zed --foreground` to see the extension's output.

CI runs the same checks in `.github/workflows/zed.yml` on every pull request
and push to `main` that touches the extension.

## Versions

The extension has its own version, in `version` of both
`editors/zed/extension.toml` and `editors/zed/Cargo.toml` (CI fails when they
differ). It is not the server's version: the extension always downloads the
latest non-pre-release server, so a server release needs no new extension
version. Bump it when the extension itself changes, in the commit that
changes it.

## Releases

Pushing a `v*` tag runs `.github/workflows/release.yml`. When it has
finished successfully, the `publish` job of `zed.yml` runs (a `workflow_run`
trigger on the `release` workflow; pre-release tags are skipped, since the
extension only downloads non-pre-release servers). It reads the extension
version at the tag and compares it with the `shell-lsp` entry of
[`zed-industries/extensions`](https://github.com/zed-industries/extensions)'
`extensions.toml`:

- the same version: nothing to publish, a notice says so;
- a different version: it syncs the fork `<owner>/extensions` with upstream,
  points the `extensions/shell-lsp` submodule at the tagged commit, sets
  `version` in `extensions.toml`, pushes the branch `shell-lsp-<version>` to
  the fork and opens a pull request to `zed-industries/extensions`. Zed's
  maintainers review and merge it, and their CI builds and publishes the
  extension;
- no entry yet: the job fails, because the first submission is manual.

Without the `ZED_EXTENSIONS_TOKEN` secret the job skips with a notice.

## One-time setup

### Fork

Fork `zed-industries/extensions` to the personal account that owns this
repository (the job pushes to `<repository owner>/extensions`). Zed asks for
forks under personal accounts rather than organizations, so their staff can
push fixes to the pull request.

### First submission

Follow Zed's [publishing guide](https://zed.dev/docs/extensions/publishing/publishing-guide)
once by hand, from a clone of the fork:

```sh
git submodule add https://github.com/stubbedev/shell-lsp.git extensions/shell-lsp
git -C extensions/shell-lsp checkout <tag of a release>
```

and add to `extensions.toml`, with `version` equal to `editors/zed/extension.toml`
at that commit:

```toml
[shell-lsp]
submodule = "extensions/shell-lsp"
path = "editors/zed"
version = "0.1.0"
```

then run `pnpm sort-extensions`, commit, push and open the pull request. The
extension directory carries its own `LICENSE` (a link to the repository's MIT
license), which Zed's CI requires. Every later version goes through the
workflow.

### Repository secret

In the GitHub repository, Settings, Secrets and variables, Actions, add:

| Secret | Value |
| --- | --- |
| `ZED_EXTENSIONS_TOKEN` | A classic personal access token of the fork's owner with the `public_repo` and `workflow` scopes: pushing to the fork and opening the pull request on `zed-industries/extensions` need the first, syncing the fork when upstream changed its workflows needs the second |

The token is only handed to the two steps of the `publish` job that check for
it and open the pull request.
