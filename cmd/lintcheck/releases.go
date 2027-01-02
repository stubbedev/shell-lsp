package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const (
	containerLabel   = "shell-lsp-releases"
	containerTimeout = 10 * time.Minute
	probeMount       = "/probes"
	probeSeconds     = 20
	killed           = 128
)

type release struct {
	version string
	image   string
	install string
}

const (
	aptInstall   = "apt-get update -q && apt-get install -qy --no-install-recommends "
	apkInstall   = "apk add --no-cache "
	archivedApt  = "sed -i -e s/deb.debian.org/archive.debian.org/g -e /security/d -e /updates/d /etc/apt/sources.list && "
	debianBuster = "debian:buster-slim"
)

// Oldest first. Bash 3.2 is what macOS still ships, and zsh before 5.0.8
// crashes in its own image.
var releases = [...][]release{
	bashShell:    append([]release{{version: "3.00.22", image: "bash:3.0.22"}}, tagged("bash:", "3.1.23", "3.2.57", "4.0.44", "4.1.17", "4.2.53", "4.3.48", "4.4.23", "5.0.18", "5.1.16", "5.2.37", "5.3.20")...),
	zshShell:     tagged("zshusers/zsh:", "5.0.8", "5.1.1", "5.2", "5.3.1", "5.4.2", "5.5.1", "5.6.2", "5.7.1", "5.8.1", "5.9.3"),
	busyboxShell: tagged("busybox:", "1.31.1", "1.32.1", "1.33.1", "1.34.1", "1.35.0", "1.36.1", "1.37.0", "1.38.0"),
	dashShell: {
		{version: "0.5.8", image: "debian:stretch-slim"},
		{version: "0.5.10.2", image: debianBuster},
		{version: "0.5.11+git20200708+dd9ef66", image: "debian:bullseye-slim"},
		{version: "0.5.12", image: "debian:bookworm-slim"},
		{version: "0.5.13.1", image: "alpine:3.23", install: apkInstall + "dash"},
	},
	kshShell: {
		{version: "93u+", image: "debian:bullseye-slim", install: aptInstall + "ksh"},
		{version: "93u+m/1.0.4", image: "debian:bookworm-slim", install: aptInstall + "ksh93u+m"},
		{version: "93u+m/1.0.10", image: "debian:trixie-slim", install: aptInstall + "ksh93u+m"},
	},
	mkshShell: {
		{version: "R54", image: "debian:stretch-slim", install: archivedApt + aptInstall + "--allow-unauthenticated mksh"},
		{version: "R57", image: debianBuster, install: archivedApt + aptInstall + "mksh"},
		{version: "R59", image: "alpine:3.23", install: apkInstall + "mksh"},
	},
}

// Each prints the version of the shell in its container.
var versionScripts = [...]string{
	bashShell:    `bash -c 'echo "${BASH_VERSION%%(*}"'`,
	zshShell:     `zsh -f -c 'echo "$ZSH_VERSION"'`,
	busyboxShell: `busybox | sed -n '1s/^BusyBox v\([0-9.]*\).*/\1/p'`,
	dashShell:    `{ apk list -I dash || dpkg-query -W dash; } 2>/dev/null | sed -n 's/^dash[-[:space:]]*\([^-]*\)-.*/\1/p'`,
	kshShell:     `ksh -c 'set -- ${.sh.version}; echo "$3"'`,
	mkshShell:    `mksh -c 'set -- $KSH_VERSION; echo "$3"'`,
}

func tagged(image string, versions ...string) []release {
	out := make([]release, len(versions))
	for i, v := range versions {
		out[i] = release{version: v, image: image + v}
	}
	return out
}

type answer struct {
	accepted bool
	message  string
}

// containerScript asks one shell about every file under probeMount and prints
// its version, then a line with the name, exit status and message of each.
func containerScript(shell realShell, r release) string {
	install := r.install
	if install == "" {
		install = ":"
	}
	return fmt.Sprintf(`{ %s; } >&2 || exit 1
%s
ulimit -t %d
for probe in %s/*; do
  %s <"$probe" >/tmp/said 2>&1
  status=$?
  if [ -s /tmp/said ]; then
    echo "${probe##*/} $status $(head -c 2000 /tmp/said | tr '\n\000\\' '  /')"
  else
    echo "${probe##*/} $status "
  fi
done`, install, versionScripts[shell], probeSeconds, probeMount, strings.Join(realShells[shell].argv, " "))
}

// askRelease returns the answer of one release to each of the probes in dir,
// which are named by their index.
func askRelease(ctx context.Context, shell realShell, r release, dir string, probes int) ([]answer, error) {
	ctx, cancel := context.WithTimeout(ctx, containerTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "run", "--rm", "--quiet", "--label", containerLabel, //nolint:gosec // the images and scripts are fixed
		"--volume", dir+":"+probeMount+":ro", "--entrypoint", "/bin/sh", r.image, "-c", containerScript(shell, r))
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("running %s %s in %s: %w: %s", shell, r.version, r.image, err, lastLine(stderr.String()))
	}
	answers, err := parseAnswers(shell, r, stdout.String(), probes)
	if err != nil {
		return nil, fmt.Errorf("%s %s in %s: %w", shell, r.version, r.image, err)
	}
	return answers, nil
}

func lastLine(text string) string {
	text = strings.TrimSpace(text)
	return text[strings.LastIndexByte(text, '\n')+1:]
}

func parseAnswers(shell realShell, r release, output string, probes int) ([]answer, error) {
	version, rest, _ := strings.Cut(output, "\n")
	if version != r.version {
		return nil, fmt.Errorf("the image holds version %q", version)
	}
	answers := make([]answer, 0, probes)
	var errs []error
	for line := range strings.Lines(rest) {
		fields := strings.SplitN(strings.TrimSuffix(line, "\n"), " ", 3)
		if len(fields) != 3 || fields[0] != probeName(len(answers)) {
			return nil, fmt.Errorf("want the answer to probe %d, got %q", len(answers), line)
		}
		status, err := strconv.Atoi(fields[1])
		if err != nil {
			return nil, fmt.Errorf("the exit status of probe %d: %w", len(answers), err)
		}
		if status >= killed {
			errs = append(errs, fmt.Errorf("probe %d ended with status %d: %s", len(answers), status, fields[2]))
		}
		answers = append(answers, answer{accepted: realShells[shell].accepts(status, fields[2]), message: fields[2]})
	}
	if len(answers) != probes {
		return nil, fmt.Errorf("answered %d of %d probes", len(answers), probes)
	}
	return answers, errors.Join(errs...)
}

func probeName(i int) string { return fmt.Sprintf("%05d", i) }
