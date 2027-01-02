package scalingtest

import (
	"math"
	"runtime"
	"testing"
	"time"
)

const (
	growth    = 16
	allowed   = 64
	repeats   = 7
	enough    = 3
	minSample = 20 * time.Millisecond
)

func Linear(t testing.TB, what string, base int, prepare func(n int) func()) {
	t.Helper()
	runs := [...]func(){prepare(base), prepare(base * growth)}
	fastest := [len(runs)]time.Duration{time.Duration(math.MaxInt64), time.Duration(math.MaxInt64)}
	for repeat := range repeats {
		for i, run := range runs {
			fastest[i] = min(fastest[i], perRun(run))
		}
		if repeat+1 >= enough && fastest[1] <= allowed*fastest[0] {
			return
		}
	}
	t.Errorf("%s: %d took %v, %d took %v: more than %dx for %dx the input", what, base, fastest[0], base*growth, fastest[1], allowed, growth)
}

func perRun(run func()) time.Duration {
	for count := 1; ; count *= 2 {
		runtime.GC()
		start := time.Now()
		for range count {
			run()
		}
		if elapsed := time.Since(start); elapsed >= minSample {
			return elapsed / time.Duration(count)
		}
	}
}
