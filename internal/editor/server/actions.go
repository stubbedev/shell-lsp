package server

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/stubbedev/shell-lsp/internal/check/finding"
	"github.com/stubbedev/shell-lsp/internal/editor/docstore"
	"github.com/stubbedev/shell-lsp/internal/editor/protocol/jsonrpc"
	"github.com/stubbedev/shell-lsp/internal/editor/protocol/lsp"
	"github.com/stubbedev/shell-lsp/internal/files/fileuri"
	"github.com/stubbedev/shell-lsp/internal/files/platform"
	"github.com/stubbedev/shell-lsp/internal/files/workspace"
	"github.com/stubbedev/shell-lsp/internal/host"
	"github.com/stubbedev/shell-lsp/internal/host/hostnav"
	"github.com/stubbedev/shell-lsp/internal/shell/analysis/navigation"
	"github.com/stubbedev/shell-lsp/internal/shell/ide/actions"
	"github.com/stubbedev/shell-lsp/internal/shell/parser"
	"github.com/stubbedev/shell-lsp/internal/shell/shellcheck/shellcheckrc"
	"github.com/stubbedev/shell-lsp/internal/text/textedit"
)

type actionData struct {
	URI      string            `json:"uri"`
	Version  int32             `json:"version"`
	Refactor *actions.Refactor `json:"refactor,omitempty"`
	FixAll   *finding.Code     `json:"fixAll,omitempty"`
}

func (s *Server) handleCodeAction(ctx context.Context, docs *docstore.View, actionParams lsp.CodeActionParams) (any, error) {
	snap, err := s.snapshot(docs, actionParams.TextDocument.URI)
	if err != nil {
		return nil, err
	}
	selection, inShell := snap.positions().Span(actionParams.Range)
	only := actionParams.Context.Only
	doc, sources := s.actionDocument(snap)
	in := actions.Input{
		Document:       doc,
		Selection:      selection,
		Diagnostics:    s.toActionDiagnostics(snap, actionParams.Context.Diagnostics),
		AllDiagnostics: s.lintActionDiagnostics(snap),
	}
	settings := sync.OnceValues(func() (actions.SettingsFile, bool) { return s.settingsFileFor(snap.Path) })
	in.Settings = settings
	caps := s.session.clientCapabilities()
	literal := caps.TextDocument.CodeAction.CodeActionLiteralSupport != nil
	lazy := slices.Contains(caps.TextDocument.CodeAction.ResolveSupport.Properties, "edit") && !snap.Doc.Projected()
	out := []any{}
	h, hosted := hostnav.Of(snap.File)
	for _, a := range actions.Actions(in) {
		if !wants(only, a.Kind) || hosted && a.Kind == actions.SourceFixAll || a.Refactor != nil && !inShell || !expressible(snap, sources, a) {
			continue
		}
		action, err := s.codeAction(docs, snap, sources, settings, actionParams.Context.Diagnostics, a, lazy)
		if err != nil {
			return nil, err
		}
		if literal {
			out = append(out, action)
			continue
		}
		arg, err := json.Marshal(action.Edit)
		if err != nil {
			return nil, err
		}
		out = append(out, lsp.Command{Title: a.Title, Command: commandApplyEdit, Arguments: []json.RawMessage{arg}})
	}
	if hosted {
		fixes, err := s.hostActions(ctx, docs, snap, h, actionParams)
		if err != nil {
			return nil, err
		}
		for _, fix := range fixes {
			if literal {
				out = append(out, fix)
				continue
			}
			if fix.Command != nil {
				out = append(out, *fix.Command)
				continue
			}
			arg, err := json.Marshal(fix.Edit)
			if err != nil {
				return nil, err
			}
			out = append(out, lsp.Command{Title: fix.Title, Command: commandApplyEdit, Arguments: []json.RawMessage{arg}})
		}
	}
	return out, nil
}

