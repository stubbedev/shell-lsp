{ buildGoModule }:
buildGoModule {
  pname = "dockerfile-oracle";
  version = builtins.head (
    builtins.match ".*[[:space:]]github.com/moby/buildkit v([^[:space:]]+)[[:space:]].*" (
      builtins.readFile ./go.mod
    )
  );
  src = ./.;
  vendorHash = "sha256-UZzB078zgGPxhTpaGD/y7QJQuKBNMt/aRa0e0wAr42E=";
  env.CGO_ENABLED = 0;
  meta.description = "BuildKit's Dockerfile parser and checks as a black box for the shell-lsp fixtures";
}
