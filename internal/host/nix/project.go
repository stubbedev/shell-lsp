package nix

import (
	"cmp"
	stdcontext "context"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/stubbedev/shell-lsp/internal/host/model"
	"github.com/stubbedev/shell-lsp/internal/host/nix/scope"
	"github.com/stubbedev/shell-lsp/internal/host/nix/syntax"
)

const (
	maxProjectFiles = 4096
	maxProjectBytes = 8 << 20
	maxLoadBatch    = 256
	maxForeignFiles = 256
	maxFlowRounds   = 8
	maxSpaceDepth   = 32
	maxSpaces       = 1 << 15
	maxFlowSteps    = 1 << 24
	maxPeekedFiles  = 16
	treeExcluded    = "/_"
)

type Source interface {
	LoadAll(paths []string) []*model.Index
	Tree(dir string) ([]string, error)
	Read(path string) ([]byte, error)
}

type Request struct {
	Self        *model.Index
	SelfPath    string
	Flake       string
	Roots       []string
	Failure     string
	Home        string
	ScanCut     bool
	Shallow     bool
	ReachesPast func(starts [][]string, limit int64, known func(string) bool) bool
}

type flowCaller struct {
	unit *symbolTable
	call flowCall
}

type Project struct {
	ctx    stdcontext.Context
	mu     sync.Mutex
	source Source
	units  []*symbolTable
	paths  []string
	files  map[*symbolTable]int
	byPath map[string]int
	tried  map[string]bool
	trees  map[string][]string

	truncated   bool
	reachesPast func(starts [][]string, limit int64, known func(string) bool) bool
	shallow     bool
	bytes       int
	failure     string
	scanCut     bool
	home        string
	settled     bool
	foreign     map[int]bool
	peek        Files
	peeks       int

	flakeUnit *symbolTable
	flakeDir  string
	outputs   *syntax.Lambda
	lock      *flakeLock
	lockRead  bool
	lockText  string
	watched   []string
	absent    []string

	memo      map[syntax.Expr][]flowValue
	visiting  map[syntax.Expr]bool
	selecting map[flowSelection]bool
	bindings  map[*scope.Def]*flowValues
	selected  map[selectedStep][]flowValue
	withNames map[*symbolTable]*withSearch
	updates   flowUpdates
	changed   bool

	formalPlaces map[*syntax.PatternParam]map[string]int

	nextShared  model.Scope
	classes     map[string]*flowClass
	inputs      *space
	memberships map[model.Home][]membership
	seen        map[any]bool
	callers     map[flowLambda][]flowCaller
	sites       map[int][]bool
	modular     map[flowLambda]bool
	slotHomes   map[model.Home][]model.Home
	valueHomes  map[flowValue][]model.Home
	escapesRead bool
	escapedSets map[*attrs]bool

	spaces        int
	steps         int
	applying      map[*space]bool
	expanding     map[flowValue]bool
	envMemo       map[sinkKey]bool
	overlayValues []flowValue
	collecting    bool
	scriptMemo    map[sinkKey]scriptSink
	sinkVisiting  map[sinkKey]bool
	provedCalls   map[*syntax.Apply][]provenString
	provenFiles   map[int][]provenString
	provenShells  map[int][]model.Shell
	provenKeys    map[int]string
	provenScopes  map[provenKey]model.Scope
	provenEnvs    map[model.Home]environment
	spaceClosure  map[spaceQuery][]*space
}

type spaceQuery struct {
	home model.Home
	name string
}

var (
	sessionPaths        = [][]string{{"home", "sessionVariables"}, {"environment", "variables"}, {"environment", "sessionVariables"}}
	installablePrefixes = [][]string{
		nil,
		{"packages"},
		{"legacyPackages"},
		{"apps"},
		{"checks"},
		{"devShells"},
		{"nixosConfigurations"},
		{"homeConfigurations"},
	}
)

var scanOrder = [...][]callKind{
	{callMkFlake},
	{callRoot},
	{callImport, callAuto, callLocal, callMapAttrs, callWithSystem, callFix},
}

