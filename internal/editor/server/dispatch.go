package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/stubbedev/shell-lsp/internal/document/docstore"
	"github.com/stubbedev/shell-lsp/internal/editor/config"
	"github.com/stubbedev/shell-lsp/internal/files/watch/diskwatch"
	"github.com/stubbedev/shell-lsp/internal/host"
	"github.com/stubbedev/shell-lsp/internal/project/hostnav"
	"github.com/stubbedev/shell-lsp/internal/project/workspace"
	"github.com/stubbedev/shell-lsp/internal/protocol/jsonrpc"
	"github.com/stubbedev/shell-lsp/internal/protocol/lsp"
	"github.com/stubbedev/shell-lsp/internal/shell/builtin/manpage"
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

func onNotification[P any](handle func(*Server, context.Context, P)) notificationBinding {
	return onFallibleNotification(func(s *Server, ctx context.Context, params P) error {
		handle(s, ctx, params)
		return nil
	})
}

func onFallibleNotification[P any](handle func(*Server, context.Context, P) error) notificationBinding {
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
	*clientLink
	session  session
	settings settingsStore
	configs  projectFiles

	version      string
	docs         *docstore.Store
	snapshots    *snapshotCache
	warming      *coalescer
	warmth       *pushScheduler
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

	capabilities ServerCapabilities

	requests      map[string]requestHandler
	notifications map[string]notificationHandler

	cancels cancelRegistry

	process      Process
	lintMemories lintMemories
	library      heldLibrary
	sem          chan struct{}
	wg           sync.WaitGroup
}

func New(conn *jsonrpc.Conn, version string, process Process) *Server {
	docs := docstore.NewStore()
	s := &Server{
		clientLink: newClientLink(conn),
		version:    version,
		process:    process,
		docs:       docs,
		projects:   hostnav.NewProjects(),
		snapshots:  newSnapshotCache(docs.Has),
		warming:    newCoalescer(),
		semantic:   newSemanticCache(docs.Has),
		bats:       newBatsResults(),
		settings:   settingsStore{global: config.Default()},
		configs:    newProjectFiles(process.dirs(), process.git()),
		cancels:    newCancelRegistry(),
		sem:        make(chan struct{}, maxConcurrency),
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
	s.configs.watch(disk)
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
				if s.session.isShutdown() {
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
				if s.session.isShutdown() {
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
	if s.session.isShutdown() {
		s.replyError(msg, jsonrpc.NewError(jsonrpc.CodeInvalidRequest,
			"request %q after shutdown", msg.Method))
		return
	}
	initialized := s.session.isInitialized()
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
	if s.session.isShutdown() {
		s.replyError(msg, jsonrpc.NewError(jsonrpc.CodeInvalidRequest,
			"request %q after shutdown", msg.Method))
		return
	}
	if !s.session.isInitialized() {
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
	if !s.session.isInitialized() {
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
