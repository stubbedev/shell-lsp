package server

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/stubbedev/shell-lsp/internal/editor/docstore"
	"github.com/stubbedev/shell-lsp/internal/editor/protocol/lsp"
	"github.com/stubbedev/shell-lsp/internal/host"
	"github.com/stubbedev/shell-lsp/internal/host/hostnav"
	"github.com/stubbedev/shell-lsp/internal/host/nix"
	"github.com/stubbedev/shell-lsp/internal/host/nix/nixeval"
)

type nixRequest struct {
	server  *Server
	session *nixSession
	parent  context.Context
	dir     string
	classes func() []nix.OptionClass
	module  func() *hostnav.Group

	deadline   context.Context
	cancel     context.CancelFunc
	incomplete bool
	sources    []nixeval.OptionSource
	loaded     bool
	trees      map[nixeval.OptionSource]*nixeval.OptionTree
	base       *nixeval.OptionTree
}

func (s *Server) nixEvaluated(ctx context.Context, docs *docstore.View, snap *snapshot) *nixRequest {
	r := &nixRequest{server: s, parent: ctx, trees: map[nixeval.OptionSource]*nixeval.OptionTree{}}
	if !snap.settings.Nix.Evaluate || !snap.Doc.Local {
		if !s.nixEvaluationWanted() {
			s.closeNixSession(false)
		}
		return r
	}
	dir, ok := s.nixFlakeDir(snap.Path)
	if !ok {
		return r
	}
	session := s.nixSession()
	if session == nil {
		return r
	}
	s.warmFlake(session, dir, false)
	r.session, r.dir = session, dir
	r.classes = sync.OnceValue(func() []nix.OptionClass { return r.fileClasses(docs, snap) })
	r.module = sync.OnceValue(func() *hostnav.Group { return r.moduleGroup(docs, snap) })
	return r
}

func (r *nixRequest) moduleGroup(docs *docstore.View, snap *snapshot) *hostnav.Group {
	h, ok := hostnav.Of(snap.File)
	if !ok {
		return nil
	}
	g, err := r.server.group(r.parent, docs, h)
	if err != nil {
		if r.parent.Err() == nil {
			r.server.logger.Warn("finding the modules of a Nix file", "path", snap.Path, "err", err)
		}
		return nil
	}
	r.incomplete = r.incomplete || g.Linking()
	return g
}

func (r *nixRequest) realised(declarations []nixeval.Declaration) []nixeval.Declaration {
	if r.session == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(r.parent, nixJumpDeadline)
	defer cancel()
	var out []nixeval.Declaration
	for _, d := range declarations {
		if !filepath.IsAbs(d.File) {
			continue
		}
		err := r.session.client.RealiseFile(ctx, r.dir, d.File)
		if err == nil {
			out = append(out, d)
			continue
		}
		r.jumpProblem(d, err)
	}
	return out
}

func (r *nixRequest) jumpProblem(d nixeval.Declaration, err error) {
	s := r.server
	if notReady, fetching := errors.AsType[*nixeval.NotReadyError](err); fetching {
		s.notify(showMessageMethod, lsp.ShowMessageParams{Type: lsp.MessageInfo, Message: "Still fetching " + d.File + "; try again when it is on disk."})
		r.session.watch(notReady.Refresh, s.nixProblem)
		return
	}
	if unavailable, gone := errors.AsType[*nixeval.FileUnavailableError](err); gone {
		s.notify(showMessageMethod, lsp.ShowMessageParams{Type: lsp.MessageWarning, Message: unavailable.Error()})
		return
	}
	s.nixProblem(err)
}

func (r *nixRequest) ModuleSites(start int) []nix.OptionSite {
	if r.module == nil {
		return nil
	}
	g := r.module()
	if g == nil {
		return nil
	}
	return g.NixModuleSites(start)
}

func (r *nixRequest) fileClasses(docs *docstore.View, snap *snapshot) []nix.OptionClass {
	s := r.server
	lookup := r.session.classLookup(snap.URI, s.hostStamp(docs, host.Nix), func(ctx context.Context) []nix.OptionClass {
		return s.nixFileClasses(ctx, docs, snap)
	})
	patience := time.NewTimer(cmp.Or(s.nixEval.classPatience, nixClassPatience))
	defer patience.Stop()
	select {
	case <-lookup.done:
		return lookup.settled()
	case <-patience.C:
	case <-r.parent.Done():
	}
	r.incomplete = true
	return lookup.settled()
}

