package shellcheckoracle

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

const (
	pinEnv        = "SHELLCHECK_VERSION"
	versionPrefix = "version: "
)

func Require(ctx context.Context) (string, error) {
	pinned := os.Getenv(pinEnv)
	if pinned == "" {
		return "", fmt.Errorf("%s is unset; run from `nix develop`, which sets it to the ShellCheck version nix/shellcheck.nix pins", pinEnv)
	}
	out, err := exec.CommandContext(ctx, "shellcheck", "--version").Output()
	if err != nil {
		return "", fmt.Errorf("running shellcheck --version: %w", err)
	}
	installed, err := parseVersion(string(out))
	if err != nil {
		return "", err
	}
	if installed != pinned {
		return "", fmt.Errorf("the oracle is ShellCheck %s, as nix/shellcheck.nix pins, but %s is on PATH; run from `nix develop`", pinned, installed)
	}
	return pinned, nil
}

func parseVersion(out string) (string, error) {
	for line := range strings.Lines(out) {
		if version, ok := strings.CutPrefix(line, versionPrefix); ok {
			return strings.TrimSpace(version), nil
		}
	}
	return "", fmt.Errorf("shellcheck --version printed no %q line: %q", versionPrefix, out)
}