type wantedFile struct {
	path     string
	fallback string
}

func Link(ctx stdcontext.Context, req Request, source Source) *Project {
	p := &Project{
		ctx:          ctx,
		source:       source,
		memo:         map[syntax.Expr][]flowValue{},
		files:        map[*symbolTable]int{},
		byPath:       map[string]int{},
		tried:        map[string]bool{},
		trees:        map[string][]string{},
		failure:      req.Failure,
		scanCut:      req.ScanCut,
		shallow:      req.Shallow,
		reachesPast:  req.ReachesPast,
		home:         req.Home,
		foreign:      map[int]bool{},
		applying:     map[*space]bool{},
		expanding:    map[flowValue]bool{},
		sinkVisiting: map[sinkKey]bool{},
		provenScopes: map[provenKey]model.Scope{},
		provenEnvs:   map[model.Home]environment{},
		bindings:     map[*scope.Def]*flowValues{},
		visiting:     map[syntax.Expr]bool{},
		selecting:    map[flowSelection]bool{},
		classes:      map[string]*flowClass{},
		formalPlaces: map[*syntax.PatternParam]map[string]int{},
		slotHomes:    map[model.Home][]model.Home{},
		valueHomes:   map[flowValue][]model.Home{},
		escapedSets:  map[*attrs]bool{},
	}
	p.inputs = p.newSpace(nil, inputsAttr, inputsRole)
	var next []wantedFile
	if req.Self != nil {
		next = p.add(req.SelfPath, req.Self)
	}
	for _, root := range req.Roots {
		next = append(next, wantedFile{path: root})
	}
	if req.Flake != "" {
		next = append(next, wantedFile{path: req.Flake})
	}
	p.follow(next)
	if i, ok := p.byPath[req.Flake]; ok && req.Flake != "" {
		p.flakeUnit, p.flakeDir = p.units[i], dirOf(req.Flake)
	}
	p.settle()
	return p
}

type localSource struct{}

func (localSource) LoadAll(paths []string) []*model.Index { return make([]*model.Index, len(paths)) }

func (localSource) Tree(string) ([]string, error) { return nil, nil }

func (localSource) Read(path string) ([]byte, error) {
	return nil, fmt.Errorf("reading %s: a single file has no project to read from", path)
}

func standalone(ix *model.Index) *Project {
	return Link(stdcontext.Background(), Request{Self: ix}, localSource{})
}

func Unlinked(ix *model.Index, path, reason string) *Project {
	return Link(stdcontext.Background(), Request{Self: ix, SelfPath: path, Failure: reason}, localSource{})
}

func (p *Project) Fresh(source Source) bool {
	p.begin()
	defer p.mu.Unlock()
	for i, ix := range source.LoadAll(p.watched) {
		if ix != p.units[p.byPath[p.watched[i]]].ix {
			return false
		}
	}
	if slices.ContainsFunc(source.LoadAll(p.absent), func(ix *model.Index) bool { return ix != nil }) {
		return false
	}
	for root, files := range p.trees {
		listed, err := source.Tree(root)
		if err != nil || !slices.Equal(keptModules(root, listed), files) {
			return false
		}
	}
	if !p.lockRead {
		return true
	}
	lock, err := source.Read(joinedTo(p.flakeDir, LockFileName))
	if err != nil {
		return p.lockText == ""
	}
	return string(lock) == p.lockText
}

func MaxProjectBytes() int64 { return maxProjectBytes }

func (p *Project) Bytes() int64 { return int64(p.bytes) }

func (p *Project) Truncated() bool { return p.truncated }

func (p *Project) observe() {
	for i, path := range p.paths {
		if path != "" && !p.foreign[i] {
			p.watched = append(p.watched, path)
		}
	}
	for path := range p.tried {
		if _, known := p.byPath[path]; !known && !InStore(path) {
			p.absent = append(p.absent, path)
		}
	}
	slices.Sort(p.absent)
}

func (p *Project) Indexes() []*model.Index {
	out := make([]*model.Index, len(p.units))
	for i, u := range p.units {
		out[i] = u.ix
	}
	return out
}

