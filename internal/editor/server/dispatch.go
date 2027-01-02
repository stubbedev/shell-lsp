package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/stubbedev/shell-lsp/internal/editor/config"
	"github.com/stubbedev/shell-lsp/internal/editor/docstore"
	"github.com/stubbedev/shell-lsp/internal/editor/protocol/jsonrpc"
	"github.com/stubbedev/shell-lsp/internal/editor/protocol/lsp"
	"github.com/stubbedev/shell-lsp/internal/files/editorconfig"
	"github.com/stubbedev/shell-lsp/internal/files/regularfile"
	"github.com/stubbedev/shell-lsp/internal/files/watch/diskwatch"
	"github.com/stubbedev/shell-lsp/internal/files/workspace"
	"github.com/stubbedev/shell-lsp/internal/host"
	"github.com/stubbedev/shell-lsp/internal/host/dockerfile/hadolint"
	"github.com/stubbedev/shell-lsp/internal/host/hostnav"
	"github.com/stubbedev/shell-lsp/internal/host/nix"
	"github.com/stubbedev/shell-lsp/internal/host/nix/statix"
	"github.com/stubbedev/shell-lsp/internal/shell/builtin/manpage"
	"github.com/stubbedev/shell-lsp/internal/shell/shellcheck/shellcheckrc"
)

const (
	exitMethod     = "exit"
	maxConcurrency = 8
)

type requestHandler func(ctx context.Context, docs *docstore.View, params json.RawMessage) (any, error)

type notificationHandler func(ctx context.Context, params json.RawMessage) error

type invalidParams struct {
	err error
}

func (e *invalidParams) Error() string { return e.err.Error() }

func (e *invalidParams) Unwrap() error { return e.err }

type requestBinding func(*Server) requestHandler

func (b requestBinding) install(s *Server, name string) { s.requests[name] = b(s) }

type notificationBinding func(*Server) notificationHandler

func (b notificationBinding) install(s *Server, name string) { s.notifications[name] = b(s) }

func onRequest[P any](handle func(*Server, context.Context, *docstore.View, P) (any, error)) requestBinding {
	return func(s *Server) requestHandler {
		return func(ctx context.Context, docs *docstore.View, raw json.RawMessage) (any, error) {
			params, err := lsp.DecodeParams[P](raw)
			if err != nil {
				return nil, &invalidParams{err}
			}
			return handle(s, ctx, docs, params)
		}
	}
}

func onNotification[P any](handle func(*Server, context.Context, P) error) notificationBinding {
	return func(s *Server) notificationHandler {
		return func(ctx context.Context, raw json.RawMessage) error {
			params, err := lsp.DecodeParams[P](raw)
			if err != nil {
				return &invalidParams{err}
			}
			return handle(s, ctx, params)
		}
	}
}

type TraceValue string

const (
	TraceOff      TraceValue = "off"
	TraceMessages TraceValue = "messages"
	TraceVerbose  TraceValue = "verbose"
)

type Server struct {
	conn         *jsonrpc.Conn
	version      string
	logger       *slog.Logger
	docs         *docstore.Store
	snapshots    *snapshotCache
	warming      *coalescer
	warmth       *pushScheduler
	outbound     *coalescer
	delivery     diagnosticDelivery
	commandDocs  commandDocs
	prefetch     *prefetcher
	environment  shellEnvironment
	workspace    *workspace.Workspace
	disk         *diskwatch.Watcher
	semantic     *semanticCache
	bats         *batsResults
	graphs       hostGraphs
	projects     *hostnav.Projects
	releasing    *memoryRelease
	linkPatience time.Duration
	partialShown atomic.Bool
	symbols      symbolIndex
	nixEval      nixEvaluation

	mu             sync.Mutex
	phase          phase
	trace          TraceValue
	settings       config.Settings
	folderSettings map[string]config.Settings
	generation     uint64
	client         ClientCapabilities
	capabilities   ServerCapabilities

	requests      map[string]requestHandler
	notifications map[string]notificationHandler

	pending  *registry[chan *jsonrpc.Message]
	nextID   atomic.Int64
	cancels  cancelRegistry
	progress cancelRegistry
	notices  *registry[struct{}]

	process      Process
	editorconfig *editorconfig.Resolver
	shellcheckrc *shellcheckrc.Resolver
	hadolint     *hadolint.Resolver
	statix       *statix.Resolver
	lintMemories lintMemories
	flakeLocks   *nix.LockFiles
	library      heldLibrary
	sem          chan struct{}
	exiting      chan struct{}
	wg           sync.WaitGroup
}

