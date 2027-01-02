package bats

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/process/proctree"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

const (
	maxLine   = 64 << 10
	maxStderr = 8 << 10
)

type Invocation struct {
	Runner Command
	Dir    string
	File   string
	Test   []string
}

func Filter(segments []string) string {
	quoted := make([]string, len(segments))
	for i, segment := range segments {
		quoted[i] = regexp.QuoteMeta(segment)
	}
	return "^" + strings.Join(quoted, ".*") + "$"
}

func Matches(segments []string, name string) bool {
	if len(segments) == 1 {
		return name == segments[0]
	}
	rest, ok := strings.CutPrefix(name, segments[0])
	if !ok {
		return false
	}
	last := segments[len(segments)-1]
	for _, segment := range segments[1 : len(segments)-1] {
		i := strings.Index(rest, segment)
		if i < 0 {
			return false
		}
		rest = rest[i+len(segment):]
	}
	return strings.HasSuffix(rest, last)
}

func (inv Invocation) Args() []string {
	args := append(slices.Clip(inv.Runner.Args), "--tap")
	if inv.Test != nil {
		args = append(args, "--filter", Filter(inv.Test))
	}
	return append(args, inv.File)
}

func (inv Invocation) String() string {
	return strings.Join(append([]string{inv.Runner.Program}, inv.Args()...), " ")
}

func Run(ctx context.Context, inv Invocation, progress func(Report)) (Report, error) {
	var parser Parser
	stdout := &lineWriter{line: func(line string) {
		if parser.Line(line) {
			progress(parser.Report())
		}
	}}
	stderr := &cappedBuffer{limit: maxStderr}
	cmd := exec.CommandContext(ctx, inv.Runner.Program, inv.Args()...) //nolint:gosec // G204: the program is the project's own bats runner or the bash that runs it, and every argument is passed as argv, never through a shell
	cmd.Dir = inv.Dir
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.WaitDelay = proctree.WaitDelay
	release, err := proctree.Start(cmd)
	if err != nil {
		return Report{}, fmt.Errorf("running %s: %w", inv, err)
	}
	err = cmd.Wait()
	release()
	stdout.flush()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return Report{}, fmt.Errorf("running %s: %w", inv, ctxErr)
	}
	report := parser.Report()
	if err == nil || errors.Is(err, exec.ErrWaitDelay) {
		return report, nil
	}
	exitErr, ok := errors.AsType[*exec.ExitError](err)
	if !ok {
		return Report{}, fmt.Errorf("running %s: %w", inv, err)
	}
	if report.Empty() {
		return Report{}, fmt.Errorf("%s exited with status %d without reporting any test: %s", inv, exitErr.ExitCode(), strings.TrimSpace(stderr.String()))
	}
	return report, nil
}

type lineWriter struct {
	pending []byte
	line    func(string)
}

func (w *lineWriter) Write(b []byte) (int, error) {
	n := len(b)
	for {
		i := bytes.IndexByte(b, char.Newline)
		if i < 0 {
			w.buffer(b)
			return n, nil
		}
		w.buffer(b[:i])
		w.emit()
		b = b[i+1:]
	}
}

func (w *lineWriter) buffer(b []byte) {
	room := max(maxLine-len(w.pending), 0)
	w.pending = append(w.pending, b[:min(len(b), room)]...)
}

func (w *lineWriter) emit() {
	w.line(string(w.pending))
	w.pending = w.pending[:0]
}

func (w *lineWriter) flush() {
	if len(w.pending) > 0 {
		w.emit()
	}
}

type cappedBuffer struct {
	buf       []byte
	limit     int
	truncated bool
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	room := max(b.limit-len(b.buf), 0)
	if len(p) > room {
		b.truncated = true
	}
	b.buf = append(b.buf, p[:min(len(p), room)]...)
	return len(p), nil
}

func (b *cappedBuffer) String() string {
	if b.truncated {
		return string(b.buf) + " [stderr truncated]"
	}
	return string(b.buf)
}