func (p *Project) add(path string, ix *model.Index) []wantedFile {
	r, ok := ix.Renames.(renames)
	if !ok {
		panic("nix: the index of " + path + " was not analyzed as Nix")
	}
	u := r.unit
	p.files[u] = len(p.units)
	p.bytes += len(u.f.src)
	p.units = append(p.units, u)
	p.paths = append(p.paths, path)
	if path == "" {
		return nil
	}
	p.byPath[path] = p.files[u]
	if InStore(path) {
		p.foreign[p.files[u]] = true
		return nil
	}
	if p.shallow {
		return nil
	}
	return p.edges(u, path)
}

func (p *Project) edges(u *symbolTable, path string) []wantedFile {
	dir := filepath.Dir(path)
	var out []wantedFile
	for _, inc := range u.ix.Includes {
		if inc.Probe {
			continue
		}
		wanted := wantedFile{path: p.located(dir, inc.Candidates[0])}
		if len(inc.Candidates) > 1 {
			wanted.fallback = p.located(dir, inc.Candidates[1])
		}
		out = append(out, wanted)
	}
	for _, tree := range u.trees {
		if !local(tree) {
			continue
		}
		root := p.resolve(u, tree)
		for _, file := range p.treeFiles(root) {
			out = append(out, wantedFile{path: file})
		}
	}
	return out
}

func (p *Project) treeFiles(root string) []string {
	if files, done := p.trees[root]; done {
		return files
	}
	listed, err := p.source.Tree(root)
	if err != nil {
		p.failure = fmt.Sprintf("listing the modules under %s: %v", root, err)
	}
	files := keptModules(root, listed)
	p.trees[root] = files
	return files
}

func keptModules(root string, listed []string) []string {
	return slices.DeleteFunc(listed, func(file string) bool {
		rel := filepath.ToSlash(strings.TrimPrefix(file, root))
		return !strings.HasSuffix(rel, nixExtension) || strings.Contains(rel, treeExcluded)
	})
}

func (p *Project) located(dir, path string) string {
	if rest, home := strings.CutPrefix(path, "~/"); home && p.home != "" {
		return filepath.Join(p.home, rest)
	}
	return Within(dir, path)
}

func (p *Project) resolve(u *symbolTable, path *syntax.Path) string {
	span := path.Span()
	return p.located(dirOf(p.paths[p.files[u]]), u.f.src[span.Start:span.End])
}

func (p *Project) follow(level []wantedFile) {
	if p.reachesPast != nil && !p.shallow {
		starts := make([][]string, len(level))
		for i, w := range level {
			starts[i] = []string{w.path}
			if w.fallback != "" {
				starts[i] = append(starts[i], w.fallback)
			}
		}
		if p.reachesPast(starts, int64(maxProjectBytes-p.bytes), func(path string) bool {
			_, known := p.byPath[path]
			return known
		}) {
			p.truncated = true
			return
		}
	}
	p.closure(level)
}

func (p *Project) closure(level []wantedFile) {
	for len(level) > 0 && p.ctx.Err() == nil {
		wanted := make([]wantedFile, 0, len(level))
		for _, w := range level {
			if !p.tried[w.path] {
				p.tried[w.path] = true
				if _, known := p.byPath[w.path]; !known {
					wanted = append(wanted, w)
				}
			}
		}
		if len(p.units)-len(p.foreign)+len(wanted) > 2*maxProjectFiles {
			p.truncated = true
			return
		}
		var next []wantedFile
		for batch := range slices.Chunk(wanted, maxLoadBatch) {
			paths := make([]string, len(batch))
			for i, w := range batch {
				paths[i] = w.path
			}
			for i, ix := range p.source.LoadAll(paths) {
				if ix == nil {
					if batch[i].fallback != "" {
						next = append(next, wantedFile{path: batch[i].fallback})
					}
					continue
				}
				if InStore(batch[i].path) {
					if len(p.foreign) >= maxForeignFiles {
						continue
					}
				} else if len(p.units)-len(p.foreign) >= maxProjectFiles || p.bytes >= maxProjectBytes {
					p.truncated = true
					return
				}
				next = append(next, p.add(batch[i].path, ix)...)
			}
		}
		level = next
	}
}

