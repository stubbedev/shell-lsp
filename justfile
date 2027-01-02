# shell-lsp dev tasks.

export CGO_ENABLED := "0"

# List all recipes with their descriptions.
default:
    @just --list

# Run every release gate in order: vet, format, lint, test, build.
check: vet fmt-check lint test build

# Static analysis of every package with go vet.
vet:
    go vet ./...

# Lint every package; settings live in .golangci.yml.
lint:
    golangci-lint run

# Apply the fixes golangci-lint can make on its own.
lint-fix:
    golangci-lint run --fix

# Run the test suite for every package.
test:
    go test ./...

# Compile-check every package; the output is discarded.
build:
    go build -o /dev/null ./...

# Format every Go source in place with gofmt.
fmt:
    gofmt -w .

# Fail when gofmt would change any Go source, which golangci-lint does not check; hidden directories such as .worktrees are left out.
fmt-check:
    #!/usr/bin/env bash
    set -euo pipefail
    unformatted="$(gofmt -l -- *.go */)"
    if [[ -n "$unformatted" ]]; then
        printf 'gofmt would reformat these files; run just fmt:\n%s\n' "$unformatted" >&2
        exit 1
    fi

# Compare diagnostics and completion recall with bash-language-server; rewrites docs/crosscheck.md.
crosscheck:
    #!/usr/bin/env bash
    set -euo pipefail
    bin="$(mktemp -d)"
    trap 'rm -rf "$bin"' EXIT
    go build -o "$bin/shell-lsp" .
    go run ./cmd/crosscheck -ours "$bin/shell-lsp"

# Label new lint fixtures with shellcheck's findings, then check every fixture against it.
fixtures:
    go test ./internal/shell/lint -run Shellcheck -update
    go test ./internal/shell/lint

# Fetch the pinned SPDX License List and rewrite the license and exception identifiers the Dockerfile label checks accept.
spdx version="3.27.0":
    #!/usr/bin/env bash
    set -euo pipefail
    dir="$(mktemp -d)"
    trap 'rm -rf "$dir"' EXIT
    base="https://raw.githubusercontent.com/spdx/license-list-data/v{{ version }}/json"
    out=internal/host/dockerfile/hadolint/spdx
    for list in licenses exceptions; do
        curl -fsSL --max-time 60 -o "$dir/$list.json" "$base/$list.json"
    done
    { echo "# SPDX License List {{ version }}"; yq -p json -o yaml -r '.licenses[] | select(.isDeprecatedLicenseId == false) | .licenseId' "$dir/licenses.json" | LC_ALL=C sort; } > "$dir/licenses.txt"
    { echo "# SPDX License List {{ version }}"; yq -p json -o yaml -r '.exceptions[] | select(.isDeprecatedLicenseId == false) | .licenseExceptionId' "$dir/exceptions.json" | LC_ALL=C sort; } > "$dir/exceptions.txt"
    mkdir -p "$out"
    mv "$dir/licenses.txt" "$out/licenses.txt"
    mv "$dir/exceptions.txt" "$out/exceptions.txt"

# Compare the linter with shellcheck, code by code, over every shell script under the given paths.
lintcheck +paths:
    go run ./cmd/lintcheck compare {{ paths }}

# Fetch the repositories pinned in corpus/repos.txt into the user cache directory.
corpus-fetch:
    go run ./cmd/lintcheck fetch

# Compare the linter with shellcheck over the corpus; fails when corpus/shellcheck.md no longer matches.
corpus-shellcheck: corpus-fetch
    go run ./cmd/lintcheck shellcheck

# Compare the parser with the real shells' -n over the corpus; fails on differences corpus/shells.txt lacks.
corpus-shells: corpus-fetch
    go run ./cmd/lintcheck shells

# Ask every release of every shell in containers about corpus/probes.txt and the lint fixtures; fails on differences corpus/shell-versions.txt lacks.
shell-versions:
    go run ./cmd/lintcheck versions

# Rewrite corpus/shell-versions.txt; classify new entries by hand.
shell-versions-baseline:
    go run ./cmd/lintcheck versions -update

# Analyse the corpus justfiles, Makefiles and Dockerfiles, checking them against just, make and BuildKit; fails when corpus/hosts.txt no longer matches.
corpus-hosts: corpus-fetch
    go run ./cmd/lintcheck hosts

# Lint the recipes of the corpus justfiles and Makefiles; fails when corpus/recipes.md no longer matches.
corpus-recipes: corpus-fetch
    go run ./cmd/lintcheck recipes

