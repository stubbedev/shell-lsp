package hadolint

import (
	"math"
	"math/big"
	"path"
	"slices"
	"strings"

	"github.com/stubbedev/shell-lsp/internal/check/hostcheck"
	"github.com/stubbedev/shell-lsp/internal/host/dockerfile"
	"github.com/stubbedev/shell-lsp/internal/host/hcl/bake"
	"github.com/stubbedev/shell-lsp/internal/text/char"
)

const (
	scratch      = "scratch"
	latest       = "latest"
	dockerHub    = "docker.io"
	maxPort      = 65535
	noWorkdir    = math.MaxInt
	rootUser     = "root"
	rootUID      = "0"
	stageCopyKey = "from"
)

var (
	dockerHubAliases = []string{dockerHub, "index.docker.io", "registry-1.docker.io"}
	archiveSuffixes  = []string{".tar", ".tar.gz", ".tgz", ".gz", ".tar.bz2", ".tbz", ".tbz2", ".tb2", ".bz2", ".tar.xz", ".txz", ".xz", ".tar.Z", ".tZ", ".Z", ".lz", ".tlz", ".lzma", ".tar.lzma"}
	remoteSources    = []string{"http://", "https://", "git://", "git@", "ssh://"}
	unpackers        = []string{"gunzip", "gzcat", "zcat", "bunzip2", "bzcat", "unxz", "xzcat", "unlzma", "lzcat", "uncompress"}
)

func (c *checker) instructions() {
	c.workdirs = firstWorkdirs(c.stages)
	for i, s := range c.stages {
		c.from(s)
		c.user(s, i == len(c.stages)-1)
		for _, in := range s.Instructions {
			c.instruction(s, in)
		}
		c.archives(s)
	}
	c.healthcheck()
}

func (c *checker) expand(in *dockerfile.Instruction, text string) (string, bool) {
	value, known := c.File.Expand(in, text)
	return value, known && value != ""
}

func (c *checker) image(s dockerfile.Stage) (dockerfile.Reference, bool) {
	if s.Image == nil {
		return dockerfile.Reference{}, false
	}
	text, known := c.expand(s.From, s.Image.Text)
	if !known || text == scratch || c.File.HasStage(text, s.Index) {
		return dockerfile.Reference{}, false
	}
	return dockerfile.ParseReference(text)
}

func (c *checker) from(s dockerfile.Stage) {
	ref, ok := c.image(s)
	if !ok {
		return
	}
	if values, named := c.Contexts[ref.ContextName()]; named {
		c.contextTags(*s.Image, values, "each build may start from a different image")
		return
	}
	switch {
	case untagged(ref):
		c.report(hostcheck.DL3006, s.Image.Span, "`%s` has no tag, so each build may start from a different image; name a version, as in `%s:<version>`", s.Image.Text, s.Image.Text)
	case ref.Tag == latest && ref.Digest == "":
		c.report(hostcheck.DL3007, s.Image.Span, "the latest tag moves, so each build may start from a different image; name a version")
	}
	if len(c.Config.TrustedRegistries) == 0 {
		return
	}
	registry := cmpOr(ref.Domain, dockerHub)
	if !slices.ContainsFunc(c.Config.TrustedRegistries, func(trusted string) bool { return trusts(trusted, registry) }) {
		c.report(hostcheck.DL3026, s.Image.Span, "%s is not one of the trusted registries %s lists", registry, c.Config.Path)
	}
}

func untagged(ref dockerfile.Reference) bool { return ref.Tag == "" && ref.Digest == "" }

func (c *checker) contextTags(name dockerfile.Word, values []bake.Value, effect string) {
	for _, v := range values {
		image, isImage := v.Image()
		if !isImage {
			continue
		}
		if ref, valid := dockerfile.ParseReference(image); valid && untagged(ref) {
			c.report(hostcheck.DL3006, name.Span, "`%s` is the named context `%s`, which has no tag, so %s; name a version, as in `%s:<version>`", name.Text, v.Text, effect, image)
		}
	}
}

func (c *checker) copiedContextTags(s dockerfile.Stage, in *dockerfile.Instruction) {
	from, values, named := copiedContext(in, c.Contexts)
	if !named || c.File.HasStage(from.Text, s.Index) {
		return
	}
	c.contextTags(from, values, "each build may copy from a different image")
}

