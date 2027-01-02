package server

import (
	"context"
	"strconv"
)

type progressCreateParams struct {
	Token string `json:"token"`
}

type progressParams struct {
	Token string        `json:"token"`
	Value progressValue `json:"value"`
}

type progressKind string

const (
	progressBegin  progressKind = "begin"
	progressReport progressKind = "report"
	progressEnd    progressKind = "end"
)

type progressValue struct {
	Kind        progressKind `json:"kind"`
	Title       string       `json:"title,omitempty"`
	Message     string       `json:"message,omitempty"`
	Percentage  int          `json:"percentage,omitempty"`
	Cancellable bool         `json:"cancellable,omitempty"`
}

type Progress struct {
	client *clientLink
	token  string
	ctx    context.Context
	cancel context.CancelFunc
}

func (c *clientLink) StartProgress(ctx context.Context, title string) (*Progress, error) {
	token := "shell-lsp/progress-" + strconv.FormatInt(c.nextID.Add(1), 10)
	if err := c.call(ctx, progressCreateMethod, progressCreateParams{Token: token}, nil); err != nil {
		return nil, err
	}
	pctx, cancel := context.WithCancel(ctx)
	p := &Progress{client: c, token: token, ctx: pctx, cancel: cancel}
	c.progress.store(token, cancel)
	return p, p.notify(progressValue{Kind: progressBegin, Title: title, Cancellable: true})
}

func (p *Progress) Context() context.Context { return p.ctx }

func (p *Progress) Report(message string, percentage int) error {
	return p.notify(progressValue{Kind: progressReport, Message: message, Percentage: percentage})
}

func (p *Progress) End(message string) error {
	p.client.progress.remove(p.token)
	p.cancel()
	return p.notify(progressValue{Kind: progressEnd, Message: message})
}

func (p *Progress) notify(value progressValue) error {
	return p.client.conn.Notify(progressMethod, progressParams{Token: p.token, Value: value})
}

type workDone struct {
	client   *clientLink
	progress *Progress
}

func (s *Server) beginWorkDone(ctx context.Context, title string) (*workDone, context.Context, error) {
	if !s.session.clientCapabilities().Window.WorkDoneProgress {
		return &workDone{client: s.clientLink}, ctx, nil
	}
	progress, err := s.StartProgress(ctx, title)
	if err != nil {
		return nil, nil, err
	}
	return &workDone{client: s.clientLink, progress: progress}, progress.Context(), nil
}

func (w *workDone) report(message string, percentage int) {
	if w.progress == nil {
		return
	}
	if err := w.progress.Report(message, percentage); err != nil {
		w.client.logger.Warn("reporting progress", "err", err)
	}
}

func (w *workDone) end(message string) {
	if w.progress == nil {
		return
	}
	if err := w.progress.End(message); err != nil {
		w.client.logger.Warn("ending progress", "err", err)
	}
}

func (s *Server) handleWorkDoneProgressCancel(_ context.Context, cancelParams progressCreateParams) error {
	s.progress.cancel(cancelParams.Token)
	return nil
}
