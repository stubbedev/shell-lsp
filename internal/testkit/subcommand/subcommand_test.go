package subcommand

import (
	"context"
	"errors"
	"flag"
	"slices"
	"testing"

	"github.com/stubbedev/shell-lsp/internal/testkit/corpus"
)

func TestRun(t *testing.T) {
	failure := errors.New("failed")
	var given []string
	p := Program{Commands: map[string]Command{
		"keep": func(_ context.Context, args []string) error { given = args; return nil },
		"fail": func(context.Context, []string) error { return failure },
		"fetch": Fetch(func(fs *flag.FlagSet, s *corpus.Source) {
			s.Register(fs, "repos.txt", "corpus")
		}),
	}}
	for _, tt := range []struct {
		name string
		args []string
		want error
	}{
		{"no command", nil, ErrUsage},
		{"unknown command", []string{"other"}, ErrUsage},
		{"known command", []string{"keep", "-x", "y"}, nil},
		{"failing command", []string{"fail"}, failure},
		{"fetch with an operand", []string{"fetch", "extra"}, ErrUsage},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := p.run(t.Context(), tt.args); !errors.Is(err, tt.want) {
				t.Errorf("run(%q) = %v, want %v", tt.args, err, tt.want)
			}
		})
	}
	if want := []string{"-x", "y"}; !slices.Equal(given, want) {
		t.Errorf("the command was given %q, want %q", given, want)
	}
}