func New(conn *jsonrpc.Conn, version string, process Process) *Server {
	docs := docstore.NewStore()
	s := &Server{
		conn:         conn,
		version:      version,
		process:      process,
		logger:       slog.New(slog.NewTextHandler(os.Stderr, nil)),
		docs:         docs,
		projects:     hostnav.NewProjects(),
		snapshots:    newSnapshotCache(docs.Has),
		warming:      newCoalescer(),
		outbound:     newCoalescer(),
		semantic:     newSemanticCache(docs.Has),
		bats:         newBatsResults(),
		settings:     config.Default(),
		editorconfig: editorconfig.NewResolver(regularfile.ReadConfig, time.Now, workspace.DiskRecheck),
		shellcheckrc: newShellcheckrcResolver(shellcheckrc.Fallback(process.dirs())),
		hadolint:     newHadolintResolver(hadolint.ConfigFallback(process.dirs()), process.git()),
		statix:       newStatixResolver(),
		flakeLocks:   newFlakeLocks(),
		pending:      newRegistry[chan *jsonrpc.Message](),
		cancels:      newCancelRegistry(),
		progress:     newCancelRegistry(),
		notices:      newRegistry[struct{}](),
		sem:          make(chan struct{}, maxConcurrency),
		exiting:      make(chan struct{}),
	}
	s.warmth = newPushScheduler(warmQuiet, func(ctx context.Context, uri string) {
		s.warmNow(uri)
		if sourcing := s.openSourcing(uri); len(sourcing) > 0 {
			s.delivery.redeliver(ctx, sourcing)
		}
	})
	s.watchDisk()
	s.usePages(manpage.NewLookup(process.ManPath, process.Path))
	s.delivery = pullDelivery{server: s}
	s.workspace = newWorkspace(s)
	s.workspace.WatchDisk(s.disk)
	s.releasing = newMemoryRelease(s.projects)
	s.projects.OnDrained(func() {
		s.releasing.schedule()
		s.linkLanded()
	})
	s.registerHandlers()
	return s
}

func (s *Server) usePages(pages *manpage.Lookup) {
	s.prefetch = newPrefetcher(pages)
	s.commandDocs = commandDocs{Lookup: pages, path: s.process.PathDirs(), pathExt: s.process.pathExt()}
	executables := newExecutableCache(s.process.PathDirs(), s.process.pathExt())
	executables.disk = s.disk
	s.environment = shellEnvironment{process: s.process, pages: pages, executables: executables, prefetch: s.prefetch}
}

func (s *Server) watchDisk() {
	disk, err := diskwatch.New()
	if err != nil {
		s.logger.Debug("rechecking the disk on each request instead of being told what changed", "err", err)
		return
	}
	s.disk = disk
	disk.TrustImmutable(host.NixStoreFile)
	s.editorconfig.Watch(disk)
	s.shellcheckrc.Watch(disk)
	s.hadolint.Watch(disk)
	s.statix.Watch(disk)
	s.flakeLocks.Watch(disk)
}

func (s *Server) SetLogger(logger *slog.Logger) {
	s.logger = logger
}

func (s *Server) registerHandlers() {
	s.requests = map[string]requestHandler{}
	s.notifications = map[string]notificationHandler{}
	for _, m := range methods {
		if m.handler != nil {
			m.handler.install(s, m.name)
		}
		if m.capability.advertise != nil {
			m.capability.advertise(&s.capabilities)
		}
	}
}

