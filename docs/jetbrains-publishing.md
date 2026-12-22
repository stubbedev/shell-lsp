# Building and publishing the JetBrains plugin

The plugin lives in `editors/jetbrains`. It is Kotlin built with Gradle and
the IntelliJ Platform Gradle Plugin, and runs the server through the IDE's
built-in LSP client.

## Building and testing

From `editors/jetbrains`, inside `nix develop` (which provides JDK 25, the version in
`editors/jetbrains/.java-version`):

| Command | What it does |
| --- | --- |
| `./gradlew test` | Unit tests (served files, binary lookup, installing the bundled server, settings) |
| `./gradlew buildPlugin` | Builds `build/distributions/shell-lsp-jetbrains-<version>.zip`; with `-PserverDist=../../dist` it carries the servers `just dist v0.0.0` built, which a release version requires |
| `./gradlew verifyPluginStructure verifyPlugin` | Checks `plugin.xml` and runs the IntelliJ Plugin Verifier against the IDEs listed in `build.gradle.kts`, failing on deprecated, internal and experimental API |
| `./gradlew runIde` | Starts a sandbox IDE with the plugin installed |

The build generates two inputs instead of keeping copies:

- `ServedLanguage`, the files the plugin starts the server for, from
  `editors/languages.json`, which is the output of `shell-lsp languages --json`.
  A Go test fails when that file and the server disagree; regenerate it with
  `go test ./internal/cli -run TestLanguagesJSONIsWhatTheEditorsRead -update`.
- The plugin and tool window icons, scaled from `editors/vscode/icon.svg`
  using its `viewBox` (or its pixel `width` and `height` when it has none).

CI runs `test buildPlugin verifyPluginStructure verifyPlugin` in
`.github/workflows/jetbrains.yml` on every pull request and push to `main`
that touches the plugin, and keeps the zip as the `jetbrains-plugin` artifact.

## Releases

Pushing a `v*` tag runs `.github/workflows/release.yml`. Once its other jobs
have succeeded, it calls `jetbrains.yml` as a reusable workflow, whose
`publish` job checks out the tagged commit and:

1. sets the plugin version to the tag without the `v`
   (`-PpluginVersion=1.2.3`); the build refuses a version without release
   notes in `docs/releases/v<version>.md`, which become the change notes;
2. tests, builds and verifies the plugin, then signs it with
   `signPlugin` and checks the signature with `verifyPluginSignature`;
3. attaches `shell-lsp-jetbrains-<version>-signed.zip` to the GitHub release;
4. uploads it to the JetBrains Marketplace with `publishPlugin` if
   `JETBRAINS_MARKETPLACE_TOKEN` is set, and otherwise skips that step with a
   notice in the run summary.

Plain versions such as `v1.2.3` go to the Marketplace's default channel.
Pre-release tags such as `v1.2.3-rc.1` (any version with a `-`) go to the
`eap` channel, which users only see after adding
`https://plugins.jetbrains.com/plugins/eap/list` under Settings | Plugins |
gear menu | Manage Plugin Repositories.

The plugin zip carries the release's binaries for every platform, checked
against `SHA256SUMS`. On first use the plugin copies the one for its platform
into the IDE's system directory and runs it there, so an update can replace the
plugin while a server runs.

## One-time setup

### Signing certificate

The Marketplace only accepts signed plugins. Create a private key and a
self-signed certificate chain once, as described in
<https://plugins.jetbrains.com/docs/intellij/plugin-signing.html>:

```sh
openssl genpkey -aes-256-cbc -algorithm RSA -out private_encrypted.pem -pkeyopt rsa_keygen_bits:4096
openssl rsa -in private_encrypted.pem -out private.pem
openssl req -key private.pem -new -x509 -days 3650 -out chain.crt
```

Keep `private_encrypted.pem` and its password; `private.pem` is only needed
to create the certificate and can be deleted afterwards.

### Marketplace token

Sign in at <https://plugins.jetbrains.com> with the JetBrains account that
owns the plugin, open your profile, My Tokens, and generate a token.

### Marketplace listing

The plugin is listed at <https://plugins.jetbrains.com/plugin/37323-shell-lsp>
under the vendor `stubbedev`. The Marketplace cannot create a plugin from
`publishPlugin`, so its first version (0.5.33) was built with
`./gradlew -PpluginVersion=<version> buildPlugin signPlugin` from
`editors/jetbrains`, with the signing secrets below exported, and uploaded by
hand at <https://plugins.jetbrains.com/plugin/add>. Every later tag publishes
on its own through the workflow. The plugin ID `dev.stubbedev.shell-lsp` in
`plugin.xml` must never change, or the Marketplace treats it as a new plugin.

### Repository secrets

In the GitHub repository, Settings, Secrets and variables, Actions, add:

| Secret | Value |
| --- | --- |
| `JETBRAINS_CERTIFICATE_CHAIN` | The whole content of `chain.crt` |
| `JETBRAINS_PRIVATE_KEY` | The whole content of `private_encrypted.pem` |
| `JETBRAINS_PRIVATE_KEY_PASSWORD` | The password of `private_encrypted.pem` |
| `JETBRAINS_MARKETPLACE_TOKEN` | The Marketplace token |

Without the token, releases build, verify and attach the plugin zip to the
GitHub release and do not publish it; the zip is signed when the three
signing secrets are set. With the token, the signing secrets are required,
since the Marketplace takes only signed plugins: a token without them fails
the `publish` job. The secrets are only handed to the steps that check, sign
and publish.