# Run every corpus comparison.
corpus-check: corpus-shellcheck corpus-shells corpus-hosts corpus-recipes

# Rewrite corpus/shellcheck.md, corpus/shells.txt, corpus/hosts.txt and corpus/recipes.md from the corpus; classify new shells entries by hand.
corpus-baseline: corpus-fetch
    go run ./cmd/lintcheck shellcheck -update
    go run ./cmd/lintcheck shells -update
    go run ./cmd/lintcheck hosts -update
    go run ./cmd/lintcheck recipes -update

# Compare the Nix checks with statix and deadnix; fails when corpus/nix-lint.md no longer matches.
corpus-nix-lint:
    go run ./cmd/lintcheck nixlint

# Rewrite corpus/nix-lint.md.
corpus-nix-lint-baseline:
    go run ./cmd/lintcheck nixlint -update

nix_parity_reports := cache_directory() / "shell-lsp" / "nixparity"

# Compare shell-lsp with a Nix language server (nixd or nil) over the fixtures of corpus/nix; reports land in the user cache directory.
nix-parity theirs="nixd": (_nix-parity-fixtures theirs "report")

# Compare shell-lsp with nixd over the fixtures of corpus/nix; fails when a count no longer matches its baseline in corpus/nix.
nix-parity-check: (_nix-parity-fixtures "nixd" "check")

# Rewrite the parity baselines in corpus/nix from the current code and nixd; review the diff.
nix-parity-baseline: (_nix-parity-fixtures "nixd" "update")

_nix-parity-fixtures theirs mode:
    #!/usr/bin/env bash
    set -euo pipefail
    for dir in corpus/nix/*/; do
        fixture="$(basename "$dir")"
        baseline="corpus/nix/$fixture.parity.json"
        case "{{ mode }}" in
        report) flags=() ;;
        check) flags=(-baseline "$baseline") ;;
        update) flags=(-baseline "$baseline" -update) ;;
        *)
            echo "unknown parity mode: {{ mode }} (want report, check or update)" >&2
            exit 2
            ;;
        esac
        nix_path="$(nix-instantiate --eval --raw --argstr lockFile "$PWD/${dir}flake.lock" nix/parity-nix-path.nix)"
        NIX_PATH="$nix_path" go run ./cmd/nixparity compare -theirs "{{ theirs }}" -out "{{ nix_parity_reports }}/$fixture-{{ theirs }}" "${flags[@]}" "$dir"
    done

# Fetch the large flakes pinned in corpus/nix/repos.txt into the user cache directory.
nix-parity-fetch:
    go run ./cmd/nixparity fetch

# Compare shell-lsp with a Nix language server on a large flake: the directory given, or the pinned nixpkgs when none is.
nix-parity-large path="" theirs="nixd":
    #!/usr/bin/env bash
    set -euo pipefail
    target=("{{ path }}")
    if [[ -z "{{ path }}" ]]; then
        go run ./cmd/nixparity fetch
        target=(-repo nixpkgs)
    fi
    go run ./cmd/nixparity compare -theirs "{{ theirs }}" -out "{{ nix_parity_reports }}/large-{{ theirs }}" "${target[@]}"

perf_report := cache_directory() / "shell-lsp" / "perf.json"

# Measure the figures of the README's Performance section on this machine, from the dev shell; the report lands in the user cache directory.
perf runner="local":
    go run ./cmd/perfreport run -runner "{{ runner }}" -out "{{ perf_report }}"

# Copy a performance report, such as a release's or a perf workflow run's, to corpus/perf.json and regenerate the README's Performance section from it.
perf-readme report=perf_report:
    go run ./cmd/perfreport readme "{{ report }}"

# Print every fuzz target as "package target", one per line.
fuzz-targets:
    #!/usr/bin/env bash
    set -euo pipefail
    go test -list '^Fuzz' ./... | awk '/^Fuzz/ { names[++n] = $1; next } /^ok/ { for (i = 1; i <= n; i++) print $2, names[i]; n = 0 }'

# Fuzz one target of a package for a while, as in `just fuzz ./internal/shell/parser FuzzParse 5m`; failing inputs land in the package's testdata/fuzz.
fuzz package target time="1m":
    go test -run '^$' -fuzz '^{{ target }}$' -fuzztime '{{ time }}' '{{ package }}'

# Run every benchmark at a base revision and in the working tree, alternating runs to even out noise, and compare them with benchstat.
bench-compare base="origin/main" count="6":
    #!/usr/bin/env bash
    set -euo pipefail
    dir="$(mktemp -d)"
    trap 'rm -rf "$dir"' EXIT
    git worktree add --quiet --detach "$dir/base" "{{ base }}"
    trap 'git worktree remove --force "$dir/base"; rm -rf "$dir"' EXIT
    bench=(go test -run '^$' -bench . -benchmem -count 1 -p 1 ./...)
    for _ in $(seq "{{ count }}"); do
        (cd "$dir/base" && "${bench[@]}") >>"$dir/base.txt"
        "${bench[@]}" >>"$dir/head.txt"
    done
    go run golang.org/x/perf/cmd/benchstat@v0.0.0-20260929162123-406019bb8b68 base="$dir/base.txt" head="$dir/head.txt"

# Drive the server from headless Neovim: diagnostics, hover, definition, completion.
smoke:
    #!/usr/bin/env bash
    set -euo pipefail
    bin="$(mktemp -d)"
    trap 'rm -rf "$bin"' EXIT
    go build -o "$bin/shell-lsp" .
    nvim --headless -l scripts/nvim-smoke.lua "$bin/shell-lsp"

# Build release binaries for every supported platform into dist/, stamped with the git version.
dist version=`git describe --tags --always --dirty`:
    #!/usr/bin/env bash
    set -euo pipefail
    version="{{ version }}"
    rm -rf dist
    mkdir -p dist
    for target in linux/amd64 linux/arm64 darwin/arm64 windows/amd64 windows/arm64; do
        goos="${target%/*}"
        goarch="${target#*/}"
        suffix=""
        if [[ "$goos" == windows ]]; then
            suffix=".exe"
        fi
        GOOS="$goos" GOARCH="$goarch" go build -trimpath -ldflags "-s -w -X main.version=${version#v}" \
            -o "dist/shell-lsp-${version}-${goos}-${goarch}${suffix}" .
    done
    (cd dist && sha256sum shell-lsp-* >SHA256SUMS)

