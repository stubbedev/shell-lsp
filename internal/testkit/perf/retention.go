package perf

import (
	"bytes"
	"runtime"
	"time"
	"weak"

	memory "github.com/stubbedev/memory-go"
)

const collectionsBeforePinned = 10

func PinsSource(suffix string, use func(sliced string)) bool {
	buf := append(bytes.Repeat([]byte("#"), 1<<20), suffix...)
	probe := weak.Make(&buf[0])
	source := memory.BorrowString(buf)
	use(source[len(source)-len(suffix):])
	for range collectionsBeforePinned {
		runtime.GC()
		if probe.Value() == nil {
			return false
		}
		time.Sleep(time.Millisecond)
	}
	return true
}
