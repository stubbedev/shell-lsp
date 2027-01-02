package workspace

import (
	"path/filepath"
	"runtime"
	"testing"
	"time"
	"weak"
)

func TestOnlyReusedScriptsAreHeld(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		setup func(*Workspace)
		loads int
		held  bool
	}{
		{"every script by default", func(*Workspace) {}, 1, true},
		{"not one loaded once", (*Workspace).HoldOnlyReused, 1, false},
		{"one loaded again", (*Workspace).HoldOnlyReused, 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			path := filepath.Join(t.TempDir(), "a.sh")
			rewrite(t, path, "one() { :; }\n", time.Now())
			ws := newTestWorkspace(&clock{t: time.Now()})
			tc.setup(ws)
			script := loadedWeakly(t, ws, path, tc.loads)
			runtime.GC()
			runtime.GC()
			if held := script.Value() != nil; held != tc.held {
				t.Errorf("held = %v, want %v", held, tc.held)
			}
			if got := firstFunction(t, ws, path); got != "one" {
				t.Errorf("loaded after the collection, first function = %q", got)
			}
			runtime.KeepAlive(ws)
		})
	}
}

func loadedWeakly(t *testing.T, ws *Workspace, path string, loads int) weak.Pointer[File] {
	t.Helper()

	var script weak.Pointer[File]
	for range loads {
		file, err := ws.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		script = weak.Make(file)
		runtime.KeepAlive(file)
	}
	return script
}