# Recompute the vendorHash of shell-lsp and of the Dockerfile oracle from their go.mod and go.sum; run after any dependency change.
sync-flake:
    #!/usr/bin/env bash
    set -euo pipefail
    fake="sha256-AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
    err="$(mktemp)"
    trap 'rm -f "$err"' EXIT
    sync() {
        local file="$1" attr="$2" cur out got
        cur="$(grep -oP 'vendorHash = "\K[^"]+' "$file")"
        sed -i "s#vendorHash = \"${cur}\"#vendorHash = \"${fake}\"#" "$file"
        out="$(nix build ".#${attr}" --no-link 2>&1 || true)"
        got="$(printf '%s' "$out" | grep -oP 'got:\s+\K(sha256-\S+)' | head -1 || true)"
        sed -i "s#vendorHash = \"${fake}\"#vendorHash = \"${got:-$cur}\"#" "$file"
        if ! nix build ".#${attr}" --no-link >/dev/null 2>"$err"; then
            echo "nix build .#${attr} fails for a reason other than a stale vendorHash:" >&2
            tail -20 "$err" >&2
            exit 1
        fi
        echo "${file}: vendorHash = ${got:-$cur}"
    }
    sync nix/package.nix default
    sync tools/dockerfile-oracle/package.nix dockerfile-oracle

# Print the current version or the one a release level would cut, from the latest v* tag.
_next-version level:
    #!/usr/bin/env bash
    set -euo pipefail
    current="$(git describe --tags --abbrev=0 --match 'v[0-9]*.[0-9]*.[0-9]*')"
    current="${current#v}"
    IFS=. read -r major minor patch <<<"$current"
    level="{{ level }}"
    case "$level" in
    current) echo "$current" ;;
    patch) echo "$major.$minor.$((patch + 1))" ;;
    minor) echo "$major.$((minor + 1)).0" ;;
    major) echo "$((major + 1)).0.0" ;;
    *)
        echo "unknown release level: $level (want patch, minor or major)" >&2
        exit 2
        ;;
    esac

# Show the version each release level would cut, from the latest v* tag.
release-preview:
    @echo "current: $(just _next-version current)"
    @echo "patch:   $(just _next-version patch)"
    @echo "minor:   $(just _next-version minor)"
    @echo "major:   $(just _next-version major)"

release-patch: (release "patch")
release-minor: (release "minor")
release-major: (release "major")

