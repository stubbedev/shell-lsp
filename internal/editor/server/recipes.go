package server

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/stubbedev/shell-lsp/internal/editor/docstore"
	"github.com/stubbedev/shell-lsp/internal/editor/protocol/jsonrpc"
	"github.com/stubbedev/shell-lsp/internal/editor/protocol/lsp"
	"github.com/stubbedev/shell-lsp/internal/files/workspace"
	"github.com/stubbedev/shell-lsp/internal/host"
	"github.com/stubbedev/shell-lsp/internal/host/hostrun"
	"github.com/stubbedev/shell-lsp/internal/host/model"
	"github.com/stubbedev/shell-lsp/internal/host/nix"
)

const recipeTimeout = 30 * time.Minute

type recipeRunArgs struct {
	URI        string           `json:"uri"`
	Name       string           `json:"name"`
	Arguments  []string         `json:"arguments,omitempty"`
	Parameters []model.RunParam `json:"parameters,omitempty"`
}

type recipeListing struct {
	URI        string           `json:"uri"`
	Path       string           `json:"path"`
	Name       string           `json:"name"`
	Tool       string           `json:"tool"`
	Argv       []string         `json:"argv"`
	Cwd        string           `json:"cwd"`
	Parameters []model.RunParam `json:"parameters"`
}

type recipeRunResult struct {
	ExitCode  int    `json:"exitCode"`
	Output    string `json:"output"`
	Truncated bool   `json:"truncated"`
}

func (s *Server) runRecipeCommand(ctx context.Context, docs *docstore.View, args recipeRunArgs) (any, error) {
	if args.URI == "" || args.Name == "" {
		return nil, &argumentError{errors.New("the argument needs both a uri and a name")}
	}
	file, err := s.loadURI(docs, args.URI)
	if err != nil {
		return nil, jsonrpc.NewError(jsonrpc.CodeInvalidParams, "%s: %v", commandRunRecipe, err)
	}
	if file.Native == nil {
		return nil, jsonrpc.NewError(jsonrpc.CodeInvalidParams, "%s: %s has nothing to run", commandRunRecipe, args.URI)
	}
	if !file.Doc.Local {
		return nil, jsonrpc.NewError(jsonrpc.CodeInvalidParams, "%s: %s is not a file on disk", commandRunRecipe, args.URI)
	}
	if !lockedInputRun(file, args) {
		i := slices.IndexFunc(file.Native.Index.Runnables, func(r model.Runnable) bool { return r.Name == args.Name })
		if i < 0 {
			return nil, jsonrpc.NewError(jsonrpc.CodeInvalidParams, "%s: %s has no %q to run", commandRunRecipe, args.URI, args.Name)
		}
		if run := file.Native.Index.Runnables[i]; !run.Accepts(len(args.Arguments)) {
			return nil, jsonrpc.NewError(jsonrpc.CodeInvalidParams, "%s: %q takes %s, not %d", commandRunRecipe, args.Name, run.Arity(), len(args.Arguments))
		}
	}
	argv := append(file.Native.Language.Invocation(file.Doc.Path, args.Name), args.Arguments...)
	label := file.Native.Language.RunLabel(args.Name, argv)
	ctx, cancel := context.WithTimeout(ctx, recipeTimeout)
	defer cancel()
	progress, ctx, err := s.beginWorkDone(ctx, label)
	if err != nil {
		return nil, err
	}
	outcome := "stopped"
	defer func() { progress.end(outcome) }()
	result, err := yieldSlot(ctx, func() (hostrun.Result, error) { return hostrun.Run(ctx, argv, filepath.Dir(file.Doc.Path)) })
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return nil, jsonrpc.NewError(jsonrpc.CodeRequestFailed, "%s timed out after %s", label, recipeTimeout)
	case errors.Is(err, context.Canceled):
		return nil, jsonrpc.NewError(jsonrpc.CodeRequestCancelled, "%s was cancelled", label)
	case err != nil:
		return nil, jsonrpc.NewError(jsonrpc.CodeRequestFailed, "%v", err)
	}
	outcome = fmt.Sprintf("exit status %d", result.Code)
	s.notify(logMessageMethod, lsp.LogMessageParams{Type: lsp.MessageLog, Message: label + "\n" + result.Output})
	kind := lsp.MessageInfo
	if result.Code != 0 {
		kind = lsp.MessageError
	}
	s.notify(showMessageMethod, lsp.ShowMessageParams{Type: kind, Message: label + ": " + outcome})
	return recipeRunResult{ExitCode: result.Code, Output: result.Output, Truncated: result.Truncated}, nil
}

func lockedInputRun(file *workspace.File, args recipeRunArgs) bool {
	if file.Native.Language != host.Nix || len(args.Arguments) > 0 || filepath.Base(file.Path) != nix.FlakeFile {
		return false
	}
	doc := file.Native.Nix()
	input, named := strings.CutPrefix(args.Name, nix.InputRun(""))
	return named && doc.DeclaresInput(input)
}

func (s *Server) listRecipesCommand(ctx context.Context, docs *docstore.View) (any, error) {
	out := []recipeListing{}
	listed := func(f *workspace.File) bool {
		if f.Native == nil || !f.Doc.Local {
			return true
		}
		language := f.Native.Language
		for _, r := range f.Native.Index.Runnables {
			argv := language.TerminalInvocation(f.Path, r.Name)
			out = append(out, recipeListing{
				URI: f.URI, Path: f.Path, Name: strings.Clone(r.Name), Tool: argv[0],
				Argv: argv, Cwd: filepath.Dir(f.Path), Parameters: append([]model.RunParam{}, r.Params...),
			})
		}
		return len(out) < maxListedRecipes
	}
	for _, doc := range docs.Documents() {
		if _, known := host.Of(doc.URI, doc.Language); !known {
			continue
		}
		file, err := s.workspaceFile(docs, doc.URI)
		if err != nil {
			return nil, err
		}
		listed(file)
	}
	visited, total, err := s.eachDiskFile(ctx, closedFiles(docs, func(path string) bool {
		_, known := host.FromName(path)
		return known
	}), listed)
	if err != nil {
		return nil, err
	}
	s.noticeScanCut("Listing recipes")
	s.noticeIndexLimit("Listing recipes", maxListedRecipes, visited, total)
	slices.SortStableFunc(out, func(a, b recipeListing) int {
		return cmp.Or(strings.Compare(a.Path, b.Path), strings.Compare(a.Name, b.Name))
	})
	return out, nil
}