func (s *Server) hostActions(ctx context.Context, docs *docstore.View, snap *snapshot, h hostnav.Host, p lsp.CodeActionParams) ([]lsp.CodeAction, error) {
	var out []lsp.CodeAction
	if wants(p.Context.Only, actions.QuickFix) {
		fixes, err := s.nativeFixes(ctx, docs, h, p)
		if err != nil {
			return nil, err
		}
		out = fixes
	}
	if h.Language() == host.Nix {
		refactorings, err := s.nixRefactorings(snap, p)
		if err != nil {
			return nil, err
		}
		out = append(out, refactorings...)
	}
	if !wants(p.Context.Only, actions.SourceFixAll) {
		return out, nil
	}
	edits, ok := s.hostFixAllEdits(snap, h)
	if !ok || len(edits) == 0 {
		return out, nil
	}
	edit, err := s.workspaceEdit(snap.Doc.Source(), snap.encoding, edits)
	if err != nil {
		return nil, err
	}
	return append(out, lsp.CodeAction{Title: actions.FixAllTitle, Kind: lsp.CodeActionKind(actions.SourceFixAll), Edit: &edit}), nil
}

func (s *Server) nixRefactorings(snap *snapshot, p lsp.CodeActionParams) ([]lsp.CodeAction, error) {
	source := snap.Doc.Source()
	selection, _ := source.Positions(snap.encoding).Span(p.Range)
	var out []lsp.CodeAction
	for _, a := range actions.Nix(snap.Native.Nix(), selection) {
		if !wants(p.Context.Only, a.Kind) {
			continue
		}
		if a.CreateNix != nil {
			extracted, offered, err := s.nixExtractEdit(snap, a)
			if err != nil {
				return nil, err
			}
			if offered {
				out = append(out, lsp.CodeAction{Title: a.Title, Kind: lsp.CodeActionKind(a.Kind), Edit: &extracted})
			}
			continue
		}
		edit, err := s.workspaceEdit(source, snap.encoding, a.Edits)
		if err != nil {
			return nil, err
		}
		out = append(out, lsp.CodeAction{Title: a.Title, Kind: lsp.CodeActionKind(a.Kind), Edit: &edit})
	}
	return out, nil
}

func (s *Server) nixExtractEdit(snap *snapshot, a actions.Action) (lsp.WorkspaceEdit, bool, error) {
	caps := s.session.clientCapabilities().Workspace.WorkspaceEdit
	if !snap.Doc.Local || !caps.DocumentChanges || !slices.Contains(caps.ResourceOperations, "create") {
		return lsp.WorkspaceEdit{}, false, nil
	}
	path := filepath.Join(filepath.Dir(snap.Path), a.CreateNix.Name)
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		return lsp.WorkspaceEdit{}, false, nil
	}
	uri := fileuri.FromPath(path)
	created := docstore.NewDocument(uri, "nix", 0, "")
	edit, err := s.multiFileEdit(snap.encoding, []fileEdits{
		{doc: snap.Doc.Source(), edits: a.Edits},
		{doc: created, edits: []textedit.Edit{{Start: 0, End: 0, NewText: a.CreateNix.Text}}},
	})
	if err != nil {
		return lsp.WorkspaceEdit{}, false, err
	}
	edit.CreateFiles = []lsp.CreateFile{{URI: uri}}
	return edit, true, nil
}

func (s *Server) hostFixAllEdits(snap *snapshot, h hostnav.Host) ([]textedit.Edit, bool) {
	shell, ok := snap.Doc.SourceEdits(actions.FixAll(s.lintActionDiagnostics(snap)))
	if !ok {
		return nil, false
	}
	docker := s.hadolintOf(snap.File, snap.settings)
	native := finding.FindingsSafeEdits(docker.Host(s.nativeFindings(h, snap.settings, docker)))
	groups := [][]textedit.Edit{shell, native}
	if findings, wrapped := s.nixProvenFindings(snap.File); wrapped != nil {
		if proven, written := wrapped.Doc.SourceEdits(finding.FindingsSafeEdits(findings)); written {
			groups = append(groups, proven)
		}
	}
	return textedit.NonOverlapping(groups), true
}