func (p *Project) settle() {
	for range maxFlowRounds {
		p.reset()
		if p.ctx.Err() != nil || p.truncated {
			break
		}
		if p.flakeUnit != nil {
			p.flakeRound()
		}
		for _, kinds := range scanOrder {
			p.forgetValues()
			for i, u := range p.units {
				for _, c := range u.flowCalls {
					if slices.Contains(kinds, c.kind) && p.ctx.Err() == nil && (!p.foreign[i] || p.foreignScanned(u, c)) {
						p.scan(u, c)
					}
				}
			}
		}
		p.readDependencies()
		if !p.changed {
			break
		}
	}
	switch {
	case p.ctx.Err() != nil:
		p.failure = cmp.Or(p.failure, fmt.Sprintf("following values across files stopped: %v", p.ctx.Err()))
	case p.changed:
		p.failure = cmp.Or(p.failure, fmt.Sprintf("following values across files did not settle within %d rounds", maxFlowRounds))
	}
	p.clearDerived()
	p.observe()
	p.settled = true
	p.ctx = nil
	p.reachesPast = nil
}

func (p *Project) foreignScanned(u *symbolTable, c flowCall) bool {
	switch c.kind {
	case callImport, callAuto, callFix:
		return true
	case callLocal:
		return u.ownFunction(syntax.Unparenthesized(c.call.Fn))
	case callMkFlake, callRoot, callMapAttrs, callWithSystem:
	}
	return false
}

func (p *Project) enter(v flowValue) bool {
	if p.expanding[v] || !p.spend() {
		return false
	}
	p.expanding[v] = true
	return true
}

func (p *Project) begin() {
	p.mu.Lock()
	p.steps = 0
}

func (p *Project) spend() bool {
	p.steps++
	if p.steps <= maxFlowSteps {
		return true
	}
	p.failure = cmp.Or(p.failure, fmt.Sprintf("following values took more than %d steps, so it stopped", maxFlowSteps))
	return false
}

func compactHomes(homes []model.Home) []model.Home {
	slices.SortFunc(homes, func(a, b model.Home) int {
		return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Scope, b.Scope))
	})
	return slices.Compact(homes)
}

func (p *Project) Release() {
	p.begin()
	defer p.mu.Unlock()
	p.clearDerived()
}

func (p *Project) clearDerived() {
	p.steps = 0
	p.forgetValues()
	p.visiting = map[syntax.Expr]bool{}
	p.selecting = map[flowSelection]bool{}
	p.applying = map[*space]bool{}
	p.expanding = map[flowValue]bool{}
	p.sinkVisiting = map[sinkKey]bool{}
	p.overlayValues = nil
	p.scriptMemo = map[sinkKey]scriptSink{}
	p.envMemo = map[sinkKey]bool{}
	p.provedCalls = map[*syntax.Apply][]provenString{}
	p.provenFiles = map[int][]provenString{}
	p.provenShells = map[int][]model.Shell{}
	p.provenKeys = map[int]string{}
	p.spaceClosure = map[spaceQuery][]*space{}
}

func (p *Project) forgetValues() {
	p.memo = emptied(p.memo)
	p.selected = emptied(p.selected)
	p.withNames = emptied(p.withNames)
	p.updates.heights = emptied(p.updates.heights)
	p.updates.runs = emptied(p.updates.runs)
}

func emptied[K comparable, V any](m map[K]V) map[K]V {
	if m == nil || len(m) > 0 {
		return map[K]V{}
	}
	return m
}

func (p *Project) readDependencies() {
	for i := 0; i < len(p.units); i++ { //nolint:intrange // p.slotValues can load files through loadLate, which appends to p.units; a range would freeze the length and miss them
		if p.foreign[i] {
			continue
		}
		u := p.units[i]
		opened := map[*syntax.With]bool{}
		for _, scoped := range u.slots {
			if scoped.slot.with != nil {
				p.openWiths(u, scoped.slot.with, opened)
				continue
			}
			p.slotValues(u, scoped.slot)
		}
	}
}