func cmpOr(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

func trusts(pattern, registry string) bool {
	if slices.Contains(dockerHubAliases, registry) && slices.Contains(dockerHubAliases, pattern) {
		return true
	}
	ok, err := path.Match(pattern, registry)
	return err == nil && ok
}

func (c *checker) user(s dockerfile.Stage, final bool) {
	if !final {
		return
	}
	chain := []dockerfile.Stage{s}
	for p := s.Parent; p >= 0; p = c.stages[p].Parent {
		chain = append(chain, c.stages[p])
	}
	for _, stage := range chain {
		for _, in := range slices.Backward(stage.Instructions) {
			if in.Name != "USER" || len(in.Args) == 0 {
				continue
			}
			text, known := c.expand(in, in.Args[0].Text)
			name, _, _ := strings.Cut(text, ":")
			if known && (name == rootUser || name == rootUID) {
				c.report(hostcheck.DL3002, in.Args[0].Span, "the image runs as root; switch to an unprivileged USER at the end of the stage")
			}
			return
		}
	}
}

func (c *checker) instruction(s dockerfile.Stage, in *dockerfile.Instruction) {
	switch in.Name {
	case "EXPOSE":
		c.expose(in)
	case "ADD":
		c.add(in)
		c.sources(s, in)
	case "COPY":
		c.sources(s, in)
		c.copiedContextTags(s, in)
	case "ENV":
		c.env(in)
	}
}

func (c *checker) expose(in *dockerfile.Instruction) {
	limit := big.NewInt(maxPort)
	for _, w := range in.Args {
		text, known := c.expand(in, w.Text)
		if !known {
			continue
		}
		ports, _, _ := strings.Cut(text, "/")
		for p := range strings.SplitSeq(ports, "-") {
			n, ok := new(big.Int).SetString(p, 10)
			if ok && n.Cmp(limit) > 0 {
				c.report(hostcheck.DL3011, w.Span, "port %s is above %d, the highest port TCP and UDP have", p, maxPort)
				break
			}
		}
	}
}

func archive(name string) bool {
	return slices.ContainsFunc(archiveSuffixes, func(suffix string) bool { return strings.HasSuffix(name, suffix) })
}

func remote(source string) bool {
	return slices.ContainsFunc(remoteSources, func(prefix string) bool { return strings.HasPrefix(source, prefix) })
}

type paths struct {
	sources []dockerfile.Word
	dest    dockerfile.Word
}

func (c *checker) paths(in *dockerfile.Instruction) (paths, bool) {
	words := in.Args
	if in.Form == dockerfile.FormJSON {
		words = in.JSON
	}
	if len(words) < 2 {
		return paths{}, false
	}
	return paths{sources: words[:len(words)-1], dest: words[len(words)-1]}, true
}

func heredocSource(w dockerfile.Word) bool { return strings.HasPrefix(w.Text, "<<") }

func (c *checker) add(in *dockerfile.Instruction) {
	p, ok := c.paths(in)
	if !ok {
		return
	}
	for _, src := range p.sources {
		if heredocSource(src) {
			continue
		}
		value, known := c.expand(in, src.Text)
		if known && !remote(value) && !archive(value) {
			c.report(hostcheck.DL3020, src.Span, "ADD copies `%s` as it is; use COPY, which does only that", src.Text)
			return
		}
	}
}

func (c *checker) sources(s dockerfile.Stage, in *dockerfile.Instruction) {
	p, ok := c.paths(in)
	if !ok {
		return
	}
	dest, known := c.expand(in, p.dest.Text)
	if !known {
		return
	}
	if len(p.sources) > 1 && !strings.HasSuffix(dest, "/") {
		c.report(hostcheck.DL3021, p.dest.Span, "%s with several sources needs a directory destination ending in /, as in `%s/`", in.Name, p.dest.Text)
	}
	if !absolute(dest) && in.Span.Start <= c.workdirs[s.Index] {
		c.report(hostcheck.DL3045, p.dest.Span, "the destination `%s` is relative, but no WORKDIR is set, so the base image decides where it lands", p.dest.Text)
	}
}

func absolute(p string) bool {
	return strings.HasPrefix(p, "/") || len(p) >= 2 && p[1] == char.Colon && char.Lower(p[0]|0x20)
}

// firstWorkdirs gives for each stage the offset after which it has a WORKDIR.
func firstWorkdirs(stages []dockerfile.Stage) []int {
	out := make([]int, len(stages))
	for i, s := range stages {
		switch at := slices.IndexFunc(s.Instructions, func(in *dockerfile.Instruction) bool { return in.Name == "WORKDIR" }); {
		case s.Parent >= 0 && out[s.Parent] < noWorkdir:
			out[i] = s.Span.Start
		case at >= 0:
			out[i] = s.Instructions[at].Span.Start
		default:
			out[i] = noWorkdir
		}
	}
	return out
}

func (c *checker) env(in *dockerfile.Instruction) {
	pairs := c.File.Pairs(in)
	assigned := make(map[string]int, len(pairs))
	for _, p := range pairs {
		assigned[p.Key.Text]++
	}
	for _, p := range pairs {
		if p.Legacy || p.Value == nil {
			continue
		}
		for _, ref := range c.File.References(*p.Value) {
			if n := assigned[ref.Name]; n > 1 || n == 1 && p.Key.Text != ref.Name {
				c.report(hostcheck.DL3044, ref.Span, "`$%s` expands to the value from before this ENV, not to the one it sets; move it to an ENV of its own", ref.Name)
			}
		}
	}
}

func (c *checker) archives(s dockerfile.Stage) {
	for _, in := range s.Instructions {
		if in.Name != "COPY" || slices.ContainsFunc(in.Flags, func(f dockerfile.Flag) bool { return f.Name.Text == stageCopyKey }) {
			continue
		}
		p, ok := c.paths(in)
		if !ok {
			continue
		}
		dest, ok := c.expand(in, p.dest.Text)
		if !ok {
			continue
		}
		renamed := !strings.HasSuffix(dest, "/") && archive(path.Base(dest))
		for _, src := range p.sources {
			name := path.Base(dest)
			if !renamed {
				value, known := c.expand(in, src.Text)
				if name = path.Base(value); !known || !archive(name) {
					continue
				}
			}
			if c.extracted(s, in, name) {
				c.report(hostcheck.DL3010, src.Span, "`%s` is copied and then unpacked; ADD unpacks a local archive itself, in one layer", src.Text)
			}
		}
	}
}

func (c *checker) extracted(s dockerfile.Stage, after *dockerfile.Instruction, name string) bool {
	if c.unpacked == nil {
		c.unpacked = c.lastUnpacked()
	}
	return c.unpacked[stageFile{stage: s.Index, name: name}] >= after.Span.End
}

type stageFile struct {
	stage int
	name  string
}

func (c *checker) lastUnpacked() map[stageFile]int {
	out := map[stageFile]int{}
	for _, run := range c.Runs {
		if run.Trigger != nil {
			continue
		}
		for _, cmd := range run.Commands {
			if !unpacks(cmd) {
				continue
			}
			for _, w := range cmd.Args() {
				if w.Literal {
					out[stageFile{stage: run.Stage, name: path.Base(w.Text)}] = run.Instruction.Span.Start
				}
			}
		}
	}
	return out
}

func unpacks(cmd Command) bool {
	if slices.Contains(unpackers, cmd.Name()) || cmd.Name() == "unzip" {
		return true
	}
	if cmd.Name() != "tar" {
		return false
	}
	args := cmd.Args()
	if len(args) > 0 && args[0].Literal && !strings.HasPrefix(args[0].Text, "-") && strings.Contains(args[0].Text, "x") {
		return true
	}
	return slices.ContainsFunc(args, func(w Word) bool {
		return w.Literal && (strings.HasPrefix(w.Text, "--extract") || strings.HasPrefix(w.Text, "--get") ||
			strings.HasPrefix(w.Text, "-") && !strings.HasPrefix(w.Text, "--") && strings.Contains(w.Text, "x"))
	})
}

func (c *checker) healthcheck() {
	if len(c.stages) == 0 || !c.enabled(hostcheck.DL3057) {
		return
	}
	final := c.stages[len(c.stages)-1]
	for s := final; ; s = c.stages[s.Parent] {
		if slices.ContainsFunc(s.Instructions, func(in *dockerfile.Instruction) bool { return in.Name == "HEALTHCHECK" }) {
			return
		}
		if s.Parent < 0 {
			break
		}
	}
	c.report(hostcheck.DL3057, final.From.Keyword.Span, "the image has no HEALTHCHECK, so Docker cannot tell whether a container from it works")
}