func expressible(snap *snapshot, sources func() actionSources, a actions.Action) bool {
	if !snap.Doc.Projected() {
		return true
	}
	if _, ok := snap.Doc.SourceEdits(a.Edits); !ok {
		return false
	}
	for _, o := range a.Others {
		target, found := sources().files[o.URI]
		if !found {
			return false
		}
		if _, ok := target.Doc.SourceEdits(o.Edits); !ok {
			return false
		}
	}
	return true
}

func (s *Server) codeAction(docs *docstore.View, snap *snapshot, sources func() actionSources, settings func() (actions.SettingsFile, bool), contextDiags []lsp.Diagnostic, a actions.Action, lazy bool) (lsp.CodeAction, error) {
	action := lsp.CodeAction{Title: a.Title, Kind: lsp.CodeActionKind(a.Kind), IsPreferred: a.Preferred}
	for _, i := range a.Diagnostics {
		action.Diagnostics = append(action.Diagnostics, contextDiags[i])
	}
	if lazy && (a.Refactor != nil || a.FixAllCode != nil) {
		data, err := encodeData(actionData{URI: snap.Doc.URI, Version: snap.Doc.Version, Refactor: a.Refactor, FixAll: a.FixAllCode})
		if err != nil {
			return lsp.CodeAction{}, err
		}
		action.Data = data
		return action, nil
	}
	if a.Settings != nil {
		file, _ := settings()
		edit, err := s.settingsEdit(snap.encoding, a.Title, file, *a.Settings)
		if err != nil {
			return lsp.CodeAction{}, err
		}
		action.Edit = &edit
		return action, nil
	}
	edit, err := s.changeEdit(docs, snap, sources, a.Title, a.Edits, a.Others)
	if err != nil {
		return lsp.CodeAction{}, err
	}
	action.Edit = &edit
	return action, nil
}

type actionSources struct {
	list  []actions.Source
	files map[string]*workspace.File
}

func (s *Server) actionDocument(snap *snapshot) (actions.Document, func() actionSources) {
	resolve := sync.OnceValue(func() actionSources {
		roots := s.workspace.Roots()
		out := actionSources{files: map[string]*workspace.File{}}
		for _, ref := range navigation.Sources(snap.File, s.navigationEnv()) {
			target := ref.Target
			if target == nil || target.URI == snap.URI || !slices.ContainsFunc(roots, func(root string) bool { return platform.Native.Within(target.Path, root) }) {
				continue
			}
			out.files[target.URI] = target
			out.list = append(out.list, actions.Source{URI: target.URI, Name: navigation.RelativeName(snap.Path, target.Path), Tree: target.Tree, Command: ref.Command})
		}
		return out
	})
	closure := sync.OnceValues(func() ([]*parser.Tree, bool) {
		files, complete := navigation.Closure(snap.File, s.navigationEnv())
		trees := make([]*parser.Tree, len(files))
		for i, f := range files {
			trees[i] = f.Tree
		}
		return trees, complete
	})
	return actions.Document{Tree: snap.Tree, Format: snap.formatStyle().Options(), Sources: func() []actions.Source { return resolve().list }, SourcedTrees: closure}, resolve
}