func (s *Server) nixFileClasses(ctx context.Context, docs *docstore.View, snap *snapshot) []nix.OptionClass {
	h, ok := hostnav.Of(snap.File)
	if !ok {
		return nil
	}
	env := s.hostEnv(docs, h.Language())
	env.Patience = 0
	g, err := hostnav.Build(ctx, h, env)
	if err != nil {
		if ctx.Err() == nil {
			s.logger.Warn("finding the module classes of a Nix file", "path", snap.Path, "err", err)
		}
		return nil
	}
	return g.NixClasses()
}

func (r *nixRequest) done() {
	if r.cancel != nil {
		r.cancel()
	}
}

func (r *nixRequest) ctx() context.Context {
	if r.deadline == nil {
		r.deadline, r.cancel = context.WithTimeout(r.parent, nixRequestDeadline)
	}
	return r.deadline
}

func nixValue[T any](r *nixRequest, answer nixeval.Answer[T], err error) (T, bool) {
	value, stale := answer.Get()
	if err != nil {
		r.failed(err)
		return value, false
	}
	if stale != nil {
		r.waitFor(stale.Refresh)
		if pendingRefresh(stale.Refresh) {
			r.server.warmFlake(r.session, r.dir, true)
		}
	}
	return value, true
}

func (r *nixRequest) waitFor(refresh *nixeval.Refresh) {
	r.incomplete = r.incomplete || pendingRefresh(refresh)
	r.session.watch(refresh, r.server.nixProblem)
}

func (r *nixRequest) failed(err error) {
	if notReady, ok := errors.AsType[*nixeval.NotReadyError](err); ok {
		r.incomplete = true
		r.session.watch(notReady.Refresh, r.server.nixProblem)
		return
	}
	if errors.Is(err, context.DeadlineExceeded) && r.parent.Err() == nil {
		r.incomplete = true
		return
	}
	r.server.nixProblem(err)
}

func (r *nixRequest) optionSources() ([]nixeval.OptionSource, bool) {
	if !r.loaded {
		answer, err := r.session.client.OptionSources(r.ctx(), r.dir)
		sources, ok := nixValue(r, answer, err)
		if !ok {
			return nil, false
		}
		r.sources, r.loaded = sources, true
	}
	return r.sources, true
}

type optionRoot struct {
	source string
	tree   *nixeval.OptionTree
	prefix []string
}

func (r *nixRequest) sourceTree(source nixeval.OptionSource) *nixeval.OptionTree {
	if tree, ok := r.trees[source]; ok {
		return tree
	}
	answer, err := r.session.client.Options(r.ctx(), r.dir, source)
	tree, ok := nixValue(r, answer, err)
	if !ok {
		return nil
	}
	r.trees[source] = tree
	return tree
}

func (r *nixRequest) baseTree() *nixeval.OptionTree {
	if r.base == nil {
		answer, err := r.session.client.BaseOptions(r.ctx(), r.dir)
		if tree, ok := nixValue(r, answer, err); ok {
			r.base = tree
		}
	}
	return r.base
}

func sourceLabel(source nixeval.OptionSource) string {
	return strings.TrimSpace(source.Kind.String() + " " + source.Name)
}

func (r *nixRequest) classesFor(class nix.OptionClass) []nix.OptionClass {
	if class != nix.ClassUnknown {
		return []nix.OptionClass{class}
	}
	classes := r.classes()
	if len(classes) == 0 || slices.Contains(classes, nix.ClassUnknown) {
		return []nix.OptionClass{nix.ClassUnknown}
	}
	return classes
}

func (r *nixRequest) rootsOf(class nix.OptionClass) []optionRoot {
	if r.session == nil {
		return nil
	}
	classes := r.classesFor(class)
	sources, ok := r.optionSources()
	if !ok {
		return nil
	}
	var out []optionRoot
	for _, c := range classes {
		out = append(out, r.classRoots(c, sources)...)
	}
	return out
}

