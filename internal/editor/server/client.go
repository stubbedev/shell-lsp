package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"sync/atomic"

	"github.com/stubbedev/shell-lsp/internal/editor/protocol/jsonrpc"
	"github.com/stubbedev/shell-lsp/internal/editor/protocol/lsp"
)

type clientLink struct {
	conn     *jsonrpc.Conn
	logger   *slog.Logger
	pending  *registry[chan *jsonrpc.Message]
	nextID   atomic.Int64
	outbound *coalescer
	progress cancelRegistry
	notices  *registry[struct{}]
	trace    atomic.Value
	exiting  chan struct{}
}

func newClientLink(conn *jsonrpc.Conn) *clientLink {
	return &clientLink{
		conn:     conn,
		logger:   slog.New(slog.NewTextHandler(os.Stderr, nil)),
		pending:  newRegistry[chan *jsonrpc.Message](),
		outbound: newCoalescer(),
		progress: newCancelRegistry(),
		notices:  newRegistry[struct{}](),
		exiting:  make(chan struct{}),
	}
}

func (c *clientLink) replyError(msg *jsonrpc.Message, err error) {
	rpcErr, isRPC := errors.AsType[*jsonrpc.Error](err)
	if isRPC {
		if writeErr := c.conn.Reply(msg.ID, nil, rpcErr); writeErr != nil {
			c.logger.Error("writing error response", "method", msg.Method, "err", writeErr)
		}
		return
	}
	if writeErr := c.conn.Reply(msg.ID, nil, jsonrpc.NewError(jsonrpc.CodeInternalError, "%v", err)); writeErr != nil {
		c.logger.Error("writing error response", "method", msg.Method, "err", writeErr)
	}
}

func (c *clientLink) routeResponse(msg *jsonrpc.Message) {
	waiter, ok := c.pending.take(string(msg.ID))
	if !ok {
		c.logger.Warn("response with unknown request id", "id", string(msg.ID))
		return
	}
	select {
	case waiter <- msg:
	default:
		c.logger.Warn("dropping response for expired call", "id", string(msg.ID))
	}
}

func (c *clientLink) call(ctx context.Context, method string, params, result any) error {
	id := json.RawMessage(strconv.FormatInt(c.nextID.Add(1), 10))
	waiter := make(chan *jsonrpc.Message, 1)
	c.pending.store(string(id), waiter)
	defer c.pending.remove(string(id))
	if err := c.conn.Request(id, method, params); err != nil {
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
	case <-c.exiting:
		return fmt.Errorf("%s: the client sent exit before answering", method)
	}
}

func (c *clientLink) requestRefresh(ctx context.Context, method string) {
	c.outbound.run(method, func() {
		if err := c.call(ctx, method, nil, nil); err != nil {
			c.logger.Warn("requesting refresh", "method", method, "err", err)
		}
	})
}

func (c *clientLink) noticeOnce(key string, kind lsp.MessageType, message string) {
	if !c.notices.add(key, struct{}{}) {
		return
	}
	c.logger.Warn("client notice", "message", message)
	c.notify(logMessageMethod, lsp.LogMessageParams{Type: kind, Message: message})
}

func (c *clientLink) notify(method string, params any) {
	if err := c.conn.Notify(method, params); err != nil {
		c.logger.Error("sending notification", "method", method, "err", err)
	}
}

func (c *clientLink) setTrace(value TraceValue) {
	switch value {
	case TraceOff, TraceMessages, TraceVerbose:
		c.trace.Store(value)
	default:
		c.logger.Warn("ignoring unknown trace value", "value", string(value))
	}
}

type logTraceParams struct {
	Message string `json:"message"`
	Verbose string `json:"verbose,omitempty"`
}

func (c *clientLink) traceIncoming(kind, method string, id, params json.RawMessage) {
	trace, _ := c.trace.Load().(TraceValue)
	if trace == TraceOff || trace == "" {
		return
	}
	message := "Received " + kind + " '" + method + "'."
	if len(id) > 0 {
		message = "Received " + kind + " '" + method + " - (" + string(id) + ")'."
	}
	entry := logTraceParams{Message: message}
	if trace == TraceVerbose && len(params) > 0 {
		entry.Verbose = "Params: " + string(params)
	}
	c.notify(logTraceMethod, entry)
}
