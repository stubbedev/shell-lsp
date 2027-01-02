package dialect

import (
	"testing"

	"github.com/stubbedev/shell-lsp/internal/text/textedit"
)

func TestShellDirectiveEdits(t *testing.T) {
	t.Parallel()

	dash, zsh, bash, mksh, bats := Dash.Shell(), Zsh.Shell(), Bash.Shell(), FlavorMksh.Shell(), FlavorBats.Shell()
	ksh93, _ := ShellFromName("ksh93")
	for _, c := range []struct {
		name  string
		text  string
		shell *Shell
		want  string
	}{
		{"inserted after the shebang", "#!/bin/sh\necho hi\n", &dash, "#!/bin/sh\n# shellcheck shell=dash\necho hi\n"},
		{"inserted after a lone shebang", "#!/bin/sh", &dash, "#!/bin/sh\n# shellcheck shell=dash\n"},
		{"inserted at the top without a shebang", "echo hi\n", &zsh, "# shellcheck shell=zsh\necho hi\n"},
		{"inserted after the other header directives", "#!/bin/sh\n# shellcheck disable=SC2086\necho hi\n", &dash, "#!/bin/sh\n# shellcheck disable=SC2086\n# shellcheck shell=dash\necho hi\n"},
		{"value replaced in place", "#!/bin/sh\n# shellcheck shell=sh disable=SC2086\necho\n", &bash, "#!/bin/sh\n# shellcheck shell=bash disable=SC2086\necho\n"},
		{"quoted value replaced", "# shellcheck shell=\"sh\"\necho\n", &bash, "# shellcheck shell=bash\necho\n"},
		{"same shell left alone", "# shellcheck shell=bash\necho\n", &bash, "# shellcheck shell=bash\necho\n"},
		{"lone directive removed with its line", "#!/bin/sh\n# shellcheck shell=dash\necho\n", nil, "#!/bin/sh\necho\n"},
		{"first pair removed", "# shellcheck shell=dash disable=SC2086\necho\n", nil, "# shellcheck disable=SC2086\necho\n"},
		{"last pair removed", "# shellcheck disable=SC2086 shell=dash\necho\n", nil, "# shellcheck disable=SC2086\necho\n"},
		{"nothing to remove", "#!/bin/sh\necho\n", nil, "#!/bin/sh\necho\n"},
		{"flavor named", "#!/bin/ksh\necho\n", &mksh, "#!/bin/ksh\n# shellcheck shell=mksh\necho\n"},
		{"flavor replaces its dialect", "# shellcheck shell=bash\necho\n", &bats, "# shellcheck shell=bats\necho\n"},
		{"ksh93 rules out mksh", "#!/bin/mksh\n# shellcheck shell=ksh\necho\n", &ksh93, "#!/bin/mksh\n# shellcheck shell=ksh93\necho\n"},
		{"directive after the first command is not the header one", "echo\n# shellcheck shell=dash\n", &zsh, "# shellcheck shell=zsh\necho\n# shellcheck shell=dash\n"},
	} {
		got := textedit.Apply(c.text, ShellDirectiveEdits(c.text, c.shell))
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
		if c.shell != nil {
			if d := Resolve(nil, Input{Text: got}); d.Shell != c.shell.refine(Input{}) || d.Source != SourceDirective {
				t.Errorf("%s: the edited text resolves to %+v, want %s from the directive", c.name, d, c.shell.Name())
			}
		}
	}
}

func TestHasShellDirective(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]bool{
		"#!/bin/sh\n# shellcheck shell=dash\n":  true,
		"#!/bin/sh\n# shellcheck disable=all\n": false,
		"echo\n# shellcheck shell=dash\n":       false,
	} {
		if got := HasShellDirective(text); got != want {
			t.Errorf("HasShellDirective(%q) = %t, want %t", text, got, want)
		}
	}
}