func (s *Server) Run(ctx context.Context) error {
	rootCtx, cancel := context.WithCancel(ctx)
	defer func() {
		cancel()
		s.wg.Wait()
		s.delivery.stop()
		s.warmth.close()
		s.disk.Close()
	}()
	for {
		msg, err := s.conn.Read()
		s.disk.Drain()
		if err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				if s.isShutdown() {
					return nil
				}
				return errors.New("client closed input without exit")
			}
			return fmt.Errorf("reading message: %w", err)
		}
		switch {
		case msg.IsResponse():
			s.routeResponse(msg)
		case msg.IsNotification():
			s.traceIncoming("notification", msg.Method, nil, msg.Params)
			if msg.Method == exitMethod {
				close(s.exiting)
				s.wg.Wait()
				if s.isShutdown() {
					return nil
				}
				return errors.New("exit before shutdown")
			}
			s.dispatchNotification(rootCtx, msg)
		case msg.IsRequest():
			s.traceIncoming("request", msg.Method, msg.ID, msg.Params)
			if msg.Method == "initialize" || msg.Method == "shutdown" {
				s.handleLifecycleRequest(msg)
				continue
			}
			s.dispatchRequest(rootCtx, msg)
		default:
			s.logger.Warn("rejecting a message with neither a method nor an id")
			s.replyError(&jsonrpc.Message{ID: nullID}, jsonrpc.NewError(jsonrpc.CodeInvalidRequest, "a message needs a method, an id or both"))
		}
	}
}

var nullID = json.RawMessage("null")

func (s *Server) handleLifecycleRequest(msg *jsonrpc.Message) {
	if s.isShutdown() {
		s.replyError(msg, jsonrpc.NewError(jsonrpc.CodeInvalidRequest,
			"request %q after shutdown", msg.Method))
		return
	}
	initialized := s.isInitialized()
	if msg.Method == "initialize" && initialized {
		s.replyError(msg, jsonrpc.NewError(jsonrpc.CodeInvalidRequest, "the server is already initialized"))
		return
	}
	if msg.Method == "shutdown" && !initialized {
		s.replyError(msg, jsonrpc.NewError(jsonrpc.CodeServerNotInitialized, "shutdown before initialize"))
		return
	}
	handler, ok := s.requests[msg.Method]
	if !ok {
		s.replyError(msg, jsonrpc.NewError(jsonrpc.CodeMethodNotFound,
			"method %q not found", msg.Method))
		return
	}
	result, err := s.invoke(context.Background(), handler, s.docs.View(), msg)
	if err != nil {
		s.replyError(msg, err)
		return
	}
	if err := s.conn.Reply(msg.ID, result, nil); err != nil {
		s.logger.Error("writing response", "method", msg.Method, "err", err)
	}
}

func (s *Server) dispatchRequest(ctx context.Context, msg *jsonrpc.Message) {
	if s.isShutdown() {
		s.replyError(msg, jsonrpc.NewError(jsonrpc.CodeInvalidRequest,
			"request %q after shutdown", msg.Method))
		return
	}
	if !s.isInitialized() {
		s.replyError(msg, jsonrpc.NewError(jsonrpc.CodeServerNotInitialized,
			"request %q before initialize", msg.Method))
		return
	}
	handler, ok := s.requests[msg.Method]
	if !ok {
		s.replyError(msg, jsonrpc.NewError(jsonrpc.CodeMethodNotFound,
			"method %q not found", msg.Method))
		return
	}
	docs := s.docs.View()
	s.wg.Add(1)
	rctx, cancel := context.WithCancel(ctx)
	s.cancels.store(string(msg.ID), cancel)
	go func() {
		defer s.wg.Done()
		select {
		case s.sem <- struct{}{}:
		case <-rctx.Done():
			cancel()
			s.replyError(msg, jsonrpc.NewError(jsonrpc.CodeRequestCancelled,
				"request %q was cancelled before processing", msg.Method))
			return
		}
		defer func() { <-s.sem }()
		defer cancel()
		defer s.cancels.remove(string(msg.ID))
		rctx := context.WithValue(rctx, requestSlotKey{}, s.sem)

		result, err := s.invoke(rctx, handler, docs, msg)
		if errors.Is(err, context.Canceled) && rctx.Err() != nil {
			err = jsonrpc.NewError(jsonrpc.CodeRequestCancelled,
				"request %q was cancelled", msg.Method)
		}
		if err != nil {
			s.replyError(msg, err)
			return
		}
		if err := s.conn.Reply(msg.ID, result, nil); err != nil {
			s.logger.Error("writing response", "method", msg.Method, "err", err)
		}
	}()
}

