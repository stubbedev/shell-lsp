package server

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/stubbedev/shell-lsp/internal/editor/config"
	"github.com/stubbedev/shell-lsp/internal/editor/docstore"
	"github.com/stubbedev/shell-lsp/internal/editor/protocol/lsp"
	"github.com/stubbedev/shell-lsp/internal/files/regularfile"
	"github.com/stubbedev/shell-lsp/internal/host"
	"github.com/stubbedev/shell-lsp/internal/host/nix"
	"github.com/stubbedev/shell-lsp/internal/host/nix/nixeval"
)

const (
	nixRequestDeadline = 150 * time.Millisecond
	maxNixpkgsItems    = 500
	maxNixNoticeBytes  = 600
	nixAnyUser         = "<name>"
	nixStringsQuiet    = 750 * time.Millisecond
	nixOpenedQuiet     = 20 * time.Millisecond
	nixStringsJob      = "strings"
	nixClassPatience   = 50 * time.Millisecond
	nixJumpDeadline    = 2 * time.Second
	nixMissingNotice   = "shellLsp.nix.evaluate is on, but no nix binary is on PATH: NixOS, home-manager and flake-parts options and nixpkgs attributes are unavailable until it is installed. Static Nix features keep working."
)

var nixUserOptions = []string{"home-manager", "users", nixAnyUser}

type nixEvaluator interface {
	Warm(dir string) *nixeval.Refresh
	OptionSources(ctx context.Context, dir string) (nixeval.Answer[[]nixeval.OptionSource], error)
	Options(ctx context.Context, dir string, source nixeval.OptionSource) (nixeval.Answer[*nixeval.OptionTree], error)
	BaseOptions(ctx context.Context, dir string) (nixeval.Answer[*nixeval.OptionTree], error)
	NixpkgsAttrs(ctx context.Context, dir string, parent []string, prefix string) (nixeval.Answer[[]string], error)
	NixpkgsPackage(ctx context.Context, dir string, path []string) (nixeval.Answer[*nixeval.Package], error)
	NixpkgsDeclaration(ctx context.Context, dir string, path []string) (nixeval.Answer[*nixeval.Declaration], error)
	RealiseFile(ctx context.Context, dir, file string) error
	Close()
}

func openNixClient(report func(error)) (nixEvaluator, error) {
	client, err := nixeval.New(report)
	if err != nil {
		return nil, err
	}
	return client, nil
}

type nixEvaluation struct {
	open func(report func(error)) (nixEvaluator, error)

	mu      sync.Mutex
	armed   bool
	stopped bool
	failed  bool
	session *nixSession

	classPatience time.Duration

	strings nixStrings
}

func (e *nixEvaluation) arm() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.armed = true
}

func (s *Server) nixSession() *nixSession {
	session, err := s.openNixSession()
	if err != nil {
		s.nixProblem(err)
	}
	return session
}

func (s *Server) openNixSession() (*nixSession, error) {
	e := &s.nixEval
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.armed || e.stopped || e.failed || !s.nixEvaluationWanted() {
		return e.session, nil
	}
	if e.session != nil {
		return e.session, nil
	}
	open := e.open
	if open == nil {
		open = openNixClient
	}
	client, err := open(func(err error) { s.logger.Warn("nix evaluation", "err", err) })
	if err != nil {
		e.failed = true
		return nil, err
	}
	e.session = &nixSession{client: client, closing: make(chan struct{}), warmed: map[string]bool{}, warming: map[string]bool{}, watched: map[<-chan struct{}]bool{}, classes: map[string]*nixClassLookup{}}
	return e.session, nil
}

func (s *Server) closeNixSession(stop bool) {
	e := &s.nixEval
	e.mu.Lock()
	session := e.session
	e.session, e.failed = nil, false
	e.stopped = e.stopped || stop
	e.mu.Unlock()
	if session != nil {
		session.close()
	}
}

func (s *Server) forgetNixClasses(uri string) {
	e := &s.nixEval
	e.mu.Lock()
	session := e.session
	e.mu.Unlock()
	if session != nil {
		session.forgetClasses(uri)
	}
}

func (s *Server) stopNixEvaluation() {
	s.projects.Close()
	s.releasing.stop()
	s.closeNixSession(true)
	s.nixEval.strings.stop()
}

func (s *Server) nixEvaluationWanted() bool {
	return s.settings.any(func(settings config.Settings) bool { return settings.Nix.Evaluate })
}

func (s *Server) syncNixEvaluation() {
	if !s.nixEvaluationWanted() {
		s.closeNixSession(false)
		return
	}
	for _, root := range s.workspace.Roots() {
		flake := filepath.Join(root, nix.FlakeFile)
		if _, err := regularfile.Stat(flake); err == nil {
			s.warmFlakeOf(docstore.Location{Path: flake, Local: true}, false)
		}
	}
}

func (s *Server) nixFlakeDir(path string) (string, bool) {
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		if s.isFlakeDir(dir) {
			return dir, true
		}
		if dir == filepath.Dir(dir) {
			return "", false
		}
	}
}

func (s *Server) isFlakeDir(dir string) bool {
	path := filepath.Join(dir, nix.FlakeFile)
	source, _, err := regularfile.Read(path, nixeval.MaxFlakeFile)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			s.logger.Warn("reading a file that may be a flake", "path", path, "err", err)
		}
		return false
	}
	return nix.Read(string(source)).IsFlake()
}

func (s *Server) warmFlakeOf(at docstore.Location, force bool) {
	if l, ok := host.FromName(at.Path); !at.Local || !ok || l != host.Nix {
		return
	}
	if settings, _ := s.settings.at(at); !settings.Nix.Evaluate {
		return
	}
	dir, ok := s.nixFlakeDir(at.Path)
	if !ok {
		return
	}
	if session := s.nixSession(); session != nil {
		s.warmFlake(session, dir, force)
	}
}

func (s *Server) warmFlake(session *nixSession, dir string, force bool) {
	if !session.claimWarm(dir, force) {
		return
	}
	session.watch(session.client.Warm(dir), func(err error) {
		session.warmFinished(dir)
		s.nixProblem(err)
	})
}

func (s *Server) nixProblem(err error) {
	if err == nil || errors.Is(err, nixeval.ErrSuperseded) || errors.Is(err, nixeval.ErrClosed) || errors.Is(err, nixeval.ErrNoNixpkgsInput) || errors.Is(err, context.Canceled) {
		return
	}
	s.logger.Warn("nix evaluation failed", "err", err)
	message := "Nix evaluation failed: " + strings.ToValidUTF8(err.Error()[:min(len(err.Error()), maxNixNoticeBytes)], "")
	if _, missing := errors.AsType[*nixeval.NixNotFoundError](err); missing {
		message = nixMissingNotice
	}
	if unsupported, ok := errors.AsType[*nixeval.UnsupportedNixError](err); ok {
		message = unsupported.Error()
	}
	if s.notices.add("nixeval:"+message, struct{}{}) {
		s.notify(showMessageMethod, lsp.ShowMessageParams{Type: lsp.MessageWarning, Message: message})
	}
}