func (s *Server) changeEdit(docs *docstore.View, snap *snapshot, sources func() actionSources, title string, edits []textedit.Edit, others []actions.FileEdits) (lsp.WorkspaceEdit, error) {
	files := []fileEdits{{doc: snap.Doc, versioned: true, edits: edits}}
	for _, o := range others {
		target, ok := sources().files[o.URI]
		if !ok {
			return lsp.WorkspaceEdit{}, jsonrpc.NewError(jsonrpc.CodeRequestFailed, "refactoring edits %s, which %s does not source", o.URI, snap.Doc.URI)
		}
		_, open := docs.Document(o.URI)
		files = append(files, fileEdits{doc: target.Doc, versioned: open, edits: o.Edits})
	}
	edit, err := s.multiFileEdit(snap.encoding, files)
	if err != nil {
		return lsp.WorkspaceEdit{}, err
	}
	if len(others) > 0 {
		s.annotateForConfirmation(&edit, title)
	}
	return edit, nil
}

const crossFileAnnotation = "crossFile"

func (s *Server) annotateForConfirmation(edit *lsp.WorkspaceEdit, label string) {
	caps := s.session.clientCapabilities().Workspace.WorkspaceEdit
	if caps.ChangeAnnotationSupport == nil || len(edit.DocumentChanges) == 0 {
		return
	}
	edit.ChangeAnnotations = map[string]lsp.ChangeAnnotation{crossFileAnnotation: {Label: label, NeedsConfirmation: true}}
	for i := range edit.CreateFiles {
		edit.CreateFiles[i].AnnotationID = crossFileAnnotation
	}
	for i := range edit.DocumentChanges {
		for j := range edit.DocumentChanges[i].Edits {
			edit.DocumentChanges[i].Edits[j].AnnotationID = crossFileAnnotation
		}
	}
}

func (s *Server) settingsFileFor(path string) (actions.SettingsFile, bool) {
	root, ok := s.workspace.RootOf(path)
	if !ok {
		return actions.SettingsFile{}, false
	}
	rc, found, err := s.nearestShellcheckrc(path)
	if err != nil {
		return actions.SettingsFile{}, false
	}
	if found && platform.Native.Within(rc.Path, root) {
		return actions.SettingsFile{URI: fileuri.FromPath(rc.Path), Text: rc.Text, Exists: true}, true
	}
	caps := s.session.clientCapabilities().Workspace.WorkspaceEdit
	if !caps.DocumentChanges || !slices.Contains(caps.ResourceOperations, "create") || !rc.Relocatable() {
		return actions.SettingsFile{}, false
	}
	return actions.SettingsFile{URI: fileuri.FromPath(filepath.Join(root, shellcheckrc.FileName)), Text: rc.Text}, true
}

func (s *Server) settingsEdit(enc docstore.Encoding, title string, file actions.SettingsFile, change actions.SettingsEdit) (lsp.WorkspaceEdit, error) {
	doc := docstore.NewDocument(change.URI, "", 0, file.Text)
	if change.Create {
		doc = docstore.NewDocument(change.URI, "", 0, "")
	}
	edit, err := s.multiFileEdit(enc, []fileEdits{{doc: doc, edits: change.Edits}})
	if err != nil {
		return lsp.WorkspaceEdit{}, err
	}
	if change.Create {
		edit.CreateFiles = []lsp.CreateFile{{URI: change.URI}}
	}
	s.annotateForConfirmation(&edit, title)
	return edit, nil
}

func (s *Server) handleCodeActionResolve(_ context.Context, docs *docstore.View, action lsp.CodeAction) (any, error) {
	if action.Edit != nil || len(action.Data) == 0 {
		return action, nil
	}
	data, err := decodeData[actionData]("code action", action.Data)
	if err != nil {
		return nil, err
	}
	snap, err := s.snapshot(docs, data.URI)
	if err != nil {
		return nil, err
	}
	if snap.Doc.Version != data.Version {
		return nil, jsonrpc.NewError(jsonrpc.CodeContentModified, "%s changed since the action was offered", data.URI)
	}
	doc, sources := s.actionDocument(snap)
	change, err := s.deferredChange(snap, doc, data)
	if err != nil {
		return nil, err
	}
	edit, err := s.changeEdit(docs, snap, sources, action.Title, change.Edits, change.Others)
	if err != nil {
		return nil, err
	}
	action.Edit = &edit
	action.Data = nil
	return action, nil
}

