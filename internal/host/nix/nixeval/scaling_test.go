package nixeval

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stubbedev/shell-lsp/internal/testkit/scalingtest"
)

func optionsReport(t *testing.T, n int, path func(i int) []string) []byte {
	t.Helper()
	options := make([]Option, n)
	for i := range options {
		options[i] = Option{Path: path(i), Type: "string", Declarations: []Declaration{{File: fmt.Sprintf("/f%d.nix", i%16), Line: i}}}
	}
	report, err := json.Marshal(map[string][]Option{"options": options})
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func optionNames(n int) []string {
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("name%d", i)
	}
	return names
}

func encoded(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func readEveryOption(t *testing.T, report []byte) {
	t.Helper()
	tree, err := ParseOptionTree(report)
	if err != nil {
		t.Error(err)
		return
	}
	walkTreeNodes(tree.Root(), func(node OptionNode) {
		option, ok := node.Option()
		if !ok {
			return
		}
		if _, found := tree.Lookup(option.Path); !found {
			t.Errorf("%q is not found", option.Path)
		}
	})
}

func chainedLock(t *testing.T, n int) lockFile {
	t.Helper()
	inputs := map[string]any{"i0": "a"}
	for i := 1; i < n; i++ {
		inputs[fmt.Sprintf("i%d", i)] = []string{fmt.Sprintf("i%d", i-1)}
	}
	followers := map[string]any{}
	for i := range n {
		followers[fmt.Sprintf("f%d", i)] = []string{fmt.Sprintf("i%d", i)}
	}
	source := map[string]string{"narHash": "sha256-A"}
	lock, err := parseLock(encoded(t, map[string]any{"root": "root", "nodes": map[string]any{
		"root":  map[string]any{"inputs": inputs},
		"a":     map[string]any{"locked": source},
		"user":  map[string]any{"locked": source, "inputs": followers},
		"start": map[string]any{"locked": source, "inputs": map[string]string{"user": "user"}},
	}}))
	if err != nil {
		t.Fatal(err)
	}
	lock.Nodes["root"].Inputs["start"] = json.RawMessage(`"start"`)
	return lock
}

func TestResultsGrowLinearly(t *testing.T) {
	for _, tt := range []struct {
		name    string
		base    int
		prepare func(t *testing.T, n int) func()
	}{
		{"options of one set", 256, func(t *testing.T, n int) func() {
			report := optionsReport(t, n, func(i int) []string { return []string{"a", fmt.Sprintf("o%d", i)} })
			return func() { readEveryOption(t, report) }
		}},
		{"options below submodules", 256, func(t *testing.T, n int) func() {
			report := optionsReport(t, n, func(i int) []string { return []string{"a", fmt.Sprintf("s%d", i), "<name>", "o"} })
			return func() { readEveryOption(t, report) }
		}},
		{"one option at a long path", 256, func(t *testing.T, n int) func() {
			names := optionNames(n)
			report := optionsReport(t, 1, func(int) []string { return names })
			return func() { readEveryOption(t, report) }
		}},
		{"an input that many follow in a chain", 64, func(t *testing.T, n int) func() {
			lock := chainedLock(t, n)
			return func() {
				if _, addressed, err := lock.closureHashes("start"); err != nil || !addressed {
					t.Errorf("closureHashes() = %v, %v", addressed, err)
				}
			}
		}},
		{"a file of a deep input", 64, func(_ *testing.T, n int) func() {
			tree := sourceTree{Path: "/nix/store/file"}
			for range n {
				tree = sourceTree{Path: "/nix/store/other", Inputs: map[string]sourceTree{"a": tree}}
			}
			return func() { tree.owner("/nix/store/file/default.nix") }
		}},
		{"names of a large set", 1024, func(t *testing.T, n int) func() {
			c := testClient(t, newFakeNix(map[string]string{"eval attrs": string(encoded(t, optionNames(n)))}))
			dir := flakeDir(t)
			return func() {
				for _, prefix := range []string{"", "name1", "z"} {
					if _, err := freshOf(c.NixpkgsAttrs(t.Context(), dir, nil, prefix)); err != nil {
						t.Error(err)
					}
				}
			}
		}},
		{"many requests at once", 16, func(t *testing.T, n int) func() {
			h := newHarness(t, newFakeNix(map[string]string{"eval package": `{"name": "p", "version": "1"}`}).run)
			dir := flakeDir(t)
			round := 0
			c := h.client(t)
			return func() {
				round++
				var pending sync.WaitGroup
				for i := range n {
					pending.Go(func() {
						if _, err := freshOf(c.NixpkgsPackage(t.Context(), dir, []string{fmt.Sprintf("p%d-%d", round, i)})); err != nil {
							t.Error(err)
						}
					})
				}
				pending.Wait()
			}
		}},
		{"results that outgrow the memory cache", 64, func(t *testing.T, n int) func() {
			return func() {
				life := newLifetime()
				defer life.close()
				c := newCache[int](life, n/2*entryOverhead, time.Minute, time.Now)
				for i := range 2 * n {
					c.insert(testKey(strconv.Itoa(i)), computed[int]{value: i})
				}
			}
		}},
		{"results that outgrow the disk cache", 32, func(t *testing.T, n int) func() {
			payload := make([]byte, 64)
			entrySize := int64(len(frame(contentKey{}, payload)))
			round := 0
			s, reports := newTestStore(t, int64(n)*entrySize)
			return func() {
				round++
				for i := range n {
					s.write(testKey(fmt.Sprintf("%d-%d", round, i)), payload)
				}
				if err := errors.Join(*reports...); err != nil {
					t.Error(err)
				}
			}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			scalingtest.Linear(t, tt.name, tt.base, func(n int) func() { return tt.prepare(t, n) })
		})
	}
}