func (p *Project) openWiths(u *symbolTable, innermost *syntax.With, opened map[*syntax.With]bool) {
	for with := range u.f.table.Withs(innermost) {
		if opened[with] {
			return
		}
		opened[with] = true
		p.eval(u, with.Scope)
	}
}

func (p *Project) reset() {
	p.changed = false
	p.clearDerived()
	p.memberships = map[model.Home][]membership{}
	p.seen = map[any]bool{}
	p.callers = map[flowLambda][]flowCaller{}
	p.sites = map[int][]bool{}
	p.modular = map[flowLambda]bool{}
	p.inputs.clear()
	for _, c := range p.classes {
		c.root.clear()
	}
}

func (p *Project) bind(d *scope.Def, values []flowValue) {
	bound := p.bindings[d]
	if bound == nil {
		if len(values) == 0 {
			return
		}
		bound = &flowValues{}
		p.bindings[d] = bound
	}
	before := len(bound.list)
	for _, v := range values {
		bound.one(v)
	}
	p.changed = p.changed || len(bound.list) > before
}

func (p *Project) bindParam(fn flowLambda, values []flowValue) {
	table := fn.unit.f.table
	switch param := fn.fn.Param.(type) {
	case *syntax.IdentParam:
		if d, ok := table.Binder(param.Name); ok {
			p.bind(d, values)
		}
	case *syntax.PatternParam:
		for _, formal := range p.givenFormals(param, values) {
			if d, ok := table.Binder(formal.Name); ok {
				p.bind(d, p.selectAll(values, formal.Name.Name))
			}
		}
		if param.Alias == nil {
			return
		}
		if d, ok := table.Binder(param.Alias); ok {
			p.bind(d, values)
		}
	}
}

// givenFormals leaves out the formals which the values cannot have, so that a
// call costs what it passes and not what its function takes.
func (p *Project) givenFormals(param *syntax.PatternParam, values []flowValue) []*syntax.Formal {
	var given []string
	for _, v := range values {
		set, isSet := v.(flowSet)
		if !isSet {
			return param.Formals
		}
		if len(given)+len(set.set.sources.keys)+len(set.set.kids) >= len(param.Formals) {
			return param.Formals
		}
		given = append(given, set.set.sources.keys...)
		given = slices.AppendSeq(given, maps.Keys(set.set.kids))
	}
	places, known := p.formalPlaces[param]
	if !known {
		places = make(map[string]int, len(param.Formals))
		for i, formal := range param.Formals {
			if _, repeated := places[formal.Name.Name]; !repeated {
				places[formal.Name.Name] = i
			}
		}
		p.formalPlaces[param] = places
	}
	wanted := make([]int, 0, len(given))
	for _, name := range given {
		if i, taken := places[name]; taken {
			wanted = append(wanted, i)
		}
	}
	slices.Sort(wanted)
	wanted = slices.Compact(wanted)
	out := make([]*syntax.Formal, len(wanted))
	for i, at := range wanted {
		out[i] = param.Formals[at]
	}
	return out
}

func (p *Project) applyBinding(u *symbolTable, values []flowValue, args []syntax.Expr) {
	for _, arg := range args {
		given := p.eval(u, arg)
		var next flowValues
		for _, v := range values {
			if fn, ok := v.(flowLambda); ok {
				p.bindParam(fn, given)
				next.add(p.eval(fn.unit, fn.fn.Body))
			}
		}
		values = next.list
	}
}