func (s *Server) deferredChange(snap *snapshot, doc actions.Document, data actionData) (actions.Change, error) {
	switch {
	case data.Refactor != nil:
		change, ok := actions.Compute(doc, *data.Refactor)
		if !ok {
			return actions.Change{}, jsonrpc.NewError(jsonrpc.CodeRequestFailed, "the %s refactoring no longer applies", data.Refactor.Kind)
		}
		return change, nil
	case data.FixAll != nil:
		change, ok := actions.FixAllOf(*data.FixAll, s.lintActionDiagnostics(snap))
		if !ok {
			return actions.Change{}, jsonrpc.NewError(jsonrpc.CodeRequestFailed, "%s no longer has several findings to fix", data.FixAll)
		}
		return change, nil
	}
	return actions.Change{}, jsonrpc.NewError(jsonrpc.CodeInvalidParams, "code action data for %s names nothing to compute", data.URI)
}

type fileEdits struct {
	doc       *docstore.Document
	versioned bool
	edits     []textedit.Edit
}

func (s *Server) workspaceEdit(doc *docstore.Document, enc docstore.Encoding, edits []textedit.Edit) (lsp.WorkspaceEdit, error) {
	return s.multiFileEdit(enc, []fileEdits{{doc: doc, versioned: true, edits: edits}})
}

func (s *Server) multiFileEdit(enc docstore.Encoding, files []fileEdits) (lsp.WorkspaceEdit, error) {
	documentChanges := s.session.clientCapabilities().Workspace.WorkspaceEdit.DocumentChanges
	out := lsp.WorkspaceEdit{}
	for _, f := range files {
		lspEdits, ok := f.doc.TextEdits(f.edits, enc)
		if !ok {
			return lsp.WorkspaceEdit{}, jsonrpc.NewError(jsonrpc.CodeRequestFailed, "editing %s: the change cannot be written in the syntax of the file around its shell", f.doc.URI)
		}
		if !documentChanges {
			if out.Changes == nil {
				out.Changes = map[string][]lsp.TextEdit{}
			}
			out.Changes[f.doc.URI] = lspEdits
			continue
		}
		id := lsp.OptionalVersionedTextDocumentIdentifier{URI: f.doc.URI}
		if f.versioned {
			version := f.doc.Version
			id.Version = &version
		}
		out.DocumentChanges = append(out.DocumentChanges, lsp.TextDocumentEdit{TextDocument: id, Edits: lspEdits})
	}
	return out, nil
}

func (s *Server) toActionDiagnostics(snap *snapshot, diags []lsp.Diagnostic) []actions.Diagnostic {
	findings, _ := s.findings(snap.File, snap.settings, snap.generation)
	out := make([]actions.Diagnostic, 0, len(diags))
	for i, d := range diags {
		code, err := finding.ParseCode(d.Code)
		if err != nil {
			continue
		}
		span, inShell := snap.positions().Span(d.Range)
		if !inShell {
			continue
		}
		ad := actions.Diagnostic{Index: i, Code: code, Message: d.Message, Span: span}
		if j := slices.IndexFunc(findings, func(f finding.Finding) bool { return f.Code == code && f.Span == ad.Span }); j >= 0 {
			ad.Fixes = findings[j].Fixes
		}
		out = append(out, ad)
	}
	return out
}

func (s *Server) lintActionDiagnostics(snap *snapshot) []actions.Diagnostic {
	findings, _ := s.findings(snap.File, snap.settings, snap.generation)
	return actions.FindingDiagnostics(findings)
}

func wants(only []lsp.CodeActionKind, kind actions.Kind) bool {
	if len(only) == 0 {
		return true
	}
	return slices.ContainsFunc(only, func(o lsp.CodeActionKind) bool {
		return string(kind) == string(o) || strings.HasPrefix(string(kind), string(o)+".")
	})
}