func (r *nixRequest) classRoots(class nix.OptionClass, sources []nixeval.OptionSource) []optionRoot {
	var out []optionRoot
	add := func(label string, tree *nixeval.OptionTree, prefix []string) {
		if tree != nil {
			out = append(out, optionRoot{source: label, tree: tree, prefix: prefix})
		}
	}
	hasNixOS := false
	for _, source := range sources {
		switch source.Kind {
		case nixeval.SourceNixOS:
			hasNixOS = true
			if class == nix.ClassNixOS || class == nix.ClassUnknown {
				add(sourceLabel(source), r.sourceTree(source), nil)
			}
			if class == nix.ClassHomeManager || class == nix.ClassUnknown {
				add("home-manager in "+sourceLabel(source), r.sourceTree(source), nixUserOptions)
			}
		case nixeval.SourceHomeManager:
			if class == nix.ClassHomeManager || class == nix.ClassUnknown {
				add(sourceLabel(source), r.sourceTree(source), nil)
			}
		case nixeval.SourceFlakeParts:
			if class == nix.ClassFlakeParts || class == nix.ClassUnknown {
				add(sourceLabel(source), r.sourceTree(source), nil)
			}
			if class == nix.ClassPerSystem {
				add(sourceLabel(source), r.sourceTree(source), []string{"perSystem"})
			}
		}
	}
	if class == nix.ClassNixOS && !hasNixOS {
		add("NixOS options of the locked nixpkgs", r.baseTree(), nil)
	}
	return out
}

func appendSource(sources []string, source string) []string {
	if slices.Contains(sources, source) {
		return sources
	}
	return append(sources, source)
}

func (r *nixRequest) OptionChildren(site nix.OptionSite) []nix.OptionChild {
	merged := map[string]*nix.OptionChild{}
	for _, root := range r.rootsOf(site.Class) {
		node, ok := root.tree.Lookup(slices.Concat(root.prefix, site.Path))
		if !ok {
			continue
		}
		for child := range node.Children() {
			if child.IsPlaceholder() {
				continue
			}
			name := child.Name()
			entry, seen := merged[name]
			if !seen {
				entry = &nix.OptionChild{Name: name}
				merged[name] = entry
			}
			entry.Sources = appendSource(entry.Sources, root.source)
			if option, ok := child.Option(); ok && entry.Option == nil {
				entry.Option = &option
			}
		}
	}
	out := make([]nix.OptionChild, 0, len(merged))
	for _, name := range slices.Sorted(maps.Keys(merged)) {
		out = append(out, *merged[name])
	}
	return out
}

func (r *nixRequest) OptionAt(site nix.OptionSite) (nix.SourcedOption, bool) {
	var found nix.SourcedOption
	for _, root := range r.rootsOf(site.Class) {
		node, ok := root.tree.Lookup(slices.Concat(root.prefix, site.Path))
		if !ok {
			continue
		}
		option, ok := node.Option()
		if !ok {
			continue
		}
		if found.Sources == nil {
			found.Option = option
		}
		found.Sources = appendSource(found.Sources, root.source)
	}
	return found, found.Sources != nil
}

func (r *nixRequest) NixpkgsChildren(path []string, prefix string) []string {
	if r.session == nil {
		return nil
	}
	answer, err := r.session.client.NixpkgsAttrs(r.ctx(), r.dir, path, prefix)
	names, ok := nixValue(r, answer, err)
	if !ok {
		return nil
	}
	if prefix != "" || len(names) > maxNixpkgsItems {
		r.incomplete = true
	}
	return names[:min(len(names), maxNixpkgsItems)]
}

func (r *nixRequest) NixpkgsDeclaration(path []string) (nixeval.Declaration, bool) {
	if r.session == nil {
		return nixeval.Declaration{}, false
	}
	answer, err := r.session.client.NixpkgsDeclaration(r.ctx(), r.dir, path)
	declaration, ok := nixValue(r, answer, err)
	if !ok || declaration == nil {
		return nixeval.Declaration{}, false
	}
	return *declaration, true
}

func (r *nixRequest) NixpkgsPackage(path []string) (*nixeval.Package, bool) {
	if r.session == nil {
		return nil, false
	}
	answer, err := r.session.client.NixpkgsPackage(r.ctx(), r.dir, path)
	pkg, ok := nixValue(r, answer, err)
	return pkg, ok && pkg != nil
}
