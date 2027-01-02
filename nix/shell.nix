{
  perSystem =
    {
      buildGoModule,
      lib,
      pkgs,
      self',
      ...
    }:
    let
      shellcheck = pkgs.callPackage ./shellcheck.nix { };

      # The reference oracles the fuzz targets compare against live; the
      # fuzz workflow runs them from devShells.fuzz.
      fuzzReferences = [
        pkgs.just # Task runner, and the reference oracle for the justfile fixtures
        pkgs.gnumake # Reference oracle for the Makefile fixtures
        self'.packages.dockerfile-oracle # BuildKit's Dockerfile frontend, the reference oracle for the Dockerfile fixtures

        # Real shells for the conformance tests, FuzzQuote and
        # `just corpus-shells`, which check that the parser accepts and
        # rejects what each shell does. The forked parser's TestParseConfirm
        # wants ksh93u+m, which nixpkgs lacks: its ksh is the abandoned
        # ksh2020.
        pkgs.bash
        pkgs.dash
        pkgs.zsh
        (pkgs.callPackage ./ksh93.nix { })
        pkgs.mksh
      ];
    in
    {
      packages.dockerfile-oracle = pkgs.callPackage ../tools/dockerfile-oracle/package.nix {
        inherit buildGoModule;
      };

      devShells.fuzz = pkgs.mkShellNoCC { packages = fuzzReferences; };

      # `just sync-flake` runs here in CI: the default shell builds the
      # Dockerfile oracle, which fails on the stale vendorHash it rewrites.
      devShells.sync-flake = pkgs.mkShellNoCC { packages = [ pkgs.just ]; };

      devShells.default = pkgs.mkShell {
        env.HCLFMT_VERSION = "v${pkgs.hclfmt.version}";
        env.SHELLCHECK_VERSION = shellcheck.version;
        inputsFrom = [ self'.packages.default ];

        packages =
          with pkgs;
          [
            # Development tools
            gopls # Go language server
            golangci-lint # Linter behind `just lint`, config in .golangci.yml
            delve # Go debugger
            nodejs_24
            jdk25_headless # JDK for the JetBrains plugin's Gradle wrapper in editors/jetbrains
            rustup

            # Cross-checking the language server under development
            shellcheck # Reference oracle that labels the linter's test fixtures
            hadolint # Reference oracle for the Hadolint-compatible Dockerfile checks
            yq-go # Reference YAML parser for the .hadolint.yaml reader
            nixfmt # Reference formatter for the Nix golden files
            hclfmt # Reference formatter for the HCL golden files
            nixd # Reference server for `just nix-parity`
            nil # Reference server for `just nix-parity`
            statix # Reference linter for `just corpus-nix-lint`
            deadnix # Reference dead-code finder for `just corpus-nix-lint`
            shfmt # Reference formatter for shell scripts
            bats # Real test runner behind the Bats integration test
            bash-language-server # Comparison server behind `just crosscheck`
            neovim # Headless editor smoke test behind `just smoke`

            # Development workflow
            git # Version control
            gh # GitHub CLI
          ]
          # bubblewrap and busybox are Linux-only, so the Darwin shell goes
          # without them.
          ++ lib.optionals stdenv.hostPlatform.isLinux [
            bubblewrap # Sandbox for running make on the corpus Makefiles
            # busybox links an applet for every tool it bundles, which
            # would shadow coreutils, grep and sed on PATH; only the busybox
            # binary itself is put there, so its shell is `busybox sh`.
            (runCommand "busybox-only" { } ''
              mkdir -p $out/bin
              ln -s ${busybox}/bin/busybox $out/bin/busybox
            '')
          ]
          ++ fuzzReferences;

        shellHook = ''
          # Keep accidental cgo out, and keep the compiler the flake
          # provides: a module asking for a newer Go fails instead of
          # downloading one at first use.
          export CGO_ENABLED=0 GOTOOLCHAIN=local
        '';
      };

      formatter = pkgs.nixfmt;
    };
}
