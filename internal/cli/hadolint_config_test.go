package cli

import "testing"

func TestOnlyFilesWithADockerfileReadTheHadolintConfig(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		".hadolint.yaml": "ignored: {",
		"run.sh":         "#!/bin/sh\necho hi\n",
		"Dockerfile":     "FROM alpine:3.20\n",
	})
	for name, want := range map[string]int{"run.sh": 0, "Dockerfile": checkStatusOptions} {
		if r := run(t, dir, "", "check", name); r.status != want {
			t.Errorf("check %s exits %d, want %d: %s", name, r.status, want, r.stderr)
		}
	}
}