func (s *Server) invoke(ctx context.Context, handler requestHandler, docs *docstore.View, msg *jsonrpc.Message) (result any, err error) {
	defer func() {
		s.releasing.schedule()
		if r := recover(); r != nil {
			err = jsonrpc.NewError(jsonrpc.CodeInternalError,
				"panic handling %s: %v", msg.Method, r)
		}
	}()
	result, err = handler(ctx, docs, msg.Params)
	if invalid, ok := errors.AsType[*invalidParams](err); ok {
		return nil, jsonrpc.NewError(jsonrpc.CodeInvalidParams, "parsing %s params: %v", msg.Method, invalid.err)
	}
	return result, err
}

func (s *Server) dispatchNotification(ctx context.Context, msg *jsonrpc.Message) {
	if !s.isInitialized() {
		s.logger.Warn("dropping notification before initialize", "method", msg.Method)
		return
	}
	handler, ok := s.notifications[msg.Method]
	if !ok {
		if strings.HasPrefix(msg.Method, "$/") {
			return
		}
		s.logger.Warn("ignoring unknown notification", "method", msg.Method)
		return
	}
	if err := handler(ctx, msg.Params); err != nil {
		s.logger.Error("handling notification", "method", msg.Method, "err", err)
	}
}

func (s *Server) replyError(msg *jsonrpc.Message, err error) {
	rpcErr, isRPC := errors.AsType[*jsonrpc.Error](err)
	if isRPC {
		if writeErr := s.conn.Reply(msg.ID, nil, rpcErr); writeErr != nil {
			s.logger.Error("writing error response", "method", msg.Method, "err", writeErr)
		}
		return
	}
	if writeErr := s.conn.Reply(msg.ID, nil, jsonrpc.NewError(jsonrpc.CodeInternalError, "%v", err)); writeErr != nil {
		s.logger.Error("writing error response", "method", msg.Method, "err", writeErr)
	}
}

func (s *Server) routeResponse(msg *jsonrpc.Message) {
	waiter, ok := s.pending.take(string(msg.ID))
	if !ok {
		s.logger.Warn("response with unknown request id", "id", string(msg.ID))
		return
	}
	select {
	case waiter <- msg:
	default:
		s.logger.Warn("dropping response for expired call", "id", string(msg.ID))
	}
}

func (s *Server) call(ctx context.Context, method string, params, result any) error {
	id := json.RawMessage(strconv.FormatInt(s.nextID.Add(1), 10))
	waiter := make(chan *jsonrpc.Message, 1)
	s.pending.store(string(id), waiter)
	defer s.pending.remove(string(id))
	if err := s.conn.Request(id, method, params); err != nil {
		return fmt.Errorf("sending %s request: %w", method, err)
	}
	select {
	case msg := <-waiter:
		if msg.Error != nil {
			return fmt.Errorf("%s failed: %w", method, msg.Error)
		}
		if result == nil || len(msg.Result) == 0 || string(msg.Result) == "null" {
			return nil
		}
		if err := json.Unmarshal(msg.Result, result); err != nil {
			return fmt.Errorf("parsing %s result: %w", method, err)
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-s.exiting:
		return fmt.Errorf("%s: the client sent exit before answering", method)
	}
}

type phase uint8

const (
	starting phase = iota
	running
	shutDown
)

func (s *Server) isInitialized() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.phase != starting
}

func (s *Server) isShutdown() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.phase == shutDown
}