func (p *Project) scan(u *symbolTable, c flowCall) {
	args := c.call.Args
	switch c.kind {
	case callFix:
		for _, v := range p.eval(u, args[len(args)-1]) {
			if fn, ok := v.(flowLambda); ok {
				p.bindParam(fn, p.eval(fn.unit, fn.fn.Body))
			}
		}
	case callImport, callAuto:
		p.scanImport(u, c)
	case callLocal:
		p.applyBinding(u, p.eval(u, c.call.Fn), args)
	case callMkFlake:
		if len(args) > 1 {
			p.walkAll(p.class(classFlake), p.evalModuleValue(u, args[1]))
		}
	case callRoot:
		p.scanRoot(u, c)
	case callMapAttrs:
		if len(args) > 1 {
			p.scanMapper(u, args)
		}
	case callWithSystem:
		if c.path < len(args) {
			p.scanWithSystem(u, args[c.path])
		}
	}
}

func (p *Project) scanImport(u *symbolTable, c flowCall) {
	at, resolved := p.resolvedArg(u, c)
	i, known := p.fileIndex(at)
	if p.foreign[p.files[u]] && !known {
		return
	}
	if resolved && known && c.kind == callImport {
		p.sites[i] = append(p.sites[i], c.closed)
	}
	values := p.importValue(u, c.call.Args[c.path])
	for _, v := range values {
		if fn, ok := v.(flowLambda); ok {
			p.callers[fn] = append(p.callers[fn], flowCaller{unit: u, call: c})
			if c.kind == callAuto {
				p.fillFromPackages(fn)
			}
		}
	}
	p.applyBinding(u, values, c.call.Args[c.path+1:])
}

func (p *Project) fillFromPackages(fn flowLambda) {
	param, pattern := fn.fn.Param.(*syntax.PatternParam)
	if !pattern {
		return
	}
	for _, formal := range param.Formals {
		if d, ok := fn.unit.f.table.Binder(formal.Name); ok {
			p.bind(d, p.selectFrom(flowPkgs{}, formal.Name.Name))
		}
	}
}

func (p *Project) resolvedArg(u *symbolTable, c flowCall) (string, bool) {
	for _, v := range p.eval(u, c.call.Args[c.path]) {
		if path, ok := v.(flowPath); ok {
			return path.path, true
		}
	}
	return "", false
}

func (p *Project) scanMapper(u *symbolTable, args []syntax.Expr) {
	elements := flowValues{list: []flowValue{}}
	for _, v := range p.eval(u, args[1]) {
		elements.add(p.children(v))
	}
	for _, v := range p.eval(u, args[0]) {
		name, ok := v.(flowLambda)
		if !ok {
			continue
		}
		for _, inner := range p.eval(name.unit, name.fn.Body) {
			if fn, ok := inner.(flowLambda); ok {
				p.bindParam(fn, elements.list)
			}
		}
	}
}

func (p *Project) scanWithSystem(u *symbolTable, arg syntax.Expr) {
	c := p.class(classPerSystem)
	for _, v := range p.eval(u, arg) {
		if fn, ok := v.(flowLambda); ok {
			p.moduleArgs(c, fn)
		}
	}
}

func (p *Project) Homes(file int, scope model.Scope, name string) ([]model.Home, bool) {
	p.begin()
	defer p.mu.Unlock()
	return p.homes(file, scope, name)
}

func (p *Project) homes(file int, scope model.Scope, name string) ([]model.Home, bool) {
	at := model.Home{File: file, Scope: scope}
	if slot, ok := p.units[file].slot(scope); ok {
		return p.homesOfSlot(at, slot), true
	}
	if env, ok := p.shellEnv(at); ok {
		out := p.shellHomes(at, env, name)
		return out, len(out) > 0
	}
	var out []model.Home
	for _, s := range p.spacesOf(at, name) {
		out = append(out, s.members...)
	}
	return compactHomes(out), len(out) > 0
}

func (p *Project) shellEnv(at model.Home) (environment, bool) {
	if env, ok := p.units[at.File].shellEnvs[at.Scope]; ok {
		return env, true
	}
	env, ok := p.provenEnvs[at]
	return env, ok
}