# Bump the pre-commit rev, sync vendorHash, run the gates, push, wait for CI, then tag; needs docs/releases/vX.Y.Z.md committed.
release level:
    #!/usr/bin/env bash
    set -euo pipefail
    current="$(just _next-version current)"
    next="$(just _next-version "{{ level }}")"
    tag="v$next"

    branch="$(git rev-parse --abbrev-ref HEAD)"
    if [[ "$branch" != main ]]; then
        echo "releases are cut from main, not $branch" >&2
        exit 1
    fi
    if ! git diff --quiet || ! git diff --cached --quiet; then
        echo "working tree is dirty; commit or stash first" >&2
        exit 1
    fi
    notes="docs/releases/$tag.md"
    if ! git ls-files --error-unmatch "$notes" >/dev/null 2>&1; then
        echo "write and commit the release notes in $notes first" >&2
        exit 1
    fi

    git fetch --quiet origin main
    if ! git merge-base --is-ancestor origin/main HEAD; then
        echo "main is behind origin/main; pull first" >&2
        exit 1
    fi

    runs="$(gh run list --branch main --limit 200 --json headSha,workflowName,conclusion,event \
        --jq '.[] | select(.event != "dynamic") | [.headSha, .workflowName, .conclusion] | @tsv')"
    declare -A unreleased=()
    while read -r sha; do
        unreleased["$sha"]=1
    done < <(git rev-list "v$current..HEAD")
    declare -A failed=()
    while IFS=$'\t' read -r sha workflow conclusion; do
        case "$conclusion" in
            failure | timed_out | startup_failure) ;;
            *) continue ;;
        esac
        [[ -v unreleased["$sha"] ]] || continue
        if ! awk -F '\t' -v workflow="$workflow" '$2 == workflow && $3 == "success" { print $1 }' <<<"$runs" |
            grep -xF -f <(git rev-list "$sha..HEAD") >/dev/null; then
            failed["$sha $workflow $conclusion"]=1
        fi
    done <<<"$runs"
    if [[ ${#failed[@]} -gt 0 ]]; then
        echo "CI failed on commits since v$current and has not passed on a later commit; investigate before releasing:" >&2
        printf '%s\n' "${!failed[@]}" | sort >&2
        exit 1
    fi

    echo "releasing v$current -> $tag"
    if ! grep -q "^    rev: v$current\$" docs/cli.md; then
        echo "docs/cli.md has no pre-commit 'rev: v$current' line to bump" >&2
        exit 1
    fi
    download="download/v$current/shell-lsp-v$current-"
    if ! grep -qF "$download" README.md; then
        echo "README.md has no quick-start URL naming v$current to bump" >&2
        exit 1
    fi
    sed -i "s/^    rev: v$current\$/    rev: $tag/" docs/cli.md
    sed -i "s#$download#download/$tag/shell-lsp-$tag-#" README.md
    just sync-flake
    just check
    git add docs/cli.md README.md nix/package.nix
    git commit -m "Point pre-commit and the quick start at $tag"
    git push origin HEAD:main
    for workflow in corpus release-assets security; do
        gh workflow run "$workflow.yml" --ref main
    done

    sha="$(git rev-parse HEAD)"
    runs=()
    for _ in $(seq 60); do
        mapfile -t runs < <(gh run list --commit "$sha" --json databaseId --jq '.[].databaseId')
        if [[ ${#runs[@]} -gt 0 ]]; then
            break
        fi
        sleep 5
    done
    if [[ ${#runs[@]} -eq 0 ]]; then
        echo "no CI run started for $sha within 5 minutes; tag $tag by hand once CI passes" >&2
        exit 1
    fi
    watched=()
    while true; do
        mapfile -t runs < <(gh run list --commit "$sha" --json databaseId --jq '.[].databaseId')
        pending=()
        for run in "${runs[@]}"; do
            if [[ " ${watched[*]} " != *" $run "* ]]; then
                pending+=("$run")
            fi
        done
        if [[ ${#pending[@]} -eq 0 ]]; then
            break
        fi
        for run in "${pending[@]}"; do
            if ! gh run watch "$run" --exit-status >/dev/null; then
                echo "CI run $run failed for $sha; not tagging $tag" >&2
                exit 1
            fi
            watched+=("$run")
        done
    done

    git tag -a "$tag" -m "shell-lsp $next"
    git push origin "$tag"
    echo "released $tag; the release workflow publishes it"
