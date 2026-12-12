{
  haskell,
  haskellPackages,
  fetchFromGitHub,
}:
let
  version = "0.12.0";
in
haskell.lib.compose.justStaticExecutables (
  haskell.lib.compose.overrideSrc {
    inherit version;
    src = fetchFromGitHub {
      owner = "koalaman";
      repo = "shellcheck";
      tag = "v${version}";
      hash = "sha256-9eKvVMZLO43YWqBJuEKajHzwTkdmbphCOl7b/34hbeI=";
    };
  } haskellPackages.ShellCheck
)