func (p *Project) shellHomes(at model.Home, env environment, name string) []model.Home {
	if slices.Contains(unexported, name) || strings.HasPrefix(name, "__") {
		return nil
	}
	u := p.units[at.File]
	homes, done := p.slotHomes[at]
	if !done {
		for _, set := range u.ix.Extends[at.Scope] {
			homes = append(homes, model.Home{File: at.File, Scope: set})
		}
		var values []flowValue
		if own := u.sets[env.set]; own != nil {
			values = []flowValue{flowSet{unit: u, set: own}}
			for _, attr := range env.attrPath() {
				values = p.selectAll(values, attr)
			}
			if len(env.attrPath()) == 0 {
				values = nil
			}
		}
		if env.expr != nil {
			values = union(values, p.evalModuleValue(u, env.expr))
		}
		for _, v := range values {
			homes = p.place(homes, v)
		}
		homes = compactHomes(homes)
		p.slotHomes[at] = homes
	}
	if slices.ContainsFunc(homes, func(h model.Home) bool { return p.holds(h, name) }) {
		return homes
	}
	return p.sessionHomes(name)
}

func (p *Project) holds(h model.Home, name string) bool {
	return p.units[h.File].ix.Binds(h.Scope, name)
}

func (p *Project) sessionHomes(name string) []model.Home {
	var out []model.Home
	for _, class := range sortedNames(p.classes) {
		for _, path := range sessionPaths {
			at := p.classes[class].root
			for _, attr := range path {
				if at != nil {
					at = at.kids[attr]
				}
			}
			if at != nil && at.names[name] {
				out = append(out, at.members...)
			}
		}
	}
	return out
}

func (p *Project) spacesOf(at model.Home, name string) []*space {
	key := spaceQuery{home: at, name: name}
	if done, ok := p.spaceClosure[key]; ok {
		return done
	}
	var out []*space
	queue := []model.Home{at}
	seen := map[model.Home]bool{at: true}
	found := map[*space]bool{}
	for len(queue) > 0 {
		h := queue[0]
		queue = queue[1:]
		for _, m := range p.memberships[h] {
			if found[m.space] || !m.applies(name) {
				continue
			}
			found[m.space] = true
			out = append(out, m.space)
			for _, member := range m.space.members {
				if !seen[member] && p.holds(member, name) {
					seen[member] = true
					queue = append(queue, member)
				}
			}
		}
	}
	slices.SortFunc(out, func(a, b *space) int { return cmp.Compare(b.id, a.id) })
	p.spaceClosure[key] = out
	return out
}

func (p *Project) Installable(path []string) []model.Home {
	p.begin()
	defer p.mu.Unlock()
	if len(path) == 0 {
		return nil
	}
	roots := p.selfValues()
	if c, ok := p.classes[classPerSystem]; ok {
		roots = union(roots, []flowValue{flowSpace{space: c.root}})
	}
	last := path[len(path)-1]
	for _, prefix := range installablePrefixes {
		values := roots
		for _, attr := range prefix {
			var next flowValues
			for _, v := range p.selectAll(values, attr) {
				next.add(p.collapsed(v))
			}
			values = next.list
		}
		for _, attr := range path[:len(path)-1] {
			values = p.selectAll(values, attr)
		}
		var homes []model.Home
		for _, v := range values {
			homes = p.place(homes, v)
		}
		homes = slices.DeleteFunc(homes, func(h model.Home) bool { return !p.holds(h, last) })
		if len(homes) > 0 {
			return homes
		}
	}
	return nil
}

func (p *Project) Package(name string) []model.Home {
	p.begin()
	defer p.mu.Unlock()
	var homes []model.Home
	for _, body := range p.overlayBodies() {
		homes = p.place(homes, body)
	}
	return slices.DeleteFunc(homes, func(h model.Home) bool { return !p.holds(h, name) })
}

func (p *Project) Shared(file int, scope model.Scope, name string) (model.Home, bool) {
	p.begin()
	defer p.mu.Unlock()
	if spaces := p.spacesOf(model.Home{File: file, Scope: scope}, name); len(spaces) > 0 {
		return model.Home{File: sharedFile, Scope: spaces[0].id}, true
	}
	return model.Home{}, false
}

