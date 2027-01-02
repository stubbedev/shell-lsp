// Package subcommand runs the development programs under cmd, which each
// consist of a few named commands.
package subcommand

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"

	"github.com/stubbedev/shell-lsp/internal/testkit/corpus"
)

var ErrUsage = errors.New("wrong usage")

type Command func(ctx context.Context, args []string) error

type Program struct {
	Name     string
	Usage    string
	Commands map[string]Command
}

func (p Program) Main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := p.run(ctx, os.Args[1:])
	stop()
	switch {
	case errors.Is(err, ErrUsage):
		fmt.Fprintln(os.Stderr, p.Usage)
		os.Exit(2)
	case err != nil:
		fmt.Fprintln(os.Stderr, p.Name+":", err)
		os.Exit(1)
	}
}

func (p Program) run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return ErrUsage
	}
	command, ok := p.Commands[args[0]]
	if !ok {
		return ErrUsage
	}
	return command(ctx, args[1:])
}

func ParseFlags(fs *flag.FlagSet, args []string) error {
	if fs.Parse(args) != nil {
		return ErrUsage
	}
	return nil
}

// Fetch is the command that fetches the repositories of a manifest.
func Fetch(register func(fs *flag.FlagSet, s *corpus.Source)) Command {
	return func(ctx context.Context, args []string) error {
		fs := flag.NewFlagSet("fetch", flag.ContinueOnError)
		var s corpus.Source
		register(fs, &s)
		if err := ParseFlags(fs, args); err != nil {
			return err
		}
		if fs.NArg() != 0 {
			return ErrUsage
		}
		_, err := s.Fetch(ctx)
		return err
	}
}
