# Editor setup

shell-lsp speaks LSP over stdio and needs no arguments. Put the binary on
`PATH` (release binaries, `nix profile install github:stubbedev/shell-lsp`, or
`go install github.com/stubbedev/shell-lsp@latest`) and point your editor at
`shell-lsp`; the VS Code extension, the JetBrains plugin and the Zed extension can also download it for you. Settings go into `initializationOptions` or the `shellLsp`
configuration section; the [README](../README.md#configuration) lists the keys.

## Neovim

Neovim 0.11 and later:

```lua
vim.lsp.config("shell_lsp", {
  cmd = { "shell-lsp" },
  filetypes = { "sh", "bash", "zsh", "ksh" },
  root_markers = { ".git" },
})
vim.lsp.enable("shell_lsp")
```

Neovim 0.9 and 0.10, from an `FileType` autocommand:

```lua
vim.api.nvim_create_autocmd("FileType", {
  pattern = { "sh", "bash", "zsh", "ksh" },
  callback = function(args)
    vim.lsp.start({
      name = "shell-lsp",
      cmd = { "shell-lsp" },
      root_dir = vim.fs.root(args.buf, { ".git" }) or vim.fn.getcwd(),
    })
  end,
})
```

`vim.fs.root` needs 0.10; on 0.9 use
`vim.fs.dirname(vim.fs.find({ ".git" }, { upward = true })[1])`.
The repository's `scripts/nvim-smoke.lua` exercises the 0.9 form in CI.

To show which shell a buffer is linted as, and switch it, ask the server with
the `shellLsp/documentDialect` and `shellLsp/setDialect` requests (see
[Dialects](shell.md#dialects)). On Neovim 0.11 and later, with the
`shell_lsp` configuration above, this keeps the shell in the statusline, marked
with `?` when it is only guessed, and adds `:ShellDialect dash` to record a
shell as a `# shellcheck shell=` directive and `:ShellDialect` to remove it:

```lua
local function refresh_dialect(buf)
  for _, client in ipairs(vim.lsp.get_clients({ bufnr = buf, name = "shell_lsp" })) do
    client:request("shellLsp/documentDialect", { textDocument = vim.lsp.util.make_text_document_params(buf) }, function(err, result)
      if err == nil and result ~= nil then
        vim.b[buf].shell_dialect = result.guessed and (result.dialect .. "?") or result.dialect
        vim.b[buf].shell_dialect_why = result.description
        vim.cmd.redrawstatus()
      end
    end, buf)
  end
end

vim.api.nvim_create_autocmd({ "LspAttach", "BufEnter", "InsertLeave", "TextChanged" }, {
  callback = function(args)
    refresh_dialect(args.buf)
  end,
})

vim.api.nvim_create_user_command("ShellDialect", function(opts)
  local buf = vim.api.nvim_get_current_buf()
  local client = vim.lsp.get_clients({ bufnr = buf, name = "shell_lsp" })[1]
  if client == nil then
    return
  end
  local dialect = opts.args ~= "" and opts.args or vim.NIL
  local params = { textDocument = vim.lsp.util.make_text_document_params(buf), dialect = dialect }
  client:request("shellLsp/setDialect", params, function(err, edit)
    if err == nil and edit ~= nil then
      vim.lsp.util.apply_workspace_edit(edit, client.offset_encoding)
    end
  end, buf)
end, { nargs = "?" })

vim.o.statusline = "%f %{get(b:, 'shell_dialect', '')} %m"
```

## Helix

`~/.config/helix/languages.toml`:

```toml
[language-server.shell-lsp]
command = "shell-lsp"

[[language]]
name = "bash"
language-servers = ["shell-lsp"]
```

Helix's `bash` language covers `.sh`, `.bash`, `.zsh` and the usual rc files;
shell-lsp detects the actual dialect per file.
Helix has no way to send the custom `shellLsp/documentDialect` request, so it
cannot show which shell a file is linted as; write a `# shellcheck shell=`
directive to choose one.

## Zed

Install the Shell LSP extension: run `zed: extensions` from the command
palette, search for "Shell LSP" and install it. It needs Zed 0.205 or later.

The extension registers shell-lsp for the languages Zed knows by these names:
Shell Script (built into Zed), Bats, Make, Just, Dockerfile, Nix and HCL (from
the Bats, Make, Just, Dockerfile, Nix and Terraform extensions; install those
for the files to get a language at all). Zed decides which files belong to
each language, so a `.ksh`, `.dash` or `.mkshrc` file, which Zed's Shell
Script language does not claim, is only served after you add it under
`file_types` in your settings:

```json
{
  "file_types": {
    "Shell Script": ["ksh", "dash", "mkshrc", "kshrc"]
  }
}
```

It runs the binary named by `lsp.shell-lsp.binary.path`, else `shell-lsp` on
`PATH`, else the binary for your platform from the latest release, which it
downloads once, verifies against the release's `SHA256SUMS` and keeps in the
extension's directory. The server's settings go under `lsp.shell-lsp`, as
`initialization_options` or as `settings` (sent as the `shellLsp`
configuration section, and reread when they change); the
[README](../README.md#configuration) lists the keys:

```json
{
  "lsp": {
    "shell-lsp": {
      "binary": { "path": "/usr/local/bin/shell-lsp" },
      "settings": { "dialect": "bash", "lint": { "exclude": ["SC2034"] } }
    }
  }
}
```

Zed starts every language server registered for a language, so turn off the
ones that answer the same files twice, such as `bash-language-server`, nil,
nixd or terraform-ls, through `language_servers` in the language's settings:

```json
{
  "languages": {
    "Shell Script": { "language_servers": ["shell-lsp", "!bash-language-server", "..."] },
    "Nix": { "language_servers": ["shell-lsp", "!nil", "!nixd", "..."] }
  }
}
```

Zed has no way for an extension to send a language server custom requests,
so it cannot show which shell a file is linted as; a `# shellcheck shell=`
directive chooses it.

## VS Code

Install the Shell LSP extension, `stubbedev.shell-lsp`, in any of these ways:

- from the Visual Studio Marketplace: search for "Shell LSP" in the
  Extensions view, or run `code --install-extension stubbedev.shell-lsp`;
- from [Open VSX](https://open-vsx.org) in VSCodium and other editors that use
  it, under the same name;
- from a release: download `shell-lsp-<version>.vsix` from the
  [release page](https://github.com/stubbedev/shell-lsp/releases) and run
  `code --install-extension shell-lsp-<version>.vsix`, or pick "Install from
  VSIX..." in the Extensions view's `...` menu.

The extension starts the server for Shell Script documents and for `.bats`
files and `bats` shebangs. It runs the binary named by `shellLsp.path` (an
absolute path, set in user settings), else `shell-lsp` on `PATH`, else a
binary it downloaded earlier. When it finds none it offers to download the
release binary for its own version, verifies it against the release's
`SHA256SUMS` before saving it, and keeps it in the extension's storage.
Prebuilt binaries cover Linux and Windows on x64 and arm64 and macOS on
arm64; on other platforms install the server yourself and set
`shellLsp.path`.

The server's settings are VS Code settings under `shellLsp`
(`shellLsp.dialect`, `shellLsp.lint.exclude`, `shellLsp.format.indent`, and
so on; the [README](../README.md#configuration) lists the keys) and may differ per workspace folder.
Only values you set are sent to the server, so `.editorconfig` still decides
whatever you leave at its default. `shellLsp.trace.server` logs the protocol
traffic to the Shell LSP output. The commands "Shell LSP: Restart Server",
"Shell LSP: Show Output", "Shell LSP: Fix All Auto-Fixable Problems",
"Shell LSP: Run Bats File" and "Shell LSP: Choose the Shell to Lint As" are
in the command palette; reference-count code lenses open the references peek.
The status bar shows the shell the active script is linted as and what
decided it, and clicking it chooses another. More in the extension's
[README](../editors/vscode/README.md).

## JetBrains IDEs

The Shell LSP plugin, `dev.stubbedev.shell-lsp`, runs the server through the
IDE's built-in LSP client in IntelliJ IDEA, GoLand, PyCharm, WebStorm, CLion,
RubyMine, PhpStorm, RustRover, Rider and DataGrip 2026.2 and later, the
first release with the platform's current LSP API (`LspClient`). The free
IntelliJ IDEA has the LSP client; open-source builds of IntelliJ IDEA and
Android Studio do not and cannot install the plugin. Plugin versions up to
0.5.33 also run in 2025.2.1 to 2026.1, and the Marketplace keeps offering the
last of those to IDEs older than 2026.2. Install it in either of these ways:

- from the [JetBrains Marketplace](https://plugins.jetbrains.com/plugin/37323-shell-lsp): Settings | Plugins |
  Marketplace, search for "Shell LSP", or click "Install" on the listing with
  the IDE open;
- from a release: download `shell-lsp-jetbrains-<version>-signed.zip` from the
  [release page](https://github.com/stubbedev/shell-lsp/releases) and pick
  "Install Plugin from Disk..." in the gear menu of Settings | Plugins.

The plugin starts the server for shell scripts (`.sh`, `.bash`, `.zsh`,
`.ksh`, `.dash`, startup files such as `.bashrc`, and files without an
extension whose shebang names a shell), `.bats` files and `bats` shebangs,
Makefiles, justfiles, Dockerfiles, `.nix` files and `.hcl` files, by file
name like the server: the build generates the list from
`shell-lsp languages --json`. It runs the binary named in its path setting, else
`shell-lsp` on `PATH`, else a binary it downloaded earlier. When it finds none
it offers to download the release binary for its own version, verifies it
against the release's `SHA256SUMS` before saving it, and keeps it in the IDE's
system directory. Prebuilt binaries cover the same platforms as the VS Code
extension.

Settings | Tools | Shell LSP holds the binary path, for every project, and
the server's settings for the current project: the shell to lint as, the lint
profile, excluded and optional checks, the formatting style and Nix
evaluation. Formatting options left at "Default" are not sent, so
`.editorconfig` still decides them. The plugin has no protocol trace setting;
the IDE logs the LSP traffic when `#com.intellij.platform.lsp` is added in
Help | Diagnostic Tools | Debug Log Settings. Tools | Shell LSP has "Restart
Server", "Show Output" (the server's log in the Shell LSP tool window), "Fix
All Auto-Fixable Problems", "Choose the Shell to Lint As" and "Run Bats File";
running Bats tests and recipes is refused in untrusted projects. The IDE's
Language Services status bar widget shows the server and restarts it.

Turn off other analysis of the same files, or the IDE reports every problem
twice: the ShellCheck inspection of the bundled Shell Script plugin
(Settings | Editor | Inspections | Shell Script), and the inspections of
Makefile, Dockerfile, Nix or HCL plugins you have installed.

Tagged releases publish the plugin from `.github/workflows/jetbrains.yml`
once the release workflow has finished: it builds and checks the plugin with
the IntelliJ Plugin Verifier against the oldest and newest supported IDEs,
signs it, attaches the signed zip to the GitHub release and uploads it to the
Marketplace. Pre-release tags go to the Marketplace's `eap` channel.
[Publishing the JetBrains plugin](jetbrains-publishing.md) has the details.

## Any other client

Run `shell-lsp` over stdio for shell buffers. `shell-lsp languages` prints
the files to start it for and the language identifier to send for each, and
`shell-lsp languages --json` prints the same for a program to read. It negotiates UTF-8, UTF-16 or
UTF-32 positions, uses pull diagnostics when the client supports them and
pushes them otherwise.

## Shell in other files

shell-lsp also lints the shell inside Makefile and justfile recipes,
Dockerfile `RUN` instructions and Nix strings
([Shell in other files](hosts.md#shell-in-other-files)) when the editor
sends it those files; it reads the language identifiers `makefile`, `make`,
`just`, `dockerfile`, `nix` and `hcl`. For justfiles, Makefiles and Dockerfiles it is
a complete language server of its own
([Justfiles, Makefiles and Dockerfiles natively](hosts.md#justfiles-makefiles-and-dockerfiles-natively)):
attach it alone, without just-lsp, a make language server or a Dockerfile
language server, so the file gets one set of diagnostics, symbols and
formatting. The VS Code extension attaches to Makefiles and Dockerfiles on its
own, and to justfiles when an extension gives them the `just` language; it declares
the `nix` language for `.nix` files and the `hcl` language for `.hcl` files itself,
with no other extension needed. Elsewhere, add the file types next to the shell ones. In
Neovim, add `"make"`, `"just"`, `"dockerfile"`, `"nix"` and `"hcl"` to `filetypes` (or
to the `FileType` pattern). For `.hcl` files it checks the syntax and formats like
`hclfmt`, and docker-bake files get navigation, completion and checks of their
targets, variables and functions ([rules](rules.md#hcl-files)); terraform-ls and
other HCL servers on the same files answer twice. For Nix files it follows imports, flakes, module
trees, overlays and the shell in strings across files without evaluating them
([Nix files](nix.md)). It replaces nixd and nil: do not run them on the
same files, or the editor gets every answer twice. The setting `nix.evaluate`, off by default,
also evaluates flakes with `nix`, to complete and describe NixOS, home-manager and
flake-parts options and nixpkgs attributes. That can fetch the flake's inputs over
the network, uses CPU for as long as an evaluation runs, and keeps results in a
disk cache. It needs `nix` on `PATH`:

```lua
vim.lsp.config("shell_lsp", {
  cmd = { "shell-lsp" },
  filetypes = { "sh", "bash", "zsh", "ksh", "make", "just", "dockerfile", "nix", "hcl" },
  root_markers = { ".git" },
})
```

In Helix, list shell-lsp for the `make`, `just`, `dockerfile`, `nix` and `hcl`
languages:

```toml
[[language]]
name = "make"
language-servers = ["shell-lsp"]

[[language]]
name = "just"
language-servers = ["shell-lsp"]

[[language]]
name = "dockerfile"
language-servers = ["shell-lsp"]

[[language]]
name = "nix"
language-servers = ["shell-lsp"]

[[language]]
name = "hcl"
language-servers = ["shell-lsp"]
```

Helix's `hcl` language also covers Terraform's `.tf` files. shell-lsp reads those
as plain HCL, without Terraform's schema, and formats them like `hclfmt`, which
leaves out the Terraform rewrites of `terraform fmt`; keep terraform-ls for them by
listing shell-lsp after it, or not at all.

In Zed, the Shell LSP extension attaches to Make, Just, Dockerfile, Nix and HCL
files on its own once the extensions providing those languages are installed
([Zed](#zed)).

## Commands and capabilities for client authors

`workspace/executeCommand` accepts:

| Command | Arguments | Effect |
| --- | --- | --- |
| `shellLsp.fixAll` | document URI | Applies every non-overlapping safe lint fix in the document via `workspace/applyEdit` |
| `shellLsp.applyEdit` | `WorkspaceEdit` | Applies the edit via `workspace/applyEdit`; code actions use it for clients without code action literal support |
| `shellLsp.showReferences` | `{uri, position}` | Returns the reference locations a reference-count code lens stands for |
| `shellLsp.runBats` | `{uri, test?}` | Runs the Bats file, or only the named test, and reports the results; an error for a document that is not a Bats file |
| `shellLsp.runRecipe` | `{uri, name, arguments?}` | Runs the justfile recipe or Makefile target with the given arguments, reports the exit status and returns `{exitCode, output, truncated}`; an error when the arguments do not fit its parameters |
| `shellLsp.listRecipes` | none | Lists every recipe and target in the workspace as `{uri, path, name, tool, argv, cwd, parameters}`, where `argv` runs it |

Two experimental client capabilities change what the server offers:
`shellLsp.promptsForArguments` adds "▶ Run…" lenses on recipes with required
parameters ([details](hosts.md#justfiles-makefiles-and-dockerfiles-natively)), and
`shellLsp.runsInTerminal` adds "▶ nix develop" lenses whose client-side command
`shellLsp.runInTerminal` receives `{name, argv, cwd}` ([details](nix.md#everything-else)).
Two requests show and set the shell a document is linted as
([Dialects](shell.md#dialects)):

| Request | Params | Result |
| --- | --- | --- |
| `shellLsp/documentDialect` | `{textDocument, position?}`; with a position in a justfile, Makefile or Nix file, the shell of the recipe or string there | `{selectable, dialect, source, evidence, guessed, description}`, plus `{directive, dialects}` when `selectable` is `true`: whether a directive can choose the shell (`false` for [shell in other files](hosts.md#shell-in-other-files), whose host decides it), the shell, what decided it (`default`, `override`, `shellcheckrc`, `editorconfig`, `directive`, `shebang`, `completionTag`, `fileName`, `extension`, `languageId`, `modeline`, or for shell in other files `hostSetting` and `hostDefault`), the text that did, whether that is a guess, a sentence to show, whether a header shell directive exists, and the shells that can be chosen |
| `shellLsp/setDialect` | `{textDocument, dialect}` | The `WorkspaceEdit` that adds or updates the header directive for `dialect`, or removes it when `dialect` is `null`; `null` when nothing changes; an error for shell in other files |

Every other method is in [lsp-methods.md](lsp-methods.md).

## Windows

The Windows binary is `shell-lsp.exe`; put it on `PATH` or point the
editor at it. Everything else works as on Linux and macOS, with these
differences:

- Document URIs may name a drive (`file:///c%3A/...`) or a UNC share
  (`file://server/share/...`), and paths compare case-insensitively.
- Command completion lists the programs on `PATH` whose extension is in
  `PATHEXT`, without the extension (`git` for `git.exe`).
- Man pages, for hover and option completion, come from `MANPATH`
  (separated by `;`) and from the `share\man` and `man` directories next to
  each `PATH` entry, which covers the trees MSYS2 and Git for Windows
  install. There are no further default locations.
- Bats tests run through the `bash.exe` of Git for Windows or MSYS2 found on
  `PATH`. The WSL launcher in `System32` is skipped because it cannot see
  Windows paths. A `bats.cmd` or `bats.exe` launcher, such as the one npm
  installs, runs directly. Each run is placed in its own job object, so
  stopping it, or the server exiting, ends every process the suite started.