func (p *Project) homesOfSlot(at model.Home, slot flowSlot) []model.Home {
	if done, ok := p.slotHomes[at]; ok {
		return done
	}
	values := p.slotValues(p.units[at.File], slot)
	if slot.call == nil && len(values) == 1 {
		out := p.homesOfValue(values[0])
		p.slotHomes[at] = out
		return out
	}
	var out []model.Home
	for _, v := range values {
		if fn, called := v.(flowLambda); called && slot.call != nil {
			out = append(out, model.Home{File: p.files[fn.unit], Scope: fn.unit.formals[fn.fn].id})
			continue
		}
		out = p.place(out, v)
	}
	out = compactHomes(out)
	p.slotHomes[at] = out
	return out
}

func (p *Project) homesOfValue(v flowValue) []model.Home {
	homes, done := p.valueHomes[v]
	if !done {
		homes = compactHomes(p.place(nil, v))
		p.valueHomes[v] = homes
	}
	return homes
}

func (p *Project) slotValues(u *symbolTable, slot flowSlot) []flowValue {
	if slot.call != nil {
		return p.calleeAt(u, slot.call, slot.arg)
	}
	if slot.with != nil {
		var out flowValues
		for with := range u.f.table.Withs(slot.with) {
			out.add(p.eval(u, with.Scope))
		}
		return out.list
	}
	return p.selectedPath(u, slot.target, slot.path)
}

// selectedStep is a place in the path of one selection: the slots of a
// selection all share its path, each up to its own name.
type selectedStep struct {
	target syntax.Expr
	last   *string
}

func (p *Project) selectedPath(u *symbolTable, target syntax.Expr, path []string) []flowValue {
	known := len(path)
	var values []flowValue
	for ; known > 0; known-- {
		if done, ok := p.selected[selectedStep{target: target, last: &path[known-1]}]; ok {
			values = done
			break
		}
	}
	if known == 0 {
		values = p.eval(u, target)
	}
	for i := known; i < len(path); i++ {
		values = slices.Clip(p.selectAll(values, path[i]))
		p.selected[selectedStep{target: target, last: &path[i]}] = values
	}
	return values
}

func (p *Project) calleeAt(u *symbolTable, call *syntax.Apply, arg int) []flowValue {
	fn := syntax.Unparenthesized(call.Fn)
	values, skip := []flowValue(nil), 0
	switch name := u.f.libraryName(fn); {
	case name == importName && u.builtinImport(fn), name == callPackageName:
		values, skip = p.importValue(u, call.Args[0]), 1
	case name == callPackageWithName && len(call.Args) > 1:
		values, skip = p.importValue(u, call.Args[1]), 2
	default:
		values = p.eval(u, fn)
	}
	return p.applied(values, arg-skip)
}

func (p *Project) place(out []model.Home, v flowValue) []model.Home {
	if !p.enter(v) {
		return out
	}
	defer delete(p.expanding, v)
	switch v := v.(type) {
	case flowSet:
		home := model.Home{File: p.files[v.unit], Scope: v.set.id}
		members := p.memberships[home]
		if len(members) == 0 {
			return append(out, home)
		}
		for _, m := range slices.Backward(members) {
			out = append(out, m.space.members...)
		}
		return out
	case flowSpace:
		return append(out, v.space.members...)
	case flowPrimed:
		return append(out, v.space.members...)
	case flowSelf:
		for _, value := range p.selfValues() {
			out = p.place(out, value)
		}
	case flowPkgs:
		for _, body := range p.overlayBodies() {
			out = p.place(out, body)
		}
	case flowUpdate:
		for _, side := range []syntax.Expr{v.node.Left, v.node.Right} {
			for _, value := range p.eval(v.unit, side) {
				out = p.place(out, value)
			}
		}
	case flowMapped:
		for _, value := range p.eval(v.unit, v.call.Args[1]) {
			out = p.place(out, value)
		}
	}
	return out
}

func sortedNames[V any](m map[string]V) []string {
	return slices.Sorted(maps.Keys(m))
}
